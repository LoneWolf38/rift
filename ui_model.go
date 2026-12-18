package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
)

// diffView is the whole diff viewer in one Bubble Tea program: the file list,
// Before, and After share one cursor and one scroll position.
type diffView struct {
	themeState
	ctx        context.Context
	editor     *diffEditor
	files      []diffFile
	pos        diffPosition
	rows       []viewRow
	changes    []int // the first row of each block of changes in rows
	tokens     map[tokenKey][][]chroma.Token
	revisions  []int // bumped per file when its diff reloads, to drop old tokens
	focusFiles bool
	fileTop    int
	width      int
	height     int
	horizontal int
	status     string
	exitCode   int
}

// viewRow is one displayed row. A row with a title spans both sides.
type viewRow struct {
	title       string
	hunk        int
	index       int // row within the hunk
	beforeIndex int // the Before line's index among the hunk's numbered Before lines, or -1
	afterIndex  int
}

type tokenKey struct {
	file, revision, hunk int
	after                bool
}

const (
	sideBefore = false
	sideAfter  = true
)

func newDiffView(ctx context.Context, editor *diffEditor, files []diffFile) *diffView {
	view := &diffView{
		ctx: ctx, editor: editor, files: files,
		tokens: make(map[tokenKey][][]chroma.Token), revisions: make([]int, len(files)),
	}
	view.selectFile(0)
	return view
}

func (v *diffView) file() diffFile { return v.files[v.pos.selected] }

func (v *diffView) selectFile(index int) {
	height := v.pos.height
	v.pos.selectFile(v.files, index)
	v.pos.height = height
	v.pos.follow()
	v.horizontal = 0
	v.buildRows()
	v.keepFileVisible()
}

// buildRows lists the displayed rows in the same order diffPosition counts them.
func (v *diffView) buildRows() {
	file := v.file()
	v.rows, v.changes = v.rows[:0], v.changes[:0]
	for _, summary := range file.Summary {
		v.rows = append(v.rows, viewRow{title: summary, beforeIndex: -1, afterIndex: -1})
	}
	for h, hunk := range file.Hunks {
		if hunk.Header != "" {
			v.rows = append(v.rows, viewRow{title: hunk.Header, beforeIndex: -1, afterIndex: -1})
		}
		before, after := 0, 0
		for i, row := range hunk.Rows {
			display := viewRow{hunk: h, index: i, beforeIndex: -1, afterIndex: -1}
			if row.Before.Number != 0 {
				display.beforeIndex, before = before, before+1
			}
			if row.After.Number != 0 {
				display.afterIndex, after = after, after+1
			}
			changed := row.Before.Changed || row.After.Changed
			previousChanged := i > 0 && (hunk.Rows[i-1].Before.Changed || hunk.Rows[i-1].After.Changed)
			if changed && !previousChanged {
				v.changes = append(v.changes, len(v.rows))
			}
			v.rows = append(v.rows, display)
		}
	}
	if file.TrailingContext > 0 {
		v.rows = append(v.rows, viewRow{title: unchangedLines(file.TrailingContext), beforeIndex: -1, afterIndex: -1})
	}
	if len(v.rows) == 0 {
		v.rows = append(v.rows, viewRow{title: "No text changes", beforeIndex: -1, afterIndex: -1})
	}
}

// line returns the diff row behind a displayed row, if it is not a title.
func (v *diffView) line(row viewRow) (diffRow, bool) {
	if row.title != "" {
		return diffRow{}, false
	}
	return v.file().Hunks[row.hunk].Rows[row.index], true
}

// sideTokens returns the highlighted lines of one side of a hunk.
func (v *diffView) sideTokens(hunk int, after bool) [][]chroma.Token {
	key := tokenKey{v.pos.selected, v.revisions[v.pos.selected], hunk, after}
	if tokens, ok := v.tokens[key]; ok {
		return tokens
	}
	file := v.file()
	path := file.OldPath
	if after {
		path = file.NewPath
	}
	var source []string
	for _, row := range file.Hunks[hunk].Rows {
		line := row.Before
		if after {
			line = row.After
		}
		if line.Number != 0 {
			source = append(source, line.Text)
		}
	}
	tokens := highlightLines(path, source)
	v.tokens[key] = tokens
	return tokens
}

