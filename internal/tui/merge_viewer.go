package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/LoneWolf38/rift/internal/config"
	"github.com/LoneWolf38/rift/internal/diff"
)

var mergeRoles = []paneRole{incomingPane, currentPane, resultPane}

type mergeView struct {
	Title      string
	Path       string
	Footer     string
	FooterTone paneTone
	Rows       []mergeViewRow
	Code       bool
	Editing    bool
	Left       int
	Revision   uint64
	Toolbar    []paneButton
	Actions    []paneButton
}

type mergeViewRow struct {
	Text     string
	Number   int
	Kind     string
	Selected bool
	Cursor   int // Byte offset in Text plus one. Zero means no cursor.
	Click    string
	Target   int
}

type mergeController struct {
	ctx         context.Context
	repo        *mergeRepo
	entries     []mergeEntry
	picker      int
	direct      bool
	finished    bool
	err         error
	file        *mergeFile
	draft       *mergeDraft
	editMode    mergeEditMode
	editPrefix  string
	editUndo    *mergeDraft
	insertEdit  bool
	full        bool
	confirm     string
	status      string
	height      map[paneRole]int
	top         map[paneRole]int
	left        map[paneRole]int
	sources     map[paneRole][]mergeLine
	sourceHunks [2]mergeSpan
	undo        *mergeDraft
	revision    uint64
}

// RunMerge opens the merge editor in this terminal, on options.Paths[0] if given.
func RunMerge(ctx context.Context, options diff.Options) (int, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	repo, err := openMergeRepo(ctx, cwd)
	if err != nil {
		return 1, err
	}
	defer repo.root.Close()

	merge := &mergeController{
		ctx: ctx, repo: repo, direct: len(options.Paths) != 0,
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
		status: config.Active.Summary(),
	}
	if merge.direct {
		path, err := repo.relativePath(cwd, options.Paths[0])
		if err != nil {
			return 1, err
		}
		if err := merge.openFile(path); err != nil {
			return 1, err
		}
	} else {
		merge.entries, err = repo.entries(ctx)
		if err != nil {
			return 1, err
		}
		if len(merge.entries) == 0 {
			fmt.Println("No unmerged files.")
			return 0, nil
		}
	}
	app := newMergeApp(merge)
	_, err = tea.NewProgram(app, tea.WithContext(ctx), tea.WithFilter(filterMergeMotion)).Run()
	if app.bands.supported {
		deleteBandImages(mergeLeftImageID, mergeRightImageID)
	}
	if ctx.Err() != nil {
		err = nil
	}
	code := 0
	if err != nil || merge.err != nil || !merge.finished {
		code, err = 1, errors.Join(err, merge.err)
	}
	return code, err
}

func (m *mergeController) openFile(path string) error {
	stages, err := m.repo.stages(m.ctx, path)
	if err != nil {
		return err
	}
	file, err := m.repo.load(m.ctx, path, stages[path])
	if err != nil {
		return fmt.Errorf("%q: %w", path, err)
	}
	m.showFile(file)
	return nil
}

func (m *mergeController) showFile(file *mergeFile) {
	m.file = file
	m.draft = newMergeDraft(m.file.disk.text, m.file.width)
	m.sources = map[paneRole][]mergeLine{
		currentPane: mergeLines(m.file.current), incomingPane: mergeLines(m.file.incoming),
	}
	m.setEditMode(mergeReviewMode)
	m.full = true
	m.editUndo = nil
	m.undo = nil
	clear(m.left)
	m.followConflict()
}

