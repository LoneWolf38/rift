// Package diff loads Git diffs and local file comparisons by running git, parses them
// into aligned rows, and copies change blocks from one side to the other.
package diff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	git "github.com/go-git/go-git/v5"

	"github.com/LoneWolf38/rift/internal/gitcli"
)

// Options says what to compare: unstaged changes by default, staged changes with
// Cached, two revisions with Revs, or local files with LocalFiles or NoIndex. Paths are
// the files to compare, or Git path filters.
type Options struct {
	Cached     bool
	NoIndex    bool
	LocalFiles bool
	Revs       []string
	Paths      []string
}

// File is one file's diff, with its context folded between hunks.
type File struct {
	OldPath         string
	NewPath         string
	Status          string
	Summary         []string
	Hunks           []Hunk
	TrailingContext int
}

// Path is the file's path in the repository: the old one for a deletion.
func (f File) Path() string {
	if f.Status == "D" {
		return f.OldPath
	}
	return f.NewPath
}

// Hunk is a run of rows, with the label shown above it.
type Hunk struct {
	Header string
	Rows   []Row
}

// Row pairs a line of the old side with the line beside it on the new side.
type Row struct {
	Before Line
	After  Line
}

// Line is one side of a row. A zero Number means the side has no line there.
type Line struct {
	Number    int
	Text      string
	Changed   bool
	NoNewline bool
}

// Load runs git diff in dir as options say and parses the result.
func Load(ctx context.Context, dir string, options Options) ([]File, error) {
	if options.NoIndex || options.LocalFiles {
		return LoadLocal(ctx, dir, options.Paths, options.LocalFiles)
	}
	if _, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true}); err != nil {
		return nil, fmt.Errorf("open Git repository: %w", err)
	}

	args := []string{"-c", "core.quotePath=true", "-c", "diff.suppressBlankEmpty=false"}
	command := []string{"diff"}
	var revisions []string
	for _, rev := range options.Revs {
		tree, err := resolveRevision(ctx, dir, rev, "tree")
		if err != nil {
			return nil, err
		}
		revisions = append(revisions, tree)
	}
	args = append(args, command...)
	args = append(args,
		"--raw", "-z", "--patch", "--no-color", "--no-ext-diff", "--no-textconv",
		"--no-relative", "--no-prefix", "--unified=3", "--find-renames",
		"--submodule=short", "--ignore-submodules=none", "--no-compact-summary",
		"--output-indicator-new=+", "--output-indicator-old=-", "--output-indicator-context= ",
		"--line-prefix=",
	)
	if options.Cached {
		args = append(args, "--cached")
	}
	args = append(args, revisions...)
	args = append(args, "--")
	args = append(args, options.Paths...)
	output, err := gitcli.Output(ctx, dir, false, args...)
	if err != nil {
		return nil, err
	}
	return parseDiff(output)
}

func resolveRevision(ctx context.Context, dir, rev, kind string, gitFlags ...string) (string, error) {
	args := append(gitFlags, "rev-parse", "--verify", "--end-of-options", rev+"^{"+kind+"}")
	object, err := gitcli.Output(ctx, dir, false, args...)
	if err != nil {
		return "", fmt.Errorf("resolve revision %q: %w", rev, err)
	}
	return strings.TrimSpace(string(object)), nil
}

// LoadLocal compares paths[0] with each later path. includeIdentical keeps files with
// no differences in the result.
func LoadLocal(ctx context.Context, dir string, paths []string, includeIdentical bool) ([]File, error) {
	if len(paths) < 2 {
		return nil, errors.New("expected at least two file paths")
	}
	absolute := make([]string, len(paths))
	for i, path := range paths {
		if path == "" {
			return nil, errors.New("expected a non-empty file path")
		}
		absolute[i] = path
		if !filepath.IsAbs(path) {
			absolute[i] = dir + string(filepath.Separator) + path
		}
		info, err := os.Lstat(absolute[i])
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%q is not a regular file", path)
		}
	}
	files := make([]File, 0, len(paths)-1)
	for i := 1; i < len(paths); i++ {
		file := File{OldPath: paths[0], NewPath: paths[i], Status: "M"}
		if err := compareLocalFiles(ctx, dir, absolute[0], absolute[i], &file); err != nil {
			return nil, fmt.Errorf("compare %q with %q: %w", file.OldPath, file.NewPath, err)
		}
		if file.Status != "=" || includeIdentical {
			files = append(files, file)
		}
	}
	return files, nil
}

