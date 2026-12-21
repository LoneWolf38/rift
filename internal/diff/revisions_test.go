package diff

import (
	"path/filepath"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestDiffRevisions(t *testing.T) {
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q", "-b", "main")
	testutil.WriteFile(t, dir, "src/report.go", "package original\n")
	testutil.WriteFile(t, dir, "notes.txt", "root notes\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "root")
	testutil.Git(t, dir, "tag", "initial")

	testutil.Git(t, dir, "switch", "-qc", "feature")
	testutil.WriteFile(t, dir, "src/report.go", "package feature\n")
	testutil.WriteFile(t, dir, "feature.txt", "feature change\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "feature")

	testutil.Git(t, dir, "switch", "-q", "main")
	testutil.WriteFile(t, dir, "base-only.txt", "base change\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "base")
	testutil.Git(t, dir, "update-ref", "refs/remotes/upstream/main", "main")
	testutil.Git(t, dir, "merge", "--no-ff", "-qm", "merge feature", "feature")

	load := func(cwd string, options Options) []File {
		t.Helper()
		files, err := Load(t.Context(), cwd, options)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}

	testutil.Git(t, dir, "switch", "-q", "feature")
	testutil.WriteFile(t, dir, "src/report.go", "package staged\n")
	testutil.Git(t, dir, "add", "src/report.go")
	testutil.WriteFile(t, dir, "src/report.go", "package working\n")
	initialStatus := testutil.Git(t, dir, "status", "--porcelain")
	initialRefs := testutil.Git(t, dir, "show-ref")

	files := load(dir, Options{Revs: []string{"initial", "feature"}, Paths: []string{"src/"}})
	if len(files) != 1 || files[0].Hunks[0].Rows[0].Before.Text != "package original" ||
		files[0].Hunks[0].Rows[0].After.Text != "package feature" {
		t.Fatalf("revision comparison included index or worktree changes: %#v", files)
	}
	files = load(filepath.Join(dir, "src"), Options{Revs: []string{"upstream/main", "feature"}, Paths: []string{"report.go"}})
	if len(files) != 1 || files[0].Path() != "src/report.go" {
		t.Fatalf("wrong path-filtered revision comparison: %#v", files)
	}
	files = load(dir, Options{Revs: []string{"upstream/main", "feature"}})
	if len(files) != 3 || findDiffFile(t, files, "base-only.txt").Status != "D" {
		t.Fatalf("snapshot comparison did not include the base-only deletion: %#v", files)
	}
	if files = load(dir, Options{Revs: []string{"feature", "feature"}}); len(files) != 0 {
		t.Fatalf("expected an empty comparison: %#v", files)
	}
	if testutil.Git(t, dir, "status", "--porcelain") != initialStatus || testutil.Git(t, dir, "show-ref") != initialRefs {
		t.Fatal("review changed the worktree, index, or refs")
	}
}