func (m *mergeController) action(role paneRole, action paneAction) (bool, paneRole) {
	if action.Key == "resize" {
		m.height[role] = max(1, action.Step)
		return false, ""
	}
	pointer := action.Key == "pointer"
	if pointer && action.Revision != m.revision {
		return false, ""
	}
	if action.Key == "wheel" {
		m.revision++
		if m.file == nil {
			if role == resultPane {
				m.picker = max(0, min(len(m.entries)-1, m.picker+action.Step))
			}
		} else {
			m.scroll(role, action.Step)
		}
		return false, ""
	}
	if action.Key != "key" && action.Key != "paste" && !pointer {
		return false, ""
	}
	m.revision++
	key := action.Stroke
	if m.confirm != "" {
		if role == resultPane {
			return m.confirmAction(key), ""
		}
		return false, ""
	}
	if key == "ctrl+t" || key == "shift+tab" || key == "tab" && (m.editMode != mergeInsertMode || role != resultPane) {
		step := 1
		if key == "shift+tab" {
			step = -1
		}
		return false, adjacentPane(mergeRoles, role, step)
	}
	if m.file == nil {
		if pointer && role == resultPane && key == "open-file" && action.Step >= 0 && action.Step < len(m.entries) {
			m.picker, key = action.Step, "enter"
		}
		return m.pickerAction(role, key)
	}
	if pointer && role == resultPane {
		switch key {
		case "select-conflict":
			if m.editMode == mergeReviewMode && action.Step > 0 && action.Step <= len(m.draft.blocks) {
				m.draft.selected = action.Step - 1
				m.draft.jump(0)
				m.followConflict()
				m.status = ""
			}
			return false, ""
		case "place-cursor":
			if action.Step < 0 || action.Step > len(m.draft.text) {
				return false, ""
			}
			m.draft.cursor = action.Step
			if m.editMode != mergeInsertMode {
				m.setEditMode(mergeNormalMode)
			}
			m.draft.selectConflict()
			m.followSources()
			m.followCursor()
			m.status = ""
			return false, resultPane
		}
	}
	if !pointer && role == resultPane && m.editMode != mergeReviewMode && m.handleEditKey(action) {
		return false, ""
	}

	switch key {
	case "ctrl+s":
		if m.draft.problem != nil || len(m.draft.blocks) != 0 {
			m.status = "Resolve all conflict markers before completing the merge."
			return false, resultPane
		}
		m.setEditMode(mergeReviewMode)
		m.confirm = "complete"
		return false, resultPane
	case "ctrl+c", "q", "esc":
		return m.leave(key == "esc" && !m.direct)
	case "files", "f":
		if role == resultPane && !m.direct {
			return m.leave(true)
		}
	case "done-editing":
		m.setEditMode(mergeReviewMode)
		m.followConflict()
	case "insert-mode":
		m.handleEditKey(paneAction{Stroke: "i"})
	case "normal-mode":
		m.handleEditKey(paneAction{Stroke: "esc"})
	case "remove-marker":
		m.handleEditKey(paneAction{Stroke: "D"})
	case "[", "]":
		step := -1
		if key == "]" {
			step = 1
		}
		m.draft.jump(step)
		m.followConflict()
	case "1", "2", "3":
		if m.draft.active() == nil || m.draft.problem != nil {
			return false, ""
		}
		m.undo = new(*m.draft)
		m.draft.accept(key, m.file.current, m.file.incoming)
		m.editUndo = nil
		m.insertEdit = false
		m.followConflict()
	case "u":
		if m.undo != nil {
			m.draft, m.undo = m.undo, nil
			m.editUndo = nil
			m.followConflict()
		}
	case "v":
		m.full = !m.full
		m.followSources()
	case "e":
		if role != resultPane {
			return false, ""
		}
		m.setEditMode(mergeNormalMode)
		m.followCursor()
		return false, resultPane
	case "left":
		m.left[role] = max(0, m.left[role]-4)
	case "right":
		m.left[role] += 4
	default:
		m.scroll(role, scrollStep(key, m.bodyHeight(role)))
	}
	m.status = ""
	return false, ""
}

func (m *mergeController) scroll(role paneRole, step int) {
	last := max(0, m.rowCount(role)-m.bodyHeight(role))
	m.top[role] = max(0, min(last, min(last, m.top[role])+step))
}

func (m *mergeController) pickerAction(role paneRole, key string) (bool, paneRole) {
	if key == "q" || key == "esc" || key == "ctrl+c" {
		return true, ""
	}
	if role != resultPane {
		return false, ""
	}
	if key == "enter" && len(m.entries) > 0 {
		entry := &m.entries[m.picker]
		if entry.reason != "" {
			m.status = entry.reason
		} else {
			// Source blobs and attributes were loaded while building the picker.
			// Read any new working-file edits before initializing Result.
			disk, err := m.repo.snapshot(entry.path)
			switch {
			case err != nil:
				m.status = sentence(err)
			case !mergeText(disk.text):
				m.status = "working file is binary or is not UTF-8"
			default:
				file := *entry.file
				file.disk = disk
				m.showFile(&file)
				m.status = ""
			}
		}
		return false, ""
	}
	step := scrollStep(key, m.bodyHeight(role))
	m.picker = max(0, min(len(m.entries)-1, m.picker+step))
	m.status = ""
	return false, ""
}

func (m *mergeController) leave(back bool) (bool, paneRole) {
	if m.draft.text != m.file.disk.text || m.file.pending {
		m.confirm = "quit"
		if back {
			m.confirm = "back"
		}
		return false, resultPane
	}
	if back {
		m.backToPicker()
		return false, resultPane
	}
	return true, ""
}

