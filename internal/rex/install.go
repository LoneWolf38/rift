// Package rex installs rift's Lua actions into Rex's config folder and removes them.
package rex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// actionFiles holds the Lua actions `rift rex install` copies into Rex's config folder:
// common/ for every platform, and unix/ or windows/ for one.
//
//go:embed actions
var actionFiles embed.FS

const (
	pluginDir    = "rift"            // the folder under Rex's config folder
	manifestName = ".installed"      // records what was installed, to spot edits
	requireLine  = `require("rift")` // the line added to init.lua
	binaryMarker = `"{{RIFT}}"`      // replaced with the rift binary's path as a Lua string
	requireNote  = " -- added by rift rex install"
)

// requirePattern matches a line that already loads the plugin, however it's quoted.
var requirePattern = regexp.MustCompile(`(?m)^\s*require\s*\(?\s*["']rift["']\s*\)?.*$`)

// Options say where to install the actions and how; Target fills them in.
type Options struct {
	configDir string // Rex's config folder, holding init.lua
	platform  string // "unix" or "windows"
	binary    string // absolute path of the rift binary the actions run
	dryRun    bool
	force     bool
	out       io.Writer
}

// rexConfigDir returns the folder that holds Rex's init.lua, found the way Rex finds it.
func rexConfigDir(getenv func(string) string, goos string) (string, error) {
	if file := getenv("REX_CONFIG"); file != "" {
		return filepath.Dir(file), nil
	}
	if goos == "windows" {
		if appData := getenv("AppData"); appData != "" {
			return filepath.Join(appData, "rex"), nil
		}
		return "", errors.New("%AppData% is not set")
	}
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "rex"), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("$HOME is not set")
	}
	return filepath.Join(home, ".config", "rex"), nil
}

// initFile returns Rex's init.lua: the file REX_CONFIG names, or init.lua in the folder.
func (o Options) initFile() string {
	if file := os.Getenv("REX_CONFIG"); file != "" && filepath.Dir(file) == o.configDir {
		return file
	}
	return filepath.Join(o.configDir, "init.lua")
}

func defaultPlatform(goos string) string {
	if goos == "windows" {
		return "windows"
	}
	return "unix"
}

// riftBinary returns the absolute path of the running rift binary, for the actions to run.
func riftBinary() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return executable, nil
}

