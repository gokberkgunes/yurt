# Yurt user guide

Your **local file** is the one you use every day. Yurt saves a copy in
a directory called the **repository**. You decide which changes to keep.

You can start with a plain directory. To share files across computers,
install Git and use a Git checkout as your repository.

| I want to… | Start here |
| --- | --- |
| Save a file and review my edits | [Your first sync](#your-first-sync) |
| Add a directory or exclude files | [Browsing and ignoring files](#browsing-and-ignoring-files) |
| Restore a deletion or stop tracking a file | [Missing files and removal](#missing-files-and-removal) |
| Share files or set up another computer | [Using Git](#using-git) |
| Keep edits from both computers | [Merging changes](#merging-changes) |
| Choose which files belong on each computer | [Profiles](#profiles) |
| Use different settings on each computer | [Templates](#templates) |
| Store secrets or transfer a key | [Encryption and the vault](#encryption-and-the-vault) |
| Manage files under /etc | [System files](#system-files) |
| Find a saved copy or change its location | [Repository layout](#repository-layout) |
| Adjust how Yurt compares files | [Configuration](#configuration) |

## Your first sync

[Install Yurt](../README.md#install), then run `yurt` as your regular user.
Move down with `j`, up with `k` and open an item with Enter.
The bottom line normally shows useful keys for the current screen.

1. Open **Add files**. Choose an existing, non-sensitive file in your home
   directory. We'll use `~/.bashrc`.
2. Press `a`. Yurt immediately saves a copy named `bashrc.dot` in the
   repository. Your shell keeps using `~/.bashrc`.
3. The file disappears from **Add files** because Yurt hides tracked files
   by default. Press Esc and open **Tracked** to find it.
4. Quit with `q`. Edit the local file as usual. For example, add
   `alias ll='ls -lah'` to `~/.bashrc`.
5. Run `yurt` again. Highlight **Sync** for a preview from the last scan.
   Press Enter to check again and list the changed files. Press Enter on
   a file to see its whole diff.
   Press `d` and `u` to scroll the right side down and up.

In the diff, green `+` lines are local and red `-` lines come from the
repository. The colors identify the source, even if the repository is newer.
The dates of both copies stay at the top while you scroll. A file that came
with a Git pull shows when it was committed, marked `committed`, since its
own time is only that of the pull.

![A Git configuration diff with two new lines in the local file](screenshot-diff.png)

| During Sync | What happens to your edit |
| --- | --- |
| `l` keeps local | Yurt saves the new alias in the repository. |
| `r` keeps repo | Yurt replaces your local file with the saved copy. You lose the new alias. |
| `n` in a diff skips | Both copies stay as they are. Yurt asks again next time. |

To settle several files at once, select them in the list with Space and
press `l` or `r`. `u` or Esc clears the selection.

The list groups files under broad folders such as `~/.config/nvim/`, with
the biggest folders last. A folder with more than 10 changed files is
split by subfolder, and starts folded if it is still that big. Its file
names show on the right. Press `h` on a file to go to its folder. There,
Space selects all its files, `l` and `r` settle them all, and Enter folds
the folder. Press `t` to hide the list and go through the diffs one file
at a time, and `t` in a diff to show it again.

**Each choice takes effect immediately.** To change one, go back to the
file and press the other key. Yurt first puts both copies back as they were.
This works until the review ends, except for a file you edited after the
choice. Esc goes from a
diff to the list, and from the list ends the review. Earlier changes stay. To inspect a diff without acting on it, open the changed
file from **Tracked** or **Status**.

## Browsing and ignoring files

In **Add files**, press `/` and type part of a name to narrow the current
directory. Press Enter to finish typing and Esc to clear the filter.
Press `h` or Backspace to go up a directory. At the starting directory,
this returns to the previous screen.

Press Space to mark several files, even across directories. Add, remove
and ignore apply to the selection. Press `u` to clear it.
Use `za` to toggle tracked files, `zi` for ignored entries and `zh` for
dotfiles. Dotfiles start visible, so the first `zh` hides them.

### Add a directory without its cache

Suppose you want to save the configuration under `~/.config/app/` and
leave its cache behind.

1. Open the directory, highlight `cache/` and press `i`. Yurt writes an
   ignore rule to your configuration.
2. Press `h` to return to the parent directory. Highlight `app/` and press
   `a` to add the remaining untracked files underneath it.
3. Later, look under **Status → could be added** for new files next to
   tracked files. This list skips the top level of your home and `/`.

Add new local files individually or add the directory again. Yurt discovers
regular files in the repository, including files you pull with Git.
It skips repository names that start with a dot, such as `.git`. Directory adds skip unreadable directories and nested links to
directories. To include a linked directory, add it directly.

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
regardless of order. To reach a file inside an ignored directory, give
its full path in the exception. Use `**` to match any number of directories, as in
`~/.config/**/cache/`.

## Missing files and removal

If you delete `~/.bashrc`, Yurt still has `bashrc.dot`. Open **Sync** and
look for **missing**. The same state appears on a new computer before
you've restored anything.

| At a missing file | Result |
| --- | --- |
| `r` | Restore this file. |
| `R` | Restore all missing files in the review. Previously skipped files stay skipped. |
| `n` in the diff | Leave the file missing and keep the stored copy. |
| `x` | Delete the copy stored in the repository immediately. Press `r` on the file to bring it back during the same review. |

**To keep the local file and stop tracking it**, open **Tracked**,
highlight the file, press `x` and confirm with `y`. On a directory this
removes the stored copies of all tracked files inside it. Ignore rules
alone leave tracked files in place.

## Using Git

Each computer has its own Yurt repository. **Sync** updates files on this
computer, after pulling any commits the remote has. **Git Push** sends
commits to a remote, which finishing a **Sync** also does.

### Publish your first file

After the first sync, create an empty remote repository with your Git
host. If your Yurt repository already has a Git remote and an upstream
branch, skip to [Everyday use](#everyday-use).

These commands assume a fresh repository, a configured Git identity and
an absolute or unset `XDG_DATA_HOME`. Check the files before committing.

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

If you have no sudo access, build from source and install under your home
directory. Run `~/.local/bin/yurt` if that directory is outside your `PATH`.

```sh
make
make install PREFIX="$HOME/.local" CONFDIR="${XDG_CONFIG_HOME:-$HOME/.config}/yurt"
```

Once Yurt is installed, clone into an empty or absent repository directory.
If it already contains files, inspect them before proceeding.

```sh
git clone URL "${XDG_DATA_HOME:-$HOME/.local/share}/yurt"
```

1. If you use [encryption](#encryption-and-the-vault), transfer your key
   and any vault separately. [Convert older vaults](#moving-a-vault)
   before the move. For [templates](#templates), check the computer name
   before restoring files.
2. Run `yurt`. If you use [profiles](#profiles), select them **before**
   opening **Sync**. Enter your passphrase when asked.
   Highlight a missing file and press `R` to restore every missing file
   in this review. Check the list for skips or failures.
3. Review files that already exist. For example, if the new computer
   has its own `.bashrc`, press `e` to combine settings by hand or `r` to
   replace it with the repository version.
4. Repeat in **System mode** if you manage files outside your home.

### Everyday use

Yurt fetches once at startup when the branch has an upstream. If the
fetch fails, Yurt uses the last upstream state it saw. If Git cannot
read the checkout status, resolve the reported error before syncing.

- **Receiving changes.** A red **Git & Sync** entry lists the files upstream
  changed. Scroll with `d` and `u`. Open it to pull the commits and review
  the files. If uncommitted repository changes are in the way, Yurt asks
  whether to commit them first (`c`) or skip the pull (`s`). If both computers committed changes that
  clash, Yurt shows the dates of both. Press `o` to keep ours, from this
  computer, or `t` for theirs, from upstream. Both versions stay in the Git history. If Yurt cannot
  pull, it leaves the repository as it was, tells you why and offers to
  sync the other files. Finish a merge you began yourself in a shell.
- **Sending changes.** When you finish a **Sync**, Yurt commits everything
  that changed in the repository, added files too, and pushes it. The commit
  message names this computer and what changed, such as `desktop: updated 3
  FreeTube files, bin/claudelete`. This needs an upstream branch. If the
  push fails, for example offline, the commit stays and a green **Git
  Push** entry tries again.

## Merging changes

Suppose you edited aliases on your laptop and changed the prompt on your
desktop. After pulling the desktop's changes to the laptop, both copies
of `.bashrc` differ from the last sync.

- **both changed** means Yurt can combine the edits. Press `m` to write
  the merged result to both copies.
- **conflict** can mean both edits touched the same or adjacent lines.
  For overlapping text edits with a common base, press `m` to
  open the merge in your editor. Keep the desired text and remove the
  `<<<<<<< local`, `=======` and `>>>>>>> repo` markers. Yurt refuses to save if an
  opening or closing marker remains. Check the middle separator yourself.
  A line of equals signs can also be a heading in your file.

A merge needs the previous version from Git. If Yurt cannot find it,
including for vault files, choose a side or use `e` for text. For binary
files, choose a side with `l` or `r`. Press `e` to open two temporary files
in your editor. **Save the combined text in the file beginning with `local-`.**
Yurt uses that edited file for both sides. Editing only the `repo-` file
has no effect.

With no sync record, Yurt uses timestamps to label files **local newer**,
**repo newer** or **differ** (same time, different contents). You still
choose which copy to keep.

## Profiles

Suppose you want the same shell and editor everywhere, a window manager
only at home and job scripts only on the cluster. Open **Profiles** and
press `e` to create `.yurt` at the root of your repository.

```ini
[terminal]
~/.bashrc
~/.config/nvim/

[desktop]
~/.config/sway/

[hpc]
~/jobs/*.sbatch
```

Use local paths. Start home paths with `~/` and system paths with `/`.
A trailing slash includes a directory's contents. Use `*` within a name
or `**` to span directories. Commit `.yurt` with your files.

On each computer, open **Profiles** before the first **Sync**. Press `l`
to see stored files that match the highlighted profile in the current
mode. Press `h` to go back.
Use **Space** to select one or more profiles. Yurt saves the selection
in that computer's `yurt.conf`, so keep this file local.

| Computer | Setting in `yurt.conf` |
| --- | --- |
| Home | `profiles = terminal desktop` |
| Work | `profiles = terminal` |
| Cluster | `profiles = terminal hpc` |

A file needs to match just one selected profile. **Sync**, including
restore with `R`, skips everything else. Turning a profile off leaves
existing copies in place. Turning off the last one selects no files
(`profiles = -`). Press `a` to return to the default, all files
(`profiles =`), including files outside every profile.

To assign more paths, open **Add files**, highlight a file or mark
several, then press `p`. Choose a profile and confirm with `Enter` and
`y`. This saves the paths in `.yurt`. To store new files, select the
profile on this computer and [add them as usual](#your-first-sync).

Git still transfers the whole repository. Anyone with a clone can read
the paths in `.yurt`. Leave private vault names out of it.

### Different settings in a shared file

Use a [template](#templates) when only a few lines differ. For example,
put this block in the repository copy of `.bashrc`.

```sh
#yurt @hpc
alias jobsme='squeue -u "$USER"'
#yurt
```

Only computers with `hpc` selected get the alias. After switching profiles,
review the diff in **Sync** and press `r` to use the new rendering.
The default all-files setting activates no `@profile` tags.

## Templates

Suppose your laptop needs a larger terminal font than your desktop.
You can keep both settings in one file and still edit the local copy
as usual.

### Choose a computer name

Yurt uses the lowercase hostname without its domain. To choose your own
name, open **Edit config** and set `computer = laptop` on one machine
and `computer = desktop` on the other. Set a name explicitly if your
hostname is `localhost` or invalid. Start with an ASCII letter or digit.
Hyphens and underscores are also allowed after the first character.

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

Inserting a line inside a laptop block keeps it in that block. Adding a
line just after the block normally makes it shared. If you replace one
laptop line with two, both can stay in the laptop block.

For precise control, edit the tags in the repository and review the result
with **Sync**. Once the repository contains a template, Yurt refuses to
merge a second set of tags from the local file.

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
location of each encrypted file. A locked vault appears as a single entry
until you unlock it.

Keep a separate backup of `key.age` and, if you use the vault, `vault.age`.
To use them on a new computer, transfer them privately to its Yurt
configuration directory. Check for an existing key before copying.
Creating a new key with the same passphrase won't unlock old files.

On the **Encryption** screen, press `u` to unlock, `L` to lock or `p` to
change the passphrase on this copy of the key. **Sync** asks for
the passphrase if files are locked. Press Esc to skip them for this review.

### Moving a vault

New vaults store home files relative to your home directory. For example,
`/home/ada/.netrc` becomes `/home/sam/.netrc` when restored by Sam.
System paths such as `/etc/app.conf` stay the same.

**Older vaults store absolute paths.** Before moving one, back up the vault
and key. On the original computer, open **Encryption** and unlock with
`u`. If Yurt shows the old paths notice, press `V` and confirm the home
directory. Conversion rewrites the vault. Use the updated Yurt on both
computers because older versions cannot interpret the new paths.

Ordinary edits leave the older format intact. If you already moved an
unconverted vault, avoid restoring its old home paths in system mode.
Convert it under the original home directory first.

## System files

Run Yurt as your regular user and select **System mode**. Yurt checks your
sudo credentials. The dark red background reminds you that you're working
outside your home directory.

Open **Add files** and browse from `/`. For example, adding
`/etc/pacman.conf` stores it as `root/etc/pacman.conf`. Review system
files with **Sync** in this mode. Choose **User mode** to return to
your home files.

The shortcut `R` switches modes in **Status** and the file browser.
Switching modes resets the browser and clears the selection. During a
missing-file review, the same key restores files. The browser lists
directories with your regular permissions, so some may be inaccessible.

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
If the target is missing, Yurt reports **broken** and leaves the link
alone. On a new computer, create the target and link first. Then review
the file and press `r` to use the repository version.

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
The final directory should contain your files directly, without an extra
`yurt/` inside it. Changing the data directory leaves your configuration,
vault and sync records in their existing locations.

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

### How Sync checks for changes

Suppose you change `font=14` to `font=16`. The file is still the same size,
but your editor updates its modification time. **Sync** reads both copies
and compares them byte for byte. If you change the font back before
syncing, the contents match and there's nothing to review.

By default, Yurt skips that comparison when both the modification time
and size match. For encrypted files, the quick check uses only the time.
For templates, the size can come from a saved local rendering.
If the selected profile names differ from those at the file's last sync,
Yurt checks the contents even when the time and size match.
When Yurt compares contents, it decrypts encrypted copies and renders
templates for this computer first.

If a tool preserves timestamps, a same-size edit can go unnoticed.
Setting `trust_mtime = false` under `[sync]` makes **Sync** compare ordinary
dotfiles even when their time and size match. This setting leaves the quick check
enabled during startup and browsing.

To avoid rereading large files on every sync, the default exceptions
keep the quick check for files over 5 MiB, binary files and files ending
in `.pdf`, `.exe` or `.AppImage`. These files still get a byte comparison
when the quick check finds a difference. The [sample configuration](yurt.conf)
shows how to adjust each exception.

### Why a timestamp changed

During a scan, even before review, Yurt normally copies the
repository's modification time to the local file if their contents match
but their times differ. The next quick check can then skip the file.
Set `mtime_from = none` to leave both times alone.

For keys and settings, run `man yurt`. From the source directory, use
`man -l doc/yurt.1`.
