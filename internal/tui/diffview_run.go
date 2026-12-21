package tui

import (
	"context"
	"fmt"
	"os"

	"github.com/LoneWolf38/rift/internal/diff"
)

// RunDiff loads the comparison and shows it in this terminal.
func RunDiff(ctx context.Context, options diff.Options) (int, error) {
	dir, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	files, err := diff.Load(ctx, dir, options)
	if err != nil {
		return 1, err
	}
	if len(files) == 0 {
		fmt.Println("No changes.")
		return 0, nil
	}
	return runDiffView(ctx, dir, options, files)
}
