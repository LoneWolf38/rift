package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/config"
)

func testMergeApp(t *testing.T, base, local, remote, working string) (*mergeApp, *mergeController) {
	t.Helper()
	controller := &mergeController{
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
		file:  &mergeFile{path: "report.go", base: base, current: local, incoming: remote},
		draft: newMergeDraft(working, 7),
	}
	app := newMergeApp(controller)
	app.connectorMode = config.FillConnectors
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 20})
	return app, controller
}

func TestMergeEditorShowsLocalResultAndRemote(t *testing.T) {
	app, controller := testMergeApp(t,
		"one\ntwo\nthree\nfour\n",
		"one\nTWO\nthree\nfour\nlocal end\n",
		"one\ntwo\nthree\nFOUR remote\n",
		"one\nTWO\nthree\n<<<<<<< HEAD\nfour\nlocal end\n=======\nFOUR remote\n>>>>>>> topic\n")
	content := app.View().Content
	lines := strings.Split(ansi.Strip(content), "\n")
	if len(lines) != 20 {
		t.Fatalf("view has %d lines", len(lines))
	}
	cols := app.columns()
	column := func(y, start, width int) string { return ansi.Cut(lines[y], start, start+width) }
	// One header row, as in the diff viewer: each column's name and the path.
	if got := column(0, cols.local, cols.sideWidth); !strings.HasPrefix(got, " Local  report.go") {
		t.Fatalf("Local header = %q", got)
	}
	if !strings.HasPrefix(column(0, cols.middle, cols.middleWidth), " Result  report.go") || !strings.HasPrefix(column(0, cols.remote, cols.sideWidth), " Remote  report.go") {
		t.Fatalf("header = %q", lines[0])
	}
	// Changed lines carry the diff viewer's bar; unchanged ones don't.
	if got := column(2, cols.local, cols.sideWidth); !strings.Contains(got, "2 ▌TWO") {
		t.Fatalf("Local line 2 = %q", got)
	}
	if got := column(2, cols.middle, cols.middleWidth); !strings.Contains(got, "2 ▌TWO") {
		t.Fatalf("Result line 2 = %q", got)
	}
	if got := column(2, cols.remote, cols.sideWidth); !strings.Contains(got, "2 ▌two") {
		t.Fatalf("Remote line 2 = %q", got)
	}
	if got := column(1, cols.local, cols.sideWidth); !strings.Contains(got, "1  one") {
		t.Fatalf("Local line 1 = %q", got)
	}
	// The conflict shows the base's line in Result. No filler rows: Remote runs on, so
	// its line 4 sits level with Local's 4 and nothing is left blank.
	if got := column(4, cols.middle, cols.middleWidth); !strings.Contains(got, "4 ▌four") {
		t.Fatalf("Result conflict row = %q", got)
	}
	if got := column(5, cols.local, cols.sideWidth); !strings.Contains(got, "5 ▌local end") {
		t.Fatalf("Local line 5 = %q", got)
	}
	if got := column(5, cols.remote, cols.sideWidth); strings.TrimSpace(got) != "" {
		t.Fatalf("Remote past its end = %q", got)
	}
	// The selected conflict gets the arrows: > leaving Local, < leaving Remote.
	if got := column(4, cols.leftStrip, cols.stripWidth); !strings.HasPrefix(got, ">") {
		t.Fatalf("left strip at the conflict = %q", got)
	}
	if got := column(4, cols.rightStrip, cols.stripWidth); !strings.HasSuffix(got, "<") {
		t.Fatalf("right strip at the conflict = %q", got)
	}
	if !strings.Contains(lines[19], "Conflict 1/1") || !strings.Contains(lines[19], "q quit") {
		t.Fatalf("footer = %q", lines[19])
	}

	// 2 takes Remote's side of the conflict.
	app.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	if controller.draft.text != "one\nTWO\nthree\nFOUR remote\n" {
		t.Fatalf("2 left %q", controller.draft.text)
	}
	view := ansi.Strip(app.View().Content)
	if !strings.Contains(view, "All conflicts resolved") || !strings.Contains(view, "4 ▌FOUR remote") {
		t.Fatalf("view after the choice:\n%s", view)
	}
	// The unsaved choice makes q ask first; y then closes the editor.
	if _, cmd := app.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); cmd != nil || controller.confirm != "quit" {
		t.Fatalf("q with a draft: confirm %q", controller.confirm)
	}
	if !strings.Contains(ansi.Strip(app.View().Content), "y yes") {
		t.Fatal("the question is not in the footer")
	}
	if _, cmd := app.Update(tea.KeyPressMsg{Code: 'y', Text: "y"}); cmd == nil {
		t.Fatal("y did not close the editor")
	}
}

