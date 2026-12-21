package diff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LoneWolf38/rift/internal/fsutil"
	"github.com/LoneWolf38/rift/internal/gitcli"
)

// Editor copies blocks of changes between the sides of the viewer's diffs.
// Git's index is never written: in a Git review only the working file changes.
type Editor struct {
	dir     string
	options Options
	Local   []string // absolute paths of a local comparison: the base, then one per file
	gitTop  string   // the repository's top level for an unstaged review
	undo    []diffUndo
}

type diffUndo struct {
	path, previous, written string
	file                    int
}

type sideKind uint8

const (
	sideReadOnly sideKind = iota
	sideFile
	sideIndex
)

// diffSide says where one side of a file's diff lives and whether it can be written.
type diffSide struct {
	kind   sideKind
	path   string // an absolute path for sideFile, or the repository path for sideIndex
	reason string // why the side cannot be written
}

// NewEditor works out which sides of a comparison can be written to.
func NewEditor(ctx context.Context, dir string, options Options) (*Editor, error) {
	editor := &Editor{dir: dir, options: options}
	switch {
	case options.NoIndex || options.LocalFiles:
		for _, path := range options.Paths {
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			editor.Local = append(editor.Local, path)
		}
	case editor.unstaged():
		output, err := gitcli.Output(ctx, dir, false, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, err
		}
		editor.gitTop = strings.TrimSpace(string(output))
	}
	return editor, nil
}

func (e *Editor) unstaged() bool {
	o := e.options
	return !o.NoIndex && !o.LocalFiles && !o.Cached && len(o.Revs) == 0
}

// sides returns where Before and After of files[index] live.
func (e *Editor) sides(file File, index int) (before, after diffSide) {
	switch {
	case e.Local != nil:
		if index+1 < len(e.Local) {
			return diffSide{kind: sideFile, path: e.Local[0]}, diffSide{kind: sideFile, path: e.Local[index+1]}
		}
	case e.gitTop != "":
		before = diffSide{kind: sideIndex, path: file.OldPath, reason: "Before is Git's staged version; h only works when comparing local files"}
		if file.Status == "D" || strings.HasPrefix(file.Status, "U") {
			return before, diffSide{reason: "This file can't be edited here"}
		}
		return before, diffSide{kind: sideFile, path: filepath.Join(e.gitTop, filepath.FromSlash(file.NewPath))}
	}
	readOnly := diffSide{reason: "This comparison is read-only; copying works for unstaged changes and local files"}
	return readOnly, readOnly
}

func (e *Editor) CanPut(file File, index int) (left, right bool) {
	before, after := e.sides(file, index)
	return before.kind == sideFile, after.kind == sideFile
}

func (e *Editor) read(ctx context.Context, side diffSide) (string, error) {
	if side.kind == sideIndex {
		output, err := gitcli.Output(ctx, e.gitTop, false, "show", ":"+side.path)
		return string(output), err
	}
	data, err := os.ReadFile(side.path)
	return string(data), err
}

// Put copies the block of changed rows [start, end) of hunk into the other side.
// toAfter copies Before over After; otherwise After is copied over Before.
func (e *Editor) Put(ctx context.Context, file File, index, hunk, start, end int, toAfter bool) (int, error) {
	before, after := e.sides(file, index)
	source, target := before, after
	if !toAfter {
		source, target = after, before
	}
	if target.kind != sideFile {
		return 0, errors.New(target.reason)
	}
	sourceText, err := e.read(ctx, source)
	if err != nil {
		return 0, err
	}
	targetText, err := e.read(ctx, target)
	if err != nil {
		return 0, err
	}
	result, copied, err := spliceBlock(sourceText, targetText, file.Hunks[hunk].Rows, start, end, toAfter)
	if err != nil {
		return 0, err
	}
	if err := writeSide(target.path, targetText, result); err != nil {
		return 0, err
	}
	e.undo = append(e.undo, diffUndo{path: target.path, previous: targetText, written: result, file: index})
	return copied, nil
}

// Revert restores the file the latest copy wrote, if nothing else changed it since.
func (e *Editor) Revert() (int, error) {
	if len(e.undo) == 0 {
		return 0, errors.New("nothing to undo")
	}
	last := e.undo[len(e.undo)-1]
	data, err := os.ReadFile(last.path)
	if err != nil {
		return 0, err
	}
	if string(data) != last.written {
		e.undo = e.undo[:len(e.undo)-1]
		return 0, errors.New("the file changed after the copy, so it was not undone")
	}
	if err := writeSide(last.path, last.written, last.previous); err != nil {
		return 0, err
	}
	e.undo = e.undo[:len(e.undo)-1]
	return last.file, nil
}

