# yurt

Sync dotfiles and system files with a Git repo, from a TUI. A mix of lf and
chezmoi.

![yurt main menu: Sync lists files that differ from the repo](doc/screenshot.png)
![yurt sync review: a diff of a changed file, keep local or keep repo](doc/screenshot-diff.png)

- Every change is reviewed as a diff before it is copied, either way.
- With Git, changes made on two computers merge. If both change the same
  lines, you choose a version or edit it in the review.
- Post-quantum encryption with [age](https://filippo.io/age), unlocked with
  one passphrase.
- System files outside your home, through sudo only when needed.
- One repo file can hold different lines for each computer.
- Readable repo names. No `dot_` or `private_` prefixes.
- Linux only. GPLv3. Human designed, AI written.

## Install

Needs Go 1.27 or newer. Git is optional.

```
make
sudo make install
```

This installs `yurt` and its man page and writes a default config to
`~/.config/yurt/yurt.conf`. Then run `yurt`. It takes no arguments.
`man yurt` has every key and setting.

## Repo names

The repo lives in `~/.local/share/yurt`. A leading dot becomes a `.dot`
suffix, encrypted files get `.age`, and system files live under `root/`.

```
~/.bashrc              bashrc.dot
~/.ssh/id (encrypted)  ssh.dot/id.age
/etc/pacman.conf       root/etc/pacman.conf
```

## Git sync

**Sync** is the first menu entry. If the repo has a Git upstream, yurt fetches
once in the background at startup. When upstream has new commits or a Git merge
is unfinished, the entry turns red and reads **Git & Sync**. Its preview shows
the command to run, such as `git -C ~/.local/share/yurt pull`, and lists the
files waiting for it. Yurt reviews the other files right away. If the fetch
fails, for example when offline, yurt compares against the upstream it last
fetched.

When there are local changes or commits to send, a green **Git Push** entry
appears below **Sync**. Open it to review the files and enter a commit message.
Press Enter to commit, then `y` to push. Press `Ctrl-P` to push existing
commits while reviewing files.

## Built with

- [belgi](https://github.com/gokberkgunes/belgi), the terminal and widget
  library yurt draws with
- [age](https://filippo.io/age) for encryption
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) and
  [golang.org/x/term](https://pkg.go.dev/golang.org/x/term)
