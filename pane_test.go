package main

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

func TestSyntaxAndDiffHighlighting(t *testing.T) {
	source := []string{"package main", "", "var text = \"雪\""}
	tokens := highlightLines("example.go", source)
	if len(tokens) != len(source) || tokens[0][0].Type != chroma.KeywordNamespace {
		t.Fatalf("Go lexer did not color package declaration: %#v", tokens)
	}
	plain := highlightLines("example.unknown-extension", source)
	if plain[0][0].Type != chroma.Text {
		t.Fatalf("unknown language is not plain text: %#v", plain)
	}
	model := &paneModel{role: afterPane, width: 40, numberSize: 1, body: viewport.New()}
	row := paneRow{line: diffLine{Number: 1, Changed: true}}
	rendered := model.renderRow(row, tokens[0], styles.Get("monokai"))
	if !strings.Contains(rendered, "38;") || !strings.Contains(rendered, "48;") ||
		!strings.HasPrefix(ansi.Strip(rendered), "▎ 1 package main") || ansi.StringWidth(rendered) != 40 {
		t.Fatalf("missing syntax color, diff background, or aligned gutter: %q", rendered)
	}

	model.horizontal = 8
	rendered = model.renderRow(row, tokens[0], styles.Get("monokai"))
	if !strings.HasPrefix(ansi.Strip(rendered), "▎ 1 main") {
		t.Fatalf("scrolling moved the gutter: %q", rendered)
	}
	if visibleText("evil\x1b[2J\rnext", false) != "evil\\x1b[2J\\x0dnext" {
		t.Fatal("terminal controls were not escaped")
	}
}

func TestPaneChromeReactsToFocusAndHover(t *testing.T) {
	pane := &paneModel{role: afterPane, width: 52, height: 10, hunk: 1, hunkCount: 2, nextHunk: true}
	before := pane.paneHeader("After", "report.go")
	pane.Update(tea.FocusMsg{})
	after := pane.paneHeader("After", "report.go")
	if before == after || !strings.HasPrefix(ansi.Strip(after), "▌ After") || ansi.StringWidth(after) != 52 {
		t.Fatalf("missing focus indicator: %q", after)
	}
	buttons := pane.diffButtons()
	cells := paneButtonCells(buttons, pane.width)
	previous := tea.MouseMotionMsg{X: cells[0].start, Y: 9}
	if filterPaneMotion(pane, previous) != nil {
		t.Fatal("disabled button tracked hover")
	}
	normal := pane.renderPaneButtons(buttons, 9)
	next := tea.MouseMotionMsg{X: cells[1].start, Y: 9}
	if filterPaneMotion(pane, next) == nil {
		t.Fatal("mouse entering enabled button was dropped")
	}
	pane.Update(next)
	hover := pane.renderPaneButtons(buttons, 9)
	if normal == hover || ansi.Strip(normal) != ansi.Strip(hover) {
		t.Fatalf("hover should change only styling: %q", hover)
	}
	pane.Update(tea.BlurMsg{})
	if pane.focused || pane.renderPaneButtons(buttons, 9) != normal {
		t.Fatal("blur did not clear focus and hover")
	}
}

func TestDiffPositionFollowsHunks(t *testing.T) {
	files := []diffFile{{Hunks: []diffHunk{{Header: "first", Rows: make([]diffRow, 4)}, {Header: "second", Rows: make([]diffRow, 2)}}}, {}}
	var position diffPosition
	position.selectFile(files, 0)
	position.jump(1)
	if position.top != 5 {
		t.Fatalf("next hunk starts at %d", position.top)
	}
	position.scroll(100)
	if position.top != 7 {
		t.Fatalf("scroll exceeded last row: %d", position.top)
	}
	position.jump(-1)
	position.jump(-1)
	if position.top != 0 {
		t.Fatalf("previous hunk starts at %d", position.top)
	}
	position.selectFile(files, 1)
	position.scroll(100)
	if position.top != 0 || position.selected != 1 {
		t.Fatalf("metadata-only file has invalid position: %#v", position)
	}
}

func TestChangedWordsKeepSyntaxForeground(t *testing.T) {
	old := diffLine{Number: 1, Text: `const animal = "cat"`, Changed: true}
	after := diffLine{Number: 1, Text: `const animal = "dog"`, Changed: true}
	spans := changedText(after, old)
	if len(spans) != 1 || after.Text[spans[0].start:spans[0].end] != "dog" {
		t.Fatalf("wrong changed text: %v", spans)
	}
	model := &paneModel{role: afterPane, width: 40, numberSize: 1}
	rendered := model.renderRow(paneRow{line: after, opposite: old}, highlightLines("example.go", []string{after.Text})[0], styles.Get("monokai"))
	if !strings.Contains(rendered, "48;2;49;92;65mdog") || !strings.Contains(rendered, "38;2;") {
		t.Fatalf("missing word emphasis or syntax foreground: %q", rendered)
	}
}

func TestDiffChromeSelectsVisibleFilesAndHunks(t *testing.T) {
	list := &paneModel{
		role: filesPane, width: 30, height: 5, selected: 3, body: viewport.New(),
		files: []fileEntry{{Path: "one"}, {Path: "two"}, {Path: "three"}, {Status: "M", Path: "four"}, {Path: "five"}},
	}
	list.body.SetHeight(3)
	if action := list.diffClick(10, 1); action.Key != "select-file" || action.Step != 2 {
		t.Fatalf("clicked the wrong visible file: %#v", action)
	}
	if action := list.diffClick(3, 4); action.Key != "quit" {
		t.Fatalf("close button returned %#v", action)
	}
	if got := ansi.Strip(list.renderFiles()[1]); !strings.HasPrefix(got, "› M  four") || ansi.StringWidth(got) != list.width {
		t.Fatalf("wrong selection row: %q", got)
	}

	diff := &paneModel{role: afterPane, width: 44, height: 9, hunk: 1, hunkCount: 2, nextHunk: true,
		file: &diffFile{OldPath: "old.go", NewPath: "new.go"}, added: 3, removed: 1}
	cells := paneButtonCells(diff.diffButtons(), diff.width)
	if action := diff.diffClick(cells[0].start, 8); action.Key != "" {
		t.Fatalf("disabled previous button returned %#v", action)
	}
	if action := diff.diffClick(cells[1].start, 8); action.Key != "hunk" || action.Step != 1 {
		t.Fatalf("next button returned %#v", action)
	}
	if got := ansi.Strip(diff.footer()); !strings.Contains(got, "1/2  +3 −1") {
		t.Fatalf("missing diff context: %q", got)
	}
}
