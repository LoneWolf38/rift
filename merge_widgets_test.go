package main

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"
)

func TestMergeButtonsSendGuardedActions(t *testing.T) {
	controller := &mergeController{
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
		file:  &mergeFile{path: "report.go", current: "current\n", incoming: "incoming\n"},
		draft: newMergeDraft("ordinary\n<<<<<<< HEAD\ncurrent\n=======\nincoming\n>>>>>>> topic\n", 7),
	}
	result := mergeTestPane(resultPane, 80, 14)
	asPane := func(role paneRole) *paneModel {
		pane := mergeTestPane(role, 40, 12)
		pane.merge = controller.snapshot(role).Merge
		return pane
	}
	button := func(pane *paneModel, key string, toolbar bool) paneAction {
		t.Helper()
		top, bottom, _ := mergeControlRows(pane.role, pane.height)
		buttons, y := pane.merge.Actions, bottom
		if toolbar {
			buttons, y = pane.merge.Toolbar, top
		}
		for _, slot := range paneButtonCells(buttons, pane.width) {
			if slot.button.Key == key {
				return pane.mergeClick(slot.start, y)
			}
		}
		t.Fatalf("button %q missing", key)
		return paneAction{}
	}

	result.merge = controller.snapshot(resultPane).Merge
	if got := ansi.Strip(result.renderMerge().Content); strings.Contains(got, "<<<<<<<") ||
		!strings.Contains(got, "current") || !strings.Contains(got, "incoming") {
		t.Fatalf("result does not show the alternatives: %q", got)
	}
	if action := button(result, "ctrl+s", false); action.Key != "" {
		t.Fatal("disabled completion button responded to a click")
	}

	incoming, current := asPane(incomingPane), asPane(currentPane)
	stale := button(current, "1", true)
	controller.action(incomingPane, button(incoming, "2", true))
	if controller.draft.text != "ordinary\nincoming\n" {
		t.Fatalf("incoming click did not update the result: %q", controller.draft.text)
	}
	controller.action(currentPane, stale)
	if controller.draft.text != "ordinary\nincoming\n" {
		t.Fatal("an old click applied after the result changed")
	}

	result.merge = controller.snapshot(resultPane).Merge
	if got := button(result, "ctrl+s", false); got.Key != "pointer" || got.Stroke != "ctrl+s" {
		t.Fatalf("completion did not become clickable: %#v", got)
	}
	controller.action(resultPane, button(result, "u", false))
	if len(controller.draft.blocks) != 1 || controller.undo != nil {
		t.Fatal("undo did not restore the last conflict")
	}
	result.merge = controller.snapshot(resultPane).Merge
	action := result.mergeClick(0, mergeBodyStart+1)
	if action.Stroke != "select-conflict" || action.Step != 1 {
		t.Fatalf("conflict row was not clickable: %#v", action)
	}
	controller.action(resultPane, action)
	if controller.draft.cursor != strings.Index(controller.draft.text, "current") {
		t.Fatal("clicking a conflict row selected the wrong source offset")
	}
}

func TestNarrowMergeControlsAndCaretHitTesting(t *testing.T) {
	pane := mergeTestPane(resultPane, 24, 10)
	pane.merge = &mergeView{
		Revision: 3, Code: true,
		Actions: []paneButton{
			mergeControl("Undo Choice", "Undo", "u"), mergeControl("Close", "Close", "q"),
			mergePrimary("Complete Merge", "Complete", "ctrl+s", true),
		},
		Rows: []mergeViewRow{{Text: "\t雪é", Number: 1, Click: "place-cursor", Target: 11}},
	}
	_, actions, _ := mergeControlRows(pane.role, pane.height)
	cells := paneButtonCells(pane.merge.Actions, pane.width)
	if last := cells[len(cells)-1]; last.end > pane.width ||
		pane.mergeClick(last.end-1, actions).Stroke != "ctrl+s" {
		t.Fatalf("primary action is clipped at narrow size: %#v", cells)
	}
	action := pane.mergeClick(pane.mergeGeometry().gutter+6, mergeBodyStart)
	if action.Step != 11+len("\t雪") || action.Revision != 3 {
		t.Fatalf("click did not land on a Unicode byte boundary: %#v", action)
	}
}

