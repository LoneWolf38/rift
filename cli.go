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
// Without it, rift reports the module version that go install recorded.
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
	root := &cobra.Command{
		Use:   "rift",
		Short: "Side-by-side Git diffs, file comparisons, and a merge editor in your terminal",
		Long: "rift shows side-by-side Git diffs and local file comparisons, and resolves merge\n" +
			"conflicts, right in your terminal. In Rex, `rift rex install` adds actions for them.",
		Example: "  rift diff                     # unstaged changes\n" +
			"  rift diff --cached            # staged changes\n" +
			"  rift diff --rev main feature  # two revisions\n" +
			"  rift diff old.txt new.txt     # two local files\n" +
			"  rift merge                    # resolve conflicts",
		Version:       buildVersion(),
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.CompletionOptions.HiddenDefaultCmd = false
	root.AddCommand(newDiffCmd(runner), newMergeCmd(runner), newRexCmd(), newConfigCmd())
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) { loadActiveConfig() }
	return root
}

func newDiffCmd(runner commandRunner) *cobra.Command {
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
		Example: "  rift diff -- src/\n" +
			"  rift diff --cached\n" +
			"  rift diff --rev HEAD~1 HEAD -- api/\n" +
			"  rift diff base.yaml staging.yaml production.yaml\n" +
			"  rift diff --no-index -- expected.txt actual.txt",
		ValidArgsFunction: cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			return usagef("rift diff requires at least two files for a local comparison")
		}
		options.localFiles = true
	default:
		options.paths = filters
	}
	return nil
}

func newMergeCmd(runner commandRunner) *cobra.Command {
	return &cobra.Command{
		Use:   "merge [-- FILE]",
		Short: "Resolve merge, rebase, or cherry-pick conflicts in a three-pane editor",
		Long: "Pick an unmerged file, or open one directly with -- FILE. Incoming and Current\n" +
			"follow Git's index stages 3 and 2, including during a rebase or cherry-pick.",
		Example: "  rift merge\n  rift merge -- src/report.go",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && cmd.ArgsLenAtDash() != 0 {
				return usagef("put the file after --, as in rift merge -- FILE")
			}
			if len(args) > 1 {
				return usagef("merge accepts one path after --")
			}
			return nil
		},
		ValidArgsFunction: cobra.FixedCompletions(nil, cobra.ShellCompDirectiveDefault),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runner(cmd.Context(), cliOptions{diffOptions: diffOptions{paths: args}, command: "merge"})
		},
	}
}

// newConfigCmd groups the commands that help with rift's config file.
func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show where rift's config lives, check it, and list keybinds",
		Long: "rift reads a Ghostty-style config: key = value lines, # comments, and repeatable\n" +
			"keys such as palette and keybind. See the README for every key.",
	}
	path := &cobra.Command{
		Use:   "path",
		Short: "Print the config file's path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), activeConfig.path)
			return nil
		},
	}
	validate := &cobra.Command{
		Use:   "validate",
		Short: "Check the config file and its theme",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(activeConfig.problems) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No problems in", activeConfig.path)
				return nil
			}
			for _, problem := range activeConfig.problems {
				fmt.Fprintln(cmd.OutOrStdout(), problem)
			}
			return exitError{code: 1, err: fmt.Errorf("%s in %s", plural(len(activeConfig.problems), "problem"), activeConfig.path)}
		},
	}
	list := &cobra.Command{
		Use:   "list-keybinds",
		Short: "List every action and the keys bound to it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), listKeybinds(activeConfig.keybinds))
			return nil
		},
	}
	cmd.AddCommand(path, validate, list)
	return cmd
}

// newRexCmd groups the commands that set rift up in Rex.
func newRexCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rex",
		Short: "Add rift's actions to Rex, or take them away",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	var platform, binary string
	var dryRun, force bool
	target := func(cmd *cobra.Command) (installOptions, error) {
		return installTarget(platform, binary, dryRun, force, cmd.OutOrStdout())
	}
	install := &cobra.Command{
		Use:   "install",
		Short: "Install rift's Rex actions and load them from init.lua",
		Long: "Copy rift's Lua actions into the rift folder of Rex's config folder and add\n" +
			"require(\"rift\") to the end of init.lua, saving init.lua.bak first. Then reload\n" +
			"Rex's config. Run it again after updating rift to update the actions.\n\n" +
			"The actions are: Show Changes, Resolve Conflicts, and Compare File Between\n" +
			"Revisions. Each one works on the Git repository of the focused terminal.",
		Example: "  rift rex install\n  rift rex install --dry-run\n  rift rex install --platform windows --dry-run",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			options, err := target(cmd)
			if err != nil {
				return err
			}
			return installActions(cmd.Context(), options)
		},
	}
	install.Flags().StringVar(&platform, "platform", "", "install the `unix` or `windows` actions (default: this system's)")
	install.Flags().StringVar(&binary, "binary", "", "the rift binary the actions run (default: this one)")
	_ = install.RegisterFlagCompletionFunc("platform", cobra.FixedCompletions([]string{"unix", "windows"}, cobra.ShellCompDirectiveNoFileComp))
	uninstall := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove rift's Rex actions and their line in init.lua",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			options, err := target(cmd)
			if err != nil {
				return err
			}
			return uninstallActions(cmd.Context(), options)
		},
	}
	for _, sub := range []*cobra.Command{install, uninstall} {
		sub.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change without changing anything")
		sub.Flags().BoolVar(&force, "force", false, "replace or remove action files you edited")
	}
	cmd.AddCommand(install, uninstall)
	return cmd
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