// pluginFiles returns the files to install, keyed by their path under the plugin folder.
func pluginFiles(platform, binary string) (map[string][]byte, error) {
	if platform != "unix" && platform != "windows" {
		return nil, fmt.Errorf("--platform must be unix or windows, not %q", platform)
	}
	files := make(map[string][]byte)
	for _, source := range []string{"common", platform} {
		root := path.Join("actions", source)
		err := fs.WalkDir(actionFiles, root, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := actionFiles.ReadFile(name)
			if err != nil {
				return err
			}
			data = bytes.ReplaceAll(data, []byte(binaryMarker), []byte(luaString(binary)))
			files[strings.TrimPrefix(name, root+"/")] = data
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// luaString quotes s as a Lua string literal. Backslashes in Windows paths are escaped.
func luaString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readManifest returns the digest of each file the last install wrote.
func readManifest(dir string) map[string]string {
	manifest := make(map[string]string)
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return manifest
	}
	for _, line := range strings.Split(string(data), "\n") {
		if sum, name, ok := strings.Cut(line, "  "); ok {
			manifest[name] = sum
		}
	}
	return manifest
}

func writeManifest(dir string, files map[string][]byte) error {
	var b strings.Builder
	for _, name := range sortedKeys(files) {
		fmt.Fprintf(&b, "%s  %s\n", digest(files[name]), name)
	}
	return os.WriteFile(filepath.Join(dir, manifestName), []byte(b.String()), 0o644)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// edited reports whether a file on disk differs from what the last install wrote.
func edited(current []byte, name string, manifest map[string]string) bool {
	sum, ok := manifest[name]
	return !ok || digest(current) != sum
}

// Install copies the actions into Rex's config folder, loads them from init.lua and
// reloads Rex's config.
func Install(ctx context.Context, o Options) error {
	files, err := pluginFiles(o.platform, o.binary)
	if err != nil {
		return err
	}
	dir := filepath.Join(o.configDir, pluginDir)
	manifest := readManifest(dir)
	prefix := ""
	if o.dryRun {
		prefix = "would "
	}

	var write []string
	for _, name := range sortedKeys(files) {
		target := filepath.Join(dir, filepath.FromSlash(name))
		current, err := os.ReadFile(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case bytes.Equal(current, files[name]):
			continue
		case edited(current, name, manifest) && !o.force:
			return fmt.Errorf("%s was changed since rift installed it; use --force to replace it", target)
		}
		write = append(write, name)
	}
	if len(write) == 0 {
		fmt.Fprintf(o.out, "Rex actions are up to date in %s\n", dir)
	}
	for _, name := range write {
		target := filepath.Join(dir, filepath.FromSlash(name))
		fmt.Fprintf(o.out, "%swrite %s\n", prefix, target)
		if o.dryRun {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, files[name], 0o644); err != nil {
			return err
		}
	}
	if !o.dryRun && len(write) > 0 {
		if err := writeManifest(dir, files); err != nil {
			return err
		}
	}

	initFile := o.initFile()
	init, err := os.ReadFile(initFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !requirePattern.Match(init) {
		fmt.Fprintf(o.out, "%sadd %s to %s\n", prefix, requireLine, initFile)
		if !o.dryRun {
			if err := addRequire(initFile, init); err != nil {
				return err
			}
		}
	}
	if !o.dryRun {
		reloadRex(ctx, o.out)
	}
	noteOldAction(o.out, o.configDir, init)
	return nil
}

// addRequire appends the require line to init.lua, after saving init.lua.bak.
func addRequire(initFile string, init []byte) error {
	if len(init) > 0 {
		if err := os.WriteFile(initFile+".bak", init, 0o644); err != nil {
			return err
		}
	} else if err := os.MkdirAll(filepath.Dir(initFile), 0o755); err != nil {
		return err
	}
	text := string(init)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return os.WriteFile(initFile, []byte(text+requireLine+requireNote+"\n"), 0o644)
}

// Uninstall removes the actions and their require line from init.lua.
func Uninstall(ctx context.Context, o Options) error {
	dir := filepath.Join(o.configDir, pluginDir)
	manifest := readManifest(dir)
	prefix := ""
	if o.dryRun {
		prefix = "would "
	}
	for _, name := range sortedKeys(manifest) {
		target := filepath.Join(dir, filepath.FromSlash(name))
		current, err := os.ReadFile(target)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if edited(current, name, manifest) && !o.force {
			return fmt.Errorf("%s was changed since rift installed it; use --force to remove it", target)
		}
		fmt.Fprintf(o.out, "%sremove %s\n", prefix, target)
		if !o.dryRun {
			if err := os.Remove(target); err != nil {
				return err
			}
		}
	}
	if !o.dryRun {
		_ = os.Remove(filepath.Join(dir, manifestName))
		removeEmptyDirs(dir)
	}

	initFile := o.initFile()
	init, err := os.ReadFile(initFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if requirePattern.Match(init) {
		fmt.Fprintf(o.out, "%sremove %s from %s\n", prefix, requireLine, initFile)
		if !o.dryRun {
			if err := os.WriteFile(initFile+".bak", init, 0o644); err != nil {
				return err
			}
			if err := os.WriteFile(initFile, withoutRequire(init), 0o644); err != nil {
				return err
			}
		}
	}
	if !o.dryRun {
		reloadRex(ctx, o.out)
	}
	return nil
}

// withoutRequire returns init.lua with every line that loads the plugin removed.
func withoutRequire(init []byte) []byte {
	lines := strings.SplitAfter(string(init), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !requirePattern.MatchString(strings.TrimRight(line, "\r\n")) {
			kept = append(kept, line)
		}
	}
	return []byte(strings.Join(kept, ""))
}

// removeEmptyDirs removes dir and its subfolders when nothing else is left in them.
func removeEmptyDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			removeEmptyDirs(filepath.Join(dir, entry.Name()))
		}
	}
	_ = os.Remove(dir) // fails, as intended, unless the folder is empty
}

// reloadRex asks the Rex server to read init.lua again, when the rex command is there.
func reloadRex(ctx context.Context, out io.Writer) {
	rex, err := exec.LookPath("rex")
	if err != nil {
		fmt.Fprintln(out, "Reload Rex's config to pick up the change (rex config reload).")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, rex, "config", "reload").CombinedOutput(); err != nil {
		fmt.Fprintf(out, "Could not reload Rex's config (%v): %s\n", err, strings.TrimSpace(string(output)))
		return
	}
	fmt.Fprintln(out, "Reloaded Rex's config.")
}

// noteOldAction points out the action rexdiff's README had you set up by hand.
func noteOldAction(out io.Writer, configDir string, init []byte) {
	old := filepath.Join(configDir, "rexdiff.lua")
	if _, err := os.Stat(old); err == nil || bytes.Contains(init, []byte(`require("rexdiff")`)) {
		fmt.Fprintf(out, "Note: %s and its require(\"rexdiff\") line are from rexdiff. rift's actions replace them; remove both when you're ready.\n", old)
	}
}

// Target gathers what install and uninstall act on from the flags.
func Target(platform, binary string, dryRun, force bool, out io.Writer) (Options, error) {
	dir, err := rexConfigDir(os.Getenv, runtime.GOOS)
	if err != nil {
		return Options{}, err
	}
	if platform == "" {
		platform = defaultPlatform(runtime.GOOS)
	}
	if binary == "" {
		if binary, err = riftBinary(); err != nil {
			return Options{}, err
		}
	} else if binary, err = filepath.Abs(binary); err != nil {
		return Options{}, err
	}
	return Options{configDir: dir, platform: platform, binary: binary, dryRun: dryRun, force: force, out: out}, nil
}
