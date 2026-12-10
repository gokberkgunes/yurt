// Package term is a tiny terminal layer: raw mode, keys, resize, drawing.
package term

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// Style of a piece of text. Colors are 256-color indexes, -1 means default.
type Style struct {
	FG, BG    int
	Bold, Dim bool
}

// Plain is the default style.
var Plain = Style{FG: -1, BG: -1}

// Seg is text with one style.
type Seg struct {
	Text string
	St   Style
}

// Line is one screen row.
type Line []Seg

// Text makes a single-segment line.
func Text(s string, st Style) Line { return Line{{s, st}} }

// Term is an open terminal.
type Term struct {
	fd     int
	out    *bufio.Writer
	old    *term.State
	W, H   int
	keys   chan string
	resize chan os.Signal
	wake   chan struct{}

	mu     sync.Mutex
	cond   *sync.Cond
	paused bool
}

// Open puts the terminal in raw mode and starts reading keys.
func Open() (*Term, error) {
	t := &Term{fd: int(os.Stdin.Fd()), out: bufio.NewWriterSize(os.Stdout, 1<<16)}
	t.cond = sync.NewCond(&t.mu)
	if err := t.enter(); err != nil {
		return nil, err
	}
	t.keys = make(chan string, 64)
	t.resize = make(chan os.Signal, 1)
	t.wake = make(chan struct{}, 1)
	signal.Notify(t.resize, unix.SIGWINCH)
	go t.read()
	return t, nil
}

func (t *Term) enter() error {
	old, err := term.MakeRaw(t.fd)
	if err != nil {
		return err
	}
	t.old = old
	t.out.WriteString("\x1b[?1049h\x1b[?25l\x1b[?1004h") // 1004: focus events
	t.out.Flush()
	t.size()
	return nil
}

func (t *Term) leave() {
	t.out.WriteString("\x1b[?1004l\x1b[0m\x1b[2J\x1b[H\x1b[?25h\x1b[?1049l")
	t.out.Flush()
	if t.old != nil {
		term.Restore(t.fd, t.old)
	}
}

func (t *Term) size() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	t.W, t.H = w, h
}

// Close restores the terminal.
func (t *Term) Close() {
	t.mu.Lock()
	t.paused = true
	t.mu.Unlock()
	signal.Stop(t.resize)
	t.leave()
}

// Suspend gives the terminal back to fn (sudo, editor), then takes it again.
func (t *Term) Suspend(fn func() error) error {
	t.mu.Lock()
	t.paused = true
	t.mu.Unlock()
	t.leave()
	err := fn()
	if e := t.enter(); e != nil && err == nil {
		err = e
	}
	// Drop keys typed for the other program.
	for len(t.keys) > 0 {
		<-t.keys
	}
	t.mu.Lock()
	t.paused = false
	t.cond.Broadcast()
	t.mu.Unlock()
	return err
}

// Wake requests a redraw from a background task.
func (t *Term) Wake() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// Next waits for a key. It returns "" after a resize or redraw request.
func (t *Term) Next() string {
	select {
	case k := <-t.keys:
		return k
	case <-t.resize:
		t.size()
		return ""
	case <-t.wake:
		return ""
	}
}

func (t *Term) read() {
	buf := make([]byte, 256)
	fds := []unix.PollFd{{Fd: int32(t.fd), Events: unix.POLLIN}}
	for {
		t.mu.Lock()
		for t.paused {
			t.cond.Wait()
		}
		t.mu.Unlock()
		n, err := unix.Poll(fds, 50)
		if err != nil || n == 0 {
			continue
		}
		t.mu.Lock()
		if t.paused {
			t.mu.Unlock()
			continue
		}
		n, err = unix.Read(t.fd, buf)
		t.mu.Unlock()
		if err != nil || n <= 0 {
			continue
		}
		for _, k := range parse(buf[:n]) {
			t.keys <- k
		}
	}
}

func parse(b []byte) []string {
	var keys []string
	for len(b) > 0 {
		c := b[0]
		switch {
		case c == 0x1b:
			if len(b) >= 3 && b[1] == '[' {
				i := 2
				for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
					i++
				}
				if i < len(b) {
					switch string(b[2 : i+1]) {
					case "A":
						keys = append(keys, "up")
					case "B":
						keys = append(keys, "down")
					case "C":
						keys = append(keys, "right")
					case "D":
						keys = append(keys, "left")
					case "H", "1~":
						keys = append(keys, "home")
					case "F", "4~":
						keys = append(keys, "end")
					case "5~":
						keys = append(keys, "pgup")
					case "6~":
						keys = append(keys, "pgdn")
					case "I":
						keys = append(keys, "focus-in")
					case "O":
						keys = append(keys, "focus-out")
					}
					b = b[i+1:]
					continue
				}
			}
			keys = append(keys, "esc")
			b = b[1:]
			if len(b) > 0 && b[0] != 0x1b {
				// Alt+key: treat as esc only.
				_, sz := utf8.DecodeRune(b)
				b = b[sz:]
			}
		case c == '\r' || c == '\n':
			keys = append(keys, "enter")
			b = b[1:]
		case c == 127 || c == 8:
			keys = append(keys, "backspace")
			b = b[1:]
		case c == '\t':
			keys = append(keys, "tab")
			b = b[1:]
		case c < 32:
			keys = append(keys, "ctrl-"+string(rune('a'+c-1)))
			b = b[1:]
		default:
			r, sz := utf8.DecodeRune(b)
			keys = append(keys, string(r))
			b = b[sz:]
		}
	}
	return keys
}

func sgr(st Style, bg int) string {
	var p []string
	p = append(p, "0")
	if st.Bold {
		p = append(p, "1")
	}
	if st.Dim {
		p = append(p, "2")
	}
	if st.FG >= 0 {
		p = append(p, fmt.Sprintf("38;5;%d", st.FG))
	}
	if st.BG >= 0 {
		bg = st.BG
	}
	if bg >= 0 {
		p = append(p, fmt.Sprintf("48;5;%d", bg))
	}
	return "\x1b[" + strings.Join(p, ";") + "m"
}

// Clean makes text safe to print: tabs become spaces, control chars
// (C0, DEL and C1, which some terminals run as escapes) become '?'.
func Clean(s string) string {
	if !strings.ContainsFunc(s, unsafe) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case unsafe(r):
			b.WriteByte('?')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func unsafe(r rune) bool {
	return r < 32 || (r >= 127 && r < 160) || r == utf8.RuneError
}

// Draw paints the whole screen. bg is the screen background (-1 default).
func (t *Term) Draw(lines []Line, bg int) {
	o := t.out
	o.WriteString("\x1b[H")
	for y := 0; y < t.H; y++ {
		fmt.Fprintf(o, "\x1b[%d;1H", y+1)
		o.WriteString(sgr(Plain, bg))
		w := t.W
		if y < len(lines) {
			for _, s := range lines[y] {
				if w <= 0 {
					break
				}
				txt := Clean(s.Text)
				if n := utf8.RuneCountInString(txt); n > w {
					txt = string([]rune(txt)[:w])
				}
				w -= utf8.RuneCountInString(txt)
				o.WriteString(sgr(s.St, bg))
				o.WriteString(txt)
			}
		}
		o.WriteString(sgr(Plain, bg))
		if w > 0 { // on a full row, \x1b[K would erase the last cell
			o.WriteString("\x1b[K")
		}
	}
	o.WriteString("\x1b[0m")
	o.Flush()
}