func TestMergeResultHidesDiff3MarkersWhileEditing(t *testing.T) {
	text := "<<<<<<< HEAD\ncurrent\n||||||| base\nancestor\n=======\nincoming\n>>>>>>> topic\n"
	controller := &mergeController{
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
		file: &mergeFile{path: "file.txt"}, draft: newMergeDraft(text, 7),
	}
	key := func(stroke string) {
		controller.action(resultPane, paneAction{Key: "key", Stroke: stroke})
	}
	check := func() *mergeView {
		t.Helper()
		view := controller.snapshot(resultPane).Merge
		rows := view.Rows
		if len(rows) != 3 || rows[0].Text != "current" || rows[0].Kind != "current" ||
			rows[1].Text != "incoming" || rows[1].Kind != "incoming" || rows[2].Text != "" {
			t.Fatalf("result did not show only the two alternatives: %#v", rows)
		}
		return view
	}
	check()
	key("e")
	key("j")
	key("i")
	key("backspace")
	view := check()
	if view.Rows[1].Cursor != 1 || controller.draft.text != text {
		t.Fatalf("cursor did not skip hidden lines safely: %#v, %q", view.Rows, controller.draft.text)
	}
	controller.action(resultPane, paneAction{Key: "paste", Stroke: "paste", Text: "edited "})
	view = controller.snapshot(resultPane).Merge
	for _, button := range view.Toolbar {
		if button.Label == "Keep Edited Block" {
			controller.action(resultPane, paneAction{Key: "pointer", Stroke: button.Key, Revision: view.Revision})
			break
		}
	}
	if controller.draft.text != "current\nedited incoming\n" || len(controller.draft.blocks) != 0 {
		t.Fatalf("keep edited block did not resolve the draft: %q", controller.draft.text)
	}
}

func TestMergeVimBindingsAndButtonShortcuts(t *testing.T) {
	controller := &mergeController{
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
		file: &mergeFile{path: "file.txt"}, draft: newMergeDraft("first word\nsecond line\n", 7),
	}
	press := func(role paneRole, keys ...string) {
		t.Helper()
		for _, key := range keys {
			controller.action(role, paneAction{Key: "key", Stroke: key, Text: key})
		}
	}
	press(currentPane, "e", "i", "x")
	if controller.editMode != mergeReviewMode || controller.draft.text != "first word\nsecond line\n" {
		t.Fatal("source pane activated editing")
	}
	press(resultPane, "e", "w")
	pane := mergeTestPane(resultPane, 80, 14)
	pane.merge = controller.snapshot(resultPane).Merge
	content := ansi.Strip(pane.renderMerge().Content)
	for _, label := range []string{"Insert (i)", "Done Editing (Esc)", "Complete Merge (Ctrl+S)", "NORMAL"} {
		if !strings.Contains(content, label) {
			t.Fatalf("missing mode or shortcut %q in %q", label, content)
		}
	}
	press(resultPane, "x", "i", "W", "!", "esc")
	if controller.editMode != mergeNormalMode || controller.draft.text != "first W!ord\nsecond line\n" {
		t.Fatalf("Vim insert did not return to Normal mode: %s, %q", controller.editMode, controller.draft.text)
	}
	press(resultPane, "u", "j", "d", "d")
	if controller.draft.text != "first ord\n" {
		t.Fatalf("undo and line deletion produced %q", controller.draft.text)
	}
	press(resultPane, "esc")
	if controller.editMode != mergeReviewMode {
		t.Fatal("Esc did not return to merge review")
	}
}

func mergeTestPane(role paneRole, width, height int) *paneModel {
	pane := &paneModel{role: role, width: width, height: height, body: viewport.New()}
	pane.body.SetWidth(width)
	pane.body.SetHeight(mergeBodyHeight(role, height))
	return pane
}
