# Yurt user guide

Yurt keeps two copies of a file on your computer. The **local file** is
the one you use every day. The **repository** is the directory where Yurt
saves the other copy. You decide when to copy changes in either direction.

You can use Yurt without Git. If you use several computers, Git carries
changes between their repositories.

| I want to… | Start here |
| --- | --- |
| Save a file and review my edits | [Your first sync](#your-first-sync) |
| Add a directory or exclude files | [Browsing and ignoring files](#browsing-and-ignoring-files) |
| Restore a deletion or stop tracking a file | [Missing files and removal](#missing-files-and-removal) |
| Share files or set up another computer | [Using Git](#using-git) |
| Keep edits from both computers | [Merging changes](#merging-changes) |
| Use different settings on each computer | [Templates](#templates) |
| Store secrets or transfer a key | [Encryption and the vault](#encryption-and-the-vault) |
| Manage files under /etc | [System files](#system-files) |
| Find a saved copy or change its location | [Repository layout](#repository-layout) |
| Adjust how Yurt compares files | [Configuration](#configuration) |

## Your first sync

[Install Yurt](../README.md#install), then run `yurt` as your regular user.
Move down with `j`, up with `k` and open an item with Enter.
The bottom line shows the keys for the current screen.

1. Open **Add files**. Choose an existing, non-sensitive file in your home
   directory. We'll use `~/.bashrc`.
2. Press `a`. Yurt immediately saves a copy named `bashrc.dot` in the
   repository. Your shell keeps using `~/.bashrc`.
3. The file disappears from **Add files** because Yurt hides tracked files
   by default. Press Esc and open **Tracked** to find it.
4. Quit with `q`. Edit the local file as usual. For example, add
   `alias ll='ls -lah'` to `~/.bashrc`.
5. Run `yurt` again. Highlight **Sync** to preview pending changes.
   Press Enter to review them one file at a time.

In the diff, green `+` lines are local and red `-` lines come from the
repository. The colors identify the source, even if the repository is newer.

![A Git configuration diff with two new lines in the local file](screenshot-diff.png)

| During Sync | What happens to your edit |
| --- | --- |
| `l` keeps local | Yurt saves the new alias in the repository. |
| `r` keeps repo | Yurt replaces your local file with the saved copy. You lose the new alias. |
| `n` skips | Both copies stay as they are. Yurt asks again next time. |

**Each choice takes effect immediately.** Esc stops the review and keeps
earlier changes. To inspect a diff without acting on it, open the changed
file from **Tracked** or **Status**.

## Browsing and ignoring files

In **Add files**, press `/` and type part of a name to narrow the current
directory. Press Enter to finish typing and Esc to clear the filter.
Press `h` to go up a directory.

Press Space to mark several files, even across directories. Actions apply
to the whole selection until you clear it with `u` or act on it.
Press `za` to show tracked files, `zi` for ignored entries or `zh` for dotfiles.

### Add a directory without its cache

Suppose you want to save the configuration under `~/.config/app/` and
leave its cache behind.

1. Open the directory, highlight `cache/` and press `i`. Yurt writes an
   ignore rule to your configuration.
2. Press `h` to return to the parent directory. Highlight `app/` and press
   `a` to add the remaining untracked files underneath it.
3. Later, look under **Status → could be added** for new files next to
   tracked files. Yurt only tracks files you add.

To undo the rule, press `zi`, highlight the ignored directory and press
`i` again. If a broader rule still matches, Yurt writes an exception.

You can also edit the rules under `[ignore]` in **Edit config**.

```ini
[ignore]
~/.config/app/cache/
*.log
!important.log
```

The trailing slash matches directories only. The last two rules ignore
log files except those named `important.log`. Exceptions take priority
regardless of order. Use `**` to match any number of directories, as in
`~/.config/**/cache/`.

## Missing files and removal

If you delete `~/.bashrc`, Yurt still has `bashrc.dot`. Open **Sync** and
look for **missing**. The same state appears on a new computer before
you've restored anything.

| At a missing file | Result |
| --- | --- |
| `r` | Restore this file. |
| `R` | Restore this and all remaining missing files in the review. Previously skipped files stay skipped. |
| `n` | Leave the file missing and keep the stored copy. |
| `d` | Delete the stored copy immediately. |

**To keep the local file and stop tracking it**, open **Tracked**,
highlight the file, press `d` and confirm with `y`. On a directory this
removes the stored copies of all tracked files inside it. Ignore rules
alone leave tracked files in place.

## Using Git

Each computer has its own Yurt repository. **Sync** updates files on this
computer. **Git Push** sends commits to a remote. A Git pull updates the
repository, so run **Sync** afterwards to apply the changes locally.

### Publish your first file

After the first sync, create an empty remote repository with your Git
host. If your Yurt repository already has a Git remote and an upstream
branch, skip to [Everyday use](#everyday-use).

In a shell, open the Yurt repository and check what it contains.

```sh
cd "${XDG_DATA_HOME:-$HOME/.local/share}/yurt"
git init
git status --short --untracked-files=all
```

Check for secrets before committing. This example publishes only
`bashrc.dot`. Replace `URL` with the address of your empty remote.

```sh
git add bashrc.dot
git commit -m 'Add shell configuration'
git remote add origin URL
git push -u origin HEAD
```

The `-u` sets the upstream branch that Yurt checks for incoming commits.

### Set up another computer

Install Yurt and clone into an empty or absent repository directory.
If it already contains files, inspect them before proceeding.

```sh
git clone URL "${XDG_DATA_HOME:-$HOME/.local/share}/yurt"
```

1. If you use [encryption](#encryption-and-the-vault), transfer your key
   and any vault separately. For [templates](#templates), check the
   computer name before restoring files.
2. Run `yurt` and choose **Sync**. Press `R` at the first missing file to
   restore all missing files in this review.
3. Review files that already exist. For example, if the new computer
   has its own `.bashrc`, press `e` to combine settings by hand or `r` to
   replace it with the repository version.
4. Repeat in **System mode** if you manage files outside your home.

### Everyday use

Yurt fetches once at startup when the branch has an upstream. If the
fetch fails, Yurt uses the last upstream state it saw.

- **Receiving changes.** A red **Git & Sync** entry lists files waiting
  for a pull or for Git conflicts to be resolved. Follow the preview's
  instructions in a shell. You can review unaffected files in the meantime.
  Open **Sync** again after finishing the Git operation.
- **Sending changes.** Save your edits with **Sync**, then open the green
  **Git Push** entry. Review the entire list, including new files. Enter a
  commit message and press Enter to stage and commit the listed changes.
  Press `y` to push. To send existing commits without committing pending
  edits, press Ctrl-P at the message prompt.

## Merging changes

Suppose you edited aliases on your laptop and changed the prompt on your
desktop. After pulling the desktop's changes to the laptop, both copies
of `.bashrc` differ from the last sync.

- **both changed** means Yurt can combine the edits. Press `m` to write
  the merged result to both copies.
- **conflict** can mean both edits touched the same lines. Press `m` to
  open the merge in your editor. Keep the desired text and remove the
  `<<<<<<< local`, `=======` and `>>>>>>> repo` markers. Yurt leaves the
  files alone if markers remain.

A merge needs the previous version from Git. If Yurt cannot find it,
including for vault files, use `e`. Your editor opens two temporary
files. **Save the combined text in the file beginning with `local-`.**
Yurt uses that edited file for both sides. Editing only the `repo-` file
has no effect.

With no sync record, Yurt uses timestamps to label files **local newer**,
**repo newer** or **differ** (same time, different contents). You still
choose which copy to keep.

## Templates

Suppose your laptop needs a larger terminal font than your desktop.
You can keep both settings in one file and still edit the local copy
as usual.

### Choose a computer name

Yurt uses the lowercase hostname without its domain. To choose your own
name, open **Edit config** and set `computer = laptop` on one machine
and `computer = desktop` on the other.

### Write the shared file

For example, put this block in `~/.config/foot/foot.ini`. Add the file
with `a`. If it's already tracked, open **Sync** and press `l` to save
the local version.

```ini
[main]
#yurt laptop
font=Gohu:pixelsize=20
#yurt desktop
font=Gohu:pixelsize=14
#yurt *
font=Gohu:pixelsize=16
#yurt
```

Yurt saves the full template as `config.dot/foot/foot.ini` in the repository.
**It rewrites the local file** with only the lines for this machine.
On the laptop the result is:

```ini
[main]
font=Gohu:pixelsize=20
```

The desktop gets size 14. Other computers get the `#yurt *` fallback,
size 16. A bare `#yurt` ends the block. Lines outside it are shared.

You can also tag individual lines. Consecutive tagged lines form one
block. List several names to share a setting among those computers.

```ini
[main]
font=Gohu:pixelsize=20  #yurt laptop tablet
font=Gohu:pixelsize=14  #yurt desktop
font=Gohu:pixelsize=16  #yurt *
```

### Change a setting later

Change 20 to 22 in the laptop's local file and keep local during **Sync**.
Yurt updates the laptop line and preserves the other choices. Edits to
shared lines apply everywhere.

A new line between two lines specific to this computer belongs to this
computer too. Elsewhere, new lines are shared. To change the tags or
add a computer, edit the full template in the repository. Review any
resulting local changes with **Sync**.

## Encryption and the vault

Your local files stay readable by the programs that use them. In
**Add files**, choose how Yurt stores the copy **before** adding a secret.

| Key | Stored copy | What travels with Git |
| --- | --- | --- |
| `a` | Plain file in the repository | Filename and readable contents |
| `e` | Individual age-encrypted file in the repository | Filename and encrypted contents |
| `E` | Entry in the separate encrypted `vault.age` | Neither the name nor the contents |

For example, use `e` if you want to pull an encrypted file on another
computer. Use `E` if even its name should stay out of the repository.
Yurt warns about some likely secrets when you press `a`, but the check
can miss them.

### Back up the key

The first time you encrypt a file, Yurt offers to create an age key.
The passphrase unlocks `key.age`. **The passphrase alone cannot recover
a lost key.** Open **Encryption** to see the key's path and the storage
location of each encrypted file.

Keep a separate backup of `key.age` and, if you use the vault, `vault.age`.
To use them on a new computer, transfer them privately to its Yurt
configuration directory. Check for an existing key before copying.
Creating a new key with the same passphrase won't unlock old files.

On the **Encryption** screen, press `u` to unlock, `L` to lock or `p` to
change the passphrase on this copy of the key. At the unlock prompt
during **Sync**, press `n` to skip locked files for this review.

## System files

Run Yurt as your regular user and select **System mode**. Yurt checks your
sudo credentials. The dark red background reminds you that you're working
outside your home directory.

Open **Add files** and browse from `/`. For example, adding
`/etc/pacman.conf` stores it as `root/etc/pacman.conf`. Review system
files with **Sync** in this mode. Choose **User mode** to return to
your home files.

The shortcut `R` switches modes in **Status** and the file browser.
During a missing-file review, the same key restores files.

## Repository layout

Yurt uses `$XDG_DATA_HOME/yurt/`. With the default settings that's
`~/.local/share/yurt/`. Each saved path tells Yurt where the file belongs.

| Local file | Repository path |
| --- | --- |
| `~/.bashrc` | `bashrc.dot` |
| `~/.config/foot/foot.ini` | `config.dot/foot/foot.ini` |
| `~/.ssh/id_ed25519` added with `e` | `ssh.dot/id_ed25519.age` |
| `/etc/pacman.conf` | `root/etc/pacman.conf` |

A leading dot becomes a `.dot` suffix on each path component. Encryption
adds `.age` at the end. Yurt reserves `~/root` and names that start with
two dots or already end in `.dot` or `.age`.

**Symbolic links.** Yurt saves the target's contents. When restoring
through an existing link, Yurt writes to the target and keeps the link.
On a new machine, create the link first if you want the same arrangement.

### Use a different data directory

```sh
XDG_DATA_HOME=/mnt/data yurt
```

This uses `/mnt/data/yurt/` for one run. Set an absolute path to the
parent directory. Yurt appends `yurt/` itself. There is no separate
repository setting in `yurt.conf`.

Changing the variable leaves the old repository in place. If **Tracked**
looks empty after a change or upgrade, check the old directory before
adding files again. To keep your existing repository, move the whole
directory, including `.git`, to the new location while Yurt is closed.
Check that the destination is empty first.

## Configuration

Choose **Edit config** to open the active `yurt.conf` in `$EDITOR`
(default `vi`). Missing settings use the [sample defaults](yurt.conf).
The installer writes the sample to `~/.config/yurt/yurt.conf`, or
`yurt.conf.new` alongside an existing file. If you set `XDG_CONFIG_HOME`,
use **Edit config** to edit the file Yurt actually reads.

| Directory | Default | Contents |
| --- | --- | --- |
| `$XDG_CONFIG_HOME/yurt/` | `~/.config/yurt/` | Configuration, key and vault |
| `$XDG_DATA_HOME/yurt/` | `~/.local/share/yurt/` | Repository |
| `$XDG_STATE_HOME/yurt/` | `~/.local/state/yurt/` | Sync records and local template copies |
| `$XDG_CACHE_HOME/yurt/` | `~/.cache/yurt/` | Template copies when `template_copies = cache` |

### When Sync misses a change

By default Yurt treats matching modification times and sizes as a match.
For encrypted files it checks times alone. A tool that preserves those
attributes can make an edit go unnoticed.

For a content comparison during **Sync**, change all four settings below.
Setting only `trust_mtime = false` still permits shortcuts for large files,
listed extensions and binary files.

```ini
[sync]
trust_mtime = false
trust_mtime_over_mb = 0
trust_mtime_for =
trust_mtime_for_binaries = false
```

If the contents match but the times differ, Yurt normally copies the
repository time to your local file. Set `mtime_from = none` to leave
both timestamps alone.

For every key and setting, run `man yurt`. From the source directory,
use `man -l doc/yurt.1`.
