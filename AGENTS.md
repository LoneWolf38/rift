# Repository Guidelines

## Project Structure

`rift` is a Go command that shows Git diffs and resolves merge conflicts in the terminal, with Lua actions for Rex. `main.go` stays in the module root so `go install github.com/LoneWolf38/rift@latest` keeps working; it only calls `cmd.Execute()`.

- `cmd/`: the Cobra commands, laid out as cobra.dev describes. `root.go` holds `rootCmd` and `Execute()`, which maps errors to exit codes and, under `RIFT_ACTION` (set by the Rex actions), always exits 0 and waits for Enter after an error. Each command has its own file (`diff.go`, `merge.go`, `config.go`, `config_path.go`, `rex_install.go`, …) with a package-level `xxxCmd` registered on its parent in `init()`, flags declared in the same `init()`, and `RunE`.
- `internal/diff`: runs `git diff`, parses patches into aligned rows (`apply.go` copies blocks between sides).
- `internal/tui`: both Bubble Tea programs. `diffview*.go` is the diff viewer; `merge_*.go` and `pane*.go` are the merge editor, run from one `mergeController` in `merge_app.go`; `merge_layout.go` aligns Local, Result and Remote from Git diffs against the merge base, and `merge_columns.go` draws the columns and their bands. `bands.go` draws bands as Kitty images for both programs, and `theme.go` builds every color from the terminal's reported theme, under the config's colors.
- `internal/config`: reads the Ghostty-style `~/.config/rift/config` (colors, theme files, connectors, keybinds) into `config.Active`, loaded by the root command's `PersistentPreRun`.
- `internal/rex`, `internal/rex/actions/`: `rift rex install` embeds `actions/` and copies `common/` plus `unix/` or `windows/` into `<Rex config>/rift/`. Lua shared by both platforms goes in `actions/common/core.lua`; each platform's `init.lua` registers the actions with its binary path.
- `internal/gitcli` runs `git`; `internal/fsutil` writes files atomically; `internal/testutil` builds Git fixtures and files for tests.

Put tests next to the code they exercise in `_test.go` files. Packages under `internal/` export only what another package uses.

## Build and Development

Use Go 1.27.3 or newer and Git. Rex is needed only to try the actions.

- `make build`, `make test` and `make check` (gofmt check, vet, staticcheck, tests) cover the usual work; `make help` lists every target. Run `make check` before sending a change.
- `make release` builds archives and checksums for every platform into `dist/`.
- `go build ./...`, `go vet ./...` and `go test ./...` work directly too; `go install .` installs `rift` in Go's binary directory.
- `go run . --help`, `go run . diff`, and `go run . merge` run in any terminal.
- Set the version with `-ldflags "-X github.com/LoneWolf38/rift/cmd.version=v1.2.3"`.

## Coding Style

Use standard Go formatting. Avoid new dependencies unless the standard library or an existing one can't do the job. Pass arguments directly through `exec.Command` so spaces and special characters in paths are preserved. Git computes diffs; rift only parses and displays them. Argument and flag mistakes are plain errors from `Args`, `PreRunE` or Cobra itself and exit 2; a `RunE` wraps runtime failures with `failed(err)` or `status(code, err)`, which exit 1 or the viewer's status.

## Testing

Run `make test` (or `go test ./...`). Use the standard `testing` package and name tests `TestBehavior`. CLI tests run the Cobra commands in-process with `execTest`, which resets flags and swaps the viewers out; viewer tests drive `diffView` and `mergeApp` directly, and installer tests use a temp config folder with `PATH` cleared so Rex is never reloaded. To smoke-test, change a tracked file and run `rift diff -- path/to/file`, then stage it and run `rift diff --cached`, and try `rift merge` in a repository with a conflict. For the actions, run `rift rex install` and then each action from Rex's command palette.

## Commits and Pull Requests

Use short, imperative commit subjects. In a pull request, describe the behavior change, list the checks you ran, link any related issue, and include a screenshot when the layout or appearance changes.
