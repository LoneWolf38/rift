package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LoneWolf38/rift/internal/testutil"
)

func TestMergeDraftPreservesUntouchedBytes(t *testing.T) {
	conflict := "<<<<<<< HEAD\r\n\tcurrent\r\n||||||| base\r\nold\r\n=======\r\n\tincoming\r\n>>>>>>> branch\r\n"
	start, end := "header\r\n", "tail"
	for choice, want := range map[string]string{
		"1": "\tcurrent\r\n", "2": "\tincoming\r\n", "3": "\tcurrent\r\n\tincoming\r\n",
	} {
		draft := newMergeDraft(start+conflict+end, 7)
		if draft.problem != nil || len(draft.blocks) != 1 {
			t.Fatalf("bad diff3 scan: %#v", draft)
		}
		draft.accept(choice, "", "")
		if draft.text != start+want+end {
			t.Errorf("choice %s produced %q", choice, draft.text)
		}
	}

	draft := newMergeDraft(start+conflict+end, 7)
	draft.cursor = len(draft.text)
	if err := draft.edit("paste", "\t🌱"); err != nil {
		t.Fatal(err)
	}
	draft.edit("backspace", "")
	draft.edit("enter", "")
	draft.edit("paste", "done")
	if want := start + conflict + end + "\t\r\ndone"; draft.text != want {
		t.Fatalf("edit got %q, want %q", draft.text, want)
	}
	draft.edit("home", "")
	draft.edit("backspace", "")
	if want := start + conflict + end + "\tdone"; draft.text != want {
		t.Fatalf("backspace split a CRLF: %q", draft.text)
	}
}

func TestMergeDraftNavigatesAndValidatesMarkers(t *testing.T) {
	block := "<<<<<<<<< HEAD\ncurrent\n=========\nincoming\n>>>>>>>>> topic\n"
	draft := newMergeDraft(block+"unchanged\n"+block, 9)
	if draft.problem != nil || len(draft.blocks) != 2 {
		t.Fatalf("custom markers not found: %#v", draft)
	}
	draft.jump(1)
	draft.accept("2", "", "")
	if draft.text != block+"unchanged\nincoming\n" || len(draft.blocks) != 1 {
		t.Fatalf("changed the wrong conflict: %q", draft.text)
	}
	draft.accept("1", "", "")
	if draft.text != "current\nunchanged\nincoming\n" || len(draft.blocks) != 0 {
		t.Fatalf("first conflict remains: %q", draft.text)
	}
	if _, err := scanConflicts("<<<<<<< HEAD\nvalue\n", 7); err == nil {
		t.Fatal("completed a malformed marker sequence")
	}
	if blocks, err := scanConflicts("Title\n=======\nCode example.", 7); err != nil || len(blocks) != 0 {
		t.Fatalf("ordinary heading detected as a conflict: %v, %v", blocks, err)
	}
}

func TestMergeDraftPreservesSideEOFAndFindsOrphanedSeparator(t *testing.T) {
	text := "<<<<<<< HEAD\ncurrent\n=======\nincoming\n>>>>>>> topic\n"
	for choice, want := range map[string]string{"1": "current", "2": "incoming", "3": "current\nincoming"} {
		draft := newMergeDraft(text, 7)
		draft.accept(choice, "earlier\ncurrent", "incoming")
		if draft.text != want {
			t.Errorf("choice %s got %q, want %q", choice, draft.text, want)
		}
	}
	draft := newMergeDraft(text, 7)
	draft.replace(mergeSpan{strings.Index(text, ">>>>>>>"), len(text)}, "")
	draft.replace(mergeSpan{0, strings.Index(text, "\n") + 1}, "")
	if draft.problem == nil || !strings.Contains(draft.problem.Error(), "orphaned") {
		t.Fatalf("orphaned separator was accepted: %v", draft.problem)
	}
	start := strings.Index(draft.text, "=======")
	draft.replace(mergeSpan{start, start + len("=======\n")}, "")
	if draft.problem != nil {
		t.Fatal(draft.problem)
	}
}

