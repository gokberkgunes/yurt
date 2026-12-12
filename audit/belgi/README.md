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
v0.1.0 has not moved. The owner doesn't want versions for belgi; the
apps will follow belgi's pushed `master` instead. Until it is pushed, yurt and gungen on `audit-fixes` build only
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

All of these passed on 2026-12-12 with Go 1.27.5 (linux/amd64), at belgi
`e47e11f`, yurt `1e264a5` plus these notes, and gungen `63e85a0` (whose
behavior changed through belgi), after the fifth recheck (below).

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

   The first gives 80 checks; all pass on `audit-fixes`. The checks look at what is drawn (a small screen model replays
   the output) and at the full terminal settings, compared with those
   saved before yurt started. They also cover:
   - a real interactive bash, with an external editor;
   - prompts, including the hidden cursor, fragmented pastes and typed
     control characters;
   - the `/` text, and paste edge cases including a 1.3 s pause;
   - every quit signal, a closed pty, and stalled startup and output,
     where a handled quit must exit 0;
   - Ctrl-Z with output paused, and a resize while stopped.

   Each section first checks that its starting point was reached. Two
   builds fail some of the checks:
   - **The `belgi` branch** (belgi v0.1.0) fails 18.
   - **The build the first recheck examined** (belgi `8ea936a`, yurt
     `3ab6da7`) fails 12, covering its findings 1, 2, 3, 5 and 6.
   - **The build the second recheck examined** (belgi `280b47b`, yurt
     `e782a1a`) fails 3, its finding A. Its finding D is a race: the pty
     check may miss it, so the recheck's 100-round `job_recheck.py` is
     the test for it (it failed at round 17 before the fix, and passed
     all 100 after).

   `--self-test` shows the checks can fail. A correct stand-in program
   passes all the generic checks. Ten broken ones each miss one behavior
   (one of them exits 7 when its quit finds output blocked), and they
   and the audit's M7 double each fail the check for what they lack
   (12 of 12).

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
| H2 paste bytes run as commands | A paste stays open until its end marker, with no timer, and across handoffs (ends `Lossy`). A split start marker is held without sending Escape. See the recheck below. | belgi `15c760a`, `f411461` |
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

## The recheck (RECHECK.md)

A second audit of these branches found eight more problems and one
residual risk. All eight were confirmed and repaired:

