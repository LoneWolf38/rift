package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/config"
	"github.com/LoneWolf38/rift/internal/diff"
)

// The merge editor's main view: Local on the left, the merged Result in the middle and
// Remote on the right, drawn like the diff viewer. One header row names the columns,
// changed lines are tinted with a bar beside their number, strips of bands join the
// columns, and the footer shows where you are and the keys. Each column scrolls on its
// own, so they drift apart and the bands bend to follow.

// mergeColumns is where each part of the view sits, in screen columns.
type mergeColumns struct {
	local, leftStrip, middle, rightStrip, remote int // first column of each
	sideWidth, middleWidth, stripWidth           int
}

// columns splits the width as the diff viewer does, with its strip widths.
func (a *mergeApp) columns() mergeColumns {
	strip := narrowMiddleWidth
	switch {
	case a.width >= 150:
		strip = wideMiddleWidth
	case a.width >= 90:
		strip = middleWidth
	}
	side := max(0, (a.width-2*strip)/3)
	middle := max(0, a.width-2*strip-2*side)
	return mergeColumns{
		local: 0, leftStrip: side, middle: side + strip, rightStrip: side + strip + middle, remote: side + 2*strip + middle,
		sideWidth: side, middleWidth: middle, stripWidth: strip,
	}
}

// bodyRows is the height of the code area, between the header and the footer.
func (a *mergeApp) bodyRows() int { return max(0, a.height-2) }

