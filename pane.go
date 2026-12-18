package main

import (
	"context"
	"encoding/gob"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/sergi/go-diff/diffmatchpatch"
)

type paneModel struct {
	role        paneRole
	connection  net.Conn
	decoder     *gob.Decoder
	encoder     *gob.Encoder
	body        viewport.Model
	width       int
	height      int
	horizontal  int
	selected    int
	top         int
	files       []fileEntry
	file        *diffFile
	status      string
	cursor      int
	putLeft     bool
	putRight    bool
	terminal    termColors
	palette     paneTheme
	focused     bool
	pointer     tea.Position
	rows        []paneRow
	hunks       map[int][][]chroma.Token
	numberSize  int
	added       int
	removed     int
	merge       *mergeView
	mergeSyntax mergeSyntaxState
	hunk        int
	hunkCount   int
	prevHunk    bool
	nextHunk    bool
}

type paneRow struct {
	line      diffLine
	opposite  diffLine
	title     string
	hunk      int
	lineIndex int
}

type paneClosed struct{}

func runPane(ctx context.Context, socket string, role paneRole) error {
	if role.label() == "" {
		return fmt.Errorf("unknown pane %q", role)
	}
	dialer := net.Dialer{Timeout: rexTimeout}
	connection, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return err
	}
	defer connection.Close()
	model := &paneModel{
		role: role, connection: connection, selected: -1, body: viewport.New(),
		decoder: gob.NewDecoder(connection), encoder: gob.NewEncoder(connection),
	}
	connection.SetWriteDeadline(time.Now().Add(rexTimeout))
	if err := model.encoder.Encode(role); err != nil {
		return err
	}
	connection.SetWriteDeadline(time.Time{})

	_, err = tea.NewProgram(model, tea.WithContext(ctx), tea.WithFilter(filterPaneMotion)).Run()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func filterPaneMotion(model tea.Model, msg tea.Msg) tea.Msg {
	motion, ok := msg.(tea.MouseMotionMsg)
	if !ok {
		return msg
	}
	pane, ok := model.(*paneModel)
	if ok && pane.buttonAt(motion.X, motion.Y) == pane.buttonAt(pane.pointer.X, pane.pointer.Y) {
		return nil
	}
	return msg
}

func (m *paneModel) Init() tea.Cmd {
	return tea.Batch(m.readState, requestTerminalColors())
}

// requestTerminalColors asks the terminal for the colors of its Rex theme.
func requestTerminalColors() tea.Cmd {
	return tea.Batch(tea.RequestForegroundColor, tea.RequestBackgroundColor,
		tea.Raw(ansi.RequestLightDarkReport+paletteQuery()))
}

func (m *paneModel) readState() tea.Msg {
	var state viewerState
	if err := m.decoder.Decode(&state); err != nil {
		return paneClosed{}
	}
	return state
}

