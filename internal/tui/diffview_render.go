package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/diff"
)

// The connector strip between the sides: wide enough for its curves to bend, and
// narrower on small screens.
const (
	wideMiddleWidth   = 9
	middleWidth       = 7
	narrowMiddleWidth = 3
)

// viewLayout holds the columns where each part of the viewer starts and how wide it is.
type viewLayout struct {
	files       int // width of the file list, including its separator
	before      int // first column of Before
	sideWidth   int
	middle      int // first column of the connector strip
	middleWidth int
	after       int // first column of After
	afterWidth  int
	numberWidth int
}

func (v *diffView) layout() viewLayout {
	var layout viewLayout
	if v.showFiles() {
		layout.files = min(max(v.width/5, 18), 36) + 1
		if layout.files > v.width/2 {
			layout.files = 0
		}
	}
	switch space := v.width - layout.files; {
	case space >= 100:
		layout.middleWidth = wideMiddleWidth
	case space >= 60:
		layout.middleWidth = middleWidth
	default:
		layout.middleWidth = narrowMiddleWidth
	}
	rest := max(0, v.width-layout.files-layout.middleWidth)
	layout.before = layout.files
	layout.sideWidth = rest / 2
	layout.middle = layout.before + layout.sideWidth
	layout.after = layout.middle + layout.middleWidth
	layout.afterWidth = rest - layout.sideWidth
	layout.numberWidth = 1
	for _, hunk := range v.file().Hunks {
		for _, row := range hunk.Rows {
			layout.numberWidth = max(layout.numberWidth, len(strconv.Itoa(max(row.Before.Number, row.After.Number))))
		}
	}
	return layout
}

func (v *diffView) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.ReportFocus = true
	view.MouseMode = tea.MouseModeCellMotion
	theme := v.theme()
	view.BackgroundColor, view.ForegroundColor = theme.background, theme.foreground
	if v.width <= 0 || v.height <= 0 {
		return view
	}
	layout := v.layout()
	lines := make([]string, 0, v.height)
	lines = append(lines, v.header(layout))
	fileList := v.fileList(layout)
	palette := v.theme().syntax
	body := max(0, v.height-2)
	var connectors []string
	if v.useImage() {
		connectors = placeholderStrip(bandImageID, layout.middleWidth, body)
	} else {
		connectors = v.connectors(layout, body)
	}
	beforeTop, afterTop := v.sideTop(sideBeforeIndex), v.sideTop(sideAfterIndex)
	for y := 0; y < body; y++ {
		var line strings.Builder
		if layout.files > 0 {
			line.WriteString(fileList[y])
		}
		line.WriteString(v.renderSideRow(layout, sideBeforeIndex, beforeTop+y, palette, layout.sideWidth))
		line.WriteString(connectors[y])
		line.WriteString(v.renderSideRow(layout, sideAfterIndex, afterTop+y, palette, layout.afterWidth))
		lines = append(lines, line.String())
	}
	lines = append(lines, v.footer())
	view.SetContent(strings.Join(lines, "\n"))
	return view
}

func (v *diffView) style() lipgloss.Style { return lipgloss.NewStyle() }

func inkStyle(hex string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)) }

// fit truncates or pads text to exactly width cells.
func fit(text string, width int) string {
	if width <= 0 {
		return ""
	}
	text = ansi.Truncate(text, width, "…")
	return text + strings.Repeat(" ", max(0, width-ansi.StringWidth(text)))
}

func (v *diffView) header(layout viewLayout) string {
	theme := v.theme()
	file := v.file()
	bar := v.style().Background(lipgloss.Color(theme.surface))
	var out strings.Builder
	if layout.files > 0 {
		title := fmt.Sprintf(" Files %d", len(v.files))
		style := bar.Foreground(lipgloss.Color(theme.muted))
		if v.focusFiles {
			style = bar.Foreground(lipgloss.Color(theme.accent.ink)).Bold(true)
		}
		out.WriteString(style.Render(fit(title, layout.files)))
	}
	label := func(name, path, ink string, width int) string {
		text := " " + name + "  " + visibleText(path, false)
		return bar.Foreground(lipgloss.Color(ink)).Bold(true).Render(fit(text, width))
	}
	out.WriteString(label("Before", file.OldPath, theme.accent.ink, layout.sideWidth))
	out.WriteString(bar.Render(strings.Repeat(" ", layout.middleWidth)))
	out.WriteString(label("After", file.NewPath, theme.incoming.ink, layout.afterWidth))
	return out.String()
}

func (v *diffView) fileList(layout viewLayout) []string {
	if layout.files == 0 {
		return nil
	}
	theme := v.theme()
	separator := inkStyle(theme.selection).Render("│")
	rows := make([]string, v.height-2)
	for y := range rows {
		index := v.fileTop + y
		if index >= len(v.files) {
			rows[y] = strings.Repeat(" ", layout.files-1) + separator
			continue
		}
		entry := v.files[index]
		badge := statusBadge(entry.Status)
		style := v.style()
		if index == v.pos.selected {
			style = style.Background(lipgloss.Color(theme.selection)).Bold(true)
			if v.focusFiles {
				style = style.Foreground(lipgloss.Color(theme.accent.ink))
			}
		}
		badgeStyle := style.Foreground(lipgloss.Color(statusInk(theme, entry.Status)))
		name := fit(" "+visibleText(entry.Path(), false), layout.files-3)
		rows[y] = badgeStyle.Render(" "+badge) + style.Render(name) + separator
	}
	return rows
}

