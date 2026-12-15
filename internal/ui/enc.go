package ui

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gokberkgunes/belgi/term"

	"yurt/internal/crypt"
	"yurt/internal/state"
)

// encPreview shows the key setup and, when selected, the file's storage path.
func encPreview(a *App, files []state.Entry, sel int) []term.Line {
	keyState, st := "no key", sRed
	switch {
	case a.st.Key != nil:
		keyState, st = "unlocked", sGreen
	case crypt.Exists(a.keyPath):
		keyState, st = "locked", sMagenta
	}
	info := []term.Line{
		infoRow("Key", a.st.M.Short(a.keyPath), term.Plain),
		infoRow("State", keyState, st),
		infoRow("Files", fmt.Sprintf("%d encrypted", len(files)), term.Plain),
	}
	if a.st.LegacyVault {
		info = append(info, term.Text(" Old paths. Use V on the original computer.", sYellow))
	}
	if sel >= 0 && sel < len(files) {
		e := files[sel]
		where := filepath.Join(a.st.M.Short(a.st.M.Repo), e.Rel)
		if e.Vault {
			where = a.st.M.Short(a.st.VaultPath)
		}
		info = append(info, nil, infoRow("Stored in", where, term.Plain))
	}
	return info
}

func infoRow(k, val string, vs term.Style) term.Line {
	return term.Line{{Text: fmt.Sprintf(" %-11s", k), St: sDim}, {Text: val, St: vs}}
}

func (a *App) encryptionHints() []string {
	switch {
	case !crypt.Exists(a.keyPath):
		return []string{"m: make key", "h: back"}
	case a.st.Key == nil:
		return []string{"u: unlock", "p: passphrase", "D: delete key", "h: back"}
	}
	return []string{"l: diff", "L: lock", "p: passphrase", "D: delete key", "h: back"}
}

func (a *App) encryptionKey(k string) {
	has := crypt.Exists(a.keyPath)
	switch {
	case k == "m" && !has:
		a.newKey(func() {})
	case k == "u" && has:
		a.unlock(func() { a.say("unlocked") })
	case k == "L" && a.st.Key != nil:
		a.st.Key = nil
		a.rescan()
		a.say("locked")
	case k == "V" && a.st.LegacyVault:
		a.confirmYes([]string{"Convert vault paths relative to " + a.st.M.Home + "?", "Use the original home directory.", "Older Yurt versions cannot read the new paths. [y/n]"}, func() {
			if err := a.st.UpgradeVault(); err != nil {
				a.fail(err)
				return
			}
			a.rescan()
			a.say("vault paths updated")
		})
	case k == "p" && has:
		a.unlock(a.changePassphrase)
	case k == "D" && has:
		a.deleteKey()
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
	a.confirmYes([]string{"Delete the key? Encrypted files can't be opened again. [y/n]"}, func() {
		if err := os.Remove(a.keyPath); err != nil {
			a.fail(err)
			return
		}
		a.st.Key = nil
		a.rescan()
		a.say("key deleted")
	})
}
