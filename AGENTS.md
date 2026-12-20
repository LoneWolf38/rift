# Repository Guidelines

## Project Structure

`rift` is a Go command that shows Git diffs and resolves merge conflicts in the terminal, with Lua actions for Rex. Everything lives in the root `main` package so `go install github.com/LoneWolf38/rift@latest` keeps working.

- `main.go`: entry point. It runs the CLI and maps errors to exit codes. Under `RIFT_ACTION` (set by the Rex actions) it always exits 0 and waits for Enter after an error.
- `cli.go`: the Cobra commands, `diff`, `merge`, and `rex install`/`rex uninstall`. Keep new commands here, built from constructors with `RunE`.
- `diff.go`, `diff_apply.go`: run `git diff`, parse patches, and copy blocks between sides.
- `ui_*.go`: the diff viewer, one Bubble Tea program that runs in the current terminal.
- `merge_*.go`, `pane*.go`: the merge editor, also one Bubble Tea program. `merge_app.go` runs it from one `mergeController`; `merge_layout.go` aligns Local, Result and Remote from Git diffs against the merge base, and `merge_columns.go` draws the three columns and their bands. `ui_bands.go` draws bands as Kitty images for both programs.
- `pane_theme.go`: builds every color from the terminal's reported theme, under the config's colors.
- `config.go`: reads the Ghostty-style `~/.config/rift/config` (colors, theme files, connectors, keybinds); `rift config` checks it.
- `install.go`, `actions/`: `rift rex install` embeds `actions/` and copies `common/` plus `unix/` or `windows/` into `<Rex config>/rift/`. Lua shared by both platforms goes in `actions/common/core.lua`; each platform's `init.lua` registers the actions with its binary path.

Put tests next to the code they exercise in `_test.go` files.

## Build and Development

Use Go 1.27.3 or newer and Git. Rex is needed only to try the actions.

- `go build ./...` compiles. `go vet ./...` runs static checks. `go fmt ./...` formats.
- `go install .` installs `rift` in Go's binary directory.
- `go run . --help`, `go run . diff`, and `go run . merge` run in any terminal.

## Coding Style

Use standard Go formatting. Avoid new dependencies unless the standard library or an existing one can't do the job. Pass arguments directly through `exec.Command` so spaces and special characters in paths are preserved. Git computes diffs; rift only parses and displays them. Usage mistakes return `usageError` (exit 2); runtime failures return `exitError`.

## Testing

Run `go test ./...`. Use the standard `testing` package and name tests `TestBehavior`. CLI tests run the Cobra commands in-process with `parseCLI` or `executeCLI`; viewer tests drive `diffView` and `mergeApp` directly, and installer tests use a temp config folder with `PATH` cleared so Rex is never reloaded. To smoke-test, change a tracked file and run `rift diff -- path/to/file`, then stage it and run `rift diff --cached`, and try `rift merge` in a repository with a conflict. For the actions, run `rift rex install` and then each action from Rex's command palette.

## Commits and Pull Requests

Use short, imperative commit subjects. In a pull request, describe the behavior change, list the checks you ran, link any related issue, and include a screenshot when the layout or appearance changes.
