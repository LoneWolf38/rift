package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestViewerFloatsInCenteredLayer(t *testing.T) {
	path := "/tmp/rexdiff socket"
	window := "window:caller"
	args, err := viewerLayerArgs("session:1", &window, "/tmp/bin/rexdiff", "/tmp/work tree", path,
		[]paneRole{beforePane, afterPane})
	if err != nil {
		t.Fatal(err)
	}
	if args.SessionID != "session:1" || args.WindowID == nil || *args.WindowID != window ||
		args.Bounds != [4]float64{0.05, 0.05, 0.9, 0.9} || args.Focus == nil || !*args.Focus {
		t.Fatalf("wrong floating layer placement: %#v", args)
	}
	var split rexSplit
	if err := json.Unmarshal(args.Layout["split"], &split); err != nil {
		t.Fatal(err)
	}
	if split.Direction != "horizontal" || split.Ratio != 0.5 || split.Before.Block == nil || split.After.Block == nil {
		t.Fatalf("expected two equal side-by-side terminal panes: %#v", split)
	}
	for i, block := range []*rexTerminal{split.Before.Block, split.After.Block} {
		role := []paneRole{beforePane, afterPane}[i]
		wantCommand := []string{"/tmp/bin/rexdiff", "_pane", path, string(role)}
		if block.Label != role.label() || !reflect.DeepEqual(block.Options.Command, wantCommand) ||
			block.Options.Cwd != "/tmp/work tree" || block.Options.Shell != "none" || block.Options.Login {
			t.Fatalf("wrong launch options for %s: %#v", role, block)
		}
	}
}

func TestDefaultCommandUsesInteractiveDiff(t *testing.T) {
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "-q")
	t.Chdir(dir)
	t.Setenv("REX_BLOCK", "")
	if code, err := run(t.Context(), nil); code != 0 || err != nil {
		t.Fatalf("expected an empty Git comparison before connecting to Rex, got %d, %v", code, err)
	}
	writeFixture(t, dir, "file.go", "package example\n")
	fixtureGit(t, dir, "add", "file.go")
	if code, err := run(t.Context(), []string{"--cached"}); code != 1 || err == nil || os.IsNotExist(err) {
		t.Fatalf("expected a Rex target error for the staged change, got %d, %v", code, err)
	}
}
