package cmd

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/diff"
	"github.com/LoneWolf38/rift/internal/gitcli"
	"github.com/LoneWolf38/rift/internal/tui"
)

// runDiff opens the diff viewer. Tests replace it.
var runDiff = tui.RunDiff

var diffFlags struct {
	cached, rev, noIndex bool
}

var diffCmd = &cobra.Command{
	Use:     "diff [OLD NEW...] [-- PATH...]",
	GroupID: groupReview,
	Short:   "Review Git changes or compare local files side by side",
	Long: `With no files, review unstaged changes to tracked files. Use --cached for staged
changes or --rev OLD NEW for two revisions, and put path filters after --.

With two or more files, compare OLD with each NEW in order. Use ./ for file
names that start with a dash. --no-index compares exactly two files and exits
with status 1 when they differ.`,
	Example: `  rift diff -- src/
  rift diff --cached
  rift diff --rev HEAD~1 HEAD -- api/
  rift diff base.yaml staging.yaml production.yaml
  rift diff --no-index -- expected.txt actual.txt`,
	Args: func(cmd *cobra.Command, args []string) error {
		_, err := diffOptions(args, cmd.ArgsLenAtDash())
		return err
	},
	ValidArgsFunction: completeDiffArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		options, err := diffOptions(args, cmd.ArgsLenAtDash())
		if err != nil {
			return err
		}
		return status(runDiff(cmd.Context(), options))
	},
}

func init() {
	flags := diffCmd.Flags()
	flags.BoolVar(&diffFlags.cached, "cached", false, "review staged changes")
	flags.BoolVar(&diffFlags.rev, "rev", false, "compare two revisions: --rev OLD NEW")
	flags.BoolVar(&diffFlags.noIndex, "no-index", false, "compare exactly two files and exit 1 if they differ")
	diffCmd.MarkFlagsMutuallyExclusive("cached", "rev", "no-index")
	rootCmd.AddCommand(diffCmd)
}

// diffOptions sorts the arguments into revisions, files to compare, or Git path
// filters. dash is the number of arguments before --, or -1 without one.
func diffOptions(args []string, dash int) (diff.Options, error) {
	operands, filters := args, []string(nil)
	if dash >= 0 {
		operands, filters = args[:dash], args[dash:]
	}
	for _, arg := range args {
		if arg == "" {
			return diff.Options{}, errors.New("unexpected empty argument")
		}
	}
	options := diff.Options{Cached: diffFlags.cached, NoIndex: diffFlags.noIndex}
	switch {
	case diffFlags.rev:
		if len(operands) != 2 {
			return diff.Options{}, errors.New("--rev requires two revisions: --rev OLD NEW [-- PATH...]")
		}
		options.Revs, options.Paths = operands, filters
	case diffFlags.noIndex:
		options.Paths = append(append([]string{}, operands...), filters...)
		if len(options.Paths) != 2 {
			return diff.Options{}, errors.New("--no-index requires two files (use --no-index -- OLD NEW)")
		}
	case len(operands) != 0:
		if diffFlags.cached {
			return diff.Options{}, errors.New("use -- before path filters with --cached")
		}
		options.Paths = append(append([]string{}, operands...), filters...)
		if len(options.Paths) < 2 {
			return diff.Options{}, errors.New("rift diff requires at least two files for a local comparison")
		}
		options.LocalFiles = true
	default:
		options.Paths = filters
	}
	return options, nil
}

// completeDiffArgs offers branches and tags for the two revisions after --rev, and
// files everywhere else. (Cobra appends its own -- while completing, so ArgsLenAtDash
// cannot tell whether one was typed.)
func completeDiffArgs(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if !diffFlags.rev || len(args) >= 2 {
		return nil, cobra.ShellCompDirectiveDefault
	}
	output, err := gitcli.Output(cmd.Context(), ".", false, "for-each-ref", "--format=%(refname:short)",
		"refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return strings.Fields(string(output)), cobra.ShellCompDirectiveNoFileComp
}
