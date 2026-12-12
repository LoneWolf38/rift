# Repository Guidelines

## Project Structure

`rexdiff` is a small Go command that opens Git diffs in Rex. The root `main.go` contains the whole CLI, including argument forwarding and exit handling. `go.mod` declares the Go version and `README.md` covers installation and usage. Keep the CLI in one package while the implementation is small. Place future automated tests next to the code they exercise in files ending in `_test.go`.

## Build and Development

Use Go 1.22 or newer. Install Git and Rex and make both available in your Rex terminal.

- `go build ./...` checks that all packages compile.
- `go install .` installs `rexdiff` in Go's binary directory.
- `go run . --help` checks CLI usage without a Rex session.
- `go fmt ./...` formats Go source. `go vet ./...` runs static checks.

## Coding Style

Use standard Go formatting with tabs for indentation. Use descriptive lower camel case names for local variables and keep new dependencies out unless the standard library cannot meet the need. Pass arguments directly through `exec.Command` so spaces and special characters in paths are preserved. Keep Git responsible for computing diffs and Rex responsible for showing them in a pane.

## Testing

Run `go test ./...` when adding Go tests. Use the standard `testing` package and name tests `TestBehavior`. There is currently no automated suite or coverage threshold. To smoke-test in Rex, modify a tracked file in a Git checkout and run `rexdiff -- path/to/file`. Confirm a new split displays the patch and stays open. Stage the change and repeat with `rexdiff --cached`.

## Commits and Pull Requests

This project has no established commit convention. Use short, imperative commit subjects. In a pull request, describe the behavior change, list the checks you ran, link any related issue, and include a screenshot when the pane layout or appearance changes.
