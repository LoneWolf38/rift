package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func writeConfig(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "config")
}

func useConfig(t *testing.T, config *riftConfig) {
	t.Helper()
	previous := activeConfig
	activeConfig = config
	t.Cleanup(func() { activeConfig = previous })
}

func TestRiftConfigPathFollowsXDG(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	cases := []struct {
		vars map[string]string
		goos string
		want string
	}{
		{map[string]string{"HOME": "/home/me"}, "linux", "/home/me/.config/rift/config"},
		{map[string]string{"HOME": "/home/me", "XDG_CONFIG_HOME": "/x"}, "darwin", "/x/rift/config"},
		{map[string]string{"AppData": `C:\Users\me\AppData\Roaming`}, "windows", filepath.Join(`C:\Users\me\AppData\Roaming`, "rift", "config")},
		{map[string]string{"HOME": "/home/me", "RIFT_CONFIG": "/etc/rift"}, "linux", "/etc/rift"},
	}
	for _, c := range cases {
		got, err := riftConfigPath(env(c.vars), c.goos)
		if err != nil || got != c.want {
			t.Errorf("%v on %s: %q, %v; want %q", c.vars, c.goos, got, err, c.want)
		}
	}
}

func TestConfigReadsGhosttyStyleSettings(t *testing.T) {
	path := writeConfig(t, map[string]string{
		"config": `# rift
theme = light:Paper,dark:Night
background = #101010
palette = 4=#3366ff
palette = 2 = 00ff00
added-color = "#22aa44"
connectors = fill
keybind = ctrl+n=next
keybind = shift+j=move_down
keybind = page_down=page_down
keybind = x=unbind
config-file = ?missing
bogus = 1
`,
		"themes/Night": "foreground = #eeeeee\nbackground = #000000\npalette = 1=#ff5555\n",
		"themes/Paper": "background = #fafafa\n",
	})
	config := loadConfig(path)
	if len(config.problems) != 1 || !strings.Contains(config.problems[0], `config:13: unknown key "bogus"`) {
		t.Fatalf("problems = %q", config.problems)
	}
	if config.connectors != "fill" {
		t.Fatalf("connectors = %q", config.connectors)
	}
	dark := config.colorsFor(false)
	// The config's own background wins over the theme's; the theme fills the rest.
	if colorHex(dark.background) != "#101010" || colorHex(dark.foreground) != "#eeeeee" || colorHex(dark.palette[1]) != "#ff5555" ||
		colorHex(dark.palette[4]) != "#3366ff" || colorHex(dark.palette[2]) != "#00ff00" || colorHex(dark.added) != "#22aa44" {
		t.Fatalf("dark colors = %+v", dark)
	}
	if light := config.colorsFor(true); light.foreground != nil || colorHex(light.background) != "#101010" {
		t.Fatalf("light colors = %+v", light)
	}
	want := []keybind{{"ctrl+n", "next"}, {"J", "move_down"}, {"pgdown", "page_down"}, {"x", "unbind"}}
	for i, bind := range want {
		if i >= len(config.keybinds) || config.keybinds[i] != bind {
			t.Fatalf("keybinds = %+v", config.keybinds)
		}
	}
}

func colorHex(c interface{ RGBA() (r, g, b, a uint32) }) string {
	if c == nil {
		return ""
	}
	return hexString(c)
}

func TestConfigReportsBadValues(t *testing.T) {
	config := loadConfig(writeConfig(t, map[string]string{"config": "palette = 20=#fff\nbackground = nope\nkeybind = a=fly\ntheme = Gone\nno equals\n"}))
	text := strings.Join(config.problems, "\n")
	for _, want := range []string{"config:1: palette", "config:2: background", `unknown action "fly"`, `theme "Gone"`, "config:5: expected key = value"} {
		if !strings.Contains(text, want) {
			t.Errorf("problems lack %q:\n%s", want, text)
		}
	}
}

func TestKeybindsRemapTheViewers(t *testing.T) {
	keys := newKeymap(diffActions, []keybind{{"ctrl+n", "next"}, {"n", "unbind"}, {"J", "move_down"}})
	cases := map[string]string{"ctrl+n": "]", "]": "]", "n": "", "J": "down", "j": "down", "enter": "enter"}
	for stroke, want := range cases {
		if got := keys.translate(stroke); got != want {
			t.Errorf("%q → %q, want %q", stroke, got, want)
		}
	}
	cleared := newKeymap(mergeActions, []keybind{{action: "clear"}, {"x", "take_local"}})
	if cleared.translate("1") != "" || cleared.translate("x") != "1" || cleared.translate("y") != "y" {
		t.Fatal("clear did not drop the defaults")
	}
	if got := normalizeTrigger("Control+Shift+arrow_up"); got != "ctrl+shift+up" {
		t.Fatalf("trigger = %q", got)
	}
	if !strings.Contains(listKeybinds([]keybind{{"ctrl+n", "next"}}), "] ctrl+n") {
		t.Fatal("list-keybinds does not show the new binding")
	}
}

func TestConfigReachesTheViewers(t *testing.T) {
	config := loadConfig(writeConfig(t, map[string]string{"config": "background = #202020\nadded-color = #00ff00\nkeybind = x=take_remote\n"}))
	useConfig(t, config)
	theme := themeFromTerminal(termColors{})
	if colorHex(theme.background) != "#202020" || theme.incoming.ink == "" {
		t.Fatalf("theme = %+v", theme)
	}
	app, controller := testMergeApp(t, "a\n", "b\n", "c\n", "<<<<<<< HEAD\nb\n=======\nc\n>>>>>>> topic\n")
	if app.View().BackgroundColor == nil {
		t.Fatal("the config's background is not set on the terminal")
	}
	app.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if controller.draft.text != "c\n" {
		t.Fatalf("x bound to take_remote left %q", controller.draft.text)
	}
}
