mix of lf and chezmoi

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
checkout is up to date, pending local changes or commits show as green **Git Push**.
Open **Git Push** to review the files and enter a commit message. Press Enter
to commit, then `y` to push. Press `Ctrl-P` to push existing commits while
reviewing files, or `s` from the main menu to start Sync. Pull and resolve
conflicts in Git.
