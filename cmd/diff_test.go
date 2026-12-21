package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestDiffSortsArgumentsIntoOptions(t *testing.T) {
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
		{args: []string{"diff", "--cached", "--", "src"}, cached: true, paths: []string{"src"}},
		{args: []string{"diff", "--rev", "main", "feature"}, revs: []string{"main", "feature"}},
		{args: []string{"diff", "main", "feature", "--rev"}, revs: []string{"main", "feature"}},
		{args: []string{"diff", "--rev", "v1", "v2", "--", "api/"}, revs: []string{"v1", "v2"}, paths: []string{"api/"}},
		{args: []string{"diff", "old name", "new name"}, paths: []string{"old name", "new name"}, local: true},
		{args: []string{"diff", "old name", "new", "--", "-third"}, paths: []string{"old name", "new", "-third"}, local: true},
		{args: []string{"diff", "--no-index", "old name", "new name"}, paths: []string{"old name", "new name"}, noIndex: true},
		{args: []string{"diff", "--no-index", "--", "-old", "--help"}, paths: []string{"-old", "--help"}, noIndex: true},
	} {
		code, _, got, err := execTest(t, test.args...)
		if code != 0 || err != nil || got == nil {
			t.Errorf("%q: code %d, error %v, ran %v", test.args, code, err, got)
			continue
		}
		if !slices.Equal(got.Paths, test.paths) || got.Cached != test.cached || got.NoIndex != test.noIndex ||
			got.LocalFiles != test.local || !slices.Equal(got.Revs, test.revs) {
			t.Errorf("%q: got %#v", test.args, *got)
		}
	}
}

func TestDiffCompletesRevisionsAfterRev(t *testing.T) {
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q", "-b", "main")
	testutil.WriteFile(t, dir, "a.txt", "a\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "root")
	testutil.Git(t, dir, "tag", "v1")
	t.Chdir(dir)
	_, out, _, _ := execTest(t, "__complete", "diff", "--rev", "")
	if !strings.Contains(out, "main\n") || !strings.Contains(out, "v1\n") {
		t.Fatalf("no branches offered:\n%s", out)
	}
	_, out, _, _ = execTest(t, "__complete", "diff", "--rev", "a", "b", "")
	if !strings.Contains(out, ":0") {
		t.Fatalf("files not offered after two revisions:\n%s", out)
	}
}
