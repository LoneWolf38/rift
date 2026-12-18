package main

import (
	"path/filepath"
	"testing"
)

func TestDiffRevisions(t *testing.T) {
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
		options, err := parseCLI(args)
		if err != nil {
			t.Fatal(err)
		}
		files, err := loadDiff(t.Context(), cwd, options.diffOptions)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	fixtureGit(t, dir, "switch", "-q", "feature")
	writeFixture(t, dir, "src/report.go", "package staged\n")
	fixtureGit(t, dir, "add", "src/report.go")
	writeFixture(t, dir, "src/report.go", "package working\n")
	initialStatus := fixtureGit(t, dir, "status", "--porcelain")
	initialRefs := fixtureGit(t, dir, "show-ref")

	files := load(dir, "diff", "--rev", "initial", "feature", "--", "src/")
	if len(files) != 1 || files[0].Hunks[0].Rows[0].Before.Text != "package original" ||
		files[0].Hunks[0].Rows[0].After.Text != "package feature" {
		t.Fatalf("revision comparison included index or worktree changes: %#v", files)
	}
	files = load(filepath.Join(dir, "src"), "diff", "--rev", "upstream/main", "feature", "--", "report.go")
	if len(files) != 1 || files[0].path() != "src/report.go" {
		t.Fatalf("wrong path-filtered revision comparison: %#v", files)
	}
	files = load(dir, "diff", "--rev", "upstream/main", "feature")
	if len(files) != 3 || findDiffFile(t, files, "base-only.txt").Status != "D" {
		t.Fatalf("snapshot comparison did not include the base-only deletion: %#v", files)
	}
	if files = load(dir, "diff", "--rev", "feature", "feature"); len(files) != 0 {
		t.Fatalf("expected an empty comparison: %#v", files)
	}
	if fixtureGit(t, dir, "status", "--porcelain") != initialStatus || fixtureGit(t, dir, "show-ref") != initialRefs {
		t.Fatal("review changed the worktree, index, or refs")
	}
}
