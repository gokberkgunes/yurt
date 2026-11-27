package ui

import (
	"fmt"
	"os"
	"path/filepath"

	"yurt/internal/crypt"
	"yurt/internal/state"
	"yurt/internal/term"
)

// encView shows the encryption setup and every encrypted file.
type encView struct{ c cursor }

func (v *encView) files(a *App) []state.Entry {
	var out []state.Entry
	for _, e := range a.entries {
		if e.Enc {
			out = append(out, e)
		}
	}
	return out
}

// encInfo is the key setup, for the encryption screen and the menu.
func encInfo(a *App) []term.Line {
	keyState, st := "no key", sRed
	switch {
	case a.st.Key != nil:
		keyState, st = "unlocked", sGreen
	case crypt.Exists(a.keyPath):
		keyState, st = "locked", sMagenta
	}
	n := 0
	for _, e := range a.entries {
		if e.Enc {
			n++
		}
	}
	return []term.Line{
		infoRow("Key", a.st.M.Short(a.keyPath), term.Plain),
		infoRow("State", keyState, st),
		infoRow("Files", fmt.Sprintf("%d encrypted", n), term.Plain),
	}
}

func infoRow(k, val string, vs term.Style) term.Line {
	return term.Line{{Text: fmt.Sprintf(" %-11s", k), St: sDim}, {Text: val, St: vs}}
}

func (v *encView) Draw(a *App, w, h int) []term.Line {
	files := v.files(a)
	var list []term.Line
	for _, e := range files {
		list = append(list, term.Text(" "+a.st.M.Short(e.Local), term.Plain))
	}
	right := encInfo(a)
	if len(list) == 0 {
		return frame(a, w, h, "encryption", []term.Line{term.Text(" no encrypted files", sDim)}, right)
	}
	left := v.c.rows(fitAll(list, leftWidth(w)), paneRows(h))
	e := files[v.c.sel]
	where := filepath.Join(a.st.M.Short(a.st.M.Repo), e.Rel)
	if e.Vault {
		where = a.st.M.Short(a.st.VaultPath)
	}
	right = append(right, nil, infoRow("Stored in", where, term.Plain))
	return frame(a, w, h, "encryption", left, right)
}

func (v *encView) Hints(a *App) []string {
	switch {
	case !crypt.Exists(a.keyPath):
		return []string{"m: make key", "h: back"}
	case a.st.Key == nil:
		return []string{"u: unlock", "p: passphrase", "D: delete key", "h: back"}
	}
	return []string{"l: diff", "L: lock", "p: passphrase", "D: delete key", "h: back"}
}

func (v *encView) Key(a *App, k string) {
	files := v.files(a)
	if v.c.move(k, len(files), page(a)) {
		return
	}
	has := crypt.Exists(a.keyPath)
	switch k {
	case "h", "esc", "left":
		a.pop()
	case "m":
		if !has {
			a.newKey(func() {})
		}
	case "u":
		if has {
			a.unlock(func() { a.say("unlocked") })
		}
	case "L":
		if a.st.Key != nil {
			a.st.Key = nil
			a.rescan()
			a.say("locked")
		}
	case "p":
		if has {
			a.unlock(a.changePassphrase)
		}
	case "D":
		if has {
			a.deleteKey()
		}
	case "l", "enter", "right":
		if v.c.sel < len(files) {
			if _, ok := diffable[files[v.c.sel].Status]; ok {
				a.push(newDiffView(a, files[v.c.sel], nil))
			}
		}
	}
}

// changePassphrase locks the (unlocked) key with a new passphrase.
func (a *App) changePassphrase() {
	a.askNew(func(p string) {
		if err := a.st.Key.SetPassphrase(a.keyPath, p); err != nil {
			a.fail(err)
			return
		}
		a.say("passphrase changed")
	})
}

// deleteKey removes the key file.
func (a *App) deleteKey() {
	a.push(&confirmView{lines: []string{"Delete the key? Encrypted files can't be opened again. [y/n]"}, keys: map[string]func(){
		"y": func() {
			a.pop()
			if err := os.Remove(a.keyPath); err != nil {
				a.fail(err)
				return
			}
			a.st.Key = nil
			a.rescan()
			a.say("key deleted")
		},
	}})
}
