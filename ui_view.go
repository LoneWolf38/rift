package main

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"
)

const middleWidth = 3

// viewLayout holds the columns where each part of the viewer starts and how wide it is.
type viewLayout struct {
	files       int // width of the file list, including its separator
	before      int // first column of Before
	sideWidth   int
	middle      int // first column of the middle column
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
	rest := max(0, v.width-layout.files-middleWidth)
	layout.before = layout.files
	layout.sideWidth = rest / 2
	layout.middle = layout.before + layout.sideWidth
	layout.after = layout.middle + middleWidth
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
	if v.width <= 0 || v.height <= 0 {
		return view
	}
	layout := v.layout()
	lines := make([]string, 0, v.height)
	lines = append(lines, v.header(layout))
	fileList := v.fileList(layout)
	palette := v.theme().syntax
	for y := 0; y < v.height-2; y++ {
		var line strings.Builder
		if layout.files > 0 {
			line.WriteString(fileList[y])
		}
		row := v.pos.top + y
		if row < len(v.rows) {
			line.WriteString(v.renderRow(layout, row, palette))
		} else {
			line.WriteString(strings.Repeat(" ", v.width-layout.files))
		}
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
	out.WriteString(bar.Render(strings.Repeat(" ", middleWidth)))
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
		name := fit(" "+visibleText(entry.path(), false), layout.files-3)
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

func (v *diffView) renderRow(layout viewLayout, index int, palette *chroma.Style) string {
	theme := v.theme()
	row := v.rows[index]
	cursor := index == v.pos.cursor && !v.focusFiles
	width := v.width - layout.files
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
		return base.Foreground(lipgloss.Color(ink)).Render(fit(prefix+visibleText(text, false), width))
	}
	before := v.renderSide(layout, row, line.Before, line.After, sideBefore, base, palette, layout.sideWidth)
	after := v.renderSide(layout, row, line.After, line.Before, sideAfter, base, palette, layout.afterWidth)
	return before + v.renderMiddle(row, line, base) + after
}

// renderMiddle draws the column between the sides: the copy arrows on the first row of
// the cursor's block, and a joining line on the first row of every other block.
func (v *diffView) renderMiddle(row viewRow, line diffRow, base lipgloss.Style) string {
	theme := v.theme()
	changed := line.Before.Changed || line.After.Changed
	if !changed {
		return base.Render(strings.Repeat(" ", middleWidth))
	}
	rows := v.file().Hunks[row.hunk].Rows
	first := row.index == 0 || !(rows[row.index-1].Before.Changed || rows[row.index-1].After.Changed)
	if !first {
		return base.Render(strings.Repeat(" ", middleWidth))
	}
	if _, start, _, ok := v.pos.changeBlock(); ok && !v.focusFiles && v.rowIndexInHunk() >= start {
		if cursorHunk, _, _ := v.pos.rowAt(v.pos.cursor); cursorHunk == row.hunk && start == row.index {
			left, right := v.canPut()
			leftArrow, rightArrow := " ", " "
			if left {
				leftArrow = "<"
			}
			if right {
				rightArrow = ">"
			}
			return base.Foreground(lipgloss.Color(theme.accent.ink)).Bold(true).Render(leftArrow) +
				base.Render(" ") + base.Foreground(lipgloss.Color(theme.incoming.ink)).Bold(true).Render(rightArrow)
		}
	}
	left, right := " ", " "
	if line.Before.Changed {
		left = "─"
	}
	if line.After.Changed {
		right = "─"
	}
	return base.Foreground(lipgloss.Color(theme.accent.ink)).Render(left) +
		base.Foreground(lipgloss.Color(theme.muted)).Render("─") +
		base.Foreground(lipgloss.Color(theme.incoming.ink)).Render(right)
}

// renderSide draws one side of a row: line number, a colored border around changed
// lines (blue for lines leaving Before, green for lines going into After), and the text.
func (v *diffView) renderSide(layout viewLayout, row viewRow, line, opposite diffLine, after bool, base lipgloss.Style, palette *chroma.Style, width int) string {
	theme := v.theme()
	if width <= 0 {
		return ""
	}
	if line.Number == 0 {
		return base.Render(strings.Repeat(" ", width))
	}
	ink, emphasis := theme.accent.ink, theme.accentWord
	if after {
		ink, emphasis = theme.incoming.ink, theme.incomingWord
	}
	number := fmt.Sprintf("%*d ", layout.numberWidth+1, line.Number)
	numberStyle := base.Foreground(lipgloss.Color(theme.muted))
	leftBorder, rightBorder := " ", " "
	if line.Changed {
		leftBorder, rightBorder = "▌", "▐"
		numberStyle = base.Foreground(lipgloss.Color(ink))
	}
	gutter := numberStyle.Render(number) + base.Foreground(lipgloss.Color(ink)).Render(leftBorder)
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
	return gutter + body + padding + base.Foreground(lipgloss.Color(ink)).Render(rightBorder)
}

// renderLineText colors a line's syntax, marks the words that changed, and dims
// unchanged lines so the changes stand out.
func renderLineText(line, opposite diffLine, tokens []chroma.Token, palette *chroma.Style, base lipgloss.Style, emphasis string, dim bool) string {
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
	hints := []string{"]/[ change"}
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
