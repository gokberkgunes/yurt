# Moving yurt to belgi: audit notes

The `belgi` branch replaces yurt's own terminal package, `internal/term`,
with the belgi library, `github.com/gokberkgunes/belgi` at `v0.1.0`
(commit `2348947`). belgi was extended for this in the same session.
This folder is only for the audit, and can be deleted before merging.

## How to check

All commands run from the yurt checkout on the `belgi` branch.

1. **Every commit builds and passes the tests on its own:**

   ```sh
   for c in $(git rev-list --reverse master..belgi); do
       git checkout -q "$c" && make test >/dev/null 2>&1 && echo "ok   $c" || echo "FAIL $c"
   done; git checkout -q belgi
   ```

2. **The terminal behaves as described below, on a real pty:**

   ```sh
   make && python3 audit/belgi/pty_check.py ./yurt
   ```

   It runs yurt with a new temporary HOME, so it never touches your
   files. All 16 checks pass on this branch. To see that the checks can
   fail, build master and run the same script against it: 10 fail.
   Nine of those are the changes listed below. The tenth, "a SIGTSTP from
   outside stops yurt too", is a harness artifact. The script runs yurt
   as a session leader with no shell, and Linux discards a SIGTSTP sent
   to such a process unless the process catches it, which master's yurt
   doesn't.

3. **The new unit tests cover the bug fixes and new behavior.** Each
   one's comment says what it pins down:

   | Test | File |
   |---|---|
   | `TestLayoutWithWideCharacters`, `TestWrapWideCharacters` (both fail on master's helpers) | `internal/ui/frame_test.go` |
   | `TestSpreadKeepsLeft` (passes on master too: behavior kept on purpose) | `internal/ui/frame_test.go` |
   | `TestCursorChangesFromBelgi` | `internal/ui/views_test.go` |
   | `TestInputViewEditsAndPlacesCursor`, `TestHiddenInputShowsNothing`, `TestBrowserPaste` | `internal/ui/views_test.go` |

4. **The belgi code yurt builds against is the published v0.1.0:**
   `go mod verify` checks the downloaded module against `go.sum`. To
   review belgi itself, check out `v0.1.0` in a belgi clone and run
   `go test -race ./...`.

## yurt commits

| Commit | What |
|---|---|
| `d997f53` | Use belgi for the terminal and drop `internal/term`. Colors become `term.Color`, where "default" is 0 instead of -1. The loop reads belgi events, and `Draw`/`Next` errors now end yurt instead of being ignored (EOF ends it cleanly). SIGTERM, SIGHUP, SIGINT and SIGQUIT close yurt cleanly. |
| `ed4b5b0` | Lay out by cells with belgi's `Width`, `Fit` and `Frame`, so wide characters no longer break the frame or the diff rows (REVIEW.md #15). `spread` stays yurt's own: when space is short, the left side wins. |
| `f2cd970` | Use belgi's list cursor, embedded in yurt's `cursor`, which keeps the counter and the selection bar. |
| `5a8d7b8` | Prompts use `belgi.Editor` and show the terminal's own cursor. Paste goes into prompts and the `/` text, and is dropped everywhere else. |
| `8b830a4` | Ctrl-Z stops yurt. The man page lists it and the prompt keys. |

## belgi commits made for this

All in `github.com/gokberkgunes/belgi`, between `20b35a7` (before) and
`2348947` (`v0.1.0`):

| Commit | What |
|---|---|
| `a5b742f` | `Clean` also replaces C1 control characters, as yurt's own `Clean` did. |
| `52df69f` | `Wake`, safe from any goroutine, makes `Next` return `EventWake` through an eventfd. yurt's background git fetch uses it. |
| `0508a52` | `Clip` and `Wrap` for text layout (not used by yurt yet). |
| `2041327` | `Next` sleeps until input, a resize or a wake arrives. SIGWINCH goes through the same eventfd, with a separate pending bit, so no event can hide another. |
| `9a0eb39` | Quit signals: the first gives `EventQuit`, a second restores the terminal and exits with 128 plus the signal number. `Stop` handles Ctrl-Z, and an outside SIGTSTP arrives as the `ctrl-z` key. |
| `f374993` | `ShowCursor`/`HideCursor`: `Draw` shows the terminal's cursor at a cell, hiding it while cells change. |
| `2348947` | `Editor`, a one-line text input. |

## What changes for the user

1. **The frame border:** the title now sits right after the corner,
   `┌ yurt ───`. Before, there was a dash in between: `┌─ yurt ──`.
2. **Bold theme colors:** colors 0-7 are now sent as SGR 30-37
   (`\e[32m`) instead of 256-color codes (`\e[38;5;2m`). They come from
   the same theme palette, but terminals that show bold text in bright
   colors may now brighten bold green, red and the others.
3. **Wide characters** (CJK, emoji) take two cells. Rows and borders no
   longer shift, and diff rows wrap by cells.
4. **Quit signals:** before, SIGTERM, SIGHUP or SIGINT killed yurt and
   left the terminal in raw mode on the alternate screen. Now yurt
   closes and restores the terminal. A second signal forces the exit, in
   case yurt is stuck: the pty script can't make yurt stick, so belgi's
   `TestQuitSignals` covers that path.
5. **Ctrl-Z** returns to the shell, and `fg` resumes. Before, it did nothing.
6. **Paste** used to arrive as separate keystrokes, so pasting into the
   menu could run commands, and a pasted line break submitted a prompt.
   Now belgi turns on bracketed paste. The pasted text goes into a
   prompt or into the `/` text while typing it, and is dropped elsewhere.
   A paste into a prompt drops trailing line breaks, so a copied
   passphrase still needs enter, and doesn't get a trailing space.
7. **Prompts** have a movable cursor and the editing keys in the man
   page: left, right, home/end, ctrl-a/ctrl-e, delete, ctrl-w, ctrl-k and
   ctrl-u. The cursor is the terminal's own, instead of a dim `_`. A
   hidden prompt (passphrase) shows nothing, and its cursor doesn't move
   as you type, so the length doesn't show either.
8. **The list cursor:** when a list shrinks, it scrolls back so no rows
   are left empty below. In a one-row pane, the page keys move one row
   instead of none.
9. **Alt+key:** the terminal sends Escape followed by the key, and belgi
   delivers both. Before, yurt dropped the key, so Alt+j was only "back";
   now it's "back" then "down".
10. **Drawing:** only cells that changed are written, instead of the
    whole screen every frame. A resize and a return from sudo, an editor
    or Ctrl-Z repaint everything.
11. **Keys:** belgi also understands the Delete key, shift-tab, the arrow
    and home/end codes some terminals send (`\eOA`, `\e[7~`), and an
    Escape split across reads. yurt's old parser missed these.

## What did not change

- The `/` text in the file browser is still typed at the end only, like
  lf. It gets paste, not the editor.
- The passphrase is still held in memory as typed until the prompt
  closes (`[]rune` before, inside `belgi.Editor` now).
- yurt doesn't use belgi's `Clip`, `Wrap` or sixel support.
- `REVIEW.md` is not part of the repository and was not edited. Its
  finding #15 is fixed by `ed4b5b0`.