func (m *mergeController) backToPicker() {
	m.file, m.draft = nil, nil
	m.setEditMode(mergeReviewMode)
	m.editUndo = nil
	m.status = ""
	m.picker = max(0, min(m.picker, len(m.entries)-1))
}

func (m *mergeController) confirmAction(key string) bool {
	if key == "n" || key == "esc" || key == "ctrl+c" {
		m.confirm = ""
		return false
	}
	if key != "y" {
		return false
	}
	confirmation := m.confirm
	m.confirm = ""
	switch confirmation {
	case "quit":
		return true
	case "back":
		m.backToPicker()
	case "complete":
		if err := m.repo.complete(m.ctx, m.file, m.draft.text); err != nil {
			m.status = sentence(err)
			return false
		}
		if m.direct {
			m.finished = true
			return true
		}
		entries, err := m.repo.entries(m.ctx)
		if err != nil {
			m.err = fmt.Errorf("file staged, could not refresh conflicts: %w", err)
			return true
		}
		m.entries = entries
		if len(m.entries) == 0 {
			m.finished = true
			return true
		}
		path := m.file.path
		m.backToPicker()
		m.status = "Staged " + path
	}
	return false
}

func (m *mergeController) bodyHeight(role paneRole) int {
	if height := m.height[role]; height > 0 {
		return height
	}
	return 18
}

func (m *mergeController) followConflict() {
	m.followSources()
	row := m.draft.reviewRow()
	m.top[resultPane] = max(0, min(row-2, m.rowCount(resultPane)-m.bodyHeight(resultPane)))
}

func (m *mergeController) followSources() {
	m.top[incomingPane], m.top[currentPane] = 0, 0
	m.sourceHunks = [2]mergeSpan{}
	block := m.draft.active()
	if !m.full || block == nil {
		return
	}
	// The working file's nearest pre-conflict line is a useful tie-breaker
	// when the same alternative appears more than once in a source file.
	line := sort.Search(len(m.draft.review), func(i int) bool {
		return m.draft.lines[m.draft.review[i].line].start >= block.whole.start
	})
	for i, role := range []paneRole{incomingPane, currentPane} {
		span := block.incoming
		if role == currentPane {
			span = block.current
		}
		source, lines := m.source(role)
		hunk := sourceHunk(source, lines, m.draft.text[span.start:span.end], line)
		m.sourceHunks[i] = hunk
		m.top[role] = max(0, hunk.start-2)
	}
}

func sourceHunk(source string, lines []mergeLine, excerpt string, near int) mergeSpan {
	near = max(0, min(near, len(lines)-1))
	fallback := mergeSpan{near, near}
	if excerpt == "" {
		return fallback
	}
	alternative := mergeLines(excerpt)
	if strings.HasSuffix(excerpt, "\n") {
		alternative = alternative[:len(alternative)-1]
	}
	matches := func(i int) bool {
		if i < 0 || i+len(alternative) > len(lines) {
			return false
		}
		for j, want := range alternative {
			line := lines[i+j]
			if source[line.start:line.end] != excerpt[want.start:want.end] {
				return false
			}
		}
		return true
	}
	if matches(near) {
		return mergeSpan{near, near + len(alternative)}
	}
	for distance := 1; distance < len(lines); distance++ {
		if i := near - distance; matches(i) {
			return mergeSpan{i, i + len(alternative)}
		}
		if i := near + distance; matches(i) {
			return mergeSpan{i, i + len(alternative)}
		}
	}
	return fallback
}

func (m *mergeController) followCursor() {
	row := m.draft.reviewRow()
	height := m.bodyHeight(resultPane)
	m.top[resultPane] = max(0, min(row, max(m.top[resultPane], row-height+1)))
}

func scrollStep(key string, height int) int {
	switch key {
	case "up", "k":
		return -1
	case "down", "j":
		return 1
	case "pgup":
		return -height
	case "pgdown":
		return height
	}
	return 0
}

func (m *mergeController) source(role paneRole) (string, []mergeLine) {
	source := m.file.current
	if role == incomingPane {
		source = m.file.incoming
	}
	if block := m.draft.active(); !m.full && block != nil {
		span := block.current
		if role == incomingPane {
			span = block.incoming
		}
		source = m.draft.text[span.start:span.end]
		if source == "" {
			return source, nil
		}
		lines := mergeLines(source)
		if strings.HasSuffix(source, "\n") {
			lines = lines[:len(lines)-1]
		}
		return source, lines
	}
	return source, m.sources[role]
}

