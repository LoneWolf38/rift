package main

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestSyntaxAndDiffHighlighting(t *testing.T) {
	source := []string{"package main", "", "var text = \"雪\""}
	tokens := highlightLines("example.go", source)
	if len(tokens) != len(source) || tokens[0][0].Type != chroma.KeywordNamespace {
		t.Fatalf("Go lexer did not color package declaration: %#v", tokens)
	}
	plain := highlightLines("example.unknown-extension", source)
	if plain[0][0].Type != chroma.Text {
		t.Fatalf("unknown language is not plain text: %#v", plain)
	}
	model := &paneModel{role: afterPane, width: 40, numberSize: 1, body: viewport.New()}
	row := paneRow{line: diffLine{Number: 1, Changed: true}}
	rendered := model.renderRow(row, tokens[0], styles.Get("monokai"), false)
	if !strings.Contains(rendered, "38;") || !strings.Contains(rendered, "48;") ||
		!strings.HasPrefix(ansi.Strip(rendered), "▎ 1 package main") || ansi.StringWidth(rendered) != 40 {
		t.Fatalf("missing syntax color, diff background, or aligned gutter: %q", rendered)
	}

	model.horizontal = 8
	rendered = model.renderRow(row, tokens[0], styles.Get("monokai"), false)
	if !strings.HasPrefix(ansi.Strip(rendered), "▎ 1 main") {
		t.Fatalf("scrolling moved the gutter: %q", rendered)
	}
	if visibleText("evil\x1b[2J\rnext", false) != "evil\\x1b[2J\\x0dnext" {
		t.Fatal("terminal controls were not escaped")
	}
}

func TestPaneChromeReactsToFocusAndHover(t *testing.T) {
	pane := &paneModel{role: afterPane, width: 52, height: 10, hunk: 1, hunkCount: 2, nextHunk: true}
	before := pane.paneHeader("After", "report.go")
	pane.Update(tea.FocusMsg{})
	after := pane.paneHeader("After", "report.go")
	if before == after || !strings.HasPrefix(ansi.Strip(after), "▌ After") || ansi.StringWidth(after) != 52 {
		t.Fatalf("missing focus indicator: %q", after)
	}
	buttons := pane.diffButtons()
	cells := paneButtonCells(buttons, pane.width)
	previous := tea.MouseMotionMsg{X: cells[0].start, Y: 9}
	if filterPaneMotion(pane, previous) != nil {
		t.Fatal("disabled button tracked hover")
	}
	normal := pane.renderPaneButtons(buttons, 9)
	next := tea.MouseMotionMsg{X: cells[1].start, Y: 9}
	if filterPaneMotion(pane, next) == nil {
		t.Fatal("mouse entering enabled button was dropped")
	}
	pane.Update(next)
	hover := pane.renderPaneButtons(buttons, 9)
	if normal == hover || ansi.Strip(normal) != ansi.Strip(hover) {
		t.Fatalf("hover should change only styling: %q", hover)
	}
	pane.Update(tea.BlurMsg{})
	if pane.focused || pane.renderPaneButtons(buttons, 9) != normal {
		t.Fatal("blur did not clear focus and hover")
	}
}

func TestDiffPositionFollowsHunks(t *testing.T) {
	files := []diffFile{{Hunks: []diffHunk{{Header: "first", Rows: make([]diffRow, 4)}, {Header: "second", Rows: make([]diffRow, 2)}}}, {}}
	var position diffPosition
	position.selectFile(files, 0)
	position.jump(1)
	if position.top != 5 {
		t.Fatalf("next hunk starts at %d", position.top)
	}
	position.scroll(100)
	if position.top != 7 {
		t.Fatalf("scroll exceeded last row: %d", position.top)
	}
	position.jump(-1)
	position.jump(-1)
	if position.top != 0 {
		t.Fatalf("previous hunk starts at %d", position.top)
	}
	position.selectFile(files, 1)
	position.scroll(100)
	if position.top != 0 || position.selected != 1 {
		t.Fatalf("metadata-only file has invalid position: %#v", position)
	}
}

