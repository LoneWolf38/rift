package tui

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/lucasb-eyer/go-colorful"

	"github.com/LoneWolf38/rift/internal/config"
)

type paneTone uint8

const (
	toneNeutral paneTone = iota
	toneAccent
	toneIncoming
	toneCurrent
	toneWarning
)

// paneColors are the shades of one tone. on is the text color for solid and hover backgrounds.
type paneColors struct {
	ink, tint, solid, hover, on string
}

type paneTheme struct {
	light                                       bool
	text, muted, disabled, surface, selection   string
	neutral, accent, incoming, current, warning paneColors
	incomingWord, currentWord, accentWord       string
	syntax                                      *chroma.Style
	// the terminal colors the config sets while rift runs; nil leaves the terminal's
	background, foreground color.Color
}

// termColors holds the colors the terminal reported. A nil entry was not reported.
type termColors struct {
	fg, bg color.Color
	ansi   [16]color.Color
	scheme colorScheme
}

type colorScheme uint8

const (
	schemeUnknown colorScheme = iota
	schemeDark
	schemeLight
)

// ANSI color indexes.
const (
	ansiBlack = iota
	ansiRed
	ansiGreen
	ansiYellow
	ansiBlue
	ansiMagenta
	ansiCyan
	ansiWhite
	ansiBrightBlack
)

type fallbackColors struct {
	fg, bg string
	ansi   [9]string
}

// Fallbacks for colors a terminal does not report.
var (
	darkFallback = fallbackColors{
		fg: "#edf2fa", bg: "#131a24",
		ansi: [9]string{"#1c2635", "#eb7079", "#6bc28a", "#e2b96e", "#9dc5ff", "#d3a4f5", "#7fd4d4", "#edf2fa", "#a6adb6"},
	}
	lightFallback = fallbackColors{
		fg: "#233248", bg: "#ffffff",
		ansi: [9]string{"#eef3f9", "#973844", "#28603d", "#805115", "#245ab1", "#7a3e9d", "#1f6f75", "#233248", "#515d6c"},
	}
)

// themeState follows the colors the terminal reports and keeps a theme built from them.
type themeState struct {
	terminal termColors
	palette  paneTheme
}

func (s *themeState) theme() paneTheme {
	if s.palette.syntax == nil {
		s.palette = themeFromTerminal(s.terminal)
	}
	return s.palette
}

// setTerminalColors records reported colors and rebuilds the theme when they change.
func (s *themeState) setTerminalColors(update func(*termColors)) {
	before := s.terminal
	update(&s.terminal)
	if before != s.terminal || s.palette.syntax == nil {
		s.palette = themeFromTerminal(s.terminal)
	}
}

// handleColorMsg applies a terminal color report. It reports whether msg was one.
func (s *themeState) handleColorMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if msg.Color != nil {
			s.setTerminalColors(func(t *termColors) { t.bg = msg.Color })
		}
	case tea.ForegroundColorMsg:
		if msg.Color != nil {
			s.setTerminalColors(func(t *termColors) { t.fg = msg.Color })
		}
	case uv.DarkColorSchemeEvent:
		s.setTerminalColors(func(t *termColors) { t.scheme = schemeDark })
	case uv.LightColorSchemeEvent:
		s.setTerminalColors(func(t *termColors) { t.scheme = schemeLight })
	case uv.UnknownOscEvent:
		colors := parsePaletteReply(string(msg))
		if len(colors) == 0 {
			return false
		}
		s.setTerminalColors(func(t *termColors) {
			for index, c := range colors {
				if index < len(t.ansi) {
					t.ansi[index] = c
				}
			}
		})
	default:
		return false
	}
	return true
}

// requestTerminalColors asks the terminal for the colors of its Rex theme.
func requestTerminalColors() tea.Cmd {
	return tea.Batch(tea.RequestForegroundColor, tea.RequestBackgroundColor,
		tea.Raw(ansi.RequestLightDarkReport+paletteQuery()))
}

