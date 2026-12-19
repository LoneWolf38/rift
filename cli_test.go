package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCLIParsesDiffModes(t *testing.T) {
	for _, test := range []struct {
		args    []string
		paths   []string
		cached  bool
		noIndex bool
		local   bool
		revs    []string
	}{
		{args: []string{"diff"}},
		{args: []string{"diff", "--cached"}, cached: true},
		{args: []string{"diff", "--", "src", "README.md"}, paths: []string{"src", "README.md"}},
		{args: []string{"diff", "--rev", "main", "feature"}, revs: []string{"main", "feature"}},
		{args: []string{"diff", "--rev", "v1", "v2", "--", "api/"}, revs: []string{"v1", "v2"}, paths: []string{"api/"}},
		{args: []string{"diff", "old name", "new name"}, paths: []string{"old name", "new name"}, local: true},
		{args: []string{"diff", "old name", "new", "--", "-third"}, paths: []string{"old name", "new", "-third"}, local: true},
		{args: []string{"diff", "--no-index", "old name", "new name"}, paths: []string{"old name", "new name"}, noIndex: true},
		{args: []string{"diff", "--no-index", "--", "-old", "--help"}, paths: []string{"-old", "--help"}, noIndex: true},
	} {
		options, err := parseCLI(test.args)
		if err != nil || options.command != "diff" || !slices.Equal(options.paths, test.paths) ||
			options.cached != test.cached || options.noIndex != test.noIndex || options.localFiles != test.local ||
			!slices.Equal(options.revs, test.revs) {
			t.Errorf("%q: got %#v, %v", test.args, options, err)
		}
	}
}

func TestCLIParsesMerge(t *testing.T) {
	for _, test := range []struct {
		args  []string
		paths []string
	}{
		{[]string{"merge"}, nil},
		{[]string{"merge", "--", "subdir/--conflict"}, []string{"subdir/--conflict"}},
		{[]string{"merge", "--", "a b.go"}, []string{"a b.go"}},
	} {
		options, err := parseCLI(test.args)
		if err != nil || options.command != "merge" || !slices.Equal(options.paths, test.paths) {
			t.Errorf("%q: got %#v, %v", test.args, options, err)
		}
	}
}

func TestCLIUsageErrors(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"diff", "old"}, "at least two files"},
		{[]string{"diff", "--rev", "HEAD"}, "--rev requires two revisions"},
		{[]string{"diff", "--cached", "--no-index", "a", "b"}, "none of the others can be"},
		{[]string{"diff", "--cached", "a", "b"}, "use -- before path filters"},
		{[]string{"diff", "--no-index", "a"}, "--no-index requires two files"},
		{[]string{"diff", "--session", "demo"}, "unknown flag: --session"},
		{[]string{"diff", "--inline"}, "unknown flag: --inline"},
		{[]string{"merge", "--inline"}, "unknown flag: --inline"},
		{[]string{"rex", "install", "extra"}, "unknown command"},
		{[]string{"merge", "a.go"}, "put the file after --"},
		{[]string{"merge", "--", "a.go", "b.go"}, "one path after --"},
		{[]string{"commit"}, "unknown command"},
		{[]string{"compare", "main"}, "unknown command"},
		{[]string{"_pane", "/tmp/s", "result"}, "unknown command"},
		{[]string{"--missing-flag"}, "unknown flag"},
	} {
		code, err := executeCLI(context.Background(), test.args, func(context.Context, cliOptions) error {
			t.Errorf("%q ran despite a usage error", test.args)
			return nil
		}, quiet)
		if code != 2 || err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: code %d, error %v; want status 2 and %q", test.args, code, err, test.want)
		}
	}
}

func TestCLIHelpVersionAndCompletion(t *testing.T) {
	for _, test := range []struct {
		args []string
		want []string
		not  []string
	}{
		{[]string{}, []string{"diff", "merge", "rex", "completion"}, []string{"_pane", "  commit ", "  compare "}},
		{[]string{"--help"}, []string{"Available Commands"}, []string{"_pane", "--session", "--inline"}},
		{[]string{"rex", "install", "--help"}, []string{"--dry-run", "--force", "--platform", "require(\"rift\")"}, nil},
		{[]string{"diff", "--help"}, []string{"--cached", "--rev", "--no-index", "rift diff [OLD NEW...] [-- PATH...]"}, nil},
		{[]string{"merge", "-h"}, []string{"-- FILE"}, []string{"--cached"}},
		{[]string{"--version"}, []string{"rift version"}, nil},
		{[]string{"completion", "bash"}, []string{"bash completion"}, nil},
	} {
		var out bytes.Buffer
		code, err := executeCLI(context.Background(), test.args, func(context.Context, cliOptions) error {
			t.Errorf("%q ran a command", test.args)
			return nil
		}, func(root *cobra.Command) { root.SetOut(&out); root.SetErr(&out) })
		if code != 0 || err != nil {
			t.Errorf("%q: code %d, error %v", test.args, code, err)
		}
		for _, want := range test.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%q: output lacks %q:\n%s", test.args, want, out.String())
			}
		}
		for _, not := range test.not {
			if strings.Contains(out.String(), not) {
				t.Errorf("%q: output mentions %q", test.args, not)
			}
		}
	}
}

func TestCLIExitStatusFromCommand(t *testing.T) {
	code, err := executeCLI(context.Background(), []string{"diff"}, func(context.Context, cliOptions) error {
		return exitError{code: 1}
	}, quiet)
	if code != 1 || err != nil {
		t.Fatalf("silent status 1 became %d, %v", code, err)
	}
}

func quiet(root *cobra.Command) {
	root.SetOut(discard{})
	root.SetErr(discard{})
}