func (m *paneModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case paneClosed:
		return m, tea.Quit
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.body.SetWidth(m.width)
		if m.role.isMerge() {
			m.body.SetHeight(mergeBodyHeight(m.role, m.height))
			if m.send(paneAction{Key: "resize", Step: m.body.Height()}) != nil {
				return m, tea.Quit
			}
		} else {
			m.body.SetHeight(max(0, m.height-2))
			if m.role != filesPane && m.send(paneAction{Key: "resize", Step: m.body.Height()}) != nil {
				return m, tea.Quit
			}
		}
	case tea.BackgroundColorMsg:
		if msg.Color != nil {
			m.setTerminalColors(func(t *termColors) { t.bg = msg.Color })
		}
	case tea.ForegroundColorMsg:
		if msg.Color != nil {
			m.setTerminalColors(func(t *termColors) { t.fg = msg.Color })
		}
	case uv.DarkColorSchemeEvent:
		m.setTerminalColors(func(t *termColors) { t.scheme = schemeDark })
	case uv.LightColorSchemeEvent:
		m.setTerminalColors(func(t *termColors) { t.scheme = schemeLight })
	case uv.UnknownOscEvent:
		if colors := parsePaletteReply(string(msg)); len(colors) > 0 {
			m.setTerminalColors(func(t *termColors) {
				for index, c := range colors {
					if index < len(t.ansi) {
						t.ansi[index] = c
					}
				}
			})
		}
	case tea.FocusMsg:
		m.focused = true
		// Rex may have changed the block's theme while the pane was unfocused.
		return m, requestTerminalColors()
	case tea.BlurMsg:
		m.focused = false
		m.pointer = tea.Position{X: -1, Y: -1}
	case tea.MouseMotionMsg:
		m.pointer = tea.Position{X: msg.X, Y: msg.Y}
	case viewerState:
		var highlight tea.Cmd
		if msg.Merge != nil {
			m.merge = msg.Merge
			highlight = m.requestMergeSyntax()
		}
		if msg.Files != nil {
			m.files = msg.Files
		}
		if msg.File != nil {
			if m.file == nil || msg.Selected != m.selected {
				m.horizontal = 0
			}
			m.file = msg.File
			m.setRows()
		}
		m.cursor, m.putLeft, m.putRight = msg.Cursor, msg.PutLeft, msg.PutRight
		m.selected, m.top, m.status = msg.Selected, msg.Top, msg.Status
		m.hunk, m.hunkCount, m.prevHunk, m.nextHunk = msg.Hunk, msg.Hunks, msg.PrevHunk, msg.NextHunk
		return m, tea.Batch(m.readState, highlight)
	case mergeSyntaxResult:
		m.mergeSyntax.pending = false
		if msg.path == m.merge.Path && slices.Equal(msg.source, m.mergeSyntax.source) {
			m.mergeSyntax.tokens = msg.tokens
		}
		return m, m.startMergeSyntax()
	case tea.KeyPressMsg:
		var action paneAction
		if m.role.isMerge() {
			action = mergeKey(msg)
		} else {
			action = m.keyAction(msg.String())
		}
		if action.Key != "" && m.send(action) != nil {
			return m, tea.Quit
		}
	case tea.PasteMsg:
		if m.role == resultPane && m.send(paneAction{Key: "paste", Text: msg.Content}) != nil {
			return m, tea.Quit
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			var action paneAction
			if m.role.isMerge() {
				action = m.mergeClick(msg.X, msg.Y)
			} else {
				action = m.diffClick(msg.X, msg.Y)
			}
			if action.Key != "" && m.send(action) != nil {
				return m, tea.Quit
			}
		}
	case tea.MouseWheelMsg:
		step := 0
		if msg.Button == tea.MouseWheelUp {
			step = -3
		} else if msg.Button == tea.MouseWheelDown {
			step = 3
		}
		key := "scroll"
		if m.role.isMerge() {
			key = "wheel"
		} else if m.role == filesPane {
			key = "move"
		}
		if step != 0 && m.send(paneAction{Key: key, Step: step}) != nil {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *paneModel) send(action paneAction) error {
	m.connection.SetWriteDeadline(time.Now().Add(rexTimeout))
	err := m.encoder.Encode(action)
	m.connection.SetWriteDeadline(time.Time{})
	return err
}

func (m *paneModel) keyAction(key string) paneAction {
	switch key {
	case "q", "esc", "escape", "ctrl+c":
		return paneAction{Key: "quit"}
	case "tab":
		return paneAction{Key: "focus"}
	case "shift+tab":
		return paneAction{Key: "focus-back"}
	case "up", "k":
		return paneAction{Key: m.moveKey(), Step: -1}
	case "down", "j":
		return paneAction{Key: m.moveKey(), Step: 1}
	case "pgup":
		return paneAction{Key: m.moveKey(), Step: -max(1, m.body.Height())}
	case "pgdown":
		return paneAction{Key: m.moveKey(), Step: max(1, m.body.Height())}
	case "[":
		return paneAction{Key: "hunk", Step: -1}
	case "]":
		return paneAction{Key: "hunk", Step: 1}
	case "left":
		m.horizontal = max(0, m.horizontal-4)
	case "right":
		m.horizontal += 4
	case "l":
		if m.role != filesPane {
			return paneAction{Key: "put", Step: 1}
		}
	case "h":
		if m.role != filesPane {
			return paneAction{Key: "put", Step: -1}
		}
	case "u":
		return paneAction{Key: "undo"}
	}
	return paneAction{}
}

// moveKey selects a file in the Files pane and moves the cursor in the code panes.
func (m *paneModel) moveKey() string {
	if m.role == filesPane {
		return "move"
	}
	return "cursor"
}

func (m *paneModel) setRows() {
	m.rows = m.rows[:0]
	m.hunks = make(map[int][][]chroma.Token)
	m.numberSize = 1
	m.added, m.removed = 0, 0
	for _, summary := range m.file.Summary {
		m.rows = append(m.rows, paneRow{title: summary})
	}
	for i, hunk := range m.file.Hunks {
		if hunk.Header != "" {
			m.rows = append(m.rows, paneRow{title: hunk.Header})
		}
		lineIndex := 0
		for _, row := range hunk.Rows {
			line, opposite := row.Before, row.After
			if m.role == afterPane {
				line, opposite = opposite, line
			}
			m.rows = append(m.rows, paneRow{line: line, opposite: opposite, hunk: i, lineIndex: lineIndex})
			if row.Before.Changed {
				m.removed++
			}
			if row.After.Changed {
				m.added++
			}
			if line.Number != 0 {
				lineIndex++
			}
			m.numberSize = max(m.numberSize, len(strconv.Itoa(max(row.Before.Number, row.After.Number))))
		}
	}
	if m.file.TrailingContext > 0 {
		m.rows = append(m.rows, paneRow{title: unchangedLines(m.file.TrailingContext)})
	}
	if len(m.rows) == 0 {
		m.rows = append(m.rows, paneRow{title: "No text changes"})
	}
}

func (m *paneModel) hunkTokens(index int) [][]chroma.Token {
	if lines, ok := m.hunks[index]; ok {
		return lines
	}
	path := m.file.OldPath
	if m.role == afterPane {
		path = m.file.NewPath
	}
	var source []string
	for _, row := range m.file.Hunks[index].Rows {
		line := row.Before
		if m.role == afterPane {
			line = row.After
		}
		if line.Number != 0 {
			source = append(source, line.Text)
		}
	}
	lines := highlightLines(path, source)
	m.hunks[index] = lines
	return lines
}

func highlightLines(path string, source []string) [][]chroma.Token {
	lexer := lexers.Match(path)
	text := strings.Join(source, "\n") + "\n"
	if lexer != nil && utf8.ValidString(text) {
		iterator, err := lexer.Tokenise(nil, text)
		if err == nil {
			lines := chroma.SplitTokensIntoLines(iterator.Tokens())
			if len(lines) == len(source) {
				return lines
			}
		}
	}
	lines := make([][]chroma.Token, len(source))
	for i, text := range source {
		lines[i] = []chroma.Token{{Type: chroma.Text, Value: text}}
	}
	return lines
}

func (m *paneModel) View() tea.View {
	if m.role.isMerge() {
		return m.renderMerge()
	}
	view := paneTerminalView()
	if m.width <= 0 || m.height <= 0 {
		return view
	}
	detail := ""
	if m.role == filesPane && len(m.files) > 0 {
		detail = fmt.Sprintf("%d/%d", m.selected+1, len(m.files))
	} else if m.file != nil {
		detail = m.file.OldPath
		if m.role == afterPane {
			detail = m.file.NewPath
		}
	}
	content := []string{m.paneHeader(m.role.label(), visibleText(detail, false))}
	if m.body.Height() > 0 {
		body := m.body
		if m.role == filesPane {
			body.SetContentLines(m.renderFiles())
		} else {
			body.SetContentLines(m.renderDiff())
		}
		content = append(content, body.View())
	}
	if m.height > 1 {
		content = append(content, m.footer())
	}
	view.SetContent(strings.Join(content, "\n"))
	return view
}

func paneTerminalView() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.ReportFocus = true
	view.MouseMode = tea.MouseModeAllMotion
	return view
}

