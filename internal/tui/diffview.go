// Package tui holds rift's two Bubble Tea programs, the side-by-side diff viewer and the
// three-column merge editor, with the theme they build from the terminal's colors.
package tui

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"

	"github.com/LoneWolf38/rift/internal/config"
	"github.com/LoneWolf38/rift/internal/diff"
)

// diffView is the whole diff viewer in one Bubble Tea program: the file list,
// Before, and After share one cursor and one scroll position.
type diffView struct {
	themeState
	ctx           context.Context
	editor        *diff.Editor
	files         []diff.File
	pos           diffPosition
	rows          []viewRow
	changes       []int    // the first row of each block of changes in rows
	sides         [2][]int // per side, the rows that side shows (see buildSides)
	sidePos       [2][]int // per side and row, the index in sides of the first row at or after it
	sideTops      [2]int   // per side, the index in sides of the row at the top of the screen
	connectorMode config.ConnectorMode
	keys          config.Keymap // the config's keybinds
	bands         bandImage     // the strip's image, in terminals with Kitty graphics
	// per side, the rows just above where a block added or deleted lines on the other
	// side, with the kind of that block: they're underlined in its color
	insertions [2]map[int]changeKind
	tokens     map[tokenKey][][]chroma.Token
	revisions  []int // bumped per file when its diff reloads, to drop old tokens
	focusFiles bool
	fileTop    int
	width      int
	height     int
	horizontal int
	status     string
}

// viewRow is one displayed row. A row with a title spans both sides.
type viewRow struct {
	title       string
	hunk        int
	index       int // row within the hunk
	beforeIndex int // the Before line's index among the hunk's numbered Before lines, or -1
	afterIndex  int
	kind        changeKind // what the change block holding this row does, if any
}

// Indexes into diffView.sides.
const (
	sideBeforeIndex = 0
	sideAfterIndex  = 1
)

// changeKind says what a block of changed lines does, which picks its color: blue for
// lines modified on both sides, green for lines only added, red for lines only deleted.
type changeKind int

const (
	unchanged changeKind = iota
	modified
	added
	deleted
)

type tokenKey struct {
	file, revision, hunk int
	after                bool
}

const (
	sideBefore = false
	sideAfter  = true
)

func newDiffView(ctx context.Context, editor *diff.Editor, files []diff.File) *diffView {
	view := &diffView{
		ctx: ctx, editor: editor, files: files,
		tokens: make(map[tokenKey][][]chroma.Token), revisions: make([]int, len(files)),
		connectorMode: connectorModeFromEnv(), keys: config.NewKeymap(config.DiffActions, config.Active.Keybinds),
	}
	view.selectFile(0)
	view.status = config.Active.Summary()
	return view
}

func (v *diffView) file() diff.File { return v.files[v.pos.selected] }

func (v *diffView) selectFile(index int) {
	height := v.pos.height
	v.pos.selectFile(v.files, index)
	v.pos.height = height
	v.pos.follow()
	v.horizontal = 0
	v.buildRows()
	v.sideTops = [2]int{}
	v.followCursor()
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
				display.kind = blockKind(hunk.Rows[i:])
			} else if changed {
				display.kind = v.rows[len(v.rows)-1].kind
			}
			v.rows = append(v.rows, display)
		}
	}
	if file.TrailingContext > 0 {
		v.rows = append(v.rows, viewRow{title: diff.UnchangedLines(file.TrailingContext), beforeIndex: -1, afterIndex: -1})
	}
	if len(v.rows) == 0 {
		v.rows = append(v.rows, viewRow{title: "No text changes", beforeIndex: -1, afterIndex: -1})
	}
	v.buildSides()
}

// blockKind classifies the change block that starts at rows[0].
func blockKind(rows []diff.Row) changeKind {
	before, after := false, false
	for _, row := range rows {
		if !row.Before.Changed && !row.After.Changed {
			break
		}
		before = before || row.Before.Number != 0
		after = after || row.After.Number != 0
	}
	switch {
	case before && after:
		return modified
	case after:
		return added
	}
	return deleted
}