func statusBadge(status string) string {
	if status == "" {
		return " "
	}
	return status[:1]
}

func statusInk(theme paneTheme, status string) string {
	switch statusBadge(status) {
	case "A":
		return theme.incoming.ink
	case "D":
		return theme.current.ink
	case "U":
		return theme.warning.ink
	case "=":
		return theme.muted
	}
	return theme.accent.ink
}

// kindColors returns the colors of a change block: blue when lines changed on both
// sides, green when lines were only added, red when lines were only deleted.
func kindColors(theme paneTheme, kind changeKind) (colors paneColors, word string) {
	switch kind {
	case added:
		return theme.incoming, theme.incomingWord
	case deleted:
		return theme.current, theme.currentWord
	}
	return theme.accent, theme.accentWord
}

// renderSideRow draws the row at index in one side's list: a title, or one of that
// side's lines. Past the end of the list it draws blank space.
func (v *diffView) renderSideRow(layout viewLayout, side, index int, palette *chroma.Style, width int) string {
	if width <= 0 {
		return ""
	}
	if index < 0 || index >= len(v.sides[side]) {
		return strings.Repeat(" ", width)
	}
	theme := v.theme()
	rowIndex := v.sides[side][index]
	row := v.rows[rowIndex]
	cursor := rowIndex == v.pos.cursor && !v.focusFiles
	base := v.style()
	if cursor {
		base = base.Background(lipgloss.Color(theme.selection))
	}
	line, ok := v.line(row)
	if !ok {
		text, ink := row.title, theme.muted
		if label, isHunk := hunkLabel(row.title); isHunk {
			text, ink = label, theme.accent.ink
		}
		prefix := "  "
		if cursor {
			prefix = "▶ "
		}
		if side == sideAfterIndex {
			prefix = " "
		}
		return base.Foreground(lipgloss.Color(ink)).Render(fit(prefix+visibleText(text, false), width))
	}
	var rendered string
	if side == sideBeforeIndex {
		rendered = v.renderSide(layout, row, line.Before, line.After, sideBefore, cursor, base, palette, width)
	} else {
		rendered = v.renderSide(layout, row, line.After, line.Before, sideAfter, cursor, base, palette, width)
	}
	if kind, ok := v.insertions[side][index]; ok {
		colors, _ := kindColors(theme, kind)
		rendered = underline(rendered, colors.ink)
	}
	return rendered
}

// underline draws a line in ink under a whole rendered row. It marks where the other
// side added or deleted lines that this side doesn't have.
func underline(rendered, ink string) string {
	r, g, b := mustHex(ink).RGB255()
	on := fmt.Sprintf("\x1b[4;58;2;%d;%d;%dm", r, g, b)
	return on + strings.ReplaceAll(rendered, "\x1b[m", "\x1b[m"+on) + "\x1b[m"
}

// screenBlock is a change block's rows on screen, on each side, as [top, end).
type screenBlock struct {
	start                int // the block's first row in v.rows
	beforeTop, beforeEnd int
	afterTop, afterEnd   int
}

// visibleBlocks returns the change blocks that reach the screen, measured in screen
// rows of each side. A side with no lines in a block gets an empty range where its
// lines would go.
func (v *diffView) visibleBlocks(height int) []screenBlock {
	beforeTop, afterTop := v.sideTop(sideBeforeIndex), v.sideTop(sideAfterIndex)
	var blocks []screenBlock
	for _, start := range v.changes {
		end := start
		for end < len(v.rows) && v.rows[end].kind != unchanged && (end == start || !slices.Contains(v.changes, end)) {
			end++
		}
		block := screenBlock{
			start:     start,
			beforeTop: v.sidePos[sideBeforeIndex][start] - beforeTop,
			beforeEnd: v.sidePos[sideBeforeIndex][end] - beforeTop,
			afterTop:  v.sidePos[sideAfterIndex][start] - afterTop,
			afterEnd:  v.sidePos[sideAfterIndex][end] - afterTop,
		}
		if max(block.beforeEnd, block.afterEnd) < 0 || min(block.beforeTop, block.afterTop) > height {
			continue
		}
		blocks = append(blocks, block)
	}
	return blocks
}

// arrowRows returns the screen rows of the copy arrows on the cursor's block.
func (v *diffView) arrowRows(height int) (toAfter, toBefore int, ok bool) {
	if _, start, _, found := v.pos.changeBlock(); found && !v.focusFiles {
		first := v.pos.cursor - (v.rowIndexInHunk() - start)
		for _, block := range v.visibleBlocks(height) {
			if block.start == first {
				clamp := func(y int) int { return min(max(y, 0), height-1) }
				return clamp(block.beforeTop), clamp(block.afterTop), true
			}
		}
	}
	return 0, 0, false
}

