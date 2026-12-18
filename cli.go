package main

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
// Without it, rexdiff reports the module version that go install recorded.
var version = ""

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

type cliOptions struct {
	diffOptions
	command string
}

// usageError marks a mistake in the command line. It exits with status 2.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, args ...any) error {
	return usageError{fmt.Errorf(format, args...)}
}

// exitError carries the status of a command that ran. Status 1 may have no message.
type exitError struct {
	code int
	err  error
}

func (e exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit status %d", e.code)
	}
	return e.err.Error()
}
func (e exitError) Unwrap() error { return e.err }

// commandRunner runs a parsed command. It returns nil for status 0 or an exitError.
type commandRunner func(ctx context.Context, options cliOptions) error

func newRootCmd(runner commandRunner) *cobra.Command {
	var session string
	root := &cobra.Command{
		Use:   "rexdiff",
		Short: "Side-by-side Git diffs, file comparisons, and a merge editor for Rex",
		Long: "rexdiff opens side-by-side Git diffs, local file comparisons, and a merge editor\n" +
			"in a floating layer in your Rex terminal.",
		Example: "  rexdiff diff                     # unstaged changes\n" +
			"  rexdiff diff --cached            # staged changes\n" +
			"  rexdiff diff --rev main feature  # two revisions\n" +
			"  rexdiff diff old.txt new.txt     # two local files\n" +
			"  rexdiff merge                    # resolve conflicts",
		Version:       buildVersion(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.PersistentFlags().StringVar(&session, "session", "", "open the viewer in Rex session `SESSION`")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.CompletionOptions.HiddenDefaultCmd = false

	sessionValue := func() (string, error) {
		if root.PersistentFlags().Changed("session") && strings.TrimSpace(session) == "" {
			return "", usagef("--session requires one session")
		}
		return session, nil
	}
	root.AddCommand(newDiffCmd(runner, sessionValue), newMergeCmd(runner, sessionValue))
	return root
}

func newDiffCmd(runner commandRunner, session func() (string, error)) *cobra.Command {
	var options diffOptions
	var revs []string
	cmd := &cobra.Command{
		Use:   "diff [OLD NEW...] [-- PATH...]",
		Short: "Review Git changes or compare local files side by side",
		Long: "With no files, review unstaged changes to tracked files. Use --cached for staged\n" +
			"changes or --rev OLD NEW for two revisions, and put path filters after --.\n\n" +
			"With two or more files, compare OLD with each NEW in order. Use ./ for file\n" +
			"names that start with a dash. --no-index compares exactly two files and exits\n" +
			"with status 1 when they differ.",
		Example: "  rexdiff diff -- src/\n" +
			"  rexdiff diff --cached\n" +
			"  rexdiff diff --rev HEAD~1 HEAD -- api/\n" +
			"  rexdiff diff base.yaml staging.yaml production.yaml\n" +
			"  rexdiff diff --no-index -- expected.txt actual.txt",
		ValidArgsFunction: cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
			if options.session, err = session(); err != nil {
				return err
			}
			options.revs = revs
			if err := resolveDiffOperands(&options, args, cmd.ArgsLenAtDash()); err != nil {
				return err
			}
			return runner(cmd.Context(), cliOptions{diffOptions: options, command: "diff"})
		},
	}
	flags := cmd.Flags()
	flags.BoolVar(&options.cached, "cached", false, "review staged changes")
	flags.StringArrayVar(&revs, "rev", nil, "compare two revisions: --rev `OLD NEW`")
	flags.BoolVar(&options.noIndex, "no-index", false, "compare exactly two files and exit 1 if they differ")
	flags.BoolVar(&options.inline, "inline", false, "show the viewer in this terminal instead of a Rex layer")
	cmd.MarkFlagsMutuallyExclusive("cached", "rev", "no-index")
	_ = cmd.RegisterFlagCompletionFunc("rev", completeRevisions)
	return cmd
}

// resolveDiffOperands sorts the arguments into files to compare or Git path filters.
func resolveDiffOperands(options *diffOptions, args []string, dash int) error {
	operands, filters := args, []string(nil)
	if dash >= 0 {
		operands, filters = args[:dash], args[dash:]
	}
	for _, arg := range args {
		if arg == "" {
			return usagef("unexpected empty argument")
		}
	}
	switch {
	case len(options.revs) != 0 && len(options.revs) != 2:
		return usagef("--rev requires two revisions")
	case options.noIndex:
		options.paths = append(append([]string{}, operands...), filters...)
		if len(options.paths) != 2 {
			return usagef("--no-index requires two files (use --no-index -- OLD NEW)")
		}
	case len(operands) != 0:
		if options.cached || len(options.revs) != 0 {
			return usagef("use -- before path filters with --cached or --rev")
		}
		options.paths = append(append([]string{}, operands...), filters...)
		if len(options.paths) < 2 {
			return usagef("rexdiff diff requires at least two files for a local comparison")
		}
		options.localFiles = true
	default:
		options.paths = filters
	}
	return nil
}

func newMergeCmd(runner commandRunner, session func() (string, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "merge [-- FILE]",
		Short: "Resolve merge, rebase, or cherry-pick conflicts in a three-pane editor",
		Long: "Pick an unmerged file, or open one directly with -- FILE. Incoming and Current\n" +
			"follow Git's index stages 3 and 2, including during a rebase or cherry-pick.",
		Example: "  rexdiff merge\n  rexdiff merge -- src/report.go",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && cmd.ArgsLenAtDash() != 0 {
				return usagef("put the file after --, as in rexdiff merge -- FILE")
			}
			if len(args) > 1 {
				return usagef("merge accepts one path after --")
			}
			return nil
		},
		ValidArgsFunction: cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
		RunE: func(cmd *cobra.Command, args []string) error {
			var options diffOptions
			var err error
			if options.session, err = session(); err != nil {
				return err
			}
			options.paths = args
			return runner(cmd.Context(), cliOptions{diffOptions: options, command: "merge"})
		},
	}
}

