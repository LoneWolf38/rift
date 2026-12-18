package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	rex "github.com/LoneWolf38/go-rex"
)

// runDiff loads the comparison and shows it. Inside Rex the viewer opens in a floating
// layer; with --inline, or outside Rex, it runs in this terminal.
func runDiff(ctx context.Context, options diffOptions) (int, error) {
	dir, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	files, err := loadDiff(ctx, dir, options)
	if err != nil {
		return 1, err
	}
	if len(files) == 0 {
		fmt.Println("No changes.")
		return 0, nil
	}
	if options.inline || os.Getenv(envInline) != "" || os.Getenv("REX_SERVER") == "" {
		code, err := runDiffView(ctx, dir, options, files)
		recordStatus(code)
		return code, err
	}
	return openDiffLayer(ctx, dir, options)
}

// openDiffLayer runs this same command with REXDIFF_INLINE in a single floating Rex
// block, waits for that viewer to exit, and returns its exit status.
func openDiffLayer(ctx context.Context, dir string, options diffOptions) (int, error) {
	executable, err := os.Executable()
	if err != nil {
		return 1, err
	}
	statusDir, err := os.MkdirTemp("", "rexdiff-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(statusDir)
	statusPath := filepath.Join(statusDir, "status")

	argv := append([]string{"/usr/bin/env", envInline + "=1", envStatus + "=" + statusPath, executable}, os.Args[1:]...)
	code := 0
	err = withRexLayer(ctx, options.session, terminalLayout("rexdiff", dir, argv), 1,
		func(client *rex.Conn, session string, blocks []*string) error {
			var waitErr error
			code, waitErr = waitForViewer(ctx, client, session, *blocks[0], statusPath)
			return waitErr
		})
	if err != nil {
		return 1, err
	}
	return code, nil
}

// waitForViewer waits until the viewer records its status or its block goes away.
func waitForViewer(ctx context.Context, client *rex.Conn, session, block, statusPath string) (int, error) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for tick := 0; ; tick++ {
		select {
		case <-ctx.Done():
			return 1, nil
		case <-ticker.C:
		}
		if data, err := os.ReadFile(statusPath); err == nil {
			code, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil {
				return 1, fmt.Errorf("viewer wrote an invalid status %q", data)
			}
			return code, nil
		}
		// About once a second, check that the viewer's block still exists, in case it
		// was closed from Rex before it could record a status.
		if tick%7 == 6 {
			request, cancel := context.WithTimeout(ctx, rexTimeout)
			_, err := client.SessionDescribeBlock(request, rex.SessionDescribeBlockArgs{SessionID: session, BlockID: &block})
			cancel()
			if isRexNotFound(err) {
				return 0, nil
			}
			if err != nil && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return 1, err
			}
		}
	}
}
