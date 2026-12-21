<p align="center">
  <img src="assets/logo.svg" alt="rift logo with the Superlogical Rex icon" width="160" height="160">
</p>

<h1 align="center">rift</h1>

<p align="center">
  Side-by-side Git diffs, file comparisons, and a merge editor, right in your terminal.<br>
  With actions for <strong>Superlogical Rex</strong>.
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/LoneWolf38/rift"><img src="https://pkg.go.dev/badge/github.com/LoneWolf38/rift.svg" alt="Go Reference"></a>
  <a href="https://goreportcard.com/report/github.com/LoneWolf38/rift"><img src="https://goreportcard.com/badge/github.com/LoneWolf38/rift" alt="Go Report Card"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.27.3%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27.3+"></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux-lightgrey" alt="Platforms: macOS and Linux">
  <img src="https://img.shields.io/badge/actions%20for-Superlogical%20Rex-d65db1" alt="Actions for Superlogical Rex">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License"></a>
</p>

---

rift shows a file list and the **Before** and **After** sides of each file in your terminal, all driven by one cursor. Like the diff window in JetBrains IDEs, each side shows only its own lines, and a band between the sides joins every change to its counterpart: blue for modified lines, green for added ones, red for deleted ones. When one side has more lines than the other, the bands curve from one side to the other, in the same tint as the lines they join. Each side scrolls on its own with the mouse wheel and the bands follow; moving the cursor brings both sides to it, and `=` lines them up again. `>` and `<` at the ends of the cursor's band copy the change across. Unchanged lines are dimmed and long unchanged stretches are folded. It takes its colors from your terminal's theme, and like `less` or `vim` it gives the terminal back as it was when you press `q`.

- **Review** unstaged changes, staged changes, or any two revisions.
- **Compare** any local files, inside or outside a Git repository.
- **Edit** by copying a block of changes from one side to the other with `h` and `l`, with undo.
- **Resolve** merge, rebase, and cherry-pick conflicts with Local, the merged Result, and Remote side by side, joined by bands, plus Vim-style editing.
- **Launch from Rex** with actions that `rift rex install` adds: Show Changes, Resolve Conflicts, and Compare File Between Revisions.

Git computes every diff, so what you see matches `git diff`, including hunk labels and your Git configuration.

## Contents

