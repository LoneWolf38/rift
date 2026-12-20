package main

import (
	"bufio"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/lucasb-eyer/go-colorful"
)

// rift reads its settings from a config file written the way Ghostty's is: one
// "key = value" per line, # comments, and keys such as palette and keybind repeated as
// often as needed. A theme is a file of the same color keys in the themes folder beside
// the config, and the config's own values win over the theme's.
//
//	theme = light:Paper,dark:Night
//	background = #1e1e2e
//	palette = 4=#89b4fa
//	added-color = #a6e3a1
//	connectors = fill
//	keybind = ctrl+n=next
//	keybind = x=unbind

// colorSettings are the colors a config or theme file can set. A nil color is unset.
type colorSettings struct {
	background, foreground color.Color
	palette                [16]color.Color
	selection              color.Color
	added, deleted         color.Color // the green and red of additions and deletions
	modified, conflict     color.Color // the blue of changed lines and the amber of conflicts
}

// over returns s with every color that top sets replaced by top's.
func (s colorSettings) over(top colorSettings) colorSettings {
	pick := func(base, over color.Color) color.Color {
		if over != nil {
			return over
		}
		return base
	}
	s.background, s.foreground = pick(s.background, top.background), pick(s.foreground, top.foreground)
	for i := range s.palette {
		s.palette[i] = pick(s.palette[i], top.palette[i])
	}
	s.selection = pick(s.selection, top.selection)
	s.added, s.deleted = pick(s.added, top.added), pick(s.deleted, top.deleted)
	s.modified, s.conflict = pick(s.modified, top.modified), pick(s.conflict, top.conflict)
	return s
}

// riftConfig is everything read from the config file.
type riftConfig struct {
	path        string
	colors      colorSettings
	light, dark colorSettings // the chosen theme for light and dark terminals
	connectors  string
	keybinds    []keybind
	problems    []string // one line per mistake, as "config:3: unknown key"
}

type keybind struct {
	trigger, action string // action "unbind" removes the trigger; "clear" drops every default
}

// activeConfig is the config the viewers use, loaded once at startup.
var activeConfig = &riftConfig{}

// riftConfigPath returns where the config lives: $RIFT_CONFIG, or config in rift's
// folder beside Rex's: $XDG_CONFIG_HOME/rift, ~/.config/rift, or %AppData%\rift.
func riftConfigPath(getenv func(string) string, goos string) (string, error) {
	if file := getenv("RIFT_CONFIG"); file != "" {
		return file, nil
	}
	if goos == "windows" {
		if appData := getenv("AppData"); appData != "" {
			return filepath.Join(appData, "rift", "config"), nil
		}
		return "", errors.New("%AppData% is not set")
	}
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "rift", "config"), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("$HOME is not set")
	}
	return filepath.Join(home, ".config", "rift", "config"), nil
}

// loadActiveConfig reads the config file, if there is one, into activeConfig.
func loadActiveConfig() *riftConfig {
	path, err := riftConfigPath(os.Getenv, runtime.GOOS)
	config := &riftConfig{path: path}
	if err == nil {
		config = loadConfig(path)
	}
	activeConfig = config
	return config
}

// loadConfig reads a config file. A missing file is an empty config.
func loadConfig(path string) *riftConfig {
	config := &riftConfig{path: path}
	themes := config.read(path, &config.colors, true, 0)
	dir := filepath.Dir(path)
	for i, name := range themes {
		if name == "" {
			continue
		}
		var colors colorSettings
		file := name
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, "themes", name)
		}
		if _, err := os.Stat(file); err != nil {
			config.problems = append(config.problems, fmt.Sprintf("theme %q: no file %s", name, file))
			continue
		}
		config.read(file, &colors, false, 0)
		if i == 0 {
			config.light = colors
		} else {
			config.dark = colors
		}
	}
	return config
}

