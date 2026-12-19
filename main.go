package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// envAction is set by the Rex actions that `rift rex install` adds. They run rift in a
// split that closes when rift exits cleanly, so rift then always exits 0 and, after an
// error, waits for Enter to keep the message on screen.
const envAction = "RIFT_ACTION"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := start(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rift:", err)
	}
	if os.Getenv(envAction) != "" {
		if err != nil {
			fmt.Fprint(os.Stderr, "\nPress Enter to close.")
			fmt.Fscanln(os.Stdin)
		}
		code = 0
	}
	os.Exit(code)
}

func start(ctx context.Context, args []string) (int, error) {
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