func (m *mergeController) rowCount(role paneRole) int {
	if role == resultPane {
		return len(m.draft.review)
	}
	_, lines := m.source(role)
	return len(lines)
}

func mergeControl(label, compact, key string) paneButton {
	button := paneButton{Label: label, Compact: compact, Key: key}
	switch key {
	case "enter":
		button.Shortcut = "Enter"
	case "ctrl+s":
		button.Shortcut = "Ctrl+S"
	case "files":
		button.Shortcut = "f"
	default:
		if len(key) == 1 {
			button.Shortcut = key
		}
	}
	return button
}

func mergePrimary(label, compact, key string, enabled bool) paneButton {
	tone := toneAccent
	switch key {
	case "1":
		tone = toneCurrent
	case "2", "ctrl+s":
		tone = toneIncoming
	}
	button := mergeControl(label, compact, key)
	button.Primary, button.Tone, button.Disabled = true, tone, !enabled
	return button
}

func (m *mergeController) snapshot(role paneRole) viewerState {
	view := &mergeView{Title: role.label(), Left: m.left[role], Revision: m.revision}
	state := viewerState{Merge: view, Status: m.status}
	height := m.bodyHeight(role)

	if m.file == nil {
		if role != resultPane {
			key := "1"
			if role == incomingPane {
				key = "2"
			}
			view.Toolbar = []paneButton{mergePrimary("Accept "+role.label(), "Accept", key, false)}
			return state
		}
		view.Title = "Unmerged files"
		view.Footer = fmt.Sprintf("%d files to resolve", len(m.entries))
		view.Actions = []paneButton{mergeControl("Close", "Close", "q"),
			mergePrimary("Open Selected", "Open", "enter", len(m.entries) > 0 && m.entries[m.picker].reason == "")}
		start := max(0, min(m.picker-height/2, len(m.entries)-height))
		for i := start; i < min(len(m.entries), start+height); i++ {
			entry := m.entries[i]
			row := mergeViewRow{Text: entry.path, Selected: i == m.picker, Click: "open-file", Target: i}
			if entry.reason != "" {
				row.Text += "  ·  " + entry.reason
				row.Kind = "disabled"
			}
			view.Rows = append(view.Rows, row)
		}
		return state
	}

	view.Code, view.Path = true, m.file.path
	active := m.draft.active()
	canAccept := active != nil && m.draft.problem == nil && m.confirm == ""
	if role != resultPane {
		key := "1"
		kind := "current"
		if role == incomingPane {
			key, kind = "2", "incoming"
		}
		view.Toolbar = []paneButton{mergePrimary("Accept "+role.label(), "Accept", key, canAccept)}
		if active != nil && m.confirm == "" {
			if m.full {
				view.Toolbar = append(view.Toolbar, mergeControl("Conflict Excerpt", "Excerpt", "v"))
			} else {
				view.Toolbar = append(view.Toolbar, mergeControl("Full Source", "Full", "v"))
			}
		}
		view.Footer = "Full source"
		if active != nil {
			mode := "Excerpt"
			if m.full {
				mode = "Full source"
			}
			view.Footer = fmt.Sprintf("Conflict %d/%d  ·  %s", m.draft.selected+1, len(m.draft.blocks), mode)
		}
		source, lines := m.source(role)
		hunk := m.sourceHunks[0]
		if role == currentPane {
			hunk = m.sourceHunks[1]
		}
		start := min(m.top[role], max(0, len(lines)-height))
		for i := start; i < min(len(lines), start+height); i++ {
			line := lines[i]
			row := mergeViewRow{Text: source[line.start:line.end], Number: i + 1}
			if active != nil && (!m.full || i >= hunk.start && i < hunk.end) {
				row.Kind = kind
			}
			view.Rows = append(view.Rows, row)
		}
		if len(view.Rows) == 0 {
			view.Rows = []mergeViewRow{{Text: "(empty alternative)"}}
		}
		return state
	}

	view.Editing = m.editMode != mergeReviewMode && m.confirm == ""
	m.resultControls(view)
	if m.confirm != "" {
		view.FooterTone = toneWarning
		state.Status = ""
	}
	total := m.rowCount(resultPane)
	start := min(m.top[role], max(0, total-height))
	cursor := m.draft.reviewRow()
	for i := start; i < min(total, start+height); i++ {
		visible := m.draft.review[i]
		line := m.draft.lines[visible.line]
		row := mergeViewRow{
			Number: i + 1, Kind: visible.kind,
			Selected: visible.conflict != 0 && visible.conflict == m.draft.selected+1,
			Click:    "place-cursor", Target: line.start,
		}
		if row.Kind != "marker" {
			row.Text = m.draft.text[line.start:line.end]
		}
		if !view.Editing && visible.conflict != 0 {
			row.Click, row.Target = "select-conflict", visible.conflict
		}
		if view.Editing && i == cursor {
			row.Cursor = 1
			if row.Kind != "marker" {
				row.Cursor += min(line.end, max(line.start, m.draft.cursor)) - line.start
			}
		}
		view.Rows = append(view.Rows, row)
	}
	return state
}