func (m *paneModel) footer() string {
	if m.status != "" {
		return m.paneStatus(m.status, toneWarning)
	}
	if m.role == filesPane {
		return m.renderPaneButtons(m.diffButtons(), m.height-1)
	}
	if m.file == nil {
		return ""
	}
	buttons := m.renderPaneButtons(m.diffButtons(), m.height-1)
	theme := m.theme()
	count := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.incoming.ink)).Render(fmt.Sprintf("+%d", m.added)) +
		" " + lipgloss.NewStyle().Foreground(lipgloss.Color(theme.current.ink)).Render(fmt.Sprintf("−%d", m.removed))
	if m.hunkCount > 0 {
		count = m.paneStatus(fmt.Sprintf("%d/%d", m.hunk, m.hunkCount), toneNeutral) + "  " + count
	}
	if hint := putHint(m.putLeft, m.putRight); hint != "" {
		count = m.paneStatus(hint, toneNeutral) + "  " + count
	}
	return joinPaneStatus(buttons, count, m.width)
}

// putHint names the keys that copy the block under the cursor.
func putHint(left, right bool) string {
	switch {
	case left && right:
		return "h←  l→"
	case right:
		return "l→"
	case left:
		return "h←"
	}
	return ""
}

func (m *paneModel) renderFiles() []string {
	if len(m.files) == 0 {
		return []string{"Loading files…"}
	}
	start := m.firstVisibleFile()
	end := min(len(m.files), start+m.body.Height())
	lines := make([]string, 0, end-start)
	for index := start; index < end; index++ {
		entry := m.files[index]
		lines = append(lines, m.paneListRow(entry.Status, visibleText(entry.Path, false), index == m.selected))
	}
	return lines
}

func (m *paneModel) renderDiff() []string {
	if m.file == nil || m.top >= len(m.rows) {
		return []string{"Loading diff…"}
	}
	palette := m.theme().syntax
	end := min(len(m.rows), m.top+m.body.Height())
	lines := make([]string, 0, end-m.top)
	for i := m.top; i < end; i++ {
		row := m.rows[i]
		var tokens []chroma.Token
		if row.line.Number != 0 {
			tokens = m.hunkTokens(row.hunk)[row.lineIndex]
		}
		lines = append(lines, m.renderRow(row, tokens, palette, i == m.cursor))
	}
	return lines
}