func themeFromTerminal(t termColors) paneTheme {
	light := t.scheme == schemeLight
	if t.bg != nil {
		light = !isDarkColor(toColorful(t.bg))
	}
	// The config's colors, and its theme's for this kind of terminal, win over what the
	// terminal reported.
	settings := config.Active.ColorsFor(light)
	if settings.Background != nil {
		t.bg = settings.Background
		light = !isDarkColor(toColorful(t.bg))
	}
	if settings.Foreground != nil {
		t.fg = settings.Foreground
	}
	for i, c := range settings.Palette {
		if c != nil {
			t.ansi[i] = c
		}
	}
	fallback := darkFallback
	if light {
		fallback = lightFallback
	}
	// Rex answers palette queries even when it leaves the default colors unreported, and themes
	// draw their default background and text close to ANSI black and white.
	fgReport, bgReport := t.fg, t.bg
	if fgReport == nil {
		fgReport = firstReported(t.ansi, light, ansiBlack, ansiWhite)
	}
	if bgReport == nil {
		bgReport = firstReported(t.ansi, light, ansiWhite+8, ansiBlack)
	}
	fg := reportedOr(fgReport, fallback.fg)
	bg := reportedOr(bgReport, fallback.bg)
	palette := func(index int) colorful.Color {
		if index < len(t.ansi) && t.ansi[index] != nil {
			return toColorful(t.ansi[index])
		}
		if index >= 9 {
			index -= 8
		}
		return mustHex(fallback.ansi[index])
	}
	// ink picks the normal or bright variant of a color, preferring whichever reads on bg.
	ink := func(index int) colorful.Color {
		normal := palette(index)
		if contrastRatio(normal, bg) >= 3 {
			return normal
		}
		if bright := palette(index + 8); contrastRatio(bright, bg) > contrastRatio(normal, bg) {
			return bright
		}
		return normal
	}

	muted := palette(ansiBrightBlack)
	if contrastRatio(muted, bg) < 3 {
		muted = fg.BlendRgb(bg, 0.45)
	}
	theme := paneTheme{
		light:     light,
		text:      fg.Hex(),
		muted:     muted.Hex(),
		disabled:  fg.BlendRgb(bg, 0.6).Hex(),
		surface:   bg.BlendRgb(fg, 0.06).Hex(),
		selection: bg.BlendRgb(fg, 0.14).Hex(),
		neutral:   toneColors(fg, fg, bg),
		accent:    toneColors(ink(ansiBlue), fg, bg),
		incoming:  toneColors(ink(ansiGreen), fg, bg),
		current:   toneColors(ink(ansiRed), fg, bg),
		warning:   toneColors(ink(ansiYellow), fg, bg),
	}
	theme.incomingWord = ink(ansiGreen).BlendRgb(bg, 0.65).Hex()
	theme.currentWord = ink(ansiRed).BlendRgb(bg, 0.65).Hex()
	theme.accentWord = ink(ansiBlue).BlendRgb(bg, 0.65).Hex()
	// Colors the config names directly replace the ones taken from the palette.
	tone := func(c color.Color, colors *paneColors, word *string) {
		if c == nil {
			return
		}
		hue := toColorful(c)
		*colors = toneColors(hue, fg, bg)
		if word != nil {
			*word = hue.BlendRgb(bg, 0.65).Hex()
		}
	}
	tone(settings.Added, &theme.incoming, &theme.incomingWord)
	tone(settings.Deleted, &theme.current, &theme.currentWord)
	tone(settings.Modified, &theme.accent, &theme.accentWord)
	tone(settings.Conflict, &theme.warning, nil)
	if settings.Selection != nil {
		theme.selection = toColorful(settings.Selection).Hex()
	}
	theme.background, theme.foreground = settings.Background, settings.Foreground
	theme.syntax = syntaxStyle(fg, muted, ink)
	return theme
}

func toneColors(hue, fg, bg colorful.Color) paneColors {
	solid := hue.BlendRgb(bg, 0.45)
	if hue == fg {
		// Neutral solids stay closer to the background so they do not glare.
		solid = bg.BlendRgb(fg, 0.25)
	}
	hover := hue.BlendRgb(bg, 0.35)
	if hue == fg {
		hover = bg.BlendRgb(fg, 0.35)
	}
	on := fg
	if contrastRatio(bg, solid) > contrastRatio(fg, solid) {
		on = bg
	}
	return paneColors{
		ink:   hue.Hex(),
		tint:  hue.BlendRgb(bg, 0.82).Hex(),
		solid: solid.Hex(),
		hover: hover.Hex(),
		on:    on.Hex(),
	}
}

