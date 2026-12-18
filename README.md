<p align="center">
  <img src="assets/logo.svg" alt="rexdiff logo with the Superlogical Rex icon" width="160" height="160">
</p>

<h1 align="center">rexdiff</h1>

<p align="center">
  Side-by-side Git diffs, file comparisons, and a merge editor for <strong>Superlogical Rex</strong>.<br>
  They open in a floating layer in your Rex terminal.
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/LoneWolf38/rexdiff"><img src="https://pkg.go.dev/badge/github.com/LoneWolf38/rexdiff.svg" alt="Go Reference"></a>
  <a href="https://goreportcard.com/report/github.com/LoneWolf38/rexdiff"><img src="https://goreportcard.com/badge/github.com/LoneWolf38/rexdiff" alt="Go Report Card"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.27.3%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27.3+"></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux-lightgrey" alt="Platforms: macOS and Linux">
  <img src="https://img.shields.io/badge/built%20for-Superlogical%20Rex-d65db1" alt="Built for Superlogical Rex">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License"></a>
</p>

---

rexdiff opens a centered layer over 90% of your current Rex tab with a file list and the **Before** and **After** sides of each file, all driven by one cursor. Lines stay aligned, a blue border marks lines leaving Before, a green border marks lines going into After, and `<` and `>` between the sides copy a change across. Unchanged lines are dimmed and long unchanged stretches are folded. It uses the colors of your Rex theme, and it closes and leaves your tab as it was when you press `q`. Outside Rex it runs right in your terminal.

- **Review** unstaged changes, staged changes, or any two revisions.
- **Compare** any local files, inside or outside a Git repository.
- **Edit** by copying a block of changes from one side to the other with `h` and `l`, with undo.
- **Resolve** merge, rebase, and cherry-pick conflicts in a three-pane editor with Vim-style editing.

Git computes every diff, so what you see matches `git diff`, including hunk labels and your Git configuration.

## Contents

