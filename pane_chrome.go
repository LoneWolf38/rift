package main

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func (m *paneModel) paneHeader(title, detail string) string {
	theme := m.theme()
	tone := toneNeutral
	switch m.role {
	case beforePane, currentPane:
		tone = toneCurrent
	case afterPane, incomingPane:
		tone = toneIncoming
	case resultPane:
		tone = toneAccent
	}
	colors := theme.colors(tone)
	marker, ink, background := " ", colors.ink, colors.tint
	if m.focused {
		marker, ink, background = "▌", colors.on, colors.solid
	}
	chip := ansi.Truncate(marker+" "+title+" ", m.width, "…")
	header := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(ink)).
		Background(lipgloss.Color(background)).Render(chip)
	if available := m.width - ansi.StringWidth(chip); available > 0 {
		text := ""
		if detail != "" && available > 2 {
			text = "  " + ansi.Truncate(detail, available-2, "…")
		}
		header += lipgloss.NewStyle().Foreground(lipgloss.Color(theme.muted)).
			Background(lipgloss.Color(theme.surface)).
			Render(text + strings.Repeat(" ", available-ansi.StringWidth(text)))
	}
	return header
}

func (m *paneModel) paneStatus(text string, tone paneTone) string {
	theme := m.theme()
	color := theme.muted
	if tone != toneNeutral {
		color = theme.colors(tone).ink
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).
		Render(ansi.Truncate(visibleText(text, false), m.width, "…"))
}

func joinPaneStatus(left, right string, width int) string {
	padding := width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if padding > 0 {
		return left + strings.Repeat(" ", padding) + right
	}
	return left
}

func (m *paneModel) paneListRow(badge, text string, selected bool) string {
	theme := m.theme()
	row := lipgloss.NewStyle()
	cursor := "  "
	if selected {
		cursor = "› "
		row = row.Bold(true).Background(lipgloss.Color(theme.selection)).Foreground(lipgloss.Color(theme.text))
	}
	prefix := row.Render(cursor)
	if badge != "" {
		color := theme.muted
		switch {
		case strings.HasPrefix(badge, "A"):
			color = theme.incoming.ink
		case strings.HasPrefix(badge, "D"):
			color = theme.current.ink
		case badge == "U" || badge == "◆":
			color = theme.warning.ink
		}
		prefix += row.Foreground(lipgloss.Color(color)).Render(badge) + row.Render("  ")
	}
	available := m.width - ansi.StringWidth(prefix)
	if available <= 0 {
		return ansi.Truncate(prefix, m.width, "")
	}
	text = ansi.Truncate(text, available, "…")
	if selected {
		text += strings.Repeat(" ", max(0, available-ansi.StringWidth(text)))
	}
	return prefix + row.Render(text)
}

func (m *paneModel) firstVisibleFile() int {
	return min(max(0, m.selected-m.body.Height()/2), max(0, len(m.files)-m.body.Height()))
}

func (m *paneModel) diffButtons() []paneButton {
	if m.role == filesPane {
		return []paneButton{{Label: "Close", Compact: "Close", Key: "q"}}
	}
	if m.hunkCount == 0 {
		return nil
	}
	return []paneButton{
		{Label: "Prev Hunk", Compact: "Prev", Key: "[", Disabled: !m.prevHunk},
		{Label: "Next Hunk", Compact: "Next", Key: "]", Disabled: !m.nextHunk, Primary: true, Tone: toneAccent},
	}
}

func (m *paneModel) diffClick(x, y int) paneAction {
	if x < 0 || x >= m.width || y <= 0 || y >= m.height {
		return paneAction{}
	}
	if key := m.buttonAt(x, y); key != "" {
		return m.keyAction(key)
	}
	if m.role == filesPane && y <= m.body.Height() {
		index := m.firstVisibleFile() + y - 1
		if index < len(m.files) {
			return paneAction{Key: "select-file", Step: index}
		}
	}
	if m.role != filesPane && y <= m.body.Height() {
		if row := m.top + y - 1; row < len(m.rows) {
			return paneAction{Key: "cursor-to", Step: row}
		}
	}
	return paneAction{}
}