| Finding | Repair | Commits |
|---|---|---|
| 1 typed NUL or C1 controls were dropped from a passphrase | belgi reports them as `EventInvalid`. A prompt refuses any typed character the editor won't take; editing keys it doesn't use are still ignored. | belgi `37dee5c`, yurt `2a821f1` |
| 2 paste text ran as keys after a pause, a late opener, or a stop | A paste ends only at its end marker (the owner's choice: no timer). A start marker of two bytes or more is held until its next byte. After a lone Escape, the rest of a marker still starts a paste at any delay. A partial marker survives a handoff. | belgi `f411461` |
| 3 a delayed opener sent Escape and closed a prompt | No Escape for a held start marker. | belgi `f411461` |
| 4 a late closer started a second paste | Gone with the timer: a closer split by a pause just completes. | belgi `f411461` |
| 5 a real resize back to the same size didn't repaint | A real SIGWINCH always repaints. Only Stop's resume notice skips a repeat repaint. | belgi `e50395e` |
| 6 Ctrl-Z with output blocked ended the session | Only a failed restore of the settings stops a handoff, and the session then stays usable. The screen reset is best effort. | belgi `86e468a` |
| 7 a valid U+FFFD was shown as `?` | `Clean` keeps valid U+FFFD, and only malformed bytes become `?`. | belgi `5efd630` |
| 8 the harness's exit and setup checks were weak | Handled quits must exit 0. Setup is checked. There is a forced-exit check, and new checks for all of the above. | yurt `812b094` |
| R1 the emergency reset after a half-written frame | Tested with a frame holding the lock past the wait: CAN follows the half sequence. Documented as best effort. | belgi `280b47b` |

## The second recheck (RECHECK-2.md)

Five more findings, all confirmed with the recheck's own tests before
repair (`paste_recheck.py`, `job_recheck.py`, `close_recheck_test.go`),
and passing them after:

| Finding | Repair | Commits |
|---|---|---|
| A a handoff lost paste framing read with ctrl-z | Before a handoff drops unread keys, it keeps the paste framing among them: an open paste, a partial start marker, the rest of a marker after a lone Escape. A paste open across a handoff is `Lossy`. | belgi `1d8b185` |
| B gungen's discard after a slow redraw broke a paste | `DiscardInput` reads and parses instead of flushing, keeping paste framing and dropping only keys. No timeout. | belgi `1d8b185` |
| C a second Close could write to reused descriptors | `Close` ends the session even when the settings can't be restored. The recheck's test is kept as `close_recheck_test.go`. | belgi `3c82f21` |
| D ctrl-c in the editor could still quit yurt | New `Term.Run(cmd)` runs a command as its own foreground job, so the keyboard's signals reach it alone. yurt's editor, sudo and git use it. | belgi `d99bcad`, yurt `df26228` |
| E the refused-input message said "not UTF-8" for NUL and C1 | A message true for every kind. | yurt `e07bee8` |
| harness gaps | The Ctrl-Z, resume and stop checks now need what they rely on. Typed controls need a live prompt, the message and Ctrl-U recovery. Finding A's three cases are checked. | yurt `ee686db` |

The owner's decision stands: a paste waits for its end marker, with no
timer, also in a handoff and a discard.

## The third recheck (RECHECK-3.md)

Eight more findings and two unconfirmed risks. All eight reproduced
independently before repair, with the recheck's own tests
(`recheck-3-tests/`), and pass them after:

| Finding | Repair | Commits |
|---|---|---|
| 1 a failed editor launch stopped yurt | `Run` notes which group owns the terminal before the launch and gives it back on every path, a failed `Start` included; launch and recovery errors are both returned. (This round's claim that it can't take the terminal from an unrelated job was wrong: RECHECK-4 A, below.) | belgi `5d646e9` |
| 2 an editor dying in raw mode left the terminal raw after yurt | `Run` saves the settings before the program starts and restores them once it ends, before the session re-enters raw mode. On ctrl-z the program's own settings are kept for `fg`, and the shell gets the saved ones meanwhile. (Not yet without a controlling terminal: RECHECK-4 B, below.) | belgi `5d646e9` |
| 3 the loss mark went to the wrong paste | Completed pastes are queued with their own `Lossy`; only the paste open across the handoff is marked. | belgi `f60c8fb` |
| 4 `DiscardInput` rescanned and copied a large paste | One pass: paste text leaves the input buffer as it arrives, capped at 64 KiB. For a 2 MiB paste, allocations fell from 840 MiB to 2 MiB, and nothing is left in the buffer. At most 16 completed pastes wait; beyond that, the last kept one is marked `Lossy`. | belgi `f60c8fb` |
| 5 `Run` broke an app's SIGTTOU subscription | SIGTTOU is blocked on the calling thread only, around the foreground ioctl, and the mask and ioctl results are checked. | belgi `5d646e9` |
| 6 interactive git errors lost their diagnostic | `errors.As` finds the exit error through `Run`'s wrapping, the chain is kept with `%w`, and at most 4 KiB of stderr is kept. | yurt `80f8133` |
| 7 an interrupted paste blamed its bytes | "the paste may be incomplete. ctrl-u clears the line". This keeps yurt's lowercase message style, rather than the recheck's exact wording. | yurt `2b4ec88` |
| 8 the README's first editor example used `Suspend(cmd.Run)` | It uses `Run`. | belgi `56bd41c` |

New tests: `term/run_test.go` (1, 2, 5, as pty child processes) and
`term/paste_test.go` (3, 4, the 16-paste bound) in belgi, and
`TestGitDiagnosticSurvivesWrapping` and `TestLossyPasteMessage` in
yurt. Each failed before its fix. The recheck's pty-only probes
(`notify_probe_test.go`, `git_probe_test.go`) also pass under
`script`.

Unconfirmed risks:
- **The two waits in `Run`:** the second wait now doesn't block, so a
  stop that a continue from elsewhere has already ended can't hold it
  up. (This said a blocking wait for a stop never returns once the child
  exits. That was wrong: RECHECK-4 C found it returns ECHILD at once
  there. A child continued and still alive is what a blocking wait would
  wait on.) A test of a stop continued by another process passes (belgi
  `d13fde3`), but it can't force the continue between the two waits:
  the old code passes it too. RECHECK-4 C added the forced test.
- **The group test** now checks its parse and the group numbers before
  sending any signal, and checks the kill's result (belgi `56bd41c`).

Integration after this round:
- **Suites:** belgi passed `go test -race -count=3`; yurt and gungen
  passed `-race`; vet passed in all three.
- **Harness:** the pty harness passed 80/80, and its self-test 12/12.
- **Supplied tests:** `paste_recheck.py` passed 6/6, `job_recheck.py`
  100/100, and `job_edges.py` all four editor scenarios.

## The fourth recheck (RECHECK-4.md)

Two findings and a correction to these notes. All three reproduced
independently before repair, with the recheck's own scripts
(`recheck-4-tests/`): `ownership.py` failed both scenarios, and
`wait_interleave.py` stopped the old parent with signal 19.

| Finding | Repair | Commits |
|---|---|---|
| A `Run` took the terminal from a live third job | `Run` tells apart its own group, the command's group and any other. It takes the terminal back only from the command's group or a group with no process left (a failed `Start`), and never from another live job: it leaves that job the terminal and its settings and waits, stopped, until `fg` gives the terminal back. The same check runs when the command stops and when it resumes. Errors from the steps are returned, and a stopped command is continued even if a step fails. (Not every error, and not yet before the launch: RECHECK-5, below.) | belgi `60c9195` |
| B an editor crash left the terminal raw without a controlling terminal | The settings are saved before `Run` checks for job control, and restored after the command on both paths, after a crash or a failed launch too; the command's and the restore's errors are both returned. Only ENOTTY means no job control; any other failure of the check is returned. | belgi `60c9195` |
| C these notes misdescribed the old second wait | Corrected above. | yurt (this commit) |

New tests in belgi's `term/run_test.go`, as pty child processes:
`TestRunLeavesTerminalToAnotherJob` (a sibling job takes the terminal
and makes it raw; the command exits, or stops; the job keeps the
terminal and its settings while the session waits, stopped; then it
gives the terminal back, and the session finishes with the settings
from before), `TestRunRestoresSettingsWithoutControllingTerminal`
(crash in raw mode, success, failed launch) and
`TestRunStopThatVanished` (a test hook continues the command and waits
for its exit between the two waits; any stop of the session fails the
test). The first two fail on belgi `d13fde3`; the third fails on
`d99bcad`, whose blocking wait stops the session, and passes on
`d13fde3`.

Still a limit: checking the foreground group and changing it are two
system calls. A job that takes the terminal between them can lose it.

Integration after this round, in clean copies of the committed sources:
- **Suites:** vet passed in all three; belgi passed `go test -race
  -count=5`, yurt and gungen `-race -count=3`.
- **Harness:** the pty harness passed 80/80 twice, and its self-test
  12/12.
- **Supplied tests:** `ownership.py` both scenarios, `job_edges.py` all
  four, `paste_recheck.py` 6/6, `job_recheck.py` 100/100, and the SIGTTOU
  and git probes under `script`. `wait_interleave.py` patches in code
  that names `Run`'s child `pid`, renamed `child` here: with that one
  name changed, the old parent stops (signal 19) and the new one exits 0.
- **Standalone:** `go mod verify` passes in both apps; with `GOWORK=off`
  both still fail to build, since they pin belgi v0.1.0.

## The fifth recheck (RECHECK-5.md)

One finding: another job that took the terminal just before the editor
launched, during `Suspend`'s screen reset, lost it to the editor, and
its settings became yurt's baseline (yurt then exited with echo off).
`launch.py` (`recheck-5-tests/`) reproduced it in 3 of 3 trials before
repair, and passes 3 of 3 after.

The recheck's `experimental.patch` was reviewed, not applied. Its
`ownBeforeRun` repeated `waitForeground`. On a check failing after the
reset, it returned an error rather than waiting. It could still save
another job's settings if the switch fell between the check and the
read. The repair, in belgi `e47e11f`:

- **`waitForeground` returns errors.** ENOTTY (no job control) counts as
  no wait; another query failure or a failed stop is returned.
  `enter`, `Run`, the stop path and the cleanup all use it, so they no
  longer drop these errors or treat a different group as success.
- **Before `Suspend`:** `Run` waits until its group has the terminal, so
  it can't restore its settings over another job's. This matters when
  SIGTTOU is ignored, as then nothing stops the change.
- **Before the launch:** `runJob` waits for the terminal, reads the
  settings to come back to, and checks the foreground again. If another
  group has it by then, it waits and reads them again. The ENOTTY
  fallback is unchanged.
- **Wait errors:** ECHILD (something else reaped the command) is left
  to `cmd.Wait` to report; EINTR is retried; any other `waitid` error
  is returned with the command's result.

Errors still ignored on purpose: ESRCH from the continue (the command
is gone, and the next wait says so), and errors other than ESRCH from
the liveness probe, which count as alive (EPERM is someone else's live
group).

New test in belgi's `term/run_test.go`:
`TestRunWaitsForTerminalBeforeStarting`, as pty child processes, in two
cases. In the first, with output held, a sibling job takes the
terminal during the screen reset. In the second, a caller ignoring
SIGTTOU finds the sibling already in front when it calls `Run`. In
both, the session must stop. Meanwhile the command must not have
started, and the sibling must keep the terminal and its exact
settings. Then the sibling gives the terminal back, and the command
must run, `Run` succeed, and the settings end exactly as before. Both
cases fail on belgi `60c9195`.

Integration after this round, in clean copies of the committed sources:
- **Suites:** vet passed in all three; belgi passed `go test -race
  -count=5`, yurt and gungen `-race -count=3`.
- **Harness:** the pty harness passed 80/80 twice, and its self-test
  12/12.
- **Supplied tests:** `launch.py` 3/3, `ownership.py` both scenarios,
  `job_edges.py` all four, `paste_recheck.py` 6/6, `job_recheck.py`
  100/100. The SIGTTOU and git probes passed under `script`, as did
  `TestRecheckRepeatedClose`, `TestHandoffPair` and
  `TestDiscardScaling`.
- **Standalone:** `go mod verify` passes in both apps; with `GOWORK=off`
  both still fail to build, since they pin belgi v0.1.0.

Still a limit: checking the foreground group and changing it are two
system calls; a job that takes the terminal between them can lose it.

## Remaining limits

- **`Suspend` with a function of your own** keeps the old race: a
  program it starts shares the session's process group, so a ctrl-c
  that kills it just as the function returns can be counted as a quit.
  `Run` doesn't have this, and yurt no longer calls `Suspend`.
- **A delayed arrow key:** if `\e[` arrives and the rest of an arrow key
  comes more than 35 ms later, the held `\e[` resolves as Escape and
  then keys, so in a prompt it closes the prompt. That's the cost of
  holding `\e[` for a possible paste marker.

- **Lone Escape:** a lone Escape can't be told from the Esc key, so it
  arrives after 35 ms. If a paste's start marker was split right after
  it, that Escape still reaches the app (a prompt would close), but the
  rest is still a paste and never runs as keys.
- **Alt+[** comes out only with the next key, because `\e[` may be the
  start of a paste marker.
- **A terminal that never sends a paste's end marker** leaves the app
  waiting, with keys going into the paste. Quit signals still end it.
- **Editor limit:** a key typed past `Editor.Limit` is dropped without a
  report. yurt doesn't set a limit.
- **Emergency display reset:** when the terminal can't take output at
  all, the reset is best effort. A terminal that ignores CAN may show a
  stray character after a forced exit. Restoring its settings does not
  depend on any of this.
- **Passphrases in memory:** a passphrase stays in memory until the
  prompt closes, and is not erased afterwards.
- **Not released:** yurt and gungen pin belgi v0.1.0, and build with
  these fixes only through the workspace (see the top).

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
