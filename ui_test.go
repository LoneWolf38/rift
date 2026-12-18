package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// twoFileView returns a viewer over two local files in a temp dir, sized 100×20.
func twoFileView(t *testing.T, base, target string) (*diffView, string) {
	t.Helper()
	dir := t.TempDir()
	editor, files := localEditor(t, dir, base, target)
	view := newDiffView(t.Context(), editor, files)
	view.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	return view, dir
}

func screen(v *diffView) []string {
	return strings.Split(ansi.Strip(v.View().Content), "\n")
}

func TestViewerDrawsBordersAndArrows(t *testing.T) {
	view, _ := twoFileView(t, "a\nold line\nc\n", "a\nnew line\nc\nadded\n")
	lines := screen(view)
	if len(lines) != 20 {
		t.Fatalf("screen has %d lines", len(lines))
	}
	if !strings.Contains(lines[0], "Before  base.txt") || !strings.Contains(lines[0], "After  target.txt") {
		t.Fatalf("header = %q", lines[0])
	}
	var changed string
	for _, line := range lines {
		if strings.Contains(line, "old line") {
			changed = line
		}
	}
	// Blue borders wrap the line leaving Before, green ones the line going into After,
	// and the copy arrows sit between them on the cursor's block.
	if !strings.Contains(changed, "▌old line") || !strings.Contains(changed, "▐< >") ||
		!strings.Contains(changed, "▌new line") || ansi.StringWidth(changed) != 100 {
		t.Fatalf("changed row = %q", changed)
	}
	if !strings.Contains(lines[19], "File 1 of 1 · Change 1 of 2") || !strings.Contains(lines[19], "l >") {
		t.Fatalf("footer = %q", lines[19])
	}
}

func TestViewerReadOnlySideHasNoArrow(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\n", "a\nB\n")
	view.editor.local = nil // as in a --cached review, neither side can be written
	for _, line := range screen(view) {
		if strings.Contains(line, "b") && strings.Contains(line, "B") && (strings.Contains(line, "<") || strings.Contains(line, ">")) {
			t.Fatalf("read-only comparison shows an arrow: %q", line)
		}
	}
}

func TestViewerKeysMoveCopyAndUndo(t *testing.T) {
	view, dir := twoFileView(t, "a\nb\nc\nd\ne\n", "a\nB\nc\nd\nE\n")
	if view.change() != 1 {
		t.Fatalf("cursor starts on change %d", view.change())
	}
	view.key("]")
	if view.change() != 2 {
		t.Fatalf("] moved to change %d", view.change())
	}
	view.key("[")
	if view.change() != 1 {
		t.Fatalf("[ moved to change %d", view.change())
	}
	view.key("l")
	if got := readFixture(t, dir+"/target.txt"); got != "a\nb\nc\nd\nE\n" {
		t.Fatalf("l wrote %q", got)
	}
	if len(view.changes) != 1 || view.change() != 1 || !strings.Contains(view.status, "Copied 1 line to After") {
		t.Fatalf("after copy: changes %v, current %d, status %q", view.changes, view.change(), view.status)
	}
	view.key("u")
	if got := readFixture(t, dir+"/target.txt"); got != "a\nB\nc\nd\nE\n" || len(view.changes) != 2 {
		t.Fatalf("u left %q with %d changes", got, len(view.changes))
	}
	if !view.key("q") {
		t.Fatal("q did not close the viewer")
	}
}

func TestViewerFileListAndClicks(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "base.txt", "a\nb\n")
	writeFixture(t, dir, "one.txt", "a\nB\n")
	writeFixture(t, dir, "two.txt", "A\nb\n")
	options := diffOptions{localFiles: true, paths: []string{"base.txt", "one.txt", "two.txt"}}
	files, err := loadDiff(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	editor, err := newDiffEditor(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	view := newDiffView(t.Context(), editor, files)
	view.Update(tea.WindowSizeMsg{Width: 120, Height: 12})
	if lines := screen(view); !strings.Contains(lines[1], "one.txt") || !strings.Contains(lines[2], "two.txt") {
		t.Fatalf("file list = %q / %q", lines[1], lines[2])
	}
	view.key("}")
	if view.pos.selected != 1 {
		t.Fatalf("} selected file %d", view.pos.selected)
	}
	view.click(2, 1)
	if view.pos.selected != 0 || !view.focusFiles {
		t.Fatalf("clicking the first file selected %d, focus %v", view.pos.selected, view.focusFiles)
	}
	view.key("j")
	if view.pos.selected != 1 {
		t.Fatalf("j in the file list selected %d", view.pos.selected)
	}
	view.key("tab")
	layout := view.layout()
	view.click(layout.before+5, 1)
	if view.focusFiles || view.pos.cursor != 0 {
		t.Fatalf("clicking a diff row left focus %v, cursor %d", view.focusFiles, view.pos.cursor)
	}
}