func TestMergeEditorScrollsSidesAndResultTogether(t *testing.T) {
	var base, local strings.Builder
	for i := range 60 {
		line := "line " + string(rune('a'+i%26)) + "\n"
		base.WriteString(line)
		local.WriteString(line)
		if i == 5 {
			local.WriteString("extra 1\nextra 2\nextra 3\n")
		}
	}
	app, _ := testMergeApp(t, base.String(), local.String(), base.String(), local.String())
	cols := app.columns()
	app.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if app.tops != [3]int{1, 1, 1} {
		t.Fatalf("j scrolled the columns to %v", app.tops)
	}
	// The wheel scrolls only the column under it, and over a strip both beside it.
	app.Update(tea.MouseWheelMsg{X: cols.middle + 2, Y: 5, Button: tea.MouseWheelDown})
	if app.tops != [3]int{1, 4, 1} {
		t.Fatalf("wheel over Result: %v", app.tops)
	}
	app.Update(tea.MouseWheelMsg{X: cols.remote + 2, Y: 5, Button: tea.MouseWheelDown})
	if app.tops != [3]int{1, 4, 4} {
		t.Fatalf("wheel over Remote: %v", app.tops)
	}
	app.Update(tea.MouseWheelMsg{X: cols.leftStrip, Y: 5, Button: tea.MouseWheelDown})
	if app.tops != [3]int{4, 7, 4} {
		t.Fatalf("wheel over the left strip: %v", app.tops)
	}
	// = brings Local and Remote level with Result's top line. Remote lacks Local's three
	// added lines, so the same text sits three lines higher in it.
	app.scrollColumns(20-app.tops[middleColumn], middleColumn)
	app.Update(tea.KeyPressMsg{Code: '=', Text: "="})
	want := app.merged.middle[app.middleTop()].text
	if app.merged.local[app.localTop()] != want || app.merged.remote[app.remoteTop()] != want || app.remoteTop() != 17 {
		t.Fatalf("after =: tops %v, Result %q", app.tops, want)
	}
}

func TestMergeEditorClicksSelectConflicts(t *testing.T) {
	app, controller := testMergeApp(t,
		"a\nb\nc\nd\ne\nf\ng\n",
		"A\nb\nc\nd\ne\nf\nG\n",
		"a1\nb\nc\nd\ne\nf\ng1\n",
		"<<<<<<< HEAD\nA\n=======\na1\n>>>>>>> topic\nb\nc\nd\ne\nf\n<<<<<<< HEAD\nG\n=======\ng1\n>>>>>>> topic\n")
	if controller.draft.selected != 0 {
		t.Fatalf("selected %d", controller.draft.selected)
	}
	cols := app.columns()
	// Result's row 7 is the second conflict.
	app.Update(tea.MouseClickMsg{X: cols.middle + 8, Y: 1 + 6, Button: tea.MouseLeft})
	if controller.draft.selected != 1 {
		t.Fatalf("clicking the second conflict selected %d", controller.draft.selected)
	}
	// Its > arrow takes Local.
	app.Update(tea.MouseClickMsg{X: cols.leftStrip, Y: 1 + 6, Button: tea.MouseLeft})
	if !strings.HasSuffix(controller.draft.text, "f\nG\n") {
		t.Fatalf("the > arrow left %q", controller.draft.text)
	}
}
