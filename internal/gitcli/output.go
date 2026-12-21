// Package gitcli runs the git command line.
package gitcli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Output runs git with args in dir and returns its standard output. With
// allowDifference, exit status 1 with output and no error message counts as success,
// as git diff --no-index reports differences that way.
func Output(ctx context.Context, dir string, allowDifference bool, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"--no-pager"}, args...)...)
	command.Dir = dir
	command.Env = append(os.Environ(), "LC_ALL=C")
	output, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if allowDifference && exit.ExitCode() == 1 && len(output) != 0 && len(exit.Stderr) == 0 {
				return output, nil
			}
			if len(exit.Stderr) != 0 {
				return nil, errors.New(strings.TrimSpace(string(exit.Stderr)))
			}
		}
		return nil, fmt.Errorf("run git: %w", err)
	}
	return output, nil
}