// buildSides lists, for each side, the rows that side really shows: its own lines and
// every title, without the blank filler that pads the shorter side of a change. Each side
// scrolls through its own list, so the sides drift apart after a block where one has
// more lines, and the connectors between them slant to show it.
func (v *diffView) buildSides() {
	for side := range v.sides {
		v.sides[side] = v.sides[side][:0]
		v.sidePos[side] = v.sidePos[side][:0]
	}
	for index, row := range v.rows {
		for side := range v.sides {
			v.sidePos[side] = append(v.sidePos[side], len(v.sides[side]))
		}
		line, ok := v.line(row)
		if !ok || line.Before.Number != 0 {
			v.sides[sideBeforeIndex] = append(v.sides[sideBeforeIndex], index)
		}
		if !ok || line.After.Number != 0 {
			v.sides[sideAfterIndex] = append(v.sides[sideAfterIndex], index)
		}
	}
	for side := range v.sides {
		v.sidePos[side] = append(v.sidePos[side], len(v.sides[side]))
		v.insertions[side] = make(map[int]changeKind)
	}
	for _, start := range v.changes {
		end := start + 1
		for end < len(v.rows) && v.rows[end].kind != unchanged && !slices.Contains(v.changes, end) {
			end++
		}
		for side := range v.sides {
			if at := v.sidePos[side][start]; at == v.sidePos[side][end] && at > 0 {
				v.insertions[side][at-1] = v.rows[start].kind
			}
		}
	}
}

// sideTop returns the index, in one side's list, of the first row on screen. Each side
// scrolls on its own; the connectors between them follow wherever each side is.
func (v *diffView) sideTop(side int) int {
	return min(max(0, v.sideTops[side]), v.maxSideTop(side))
}

func (v *diffView) maxSideTop(side int) int {
	return max(0, len(v.sides[side])-max(1, v.height-2))
}

// scrollSide scrolls one side by step rows without moving the cursor.
func (v *diffView) scrollSide(side, step int) {
	v.sideTops[side] = min(max(0, v.sideTop(side)+step), v.maxSideTop(side))
}

// cursorIndex returns where the cursor row falls in one side's list. When that side has
// no line on the cursor row, it's the side's next line.
func (v *diffView) cursorIndex(side int) int {
	return min(v.sidePos[side][min(v.pos.cursor, len(v.rows))], max(0, len(v.sides[side])-1))
}

// followCursor scrolls each side just enough to keep the cursor row on screen.
func (v *diffView) followCursor() {
	if v.height <= 2 {
		return // the screen size isn't known yet; the first size message follows the cursor
	}
	height := v.height - 2
	for side := range v.sideTops {
		index, top := v.cursorIndex(side), v.sideTop(side)
		if index < top {
			top = index
		} else if index >= top+height {
			top = index - height + 1
		}
		v.sideTops[side] = min(max(0, top), v.maxSideTop(side))
	}
}

// alignSides scrolls After so the cursor row sits at the same height on both sides.
func (v *diffView) alignSides() {
	offset := v.cursorIndex(sideBeforeIndex) - v.sideTop(sideBeforeIndex)
	v.sideTops[sideAfterIndex] = min(max(0, v.cursorIndex(sideAfterIndex)-offset), v.maxSideTop(sideAfterIndex))
	v.followCursor()
}

