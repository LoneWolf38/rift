package rex

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestRexConfigDirFollowsRex(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	for _, test := range []struct {
		name string
		goos string
		env  map[string]string
		want string
	}{
		{"REX_CONFIG wins", "darwin", map[string]string{"REX_CONFIG": "/cfg/mine.lua", "HOME": "/h"}, "/cfg"},
		{"XDG", "linux", map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"}, filepath.Join("/x", "rex")},
		{"home", "darwin", map[string]string{"HOME": "/h"}, filepath.Join("/h", ".config", "rex")},
		{"Windows AppData", "windows", map[string]string{"AppData": `C:\Users\me\AppData\Roaming`, "XDG_CONFIG_HOME": "/x"},
			filepath.Join(`C:\Users\me\AppData\Roaming`, "rex")},
	} {
		got, err := rexConfigDir(env(test.env), test.goos)
		if err != nil || got != test.want {
			t.Errorf("%s: got %q, %v; want %q", test.name, got, err, test.want)
		}
	}
	if _, err := rexConfigDir(env(nil), "windows"); err == nil {
		t.Error("Windows without AppData did not fail")
	}
}

func TestPluginFilesPerPlatform(t *testing.T) {
	for _, test := range []struct {
		platform, binary, comment string
	}{
		{"unix", "/home/me/go/bin/rift", "macOS and Linux"},
		{"windows", `C:\Program Files\rift\rift.exe`, "Windows"},
	} {
		files, err := pluginFiles(test.platform, test.binary)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 2 || files["core.lua"] == nil || !bytes.Contains(files["init.lua"], []byte(test.comment)) {
			t.Fatalf("%s files: %v", test.platform, sortedKeys(files))
		}
		if want := "local RIFT = " + luaString(test.binary); !bytes.Contains(files["init.lua"], []byte(want)) {
			t.Fatalf("%s init.lua lacks %s:\n%s", test.platform, want, files["init.lua"])
		}
		if luac, err := exec.LookPath("luac"); err == nil {
			dir := t.TempDir()
			for name, data := range files {
				path := filepath.Join(dir, name)
				testutil.WriteFile(t, dir, name, string(data))
				if output, err := exec.Command(luac, "-p", path).CombinedOutput(); err != nil {
					t.Errorf("%s %s does not parse: %s", test.platform, name, output)
				}
			}
		}
	}
	if luaString(`C:\a "b"`) != `"C:\\a \"b\""` {
		t.Fatalf("luaString = %s", luaString(`C:\a "b"`))
	}
	if _, err := pluginFiles("plan9", "/rift"); err == nil {
		t.Fatal("unknown platform accepted")
	}
}

func TestInstallAndUninstallActions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("REX_CONFIG", "")
	t.Setenv("PATH", "") // keep the real rex from reloading its config
	original := "rex.bind(\"cmd+k\", \"clear\")\nrequire(\"rexdiff\")"
	testutil.WriteFile(t, dir, "init.lua", original)
	var out bytes.Buffer
	options := Options{configDir: dir, platform: "unix", binary: "/opt/rift", out: &out}

	options.dryRun = true
	if err := Install(t.Context(), options); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rift")); !os.IsNotExist(err) || testutil.ReadFile(t, filepath.Join(dir, "init.lua")) != original ||
		!strings.Contains(out.String(), "would write") || !strings.Contains(out.String(), "would add require(\"rift\")") {
		t.Fatalf("dry run changed files or said %q", out.String())
	}

	options.dryRun = false
	out.Reset()
	if err := Install(t.Context(), options); err != nil {
		t.Fatal(err)
	}
	init := testutil.ReadFile(t, filepath.Join(dir, "init.lua"))
	if init != original+"\nrequire(\"rift\")"+requireNote+"\n" || testutil.ReadFile(t, filepath.Join(dir, "init.lua.bak")) != original {
		t.Fatalf("init.lua = %q", init)
	}
	if !strings.Contains(testutil.ReadFile(t, filepath.Join(dir, "rift", "init.lua")), `local RIFT = "/opt/rift"`) {
		t.Fatal("init.lua of the plugin lacks the binary")
	}
	if !strings.Contains(out.String(), "rexdiff.lua") {
		t.Fatalf("no note about the old rexdiff action: %q", out.String())
	}

	out.Reset()
	if err := Install(t.Context(), options); err != nil || !strings.Contains(out.String(), "up to date") ||
		strings.Count(testutil.ReadFile(t, filepath.Join(dir, "init.lua")), `require("rift")`) != 1 {
		t.Fatalf("second install: %v, %q", err, out.String())
	}

	core := filepath.Join(dir, "rift", "core.lua")
	testutil.WriteFile(t, filepath.Join(dir, "rift"), "core.lua", "-- my edit\n")
	options.binary = "/new/rift"
	if err := Install(t.Context(), options); err == nil || !strings.Contains(err.Error(), "--force") ||
		testutil.ReadFile(t, core) != "-- my edit\n" {
		t.Fatalf("edited file was replaced: %v", err)
	}
	if err := Uninstall(t.Context(), options); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("uninstall removed an edited file: %v", err)
	}
	options.force = true
	if err := Install(t.Context(), options); err != nil || testutil.ReadFile(t, core) == "-- my edit\n" {
		t.Fatalf("--force did not replace the edited file: %v", err)
	}
	options.force = false

	out.Reset()
	if err := Uninstall(t.Context(), options); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rift")); !os.IsNotExist(err) {
		t.Fatal("uninstall left the rift folder")
	}
	if got := testutil.ReadFile(t, filepath.Join(dir, "init.lua")); got != original+"\n" {
		t.Fatalf("uninstall left init.lua as %q", got)
	}
}

func TestInstallCreatesMissingInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rex")
	t.Setenv("REX_CONFIG", "")
	t.Setenv("PATH", "")
	var out bytes.Buffer
	options := Options{configDir: dir, platform: "windows", binary: `C:\rift.exe`, out: &out}
	if err := Install(t.Context(), options); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadFile(t, filepath.Join(dir, "init.lua")); got != `require("rift")`+requireNote+"\n" {
		t.Fatalf("new init.lua = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "init.lua.bak")); !os.IsNotExist(err) {
		t.Fatal("backed up an init.lua that did not exist")
	}
}