- [Requirements](#requirements)
- [Installation](#installation)
- [Shell completion](#shell-completion)
- [Quick start](#quick-start)
- [Usage](#usage)
- [Keybindings](#keybindings)
- [Copying changes between sides](#copying-changes-between-sides)
- [Resolving conflicts](#resolving-conflicts)
- [Recipes](#recipes)
- [Exit status](#exit-status)
- [Troubleshooting](#troubleshooting)
- [Development](#development)
- [License](#license)

## Requirements

| Tool | Version | Why |
| --- | --- | --- |
| Rex | A running Rex server | Floating layers, and the merge editor's panes |
| Git | Any recent version | Computes diffs and reads the index |
| Go | 1.27.3 or newer | Builds rexdiff |

rexdiff runs on macOS and Linux. Run it from a terminal inside Rex, which sets `REX_SERVER` and `REX_BLOCK`, or target a session with `--session`. Outside Rex, `rexdiff diff` runs in the current terminal; `rexdiff merge` needs Rex.

## Installation

### With `go install`

```sh
go install github.com/LoneWolf38/rexdiff@latest
```

This places the `rexdiff` binary in Go's binary directory. Add that directory to your `PATH` if it isn't there already:

```sh
# bash or zsh: add this line to ~/.bashrc or ~/.zshrc
export PATH="$(go env GOPATH)/bin:$PATH"
```

### From source

```sh
git clone https://github.com/LoneWolf38/rexdiff.git
cd rexdiff
go install .
```

### Check the installation

```sh
rexdiff --version
rexdiff --help
```

### Update or remove

```sh
go install github.com/LoneWolf38/rexdiff@latest   # update to the newest version
rm "$(go env GOPATH)/bin/rexdiff"                  # uninstall
```

## Shell completion

rexdiff completes its commands, flags, and branch names for `--rev`.

```sh
rexdiff completion bash > ~/.local/share/bash-completion/completions/rexdiff   # bash
rexdiff completion zsh > "${fpath[1]}/_rexdiff"                                 # zsh
rexdiff completion fish > ~/.config/fish/completions/rexdiff.fish               # fish
```

Run `rexdiff completion SHELL --help` for other setups.

## Quick start

In a Rex terminal, inside a Git repository with some edits:

```sh
rexdiff diff
```

Move with `j` and `k`, jump between changes with `]` and `[`, and between files with `}` and `{`. Press `q` to close.

## Usage

```text
rexdiff diff  [--cached | --rev OLD NEW | --no-index] [--inline] [OLD NEW...] [-- PATH...]
rexdiff merge [-- FILE]
```

Both commands accept `--session SESSION`. Bare `rexdiff` prints help.

| Situation | Command | Before | After |
| --- | --- | --- | --- |
| Edits you haven't staged | `rexdiff diff` | Index (staged) | Working file |
| What you're about to commit | `rexdiff diff --cached` | `HEAD` | Index |
| Only some paths | `rexdiff diff -- src/ README.md` | depends on mode | depends on mode |
| Two revisions | `rexdiff diff --rev OLD NEW` | `OLD` | `NEW` |
| Two or more local files | `rexdiff diff OLD NEW [NEW...]` | `OLD` | Each `NEW` |
| Two files, status code for scripts | `rexdiff diff --no-index -- OLD NEW` | `OLD` | `NEW` |
| Merge, rebase, or cherry-pick conflicts | `rexdiff merge [-- FILE]` | see [Resolving conflicts](#resolving-conflicts) | |

### Review working-tree changes

```sh
rexdiff diff               # unstaged changes to tracked files
rexdiff diff --cached      # staged changes
rexdiff diff -- src/       # limit either one to paths
```

Changes are read when the viewer opens. Binary, unmerged, and metadata-only changes such as a mode change or rename appear in the file list with a summary.

### Compare revisions

```sh
rexdiff diff --rev HEAD~1 HEAD            # what the last commit changed
rexdiff diff --rev v1.4.0 v1.5.0 -- api/  # a release, limited to api/
rexdiff diff --rev origin/main HEAD       # your branch against origin/main
```

`--rev` compares the two snapshots exactly as they are. It uses commits and refs already in your local repository, including remote-tracking refs such as `origin/main`; run `git fetch` first if you need newer ones. To see only what a branch added since it split off, as a pull request shows it, pass the merge base: `rexdiff diff --rev "$(git merge-base main feature)" feature`.

### Compare local files

```sh
rexdiff diff old.txt new.txt
rexdiff diff base.conf staging.conf production.conf
rexdiff diff ./-weird-name.txt other.txt     # use ./ for names that start with a dash
```

This works from any directory, inside or outside a Git repository. The first file stays in **Before**. The file list shows each remaining file in argument order, and selecting one shows it in **After**. Identical files stay in the list and show **Files are identical**.

### Choose where it opens

By default rexdiff opens over the tab of the terminal you run it from. To open it in another session, or right in the current terminal instead of a Rex layer:

```sh
rexdiff diff --session my-session
rexdiff diff --inline
```

Outside Rex, the viewer always runs in the current terminal.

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
| ← / → | Scroll both sides sideways |
| Tab | Switch between the file list and the diff (`j`/`k` then pick a file) |
| `q`, Esc, Ctrl+C | Close the viewer |

| Mouse | Action |
| --- | --- |
| Click a file | Show it |
| Click a line | Move the cursor there |
| Click `<` or `>` | Copy the change under the cursor to that side |
| Scroll wheel | Scroll the diff or the file list |

### Merge editor

| Key | Action |
| --- | --- |
| ↑ / ↓, Enter | Select and open a file from the picker |
| `]` / `[` | Next / previous conflict |
| `1` / `2` / `3` | Accept Current / Incoming / both (Current first) |
| `u` | Undo the latest choice, or the latest edit in Normal mode |
| `v` | Switch the side panes between conflict excerpts and full files |
| `e` | Edit Result in Normal mode |
| `h` `j` `k` `l` | Move left / down / up / right (Normal mode) |
| `w` / `b` / `e` | Next word / previous word / end of word (Normal mode) |
| `0` / `^` / `$` | Start of line / first nonblank character / end of line |
| `gg` / `G` | First / last visible line |
| `i` / `a`, `I` / `A` | Insert before / after the cursor, or at the line's first nonblank character / end |
| `o` / `O` | Open a line below / above and insert |
| `x` / `dd` / `D` | Delete a character / the line / the rest of the line |
| Esc | Insert → Normal, then Normal → conflict review |
| Tab / Shift+Tab | Switch panes (in Insert mode, Tab inserts a tab) |
| Ctrl+T | Switch panes from any mode |
| Ctrl+S, then `y` | Complete the merge and stage the file |
| `q`, Ctrl+C | Close, asking before discarding a draft (in Insert mode, use Ctrl+C) |

## Copying changes between sides

Put the cursor on a change with `j`, `k`, `]`, or a click. `>` appears between the sides when After can be written, and `<` when Before can. `l` (or `>`) copies that whole block of changed lines from Before over After, and `h` (or `<`) copies After over Before. The file is saved right away, the diff refreshes, and the cursor moves on to the next change. `u` restores the file as it was before the latest copy, unless something else has changed it since.

| Comparison | `l` writes | `h` writes |
| --- | --- | --- |
| `rexdiff diff OLD NEW…`, `--no-index` | `NEW` | `OLD` |
| `rexdiff diff` (unstaged changes) | The working file, which discards that change | Not available |
| `--cached`, `--rev` | Not available | Not available |

- **Git's index is never changed.** In an unstaged review, `l` discards just that block of your working changes, so it's a block-level `git restore` with undo.
- **The footer** shows `l >` and `h <` when the current file can be edited.
- **Safety checks:** each copy keeps the file's line endings and final newline. Before saving, rexdiff checks that the file still matches what's on screen, and refuses with *File changed on disk* if it doesn't.

## Resolving conflicts

```sh
rexdiff merge                         # pick from all unmerged files
rexdiff merge -- src/report.go        # open one file directly
rexdiff merge --session my-session -- src/report.go
```

**Incoming** and **Current** sit above the editable **Result**. Result starts from the working file, including any edits you already made, and shows Current lines in red and Incoming lines in green with Git's markers hidden.

1. Select a conflict in Result. The side panes jump to the matching change. Press `v` or **Conflict Excerpt** to see just the alternatives.
2. Choose **Accept Current** (`1`), **Accept Incoming** (`2`), or **Accept Both** (`3`). **Undo Choice** (`u`) reverses the latest automatic choice until you make another edit.
3. To write your own version, press **Edit Result** (`e`), change the text, then **Keep Edited Block**.
4. When the conflict count reaches zero, press **Complete Merge** and then **Stage File** (or Ctrl+S, then `y`). This saves and stages only that file.
5. Close the editor and continue in Git: `git merge --continue`, `git rebase --continue`, or `git cherry-pick --continue`.

> [!NOTE]
> Current and Incoming follow Git's index stages 2 ("ours") and 3 ("theirs"). In a merge, **Current** is your branch. In a **rebase** they swap: **Current** is the branch you are rebasing onto, and **Incoming** is your commit being replayed.

The editor handles regular UTF-8 text conflicts, including add/add, with Git's standard, `diff3`, or `zdiff3` markers. For binary files, symlinks, submodules, and modify/delete conflicts, the picker explains why you need another tool. If staging fails after the save, fix the problem and press Ctrl+S again; the editor rechecks the file and index first.

## Recipes

**Review before committing**

```sh
rexdiff diff            # what's still unstaged
git add -p
rexdiff diff --cached   # exactly what the commit will contain
```

**Throw away part of your edits, block by block**

```sh
rexdiff diff -- src/handler.go   # put the cursor on a block, press l; u brings it back
```

**Review a teammate's branch like a pull request**

```sh
git fetch origin
rexdiff diff --rev "$(git merge-base origin/main origin/feature/login)" origin/feature/login
```

**See what a release changed in one directory**

```sh
rexdiff diff --rev v1.4.0 v1.5.0 -- api/
```

**Sync config files across environments**

```sh
rexdiff diff base.yaml staging.yaml production.yaml   # h and l copy blocks either way
```

**Resolve a rebase**

```sh
git rebase main            # stops with conflicts
rexdiff merge              # resolve and stage each file
git rebase --continue
```

**Use it in a script**

```sh
if ! rexdiff diff --no-index -- expected.txt actual.txt; then
  echo "files differ"
fi
```

## Exit status

| Status | Meaning |
| --- | --- |
| `0` | The viewer closed normally, or there was nothing to show (`No changes.` / `No unmerged files.`) |
| `1` | An error, or with `--no-index`, the files differ |
| `2` | Invalid arguments |

## Troubleshooting

| Message | What to do |
| --- | --- |
| `REX_SERVER is unset (run from a Rex terminal)` | `rexdiff merge` needs Rex. Run it from a terminal inside Rex. |
| `run from a Rex terminal or pass --session` | `REX_BLOCK` isn't set in this shell. Pass `--session NAME`. |
| `timed out waiting for the Rex panes` | The merge editor's panes didn't connect within 12 seconds. Check that the Rex server is responsive (`rex ls`) and try again. |
| `unknown command "commit"` / `"compare"` | These were replaced by `rexdiff diff --rev OLD NEW`. |
| `No changes.` | Nothing differs for this mode. Try `diff --cached`, or check the path filter. |
| `open Git repository: …` | Run Git modes inside a repository, or use `rexdiff diff OLD NEW` for plain files. |
| *File changed on disk* | The file was edited outside rexdiff after the viewer opened. Close and reopen rexdiff. |

## Development

```sh
go build ./...    # compile
go test ./...     # run the tests
go vet ./...      # static checks
go fmt ./...      # format
go run . --help   # try the CLI without a Rex session
```

To try it, change a tracked file in a Git checkout, run `go install .`, and then run `rexdiff diff -- path/to/file` in Rex, or add `--inline` anywhere. Stage the change and repeat with `rexdiff diff --cached`. See [AGENTS.md](AGENTS.md) for project conventions.

## License

[MIT](LICENSE) © 2026 LoneWolf38

Rex and the Rex icon belong to Superlogical.