// change reports which block of changes the cursor is in, counting from 1, or 0.
func (v *diffView) change() int {
	if _, _, _, ok := v.pos.changeBlock(); !ok {
		return 0
	}
	current := 0
	for i, start := range v.changes {
		if start <= v.pos.cursor {
			current = i + 1
		}
	}
	return current
}

// jumpChange moves the cursor to the next or previous block of changes.
func (v *diffView) jumpChange(step int) {
	// Measure from the first row of the block the cursor is in.
	current := v.pos.cursor
	if _, start, _, ok := v.pos.changeBlock(); ok {
		current -= v.rowIndexInHunk() - start
	}
	if step > 0 {
		for _, start := range v.changes {
			if start > current {
				v.pos.moveCursor(start - v.pos.cursor)
				return
			}
		}
		v.status = "Last change in this file"
		return
	}
	for i := len(v.changes) - 1; i >= 0; i-- {
		if v.changes[i] < current {
			v.pos.moveCursor(v.changes[i] - v.pos.cursor)
			return
		}
	}
	v.status = "First change in this file"
}

func (v *diffView) rowIndexInHunk() int {
	_, index, _ := v.pos.rowAt(v.pos.cursor)
	return index
}

func (v *diffView) canPut() (left, right bool) {
	if v.editor == nil {
		return false, false
	}
	return v.editor.canPut(v.file(), v.pos.selected)
}

// put copies the block under the cursor to After (toAfter) or to Before.
func (v *diffView) put(toAfter bool) {
	hunk, start, end, ok := v.pos.changeBlock()
	if !ok {
		v.status = "Move the cursor onto a change to copy it"
		return
	}
	copied, err := v.editor.put(v.ctx, v.file(), v.pos.selected, hunk, start, end, toAfter)
	if err != nil {
		v.status = err.Error()
		return
	}
	side := "Before"
	if toAfter {
		side = "After"
	}
	if v.refresh(v.pos.selected) {
		v.status = fmt.Sprintf("Copied %s to %s (u undoes)", lineCount(copied), side)
	}
	// Like applying a change in Riffle, move on to the next one.
	if v.change() == 0 {
		for _, start := range v.changes {
			if start >= v.pos.cursor {
				v.pos.moveCursor(start - v.pos.cursor)
				break
			}
		}
	}
}

func (v *diffView) undo() {
	index, err := v.editor.revert()
	if err != nil {
		v.status = err.Error()
		return
	}
	if v.refresh(index) {
		v.status = "Undid the last copy"
	}
}

// refresh reloads one file's diff after a write and keeps the view near where it was.
func (v *diffView) refresh(index int) bool {
	fresh, err := v.editor.reload(v.ctx, v.files[index], index)
	if err != nil {
		v.status = err.Error()
		return false
	}
	v.files[index] = fresh
	v.revisions[index]++
	top, cursor := v.pos.top, v.pos.cursor
	same := index == v.pos.selected
	v.selectFile(index)
	if same {
		v.pos.top = min(top, v.pos.rowCount-1)
		v.pos.cursor = min(cursor, v.pos.rowCount-1)
		v.pos.follow()
	}
	return true
}

func (v *diffView) Init() tea.Cmd {
	return requestTerminalColors()
}

func (v *diffView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if v.handleColorMsg(msg) {
		return v, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.width, v.height = msg.Width, msg.Height
		v.pos.height = max(1, v.height-2)
		v.pos.follow()
		v.keepFileVisible()
	case tea.FocusMsg:
		// Rex may have changed the theme while the viewer was in the background.
		return v, requestTerminalColors()
	case tea.KeyPressMsg:
		if v.key(msg.String()) {
			return v, tea.Quit
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			v.click(msg.X, msg.Y)
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			v.wheel(msg.X, -3)
		case tea.MouseWheelDown:
			v.wheel(msg.X, 3)
		case tea.MouseWheelLeft:
			v.horizontal = max(0, v.horizontal-4)
		case tea.MouseWheelRight:
			v.horizontal += 4
		}
	}
	return v, nil
}