func (m *mergeController) resultControls(view *mergeView) {
	if m.confirm != "" {
		cancel := mergeControl("Cancel", "Cancel", "n")
		confirm := mergeControl("Stage File", "Stage", "y")
		confirm.Primary, confirm.Tone = true, toneIncoming
		switch {
		case m.confirm == "complete":
			view.Footer = "Stage this file?"
		case m.file.pending:
			view.Footer = "Result is saved. Leave without staging?"
			confirm.Label, confirm.Compact, confirm.Tone = "Leave Unstaged", "Leave", toneWarning
		default:
			view.Footer = "Discard draft?"
			confirm.Label, confirm.Compact, confirm.Tone = "Discard Draft", "Discard", toneWarning
		}
		view.Actions = []paneButton{cancel, confirm}
		return
	}

	unresolved := len(m.draft.blocks)
	canComplete := m.draft.problem == nil && unresolved == 0
	if view.Editing {
		done := mergeControl("Done Editing", "Done", "done-editing")
		mode := paneButton{Label: "Insert", Compact: "Insert", Key: "insert-mode", Shortcut: "i"}
		if m.editMode == mergeInsertMode {
			mode = paneButton{Label: "Normal Mode", Compact: "Normal", Key: "normal-mode", Shortcut: "Esc"}
		} else {
			done.Shortcut = "Esc"
		}
		view.Toolbar = []paneButton{mode, done}
		if m.editMode == mergeNormalMode && m.draft.problem != nil && m.draft.review[m.draft.reviewRow()].kind == "marker" {
			view.Toolbar = append(view.Toolbar, paneButton{Label: "Remove Marker", Compact: "Remove", Key: "remove-marker", Shortcut: "D"})
		} else if m.draft.problem == nil && unresolved > 0 {
			keep := mergePrimary("Keep Edited Block", "Keep Block", "3", true)
			if m.editMode == mergeInsertMode {
				keep.Shortcut = ""
			}
			view.Toolbar = append(view.Toolbar, keep)
		}
	} else {
		view.Toolbar = []paneButton{
			mergeControl("Previous", "Prev", "["),
			mergeControl("Next", "Next", "]"),
			mergePrimary("Accept Both", "Both", "3", m.draft.problem == nil && unresolved > 0),
			mergeControl("Edit Result", "Edit", "e"),
		}
		view.Toolbar[0].Disabled = m.draft.selected <= 0
		view.Toolbar[1].Disabled = m.draft.selected < 0 || m.draft.selected+1 >= unresolved
	}
	if !m.direct {
		view.Actions = append(view.Actions, mergeControl("Files", "Files", "files"))
	}
	if m.undo != nil && !view.Editing {
		view.Actions = append(view.Actions, mergeControl("Undo Choice", "Undo", "u"))
	}
	view.Actions = append(view.Actions, mergeControl("Close", "Close", "q"))
	if m.file.pending {
		view.Actions = append(view.Actions, mergePrimary("Retry Staging", "Retry", "ctrl+s", canComplete))
	} else {
		view.Actions = append(view.Actions, mergePrimary("Complete Merge", "Complete", "ctrl+s", canComplete))
	}
	if m.editMode == mergeInsertMode {
		for i := range view.Actions {
			if view.Actions[i].Key != "ctrl+s" {
				view.Actions[i].Shortcut = ""
			}
		}
	}

	switch {
	case view.Editing:
		view.Footer = fmt.Sprintf("%s  ·  %d unresolved", m.editMode, unresolved)
		view.FooterTone = toneAccent
		if m.draft.problem != nil {
			view.Footer = string(m.editMode) + "  ·  " + sentence(m.draft.problem)
			view.FooterTone = toneWarning
		}
	case m.file.pending:
		view.Footer = "Result saved"
		view.FooterTone = toneWarning
	case m.draft.problem != nil:
		view.Footer = sentence(m.draft.problem)
		view.FooterTone = toneWarning
	case unresolved == 0:
		view.Footer = "All conflicts resolved"
		view.FooterTone = toneIncoming
	default:
		view.Footer = fmt.Sprintf("Conflict %d/%d", m.draft.selected+1, unresolved)
	}
}
