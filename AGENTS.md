# Repository Guidelines

## Project Structure

`rexdiff` is a Go command that shows Git diffs and resolves merge conflicts in Rex. Everything lives in the root `main` package so `go install github.com/LoneWolf38/rexdiff@latest` keeps working.

- `main.go`: entry point. It routes merge-pane processes (`REXDIFF_PANE`) before the CLI runs, and maps errors to exit codes.
- `cli.go`: the Cobra commands, `diff` and `merge`. Keep new commands here, built from constructors with `RunE`.
- `diff.go`, `diff_apply.go`: run `git diff`, parse patches, and copy blocks between sides.
- `ui_*.go`: the diff viewer, one Bubble Tea program. `ui_launch.go` opens it in a single-block Rex layer, re-running rexdiff with `REXDIFF_INLINE`, or runs it in place with `--inline` or outside Rex.
- `merge_*.go`, `pane*.go`, `viewer.go`: the three-pane merge editor. Its panes are separate rexdiff processes that talk to the controller over a private Unix socket.
- `pane_theme.go`: builds every color from the terminal's reported Rex theme.

Put tests next to the code they exercise in `_test.go` files.

## Build and Development

Use Go 1.27.3 or newer, with Git and Rex available in your Rex terminal.

- `go build ./...` compiles. `go vet ./...` runs static checks. `go fmt ./...` formats.
- `go install .` installs `rexdiff` in Go's binary directory.
- `go run . --help` and `go run . diff --inline` work without a Rex session.

## Coding Style

Use standard Go formatting. Avoid new dependencies unless the standard library or an existing one can't do the job. Pass arguments directly through `exec.Command` so spaces and special characters in paths are preserved. Git computes diffs; rexdiff only parses and displays them. Usage mistakes return `usageError` (exit 2); runtime failures return `exitError`.

## Testing

Run `go test ./...`. Use the standard `testing` package and name tests `TestBehavior`. CLI tests run the Cobra commands in-process with `parseCLI` or `executeCLI`; viewer tests drive `diffView` directly. To smoke-test in Rex, change a tracked file and run `rexdiff diff -- path/to/file`, then stage it and run `rexdiff diff --cached`, and try `rexdiff merge` in a repository with a conflict.

## Commits and Pull Requests

Use short, imperative commit subjects. In a pull request, describe the behavior change, list the checks you ran, link any related issue, and include a screenshot when the layout or appearance changes.
