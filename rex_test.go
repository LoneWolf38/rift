package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestViewerFloatsInCenteredLayer(t *testing.T) {
	window := "window:caller"
	argv := []string{"/usr/bin/env", "REXDIFF_INLINE=1", "/tmp/bin/rexdiff", "diff"}
	args, err := viewerLayerArgs("session:1", &window, terminalLayout("rexdiff", "/tmp/work tree", argv))
	if err != nil {
		t.Fatal(err)
	}
	if args.SessionID != "session:1" || args.WindowID == nil || *args.WindowID != window ||
		args.Bounds != [4]float64{0.05, 0.05, 0.9, 0.9} || args.Focus == nil || !*args.Focus {
		t.Fatalf("wrong floating layer placement: %#v", args)
	}
	var block rexTerminal
	if err := json.Unmarshal(args.Layout["block"], &block); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(block.Options.Command, argv) || block.Options.Cwd != "/tmp/work tree" ||
		block.Options.Shell != "none" || block.Options.Login {
		t.Fatalf("wrong launch options: %#v", block)
	}
}

func TestMergePanesStartFromEnvironment(t *testing.T) {
	layout := viewerLayout("/tmp/bin/rexdiff", "/tmp/w", "/tmp/s.sock", mergeRoles)
	result := layout.Split.After.Block
	want := []string{"/usr/bin/env", "REXDIFF_PANE=result", "REXDIFF_SOCKET=/tmp/s.sock", "/tmp/bin/rexdiff"}
	if result == nil || !reflect.DeepEqual(result.Options.Command, want) {
		t.Fatalf("Result pane launch = %#v", result)
	}
}

func TestDefaultCommandUsesInteractiveDiff(t *testing.T) {
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q")
	t.Chdir(dir)
	t.Setenv("REX_BLOCK", "")
	// Keep the viewer out of this terminal: with a Rex server set, rexdiff tries to open a layer.
	t.Setenv("REX_SERVER", "unix:///nonexistent/rex.sock")
	t.Setenv(envInline, "")
	if code, err := executeCLI(t.Context(), []string{"diff"}, run, quiet); code != 0 || err != nil {
		t.Fatalf("expected an empty Git comparison before connecting to Rex, got %d, %v", code, err)
	}
	writeFixture(t, dir, "file.go", "package example\n")
	fixtureGit(t, dir, "add", "file.go")
	if code, err := executeCLI(t.Context(), []string{"diff", "--cached"}, run, quiet); code != 1 || err == nil || os.IsNotExist(err) {
		t.Fatalf("expected a Rex target error for the staged change, got %d, %v", code, err)
	}
}