// rebuild lays out the controller's draft again when it or the mode changed.
func (a *mergeApp) rebuild() {
	c := a.controller
	if c.file == nil || c.draft == nil {
		a.merged = nil
		return
	}
	editing := c.editMode != mergeReviewMode
	key := mergeLayoutKey{c.file, c.draft.text, editing}
	if a.merged != nil && key == a.mergedKey {
		return
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	layout, err := buildMergeLayout(ctx, c.file, c.draft, &a.hunks, editing)
	if err != nil {
		c.status = "Could not compare the versions: " + err.Error()
		return
	}
	if a.mergedKey.file != c.file {
		a.tops = [3]int{}
		a.sideTokens = [3][][]chroma.Token{
			highlightLines(c.file.path, layout.local), highlightLines(c.file.path, layout.remote), highlightLines(c.file.path, layout.base),
		}
	}
	texts := make([]string, len(layout.middle))
	for i, row := range layout.middle {
		texts[i] = row.text
	}
	a.middleTokens = highlightLines(c.file.path, texts)
	a.merged, a.mergedKey = layout, key
	a.clampScroll()
}

type mergeLayoutKey struct {
	file    *mergeFile
	text    string
	editing bool
}

// The three columns scroll independently, like the diff viewer's sides: tops holds the
// first line on screen of Local, Result and Remote.
const (
	localColumn = iota
	middleColumn
	remoteColumn
)

// columnLength is how many lines a column has.
func (a *mergeApp) columnLength(column int) int {
	switch column {
	case localColumn:
		return len(a.merged.local)
	case remoteColumn:
		return len(a.merged.remote)
	}
	return len(a.merged.middle)
}

func (a *mergeApp) clampScroll() {
	if a.merged == nil {
		return
	}
	for column := range a.tops {
		a.tops[column] = max(0, min(a.tops[column], a.columnLength(column)-a.bodyRows()))
	}
}

func (a *mergeApp) localTop() int  { return a.tops[localColumn] }
func (a *mergeApp) middleTop() int { return a.tops[middleColumn] }
func (a *mergeApp) remoteTop() int { return a.tops[remoteColumn] }

// scrollColumns scrolls the given columns by step lines each.
func (a *mergeApp) scrollColumns(step int, columns ...int) {
	for _, column := range columns {
		a.tops[column] += step
	}
	a.clampScroll()
}

// scrollAll scrolls every column by step lines.
func (a *mergeApp) scrollAll(step int) {
	a.scrollColumns(step, localColumn, middleColumn, remoteColumn)
}

// alignColumns brings Local and Remote level with Result's top line, as = does in the
// diff viewer.
func (a *mergeApp) alignColumns() {
	layout := a.merged
	top := a.middleTop()
	local, remote := len(layout.local), len(layout.remote)
	for _, row := range layout.sides {
		if row.middle < top {
			continue
		}
		if row.local >= 0 && local == len(layout.local) {
			local = row.local
		}
		if row.remote >= 0 && remote == len(layout.remote) {
			remote = row.remote
		}
		if local < len(layout.local) && remote < len(layout.remote) {
			break
		}
	}
	a.tops[localColumn], a.tops[remoteColumn] = local, remote
	a.clampScroll()
}

// followConflict brings the selected conflict near the top of every column.
func (a *mergeApp) followConflict() {
	if chunk, ok := a.selectedChunk(); ok {
		a.tops = [3]int{chunk.local.start - 3, chunk.middle.start - 3, chunk.remote.start - 3}
		a.clampScroll()
	}
}

// followCursor keeps the edit cursor's Result row on screen.
func (a *mergeApp) followCursor() {
	draft := a.controller.draft
	if a.merged == nil || len(draft.review) == 0 {
		return
	}
	line := draft.review[draft.reviewRow()].line
	for i, row := range a.merged.middle {
		if row.line != line {
			continue
		}
		top, body := a.middleTop(), a.bodyRows()
		if i < top {
			a.tops[middleColumn] = i
		} else if i >= top+body {
			a.tops[middleColumn] = i - body + 1
		}
		return
	}
}

// columnsKey handles a key while a file is open.
func (a *mergeApp) columnsKey(action paneAction) tea.Cmd {
	c := a.controller
	reviewing := c.editMode == mergeReviewMode && c.confirm == ""
	if reviewing && action.Key == "key" {
		// The config's keybinds apply while reviewing; editing keeps Vim's keys.
		key := a.keys.Translate(action.Stroke)
		if key == "" {
			return nil
		}
		if key != action.Stroke {
			action.Stroke, action.Text = key, ""
			if len(key) == 1 {
				action.Text = key
			}
		}
	}
	if reviewing {
		body := a.bodyRows()
		switch action.Stroke {
		case "j", "down":
			a.scrollAll(1)
			return nil
		case "k", "up":
			a.scrollAll(-1)
			return nil
		case "pgdown", "space", "ctrl+d":
			a.scrollAll(max(1, body-2))
			return nil
		case "pgup", "ctrl+u":
			a.scrollAll(-max(1, body-2))
			return nil
		case "g", "home":
			a.tops = [3]int{}
			return nil
		case "G", "end":
			a.scrollAll(len(a.merged.sides) + len(a.merged.middle))
			return nil
		case "=":
			a.alignColumns()
			return nil
		case "tab", "shift+tab", "ctrl+t", "v":
			return nil
		}
	}
	quit, _ := c.action(resultPane, action)
	if quit {
		return tea.Quit
	}
	a.rebuild()
	switch {
	case c.editMode != mergeReviewMode:
		a.followCursor()
	case strings.Contains("[]123ue", action.Stroke) || action.Stroke == "esc" || action.Stroke == "done-editing":
		a.followConflict()
	}
	return a.refresh()
}

// columnsClick handles a click while a file is open. The arrows on the selected
// conflict take Local or Remote; a click on a conflict selects it; while editing, a
// click in Result moves the cursor.
func (a *mergeApp) columnsClick(x, y int) tea.Cmd {
	if a.merged == nil || y < 1 || y >= 1+a.bodyRows() {
		return nil
	}
	c := a.controller
	cols := a.columns()
	row := y - 1
	editing := c.editMode != mergeReviewMode
	if !editing && c.confirm == "" {
		if take, ok := a.arrowAt(x, row); ok {
			return a.columnsKey(paneAction{Key: "key", Stroke: take, Text: take})
		}
	}
	conflict := 0
	switch {
	case x >= cols.middle && x < cols.middle+cols.middleWidth:
		index := a.middleTop() + row
		if index >= len(a.merged.middle) {
			return nil
		}
		middle := a.merged.middle[index]
		if editing && middle.line >= 0 && c.confirm == "" {
			line := c.draft.lines[middle.line]
			column := x - cols.middle - a.gutterWidth() + c.left[resultPane]
			target := line.start
			if middle.kind != "marker" {
				target += mergeByteAtColumn(middle.text, max(0, column))
			}
			c.action(resultPane, paneAction{Key: "pointer", Stroke: "place-cursor", Step: target, Revision: c.revision})
			a.followCursor()
			return a.refresh()
		}
		conflict = middle.conflict
	case x < cols.sideWidth:
		if line := a.localTop() + row; line < len(a.merged.local) && a.merged.localChunk[line] >= 0 {
			conflict = a.merged.chunks[a.merged.localChunk[line]].conflict
		}
	case x >= cols.remote:
		if line := a.remoteTop() + row; line < len(a.merged.remote) && a.merged.remoteChunk[line] >= 0 {
			conflict = a.merged.chunks[a.merged.remoteChunk[line]].conflict
		}
	}
	if conflict > 0 && !editing && c.confirm == "" {
		c.action(resultPane, paneAction{Key: "pointer", Stroke: "select-conflict", Step: conflict, Revision: c.revision})
		return a.refresh()
	}
	return nil
}

// columnsAt returns the columns the wheel scrolls at screen column x: the column under
// it, or over a strip the two columns beside it, as the diff viewer's strip scrolls
// both sides.
func (a *mergeApp) columnsAt(x int) []int {
	cols := a.columns()
	switch {
	case x < cols.leftStrip:
		return []int{localColumn}
	case x < cols.middle:
		return []int{localColumn, middleColumn}
	case x < cols.rightStrip:
		return []int{middleColumn}
	case x < cols.remote:
		return []int{middleColumn, remoteColumn}
	}
	return []int{remoteColumn}
}

// selectedChunk returns the chunk of the selected conflict.
func (a *mergeApp) selectedChunk() (mergeChunk, bool) {
	c := a.controller
	if a.merged == nil || c.draft.active() == nil || c.draft.problem != nil {
		return mergeChunk{}, false
	}
	for _, chunk := range a.merged.chunks {
		if chunk.conflict == c.draft.selected+1 {
			return chunk, true
		}
	}
	return mergeChunk{}, false
}

// arrowRows returns the screen rows of the selected conflict's arrows: > where its
// band leaves Local, which takes Local, and < where it leaves Remote, which takes
// Remote. Like the diff viewer's, they stay on screen while any of the band does.
func (a *mergeApp) arrowRows() (local, remote int, ok bool) {
	chunk, found := a.selectedChunk()
	if !found || a.controller.editMode != mergeReviewMode || a.controller.confirm != "" {
		return 0, 0, false
	}
	body := a.bodyRows()
	local = chunk.local.start - a.localTop()
	remote = chunk.remote.start - a.remoteTop()
	middle := chunk.middle.start - a.middleTop()
	if max(local, remote, middle) < 0 || min(local, remote, middle) >= body {
		// Every end of the band is off screen.
		return 0, 0, false
	}
	clamp := func(row int) int { return max(0, min(row, body-1)) }
	return clamp(local), clamp(remote), true
}

// arrowAt reports which choice an arrow at a screen cell makes: "1" or "2".
func (a *mergeApp) arrowAt(x, row int) (string, bool) {
	local, remote, ok := a.arrowRows()
	if !ok {
		return "", false
	}
	cols := a.columns()
	switch {
	case row == local && x == cols.leftStrip:
		return "1", true
	case row == remote && x == cols.rightStrip+cols.stripWidth-1:
		return "2", true
	}
	return "", false
}

func (a *mergeApp) numberWidth() int {
	most := 1
	if a.merged != nil {
		most = max(len(a.merged.local), len(a.merged.remote), len(a.merged.middle))
	}
	return len(fmt.Sprint(most))
}

// gutterWidth is the width of a line's number and bar, as in the diff viewer: "  12 ▌".
func (a *mergeApp) gutterWidth() int { return a.numberWidth() + 3 }

// codeLine is one row of a column, ready to draw.
type codeLine struct {
	number    int
	text      string
	tokens    []chroma.Token
	colors    *paneColors // the row's tint and bar; nil for an unchanged line
	emphasis  string
	opposite  string // the line its changed words are found against
	emphasize bool
	none      bool    // past the end of the column
	underline *string // ink of a line under the row: the other columns changed lines here
	cursor    int     // the edit cursor's byte offset plus one, or 0
}

// renderCode draws a row the way the diff viewer draws a side's line: the number, a
// bar on changed lines, and the text, all on the change's tint.
func (a *mergeApp) renderCode(line codeLine, width, left int) string {
	theme := a.theme()
	if width <= 0 {
		return ""
	}
	if line.none {
		return strings.Repeat(" ", width)
	}
	base := lipgloss.NewStyle()
	numberInk, marker := theme.muted, " "
	if line.colors != nil {
		base = base.Background(lipgloss.Color(line.colors.tint))
		numberInk, marker = line.colors.ink, "▌"
	}
	barInk := numberInk
	gutter := base.Foreground(lipgloss.Color(numberInk)).Render(fmt.Sprintf("%*d ", a.numberWidth()+1, line.number)) +
		base.Foreground(lipgloss.Color(barInk)).Render(marker)
	textWidth := width - a.gutterWidth() - 1
	var rendered string
	if textWidth <= 0 {
		rendered = ansi.Truncate(gutter, width, "")
	} else {
		var text string
		if line.cursor > 0 {
			at := min(line.cursor-1, len(line.text))
			before := visibleText(line.text[:at], true)
			rest := visibleText(line.text[at:], true)
			under, after := " ", ""
			if rest != "" {
				cluster, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
				under, after = cluster, rest[len(cluster):]
			}
			text = base.Render(before) + base.Reverse(true).Render(under) + base.Render(after)
		} else {
			self := diff.Line{Text: line.text, Changed: line.emphasize}
			opposite := diff.Line{Text: line.opposite, Changed: line.emphasize}
			text = renderLineText(self, opposite, line.tokens, theme.syntax, base, line.emphasis, false)
		}
		body := ansi.Cut(text, left, left+textWidth)
		rendered = gutter + body + base.Render(strings.Repeat(" ", max(0, textWidth-ansi.StringWidth(body))+1))
	}
	if line.underline != nil {
		rendered = underline(rendered, *line.underline)
	}
	return rendered
}

func tokensAt(tokens [][]chroma.Token, i int) []chroma.Token {
	if i >= 0 && i < len(tokens) {
		return tokens[i]
	}
	return nil
}

// chunkColors returns a chunk's colors in Result and its bands: blue for a change,
// green for an addition or a resolved conflict, red for a deletion, and amber for an
// open conflict.
func chunkColors(theme paneTheme, kind chunkKind) (paneColors, string) {
	switch kind {
	case chunkConflict:
		return theme.warning, theme.accentWord
	case chunkResolved, chunkAdded:
		return theme.incoming, theme.incomingWord
	case chunkDeleted:
		return theme.current, theme.currentWord
	case chunkRejected:
		return theme.neutral, theme.accentWord
	}
	return theme.accent, theme.accentWord
}

// sideBand reports whether a chunk gets a band to one side, and how many of that
// side's lines it has.
func sideBand(chunk mergeChunk, remote bool) (bool, lineSpan) {
	side, changed := chunk.local, chunk.localChanged
	if remote {
		side, changed = chunk.remote, chunk.remoteChanged
	}
	return changed || chunk.kind == chunkConflict || side.len() > 0 && chunk.middleChanged, side
}

// sideLine builds line index of Local, or of Remote.
func (a *mergeApp) sideLine(index int, remote bool) codeLine {
	layout := a.merged
	lines, tokens, chunks := layout.local, a.sideTokens[0], layout.localChunk
	if remote {
		lines, tokens, chunks = layout.remote, a.sideTokens[1], layout.remoteChunk
	}
	if index >= len(lines) {
		return codeLine{none: true}
	}
	out := codeLine{number: index + 1, text: lines[index], tokens: tokensAt(tokens, index)}
	out.underline = a.insertionInk(index, remote)
	c := chunks[index]
	if c < 0 {
		return out
	}
	theme := a.theme()
	chunk := layout.chunks[c]
	changed, start := chunk.localChanged, chunk.local.start
	if remote {
		changed, start = chunk.remoteChanged, chunk.remote.start
	}
	var colors paneColors
	switch {
	case changed || chunk.kind == chunkConflict:
		// This side's own change: green, as the diff viewer colors what was added.
		colors, out.emphasis = theme.incoming, theme.incomingWord
		if b := chunk.base.start + index - start; b < chunk.base.end {
			out.opposite, out.emphasize = layout.base[b], true
		}
	case chunk.middleChanged && chunk.middle.len() == 0:
		colors = theme.current
	case chunk.middleChanged:
		colors = theme.accent
	default:
		return out
	}
	out.colors = &colors
	return out
}

// insertionInk returns the color of a line under a side's line when a band leaves that
// side between it and the next line because the side has no lines in the chunk, as the
// diff viewer marks where the other side added or deleted lines. Nil for none.
func (a *mergeApp) insertionInk(index int, remote bool) *string {
	for _, chunk := range a.merged.chunks {
		drawn, side := sideBand(chunk, remote)
		if drawn && side.len() == 0 && side.start == index+1 {
			colors, _ := chunkColors(a.theme(), chunk.kind)
			return &colors.ink
		}
	}
	return nil
}

// middleLine builds row index of Result.
func (a *mergeApp) middleLine(index int) codeLine {
	layout := a.merged
	if index >= len(layout.middle) {
		return codeLine{none: true}
	}
	row := layout.middle[index]
	out := codeLine{number: index + 1, text: row.text, tokens: tokensAt(a.middleTokens, index)}
	if row.baseLine >= 0 {
		out.tokens = tokensAt(a.sideTokens[2], row.baseLine)
	}
	if row.kind == "marker" {
		out.text, out.tokens = "(empty conflict)", nil
	}
	for _, chunk := range layout.chunks {
		if chunk.middle.len() == 0 && chunk.middle.start == index+1 && chunk.kind != chunkRejected {
			colors, _ := chunkColors(a.theme(), chunk.kind)
			out.underline = &colors.ink
		}
	}
	c := a.controller
	if c.editMode != mergeReviewMode && c.confirm == "" && len(c.draft.review) > 0 && row.line >= 0 {
		cursor := c.draft.review[c.draft.reviewRow()]
		if cursor.line == row.line && cursor.kind == row.kind {
			line := c.draft.lines[row.line]
			out.cursor = 1
			if row.kind != "marker" {
				out.cursor += min(line.end, max(line.start, c.draft.cursor)) - line.start
			}
		}
	}
	if row.chunk < 0 {
		return out
	}
	chunk := layout.chunks[row.chunk]
	if chunk.kind == chunkRejected {
		return out
	}
	colors, word := chunkColors(a.theme(), chunk.kind)
	out.colors, out.emphasis = &colors, word
	if chunk.kind == chunkModified {
		if b := chunk.base.start + index - chunk.middle.start; b < chunk.base.end {
			out.opposite, out.emphasize = layout.base[b], true
		}
	}
	return out
}

// stripBands returns the bands of one strip, Local to Result (right false) or Result
// to Remote, in screen rows, with the selected conflict's arrow.
func (a *mergeApp) stripBands(right bool) []imageBand {
	layout := a.merged
	theme := a.theme()
	sideTop, middleTop, body := a.localTop(), a.middleTop(), a.bodyRows()
	if right {
		sideTop = a.remoteTop()
	}
	localArrow, remoteArrow, arrows := a.arrowRows()
	selected, _ := a.selectedChunk()
	var bands []imageBand
	for _, chunk := range layout.chunks {
		drawn, side := sideBand(chunk, right)
		if !drawn {
			continue
		}
		sideStart := side.start - sideTop
		middleStart := chunk.middle.start - middleTop
		block := screenBlock{
			beforeTop: sideStart, beforeEnd: sideStart + side.len(),
			afterTop: middleStart, afterEnd: middleStart + chunk.middle.len(),
		}
		if right {
			block = screenBlock{
				beforeTop: middleStart, beforeEnd: middleStart + chunk.middle.len(),
				afterTop: sideStart, afterEnd: sideStart + side.len(),
			}
		}
		if max(block.beforeEnd, block.afterEnd) < 0 || min(block.beforeTop, block.afterTop) > body {
			continue
		}
		colors, _ := chunkColors(theme, chunk.kind)
		band := imageBand{block: block, tint: hexColor(colors.tint), ink: hexColor(colors.ink), toAfterRow: -1, toBeforeRow: -1}
		if chunk.kind == chunkConflict {
			band.outline = true
			if arrows && chunk.conflict == selected.conflict {
				if right {
					band.toBeforeRow = remoteArrow
				} else {
					band.toAfterRow = localArrow
				}
			}
		}
		bands = append(bands, band)
	}
	return bands
}

// strip draws one strip's rows: Kitty placeholders when the terminal shows images, or
// bands built from block characters with the arrows on top.
func (a *mergeApp) strip(right bool) []string {
	cols, body := a.columns(), a.bodyRows()
	id := mergeLeftImageID
	if right {
		id = mergeRightImageID
	}
	if a.useImages() {
		return placeholderStrip(id, cols.stripWidth, body)
	}
	cells := make([][]connectorCell, body)
	for y := range cells {
		cells[y] = make([]connectorCell, cols.stripWidth)
	}
	if cols.stripWidth > 0 {
		bands := a.stripBands(right)
		for _, band := range bands {
			shapeBand(cells, band.block, hexString(band.tint))
		}
		for _, band := range bands {
			ink, tint := hexString(band.ink), hexString(band.tint)
			if band.toAfterRow >= 0 && band.toAfterRow < body {
				cells[band.toAfterRow][0] = connectorCell{text: ">", ink: ink, bg: tint, bold: true}
			}
			if band.toBeforeRow >= 0 && band.toBeforeRow < body {
				cells[band.toBeforeRow][cols.stripWidth-1] = connectorCell{text: "<", ink: ink, bg: tint, bold: true}
			}
		}
	}
	return renderConnectorCells(cells)
}

func hexString(c interface{ RGBA() (r, g, b, a uint32) }) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func (a *mergeApp) useImages() bool {
	return a.bands.supported && a.connectorMode == config.ImageConnectors
}

// imagesCmd sends the strips' images when their bands changed.
func (a *mergeApp) imagesCmd() tea.Cmd {
	if !a.useImages() || a.merged == nil {
		return nil
	}
	cols, body := a.columns(), a.bodyRows()
	return tea.Batch(
		a.bands.send(mergeLeftImageID, a.stripBands(false), cols.stripWidth, body),
		a.bands.send(mergeRightImageID, a.stripBands(true), cols.stripWidth, body),
	)
}

// columnsView draws the whole editor while a file is open.
func (a *mergeApp) columnsView() string {
	cols, body := a.columns(), a.bodyRows()
	rows := []string{a.columnsHeader()}
	if a.merged == nil {
		for range body {
			rows = append(rows, strings.Repeat(" ", a.width))
		}
		return strings.Join(append(rows, a.columnsFooter()), "\n")
	}
	left := a.controller.left[resultPane]
	leftStrip, rightStrip := a.strip(false), a.strip(true)
	localTop, middleTop, remoteTop := a.localTop(), a.middleTop(), a.remoteTop()
	for y := range body {
		var line strings.Builder
		line.WriteString(a.renderCode(a.sideLine(localTop+y, false), cols.sideWidth, left))
		line.WriteString(leftStrip[y])
		line.WriteString(a.renderCode(a.middleLine(middleTop+y), cols.middleWidth, left))
		line.WriteString(rightStrip[y])
		line.WriteString(a.renderCode(a.sideLine(remoteTop+y, true), cols.sideWidth, left))
		rows = append(rows, line.String())
	}
	return strings.Join(append(rows, a.columnsFooter()), "\n")
}

// columnsHeader names the columns as the diff viewer names its sides: Local in blue,
// Result, and Remote in green, each with the file's path.
func (a *mergeApp) columnsHeader() string {
	theme := a.theme()
	cols := a.columns()
	bar := lipgloss.NewStyle().Background(lipgloss.Color(theme.surface))
	path := visibleText(a.controller.file.path, false)
	label := func(name, ink string, width int) string {
		return bar.Foreground(lipgloss.Color(ink)).Bold(true).Render(fit(" "+name+"  "+path, width))
	}
	return label("Local", theme.accent.ink, cols.sideWidth) + bar.Render(strings.Repeat(" ", cols.stripWidth)) +
		label("Result", theme.text, cols.middleWidth) + bar.Render(strings.Repeat(" ", cols.stripWidth)) +
		label("Remote", theme.incoming.ink, cols.sideWidth)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// summary counts the chunks by kind: "1 addition, 4 changes".
func (a *mergeApp) summary() string {
	if a.merged == nil {
		return ""
	}
	var added, changed, deleted int
	for _, chunk := range a.merged.chunks {
		switch chunk.kind {
		case chunkAdded:
			added++
		case chunkDeleted:
			deleted++
		case chunkModified, chunkResolved:
			changed++
		}
	}
	var parts []string
	if added > 0 {
		parts = append(parts, plural(added, "addition"))
	}
	if changed > 0 {
		parts = append(parts, plural(changed, "change"))
	}
	if deleted > 0 {
		parts = append(parts, plural(deleted, "deletion"))
	}
	return strings.Join(parts, ", ")
}

// columnsFooter is the diff viewer's footer: where you are on the left, in muted text
// or a status in its tone, and the keys on the right, dropped from the front when the
// line is too narrow.
func (a *mergeApp) columnsFooter() string {
	theme := a.theme()
	c := a.controller
	bar := lipgloss.NewStyle().Background(lipgloss.Color(theme.surface))
	state := c.snapshot(resultPane)
	view := state.Merge
	left := " " + view.Footer
	if summary := a.summary(); summary != "" && c.confirm == "" && c.editMode == mergeReviewMode {
		left += " · " + summary
	}
	ink := theme.muted
	switch view.FooterTone {
	case toneWarning:
		ink = theme.warning.ink
	case toneIncoming:
		ink = theme.incoming.ink
	case toneAccent:
		ink = theme.accent.ink
	}
	if state.Status != "" {
		left, ink = " "+state.Status, theme.warning.ink
	}
	var hints []string
	switch {
	case c.confirm != "":
		hints = []string{"y yes", "n no"}
		ink = theme.warning.ink
	case c.editMode == mergeInsertMode:
		hints = []string{"esc normal", "ctrl+s stage"}
	case c.editMode != mergeReviewMode:
		hints = []string{"i insert", "3 keep block", "esc done", "ctrl+s stage"}
	default:
		hints = []string{"= align", "]/[ conflict", "1 >", "2 <", "3 both", "e edit", "u undo"}
		if !c.direct {
			hints = append(hints, "f files")
		}
		hints = append(hints, "ctrl+s stage", "q quit")
	}
	leftStyle := bar.Foreground(lipgloss.Color(ink))
	right := strings.Join(hints, "  ") + " "
	space := a.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	for space < 1 && len(hints) > 1 {
		hints = hints[1:]
		right = strings.Join(hints, "  ") + " "
		space = a.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	}
	if space < 1 {
		return leftStyle.Render(fit(left, a.width))
	}
	return leftStyle.Render(left) + bar.Render(strings.Repeat(" ", space)) + bar.Foreground(lipgloss.Color(theme.muted)).Render(right)
}
