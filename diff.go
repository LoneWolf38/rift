package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	git "github.com/go-git/go-git/v5"
)

type diffOptions struct {
	review     string
	session    string
	cached     bool
	noIndex    bool
	localFiles bool
	revs       []string
	paths      []string
}

type diffFile struct {
	OldPath         string
	NewPath         string
	Status          string
	Summary         []string
	Hunks           []diffHunk
	TrailingContext int
}

func (f diffFile) path() string {
	if f.Status == "D" {
		return f.OldPath
	}
	return f.NewPath
}

type diffHunk struct {
	Header string
	Rows   []diffRow
}

type diffRow struct {
	Before diffLine
	After  diffLine
}

type diffLine struct {
	Number    int
	Text      string
	Changed   bool
	NoNewline bool
}

func loadDiff(ctx context.Context, dir string, options diffOptions) ([]diffFile, error) {
	if options.noIndex || options.localFiles {
		return loadLocalDiffs(ctx, dir, options.paths, options.localFiles)
	}
	if _, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{DetectDotGit: true, EnableDotGitCommonDir: true}); err != nil {
		return nil, fmt.Errorf("open Git repository: %w", err)
	}

	args := []string{"-c", "core.quotePath=true", "-c", "diff.suppressBlankEmpty=false"}
	command := []string{"diff"}
	var revisions []string
	if options.review != "" {
		args = append(args, "--no-lazy-fetch")
		var err error
		command, revisions, err = reviewDiffEndpoints(ctx, dir, options)
		if err != nil {
			return nil, err
		}
	} else {
		for _, rev := range options.revs {
			tree, err := resolveRevision(ctx, dir, rev, "tree")
			if err != nil {
				return nil, err
			}
			revisions = append(revisions, tree)
		}
	}
	args = append(args, command...)
	args = append(args,
		"--raw", "-z", "--patch", "--no-color", "--no-ext-diff", "--no-textconv",
		"--no-relative", "--no-prefix", "--unified=3", "--find-renames",
		"--submodule=short", "--ignore-submodules=none", "--no-compact-summary",
		"--output-indicator-new=+", "--output-indicator-old=-", "--output-indicator-context= ",
		"--line-prefix=",
	)
	if options.cached {
		args = append(args, "--cached")
	}
	args = append(args, revisions...)
	args = append(args, "--")
	args = append(args, options.paths...)
	output, err := gitOutput(ctx, dir, false, args...)
	if err != nil {
		if options.review == "compare" {
			return nil, fmt.Errorf("compare %q with %q from their merge base: %w", options.revs[0], options.revs[1], err)
		}
		return nil, err
	}
	return parseDiff(output)
}

func reviewDiffEndpoints(ctx context.Context, dir string, options diffOptions) ([]string, []string, error) {
	var commits []string
	for _, rev := range options.revs {
		commit, err := resolveRevision(ctx, dir, rev, "commit", "--no-lazy-fetch")
		if err != nil {
			return nil, nil, err
		}
		commits = append(commits, commit)
	}
	if options.review == "compare" {
		return []string{"diff", "--merge-base"}, commits, nil
	}

	// Read the commit object so a shallow boundary is not mistaken for a root.
	data, err := gitOutput(ctx, dir, false, "--no-lazy-fetch", "cat-file", "commit", commits[0])
	if err != nil {
		return nil, nil, fmt.Errorf("read commit %q: %w", options.revs[0], err)
	}
	headers, _, _ := bytes.Cut(data, []byte("\n\n"))
	for line := range bytes.SplitSeq(headers, []byte{'\n'}) {
		if parent, ok := bytes.CutPrefix(line, []byte("parent ")); ok {
			resolved, err := resolveRevision(ctx, dir, string(parent), "commit", "--no-lazy-fetch")
			if err != nil {
				return nil, nil, fmt.Errorf("first parent of %q is unavailable locally: %w", options.revs[0], err)
			}
			return []string{"diff"}, []string{resolved, commits[0]}, nil
		}
	}
	return []string{"diff-tree", "--root", "--no-commit-id", "-r"}, commits, nil
}