// line returns the diff row behind a displayed row, if it is not a title.
func (v *diffView) line(row viewRow) (diff.Row, bool) {
	if row.title != "" {
		return diff.Row{}, false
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
	return v.editor.CanPut(v.file(), v.pos.selected)
}

// put copies the block under the cursor to After (toAfter) or to Before.
func (v *diffView) put(toAfter bool) {
	hunk, start, end, ok := v.pos.changeBlock()
	if !ok {
		v.status = "Move the cursor onto a change to copy it"
		return
	}
	copied, err := v.editor.Put(v.ctx, v.file(), v.pos.selected, hunk, start, end, toAfter)
	if err != nil {
		v.status = sentence(err)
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
	index, err := v.editor.Revert()
	if err != nil {
		v.status = sentence(err)
		return
	}
	if v.refresh(index) {
		v.status = "Undid the last copy"
	}
}

// refresh reloads one file's diff after a write and keeps the view near where it was.
func (v *diffView) refresh(index int) bool {
	fresh, err := v.editor.Reload(v.ctx, v.files[index], index)
	if err != nil {
		v.status = sentence(err)
		return false
	}
	v.files[index] = fresh
	v.revisions[index]++
	top, cursor, sideTops := v.pos.top, v.pos.cursor, v.sideTops
	same := index == v.pos.selected
	v.selectFile(index)
	if same {
		v.pos.top = min(top, v.pos.rowCount-1)
		v.pos.cursor = min(cursor, v.pos.rowCount-1)
		v.pos.follow()
		v.sideTops = sideTops
		v.followCursor()
	}
	return true
}

func (v *diffView) Init() tea.Cmd {
	if v.connectorMode == config.ImageConnectors {
		return tea.Batch(requestTerminalColors(), probeImages())
	}
	return requestTerminalColors()
}

// Update handles msg, then sends the connector strip's image if the bands changed.
func (v *diffView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := v.update(msg)
	if bands := v.bandsCmd(); bands != nil {
		return model, tea.Batch(cmd, bands)
	}
	return model, cmd
}

func (v *diffView) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if v.handleColorMsg(msg) || v.bands.handleImageMsg(msg) {
		return v, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.width, v.height = msg.Width, msg.Height
		v.pos.height = max(1, v.height-2)
		v.pos.follow()
		v.followCursor()
		v.keepFileVisible()
	case tea.FocusMsg:
		// Rex may have changed the theme while the viewer was in the background.
		return v, requestTerminalColors()
	case tea.KeyPressMsg:
		if key := v.keys.Translate(msg.String()); key != "" && v.key(key) {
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
	cursor, selected := v.pos.cursor, v.pos.selected
	defer func() {
		if v.pos.cursor != cursor || v.pos.selected != selected {
			v.followCursor()
		}
	}()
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
	case "=":
		v.alignSides()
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

// wheel scrolls what's under the pointer: the file list, one side, or, over the
// connectors, both sides together.
func (v *diffView) wheel(x, step int) {
	layout := v.layout()
	switch {
	case v.showFiles() && x < layout.files:
		v.fileTop = min(max(0, v.fileTop+step), max(0, len(v.files)-v.pos.height))
	case x < layout.middle:
		v.scrollSide(sideBeforeIndex, step)
	case x >= layout.after:
		v.scrollSide(sideAfterIndex, step)
	default:
		v.scrollSide(sideBeforeIndex, step)
		v.scrollSide(sideAfterIndex, step)
	}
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
	body := y - 1
	switch {
	case x >= layout.middle && x < layout.middle+layout.middleWidth:
		// The copy arrows sit at the ends of the cursor's connector.
		toAfter, toBefore, ok := v.arrowRows(max(0, v.height-2))
		left, right := v.canPut()
		switch {
		case ok && right && x == layout.middle && body == toAfter:
			v.put(true)
		case ok && left && x == layout.middle+layout.middleWidth-1 && body == toBefore:
			v.put(false)
		}
	case x < layout.middle:
		v.clickSide(sideBeforeIndex, body)
	default:
		v.clickSide(sideAfterIndex, body)
	}
}

// clickSide moves the cursor to the row shown at a body row of one side.
func (v *diffView) clickSide(side, body int) {
	index := v.sideTop(side) + body
	if index < 0 || index >= len(v.sides[side]) {
		return
	}
	v.pos.moveCursor(v.sides[side][index] - v.pos.cursor)
	v.followCursor()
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
func runDiffView(ctx context.Context, dir string, options diff.Options, files []diff.File) (int, error) {
	editor, err := diff.NewEditor(ctx, dir, options)
	if err != nil {
		return 1, err
	}
	view := newDiffView(ctx, editor, files)
	_, err = tea.NewProgram(view, tea.WithContext(ctx)).Run()
	if view.bands.supported {
		deleteBandImages(bandImageID)
	}
	if err != nil && ctx.Err() == nil {
		return 1, err
	}
	if options.NoIndex {
		return 1, nil
	}
	return 0, nil
}
