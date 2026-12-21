package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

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
		got, err := filePath(env(c.vars), c.goos)
		if err != nil || got != c.want {
			t.Errorf("%v on %s: %q, %v; want %q", c.vars, c.goos, got, err, c.want)
		}
	}
}

func TestConfigReadsGhosttyStyleSettings(t *testing.T) {
	path := testutil.WriteConfig(t, map[string]string{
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
	config := Load(path)
	if len(config.Problems) != 1 || !strings.Contains(config.Problems[0], `config:13: unknown key "bogus"`) {
		t.Fatalf("problems = %q", config.Problems)
	}
	if config.Connectors != "fill" {
		t.Fatalf("connectors = %q", config.Connectors)
	}
	dark := config.ColorsFor(false)
	// The config's own background wins over the theme's; the theme fills the rest.
	if testutil.Hex(dark.Background) != "#101010" || testutil.Hex(dark.Foreground) != "#eeeeee" || testutil.Hex(dark.Palette[1]) != "#ff5555" ||
		testutil.Hex(dark.Palette[4]) != "#3366ff" || testutil.Hex(dark.Palette[2]) != "#00ff00" || testutil.Hex(dark.Added) != "#22aa44" {
		t.Fatalf("dark colors = %+v", dark)
	}
	if light := config.ColorsFor(true); light.Foreground != nil || testutil.Hex(light.Background) != "#101010" {
		t.Fatalf("light colors = %+v", light)
	}
	want := []Keybind{{"ctrl+n", "next"}, {"J", "move_down"}, {"pgdown", "page_down"}, {"x", "unbind"}}
	for i, bind := range want {
		if i >= len(config.Keybinds) || config.Keybinds[i] != bind {
			t.Fatalf("keybinds = %+v", config.Keybinds)
		}
	}
}

func TestConfigReportsBadValues(t *testing.T) {
	config := Load(testutil.WriteConfig(t, map[string]string{"config": "palette = 20=#fff\nbackground = nope\nkeybind = a=fly\ntheme = Gone\nno equals\n"}))
	text := strings.Join(config.Problems, "\n")
	for _, want := range []string{"config:1: palette", "config:2: background", `unknown action "fly"`, `theme "Gone"`, "config:5: expected key = value"} {
		if !strings.Contains(text, want) {
			t.Errorf("problems lack %q:\n%s", want, text)
		}
	}
}

func TestKeybindsRemapTheViewers(t *testing.T) {
	keys := NewKeymap(DiffActions, []Keybind{{"ctrl+n", "next"}, {"n", "unbind"}, {"J", "move_down"}})
	cases := map[string]string{"ctrl+n": "]", "]": "]", "n": "", "J": "down", "j": "down", "enter": "enter"}
	for stroke, want := range cases {
		if got := keys.Translate(stroke); got != want {
			t.Errorf("%q → %q, want %q", stroke, got, want)
		}
	}
	cleared := NewKeymap(MergeActions, []Keybind{{action: "clear"}, {"x", "take_local"}})
	if cleared.Translate("1") != "" || cleared.Translate("x") != "1" || cleared.Translate("y") != "y" {
		t.Fatal("clear did not drop the defaults")
	}
	if got := normalizeTrigger("Control+Shift+arrow_up"); got != "ctrl+shift+up" {
		t.Fatalf("trigger = %q", got)
	}
	if !strings.Contains(ListKeybinds([]Keybind{{"ctrl+n", "next"}}), "] ctrl+n") {
		t.Fatal("list-keybinds does not show the new binding")
	}
}
