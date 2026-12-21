// Package cmd holds rift's Cobra commands: one file per command, each registered with
// its parent in init.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/LoneWolf38/rift/internal/config"
)

// version is set at build time with
// -ldflags "-X github.com/LoneWolf38/rift/cmd.version=v1.2.3".
// Without it, rift reports the module version that go install recorded.
var version = ""

// envAction is set by the Rex actions that `rift rex install` adds. They run rift in a
// split that closes when rift exits cleanly, so rift then always exits 0 and, after an
// error, waits for Enter to keep the message on screen.
const envAction = "RIFT_ACTION"

// Command groups for the help output.
const (
	groupReview = "review"
	groupSetup  = "setup"
)

var rootCmd = &cobra.Command{
	Use:   "rift",
	Short: "Side-by-side Git diffs, file comparisons, and a merge editor in your terminal",
	Long: `rift shows side-by-side Git diffs and local file comparisons, and resolves merge
conflicts, right in your terminal. In Rex, ` + "`rift rex install`" + ` adds actions for them.`,
	Example: `  rift diff                     # unstaged changes
  rift diff --cached            # staged changes
  rift diff --rev main feature  # two revisions
  rift diff old.txt new.txt     # two local files
  rift merge                    # resolve conflicts`,
	Version: buildVersion(),
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRun: func(*cobra.Command, []string) {
		config.LoadActive()
	},
}

func init() {
	rootCmd.AddGroup(
		&cobra.Group{ID: groupReview, Title: "Review Commands:"},
		&cobra.Group{ID: groupSetup, Title: "Setup Commands:"},
	)
}

// Execute runs rift with the process's arguments and exits with its status:
// 0 on success, 1 when a command fails or a comparison differs, 2 for a usage mistake.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := execute(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func execute(ctx context.Context, args []string) int {
	code, err := run(ctx, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rift:", err)
	}
	var usage usageError
	if errors.As(err, &usage) {
		fmt.Fprintf(os.Stderr, "Run '%s --help' for usage.\n", usage.command)
	}
	if os.Getenv(envAction) != "" {
		if err != nil {
			fmt.Fprint(os.Stderr, "\nPress Enter to close.")
			fmt.Fscanln(os.Stdin)
		}
		return 0
	}
	return code
}

// run executes the command args name and returns its exit status. Errors from Cobra
// itself, such as an unknown flag, and from argument checks are usage mistakes.
func run(ctx context.Context, args []string) (int, error) {
	rootCmd.SetArgs(args)
	cmd, err := rootCmd.ExecuteContextC(ctx)
	var exit exitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exit):
		return exit.code, exit.err
	default:
		return 2, usageError{err: err, command: cmd.CommandPath()}
	}
}

// usageError is a mistake in the command line, from Cobra itself or a command's
// argument checks. command is the command whose help explains the right usage.
type usageError struct {
	err     error
	command string
}

func (e usageError) Error() string { return e.err.Error() }

func (e usageError) Unwrap() error { return e.err }

// exitError carries the status of a command that ran. Status 1 may have no message.
// Every RunE wraps its failures in one, so anything else is a usage mistake.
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

// failed reports a runtime failure as status 1.
func failed(err error) error {
	if err == nil {
		return nil
	}
	return exitError{code: 1, err: err}
}

// status turns a viewer's exit status into an error for Cobra.
func status(code int, err error) error {
	if code == 0 && err == nil {
		return nil
	}
	return exitError{code: max(code, 1), err: err}
}

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
