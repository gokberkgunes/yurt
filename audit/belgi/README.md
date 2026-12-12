# Moving yurt to belgi: audit notes

This folder is only for the audit, and can be deleted before merging.

There are two stages, on two branches:

- **`belgi`**: the move itself. yurt's own `internal/term` is replaced
  with the belgi library, `github.com/gokberkgunes/belgi` at `v0.1.0`
  (commit `2348947`). An independent audit
  (`go-audit-2026-12-11/AUDIT.md`) reviewed this stage.
- **`audit-fixes`**, on top of `belgi`: the repairs for the audit's
  findings, following `go-audit-2026-12-11/FIX-PLAN.md`. They change
  belgi too, on its own `audit-fixes` branch, and gungen on its
  `audit-fixes` branch.

**Not released yet.** The repairs use belgi code newer than v0.1.0
(`ErrInterrupted`, `EventInvalid`, `Event.Lossy` and others). belgi
v0.1.0 has not moved, and no new belgi version exists yet: that needs the
owner's go-ahead. Until then, yurt and gungen on `audit-fixes` build only
through a Go workspace that points at the belgi checkout (below). With
`GOWORK=off` they don't compile. Everything below about `audit-fixes` was
tested through that workspace.

## How to check

### The workspace

From a folder outside the three repositories, with clones named `belgi`,
`yurt` and `gungen` on their `audit-fixes` branches:

```sh
go work init ./belgi ./yurt ./gungen
export GOWORK="$PWD/go.work"
(cd yurt && go list -f '{{.Dir}}' github.com/gokberkgunes/belgi/term)  # must name ./belgi/term
```

### Commands

All of these passed on 2026-12-11 with Go 1.27.5 (linux/amd64), at belgi
`8ea936a`, yurt `f9ae952` and gungen `63e85a0`. Later yurt commits only
change documentation.

1. **Tests:**

   ```sh
   (cd belgi && go vet ./... && go test -race -count=3 ./...)
   (cd yurt && go vet ./... && go test -race ./...)
   (cd gungen && go vet ./... && go test -race ./...)
   ```

   belgi's tests include real child processes on ptys (startup and
   stalled output), an interactive bash for job control, a fuzz target
   for the editor (`go test -fuzz FuzzEditor`), and benchmarks
   (`go test -bench Editor -benchmem`).

2. **The terminal, on real ptys:**

   ```sh
   (cd yurt && make && python3 audit/belgi/pty_check.py ./yurt)
   python3 yurt/audit/belgi/pty_check.py --self-test
   ```

   The first gives 37 checks; all pass on `audit-fixes`, in three runs in
   a row. The checks look at what is drawn (a small screen model replays
   the output) and at the full terminal settings, compared with those
   saved before yurt started. They also cover a real interactive bash,
   prompts, the `/` text, paste edge cases, every quit signal, a closed
   pty, and stalled startup and output. On the `belgi` branch (belgi
   v0.1.0), 6 fail, matching audit findings H2 (two), H5 and M2.

   `--self-test` shows the checks can fail: a correct stand-in program
   passes all the generic checks, and nine broken ones, each missing one
   behavior, and the audit's M7 double each fail the check for what they
   lack (11 of 11).

   The script sets HOME and the XDG folders to a new temporary folder,
   drops EDITOR and VISUAL, and keeps the rest of your environment. The
   prompt check makes a throwaway key with a dummy passphrase inside that
   temporary folder.

   The original, weaker script is kept as `pty_check_original.py`. It
   passes 16 of 16 on both branches, including the `belgi` branch whose
   faults the audit found. That is why it was replaced.

3. **Every commit of the `belgi` branch builds and passes on its own**
   (with `GOWORK=off`, since it pins v0.1.0):

   ```sh
   for c in $(git rev-list --reverse master..belgi); do
       git checkout -q "$c" && GOWORK=off make test >/dev/null 2>&1 && echo "ok   $c" || echo "FAIL $c"
   done; git checkout -q audit-fixes
   ```

   The `audit-fixes` commits build only through the workspace.

4. **Which belgi a build uses.** `go mod verify` only compares the module
   cache with the hashes the cache recorded; it doesn't prove the source
   is the tagged belgi. To check that, compare
   `GOWORK=off go list -m -json github.com/gokberkgunes/belgi` (its
   Origin names the commit) and the `go.sum` lines with a clone of belgi
   at that tag.

