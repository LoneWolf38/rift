package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// diffEditor copies blocks of changes between the sides of the viewer's diffs.
// Git's index is never written: in a Git review only the working file changes.
type diffEditor struct {
	dir     string
	options diffOptions
	local   []string // absolute paths of a local comparison: the base, then one per file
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

func newDiffEditor(ctx context.Context, dir string, options diffOptions) (*diffEditor, error) {
	editor := &diffEditor{dir: dir, options: options}
	switch {
	case options.noIndex || options.localFiles:
		for _, path := range options.paths {
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			editor.local = append(editor.local, path)
		}
	case editor.unstaged():
		output, err := gitOutput(ctx, dir, false, "rev-parse", "--show-toplevel")
		if err != nil {
			return nil, err
		}
		editor.gitTop = strings.TrimSpace(string(output))
	}
	return editor, nil
}

func (e *diffEditor) unstaged() bool {
	o := e.options
	return !o.noIndex && !o.localFiles && !o.cached && o.review == "" && len(o.revs) == 0
}

// sides returns where Before and After of files[index] live.
func (e *diffEditor) sides(file diffFile, index int) (before, after diffSide) {
	switch {
	case e.local != nil:
		if index+1 < len(e.local) {
			return diffSide{kind: sideFile, path: e.local[0]}, diffSide{kind: sideFile, path: e.local[index+1]}
		}
	case e.gitTop != "":
		before = diffSide{kind: sideIndex, path: file.OldPath, reason: "Before is Git's staged version; h only works when comparing local files"}
		if file.Status == "D" || strings.HasPrefix(file.Status, "U") {
			return before, diffSide{reason: "This file can't be edited here"}
		}
		return before, diffSide{kind: sideFile, path: filepath.Join(e.gitTop, filepath.FromSlash(file.NewPath))}
	}
	readOnly := diffSide{reason: "This review is read-only; copying works for unstaged changes and local files"}
	return readOnly, readOnly
}

func (e *diffEditor) canPut(file diffFile, index int) (left, right bool) {
	before, after := e.sides(file, index)
	return before.kind == sideFile, after.kind == sideFile
}

func (e *diffEditor) read(ctx context.Context, side diffSide) (string, error) {
	if side.kind == sideIndex {
		output, err := gitOutput(ctx, e.gitTop, false, "show", ":"+side.path)
		return string(output), err
	}
	data, err := os.ReadFile(side.path)
	return string(data), err
}

// put copies the block of changed rows [start, end) of hunk into the other side.
// toAfter copies Before over After; otherwise After is copied over Before.
func (e *diffEditor) put(ctx context.Context, file diffFile, index, hunk, start, end int, toAfter bool) (int, error) {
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

// revert restores the file the latest copy wrote, if nothing else changed it since.
func (e *diffEditor) revert() (int, error) {
	if len(e.undo) == 0 {
		return 0, errors.New("Nothing to undo")
	}
	last := e.undo[len(e.undo)-1]
	data, err := os.ReadFile(last.path)
	if err != nil {
		return 0, err
	}
	if string(data) != last.written {
		e.undo = e.undo[:len(e.undo)-1]
		return 0, errors.New("The file changed after the copy, so it was not undone")
	}
	if err := writeSide(last.path, last.written, last.previous); err != nil {
		return 0, err
	}
	e.undo = e.undo[:len(e.undo)-1]
	return last.file, nil
}

// reload computes a fresh diff for files[index] after one of its sides changed.
func (e *diffEditor) reload(ctx context.Context, file diffFile, index int) (diffFile, error) {
	if e.local != nil {
		fresh := diffFile{OldPath: file.OldPath, NewPath: file.NewPath, Status: "M"}
		err := compareLocalFiles(ctx, e.dir, e.local[0], e.local[index+1], &fresh)
		return fresh, err
	}
	options := e.options
	options.paths = []string{":(top,literal)" + file.NewPath}
	files, err := loadDiff(ctx, e.dir, options)
	if err != nil {
		return file, err
	}
	for _, fresh := range files {
		if fresh.NewPath == file.NewPath {
			return fresh, nil
		}
	}
	return diffFile{OldPath: file.OldPath, NewPath: file.NewPath, Status: file.Status}, nil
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
	_, err = writeFileAtomic(parent, filepath.Base(path), content, mode, func() error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(data) != expected {
			return errStale
		}
		return nil
	})
	return err
}

var errStale = errors.New("File changed on disk; reopen rexdiff to see it")

// spliceBlock returns target with the block's lines replaced by the source's lines.
func spliceBlock(sourceText, targetText string, rows []diffRow, start, end int, toAfter bool) (string, int, error) {
	pick := func(row diffRow, source bool) diffLine {
		if source == toAfter {
			return row.Before
		}
		return row.After
	}
	var sourceLines, targetLines []diffLine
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
		return "", 0, errStale
	}
	var copied []string
	if len(sourceLines) > 0 {
		first := sourceLines[0].Number - 1
		if !matchLines(sourceAll, first, sourceLines) {
			return "", 0, errStale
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
func matchLines(lines []string, from int, want []diffLine) bool {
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