func TestChangedWordsKeepSyntaxForeground(t *testing.T) {
	old := diffLine{Number: 1, Text: `const animal = "cat"`, Changed: true}
	after := diffLine{Number: 1, Text: `const animal = "dog"`, Changed: true}
	spans := changedText(after, old)
	if len(spans) != 1 || after.Text[spans[0].start:spans[0].end] != "dog" {
		t.Fatalf("wrong changed text: %v", spans)
	}
	model := &paneModel{role: afterPane, width: 40, numberSize: 1}
	rendered := model.renderRow(paneRow{line: after, opposite: old}, highlightLines("example.go", []string{after.Text})[0], styles.Get("monokai"), false)
	word := mustHex(model.theme().incomingWord)
	r, g, b := word.RGB255()
	if !strings.Contains(rendered, fmt.Sprintf("48;2;%d;%d;%dmdog", r, g, b)) || !strings.Contains(rendered, "38;2;") {
		t.Fatalf("missing word emphasis or syntax foreground: %q", rendered)
	}
}

func TestDiffChromeSelectsVisibleFilesAndHunks(t *testing.T) {
	list := &paneModel{
		role: filesPane, width: 30, height: 5, selected: 3, body: viewport.New(),
		files: []fileEntry{{Path: "one"}, {Path: "two"}, {Path: "three"}, {Status: "M", Path: "four"}, {Path: "five"}},
	}
	list.body.SetHeight(3)
	if action := list.diffClick(10, 1); action.Key != "select-file" || action.Step != 2 {
		t.Fatalf("clicked the wrong visible file: %#v", action)
	}
	if action := list.diffClick(3, 4); action.Key != "quit" {
		t.Fatalf("close button returned %#v", action)
	}
	if got := ansi.Strip(list.renderFiles()[1]); !strings.HasPrefix(got, "› M  four") || ansi.StringWidth(got) != list.width {
		t.Fatalf("wrong selection row: %q", got)
	}

	diff := &paneModel{role: afterPane, width: 44, height: 9, hunk: 1, hunkCount: 2, nextHunk: true,
		file: &diffFile{OldPath: "old.go", NewPath: "new.go"}, added: 3, removed: 1}
	cells := paneButtonCells(diff.diffButtons(), diff.width)
	if action := diff.diffClick(cells[0].start, 8); action.Key != "" {
		t.Fatalf("disabled previous button returned %#v", action)
	}
	if action := diff.diffClick(cells[1].start, 8); action.Key != "hunk" || action.Step != 1 {
		t.Fatalf("next button returned %#v", action)
	}
	if got := ansi.Strip(diff.footer()); !strings.Contains(got, "1/2  +3 −1") {
		t.Fatalf("missing diff context: %q", got)
	}
}

func TestThemeFromTerminalUsesPalette(t *testing.T) {
	var terminal termColors
	terminal.fg = color.RGBA{0xdd, 0xdd, 0xdd, 0xff}
	terminal.bg = color.RGBA{0x10, 0x10, 0x20, 0xff}
	terminal.ansi[ansiRed] = color.RGBA{0xff, 0x55, 0x55, 0xff}
	terminal.ansi[ansiGreen] = color.RGBA{0x50, 0xfa, 0x7b, 0xff}
	theme := themeFromTerminal(terminal)
	if theme.light || theme.text != "#dddddd" || theme.current.ink != "#ff5555" || theme.incoming.ink != "#50fa7b" {
		t.Fatalf("theme ignores terminal colors: %+v", theme)
	}
	bg, red, tint := mustHex("#101020"), mustHex("#ff5555"), mustHex(theme.current.tint)
	if !(bg.R < tint.R && tint.R < red.R) || contrastRatio(tint, bg) >= contrastRatio(red, bg) {
		t.Fatalf("tint %s does not sit between the background and red", theme.current.tint)
	}
	if style := theme.syntax.Get(chroma.LiteralString); style.Colour.String() != "#50fa7b" {
		t.Fatalf("strings are not colored with ANSI green: %s", style.Colour)
	}
}

func TestThemeFromTerminalFallback(t *testing.T) {
	dark := themeFromTerminal(termColors{})
	if dark.light || dark.text != darkFallback.fg || dark.current.ink != darkFallback.ansi[ansiRed] {
		t.Fatalf("unexpected dark fallback: %+v", dark)
	}
	light := themeFromTerminal(termColors{bg: color.White})
	if !light.light || light.text != lightFallback.fg || light.incoming.ink != lightFallback.ansi[ansiGreen] {
		t.Fatalf("unexpected light fallback: %+v", light)
	}
	if contrastRatio(mustHex(light.accent.on), mustHex(light.accent.solid)) < 3 {
		t.Fatalf("button text does not read on its background: %+v", light.accent)
	}
}

