package diff

import (
	"fmt"
	"strings"
	"testing"
)

func flat(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		for _, p := range r {
			switch p.Kind {
			case Local:
				b.WriteString("{+" + p.Text + "+}")
			case Repo:
				b.WriteString("[-" + p.Text + "-]")
			default:
				b.WriteString(p.Text)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestWords(t *testing.T) {
	got := flat(Words("a\nset x = 1\nb\n", "a\nset y = 1\nb\n"))
	want := "a\nset [-x-]{+y+} = 1\nb\n"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
	got = flat(Words("one\n", "one\ntwo\n"))
	if got != "one\n{+two+}\n" {
		t.Errorf("add: %q", got)
	}
	if rows := Words("same\n", "same\n"); len(rows) != 1 || rows[0][0].Kind != Gap {
		t.Errorf("same: %q", flat(rows))
	}
}

func TestGap(t *testing.T) {
	var a, b []string
	for i := 0; i < 30; i++ {
		a = append(a, fmt.Sprint("line ", i))
		b = append(b, fmt.Sprint("line ", i))
	}
	b[15] = "line changed"
	rows := Words(strings.Join(a, "\n"), strings.Join(b, "\n"))
	if rows[0][0].Kind != Gap || rows[len(rows)-1][0].Kind != Gap {
		t.Errorf("want gaps around change: %q", flat(rows))
	}
	if !strings.Contains(flat(rows), "line [-15-]{+changed+}") {
		t.Errorf("word diff: %q", flat(rows))
	}
}

func TestMyersRandom(t *testing.T) {
	a := strings.Split("a b c a b b a", " ")
	b := strings.Split("c b a b a c", " ")
	ops := myers(a, b)
	var ra, rb []string
	for _, o := range ops {
		if o.kind != Local {
			ra = append(ra, o.text)
		}
		if o.kind != Repo {
			rb = append(rb, o.text)
		}
	}
	if strings.Join(ra, " ") != strings.Join(a, " ") || strings.Join(rb, " ") != strings.Join(b, " ") {
		t.Errorf("bad edit script")
	}
	eq := 0
	for _, o := range ops {
		if o.kind == Eq {
			eq++
		}
	}
	if eq != 4 {
		t.Errorf("lcs = %d, want 4", eq)
	}
}

func TestCompact(t *testing.T) {
	for _, c := range []struct{ a, b, want string }{
		{"x = /home/gg/.local/etc/ssh/config\n", "x = /home/gg/.config/ssh/config\n",
			"x = /home/gg/.[-local/etc-]{+config+}/ssh/config\n"},
		{"a.b.c.d\n", "a.d\n", "a.[-b.c.-]d\n"},
		{"a.d\n", "a.b.c.d\n", "a.{+b.c.+}d\n"},
		{"font = Iosevka 12\n", "font = Iosevka Term 13\n", "font = Iosevka [-12-]{+Term 13+}\n"},
	} {
		if got := flat(Words(c.a, c.b)); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func TestLines(t *testing.T) {
	var b strings.Builder
	for _, l := range Lines("a\ny = 1\nold\nb\n", "a\ny = 2\nb\nnew\n") {
		b.WriteString(map[Kind]string{Eq: " ", Repo: "-", Local: "+", Gap: ""}[l.Kind])
		b.WriteString(flat([]Row{l.Row}))
	}
	want := " a\n-y = [-1-]\n-[-old-]\n+y = {+2+}\n b\n+{+new+}\n"
	if b.String() != want {
		t.Errorf("got %q want %q", b.String(), want)
	}
}