func compareLocalFiles(ctx context.Context, dir, base, target string, file *File) error {
	output, err := gitcli.Output(ctx, dir, true,
		"-c", "diff.suppressBlankEmpty=false", "diff", "--no-index", "--patch", "--no-color",
		"--no-ext-diff", "--no-textconv", "--no-renames", "--line-prefix=",
		"--output-indicator-new=+", "--output-indicator-old=-", "--output-indicator-context= ",
		"--unified=2147483647", "--", base, target)
	if err != nil {
		return err
	}
	if len(output) == 0 {
		file.Status = "="
		file.Summary = []string{"Files are identical"}
		return nil
	}
	if err := parsePatch(file, string(output)); err != nil {
		return err
	}
	file.foldContext()
	return nil
}

// Keep three context lines around each run of edits. Git supplies the full
// comparison so gaps at the start and end can be counted as well.
func (file *File) foldContext() {
	if len(file.Hunks) != 1 {
		return
	}
	rows := file.Hunks[0].Rows
	type interval struct{ start, end int }
	var visible []interval
	for i, row := range rows {
		if !row.Before.Changed && !row.After.Changed {
			continue
		}
		start, end := max(0, i-3), min(len(rows), i+4)
		if last := len(visible) - 1; last >= 0 && visible[last].end >= start {
			visible[last].end = end
		} else {
			visible = append(visible, interval{start, end})
		}
	}
	var hunks []Hunk
	previousEnd := 0
	for _, span := range visible {
		var header string
		if span.start > previousEnd {
			header = UnchangedLines(span.start - previousEnd)
		}
		hunks = append(hunks, Hunk{Header: header, Rows: rows[span.start:span.end]})
		previousEnd = span.end
	}
	file.Hunks, file.TrailingContext = hunks, len(rows)-previousEnd
}

// UnchangedLines labels a fold of count unchanged lines.
func UnchangedLines(count int) string {
	if count == 1 {
		return "⋯ 1 unchanged line"
	}
	return fmt.Sprintf("⋯ %d unchanged lines", count)
}

func parseDiff(output []byte) ([]File, error) {
	var files []File
	unmerged := make(map[string]bool)
	for len(output) > 0 && output[0] == ':' {
		record, tail, ok := bytes.Cut(output, []byte{0})
		fields := bytes.Fields(record)
		combined := bytes.HasPrefix(record, []byte("::"))
		if !ok || (!combined && len(fields) != 5) {
			return nil, errors.New("invalid Git diff record")
		}
		path, tail, ok := bytes.Cut(tail, []byte{0})
		if !ok || len(path) == 0 {
			return nil, errors.New("missing Git diff path")
		}
		status := "U"
		if !combined {
			status = string(fields[4])
		}
		file := File{OldPath: string(path), NewPath: string(path), Status: status}
		switch file.Status[0] {
		case 'R', 'C':
			path, tail, ok = bytes.Cut(tail, []byte{0})
			if !ok || len(path) == 0 {
				return nil, errors.New("missing Git diff destination")
			}
			file.NewPath = string(path)
		case 'U':
			unmerged[file.NewPath] = true
			file.Summary = []string{"Unmerged file"}
		}
		if file.Status[0] != 'U' && !unmerged[file.NewPath] {
			if string(fields[0][1:]) != string(fields[1]) && file.Status != "A" && file.Status != "D" {
				file.Summary = append(file.Summary, fmt.Sprintf("Mode %s → %s", fields[0][1:], fields[1]))
			}
			if file.OldPath != file.NewPath {
				file.Summary = append(file.Summary, file.OldPath+" → "+file.NewPath)
			}
		}
		if file.Status[0] == 'U' || !unmerged[file.NewPath] {
			files = append(files, file)
		}
		output = tail
	}

	output = bytes.TrimPrefix(output, []byte{0})
	patches := make(map[string][]int, len(files))
	for index, file := range files {
		if !unmerged[file.NewPath] {
			header := patchHeader(file)
			patches[header] = append(patches[header], index)
		}
	}
	ignored := make(map[string]bool, len(unmerged))
	for path := range unmerged {
		ignored[patchHeader(File{OldPath: path, NewPath: path})] = true
	}

	for len(output) != 0 {
		header, section, _ := bytes.Cut(output, []byte{'\n'})
		end := nextPatch(section)
		output, section = section[end:], section[:end]
		key := string(header)
		if ignored[key] || strings.HasPrefix(key, "diff --cc ") || strings.HasPrefix(key, "diff --combined ") ||
			strings.HasPrefix(key, "* Unmerged path ") {
			continue
		}
		indices := patches[key]
		if len(indices) == 0 {
			return nil, fmt.Errorf("unexpected Git patch header %q", header)
		}
		file := &files[indices[0]]
		// A file type change can produce separate deletion and addition sections.
		if len(indices) > 1 {
			patches[key] = indices[1:]
		}
		if err := parsePatch(file, string(section)); err != nil {
			return nil, fmt.Errorf("parse diff for %q: %w", file.Path(), err)
		}
	}
	return files, nil
}