func TestParsePaletteReply(t *testing.T) {
	for _, reply := range []string{"\x1b]4;1;rgb:ffff/5555/0000\x1b\\", "\x1b]4;1;#ff5500\x07"} {
		colors := parsePaletteReply(reply)
		if got := toColorful(colors[1]).Hex(); len(colors) != 1 || got != "#ff5500" {
			t.Fatalf("parsed %q as %v", reply, colors)
		}
	}
	if colors := parsePaletteReply("\x1b]11;rgb:0000/0000/0000\x1b\\"); colors != nil {
		t.Fatalf("non-palette reply parsed as %v", colors)
	}
}

func TestPaneFollowsTerminalColorReports(t *testing.T) {
	model := &paneModel{role: afterPane, body: viewport.New()}
	model.Update(tea.BackgroundColorMsg{Color: color.White})
	model.Update(uv.UnknownOscEvent("\x1b]4;2;rgb:0000/8080/0000\x1b\\"))
	if theme := model.theme(); !theme.light || theme.incoming.ink != "#008000" {
		t.Fatalf("pane did not apply reported colors: %+v", theme)
	}
}

func TestThemeEstimatesDefaultsFromPalette(t *testing.T) {
	var terminal termColors
	terminal.scheme = schemeDark
	terminal.ansi[ansiBlack] = color.RGBA{0x1d, 0x1f, 0x21, 0xff}
	terminal.ansi[ansiWhite] = color.RGBA{0xc5, 0xc8, 0xc6, 0xff}
	if theme := themeFromTerminal(terminal); theme.light || theme.text != "#c5c8c6" ||
		theme.surface != mustHex("#1d1f21").BlendRgb(mustHex("#c5c8c6"), 0.06).Hex() {
		t.Fatalf("dark defaults not taken from the palette: %+v", theme)
	}
	terminal.scheme = schemeLight
	terminal.ansi[ansiWhite+8] = color.White
	if theme := themeFromTerminal(terminal); !theme.light || theme.text != "#1d1f21" {
		t.Fatalf("light defaults not taken from the palette: %+v", theme)
	}
}

func TestHunkHeaderShowsOnlyLabel(t *testing.T) {
	for header, want := range map[string]string{
		`@@ -4,5 +4,5 @@ import "fmt"`:    `import "fmt"`,
		"@@ -1 +1 @@":                     "",
		"@@ -10,2 +10,3 @@ func main() {": "func main() {",
	} {
		if got, ok := hunkLabel(header); !ok || got != want {
			t.Fatalf("hunkLabel(%q) = %q, %v; want %q", header, got, ok, want)
		}
	}
	if _, ok := hunkLabel("⋯ 5 unchanged lines"); ok {
		t.Fatal("unchanged-lines title treated as a hunk header")
	}
	model := &paneModel{role: beforePane, width: 30}
	if got := ansi.Strip(model.renderRow(paneRow{title: "@@ -4,5 +4,5 @@ func main() {"}, nil, nil, false)); got != "func main() {" {
		t.Fatalf("rendered header %q", got)
	}
	if got := ansi.Strip(model.renderRow(paneRow{title: "@@ -1 +1 @@"}, nil, nil, false)); got != "" {
		t.Fatalf("header without a label rendered %q", got)
	}
}

func TestCursorRowIsMarked(t *testing.T) {
	model := &paneModel{role: afterPane, width: 30, numberSize: 1}
	line := diffLine{Number: 3, Text: "same"}
	plain := model.renderRow(paneRow{line: line, opposite: line}, nil, nil, false)
	marked := model.renderRow(paneRow{line: line, opposite: line}, nil, nil, true)
	if strings.HasPrefix(ansi.Strip(plain), "▶") || !strings.HasPrefix(ansi.Strip(marked), "▶ 3") || ansi.StringWidth(marked) != 30 {
		t.Fatalf("cursor row = %q, plain row = %q", ansi.Strip(marked), ansi.Strip(plain))
	}
	if got := ansi.Strip(model.renderRow(paneRow{title: "@@ -1 +1 @@ func main() {"}, nil, nil, true)); !strings.HasPrefix(got, "▶ func main() {") || ansi.StringWidth(got) != 30 {
		t.Fatalf("cursor on a header = %q", got)
	}
	if got := putHint(false, true); got != "l→" {
		t.Fatalf("hint = %q", got)
	}
}
