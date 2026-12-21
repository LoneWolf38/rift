package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/diff"
	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestCursorStaysVisible(t *testing.T) {
	files := []diff.File{{Hunks: []diff.Hunk{{Header: "@@ -1,20 +1,20 @@", Rows: make([]diff.Row, 20)}}}}
	var position diffPosition
	position.height = 5
	position.selectFile(files, 0)
	position.moveCursor(7)
	if position.cursor != 7 || position.top != 3 {
		t.Fatalf("cursor %d top %d after moving down", position.cursor, position.top)
	}
	position.moveCursor(-6)
	if position.cursor != 1 || position.top != 1 {
		t.Fatalf("cursor %d top %d after moving up", position.cursor, position.top)
	}
	position.moveCursor(100)
	if position.cursor != 20 {
		t.Fatalf("cursor passed the last row: %d", position.cursor)
	}
}

func TestChangeBlockAtCursor(t *testing.T) {
	context := diff.Row{Before: diff.Line{Number: 1, Text: "a"}, After: diff.Line{Number: 1, Text: "a"}}
	file := diff.File{
		Summary: []string{"Mode 100644 → 100755"},
		Hunks: []diff.Hunk{{Header: "@@ -1,4 +1,3 @@", Rows: []diff.Row{
			context,
			{Before: diff.Line{Number: 2, Text: "b", Changed: true}, After: diff.Line{Number: 2, Text: "B", Changed: true}},
			{Before: diff.Line{Number: 3, Text: "c", Changed: true}},
			{Before: diff.Line{Number: 4, Text: "d"}, After: diff.Line{Number: 3, Text: "d"}},
		}}},
	}
	var position diffPosition
	position.selectFile([]diff.File{file}, 0)
	if position.cursor != 3 {
		t.Fatalf("cursor starts on row %d, want the first change at 3", position.cursor)
	}
	if hunk, start, end, ok := position.changeBlock(); !ok || hunk != 0 || start != 1 || end != 3 {
		t.Fatalf("block = %d %d %d %v", hunk, start, end, ok)
	}
	position.moveCursor(-1)
	if _, _, _, ok := position.changeBlock(); ok {
		t.Fatal("context row reported as a change")
	}
	position.moveCursor(-1)
	if _, _, ok := position.rowAt(position.cursor); ok {
		t.Fatal("header row mapped to a hunk row")
	}
}