## The audit's findings and their repairs

| Finding | Repair | Commits |
|---|---|---|
| H1 passphrases silently changed (U+FFFD dropped) | U+FFFD is kept. Bytes that are not UTF-8 arrive as `EventInvalid`, and a paste that lost something is marked `Lossy`. yurt's prompts refuse such input, and a hidden paste that had to be changed, until ctrl-u. | belgi `12f7c80`, yurt `5fdefc7` |
| H2 paste bytes run as commands | A paste marker split by a delay is still recognized for 2 s. A paste interrupted by a handoff stays a paste and ends `Lossy`. A paste whose end never comes ends after a quiet second. | belgi `15c760a` |
| H3 editor bounds panic | The cursor and scroll position stay on glyph boundaries; checked before any slicing, and fuzzed. | belgi `cb6a086` |
| H4 editor freezes on large pastes | `Line` measures only near the cursor: a 64 KiB paste went from 24.1 s and 2.3 GB to 0.56 ms and 1.4 MB. It was fuzzed against the old algorithm. | belgi `20ae7bf` |
| H5 quit during Open left the TTY raw | Signals are watched before the terminal is touched. A quit during Open cancels it, restores the terminal and returns `ErrInterrupted`, and yurt then exits quietly. | belgi `c7496da`, yurt `04abd8a` |
| M1 Ctrl-Z in an editor stranded the shell | While `Suspend` runs a program, ctrl-z stops both, and ctrl-c and ctrl-\ go to the program only. That is the owner's choice. | belgi `93dcc29`, yurt `124e450` |
| M2 forced exit could reset a child's TTY; stalled output kept yurt running | No reset while another program owns the terminal. A stalled `Draw` gives up once a quit is pending, and both apps treat that as a normal quit. | belgi `7ab5c62`, yurt `458a70a`, gungen `63e85a0` |
| M3 resizes could push out a quit | Each kind of signal has its own channel. | belgi `e2e3f95` |
| M4 a queued quit could exit after Close | Quits are ignored from the start of `Close`, which also waits for the watchers. | belgi `c7496da` |
| M5 short diff view panicked | Body height and scroll are clamped. | yurt `1530287` |
| M6 hidden prompts built plaintext lines | Hidden prompts never lay out their text. | yurt `49e9d23` |
| M7 the pty check gave false confidence | A new harness with a self-test (above). | yurt `f9ae952` |
| L1 wide text lost in narrow rows | A character that doesn't fit moves to the next row, with the indent shrunk to fit. belgi's `Wrap` never returns a line wider than asked; a character wider than the whole width becomes `?`. | belgi `bf657cb`, yurt `1530287` |
| L2 emoji modifiers and joined emoji | Documented, not changed (the owner's choice): they count as their parts. | belgi `cd666b1` |
| L3 a refused paste cleared the message | Only a view that takes a paste clears the message. | yurt `472a29e` |
| L4 a resume repainted twice | A resize event repaints only if the size changed. | belgi `cd666b1` |
| L5 a failed flush was sticky | The output buffer is reset, and the next `Draw` repaints. | belgi `7ab5c62` |
| R1 an emergency reset could split a sequence | The forced exit waits briefly for a frame being drawn, and starts its reset with CAN. | belgi `7ab5c62` |
| R2 Close unregistered signals before restoring | `Close` restores first. | belgi `c7496da` |
| R3 a background resume could take raw mode | The session stops again until its process group owns the terminal. | belgi `93dcc29` |
| R4 an interrupted eventfd write | The write is retried on EINTR. | belgi `e2e3f95` |
| R5 diff wrapping was quadratic | One pass: 128 KiB went from 174 ms to 1.45 ms. belgi's `Wrap` too. | yurt `1530287`, belgi `bf657cb` |

Each repair has a regression test that failed before it, with these
exceptions:
- **R2** follows from the new order in `Close`.
- **R4**'s EINTR can't be forced in a test.
- **M6**'s frame test passed before too: the frame never showed the
  secret. The change removes work that no frame comparison can see.
- **L2** is documentation only.
- **H4 and R5** are speed fixes, measured by benchmarks rather than
  failing tests. H4's output was also fuzzed against the old algorithm.

## Decisions made with the owner

- **Malformed input:** refused, never silently changed (H1).
- **Ctrl-C while yurt runs another program:** it goes to that program
  only; yurt keeps running (M1).
- **Emoji with modifiers or joiners:** documented, not segmented (L2).

## Remaining limits

- **Alt+[:** after `\e[` the next byte can wait up to 2 s for the rest of
  a possible paste marker; the next key ends the wait.
- **Late paste payload:** a paste payload that arrives more than a second
  after its last bytes, or after a resume, can still be split. The late
  part then arrives as keys.
- **Editor limit:** a key typed past `Editor.Limit` is dropped without a
  report. yurt doesn't set a limit.
- **Emergency display reset:** when the terminal can't take output at
  all, the reset is best effort. Restoring its settings does not depend
  on it.
- **Passphrases in memory:** a passphrase stays in memory until the
  prompt closes, and is not erased afterwards; Go gives no way to
  guarantee that.

## The original move, as first written (stage `belgi`)

Corrected where the audit found the first notes wrong; those places are
marked.

### yurt commits

| Commit | What |
|---|---|
| `d997f53` | Use belgi for the terminal and drop `internal/term`. Colors become `term.Color`, where "default" is 0 instead of -1. The loop reads belgi events, and `Draw`/`Next` errors end yurt (EOF ends it cleanly). Quit signals close yurt. |
| `ed4b5b0` | Lay out by cells with belgi's `Width`, `Fit` and `Frame`. `spread` stays yurt's own: when space is short, the left side wins. |
| `f2cd970` | Use belgi's list cursor, embedded in yurt's `cursor`. |
| `5a8d7b8` | Prompts use `belgi.Editor` and the terminal's own cursor. Paste goes into prompts and the `/` text, and is dropped everywhere else. |
| `8b830a4` | Ctrl-Z stops yurt. The man page lists it and the prompt keys. |

### belgi commits for the move

Between `20b35a7` and `2348947` (`v0.1.0`): `a5b742f` C1 cleaning,
`52df69f` `Wake`, `0508a52` `Clip` and `Wrap`, `2041327` sleeping until
an event, `9a0eb39` quit signals and `Stop`, `f374993` the terminal
cursor, `2348947` `Editor`.

### What changes for the user (both stages)

1. **The frame border:** the title sits right after the corner,
   `┌ yurt ───`, not `┌─ yurt ──`.
2. **Bold theme colors** 0-7 are sent as SGR 30-37 rather than 256-color
   codes; terminals that brighten bold text may now brighten them.
3. **Wide characters** (CJK, common emoji) take two cells, and rows and
   borders no longer shift. *Corrected:* this holds for the glyphs belgi
   measures; emoji with modifiers or joiners, flags and keycaps are
   approximate, and terminals disagree on some widths. REVIEW.md #15 is
   fixed within those limits.
4. **Quit signals** close yurt and restore the terminal; a second forces
   the exit. *Corrected:* the first notes leaned on a pipe-based unit
   test for this. Startup, stalled output, job control and SIGQUIT are
   now tested with real processes and ptys.
5. **Ctrl-Z** returns to the shell, and `fg` resumes. While yurt runs
   your editor, sudo or git, ctrl-z stops both, and ctrl-c and ctrl-\
   reach only that program.
6. **Paste** goes into a prompt or the `/` text while typing it, and is
   dropped elsewhere, without clearing the message on screen. A prompt
   drops trailing line breaks from a paste. *Corrected:* the first notes
   left out several cases:
   - **Long pastes:** belgi keeps 64 KiB of a paste, and a longer one is
     marked lossy, so a prompt refuses it.
   - **Visible prompts** turn tabs and line breaks into spaces. A hidden
     prompt refuses a paste it would have to change.
   - **Interrupted pastes** and pastes split by a delay stay pastes.
7. **Prompts** have a movable cursor and editing keys, and show the
   terminal's own cursor. A hidden prompt shows nothing and lays out
   nothing. Input that is not UTF-8 is refused until ctrl-u.
8. **The list cursor** scrolls back when a list shrinks, and the page
   keys move at least one row.
9. **Alt+key** arrives as Escape, then the key.
10. **Drawing:** only changed cells are written. *Corrected:* a resize
    clears the screen and repaints it, once; a resume repaints once (not
    twice) unless the size changed while stopped.
11. **Keys:** belgi also reads the Delete key, shift-tab, and the
    `\eOA` and `\e[7~` codes. *Corrected:* an escape sequence or UTF-8
    character split across reads waits 35 ms for its rest; after that, a
    lone Escape is Escape, and an incomplete character is invalid input.
