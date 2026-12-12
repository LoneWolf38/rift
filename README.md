# rexdiff

Review Git changes and compare local files in a floating layer in the current Rex tab. The layer is centered and covers 90% of the tab’s width and height. Before and After are separate panes with aligned lines, syntax colors, and line and word highlights. Use the Files pane to switch comparisons.

## Install

Build with Go 1.27.3 or newer. Have Git and a local Rex server available, and put Go's binary directory on your `PATH`.

```sh
go install .
```

## Interactive viewer

Compare local files from any directory, including outside a Git repository.

```sh
rexdiff diff old.txt new.txt
rexdiff diff old.txt new.txt "another version.txt"
rexdiff diff --session my-session old.txt new.txt
```

The first file stays in Before. The Files pane lists each remaining file in argument order. Select one to compare it with the first file in After. Identical files stay in the list and show **Files are identical**. Both panes scroll together, and long stretches of unchanged lines are folded around the edits. Use a path such as `./-new.txt` for a filename that begins with a dash.

Run these from a Rex terminal in the repository you want to review.

```sh
rexdiff                               # Unstaged changes to tracked files
rexdiff --cached                      # Staged changes
rexdiff -- src/                       # Limit the comparison to a path
rexdiff --session my-session           # Use an explicit Rex session
```

Repository comparisons open Files, Before, and After inside the floating layer. Changes are read when you open the viewer. The optional `diff` subcommand also works. Binary, unmerged, and metadata-only changes appear in the file list with a summary.

Click a file to switch both sides. Scroll either code pane to move both panes together, or click **Prev Hunk** and **Next Hunk** to jump between change groups.

| Key | Action |
| --- | --- |
| ↑ / ↓ or `k` / `j` | Select a file in Files or scroll both diff panes |
| Page Up / Page Down | Move a page |
| ← / → or `h` / `l` | Scroll the focused diff pane horizontally |
| `[` / `]` | Previous / next hunk |
| Tab / Shift+Tab | Switch Rex pane |
| `q`, Esc, or Ctrl+C | Close the floating diff |

`rexdiff --no-index -- OLD NEW` opens just Before and After and returns status 1 after you close the viewer if the files differ.

## Review commits and branches

```sh
rexdiff commit                                    # Show HEAD's changes
rexdiff commit v1.2 -- src/                        # Review a tagged commit for a path
rexdiff compare origin/main                        # Review the current branch from its common ancestor
rexdiff compare main feature --session my-session  # Review feature against main in Rex
rexdiff --rev main feature                         # Compare the two snapshots directly
```

`commit` compares a commit with its first parent and shows every file as an addition for a root commit. `compare` compares the common ancestor with the tip, which defaults to `HEAD`. It excludes changes made only on the base branch since the branches diverged.

Both commands use commits and refs already available in your local Git repository, including remote-tracking refs such as `origin/main`. Both accept `--session SESSION` and path filters after `--`.

## Resolve merge conflicts

```sh
rexdiff merge
rexdiff merge -- src/report.go
rexdiff merge --session my-session -- src/report.go
```

Open an unmerged file from the picker or pass its path relative to the current directory. Incoming and Current sit above the editable Result. Result starts with the working file, including any edits you already made. Current and Incoming follow Git’s index stages 2 and 3, including during a rebase or cherry-pick.

Click a file to open it. Incoming and Current show their full source files by default and jump to the highlighted change when you select a conflict in Result. Result shows the Current lines in red and Incoming lines in green with Git markers hidden. Use **Conflict Excerpt** to isolate the alternatives. Use **Accept Incoming**, **Accept Current**, or **Accept Both** to apply a choice. **Undo Choice** restores the latest automatic choice until you make another edit. Use **Edit Result** to change the text, then **Keep Edited Block** to resolve the selected conflict with the edited lines. When the conflict count reaches zero, use **Complete Merge**, then **Stage File**.

| Key | Action |
| --- | --- |
| ↑ / ↓, Enter | Select and open a conflict file from the picker |
| `[` / `]` | Previous / next conflict |
| `1` / `2` / `3` | Accept Current / Incoming / both in Current-then-Incoming order |
| `u` | Undo the latest choice in review or the latest edit in Normal mode |
| `v` | Toggle the side panes between conflict excerpts and full sources |
| `e` | Enter Normal mode in Result |
| `h` / `j` / `k` / `l` | Move left / down / up / right in Normal mode |
| `w` / `b` / `e` | Move by word in Normal mode |
| `0` / `^` / `$` | Move to the start / first nonblank character / end of the line |
| `gg` / `G` | Jump to the first / last visible line |
| `i` / `a`, `I` / `A` | Insert before / after the cursor, or at the first nonblank character / end of the line |
| `o` / `O` | Open a line below / above and enter Insert mode |
| `x` / `dd` / `D` | Delete the character / line / rest of the line in Normal mode |
| Esc | Return from Insert to Normal, or from Normal to merge review |
| Tab / Shift+Tab | Switch panes. In Insert mode, Tab inserts a tab |
| Ctrl+T | Switch panes from any mode |
| Ctrl+S, then `y` | Confirm completion and stage the file |
| `q` or Ctrl+C | Close the merge editor, prompting before discarding a draft. In Insert mode, use Ctrl+C |

The merge editor supports regular UTF-8 text conflicts, including add/add, with Git’s standard, diff3, or zdiff3 markers. The picker explains when a conflict requires another tool, such as for binary files, symlinks, submodules, or modify/delete conflicts.

**Complete Merge** saves and stages only the selected file. If staging fails after the save, press Ctrl+S to retry after addressing the error. The editor rechecks the file and index before staging. Continue the merge, rebase, or cherry-pick separately in Git.