// Reload computes a fresh diff for files[index] after one of its sides changed.
func (e *Editor) Reload(ctx context.Context, file File, index int) (File, error) {
	if e.Local != nil {
		fresh := File{OldPath: file.OldPath, NewPath: file.NewPath, Status: "M"}
		err := compareLocalFiles(ctx, e.dir, e.Local[0], e.Local[index+1], &fresh)
		return fresh, err
	}
	options := e.options
	options.Paths = []string{":(top,literal)" + file.NewPath}
	files, err := Load(ctx, e.dir, options)
	if err != nil {
		return file, err
	}
	for _, fresh := range files {
		if fresh.NewPath == file.NewPath {
			return fresh, nil
		}
	}
	return File{OldPath: file.OldPath, NewPath: file.NewPath, Status: file.Status}, nil
}

func writeSide(path, expected, content string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer parent.Close()
	mode := info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	_, err = fsutil.WriteFileAtomic(parent, filepath.Base(path), content, mode, func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(data) != expected {
			return ErrStale
		}
		return nil
	})
	return err
}

// ErrStale means a file changed on disk since its diff was loaded.
var ErrStale = errors.New("file changed on disk; reopen rift to see it")

// spliceBlock returns target with the block's lines replaced by the source's lines.
func spliceBlock(sourceText, targetText string, rows []Row, start, end int, toAfter bool) (string, int, error) {
	pick := func(row Row, source bool) Line {
		if source == toAfter {
			return row.Before
		}
		return row.After
	}
	var sourceLines, targetLines []Line
	for _, row := range rows[start:end] {
		if line := pick(row, true); line.Number != 0 {
			sourceLines = append(sourceLines, line)
		}
		if line := pick(row, false); line.Number != 0 {
			targetLines = append(targetLines, line)
		}
	}

	sourceAll, targetAll := splitLines(sourceText), splitLines(targetText)
	from, to := 0, 0
	if len(targetLines) > 0 {
		from, to = targetLines[0].Number-1, targetLines[len(targetLines)-1].Number
	} else {
		// A pure insertion goes after the nearest target line above the block, or before the one below.
		from = -1
		for i := start - 1; i >= 0 && from < 0; i-- {
			if line := pick(rows[i], false); line.Number != 0 {
				from = line.Number
			}
		}
		for i := end; i < len(rows) && from < 0; i++ {
			if line := pick(rows[i], false); line.Number != 0 {
				from = line.Number - 1
			}
		}
		from, to = max(from, 0), max(from, 0)
	}
	if !matchLines(targetAll, from, targetLines) {
		return "", 0, ErrStale
	}
	var copied []string
	if len(sourceLines) > 0 {
		first := sourceLines[0].Number - 1
		if !matchLines(sourceAll, first, sourceLines) {
			return "", 0, ErrStale
		}
		copied = sourceAll[first : first+len(sourceLines)]
	}

	lineBreak := "\n"
	if len(targetAll) > 0 && strings.HasSuffix(targetAll[0], "\r\n") || len(targetAll) == 0 && len(copied) > 0 && strings.HasSuffix(copied[0], "\r\n") {
		lineBreak = "\r\n"
	}
	atEnd := to == len(targetAll)
	result := append([]string{}, targetAll[:from]...)
	for i, line := range copied {
		text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		// The copied last line keeps a missing final newline only where it ends the file.
		if i == len(copied)-1 && atEnd && !strings.HasSuffix(line, "\n") {
			result = append(result, text)
			continue
		}
		result = append(result, text+lineBreak)
	}
	result = append(result, targetAll[to:]...)
	for i := 0; i < len(result)-1; i++ {
		if !strings.HasSuffix(result[i], "\n") {
			result[i] += lineBreak
		}
	}
	return strings.Join(result, ""), max(len(sourceLines), len(targetLines)), nil
}

// matchLines reports whether lines[from:] starts with want, ignoring line endings.
func matchLines(lines []string, from int, want []Line) bool {
	if from < 0 || from+len(want) > len(lines) {
		return false
	}
	for i, line := range want {
		if lineText(lines[from+i]) != strings.TrimSuffix(line.Text, "\r") {
			return false
		}
	}
	return true
}

func lineText(line string) string {
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
}

// splitLines splits text after each newline, keeping the line endings.
func splitLines(text string) []string {
	var lines []string
	for len(text) > 0 {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			lines = append(lines, text)
			break
		}
		lines = append(lines, text[:i+1])
		text = text[i+1:]
	}
	return lines
}
