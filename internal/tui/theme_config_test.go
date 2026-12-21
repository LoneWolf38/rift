package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/LoneWolf38/rift/internal/config"
	"github.com/LoneWolf38/rift/internal/testutil"
)

func useConfig(t *testing.T, c *config.Config) {
	t.Helper()
	previous := config.Active
	config.Active = c
	t.Cleanup(func() { config.Active = previous })
}

func TestConfigReachesTheViewers(t *testing.T) {
	c := config.Load(testutil.WriteConfig(t, map[string]string{"config": "background = #202020\nadded-color = #00ff00\nkeybind = x=take_remote\n"}))
	useConfig(t, c)
	theme := themeFromTerminal(termColors{})
	if testutil.Hex(theme.background) != "#202020" || theme.incoming.ink == "" {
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