func (m *paneModel) buttonAt(x, y int) string {
	if x < 0 || x >= m.width || y <= 0 || y >= m.height {
		return ""
	}
	var buttons []paneButton
	if m.role.isMerge() {
		if m.merge == nil {
			return ""
		}
		toolbar, actions, _ := mergeControlRows(m.role, m.height)
		switch y {
		case toolbar:
			buttons = m.merge.Toolbar
		case actions:
			buttons = m.merge.Actions
		}
	} else if y == m.height-1 && m.status == "" {
		buttons = m.diffButtons()
	}
	for _, cell := range paneButtonCells(buttons, m.width) {
		if !cell.button.Disabled && cell.start <= x && x < cell.end {
			return cell.button.Key
		}
	}
	return ""
}

type paneButton struct {
	Label, Compact, Key string
	Shortcut            string
	Primary, Disabled   bool
	Tone                paneTone
}

type paneButtonCell struct {
	button paneButton
	label  string
	start  int
	end    int
}

func paneButtonCells(buttons []paneButton, width int) []paneButtonCell {
	if len(buttons) == 0 || width <= 0 {
		return nil
	}
	if width < 3*len(buttons)-1 {
		chosen := buttons[0]
		for _, button := range buttons {
			if button.Primary && !button.Disabled {
				chosen = button
				break
			}
		}
		buttons = []paneButton{chosen}
	}
	labels := make([]string, len(buttons))
	needed := len(buttons) - 1
	for i, button := range buttons {
		labels[i] = buttonCaption(button.Label, button.Shortcut)
		needed += ansi.StringWidth(labels[i]) + 2
	}
	if needed > width {
		needed = len(buttons) - 1
		for i, button := range buttons {
			labels[i] = buttonCaption(button.Compact, button.Shortcut)
			needed += ansi.StringWidth(labels[i]) + 2
		}
	}
	var cells []paneButtonCell
	column := 0
	for i, button := range buttons {
		label := "[" + labels[i] + "]"
		if needed > width {
			available := (width - column - (len(buttons) - i - 1)) / (len(buttons) - i)
			if available >= 2 {
				name := labels[i]
				if button.Shortcut != "" && ansi.StringWidth(name) > available-2 {
					suffix := " (" + button.Shortcut + ")"
					if space := available - 2 - ansi.StringWidth(suffix); space >= 2 {
						name = ansi.Truncate(button.Compact, space, "…") + suffix
					} else if ansi.StringWidth(button.Shortcut) <= available-2 {
						name = button.Shortcut
					}
				}
				label = "[" + ansi.Truncate(name, available-2, "…") + "]"
			} else {
				label = ansi.Truncate(labels[i], available, "")
			}
		}
		end := column + ansi.StringWidth(label)
		cells = append(cells, paneButtonCell{button, label, column, end})
		column = end + 1
	}
	return cells
}

func buttonCaption(label, shortcut string) string {
	if shortcut == "" {
		return label
	}
	return label + " (" + shortcut + ")"
}

func (m *paneModel) renderPaneButtons(buttons []paneButton, row int) string {
	var result strings.Builder
	theme := m.theme()
	for i, cell := range paneButtonCells(buttons, m.width) {
		if i != 0 {
			result.WriteByte(' ')
		}
		style := lipgloss.NewStyle()
		colors := theme.colors(cell.button.Tone)
		hover := m.pointer.Y == row && cell.start <= m.pointer.X && m.pointer.X < cell.end
		switch {
		case cell.button.Disabled:
			style = style.Foreground(lipgloss.Color(theme.disabled))
		case cell.button.Primary:
			background := colors.solid
			if hover {
				background = colors.hover
			}
			style = style.Bold(true).Background(lipgloss.Color(background)).Foreground(lipgloss.Color(colors.on))
		case hover:
			style = style.Bold(true).Foreground(lipgloss.Color(theme.text)).Background(lipgloss.Color(theme.selection))
		default:
			style = style.Background(lipgloss.Color(theme.surface)).Foreground(lipgloss.Color(theme.text))
		}
		result.WriteString(style.Render(cell.label))
	}
	return result.String()
}
