package main

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestCLIPathsAndInternalPane(t *testing.T) {
	for _, test := range []struct {
		args    []string
		command string
		paths   []string
	}{
		{[]string{"--no-index", "old name", "new name"}, "rexdiff", []string{"old name", "new name"}},
		{[]string{"diff", "--no-index", "--", "-old", "--help"}, "diff", []string{"-old", "--help"}},
		{[]string{"merge", "--", "subdir/--conflict"}, "merge", []string{"subdir/--conflict"}},
		{[]string{"_pane", "/private/tmp/socket", "result"}, "_pane", nil},
	} {
		options, _, err := parseCLI(test.args)
		if err != nil || options.command != test.command || !slices.Equal(options.paths, test.paths) || options.help {
			t.Errorf("%v: got %#v, %v", test.args, options, err)
		}
		if test.command == "_pane" && (options.socket != "/private/tmp/socket" || options.role != "result") {
			t.Errorf("wrong pane arguments: %#v", options)
		}
	}
}

func TestCLIHelpAndUsageErrors(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--help"}, 0, "Resolve unmerged files"},
		{[]string{"compare", "--help"}, 0, "rexdiff compare BASE [TIP]"},
		{[]string{"merge", "-h"}, 0, "-- PATH"},
		{[]string{"raw", "--no-index", "--", "old", "new"}, 2, "No subcommand"},
		{[]string{"compare", "main", "tip", "extra"}, 2, "Unexpected argument"},
		{[]string{"commit", "HEAD", "extra"}, 2, "Unexpected argument"},
		{[]string{"--missing-flag"}, 2, "Unknown arguments"},
		{[]string{"--session", "--"}, 2, "--session requires"},
		{[]string{"--rev", "HEAD"}, 2, "--rev requires"},
		{[]string{"--cached", "--cached"}, 2, "use one comparison mode"},
	} {
		command := exec.CommandContext(t.Context(), executable, append([]string{"-test.run=^TestCLIProcess$", "--"}, test.args...)...)
		command.Env = append(os.Environ(), "REXDIFF_TEST_CLI=1")
		out, err := command.CombinedOutput()
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			code = exit.ExitCode()
		}
		if code != test.code || !strings.Contains(string(out), test.want) || strings.Contains(string(out), "_pane") {
			t.Errorf("%v: code %d, output %q", test.args, code, out)
		}
		if test.code == 0 && test.args[0] == "merge" && strings.Contains(string(out), "--cached") {
			t.Errorf("merge help advertised a diff flag: %q", out)
		}
	}
}

func TestCLILocalDiffOperands(t *testing.T) {
	options, _, err := parseCLI([]string{"--session", "demo", "diff", "old name", "new", "--", "-third"})
	if err != nil || !options.localFiles || options.noIndex || options.session != "demo" ||
		!slices.Equal(options.paths, []string{"old name", "new", "-third"}) {
		t.Fatalf("local diff operands: %#v, %v", options, err)
	}
	options, _, err = parseCLI([]string{"diff", "--", "src", "README.md"})
	if err != nil || options.localFiles || !slices.Equal(options.paths, []string{"src", "README.md"}) {
		t.Fatalf("Git path filters: %#v, %v", options, err)
	}
	if _, _, err := parseCLI([]string{"diff", "old"}); err == nil {
		t.Fatal("single file accepted")
	}
}

func TestCLIProcess(t *testing.T) {
	if os.Getenv("REXDIFF_TEST_CLI") == "1" {
		os.Args = append([]string{"rexdiff"}, os.Args[3:]...)
		main()
	}
}