func localEditor(t *testing.T, dir string, contents ...string) (*diff.Editor, []diff.File) {
	t.Helper()
	var paths []string
	for i, content := range contents {
		name := []string{"base.txt", "target.txt"}[i]
		testutil.WriteFile(t, dir, name, content)
		paths = append(paths, name)
	}
	options := diff.Options{LocalFiles: true, Paths: paths}
	files, err := diff.Load(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	editor, err := diff.NewEditor(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	return editor, files
}

// putFirstBlock copies the first change block of files[0] and reloads its diff.
func putFirstBlock(t *testing.T, editor *diff.Editor, files []diff.File, toAfter bool) diff.File {
	t.Helper()
	var position diffPosition
	position.selectFile(files, 0)
	hunk, start, end, ok := position.changeBlock()
	if !ok {
		t.Fatal("no change under the cursor")
	}
	if _, err := editor.Put(t.Context(), files[0], 0, hunk, start, end, toAfter); err != nil {
		t.Fatal(err)
	}
	fresh, err := editor.Reload(t.Context(), files[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}

func TestApplyBlockLocalFiles(t *testing.T) {
	for _, test := range []struct {
		name, base, target string
		toAfter            bool
		wantBase           string
		wantTarget         string
	}{
		{name: "replace to After", base: "a\nb\nc\n", target: "a\nB\nc\n", toAfter: true, wantTarget: "a\nb\nc\n"},
		{name: "replace to Before", base: "a\nb\nc\n", target: "a\nB\nc\n", wantBase: "a\nB\nc\n"},
		{name: "insertion", base: "a\nb\nc\n", target: "a\nc\n", toAfter: true, wantTarget: "a\nb\nc\n"},
		{name: "insertion at start", base: "x\na\n", target: "a\n", toAfter: true, wantTarget: "x\na\n"},
		{name: "deletion", base: "a\nc\n", target: "a\nb\nc\n", toAfter: true, wantTarget: "a\nc\n"},
		{name: "keeps CRLF", base: "a\nb\nc\n", target: "a\r\nB\r\nc\r\n", toAfter: true, wantTarget: "a\r\nb\r\nc\r\n"},
		{name: "missing final newline", base: "a\nb", target: "a\nB\n", toAfter: true, wantTarget: "a\nb"},
		{name: "append after unterminated line", base: "a\nb\n", target: "a", toAfter: true, wantTarget: "a\nb\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			editor, files := localEditor(t, dir, test.base, test.target)
			fresh := putFirstBlock(t, editor, files, test.toAfter)
			wantBase, wantTarget := test.base, test.target
			if test.toAfter {
				wantTarget = test.wantTarget
			} else {
				wantBase = test.wantBase
			}
			if got := testutil.ReadFile(t, filepath.Join(dir, "base.txt")); got != wantBase {
				t.Errorf("base = %q, want %q", got, wantBase)
			}
			if got := testutil.ReadFile(t, filepath.Join(dir, "target.txt")); got != wantTarget {
				t.Errorf("target = %q, want %q", got, wantTarget)
			}
			if wantBase == wantTarget && fresh.Status != "=" {
				t.Errorf("files still differ after the copy: %+v", fresh)
			}
		})
	}
}

func TestApplyBlockRejectsStaleFile(t *testing.T) {
	dir := t.TempDir()
	editor, files := localEditor(t, dir, "a\nb\nc\n", "a\nB\nc\n")
	testutil.WriteFile(t, dir, "target.txt", "a\nchanged\nc\n")
	var position diffPosition
	position.selectFile(files, 0)
	hunk, start, end, _ := position.changeBlock()
	if _, err := editor.Put(t.Context(), files[0], 0, hunk, start, end, true); err != diff.ErrStale {
		t.Fatalf("stale copy returned %v", err)
	}
	if got := testutil.ReadFile(t, filepath.Join(dir, "target.txt")); got != "a\nchanged\nc\n" {
		t.Fatalf("stale copy wrote %q", got)
	}
}

func TestApplyBlockGitWorkingFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q")
	testutil.WriteFile(t, dir, "src/app.txt", "one\ntwo\nthree\n")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "init")
	testutil.WriteFile(t, dir, "src/app.txt", "one\nTWO\nthree\n")

	cwd := filepath.Join(dir, "src")
	options := diff.Options{}
	files, err := diff.Load(t.Context(), cwd, options)
	if err != nil {
		t.Fatal(err)
	}
	editor, err := diff.NewEditor(t.Context(), cwd, options)
	if err != nil {
		t.Fatal(err)
	}
	if left, right := editor.CanPut(files[0], 0); left || !right {
		t.Fatalf("canPut = %v, %v; want only After writable", left, right)
	}
	var position diffPosition
	position.selectFile(files, 0)
	hunk, start, end, _ := position.changeBlock()
	if _, err := editor.Put(t.Context(), files[0], 0, hunk, start, end, false); err == nil || !strings.Contains(err.Error(), "staged") {
		t.Fatalf("h into Git's index returned %v", err)
	}
	fresh := putFirstBlock(t, editor, files, true)
	if got := testutil.ReadFile(t, filepath.Join(dir, "src/app.txt")); got != "one\ntwo\nthree\n" {
		t.Fatalf("working file = %q", got)
	}
	if len(fresh.Hunks) != 0 {
		t.Fatalf("diff still has hunks: %+v", fresh)
	}
	if staged := testutil.Git(t, dir, "diff", "--cached"); staged != "" {
		t.Fatalf("index changed: %s", staged)
	}

	readOnly, err := diff.NewEditor(t.Context(), cwd, diff.Options{Cached: true})
	if err != nil {
		t.Fatal(err)
	}
	if left, right := readOnly.CanPut(files[0], 0); left || right {
		t.Fatal("--cached review allowed copying")
	}
}

func TestUndoRestoresPreviousContent(t *testing.T) {
	dir := t.TempDir()
	editor, files := localEditor(t, dir, "a\nb\n", "a\nB\n")
	putFirstBlock(t, editor, files, true)
	if index, err := editor.Revert(); err != nil || index != 0 {
		t.Fatalf("revert = %d, %v", index, err)
	}
	if got := testutil.ReadFile(t, filepath.Join(dir, "target.txt")); got != "a\nB\n" {
		t.Fatalf("undo left %q", got)
	}
	if _, err := editor.Revert(); err == nil {
		t.Fatal("empty undo stack succeeded")
	}

	putFirstBlock(t, editor, files, true)
	testutil.WriteFile(t, dir, "target.txt", "edited elsewhere\n")
	if _, err := editor.Revert(); err == nil {
		t.Fatal("undo overwrote a file changed after the copy")
	}
	if got := testutil.ReadFile(t, filepath.Join(dir, "target.txt")); got != "edited elsewhere\n" {
		t.Fatalf("undo wrote %q", got)
	}
}