func syntaxStyle(fg, muted colorful.Color, ink func(int) colorful.Color) *chroma.Style {
	text, comment := fg.Hex(), muted.Hex()
	style, err := chroma.NewStyleBuilder("rex").AddAll(chroma.StyleEntries{
		chroma.Text:            text,
		chroma.Error:           ink(ansiRed).Hex(),
		chroma.Keyword:         ink(ansiMagenta).Hex(),
		chroma.KeywordType:     ink(ansiYellow).Hex(),
		chroma.KeywordConstant: ink(ansiCyan).Hex(),
		chroma.Name:            text,
		chroma.NameBuiltin:     ink(ansiCyan).Hex(),
		chroma.NameClass:       ink(ansiYellow).Hex(),
		chroma.NameDecorator:   ink(ansiBlue).Hex(),
		chroma.NameFunction:    ink(ansiBlue).Hex(),
		chroma.NameTag:         ink(ansiRed).Hex(),
		chroma.NameAttribute:   ink(ansiYellow).Hex(),
		chroma.Literal:         ink(ansiCyan).Hex(),
		chroma.LiteralString:   ink(ansiGreen).Hex(),
		chroma.LiteralNumber:   ink(ansiCyan).Hex(),
		chroma.Operator:        text,
		chroma.Punctuation:     text,
		chroma.Comment:         "italic " + comment,
		chroma.CommentPreproc:  ink(ansiMagenta).Hex(),
		chroma.GenericInserted: ink(ansiGreen).Hex(),
		chroma.GenericDeleted:  ink(ansiRed).Hex(),
		chroma.GenericHeading:  "bold " + ink(ansiBlue).Hex(),
		chroma.GenericStrong:   "bold",
		chroma.GenericEmph:     "italic",
	}).Build()
	if err != nil {
		panic(err)
	}
	return style
}

// paletteQuery asks the terminal for ANSI colors 0–15 with OSC 4.
func paletteQuery() string {
	var query strings.Builder
	for i := range 16 {
		query.WriteString("\x1b]4;")
		query.WriteString(strconv.Itoa(i))
		query.WriteString(";?\x1b\\")
	}
	return query.String()
}

// parsePaletteReply reads an OSC 4 reply such as ESC ] 4 ; 1 ; rgb:ffff/0000/0000 ESC \.
func parsePaletteReply(raw string) map[int]color.Color {
	data := strings.TrimPrefix(raw, "\x1b]")
	data = strings.TrimPrefix(data, "\x9d")
	for _, terminator := range []string{"\x1b\\", "\x07", "\x9c"} {
		data = strings.TrimSuffix(data, terminator)
	}
	rest, ok := strings.CutPrefix(data, "4;")
	if !ok {
		return nil
	}
	parts := strings.Split(rest, ";")
	colors := make(map[int]color.Color)
	for i := 0; i+1 < len(parts); i += 2 {
		index, err := strconv.Atoi(parts[i])
		if err != nil || index < 0 || index > 255 {
			continue
		}
		if c := ansi.XParseColor(parts[i+1]); c != nil {
			colors[index] = c
		}
	}
	return colors
}

func (p paneTheme) colors(tone paneTone) paneColors {
	switch tone {
	case toneAccent:
		return p.accent
	case toneIncoming:
		return p.incoming
	case toneCurrent:
		return p.current
	case toneWarning:
		return p.warning
	default:
		return p.neutral
	}
}

// firstReported returns the light or dark scheme's estimate from the palette, or nil.
func firstReported(palette [16]color.Color, light bool, lightIndex, darkIndex int) color.Color {
	if light {
		return palette[lightIndex]
	}
	return palette[darkIndex]
}

func reportedOr(c color.Color, fallback string) colorful.Color {
	if c != nil {
		return toColorful(c)
	}
	return mustHex(fallback)
}

func toColorful(c color.Color) colorful.Color {
	converted, _ := colorful.MakeColor(c)
	return converted
}

func mustHex(hex string) colorful.Color {
	c, err := colorful.Hex(hex)
	if err != nil {
		panic(err)
	}
	return c
}

func relativeLuminance(c colorful.Color) float64 {
	r, g, b := c.LinearRgb()
	return 0.2126*r + 0.7152*g + 0.0722*b
}

func contrastRatio(a, b colorful.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func isDarkColor(c colorful.Color) bool {
	return relativeLuminance(c) < 0.18
}
