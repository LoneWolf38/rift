package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/LoneWolf38/rift/internal/diff"
)

// execTest runs rift with args in-process, with the viewers replaced so nothing opens.
// It returns the exit status, what was printed, the options a viewer got, and the error.
func execTest(t *testing.T, args ...string) (int, string, *diff.Options, error) {
	t.Helper()
	resetFlags(rootCmd)
	// Cobra's completion command keeps the writer it was created with, so let it be
	// created again for this run's output.
	if completion, _, err := rootCmd.Find([]string{"completion"}); err == nil && completion != rootCmd {
		rootCmd.RemoveCommand(completion)
	}
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	t.Cleanup(func() { rootCmd.SetOut(nil); rootCmd.SetErr(nil) })

	var got *diff.Options
	capture := func(_ context.Context, options diff.Options) (int, error) {
		got = &options
		return 0, nil
	}
	previousDiff, previousMerge := runDiff, runMerge
	runDiff, runMerge = capture, capture
	t.Cleanup(func() { runDiff, runMerge = previousDiff, previousMerge })

	code, err := run(t.Context(), args)
	return code, out.String(), got, err
}

// resetFlags puts every flag of cmd and its subcommands back to its default, since
// Cobra keeps flag values, and where -- was, between runs of the same command.
func resetFlags(cmd *cobra.Command) {
	cmd.Flags().Init(cmd.Name(), pflag.ContinueOnError)
	reset := func(f *pflag.Flag) {
		if slice, ok := f.Value.(pflag.SliceValue); ok {
			_ = slice.Replace(nil)
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	cmd.Flags().VisitAll(reset)
	cmd.PersistentFlags().VisitAll(reset)
	for _, sub := range cmd.Commands() {
		resetFlags(sub)
	}
}

func TestUsageErrorsExitTwo(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"diff", "old"}, "at least two files"},
		{[]string{"diff", "--rev", "HEAD"}, "--rev requires two revisions"},
		{[]string{"diff", "--rev", "a", "b", "c"}, "--rev requires two revisions"},
		{[]string{"diff", "--cached", "--no-index", "a", "b"}, "none of the others can be"},
		{[]string{"diff", "--cached", "a", "b"}, "use -- before path filters"},
		{[]string{"diff", "--no-index", "a"}, "--no-index requires two files"},
		{[]string{"diff", ""}, "unexpected empty argument"},
		{[]string{"diff", "--inline"}, "unknown flag: --inline"},
		{[]string{"merge", "--inline"}, "unknown flag: --inline"},
		{[]string{"merge", "a.go"}, "put the file after --"},
		{[]string{"merge", "--", "a.go", "b.go"}, "accepts at most 1 arg"},
		{[]string{"rex", "install", "extra"}, "unknown command"},
		{[]string{"rex", "install", "--platform", "plan9"}, "--platform must be unix or windows"},
		{[]string{"config", "path", "extra"}, "unknown command"},
		{[]string{"commit"}, "unknown command"},
		{[]string{"--missing-flag"}, "unknown flag"},
	} {
		code, _, got, err := execTest(t, test.args...)
		if code != 2 || err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: code %d, error %v; want status 2 and %q", test.args, code, err, test.want)
		}
		var usage usageError
		if !errors.As(err, &usage) || usage.command == "" {
			t.Errorf("%q: %v is not a usage error naming its command", test.args, err)
		}
		if got != nil {
			t.Errorf("%q ran a viewer despite a usage error", test.args)
		}
	}
}

func TestHelpVersionAndCompletion(t *testing.T) {
	for _, test := range []struct {
		args []string
		want []string
		not  []string
	}{
		{nil, []string{"Review Commands:", "diff", "merge", "Setup Commands:", "config", "rex", "completion"}, []string{"_pane"}},
		{[]string{"--help"}, []string{"Review Commands:"}, []string{"--session", "--inline"}},
		{[]string{"rex"}, []string{"install", "uninstall"}, nil},
		{[]string{"rex", "install", "--help"}, []string{"--dry-run", "--force", "--platform", `require("rift")`}, nil},
		{[]string{"diff", "--help"}, []string{"--cached", "--rev", "--no-index", "rift diff [OLD NEW...] [-- PATH...]"}, nil},
		{[]string{"merge", "-h"}, []string{"-- FILE"}, []string{"--cached"}},
		{[]string{"config"}, []string{"path", "validate", "list-keybinds"}, nil},
		{[]string{"--version"}, []string{"rift version"}, nil},
		{[]string{"completion", "bash"}, []string{"bash completion"}, nil},
	} {
		code, out, got, err := execTest(t, test.args...)
		if code != 0 || err != nil || got != nil {
			t.Errorf("%q: code %d, error %v, ran %v", test.args, code, err, got)
		}
		for _, want := range test.want {
			if !strings.Contains(out, want) {
				t.Errorf("%q: output lacks %q:\n%s", test.args, want, out)
			}
		}
		for _, not := range test.not {
			if strings.Contains(out, not) {
				t.Errorf("%q: output mentions %q", test.args, not)
			}
		}
	}
}

func TestViewerStatusBecomesExitStatus(t *testing.T) {
	resetFlags(rootCmd)
	previous := runDiff
	t.Cleanup(func() { runDiff = previous })
	runDiff = func(context.Context, diff.Options) (int, error) { return 1, nil }
	if code, err := run(t.Context(), []string{"diff"}); code != 1 || err != nil {
		t.Fatalf("silent status 1 became %d, %v", code, err)
	}
}

func TestConfigValidateReportsProblems(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RIFT_CONFIG", dir+"/config")
	if code, out, _, err := execTest(t, "config", "validate"); code != 0 || err != nil || !strings.Contains(out, "No problems") {
		t.Fatalf("missing config: %d, %v, %q", code, err, out)
	}
	if code, out, _, err := execTest(t, "config", "path"); code != 0 || err != nil || strings.TrimSpace(out) != dir+"/config" {
		t.Fatalf("config path: %d, %v, %q", code, err, out)
	}
}