func resolveRevision(ctx context.Context, dir, rev, kind string, gitFlags ...string) (string, error) {
	args := append(gitFlags, "rev-parse", "--verify", "--end-of-options", rev+"^{"+kind+"}")
	object, err := gitOutput(ctx, dir, false, args...)
	if err != nil {
		return "", fmt.Errorf("resolve revision %q: %w", rev, err)
	}
	return strings.TrimSpace(string(object)), nil
}

func loadLocalDiffs(ctx context.Context, dir string, paths []string, includeIdentical bool) ([]diffFile, error) {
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
	files := make([]diffFile, 0, len(paths)-1)
	for i := 1; i < len(paths); i++ {
		file := diffFile{OldPath: paths[0], NewPath: paths[i], Status: "M"}
		if err := compareLocalFiles(ctx, dir, absolute[0], absolute[i], &file); err != nil {
			return nil, fmt.Errorf("compare %q with %q: %w", file.OldPath, file.NewPath, err)
		}
		if file.Status != "=" || includeIdentical {
			files = append(files, file)
		}
	}
	return files, nil
}

func compareLocalFiles(ctx context.Context, dir, base, target string, file *diffFile) error {
	output, err := gitOutput(ctx, dir, true,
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
func (file *diffFile) foldContext() {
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
	var hunks []diffHunk
	previousEnd := 0
	for _, span := range visible {
		var header string
		if span.start > previousEnd {
			header = unchangedLines(span.start - previousEnd)
		}
		hunks = append(hunks, diffHunk{Header: header, Rows: rows[span.start:span.end]})
		previousEnd = span.end
	}
	file.Hunks, file.TrailingContext = hunks, len(rows)-previousEnd
}

func unchangedLines(count int) string {
	if count == 1 {
		return "⋯ 1 unchanged line"
	}
	return fmt.Sprintf("⋯ %d unchanged lines", count)
}

func gitOutput(ctx context.Context, dir string, allowDifference bool, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"--no-pager"}, args...)...)
	command.Dir = dir
	command.Env = append(os.Environ(), "LC_ALL=C")
	output, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if allowDifference && exit.ExitCode() == 1 && len(output) != 0 && len(exit.Stderr) == 0 {
				return output, nil
			}
			if len(exit.Stderr) != 0 {
				return nil, errors.New(strings.TrimSpace(string(exit.Stderr)))
			}
		}
		return nil, fmt.Errorf("run git: %w", err)
	}
	return output, nil
}

func parseDiff(output []byte) ([]diffFile, error) {
	var files []diffFile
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
		file := diffFile{OldPath: string(path), NewPath: string(path), Status: status}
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
		ignored[patchHeader(diffFile{OldPath: path, NewPath: path})] = true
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
			return nil, fmt.Errorf("parse diff for %q: %w", file.path(), err)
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

func patchHeader(file diffFile) string {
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

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

func parsePatch(file *diffFile, patch string) error {
	var hunk *diffHunk
	var before, after []diffLine
	var oldNumber, newNumber int
	var previous byte
	showModes := len(file.Summary) == 0
	flush := func() {
		for i := 0; i < max(len(before), len(after)); i++ {
			var row diffRow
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
			numbers := hunkHeader.FindStringSubmatch(line)
			if numbers == nil {
				return fmt.Errorf("invalid hunk header %q", line)
			}
			oldNumber, _ = strconv.Atoi(numbers[1])
			newNumber, _ = strconv.Atoi(numbers[2])
			file.Hunks = append(file.Hunks, diffHunk{Header: line})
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
			before = append(before, diffLine{Number: oldNumber, Text: line[1:], Changed: true})
			oldNumber++
		case '+':
			after = append(after, diffLine{Number: newNumber, Text: line[1:], Changed: true})
			newNumber++
		case ' ':
			flush()
			hunk.Rows = append(hunk.Rows, diffRow{
				Before: diffLine{Number: oldNumber, Text: line[1:]},
				After:  diffLine{Number: newNumber, Text: line[1:]},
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
