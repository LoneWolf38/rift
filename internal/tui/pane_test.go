package tui

import (
	"fmt"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/LoneWolf38/rift/internal/diff"
)

func TestSyntaxHighlightingAndEscaping(t *testing.T) {
	source := []string{"package main", "", "var text = \"雪\""}
	tokens := highlightLines("example.go", source)
	if len(tokens) != len(source) || tokens[0][0].Type != chroma.KeywordNamespace {
		t.Fatalf("Go lexer did not color package declaration: %#v", tokens)
	}
	plain := highlightLines("example.unknown-extension", source)
	if plain[0][0].Type != chroma.Text {
		t.Fatalf("unknown language is not plain text: %#v", plain)
	}
	if visibleText("evil\x1b[2J\rnext", false) != "evil\\x1b[2J\\x0dnext" {
		t.Fatal("terminal controls were not escaped")
	}
}

func TestChangedWordsKeepSyntaxForeground(t *testing.T) {
	old := diff.Line{Number: 1, Text: `const animal = "cat"`, Changed: true}
	after := diff.Line{Number: 1, Text: `const animal = "dog"`, Changed: true}
	spans := changedText(after, old)
	if len(spans) != 1 || after.Text[spans[0].start:spans[0].end] != "dog" {
		t.Fatalf("wrong changed text: %v", spans)
	}
	var theme themeState
	word := theme.theme().incomingWord
	rendered := renderLineText(after, old, highlightLines("example.go", []string{after.Text})[0],
		styles.Get("monokai"), lipgloss.NewStyle(), word, false)
	r, g, b := mustHex(word).RGB255()
	if !strings.Contains(rendered, fmt.Sprintf("48;2;%d;%d;%dmdog", r, g, b)) || !strings.Contains(rendered, "38;2;") {
		t.Fatalf("missing word emphasis or syntax foreground: %q", rendered)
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

func TestViewerFollowsTerminalColorReports(t *testing.T) {
	var model themeState
	model.handleColorMsg(tea.BackgroundColorMsg{Color: color.White})
	model.handleColorMsg(uv.UnknownOscEvent("\x1b]4;2;rgb:0000/8080/0000\x1b\\"))
	if theme := model.theme(); !theme.light || theme.incoming.ink != "#008000" {
		t.Fatalf("viewer did not apply reported colors: %+v", theme)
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
}
