# yurt

Yurt manages dotfiles and system configuration from a Linux terminal.
Edit your files as usual, then review the differences and choose which
version to keep. Use Git to share them across computers, templates for
machine-specific settings and age to encrypt secrets.

The file browser takes inspiration from [lf](https://github.com/gokcehan/lf)
and the approach to dotfiles from [chezmoi](https://www.chezmoi.io/).

**[User guide](doc/guide.md)** · [First sync](doc/guide.md#your-first-sync) ·
[Profiles](doc/guide.md#profiles) · [Templates](doc/guide.md#templates) · [Encryption](doc/guide.md#encryption-and-the-vault) ·
[Sample config](doc/yurt.conf)

![Yurt showing the files waiting for review](doc/screenshot.png)

## Install

Build with Go 1.27.4 or newer. Git is optional.

```sh
make
sudo make install
```

Run `yurt` as your regular user. See `man yurt` for key bindings and settings,
or run `man -l doc/yurt.1` from the source directory before installing.

Built with [belgi](https://github.com/gokberkgunes/belgi),
[age](https://filippo.io/age), [x/sys](https://pkg.go.dev/golang.org/x/sys)
and [x/term](https://pkg.go.dev/golang.org/x/term).

[GPLv3](LICENSE). Human designed, AI written.
