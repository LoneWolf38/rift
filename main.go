package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// Environment variables that tell a rexdiff process Rex started in a pane what to do.
// They keep internal entry points out of the command line, its help, and completions.
const (
	envPane   = "REXDIFF_PANE"   // a merge pane's role
	envSocket = "REXDIFF_SOCKET" // the merge controller's socket
	envInline = "REXDIFF_INLINE" // run the diff viewer in this terminal
	envStatus = "REXDIFF_STATUS" // where the inline viewer records its exit status
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := start(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rexdiff:", err)
	}
	os.Exit(code)
}

func start(ctx context.Context, args []string) (int, error) {
	if role := os.Getenv(envPane); role != "" {
		if err := runPane(ctx, os.Getenv(envSocket), paneRole(role)); err != nil {
			return 1, err
		}
		return 0, nil
	}
	return executeCLI(ctx, args, run, nil)
}

func run(ctx context.Context, options cliOptions) error {
	var code int
	var err error
	switch options.command {
	case "merge":
		code, err = runMerge(ctx, options.diffOptions)
	default:
		code, err = runDiff(ctx, options.diffOptions)
	}
	if code != 0 || err != nil {
		return exitError{code: max(code, 1), err: err}
	}
	return nil
}
