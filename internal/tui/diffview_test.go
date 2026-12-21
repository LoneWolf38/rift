package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/diff"
	"github.com/LoneWolf38/rift/internal/testutil"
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
	// A one-row modified block: both lines marked and tinted, joined by a level band of
	// the same tint, with the copy arrows at its ends.
	if !strings.Contains(changed, "▌old line") || !strings.Contains(changed, " >       < ") ||
		!strings.Contains(changed, "▌new line") || ansi.StringWidth(changed) != 100 {
		t.Fatalf("changed row = %q", changed)
	}
	if !strings.Contains(lines[19], "File 1 of 1 · Change 1 of 2") || !strings.Contains(lines[19], "l >") {
		t.Fatalf("footer = %q", lines[19])
	}
}

func TestViewerConnectorsFollowDrift(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\nx1\nx2\nx3\nc\nd\ne\n", "a\nb\nc\nD\nNEW1\nNEW2\ne\n")
	lines := screen(view)
	row := func(text string, after bool) int {
		t.Helper()
		layout := view.layout()
		for y, line := range lines {
			side := ansi.Cut(line, layout.before, layout.middle)
			if after {
				side = ansi.Cut(line, layout.after, view.width)
			}
			if strings.Contains(side, text) {
				return y
			}
		}
		t.Fatalf("%q not on screen:\n%s", text, strings.Join(lines, "\n"))
		return 0
	}
	// Each side shows only its own lines, so after three deleted lines After is three
	// rows ahead: its "c" sits three rows above Before's.
	if before, after := row(" c", false), row(" c", true); before-after != 3 {
		t.Fatalf("c is on row %d in Before and %d in After", before, after)
	}
	layout := view.layout()
	strip := func(y int) string { return ansi.Cut(lines[y], layout.middle, layout.after) }
	// The deletion's band starts as three rows on Before and ends in a line on After.
	// The deletion's band starts at x1 on Before and ends between b and c on After, so its
	// arrows sit on x1's row and on c's.
	if toAfter, toBefore, ok := view.arrowRows(view.height - 2); !ok || toAfter+1 != row("x1", false) || toBefore+1 != row(" c", true) {
		t.Fatalf("arrows on body rows %d and %d", toAfter, toBefore)
	}
	if got := strip(row("x1", false)); !strings.HasPrefix(got, ">") || !strings.HasSuffix(got, "<") {
		t.Fatalf("deletion connector starts %q", got)
	}
	// Beside Before's c, below the deleted lines, the band has already left Before.
	if got := strip(row(" c", false)); !strings.HasPrefix(got, " ") {
		t.Fatalf("strip beside Before's c = %q", got)
	}
}

func TestViewerColorsBlocksByKind(t *testing.T) {
	view, _ := twoFileView(t, "keep\ngone\nsame\nold\nend\n", "keep\nsame\nnew\nend\nadded\n")
	content := view.View().Content
	theme := view.theme()
	border := func(ink, text string) bool {
		r, g, b := mustHex(ink).RGB255()
		return strings.Contains(content, fmt.Sprintf("38;2;%d;%d;%d", r, g, b)) && strings.Contains(ansi.Strip(content), text)
	}
	if !border(theme.current.ink, "gone") || !border(theme.accent.ink, "old") || !border(theme.incoming.ink, "added") {
		t.Fatal("deleted, modified, and added blocks are not red, blue, and green")
	}
	kinds := map[changeKind]bool{}
	for _, row := range view.rows {
		kinds[row.kind] = true
	}
	if !kinds[deleted] || !kinds[modified] || !kinds[added] {
		t.Fatalf("row kinds = %v", kinds)
	}
}

func TestViewerUnderlinesWhereTheOtherSideChanged(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\nx1\nx2\nc\n", "a\nb\nc\n")
	theme := view.theme()
	r, g, b := mustHex(theme.current.ink).RGB255()
	red := fmt.Sprintf("4;58;2;%d;%d;%d", r, g, b)
	// After has no x1 or x2: the row above where they'd go, b, gets a red line under it,
	// and nothing on Before does.
	if len(view.insertions[sideBeforeIndex]) != 0 || len(view.insertions[sideAfterIndex]) != 1 {
		t.Fatalf("insertions = %v", view.insertions)
	}
	for index, kind := range view.insertions[sideAfterIndex] {
		row := view.renderSideRow(view.layout(), sideAfterIndex, index, nil, 40)
		if kind != deleted || !strings.HasSuffix(strings.TrimSpace(ansi.Strip(row)), "b") || !strings.Contains(row, red) {
			t.Fatalf("underlined After row %d (%v) = %q", index, kind, row)
		}
	}
}

