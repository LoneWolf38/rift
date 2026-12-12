package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReviewOptions(t *testing.T) {
	for _, test := range []struct {
		args    []string
		review  string
		revs    []string
		paths   []string
		session string
	}{
		{args: []string{"commit"}, review: "commit", revs: []string{"HEAD"}},
		{args: []string{"commit", "v1", "--session", "demo", "--", "a file.go"},
			review: "commit", revs: []string{"v1"}, paths: []string{"a file.go"}, session: "demo"},
		{args: []string{"compare", "origin/main"}, review: "compare", revs: []string{"origin/main", "HEAD"}},
		{args: []string{"compare", "--session", "demo", "main", "feature", "--", "src/"},
			review: "compare", revs: []string{"main", "feature"}, paths: []string{"src/"}, session: "demo"},
		{args: []string{"diff", "--rev", "main", "feature"}, revs: []string{"main", "feature"}},
	} {
		options, _, err := parseCLI(test.args)
		if err != nil || options.review != test.review || !slices.Equal(options.revs, test.revs) ||
			!slices.Equal(options.paths, test.paths) || options.session != test.session {
			t.Errorf("%v: got %#v, %v", test.args, options, err)
		}
	}

	for _, args := range [][]string{
		{"compare"},
		{"commit", "--cached"}, {"compare", "main", "--rev", "old", "new"}, {"compare", "--no-index", "--", "old", "new"},
	} {
		if _, _, err := parseCLI(args); err == nil {
			t.Errorf("%v unexpectedly accepted", args)
		}
	}
}

func TestReviewCommitsAndBranches(t *testing.T) {
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q", "-b", "main")
	writeFixture(t, dir, "src/report.go", "package original\n")
	writeFixture(t, dir, "notes.txt", "root notes\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "root")
	fixtureGit(t, dir, "tag", "initial")

	fixtureGit(t, dir, "switch", "-qc", "feature")
	writeFixture(t, dir, "src/report.go", "package feature\n")
	writeFixture(t, dir, "feature.txt", "feature change\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "feature")

	fixtureGit(t, dir, "switch", "-q", "main")
	writeFixture(t, dir, "base-only.txt", "base change\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "base")
	fixtureGit(t, dir, "update-ref", "refs/remotes/upstream/main", "main")
	fixtureGit(t, dir, "merge", "--no-ff", "-qm", "merge feature", "feature")

	load := func(cwd string, args ...string) []diffFile {
		t.Helper()
		options, _, err := parseCLI(args)
		if err != nil {
			t.Fatal(err)
		}
		files, err := loadDiff(t.Context(), cwd, options.diffOptions)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	files := load(filepath.Join(dir, "src"), "commit", "initial", "--", "report.go")
	if len(files) != 1 || files[0].path() != "src/report.go" || files[0].Status != "A" ||
		files[0].Hunks[0].Rows[0].After.Text != "package original" {
		t.Fatalf("wrong root commit diff: %#v", files)
	}

	files = load(dir, "commit")
	if len(files) != 2 || findDiffFile(t, files, "feature.txt").Status != "A" ||
		findDiffFile(t, files, "src/report.go").Hunks[0].Rows[0].Before.Text != "package original" {
		t.Fatalf("wrong first-parent merge diff: %#v", files)
	}

	fixtureGit(t, dir, "switch", "-q", "feature")
	writeFixture(t, dir, "src/report.go", "package staged\n")
	fixtureGit(t, dir, "add", "src/report.go")
	writeFixture(t, dir, "src/report.go", "package working\n")
	initialStatus := fixtureGit(t, dir, "status", "--porcelain")
	initialRefs := fixtureGit(t, dir, "show-ref")

	files = load(dir, "commit", "feature", "--", "src/")
	if len(files) != 1 || files[0].Hunks[0].Rows[0].After.Text != "package feature" {
		t.Fatalf("commit included index or worktree changes: %#v", files)
	}
	files = load(dir, "compare", "upstream/main")
	if len(files) != 2 || findDiffFile(t, files, "feature.txt").Status != "A" ||
		findDiffFile(t, files, "src/report.go").Hunks[0].Rows[0].After.Text != "package feature" {
		t.Fatalf("branch comparison included changes outside the feature commits: %#v", files)
	}
	files = load(filepath.Join(dir, "src"), "compare", "upstream/main", "feature", "--", "report.go")
	if len(files) != 1 || files[0].path() != "src/report.go" {
		t.Fatalf("wrong path-filtered branch comparison: %#v", files)
	}
	files = load(dir, "--rev", "upstream/main", "feature")
	if len(files) != 3 || findDiffFile(t, files, "base-only.txt").Status != "D" {
		t.Fatalf("snapshot comparison did not include the base-only deletion: %#v", files)
	}
	if files = load(dir, "compare", "feature", "feature"); len(files) != 0 {
		t.Fatalf("expected an empty branch comparison: %#v", files)
	}
	if fixtureGit(t, dir, "status", "--porcelain") != initialStatus || fixtureGit(t, dir, "show-ref") != initialRefs {
		t.Fatal("review changed the worktree, index, or refs")
	}
}

func TestReviewUnavailableHistory(t *testing.T) {
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q", "-b", "main")
	writeFixture(t, dir, "report.go", "package before\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "commit", "-qm", "root")
	writeFixture(t, dir, "report.go", "package after\n")
	fixtureGit(t, dir, "commit", "-qam", "next")

	shallow := filepath.Join(t.TempDir(), "shallow")
	fixtureGit(t, dir, "clone", "-q", "--no-local", "--depth=1", dir, shallow)
	tree := strings.TrimSpace(fixtureGit(t, dir, "rev-parse", "HEAD^{tree}"))
	root := strings.TrimSpace(fixtureGit(t, dir, "rev-parse", "HEAD^"))
	unrelated := strings.TrimSpace(fixtureGit(t, dir, "commit-tree", tree, "-m", "unrelated"))
	left := strings.TrimSpace(fixtureGit(t, dir, "commit-tree", tree, "-p", root, "-m", "left"))
	right := strings.TrimSpace(fixtureGit(t, dir, "commit-tree", tree, "-p", root, "-m", "right"))
	mergeLeft := strings.TrimSpace(fixtureGit(t, dir, "commit-tree", tree, "-p", left, "-p", right, "-m", "left merge"))
	mergeRight := strings.TrimSpace(fixtureGit(t, dir, "commit-tree", tree, "-p", right, "-p", left, "-m", "right merge"))

	for _, test := range []struct {
		dir  string
		args []string
		want string
	}{
		{dir, []string{"commit", "missing"}, "resolve revision"},
		{shallow, []string{"commit"}, "first parent of \"HEAD\" is unavailable locally"},
		{dir, []string{"compare", unrelated}, "no merge base found"},
		{dir, []string{"compare", mergeLeft, mergeRight}, "multiple merge bases found"},
	} {
		options, _, err := parseCLI(test.args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := loadDiff(t.Context(), test.dir, options.diffOptions); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%v: wanted %q, got %v", test.args, test.want, err)
		}
	}
}