// hunkLabel returns the context label from a Git hunk header such as
// "@@ -4,5 +4,5 @@ func main() {", which is "func main() {". It is empty when Git found none.
func hunkLabel(header string) (string, bool) {
	match := hunkHeader.FindStringIndex(header)
	if match == nil {
		return "", false
	}
	return strings.TrimSpace(header[match[1]:]), true
}

func (m *paneModel) renderRow(row paneRow, tokens []chroma.Token, palette *chroma.Style, cursor bool) string {
	theme := m.theme()
	muted := theme.muted
	if row.title != "" || row.line.Number == 0 {
		text, tone := row.title, toneNeutral
		if label, ok := hunkLabel(row.title); ok {
			text, tone = label, toneAccent
		}
		if !cursor {
			if text == "" {
				return ""
			}
			return m.paneStatus(text, tone)
		}
		// The cursor can rest on a header or a padding row, so draw it across the full width.
		color := theme.muted
		if tone != toneNeutral {
			color = theme.colors(tone).ink
		}
		line := ansi.Truncate("▶ "+visibleText(text, false), m.width, "…")
		line += strings.Repeat(" ", max(0, m.width-ansi.StringWidth(line)))
		return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color(theme.selection)).Render(line)
	}

	style := lipgloss.NewStyle()
	marker, accent, emphasis := " ", muted, ""
	if cursor {
		marker, accent = "▶", theme.accent.ink
		style = style.Background(lipgloss.Color(theme.selection))
	}
	if row.line.Changed {
		marker = "▎"
		colors := theme.current
		emphasis = theme.currentWord
		if m.role == afterPane {
			colors, emphasis = theme.incoming, theme.incomingWord
		}
		if cursor {
			marker = "▶"
		}
		accent = colors.ink
		style = style.Background(lipgloss.Color(colors.tint))
	}
	gutter := style.Foreground(lipgloss.Color(accent)).Render(marker) +
		style.Foreground(lipgloss.Color(muted)).Render(fmt.Sprintf("%*d ", m.numberSize+1, row.line.Number))
	width := m.width - ansi.StringWidth(gutter)
	if width <= 0 {
		return ansi.Truncate(gutter, m.width, "")
	}
	spans := changedText(row.line, row.opposite)
	var content strings.Builder
	offset := 0
	for _, token := range tokens {
		tokenStyle := style
		entry := palette.Get(token.Type)
		if color := entry.Colour; color.IsSet() {
			tokenStyle = tokenStyle.Foreground(lipgloss.Color(color.String()))
		}
		tokenStyle = tokenStyle.Bold(entry.Bold == chroma.Yes).Italic(entry.Italic == chroma.Yes)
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
	if row.line.NoNewline {
		content.WriteString(style.Render("  ⟪no newline⟫"))
	}
	body := ansi.Cut(content.String(), m.horizontal, m.horizontal+width)
	padding := max(0, width-ansi.StringWidth(body))
	return gutter + body + style.Render(strings.Repeat(" ", padding))
}

type textSpan struct{ start, end int }

func changedText(line, opposite diffLine) []textSpan {
	if !line.Changed || !opposite.Changed || line.Text == "" || opposite.Text == "" ||
		len(line.Text) > 1024 || len(opposite.Text) > 1024 ||
		!utf8.ValidString(line.Text) || !utf8.ValidString(opposite.Text) {
		return nil
	}
	current := strings.TrimSuffix(line.Text, "\r")
	other := strings.TrimSuffix(opposite.Text, "\r")
	differ := diffmatchpatch.New()
	diffs := differ.DiffCleanupSemantic(differ.DiffMain(current, other, false))
	var spans []textSpan
	offset := 0
	for _, diff := range diffs {
		if diff.Type == diffmatchpatch.DiffInsert {
			continue
		}
		end := offset + len(diff.Text)
		if diff.Type == diffmatchpatch.DiffDelete {
			spans = append(spans, textSpan{offset, end})
		}
		offset = end
	}
	return spans
}

// File contents and paths are display text and may contain terminal control bytes.
func visibleText(text string, expandTabs bool) string {
	var safe strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&safe, "\\x%02x", text[0])
		case r == '\t' && expandTabs:
			safe.WriteString("    ")
		case unicode.IsControl(r) && r <= 0xff:
			fmt.Fprintf(&safe, "\\x%02x", r)
		case unicode.IsControl(r):
			fmt.Fprintf(&safe, "\\u%04x", r)
		default:
			safe.WriteRune(r)
		}
		text = text[size:]
	}
	return safe.String()
}