func nextPatch(patch []byte) int {
	offset := 0
	for len(patch) != 0 {
		line, rest, _ := bytes.Cut(patch, []byte{'\n'})
		if bytes.HasPrefix(line, []byte("diff --")) || bytes.HasPrefix(line, []byte("* Unmerged path ")) {
			return offset
		}
		offset += len(patch) - len(rest)
		patch = rest
	}
	return offset
}

func patchHeader(file File) string {
	return "diff --git " + quoteGitPath(file.OldPath) + " " + quoteGitPath(file.NewPath)
}

// Git quotes the filename as bytes so even names with invalid UTF-8 round-trip.
func quoteGitPath(path string) string {
	var quoted strings.Builder
	for i := 0; i < len(path); i++ {
		b := path[i]
		switch b {
		case '\\', '"':
			quoted.WriteByte('\\')
			quoted.WriteByte(b)
		case '\a', '\b', '\t', '\n', '\v', '\f', '\r':
			quoted.WriteByte('\\')
			quoted.WriteByte("abtnvfr"[b-'\a'])
		default:
			if b < ' ' || b >= 127 {
				fmt.Fprintf(&quoted, "\\%03o", b)
			} else {
				quoted.WriteByte(b)
			}
		}
	}
	if quoted.String() == path {
		return path
	}
	return "\"" + quoted.String() + "\""
}

// HunkHeader matches a hunk's @@ line and captures where each side starts.
var HunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parsePatch(file *File, patch string) error {
	var hunk *Hunk
	var before, after []Line
	var oldNumber, newNumber int
	var previous byte
	showModes := len(file.Summary) == 0
	flush := func() {
		for i := 0; i < max(len(before), len(after)); i++ {
			var row Row
			if i < len(before) {
				row.Before = before[i]
			}
			if i < len(after) {
				row.After = after[i]
			}
			hunk.Rows = append(hunk.Rows, row)
		}
		before, after = before[:0], after[:0]
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if strings.HasPrefix(line, "@@ ") {
			flush()
			numbers := HunkHeader.FindStringSubmatch(line)
			if numbers == nil {
				return fmt.Errorf("invalid hunk header %q", line)
			}
			oldNumber, _ = strconv.Atoi(numbers[1])
			newNumber, _ = strconv.Atoi(numbers[2])
			file.Hunks = append(file.Hunks, Hunk{Header: line})
			hunk = &file.Hunks[len(file.Hunks)-1]
			previous = 0
			continue
		}
		if hunk == nil {
			if strings.HasPrefix(line, "Binary files ") {
				file.Summary = append(file.Summary, "Binary files differ")
			}
			if showModes && (strings.HasPrefix(line, "old mode ") || strings.HasPrefix(line, "new mode ")) {
				file.Summary = append(file.Summary, line)
			}
			continue
		}
		if line == "" {
			continue
		}
		switch line[0] {
		case '-':
			before = append(before, Line{Number: oldNumber, Text: line[1:], Changed: true})
			oldNumber++
		case '+':
			after = append(after, Line{Number: newNumber, Text: line[1:], Changed: true})
			newNumber++
		case ' ':
			flush()
			hunk.Rows = append(hunk.Rows, Row{
				Before: Line{Number: oldNumber, Text: line[1:]},
				After:  Line{Number: newNumber, Text: line[1:]},
			})
			oldNumber++
			newNumber++
		case '\\':
			switch previous {
			case '-':
				before[len(before)-1].NoNewline = true
			case '+':
				after[len(after)-1].NoNewline = true
			case ' ':
				row := &hunk.Rows[len(hunk.Rows)-1]
				row.Before.NoNewline, row.After.NoNewline = true, true
			}
			continue
		default:
			return fmt.Errorf("invalid hunk line %q", line)
		}
		previous = line[0]
	}
	flush()
	return nil
}
