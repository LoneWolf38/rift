package main

import (
	"context"
	"fmt"
	"os"
)

// runDiff loads the comparison and shows it in this terminal.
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
	return runDiffView(ctx, dir, options, files)
}
