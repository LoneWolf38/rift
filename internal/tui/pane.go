package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/sergi/go-diff/diffmatchpatch"

	"github.com/LoneWolf38/rift/internal/diff"
)

// paneModel draws one pane of the merge editor: Incoming, Current, or Result. The
// merge app hosts all three in one program and hands each its region of the screen.
type paneModel struct {
	role   paneRole
	sender func(paneAction) error // delivers the pane's actions to the merge controller
	body   viewport.Model
	width  int
	height int
	status string
	themeState
	focused     bool
	pointer     tea.Position
	merge       *mergeView
	mergeSyntax mergeSyntaxState
}

// apply shows a new state from the controller and starts highlighting it.
func (m *paneModel) apply(state viewerState) tea.Cmd {
	m.status = state.Status
	if state.Merge == nil {
		return nil
	}
	m.merge = state.Merge
	return m.requestMergeSyntax()
}

// Update handles a message for this pane. Its coordinates are relative to the pane.
func (m *paneModel) Update(msg tea.Msg) tea.Cmd {
	if m.handleColorMsg(msg) {
		return nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.body.SetWidth(m.width)
		m.body.SetHeight(mergeBodyHeight(m.role, m.height))
		if m.send(paneAction{Key: "resize", Step: m.body.Height()}) != nil {
			return nil
		}
	case tea.BlurMsg:
		m.pointer = tea.Position{X: -1, Y: -1}
	case tea.MouseMotionMsg:
		m.pointer = tea.Position{X: msg.X, Y: msg.Y}
	case mergeSyntaxResult:
		if msg.role != m.role {
			return nil
		}
		m.mergeSyntax.pending = false
		if msg.path == m.merge.Path && slices.Equal(msg.source, m.mergeSyntax.source) {
			m.mergeSyntax.tokens = msg.tokens
		}
		return m.startMergeSyntax()
	case tea.KeyPressMsg:
		if action := mergeKey(msg); action.Key != "" && m.send(action) != nil {
			return nil
		}
	case tea.PasteMsg:
		if m.role == resultPane && m.send(paneAction{Key: "paste", Text: msg.Content}) != nil {
			return nil
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			if action := m.mergeClick(msg.X, msg.Y); action.Key != "" && m.send(action) != nil {
				return nil
			}
		}
	case tea.MouseWheelMsg:
		step := 0
		if msg.Button == tea.MouseWheelUp {
			step = -3
		} else if msg.Button == tea.MouseWheelDown {
			step = 3
		}
		if step != 0 && m.send(paneAction{Key: "wheel", Step: step}) != nil {
			return nil
		}
	}
	return nil
}

func (m *paneModel) send(action paneAction) error {
	if m.sender == nil {
		return nil
	}
	return m.sender(action)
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
	return m.renderMerge()
}

func paneTerminalView() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.ReportFocus = true
	view.MouseMode = tea.MouseModeAllMotion
	return view
}

// hunkLabel returns the context label from a Git hunk header such as
// "@@ -4,5 +4,5 @@ func main() {", which is "func main() {". It is empty when Git found none.
func hunkLabel(header string) (string, bool) {
	match := diff.HunkHeader.FindStringIndex(header)
	if match == nil {
		return "", false
	}
	return strings.TrimSpace(header[match[1]:]), true
}

type textSpan struct{ start, end int }

func changedText(line, opposite diff.Line) []textSpan {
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
