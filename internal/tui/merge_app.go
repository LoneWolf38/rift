package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/config"
)

// mergeApp is the merge editor: one Bubble Tea program. With a file open it shows
// Local, Result and Remote side by side (merge_columns.go); otherwise the Result pane
// lists the unmerged files. Both are fed by the same mergeController.
type mergeApp struct {
	themeState
	controller *mergeController
	panes      map[paneRole]*paneModel
	focus      paneRole
	width      int
	height     int

	// Set by a pane's action while it is handled.
	quit bool
	next paneRole

	// The three-column view of the open file.
	merged        *mergeLayout
	mergedKey     mergeLayoutKey
	hunks         sideHunks
	tops          [3]int              // the first line on screen of Local, Result and Remote
	sideTokens    [3][][]chroma.Token // Local, Remote and the base, highlighted
	middleTokens  [][]chroma.Token
	bands         bandImage
	connectorMode config.ConnectorMode
	keys          config.Keymap // the config's keybinds, used while reviewing
}

type paneRect struct{ x, y, width, height int }

func (r paneRect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.width && y >= r.y && y < r.y+r.height
}

func newMergeApp(controller *mergeController) *mergeApp {
	app := &mergeApp{controller: controller, panes: make(map[paneRole]*paneModel), focus: resultPane, connectorMode: connectorModeFromEnv(), keys: config.NewKeymap(config.MergeActions, config.Active.Keybinds)}
	for _, role := range mergeRoles {
		app.panes[role] = &paneModel{role: role, body: viewport.New(), sender: app.sender(role)}
	}
	app.panes[resultPane].focused = true
	app.refresh()
	return app
}

func (a *mergeApp) sender(role paneRole) func(paneAction) error {
	return func(action paneAction) error {
		quit, next := a.controller.action(role, action)
		a.quit = a.quit || quit
		if next != "" {
			a.next = next
		}
		return nil
	}
}

// layout returns where each pane sits. Only Result is drawn as a pane, for the list of
// unmerged files, and it fills the screen.
func (a *mergeApp) layout() map[paneRole]paneRect {
	return map[paneRole]paneRect{
		incomingPane: {0, 0, 0, 0},
		currentPane:  {0, 0, 0, 0},
		resultPane:   {0, 0, a.width, a.height},
	}
}

func (a *mergeApp) Init() tea.Cmd {
	if a.connectorMode == config.ImageConnectors {
		return tea.Batch(requestTerminalColors(), probeImages())
	}
	return requestTerminalColors()
}

// refresh gives every pane the controller's latest state and lays out the open file.
func (a *mergeApp) refresh() tea.Cmd {
	a.rebuild()
	var cmds []tea.Cmd
	for _, role := range mergeRoles {
		cmds = append(cmds, a.panes[role].apply(a.controller.snapshot(role)))
	}
	return tea.Batch(cmds...)
}

// deliver hands a message to one pane, then follows the controller: it quits, moves
// focus, or redraws every pane.
func (a *mergeApp) deliver(role paneRole, msg tea.Msg) tea.Cmd {
	a.quit, a.next = false, ""
	cmd := a.panes[role].Update(msg)
	if a.quit {
		return tea.Quit
	}
	if a.next != "" {
		a.setFocus(a.next)
	}
	return tea.Batch(cmd, a.refresh())
}

func (a *mergeApp) setFocus(role paneRole) {
	a.focus = role
	for r, pane := range a.panes {
		pane.focused = r == role
	}
}

// paneAt returns the pane under a screen cell and the cell relative to that pane.
func (a *mergeApp) paneAt(x, y int) (paneRole, int, int, bool) {
	for role, rect := range a.layout() {
		if rect.contains(x, y) {
			return role, x - rect.x, y - rect.y, true
		}
	}
	return "", 0, 0, false
}

// Update handles msg, then sends the strips' images if their bands changed.
func (a *mergeApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := a.update(msg)
	if images := a.imagesCmd(); images != nil {
		return model, tea.Batch(cmd, images)
	}
	return model, cmd
}

