# yurt

Yurt is a terminal program for managing dotfiles and system configuration
on Linux. Its file browser takes inspiration from [lf](https://github.com/gokcehan/lf)
and its approach to managing dotfiles from [chezmoi](https://www.chezmoi.io/).

Yurt keeps a copy of each file you choose. Edit your files as usual, then
open **Sync** to compare the two versions and decide which changes to keep.
Both copies live on your computer. You can use Git to share the saved copies
with other machines.

![Yurt's main menu with a preview of files waiting for review](doc/screenshot.png)
![Sync showing a new Git setting in green in the local file](doc/screenshot-diff.png)

## Install

Build with Go 1.27.4 or newer. Git is optional.

```sh
make
sudo make install
```

This installs Yurt and its manual. To read the manual before installing,
run `man -l doc/yurt.1` from the source directory.

## Try it with one file

1. Run `yurt`. Move with `j` and `k`, then press Enter on **Add files**.
2. Highlight a file such as `~/.bashrc` and press `a`. Yurt saves a copy as
   `bashrc.dot` in the repository. Your original stays in place.
3. The browser hides files you've added. Press Esc and open **Tracked**
   to see the file again. Press `q` to quit.

The next time you edit `~/.bashrc`, run `yurt` and open **Sync**.
Green lines come from your local file and red lines from the repository.

| Key | What happens during Sync |
| --- | --- |
| `l` | Save your local edits to the repository. |
| `r` | Replace your local file with the repository copy. |
| `n` | Skip this file and leave both copies alone. |

Each choice takes effect immediately. Esc stops the review and leaves
earlier choices in place.

## Using another computer

**Sync** works between your files and the local repository. Git moves
changes between computers. With an upstream branch configured, Yurt
fetches when it starts.

- **Git & Sync** shows which files need a pull or a Git conflict resolved.
  Follow the instructions in the preview, then open **Sync** again.
- **Git Push** lets you review the changed files, commit and push them.
- On a new computer, clone the repository into an empty Yurt data directory
  (by default `~/.local/share/yurt/`). Open **Sync** and press `R` at the first missing
  file to restore all missing files in that review.

See **USING GIT** in `man yurt` for setup commands and **TEMPLATES** for
keeping machine-specific settings in one file.

## Secrets and system files

In **Add files**, press `e` to encrypt a file with age. Its name stays
visible in the repository. Press `E` to put it in a separate encrypted
vault outside Git. Back up `key.age` and any `vault.age` you use.
You'll need to transfer them separately to another computer.

For files outside your home directory, choose **System mode**. Yurt uses
sudo when needed. Start Yurt as your regular user.

## Configuration

Choose **Edit config** to edit the active configuration. Yurt reads
`$XDG_CONFIG_HOME/yurt/yurt.conf`, defaulting to `~/.config/yurt/yurt.conf`.
The installer writes the [sample configuration](doc/yurt.conf) to that
default location, using `yurt.conf.new` if a config already exists.

Yurt stores the repository in `$XDG_DATA_HOME/yurt/`, which defaults to
`~/.local/share/yurt/`. For example, `XDG_DATA_HOME=/mnt/data yurt` uses
`/mnt/data/yurt/` for that run. Changing the path leaves existing files in
place. If you used an earlier version with a custom data directory, move
your old repository there before starting Yurt.

## Built with

- [belgi](https://github.com/gokberkgunes/belgi), the terminal and widget
  library yurt draws with
- [age](https://filippo.io/age) for encryption
- [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) and
  [golang.org/x/term](https://pkg.go.dev/golang.org/x/term)

Linux only. GPLv3. Human designed, AI written.
