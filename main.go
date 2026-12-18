package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rexdiff:", err)
	}
	os.Exit(code)
}

func run(ctx context.Context, args []string) (int, error) {
	options, parser, err := parseCLI(args)
	if err != nil {
		return 2, err
	}
	if options.help {
		return 0, showCLIHelp(parser, os.Stdout)
	}
	switch options.command {
	case "_pane":
		if err := runPane(ctx, options.socket, paneRole(options.role)); err != nil {
			return 1, err
		}
		return 0, nil
	case "merge":
		return runMerge(ctx, options.diffOptions)
	}
	dir, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	files, err := loadDiff(ctx, dir, options.diffOptions)
	if err != nil {
		return 1, err
	}
	if len(files) == 0 {
		fmt.Println("No changes.")
		return 0, nil
	}
	roles := []paneRole{filesPane, beforePane, afterPane}
	if options.noIndex {
		roles = roles[1:]
	}
	if err := openViewer(ctx, dir, options.diffOptions, files, roles); err != nil {
		return 1, err
	}
	if options.noIndex {
		return 1, nil
	}
	return 0, nil
}
