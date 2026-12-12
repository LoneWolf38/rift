package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/x/ansi"
)

func (role paneRole) isMerge() bool {
	return role == incomingPane || role == currentPane || role == resultPane
}

func mergeKey(msg tea.KeyPressMsg) paneAction {
	stroke := msg.String()
	if stroke == "escape" {
		stroke = "esc"
	}
	text := msg.Key().Text
	if text == "" && stroke == "space" {
		text = " "
	}
	return paneAction{Key: "key", Stroke: stroke, Text: text}
}

type mergeSyntaxState struct {
	path    string
	source  []string
	tokens  [][]chroma.Token
	pending bool
}

type mergeSyntaxResult struct {
	path   string
	source []string
	tokens [][]chroma.Token
}

func (m *paneModel) requestMergeSyntax() tea.Cmd {
	state := &m.mergeSyntax
	var source []string
	if m.merge.Code {
		source = make([]string, len(m.merge.Rows))
		for i, row := range m.merge.Rows {
			if row.Number > 0 {
				source[i] = row.Text
			}
		}
	}
	if m.merge.Path != state.path || !slices.Equal(source, state.source) {
		state.path, state.source, state.tokens = m.merge.Path, source, nil
	}
	return m.startMergeSyntax()
}

func (m *paneModel) startMergeSyntax() tea.Cmd {
	state := &m.mergeSyntax
	if state.pending || state.tokens != nil || len(state.source) == 0 {
		return nil
	}
	path, source := state.path, state.source
	state.pending = true
	return func() tea.Msg {
		return mergeSyntaxResult{path: path, source: source, tokens: highlightLines(path, source)}
	}
}

func (m *paneModel) renderMerge() tea.View {
	view := paneTerminalView()
	if m.width <= 0 || m.height <= 0 {
		return view
	}
	model := m.merge
	if model == nil {
		view.SetContent(m.role.label() + " · Connecting…")
		return view
	}
	header := m.paneHeader(model.Title, visibleText(model.Path, false))
	if m.height == 1 {
		view.SetContent(header)
		return view
	}
	theme := m.theme()
	palette := styles.Get("monokai")
	if m.light {
		palette = styles.Get("github")
	}

	geometry := m.mergeGeometry()
	width := max(0, m.width-geometry.gutter)

	var rendered []string
	for i, row := range geometry.rows {
		if row.Number == 0 {
			line := visibleText(row.Text, false)
			if row.Kind == "disabled" {
				line = lipgloss.NewStyle().Foreground(lipgloss.Color(theme.muted)).Render(line)
			}
			rendered = append(rendered, m.paneListRow("", line, row.Selected))
			continue
		}
		style := lipgloss.NewStyle()
		switch row.Kind {
		case "marker":
			style = style.Background(lipgloss.Color(theme.warning.tint))
		case "current":
			style = style.Background(lipgloss.Color(theme.current.tint))
		case "incoming":
			style = style.Background(lipgloss.Color(theme.incoming.tint))
		}
		var content strings.Builder
		var tokens []chroma.Token
		if state := m.mergeSyntax; i < len(state.tokens) {
			tokens = state.tokens[i]
		} else {
			tokens = []chroma.Token{{Type: chroma.Text, Value: row.Text}}
		}
		for _, token := range tokens {
			tokenStyle := style
			if color := palette.Get(token.Type).Colour; color.IsSet() {
				tokenStyle = tokenStyle.Foreground(lipgloss.Color(color.String()))
			}
			content.WriteString(tokenStyle.Render(visibleText(strings.TrimSuffix(token.Value, "\n"), true)))
		}
		gutter := style.Foreground(lipgloss.Color(theme.muted)).Render(fmt.Sprintf("%*d ", geometry.gutter-2, row.Number))
		if row.Selected {
			gutter += style.Foreground(lipgloss.Color(theme.accent.ink)).Render("▌")
		} else {
			gutter += style.Render(" ")
		}
		body := ansi.Cut(content.String(), geometry.left, geometry.left+width)
		padding := style.Render(strings.Repeat(" ", max(0, width-ansi.StringWidth(body))))
		rendered = append(rendered, ansi.Truncate(gutter+body+padding, m.width, ""))
	}

	content := make([]string, m.height)
	content[0] = header
	if m.body.Height() > 0 {
		body := m.body
		body.SetContentLines(rendered)
		copy(content[mergeBodyStart:mergeBodyStart+m.body.Height()], strings.Split(body.View(), "\n"))
	}
	toolbar, actions, status := mergeControlRows(m.role, m.height)
	if toolbar >= 0 {
		content[toolbar] = m.renderPaneButtons(model.Toolbar, toolbar)
	}
	if actions >= 0 {
		content[actions] = m.renderPaneButtons(model.Actions, actions)
	}
	if status >= 0 {
		footer, tone := model.Footer, model.FooterTone
		if m.status != "" {
			footer, tone = m.status, toneWarning
		}
		content[status] = m.paneStatus(footer, tone)
	}
	view.SetContent(strings.Join(content, "\n"))
	if geometry.cursorX >= 0 && geometry.cursorX < m.width {
		view.Cursor = tea.NewCursor(geometry.cursorX, geometry.cursorY)
	}
	return view
}

type mergeGeometry struct {
	rows             []mergeViewRow
	left, gutter     int
	cursorX, cursorY int
}

func (m *paneModel) mergeGeometry() mergeGeometry {
	model := m.merge
	g := mergeGeometry{
		rows: model.Rows[:min(len(model.Rows), m.body.Height())],
		left: model.Left, cursorX: -1, cursorY: -1,
	}
	for _, row := range g.rows {
		if row.Number != 0 {
			g.gutter = max(g.gutter, len(strconv.Itoa(row.Number))+2)
		}
	}
	if model.Editing {
		g.left = 0
		for i, row := range g.rows {
			if row.Cursor > 0 {
				column := ansi.StringWidth(visibleText(row.Text[:row.Cursor-1], true))
				g.left = max(0, column-(m.width-g.gutter)+1)
				g.cursorX, g.cursorY = g.gutter+column-g.left, i+mergeBodyStart
				break
			}
		}
	}
	return g
}
