package cmd

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/diff"
	"github.com/LoneWolf38/rift/internal/tui"
)

// runMerge opens the merge editor. Tests replace it.
var runMerge = tui.RunMerge

var mergeCmd = &cobra.Command{
	Use:     "merge [-- FILE]",
	GroupID: groupReview,
	Short:   "Resolve merge, rebase, or cherry-pick conflicts in a three-column editor",
	Long: `Pick an unmerged file, or open one directly with -- FILE. Local and Remote follow
Git's index stages 2 and 3, including during a rebase or cherry-pick.`,
	Example: `  rift merge
  rift merge -- src/report.go`,
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 && cmd.ArgsLenAtDash() != 0 {
			return errors.New("put the file after --, as in rift merge -- FILE")
		}
		return cobra.MaximumNArgs(1)(cmd, args)
	},
	ValidArgsFunction: cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
	RunE: func(cmd *cobra.Command, args []string) error {
		return status(runMerge(cmd.Context(), diff.Options{Paths: args}))
	},
}

func init() {
	rootCmd.AddCommand(mergeCmd)
}