// completeRevisions offers local branches, remote branches, and tags for --rev.
func completeRevisions(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	output, err := gitOutput(cmd.Context(), ".", false, "for-each-ref", "--format=%(refname:short)",
		"refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return strings.Fields(string(output)), cobra.ShellCompDirectiveNoFileComp
}

// normalizeArgs turns the two-value "--rev OLD NEW" into "--rev=OLD --rev=NEW" before
// Cobra parses it, since a flag takes one value. Arguments after -- are left alone.
func normalizeArgs(args []string) ([]string, error) {
	result := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--":
			return append(result, args[i:]...), nil
		case "--rev":
			if i+2 >= len(args) || !cliOperand(args[i+1]) || !cliOperand(args[i+2]) {
				return nil, usagef("--rev requires two revisions")
			}
			result = append(result, "--rev="+args[i+1], "--rev="+args[i+2])
			i += 2
			continue
		}
		result = append(result, args[i])
	}
	return result, nil
}

func cliOperand(value string) bool {
	return value != "" && !strings.HasPrefix(value, "-")
}

// executeCLI parses args and runs the chosen command. It returns the exit status.
func executeCLI(ctx context.Context, args []string, runner commandRunner, configure func(*cobra.Command)) (int, error) {
	normalized, err := normalizeArgs(args)
	if err != nil {
		return 2, err
	}
	root := newRootCmd(runner)
	if configure != nil {
		configure(root)
	}
	root.SetArgs(normalized)
	err = root.ExecuteContext(ctx)
	var exit exitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return exit.code, exit.err
	default:
		// Cobra's own errors, such as an unknown command or flag, are usage errors too.
		return 2, err
	}
}

// parseCLI parses args without running anything. Tests use it.
func parseCLI(args []string) (cliOptions, error) {
	var parsed cliOptions
	_, err := executeCLI(context.Background(), args, func(_ context.Context, options cliOptions) error {
		parsed = options
		return nil
	}, func(root *cobra.Command) {
		root.SetOut(discard{})
		root.SetErr(discard{})
	})
	return parsed, err
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
