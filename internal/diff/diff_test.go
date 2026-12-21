package diff

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestNoIndexDiff(t *testing.T) {
	dir := t.TempDir()
	old, new := "old name.go", "-new\tname.go"
	var lines strings.Builder
	for i := 1; i <= 48; i++ {
		fmt.Fprintf(&lines, "var row%02d = %d\n", i, i)
	}
	before := lines.String()
	after := strings.Replace(before, "row09 = 9", "row09 = 99", 1)
	after = strings.Replace(after, "row30 = 30", "row30 = 300", 1)
	testutil.WriteFile(t, dir, old, before)
	testutil.WriteFile(t, dir, new, after)
	options := Options{NoIndex: true, Paths: []string{old, new}}
	files, err := Load(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || len(files[0].Hunks) != 2 || files[0].OldPath != old || files[0].NewPath != new {
		t.Fatalf("wrong two-file comparison: %#v", files)
	}
	file := files[0]
	if file.Hunks[0].Header != "⋯ 5 unchanged lines" || file.Hunks[1].Header != "⋯ 14 unchanged lines" || file.TrailingContext != 15 {
		t.Fatalf("wrong folded context: %#v", file)
	}
	if row := file.Hunks[0].Rows[3]; row.Before.Number != 9 || row.After.Text != "var row09 = 99" {
		t.Fatalf("wrong aligned edit: %#v", row)
	}
	options.Paths = []string{old, old}
	if files, err := Load(t.Context(), dir, options); len(files) != 0 || err != nil {
		t.Fatalf("same inputs: %v, %v", files, err)
	}
	options.Paths = []string{old, "missing.go"}
	if _, err := Load(t.Context(), dir, options); !os.IsNotExist(err) {
		t.Fatalf("missing input: %v", err)
	}
}

func TestLocalDiffComparesEachFileAgainstFirst(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFile(t, dir, "base.txt", "original\n")
	testutil.WriteFile(t, dir, "first.txt", "first version\n")
	testutil.WriteFile(t, dir, "same.txt", "original\n")
	testutil.WriteFile(t, dir, "last file.txt", "last version\n")
	paths := []string{"base.txt", "first.txt", "same.txt", "last file.txt"}
	files, err := Load(t.Context(), dir, Options{LocalFiles: true, Paths: paths})
	if err != nil || len(files) != len(paths)-1 {
		t.Fatalf("loaded comparisons: %#v, %v", files, err)
	}
	for i, file := range files {
		if file.OldPath != paths[0] || file.NewPath != paths[i+1] {
			t.Fatalf("wrong comparison at %d: %#v", i, file)
		}
	}
	for i, want := range map[int]string{0: "first version", 2: "last version"} {
		row := files[i].Hunks[0].Rows[0]
		if row.Before.Text != "original" || row.After.Text != want {
			t.Fatalf("wrong aligned comparison: %#v", row)
		}
	}
	if files[1].Status != "=" || len(files[1].Summary) != 1 || files[1].Summary[0] != "Files are identical" {
		t.Fatalf("identical comparison missing: %#v", files[1])
	}
}

func TestDiffComparisons(t *testing.T) {
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q", "-b", "main")
	path := "src/space\t雪.go"
	testutil.WriteFile(t, dir, path, "package old\n\nvar value = 1\nvar anchor = true\nvar keep = true\nvar end = true\n")
	testutil.WriteFile(t, dir, "image.bin", "\x00old")
	testutil.WriteFile(t, dir, "mode", "unchanged\n")
	testutil.WriteFile(t, dir, "to rename.txt", "one\ntwo\nthree\n")
	testutil.WriteFile(t, dir, "removed.txt", "gone\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "base")

	testutil.WriteFile(t, dir, path, "package staged\n\nvar value = 1\nvar anchor = true\nvar keep = true\nvar end = true\n")
	testutil.Git(t, dir, "add", "--", path)
	testutil.WriteFile(t, dir, path, "package working\n\nvar value = 2\nvar anchor = true\nvar extra = 3\nvar keep = true\nvar end = true")
	testutil.WriteFile(t, dir, "image.bin", "\x00new")
	if err := os.Chmod(filepath.Join(dir, "mode"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, dir, "mv", "--", "to rename.txt", "renamed\tname.txt")
	testutil.Git(t, dir, "rm", "--", "removed.txt")
	testutil.WriteFile(t, dir, "added.go", "package added\n")
	testutil.Git(t, dir, "add", "--", "added.go")

	ctx := t.Context()
	files, err := Load(ctx, filepath.Join(dir, "src"), Options{Paths: []string{"space\t雪.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].NewPath != path || len(files[0].Hunks) != 1 {
		t.Fatalf("unexpected path-filtered diff: %#v", files)
	}
	rows := files[0].Hunks[0].Rows
	if rows[0].Before.Text != "package staged" || rows[0].After.Text != "package working" {
		t.Fatalf("wrong unstaged sides: %#v", rows)
	}
	var inserted, noNewline bool
	for _, row := range rows {
		inserted = inserted || row.Before.Number == 0 && row.After.Text == "var extra = 3"
		noNewline = noNewline || row.After.NoNewline
	}
	if !inserted || !noNewline {
		t.Fatalf("expected aligned insertion and final newline indicator: %#v", rows)
	}

	files, err = Load(ctx, dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"image.bin": "Binary files differ", "mode": "Mode 100644 → 100755"} {
		file := findDiffFile(t, files, path)
		if !strings.Contains(strings.Join(file.Summary, " "), want) {
			t.Errorf("%s summary: %v", path, file.Summary)
		}
	}

	files, err = Load(ctx, dir, Options{Cached: true})
	if err != nil {
		t.Fatal(err)
	}
	file := findDiffFile(t, files, path)
	if line := file.Hunks[0].Rows[0]; line.Before.Text != "package old" || line.After.Text != "package staged" {
		t.Fatalf("wrong staged sides: %#v", line)
	}
	file = findDiffFile(t, files, "renamed\tname.txt")
	if file.Status != "R100" || file.OldPath != "to rename.txt" {
		t.Fatalf("wrong rename: %#v", file)
	}
	file = findDiffFile(t, files, "added.go")
	if line := file.Hunks[0].Rows[0]; line.Before.Number != 0 || line.After.Number != 1 {
		t.Fatalf("wrong addition: %#v", line)
	}
	file = findDiffFile(t, files, "removed.txt")
	if line := file.Hunks[0].Rows[0]; line.Before.Number != 1 || line.After.Number != 0 {
		t.Fatalf("wrong deletion: %#v", line)
	}

	testutil.Git(t, dir, "commit", "-qm", "index")
	files, err = Load(ctx, dir, Options{Revs: []string{"HEAD~1", "HEAD"}, Paths: []string{path}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Hunks[0].Rows[0].After.Text != "package staged" {
		t.Fatalf("wrong revision diff: %#v", files)
	}
	files, err = Load(ctx, dir, Options{Revs: []string{"HEAD", "HEAD"}})
	if err != nil || len(files) != 0 {
		t.Fatalf("empty revision diff: %v, %v", files, err)
	}
}

func findDiffFile(t *testing.T, files []File, path string) File {
	t.Helper()
	for _, file := range files {
		if file.Path() == path {
			return file
		}
	}
	t.Fatalf("missing %q in %#v", path, files)
	return File{}
}

func TestUnmergedDiff(t *testing.T) {
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q", "-b", "main")
	testutil.WriteFile(t, dir, "conflict.txt", "base\n")
	testutil.WriteFile(t, dir, "other.txt", "before\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "base")
	testutil.Git(t, dir, "switch", "-q", "-c", "incoming")
	testutil.WriteFile(t, dir, "conflict.txt", "incoming\n")
	testutil.Git(t, dir, "commit", "-qam", "incoming")
	testutil.Git(t, dir, "switch", "-q", "main")
	testutil.WriteFile(t, dir, "conflict.txt", "current\n")
	testutil.Git(t, dir, "commit", "-qam", "current")
	command := exec.Command("git", "-C", dir, "merge", "incoming")
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.invalid")
	if output, err := command.CombinedOutput(); err == nil || !strings.Contains(string(output), "CONFLICT") {
		t.Fatalf("expected merge conflict: %v, %s", err, output)
	}
	testutil.WriteFile(t, dir, "other.txt", "after\n")

	for _, cached := range []bool{false, true} {
		files, err := Load(context.Background(), dir, Options{Cached: cached})
		if err != nil {
			t.Fatal(err)
		}
		file := findDiffFile(t, files, "conflict.txt")
		if file.Status != "U" || len(file.Hunks) != 0 {
			t.Fatalf("wrong unmerged file: %#v", file)
		}
		if !cached && findDiffFile(t, files, "other.txt").Hunks[0].Rows[0].After.Text != "after" {
			t.Fatal("ordinary patch after unmerged patch was lost")
		}
	}
}