// key handles a key press and reports whether the viewer should close.
func (v *diffView) key(key string) bool {
	v.status = ""
	page := max(1, v.pos.height-1)
	if v.focusFiles {
		switch key {
		case "up", "k":
			v.selectFile(max(0, v.pos.selected-1))
			return false
		case "down", "j":
			v.selectFile(min(len(v.files)-1, v.pos.selected+1))
			return false
		case "enter", "l", "right":
			v.focusFiles = false
			return false
		}
	}
	switch key {
	case "q", "esc", "escape", "ctrl+c":
		return true
	case "tab", "shift+tab":
		v.focusFiles = v.showFiles() && !v.focusFiles
	case "up", "k":
		v.pos.moveCursor(-1)
	case "down", "j":
		v.pos.moveCursor(1)
	case "pgup", "ctrl+b", "ctrl+u":
		v.pos.moveCursor(-page)
	case "pgdown", "ctrl+f", "ctrl+d", "space":
		v.pos.moveCursor(page)
	case "g", "home":
		v.pos.moveCursor(-v.pos.cursor)
	case "G", "shift+g", "end":
		v.pos.moveCursor(v.pos.rowCount)
	case "]", "n":
		v.jumpChange(1)
	case "[", "N", "shift+n":
		v.jumpChange(-1)
	case "}":
		v.stepFile(1)
	case "{":
		v.stepFile(-1)
	case "l", ">":
		v.put(true)
	case "h", "<":
		v.put(false)
	case "u":
		v.undo()
	case "left":
		v.horizontal = max(0, v.horizontal-4)
	case "right":
		v.horizontal += 4
	}
	return false
}

func (v *diffView) stepFile(step int) {
	next := v.pos.selected + step
	if next < 0 || next >= len(v.files) {
		v.status = "No more files"
		return
	}
	v.selectFile(next)
}

func (v *diffView) wheel(x, step int) {
	if v.showFiles() && x < v.layout().files {
		v.fileTop = min(max(0, v.fileTop+step), max(0, len(v.files)-v.pos.height))
		return
	}
	v.pos.scroll(step)
}

func (v *diffView) click(x, y int) {
	layout := v.layout()
	if y <= 0 || y >= v.height-1 {
		return
	}
	if v.showFiles() && x < layout.files {
		if index := v.fileTop + y - 1; index < len(v.files) {
			v.focusFiles = true
			v.selectFile(index)
		}
		return
	}
	v.focusFiles = false
	row := v.pos.top + y - 1
	if row >= v.pos.rowCount {
		return
	}
	v.pos.moveCursor(row - v.pos.cursor)
	// The arrows sit in the middle column on the first row of the cursor's block.
	if x >= layout.middle && x < layout.middle+middleWidth {
		if _, start, _, ok := v.pos.changeBlock(); ok && v.rowIndexInHunk() == start {
			left, right := v.canPut()
			switch {
			case x == layout.middle && left:
				v.put(false)
			case x == layout.middle+middleWidth-1 && right:
				v.put(true)
			}
		}
	}
}

func (v *diffView) showFiles() bool { return len(v.files) > 1 }

func (v *diffView) keepFileVisible() {
	height := max(1, v.pos.height)
	if v.pos.selected < v.fileTop {
		v.fileTop = v.pos.selected
	}
	if v.pos.selected >= v.fileTop+height {
		v.fileTop = v.pos.selected - height + 1
	}
}

// runDiffView runs the viewer in this terminal and returns the exit status.
func runDiffView(ctx context.Context, dir string, options diffOptions, files []diffFile) (int, error) {
	editor, err := newDiffEditor(ctx, dir, options)
	if err != nil {
		return 1, err
	}
	view := newDiffView(ctx, editor, files)
	if _, err := tea.NewProgram(view, tea.WithContext(ctx)).Run(); err != nil && ctx.Err() == nil {
		return 1, err
	}
	if options.noIndex {
		return 1, nil
	}
	return 0, nil
}

// recordStatus writes the inline viewer's exit status for the process that opened its layer.
func recordStatus(code int) {
	if path := os.Getenv(envStatus); path != "" {
		_ = os.WriteFile(path, []byte(fmt.Sprint(code)), 0o600)
	}
}