func TestViewerClicksEachSide(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\nx1\nx2\nx3\nc\nd\n", "a\nb\nc\nD\n")
	layout := view.layout()
	lines := screen(view)
	for y, line := range lines {
		if strings.Contains(ansi.Cut(line, layout.after, view.width), "▌D") {
			view.click(layout.after+3, y)
		}
	}
	if line, ok := view.line(view.rows[view.pos.cursor]); !ok || line.After.Text != "D" {
		t.Fatalf("clicking D on After moved the cursor to %+v", line)
	}
}

func TestViewerSidesScrollSeparately(t *testing.T) {
	var base, target strings.Builder
	// Every other line changes, so one hunk runs past the screen on both sides.
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&base, "line %d\n", i)
		if i%2 == 0 {
			fmt.Fprintf(&target, "LINE %d\n", i)
		} else {
			fmt.Fprintf(&target, "line %d\n", i)
		}
	}
	view, _ := twoFileView(t, base.String(), target.String())
	layout := view.layout()
	for range 15 {
		view.key("]") // to a change in the middle, so both sides have scrolled down
	}
	beforeTop, afterTop := view.sideTop(sideBeforeIndex), view.sideTop(sideAfterIndex)

	view.wheel(layout.before+2, 3)
	if view.sideTop(sideBeforeIndex) != beforeTop+3 || view.sideTop(sideAfterIndex) != afterTop {
		t.Fatalf("wheel over Before moved tops to %d / %d", view.sideTop(sideBeforeIndex), view.sideTop(sideAfterIndex))
	}
	view.wheel(layout.after+2, 5)
	if view.sideTop(sideBeforeIndex) != beforeTop+3 || view.sideTop(sideAfterIndex) != afterTop+5 {
		t.Fatalf("wheel over After moved tops to %d / %d", view.sideTop(sideBeforeIndex), view.sideTop(sideAfterIndex))
	}
	view.wheel(layout.middle+1, -2)
	if view.sideTop(sideBeforeIndex) != beforeTop+1 || view.sideTop(sideAfterIndex) != afterTop+3 {
		t.Fatalf("wheel over the connectors moved tops to %d / %d", view.sideTop(sideBeforeIndex), view.sideTop(sideAfterIndex))
	}
	// The connector follows each side: with After scrolled two rows further, it slants up.
	toAfter, toBefore, ok := view.arrowRows(view.height - 2)
	if !ok || toAfter-toBefore != 2 {
		t.Fatalf("arrows on rows %d and %d (%v)", toAfter, toBefore, ok)
	}
	view.key("=")
	if toAfter, toBefore, _ := view.arrowRows(view.height - 2); toAfter != toBefore {
		t.Fatalf("= left the arrows on rows %d and %d", toAfter, toBefore)
	}
	view.key("g")
	if view.sideTop(sideBeforeIndex) != 0 || view.sideTop(sideAfterIndex) != 0 {
		t.Fatal("moving the cursor to the top did not bring both sides along")
	}
}

func TestViewerReadOnlySideHasNoArrow(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\n", "a\nB\n")
	view.editor.Local = nil // as in a --cached review, neither side can be written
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
	if got := testutil.ReadFile(t, dir+"/target.txt"); got != "a\nb\nc\nd\nE\n" {
		t.Fatalf("l wrote %q", got)
	}
	if len(view.changes) != 1 || view.change() != 1 || !strings.Contains(view.status, "Copied 1 line to After") {
		t.Fatalf("after copy: changes %v, current %d, status %q", view.changes, view.change(), view.status)
	}
	view.key("u")
	if got := testutil.ReadFile(t, dir+"/target.txt"); got != "a\nB\nc\nd\nE\n" || len(view.changes) != 2 {
		t.Fatalf("u left %q with %d changes", got, len(view.changes))
	}
	if !view.key("q") {
		t.Fatal("q did not close the viewer")
	}
}

func TestViewerFileListAndClicks(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFile(t, dir, "base.txt", "a\nb\n")
	testutil.WriteFile(t, dir, "one.txt", "a\nB\n")
	testutil.WriteFile(t, dir, "two.txt", "A\nb\n")
	options := diff.Options{LocalFiles: true, Paths: []string{"base.txt", "one.txt", "two.txt"}}
	files, err := diff.Load(t.Context(), dir, options)
	if err != nil {
		t.Fatal(err)
	}
	editor, err := diff.NewEditor(t.Context(), dir, options)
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