func (a *mergeApp) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.bands.handleImageMsg(msg) {
		return a, nil
	}
	if a.handleColorMsg(msg) {
		// The panes keep their own colors too, for the file list.
		for _, pane := range a.panes {
			pane.Update(msg)
		}
		return a, nil
	}
	open := a.controller.file != nil && a.controller.draft != nil
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		var cmds []tea.Cmd
		for role, rect := range a.layout() {
			cmds = append(cmds, a.deliver(role, tea.WindowSizeMsg{Width: rect.width, Height: rect.height}))
		}
		a.controller.height[resultPane] = max(1, a.bodyRows())
		a.clampScroll()
		return a, tea.Batch(cmds...)
	case tea.KeyPressMsg:
		if open {
			return a, a.columnsKey(mergeKey(msg))
		}
		return a, a.deliver(a.focus, msg)
	case tea.PasteMsg:
		if open {
			return a, a.columnsKey(paneAction{Key: "paste", Text: msg.Content})
		}
		return a, a.deliver(a.focus, msg)
	case tea.MouseClickMsg:
		if open {
			if msg.Button == tea.MouseLeft {
				return a, a.columnsClick(msg.X, msg.Y)
			}
			return a, nil
		}
	case tea.MouseWheelMsg:
		if open {
			step := 0
			switch msg.Button {
			case tea.MouseWheelUp:
				step = -3
			case tea.MouseWheelDown:
				step = 3
			}
			a.scrollColumns(step, a.columnsAt(msg.X)...)
			return a, nil
		}
	case tea.MouseMotionMsg:
		if open {
			return a, nil
		}
	}
	switch msg := msg.(type) {
	case tea.FocusMsg:
		// Rex may have changed the theme while the editor was in the background.
		return a, requestTerminalColors()
	case tea.BlurMsg:
		for _, pane := range a.panes {
			pane.Update(msg)
		}
	case tea.MouseClickMsg:
		role, x, y, ok := a.paneAt(msg.X, msg.Y)
		if !ok {
			return a, nil
		}
		if role != a.focus {
			a.setFocus(role)
		}
		msg.X, msg.Y = x, y
		return a, a.deliver(role, msg)
	case tea.MouseWheelMsg:
		if role, x, y, ok := a.paneAt(msg.X, msg.Y); ok {
			msg.X, msg.Y = x, y
			return a, a.deliver(role, msg)
		}
	case tea.MouseMotionMsg:
		role, x, y, ok := a.paneAt(msg.X, msg.Y)
		for r, pane := range a.panes {
			if ok && r == role {
				pane.Update(tea.MouseMotionMsg{X: x, Y: y})
			} else {
				pane.Update(tea.BlurMsg{})
			}
		}
	default:
		// Colors and finished highlighting go to every pane; each keeps what is its own.
		var cmds []tea.Cmd
		for _, pane := range a.panes {
			cmds = append(cmds, pane.Update(msg))
		}
		return a, tea.Batch(cmds...)
	}
	return a, nil
}

// filterMergeMotion drops pointer motion that doesn't move between buttons, so the
// editor only redraws when a hover highlight changes.
func filterMergeMotion(model tea.Model, msg tea.Msg) tea.Msg {
	motion, ok := msg.(tea.MouseMotionMsg)
	app, isApp := model.(*mergeApp)
	if !ok || !isApp {
		return msg
	}
	role, x, y, inside := app.paneAt(motion.X, motion.Y)
	for r, pane := range app.panes {
		hovered := pane.buttonAt(pane.pointer.X, pane.pointer.Y)
		now := ""
		if inside && r == role {
			now = pane.buttonAt(x, y)
		}
		if hovered != now {
			return msg
		}
	}
	return nil
}

func (a *mergeApp) View() tea.View {
	view := paneTerminalView()
	if a.width <= 0 || a.height <= 0 {
		return view
	}
	theme := a.theme()
	view.BackgroundColor, view.ForegroundColor = theme.background, theme.foreground
	if a.controller.file != nil && a.controller.draft != nil {
		view.SetContent(a.columnsView())
		return view
	}
	rects := a.layout()
	draw := func(role paneRole) []string {
		rect := rects[role]
		lines := strings.Split(a.panes[role].View().Content, "\n")
		out := make([]string, rect.height)
		for i := range out {
			line := ""
			if i < len(lines) {
				line = ansi.Truncate(lines[i], rect.width, "")
			}
			out[i] = line + strings.Repeat(" ", max(0, rect.width-ansi.StringWidth(line)))
		}
		return out
	}
	view.SetContent(strings.Join(draw(resultPane), "\n"))
	return view
}