// read parses one file into colors, and settings into config when main is set. It
// returns the light and dark theme names.
func (config *riftConfig) read(path string, colors *colorSettings, main bool, depth int) []string {
	file, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			config.problems = append(config.problems, err.Error())
		}
		return nil
	}
	defer file.Close()
	var themes []string
	scanner := bufio.NewScanner(file)
	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		problem := func(format string, args ...any) {
			config.problems = append(config.problems, fmt.Sprintf("%s:%d: %s", filepath.Base(path), number, fmt.Sprintf(format, args...)))
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			problem("expected key = value")
			continue
		}
		key, value = strings.TrimSpace(key), unquote(strings.TrimSpace(value))
		setColor := func(target *color.Color) {
			if value == "" {
				*target = nil
				return
			}
			c, err := parseConfigColor(value)
			if err != nil {
				problem("%s: %v", key, err)
				return
			}
			*target = c
		}
		switch key {
		case "background":
			setColor(&colors.background)
		case "foreground":
			setColor(&colors.foreground)
		case "selection-background":
			setColor(&colors.selection)
		case "added-color":
			setColor(&colors.added)
		case "deleted-color":
			setColor(&colors.deleted)
		case "modified-color":
			setColor(&colors.modified)
		case "conflict-color":
			setColor(&colors.conflict)
		case "palette":
			index, hex, ok := strings.Cut(value, "=")
			n, err := strconv.Atoi(strings.TrimSpace(index))
			if !ok || err != nil || n < 0 || n > 15 {
				problem("palette wants N=COLOR with N from 0 to 15")
				continue
			}
			c, err := parseConfigColor(strings.TrimSpace(hex))
			if err != nil {
				problem("palette: %v", err)
				continue
			}
			colors.palette[n] = c
		case "theme", "connectors", "keybind", "config-file":
			if !main {
				problem("%s only works in the main config", key)
				continue
			}
			switch key {
			case "theme":
				themes = parseThemeNames(value)
			case "connectors":
				switch mode := connectorMode(strings.ToLower(value)); mode {
				case imageConnectors, fillConnectors, brailleConnectors, blockConnectors:
					config.connectors = string(mode)
				default:
					problem("connectors must be image, fill, braille or blocks")
				}
			case "keybind":
				bind, err := parseKeybind(value)
				if err != nil {
					problem("keybind: %v", err)
					continue
				}
				config.keybinds = append(config.keybinds, bind)
			case "config-file":
				optional := strings.HasPrefix(value, "?")
				include := strings.TrimPrefix(value, "?")
				if !filepath.IsAbs(include) {
					include = filepath.Join(filepath.Dir(path), include)
				}
				if depth > 8 {
					problem("config-file nests too deeply")
					continue
				}
				if _, err := os.Stat(include); err != nil {
					if !optional {
						problem("config-file: %v", err)
					}
					continue
				}
				if more := config.read(include, colors, true, depth+1); more != nil {
					themes = more
				}
			}
		default:
			problem("unknown key %q", key)
		}
	}
	if err := scanner.Err(); err != nil {
		config.problems = append(config.problems, err.Error())
	}
	return themes
}

func unquote(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		return value[1 : len(value)-1]
	}
	return value
}

// parseThemeNames reads "Night" or "light:Paper,dark:Night" as the light and dark names.
func parseThemeNames(value string) []string {
	if !strings.Contains(value, ":") || filepath.IsAbs(value) && !strings.Contains(value, ",") {
		return []string{value, value}
	}
	names := []string{"", ""}
	for _, part := range strings.Split(value, ",") {
		mode, name, _ := strings.Cut(strings.TrimSpace(part), ":")
		switch strings.TrimSpace(mode) {
		case "light":
			names[0] = strings.TrimSpace(name)
		case "dark":
			names[1] = strings.TrimSpace(name)
		}
	}
	return names
}

