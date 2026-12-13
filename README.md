mix of lf and chezmoi

![yurt main menu: Sync lists files that differ from the repo](doc/screenshot.png)
![yurt sync review: a diff of a changed file, keep local or keep repo](doc/screenshot-diff.png)

- human designed, AI written
- GPL
- support root system files
- a handful (5) of go modules
- linux only
- prefix file names, not horrendous postfix
- easy to use post-quantum encryption with age
- TUI
- show diff of changed files

```
make
sudo make install
```

### Git sync

**Sync** is the first menu entry. If `~/.local/share/yurt` has a Git upstream,
yurt fetches once in the background at startup. The entry turns red and reads
**Git & Sync** when the checkout needs a pull or has conflicts. Yurt skips the
affected files and reviews the others. If the fetch fails, as when offline, the
review goes on against the upstream yurt last saw.

After review, yurt says when there are changes to commit or push. Once the
checkout is up to date, pending local changes or commits add a green **Git Push**
entry below **Sync**.
Open **Git Push** to review the files and enter a commit message. Press Enter
to commit, then `y` to push. Press `Ctrl-P` to push existing commits while
reviewing files. Pull and resolve
conflicts in Git.