func TestMergeStagesOnlySelectedPathAndRetries(t *testing.T) {
	dir := makeMergeFixture(t)
	repo, err := openMergeRepo(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.root.Close()

	path := "src/:(glob)*\tname.go"
	files, err := repo.entries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 4 || files[0].path != "added.txt" || files[0].reason != "" ||
		files[1].path != "image.bin" || !strings.Contains(files[1].reason, "binary") ||
		files[2].path != "other.go" || files[2].reason != "" ||
		files[3].path != path || files[3].reason != "" {
		t.Fatalf("wrong entries: %#v", files)
	}
	normalized, err := repo.relativePath(filepath.Join(dir, "src"), ":(glob)*\tname.go")
	if err != nil || normalized != path {
		t.Fatalf("direct path: %q, %v", normalized, err)
	}
	stages, err := repo.stages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	file, err := repo.load(t.Context(), path, stages[path])
	if err != nil || file.width != 9 || !strings.Contains(file.current, "current") || !strings.Contains(file.incoming, "incoming") {
		t.Fatalf("wrong stage sources: %#v, %v", file, err)
	}
	added, err := repo.load(t.Context(), "added.txt", stages["added.txt"])
	if err != nil || added.stages[0].oid != "" {
		t.Fatalf("add/add could not be opened: %#v, %v", added, err)
	}

	originalIndex := testutil.Git(t, dir, "ls-files", "--stage")
	originalResult := file.disk.text
	draft := newMergeDraft(originalResult, file.width)
	if len(draft.blocks) != 1 || draft.problem != nil {
		t.Fatalf("git diff3 markers not found: %#v", draft)
	}
	if err := repo.complete(t.Context(), file, originalResult); err == nil {
		t.Fatal("stage allowed with unresolved markers")
	}
	draft.accept("3", "", "")
	if got, _ := os.ReadFile(filepath.Join(dir, path)); string(got) != originalResult ||
		testutil.Git(t, dir, "ls-files", "--stage") != originalIndex {
		t.Fatal("choosing a draft resolution wrote to Git before completion")
	}

	initialMode := file.disk.info.Mode()
	lock := filepath.Join(dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err = repo.complete(t.Context(), file, draft.text)
	if err == nil || !strings.Contains(err.Error(), "result saved, staging failed") || !file.pending ||
		testutil.Git(t, dir, "ls-files", "--stage") != originalIndex {
		t.Fatalf("wrong partial result: %v, pending=%v", err, file.pending)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, path)); string(got) != draft.text {
		t.Fatal("draft was not saved before staging failed")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := repo.complete(t.Context(), file, draft.text); err != nil || file.pending {
		t.Fatalf("staging retry failed: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, path))
	if err != nil || info.Mode() != initialMode {
		t.Fatalf("file permissions changed: %v, %v", info, err)
	}
	remaining, err := repo.stages(t.Context())
	if err != nil || len(remaining) != 3 || remaining["other.go"] != stages["other.go"] ||
		remaining["added.txt"] != stages["added.txt"] || remaining["image.bin"] != stages["image.bin"] ||
		remaining[path] != (mergeStages{}) {
		t.Fatalf("staged other paths: %#v, %v", remaining, err)
	}
}

func TestMergeRejectsExternalWorktreeAndIndexChanges(t *testing.T) {
	dir := makeMergeFixture(t)
	repo, err := openMergeRepo(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.root.Close()
	path := "other.go"
	stages, err := repo.stages(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := repo.load(t.Context(), path, stages[path])
	if err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, dir, path, "changed on disk\n")
	if err := repo.complete(t.Context(), file, "draft\n"); err == nil || !strings.Contains(err.Error(), "working file changed externally") {
		t.Fatalf("overwrote modified worktree: %v", err)
	}
	testutil.Git(t, dir, "add", "--", path)
	if err := repo.complete(t.Context(), file, "draft\n"); err == nil || !strings.Contains(err.Error(), "index stages changed externally") {
		t.Fatalf("overwrote modified index: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil || string(data) != "changed on disk\n" {
		t.Fatalf("overwrote external changes: %q %v", data, err)
	}
}

func makeMergeFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testutil.Git(t, dir, "init", "-q", "-b", "main")
	testutil.Git(t, dir, "config", "merge.conflictStyle", "diff3")
	paths := []string{"src/:(glob)*\tname.go", "other.go"}
	testutil.WriteFile(t, dir, ".gitattributes", "src/** conflict-marker-size=9\n")
	for _, path := range paths {
		testutil.WriteFile(t, dir, path, "base\n")
	}
	testutil.WriteFile(t, dir, "image.bin", "\x00base")
	testutil.Git(t, dir, "add", ".")
	testutil.Git(t, dir, "commit", "-qm", "base")

	change := func(side string) {
		for _, path := range paths {
			testutil.WriteFile(t, dir, path, side+"\n")
		}
		testutil.WriteFile(t, dir, "image.bin", "\x00"+side)
		testutil.WriteFile(t, dir, "added.txt", side+"\n")
		testutil.Git(t, dir, "add", ".")
		testutil.Git(t, dir, "commit", "-qm", side)
	}
	testutil.Git(t, dir, "switch", "-qc", "incoming")
	change("incoming")
	testutil.Git(t, dir, "switch", "-q", "main")
	change("current")
	command := exec.Command("git", "-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "merge", "incoming")
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	output, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "CONFLICT") {
		t.Fatalf("expected merge conflict: %v, %s", err, output)
	}
	return dir
}

func TestMergePickerOpensPreparedSourcesAndReadsCurrentDraft(t *testing.T) {
	dir := makeMergeFixture(t)
	repo, err := openMergeRepo(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.root.Close()
	entries, err := repo.entries(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, dir, "added.txt", "preexisting manual edit\n"+entries[0].file.disk.text)
	controller := &mergeController{
		ctx: t.Context(), repo: repo, entries: entries,
		height: make(map[paneRole]int), top: make(map[paneRole]int), left: make(map[paneRole]int),
	}
	t.Setenv("PATH", t.TempDir())
	controller.pickerAction(resultPane, "enter")
	if controller.file == nil || !controller.full || !strings.HasPrefix(controller.draft.text, "preexisting manual edit\n") {
		t.Fatalf("picker failed to open prepared file: %s", controller.status)
	}
	for _, role := range []paneRole{incomingPane, currentPane} {
		view := controller.snapshot(role).Merge
		if view.Toolbar[0].Disabled || !strings.Contains(view.Footer, "Full source") {
			t.Fatalf("first frame for %s has no ready controls: %#v", role, view)
		}
	}
}

func TestFullMergeSourcesFollowSelectedConflict(t *testing.T) {
	first := "<<<<<<< HEAD\nold first\n=======\nnew first\n>>>>>>> incoming\n"
	last := "<<<<<<< HEAD\nold last\n=======\nnew last\n>>>>>>> incoming\n"
	middle := strings.Repeat("context\n", 25)
	controller := &mergeController{
		height: map[paneRole]int{incomingPane: 5, currentPane: 5}, top: make(map[paneRole]int), left: make(map[paneRole]int),
	}
	controller.showFile(&mergeFile{
		path: "file.txt", width: 7,
		current:  "head\nold first\n" + middle + "old last\n",
		incoming: "head\nnew first\n" + middle + "new last\n",
		disk:     mergeSnapshot{text: "head\n" + first + middle + last},
	})
	check := func(role paneRole, want string, number int) {
		t.Helper()
		for _, row := range controller.snapshot(role).Merge.Rows {
			if row.Text == want && row.Number == number && row.Kind != "" {
				return
			}
		}
		t.Fatalf("%s did not highlight line %d (%q): %#v", role, number, want, controller.snapshot(role).Merge.Rows)
	}
	check(incomingPane, "new first", 2)
	controller.action(resultPane, paneAction{Key: "key", Stroke: "]"})
	check(incomingPane, "new last", 28)
	check(currentPane, "old last", 28)
	controller.action(resultPane, paneAction{Key: "key", Stroke: "v"})
	check(currentPane, "old last", 1)
}