// renderSide draws one side of a row: line number, a marker on changed lines in the
// block's color, and the text on the block's tint.
func (v *diffView) renderSide(layout viewLayout, row viewRow, line, opposite diff.Line, after, cursor bool, base lipgloss.Style, palette *chroma.Style, width int) string {
	theme := v.theme()
	if width <= 0 {
		return ""
	}
	if line.Number == 0 {
		return base.Render(strings.Repeat(" ", width))
	}
	colors, emphasis := kindColors(theme, row.kind)
	number := fmt.Sprintf("%*d ", layout.numberWidth+1, line.Number)
	// A changed line is tinted across the whole side, number included, so its color runs
	// straight into its band in the connector strip. A bar beside the number marks it.
	marker := " "
	if line.Changed {
		marker = "▌"
		if !cursor {
			base = base.Background(lipgloss.Color(colors.tint))
		}
	}
	numberStyle := base.Foreground(lipgloss.Color(theme.muted))
	if line.Changed {
		numberStyle = base.Foreground(lipgloss.Color(colors.ink))
	}
	gutter := numberStyle.Render(number) + base.Foreground(lipgloss.Color(colors.ink)).Render(marker)
	textWidth := width - ansi.StringWidth(number) - 2
	if textWidth <= 0 {
		return ansi.Truncate(gutter, width, "")
	}

	index := row.beforeIndex
	if after {
		index = row.afterIndex
	}
	var tokens []chroma.Token
	if lines := v.sideTokens(row.hunk, after); index >= 0 && index < len(lines) {
		tokens = lines[index]
	}
	text := renderLineText(line, opposite, tokens, palette, base, emphasis, !line.Changed)
	body := ansi.Cut(text, v.horizontal, v.horizontal+textWidth)
	padding := base.Render(strings.Repeat(" ", max(0, textWidth-ansi.StringWidth(body))))
	return gutter + body + padding + base.Render(" ")
}

// renderLineText colors a line's syntax, marks the words that changed, and dims
// unchanged lines so the changes stand out.
func renderLineText(line, opposite diff.Line, tokens []chroma.Token, palette *chroma.Style, base lipgloss.Style, emphasis string, dim bool) string {
	if len(tokens) == 0 {
		tokens = []chroma.Token{{Type: chroma.Text, Value: line.Text}}
	}
	spans := changedText(line, opposite)
	var content strings.Builder
	offset := 0
	for _, token := range tokens {
		tokenStyle := base.Faint(dim)
		if palette != nil {
			entry := palette.Get(token.Type)
			if c := entry.Colour; c.IsSet() {
				tokenStyle = tokenStyle.Foreground(lipgloss.Color(c.String()))
			}
			tokenStyle = tokenStyle.Bold(entry.Bold == chroma.Yes).Italic(entry.Italic == chroma.Yes)
		}
		text := strings.TrimSuffix(token.Value, "\n")
		for len(text) > 0 {
			for len(spans) > 0 && spans[0].end <= offset {
				spans = spans[1:]
			}
			length, segmentStyle := len(text), tokenStyle
			if len(spans) > 0 {
				if offset < spans[0].start {
					length = min(length, spans[0].start-offset)
				} else {
					length = min(length, spans[0].end-offset)
					segmentStyle = segmentStyle.Background(lipgloss.Color(emphasis))
				}
			}
			content.WriteString(segmentStyle.Render(visibleText(text[:length], true)))
			text, offset = text[length:], offset+length
		}
	}
	if line.NoNewline {
		content.WriteString(base.Faint(true).Render("  ⟪no newline⟫"))
	}
	return content.String()
}

func (v *diffView) footer() string {
	theme := v.theme()
	bar := v.style().Background(lipgloss.Color(theme.surface))
	left := fmt.Sprintf(" File %d of %d", v.pos.selected+1, len(v.files))
	if total := len(v.changes); total > 0 {
		left += fmt.Sprintf(" · Change %d of %d", v.change(), total)
	}
	leftStyle := bar.Foreground(lipgloss.Color(theme.muted))
	if v.status != "" {
		left = " " + v.status
		leftStyle = bar.Foreground(lipgloss.Color(theme.warning.ink))
	}
	hints := []string{"= align", "]/[ change"}
	if v.showFiles() {
		hints = append(hints, "}/{ file", "tab files")
	}
	putLeft, putRight := v.canPut()
	if putRight {
		hints = append(hints, "l >")
	}
	if putLeft {
		hints = append(hints, "h <")
	}
	if putLeft || putRight {
		hints = append(hints, "u undo")
	}
	hints = append(hints, "q quit")
	right := strings.Join(hints, "  ") + " "
	space := v.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	for space < 1 && len(hints) > 1 {
		hints = hints[1:]
		right = strings.Join(hints, "  ") + " "
		space = v.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	}
	if space < 1 {
		return leftStyle.Render(fit(left, v.width))
	}
	return leftStyle.Render(left) + bar.Render(strings.Repeat(" ", space)) + bar.Foreground(lipgloss.Color(theme.muted)).Render(right)
}