// parseConfigColor reads #rrggbb, rrggbb, #rgb or a CSS-like name Ghostty also takes.
func parseConfigColor(value string) (color.Color, error) {
	hex := strings.TrimPrefix(value, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if c, err := colorful.Hex("#" + hex); err == nil && len(hex) == 6 {
		return c, nil
	}
	if hex, ok := namedColors[strings.ToLower(value)]; ok {
		return colorful.Hex(hex)
	}
	return nil, fmt.Errorf("%q is not a color", value)
}

var namedColors = map[string]string{
	"black": "#000000", "white": "#ffffff", "red": "#ff0000", "green": "#008000", "blue": "#0000ff",
	"yellow": "#ffff00", "cyan": "#00ffff", "magenta": "#ff00ff", "gray": "#808080", "grey": "#808080",
	"orange": "#ffa500", "purple": "#800080",
}

// summary describes the config's problems in one line for a viewer's footer, or "".
func (config *riftConfig) summary() string {
	switch len(config.problems) {
	case 0:
		return ""
	case 1:
		return "⚠ " + config.problems[0]
	}
	return fmt.Sprintf("⚠ %s (and %d more; run rift config validate)", config.problems[0], len(config.problems)-1)
}

// colorsFor returns the colors to use on a light or dark terminal: the theme for that
// mode under the config's own colors.
func (config *riftConfig) colorsFor(light bool) colorSettings {
	theme := config.dark
	if light {
		theme = config.light
	}
	return theme.over(config.colors)
}

// --- Keybinds ---------------------------------------------------------------------

// keyAction is one action that keys can be bound to, with its default triggers. The
// first default is the key the viewer itself handles; any trigger bound to the action
// is turned into that key.
type keyAction struct {
	name     string
	defaults []string
	help     string
}

var diffActions = []keyAction{
	{"quit", []string{"q", "esc", "ctrl+c"}, "close the viewer"},
	{"toggle_files", []string{"tab", "shift+tab"}, "move between the file list and the diff"},
	{"move_up", []string{"up", "k"}, "move the cursor up"},
	{"move_down", []string{"down", "j"}, "move the cursor down"},
	{"page_up", []string{"pgup", "ctrl+b", "ctrl+u"}, "move up a page"},
	{"page_down", []string{"pgdown", "ctrl+f", "ctrl+d", "space"}, "move down a page"},
	{"top", []string{"g", "home"}, "go to the first line"},
	{"bottom", []string{"G", "end"}, "go to the last line"},
	{"next", []string{"]", "n"}, "next change"},
	{"previous", []string{"[", "N"}, "previous change"},
	{"next_file", []string{"}"}, "next file"},
	{"previous_file", []string{"{"}, "previous file"},
	{"copy_to_after", []string{"l", ">"}, "copy the change from Before to After"},
	{"copy_to_before", []string{"h", "<"}, "copy the change from After to Before"},
	{"undo", []string{"u"}, "undo the latest copy"},
	{"align", []string{"="}, "line the sides up"},
	{"scroll_left", []string{"left"}, "scroll sideways to the left"},
	{"scroll_right", []string{"right"}, "scroll sideways to the right"},
}

var mergeActions = []keyAction{
	{"quit", []string{"q", "ctrl+c"}, "close the editor (Esc goes back to the file list)"},
	{"move_up", []string{"k", "up"}, "scroll every column up"},
	{"move_down", []string{"j", "down"}, "scroll every column down"},
	{"page_up", []string{"pgup", "ctrl+u"}, "scroll up a page"},
	{"page_down", []string{"pgdown", "space", "ctrl+d"}, "scroll down a page"},
	{"top", []string{"g", "home"}, "go to the top"},
	{"bottom", []string{"G", "end"}, "go to the bottom"},
	{"next", []string{"]"}, "next conflict"},
	{"previous", []string{"["}, "previous conflict"},
	{"take_local", []string{"1"}, "take Local for the conflict"},
	{"take_remote", []string{"2"}, "take Remote for the conflict"},
	{"take_both", []string{"3"}, "take both, Local first"},
	{"undo", []string{"u"}, "undo the latest choice"},
	{"align", []string{"="}, "line Local and Remote up with Result"},
	{"edit", []string{"e"}, "edit Result"},
	{"files", []string{"f"}, "back to the list of unmerged files"},
	{"stage", []string{"ctrl+s"}, "complete the merge and stage the file"},
	{"scroll_left", []string{"left"}, "scroll sideways to the left"},
	{"scroll_right", []string{"right"}, "scroll sideways to the right"},
}

// keymap turns pressed keys into the keys a viewer handles.
type keymap struct {
	bound    map[string]string // trigger → the viewer's key
	defaults map[string]bool   // every default trigger
}

// newKeymap builds a viewer's keys from its actions and the config's keybinds.
func newKeymap(actions []keyAction, binds []keybind) keymap {
	k := keymap{bound: make(map[string]string), defaults: make(map[string]bool)}
	handled := make(map[string]string)
	for _, action := range actions {
		handled[action.name] = action.defaults[0]
		for _, trigger := range action.defaults {
			k.bound[trigger] = action.defaults[0]
			k.defaults[trigger] = true
		}
	}
	for _, bind := range binds {
		switch {
		case bind.action == "clear":
			clear(k.bound)
		case bind.action == "unbind":
			delete(k.bound, bind.trigger)
		default:
			if key, ok := handled[bind.action]; ok {
				k.bound[bind.trigger] = key
			}
		}
	}
	return k
}

// translate returns the key a viewer should handle for a pressed key: the bound
// action's key, nothing for a default key that was unbound, or the key itself for keys
// no action covers, such as Enter in the file list or y and n in a question.
func (k keymap) translate(stroke string) string {
	if key, ok := k.bound[stroke]; ok {
		return key
	}
	if k.defaults[stroke] {
		return ""
	}
	return stroke
}

// parseKeybind reads "trigger=action", "clear", or "trigger=unbind".
func parseKeybind(value string) (keybind, error) {
	if value == "clear" {
		return keybind{action: "clear"}, nil
	}
	// The trigger may itself be "=", as in "==align".
	split := strings.LastIndex(value, "=")
	if split <= 0 || split == len(value)-1 {
		return keybind{}, errors.New("want TRIGGER=ACTION")
	}
	trigger, action := normalizeTrigger(value[:split]), strings.TrimSpace(value[split+1:])
	if action != "unbind" && !knownAction(action) {
		return keybind{}, fmt.Errorf("unknown action %q (see rift config list-keybinds)", action)
	}
	return keybind{trigger: trigger, action: action}, nil
}

func knownAction(name string) bool {
	for _, actions := range [][]keyAction{diffActions, mergeActions} {
		for _, action := range actions {
			if action.name == name {
				return true
			}
		}
	}
	return false
}

// normalizeTrigger writes a trigger the way Bubble Tea names keys: Ghostty's names such
// as page_down and arrow_up become pgdown and up, and shift with a letter becomes the
// capital letter.
func normalizeTrigger(trigger string) string {
	parts := strings.Split(strings.TrimSpace(trigger), "+")
	if strings.HasSuffix(trigger, "++") {
		parts = append(parts[:len(parts)-2], "+")
	}
	key := parts[len(parts)-1]
	mods := map[string]bool{}
	for _, mod := range parts[:len(parts)-1] {
		mod = strings.ToLower(strings.TrimSpace(mod))
		switch mod {
		case "control":
			mod = "ctrl"
		case "opt", "option", "alt":
			mod = "alt"
		case "cmd", "command", "super":
			mod = "super"
		}
		mods[mod] = true
	}
	names := map[string]string{
		"page_up": "pgup", "page_down": "pgdown", "arrow_up": "up", "arrow_down": "down",
		"arrow_left": "left", "arrow_right": "right", "escape": "esc", "return": "enter",
		"bracket_left": "[", "bracket_right": "]", "brace_left": "{", "brace_right": "}",
		"equal": "=", "minus": "-", "comma": ",", "period": ".", "slash": "/", "backslash": "\\",
		"grave_accent": "`", "semicolon": ";", "apostrophe": "'",
	}
	if len(key) > 1 {
		key = strings.ToLower(key)
		if name, ok := names[key]; ok {
			key = name
		}
	}
	if len(key) == 1 && mods["shift"] && key >= "a" && key <= "z" {
		key = strings.ToUpper(key)
		delete(mods, "shift")
	}
	var out []string
	for _, mod := range []string{"ctrl", "alt", "super", "shift"} {
		if mods[mod] {
			out = append(out, mod)
		}
	}
	return strings.Join(append(out, key), "+")
}

// listKeybinds describes every action and the keys bound to it under a config.
func listKeybinds(binds []keybind) string {
	var out strings.Builder
	for _, section := range []struct {
		title   string
		actions []keyAction
	}{{"Diff viewer", diffActions}, {"Merge editor", mergeActions}} {
		k := newKeymap(section.actions, binds)
		fmt.Fprintf(&out, "%s\n", section.title)
		for _, action := range section.actions {
			var triggers []string
			for trigger, key := range k.bound {
				if key == action.defaults[0] {
					triggers = append(triggers, trigger)
				}
			}
			sort.Strings(triggers)
			list := strings.Join(triggers, " ")
			if list == "" {
				list = "(unbound)"
			}
			fmt.Fprintf(&out, "  %-16s %-26s %s\n", action.name, list, action.help)
		}
		out.WriteString("\n")
	}
	return strings.TrimSuffix(out.String(), "\n")
}