- [Requirements](#requirements)
- [Installation](#installation)
- [Shell completion](#shell-completion)
- [Quick start](#quick-start)
- [Rex actions](#rex-actions)
- [Usage](#usage)
- [Keybindings](#keybindings)
- [Copying changes between sides](#copying-changes-between-sides)
- [Resolving conflicts](#resolving-conflicts)
- [Recipes](#recipes)
- [Connector style](#connector-style)
- [Exit status](#exit-status)
- [Troubleshooting](#troubleshooting)
- [Development](#development)
- [License](#license)

## Requirements

| Tool | Version | Why |
| --- | --- | --- |
| Rex | Optional | For the actions that `rift rex install` adds |
| Git | Any recent version | Computes diffs and reads the index |
| Go | 1.27.3 or newer | Builds rift |

rift runs in any terminal with true color on macOS and Linux. It also builds for Windows, and `rift rex install` has Windows actions, but Windows hasn't been tested yet.

## Installation

### With `go install`

```sh
go install github.com/LoneWolf38/rift@latest
```

This places the `rift` binary in Go's binary directory. Two unrelated tools also install a `rift` command (a macOS window manager and an agent workspace tool); if you use one, whichever comes first in your `PATH` wins. Add that directory to your `PATH` if it isn't there already:

```sh
# bash or zsh: add this line to ~/.bashrc or ~/.zshrc
export PATH="$(go env GOPATH)/bin:$PATH"
```

### From source

```sh
git clone https://github.com/LoneWolf38/rift.git
cd rift
go install .
```

### Check the installation

```sh
rift --version
rift --help
```

### Update or remove

```sh
go install github.com/LoneWolf38/rift@latest   # update to the newest version
rift rex uninstall                               # remove the Rex actions, if you installed them
rm "$(go env GOPATH)/bin/rift"                  # uninstall
```

### Coming from rexdiff

rift was called rexdiff. Remove the old binary with `rm "$(go env GOPATH)/bin/rexdiff"`. If you set up the old Rex action by hand, delete `rexdiff.lua` and its `require("rexdiff")` line from your Rex config; `rift rex install` points them out.

## Shell completion

rift completes its commands, flags, and branch names for `--rev`.

```sh
rift completion bash > ~/.local/share/bash-completion/completions/rift   # bash
rift completion zsh > "${fpath[1]}/_rift"                                 # zsh
rift completion fish > ~/.config/fish/completions/rift.fish               # fish
```

Run `rift completion SHELL --help` for other setups.

## Quick start

Inside a Git repository with some edits:

```sh
rift diff
```

Move with `j` and `k`, jump between changes with `]` and `[`, and between files with `}` and `{`. Press `q` to close.

## Rex actions

In Rex, install rift's actions once:

```sh
rift rex install
```

This copies the actions into the `rift` folder of your Rex config folder, adds `require("rift")` to the end of `init.lua` (saving `init.lua.bak` first), and reloads Rex's config. The config folder is the one Rex uses: the folder of `$REX_CONFIG` when it's set, otherwise `$XDG_CONFIG_HOME/rex` or `~/.config/rex` on macOS and Linux, and `%AppData%\rex` on Windows.

| Action | What it does |
| --- | --- |
| **rift: Show Changes** | Shows the Git changes of the focused terminal's repository. It asks whether you want unstaged or staged changes when there are both. |
| **rift: Resolve Conflicts** | Opens the merge editor for that repository. |
| **rift: Compare File Between Revisions…** | Pick a tracked file and two branches, tags, or revisions, then see that file's diff. |

Each action works on the Git repository of the focused terminal and opens rift in a split below it, starting in the terminal's folder. The split closes when you quit rift; if rift fails, it shows the error and waits for Enter. To open rift in a new tab instead, add this line after `require("rift")`:

```lua
require("rift.core").open_in = "window"
```

Run `rift rex install` again after updating rift to update the actions. It shows what it would change with `--dry-run`, and refuses to overwrite action files you edited unless you add `--force`. `--platform windows` or `--platform unix` installs the other system's actions, for example to prepare a config for another machine. `rift rex uninstall` removes the actions and the `require` line.

## Usage

```text
rift diff  [--cached | --rev OLD NEW | --no-index] [OLD NEW...] [-- PATH...]
rift merge [-- FILE]
rift rex install | uninstall [--dry-run] [--force]
```

Bare `rift` prints help.

| Situation | Command | Before | After |
| --- | --- | --- | --- |
| Edits you haven't staged | `rift diff` | Index (staged) | Working file |
| What you're about to commit | `rift diff --cached` | `HEAD` | Index |
| Only some paths | `rift diff -- src/ README.md` | depends on mode | depends on mode |
| Two revisions | `rift diff --rev OLD NEW` | `OLD` | `NEW` |
| Two or more local files | `rift diff OLD NEW [NEW...]` | `OLD` | Each `NEW` |
| Two files, status code for scripts | `rift diff --no-index -- OLD NEW` | `OLD` | `NEW` |
| Merge, rebase, or cherry-pick conflicts | `rift merge [-- FILE]` | see [Resolving conflicts](#resolving-conflicts) | |

### Review working-tree changes

```sh
rift diff               # unstaged changes to tracked files
rift diff --cached      # staged changes
rift diff -- src/       # limit either one to paths
```

Changes are read when the viewer opens. Binary, unmerged, and metadata-only changes such as a mode change or rename appear in the file list with a summary.

### Compare revisions

```sh
rift diff --rev HEAD~1 HEAD            # what the last commit changed
rift diff --rev v1.4.0 v1.5.0 -- api/  # a release, limited to api/
rift diff --rev origin/main HEAD       # your branch against origin/main
```

`--rev` compares the two snapshots exactly as they are. It uses commits and refs already in your local repository, including remote-tracking refs such as `origin/main`; run `git fetch` first if you need newer ones. To see only what a branch added since it split off, as a pull request shows it, pass the merge base: `rift diff --rev "$(git merge-base main feature)" feature`.

### Compare local files

```sh
rift diff old.txt new.txt
rift diff base.conf staging.conf production.conf
rift diff ./-weird-name.txt other.txt     # use ./ for names that start with a dash
```

This works from any directory, inside or outside a Git repository. The first file stays in **Before**. The file list shows each remaining file in argument order, and selecting one shows it in **After**. Identical files stay in the list and show **Files are identical**.

## Keybindings

### Diff viewer

| Key | Action |
| --- | --- |
| `j` / `k`, ↓ / ↑ | Move the cursor |
| Page Down / Page Up, Ctrl+D / Ctrl+U | Move a page |
| `g` / `G` | First / last row |
| `]` / `[` | Next / previous change |
| `}` / `{` | Next / previous file |
| `l` or `>` | Copy the change under the cursor from Before to After |
| `h` or `<` | Copy the change under the cursor from After to Before |
| `u` | Undo the latest copy |
| `=` | Line the two sides up again at the cursor |
| ← / → | Scroll both sides sideways |
| Tab | Switch between the file list and the diff (`j`/`k` then pick a file) |
| `q`, Esc, Ctrl+C | Close the viewer |

| Mouse | Action |
| --- | --- |
| Click a file | Show it |
| Click a line | Move the cursor there |
| Click `>` or `<` | Copy the change under the cursor toward the side it points to |
| Scroll wheel | Over Before or After, scroll just that side; over the connectors, scroll both; over the file list, scroll it |

### Merge editor

| Key | Action |
| --- | --- |
| ↑ / ↓, Enter | Select and open a file from the picker |
| `j` / `k`, PgUp / PgDn, `g` / `G` | Scroll all three columns (while reviewing) |
| Scroll wheel | Over a column, scroll just that column; over a strip, scroll the two columns beside it |
| `=` | Bring Local and Remote level with Result's top line |
| `]` / `[`, or click a conflict | Next / previous conflict, or that one |
| `1` / `2` / `3` | Take Local / Remote / both (Local first) |
| `u` | Undo the latest choice, or the latest edit in Normal mode |
| `f` | Back to the list of unmerged files |
| `e` | Edit Result in Normal mode |
| `h` `j` `k` `l` | Move left / down / up / right (Normal mode) |
| `w` / `b` / `e` | Next word / previous word / end of word (Normal mode) |
| `0` / `^` / `$` | Start of line / first nonblank character / end of line |
| `gg` / `G` | First / last visible line |
| `i` / `a`, `I` / `A` | Insert before / after the cursor, or at the line's first nonblank character / end |
| `o` / `O` | Open a line below / above and insert |
| `x` / `dd` / `D` | Delete a character / the line / the rest of the line |
| Esc | Insert → Normal, then Normal → conflict review |
| Ctrl+S, then `y` | Complete the merge and stage the file |
| `q`, Ctrl+C | Close, asking before discarding a draft (in Insert mode, use Ctrl+C) |

## Copying changes between sides

Put the cursor on a change with `j`, `k`, `]`, or a click. `>` appears at the Before end of its band when After can be written, and `<` at the After end when Before can. `l` (or `>`) copies that whole block of changed lines from Before over After, and `h` (or `<`) copies After over Before. The file is saved right away, the diff refreshes, and the cursor moves on to the next change. `u` restores the file as it was before the latest copy, unless something else has changed it since.

| Comparison | `l` writes | `h` writes |
| --- | --- | --- |
| `rift diff OLD NEW…`, `--no-index` | `NEW` | `OLD` |
| `rift diff` (unstaged changes) | The working file, which discards that change | Not available |
| `--cached`, `--rev` | Not available | Not available |

- **Git's index is never changed.** In an unstaged review, `l` discards just that block of your working changes, so it's a block-level `git restore` with undo.
- **The footer** shows `l >` and `h <` when the current file can be edited.
- **Safety checks:** each copy keeps the file's line endings and final newline. Before saving, rift checks that the file still matches what's on screen, and refuses with *File changed on disk* if it doesn't.

## Resolving conflicts

```sh
rift merge                         # pick from all unmerged files
rift merge -- src/report.go        # open one file directly
```

**Local** is on the left, **Remote** on the right, and the merged **Result** in the middle, drawn like the diff viewer: one header row with each column's name, changed lines tinted with a bar beside their number, bands between the columns, and the footer with the conflict count and keys. Result starts from the working file, including any edits you already made.

- **Each column scrolls on its own**, without filler rows, so they drift apart and the bands bend from each change on Local or Remote to where it ended up in Result. `]` / `[` brings all three to a conflict, and `=` lines Local and Remote up with Result. Where a column has no lines in a change, the line above gets a colored underline.
- **Colors:** on Local and Remote, green is that side's own change, blue a line Result took from the other side, and red a line Result dropped. In Result, blue is a changed line, green an added line or a resolved conflict, and amber an open conflict, which shows the base's lines and has outlined bands to both sides.
- **The selected conflict** gets `>` where its band leaves Local and `<` where it leaves Remote. Click `>` (or press `1`) to take Local, `<` (or `2`) to take Remote.
- **Changed words** are highlighted against the base.

1. Select a conflict with `]` / `[` or a click.
2. Take **Local** (`1`), **Remote** (`2`), or **both** (`3`). `u` reverses the latest choice until you make another edit.
3. To write your own version, press `e`: Result shows the conflict's alternatives to edit. Change the text, then press `3` (**Keep Edited Block**).
4. When the header shows *All conflicts resolved*, press Ctrl+S, then `y`. This saves and stages only that file.
5. Close the editor and continue in Git: `git merge --continue`, `git rebase --continue`, or `git cherry-pick --continue`.

> [!NOTE]
> Local and Remote follow Git's index stages 2 ("ours") and 3 ("theirs"). In a merge, **Local** is your branch. In a **rebase** they swap: **Local** is the branch you are rebasing onto, and **Remote** is your commit being replayed.

The editor handles regular UTF-8 text conflicts, including add/add, with Git's standard, `diff3`, or `zdiff3` markers. For binary files, symlinks, submodules, and modify/delete conflicts, the picker explains why you need another tool. If staging fails after the save, fix the problem and press Ctrl+S again; the editor rechecks the file and index first.

## Recipes

**Review before committing**

```sh
rift diff            # what's still unstaged
git add -p
rift diff --cached   # exactly what the commit will contain
```

**Throw away part of your edits, block by block**

```sh
rift diff -- src/handler.go   # put the cursor on a block, press l; u brings it back
```

**Review a teammate's branch like a pull request**

```sh
git fetch origin
rift diff --rev "$(git merge-base origin/main origin/feature/login)" origin/feature/login
```

**See what a release changed in one directory**

```sh
rift diff --rev v1.4.0 v1.5.0 -- api/
```

**Sync config files across environments**

```sh
rift diff base.yaml staging.yaml production.yaml   # h and l copy blocks either way
```

**Resolve a rebase**

```sh
git rebase main            # stops with conflicts
rift merge              # resolve and stage each file
git rebase --continue
```

**Use it in a script**

```sh
if ! rift diff --no-index -- expected.txt actual.txt; then
  echo "files differ"
fi
```

## Connector style

Each band is filled with the same tint as the lines it joins, so a change's color runs from one side, through the strip, to the other. In terminals with the Kitty graphics protocol, such as Rex and Kitty, the strip is drawn as an image, so the bands have smooth, anti-aliased curves. Elsewhere, including inside tmux, the bands are built from block characters shaped to an eighth of a cell. The row above an addition or deletion gets a thin colored line under it on the side that lacks those lines. To pick the style yourself, set `RIFT_CONNECTORS`:

| Value | Look |
| --- | --- |
| `image` (default) | An image with anti-aliased bands, or `fill` when the terminal can't show images |
| `fill` | Tinted bands with eighth-cell edges, made of characters |
| `braille` | Tinted bands outlined in braille dots |
| `blocks` | Tinted bands with half-cell steps |

```sh
export RIFT_CONNECTORS=fill
```

## Configuration

rift reads `~/.config/rift/config` (or `$XDG_CONFIG_HOME/rift/config`, `%AppData%\rift\config` on Windows, or the file in `$RIFT_CONFIG`). It's written like [Ghostty's config](https://ghostty.org/docs/config): one `key = value` per line, `#` comments, and keys such as `palette` and `keybind` repeated as often as you like. Without a config, rift takes every color from your terminal's theme.

```ini
# ~/.config/rift/config
theme = light:Paper,dark:Night   # or just: theme = Night
background = #1e1e2e
palette = 4=#89b4fa
added-color = #a6e3a1
connectors = fill

keybind = ctrl+n=next
keybind = ctrl+p=previous
keybind = n=unbind
```

| Key | Value |
| --- | --- |
| `theme` | A theme file in `~/.config/rift/themes/` (or an absolute path), or `light:NAME,dark:NAME` to follow the terminal's light or dark mode. The config's own colors win over the theme's. |
| `background`, `foreground` | The terminal's colors while rift runs; rift sets them on start and restores yours on exit. Tints are blended against `background`. |
| `palette` | `N=COLOR` for ANSI color 0–15. rift builds its colors from these: blue for changes, green for additions, red for deletions, yellow for conflicts. |
| `added-color`, `deleted-color`, `modified-color`, `conflict-color` | Set those four directly instead. |
| `selection-background` | The cursor row in the diff viewer. |
| `connectors` | `image`, `fill`, `braille` or `blocks`, as for `RIFT_CONNECTORS`, which wins when set. |
| `keybind` | `TRIGGER=ACTION`, `TRIGGER=unbind`, or `clear` to drop every default. |
| `config-file` | Read another file here; a leading `?` makes it optional. |

Colors are `#rrggbb`, `rrggbb`, `#rgb`, or a basic name such as `orange`. A theme file uses the same color keys, so a Ghostty theme's `background`, `foreground`, and `palette` lines work as they are.

**Keybinds** use Ghostty's trigger names (`ctrl+shift+up`, `page_down`, `bracket_left`) as well as plain keys. An action can have several triggers; binding a new one keeps the defaults, so unbind those you want free. They apply in the diff viewer and while reviewing in the merge editor; editing Result keeps its Vim keys. Actions shared by both, such as `next`, `move_down`, `undo`, and `align`, work in each.

```sh
rift config path            # where rift looks
rift config validate        # report mistakes, with line numbers
rift config list-keybinds   # every action and its keys under your config
```

Mistakes never stop rift: the first one shows in the footer, and `rift config validate` lists them all.

## Exit status

| Status | Meaning |
| --- | --- |
| `0` | The viewer closed normally, or there was nothing to show (`No changes.` / `No unmerged files.`) |
| `1` | An error, or with `--no-index`, the files differ |
| `2` | Invalid arguments |

## Troubleshooting

| Message | What to do |
| --- | --- |
| `unknown flag: --inline` / `--session` | rift always runs in the current terminal now. Drop the flag. |
| `… was changed since rift installed it` | You edited an installed action file. Save your changes elsewhere, then rerun with `--force`. |
| `unknown command "commit"` / `"compare"` | These were replaced by `rift diff --rev OLD NEW`. |
| `No changes.` | Nothing differs for this mode. Try `diff --cached`, or check the path filter. |
| `open Git repository: …` | Run Git modes inside a repository, or use `rift diff OLD NEW` for plain files. |
| *File changed on disk* | The file was edited outside rift after the viewer opened. Close and reopen rift. |

## Development

The Makefile wraps the usual tasks; `make help` lists them all.

```sh
make build              # bin/rift, with the version from git describe
make install            # install rift into Go's bin directory
make test               # unit tests (make test TESTFLAGS='-run TestMerge -v')
make test-race          # tests with the race detector
make cover              # tests with a coverage summary (make cover-html to browse it)
make check              # gofmt check, go vet, staticcheck if installed, and tests
make release            # check, then archives for macOS, Linux and Windows plus checksums.txt in dist/
make run ARGS='diff --cached'
```

`make release VERSION=v1.2.0` sets the version; otherwise it comes from `git describe`. `make release-snapshot` builds the archives without running the checks, and `PLATFORMS='linux/amd64'` limits the targets.

To try it, change a tracked file in a Git checkout, run `make install`, and then run `rift diff -- path/to/file`. Stage the change and repeat with `rift diff --cached`. See [AGENTS.md](AGENTS.md) for project conventions.

## License

[MIT](LICENSE) © 2026 LoneWolf38

Rex and the Rex icon belong to Superlogical.
