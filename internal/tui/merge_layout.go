package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/LoneWolf38/rift/internal/gitcli"
)

// The merge editor shows Local, the merged Result and Remote side by side. Local and
// Remote line up with each other through filler rows; Result keeps its own lines, and
// bands join each change in Local and Remote to where it ended up in Result. Every
// position comes from three Git diffs against the merge base: base→Local, base→Remote
// and base→Result, grouped into chunks over the base's lines.

// lineHunk is one hunk of a line diff from text a to text b: a's lines
// [aStart, aStart+aLen) became b's lines [bStart, bStart+bLen).
type lineHunk struct{ aStart, aLen, bStart, bLen int }

// textHunks asks Git for the line differences between two texts.
func textHunks(ctx context.Context, a, b string) ([]lineHunk, error) {
	if a == b {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "rift-merge-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte(a), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "b"), []byte(b), 0o600); err != nil {
		return nil, err
	}
	output, err := gitcli.Output(ctx, dir, true, "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "-U0", "--", "a", "b")
	if err != nil {
		return nil, err
	}
	var hunks []lineHunk
	for _, line := range strings.Split(string(output), "\n") {
		if !strings.HasPrefix(line, "@@ -") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		aStart, aLen := hunkRange(fields[1])
		bStart, bLen := hunkRange(fields[2])
		hunks = append(hunks, lineHunk{aStart, aLen, bStart, bLen})
	}
	return hunks, nil
}

// hunkRange reads "-12,3" or "+7" as a zero-based start and a length. An empty range
// "-12,0" sits after line 12, which is index 12.
func hunkRange(field string) (start, length int) {
	field = field[1:]
	count := "1"
	if i := strings.IndexByte(field, ','); i >= 0 {
		field, count = field[:i], field[i+1:]
	}
	start, _ = strconv.Atoi(field)
	length, _ = strconv.Atoi(count)
	if length > 0 {
		start--
	}
	return start, length
}

// textLines splits text into lines without their line breaks, as Git counts them.
func textLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

type lineSpan struct{ start, end int }

func (s lineSpan) len() int { return s.end - s.start }

// chunkKind is how a chunk shows in Result, and so the color of its bands.
type chunkKind int

const (
	chunkModified chunkKind = iota // Result has other lines than the base: blue
	chunkAdded                     // Result added lines the base lacks: green
	chunkDeleted                   // Result dropped base lines: red
	chunkResolved                  // Local and Remote disagreed and the conflict is resolved: green
	chunkConflict                  // still a conflict in Result: amber, outlined
	chunkRejected                  // a side changed it, but Result kept the base
)

// mergeChunk is one region where Local, Remote or Result differ from the base.
type mergeChunk struct {
	base, local, remote lineSpan
	middle              lineSpan // in Result's display rows
	sides               lineSpan // in the aligned Local/Remote rows
	localChanged        bool
	remoteChanged       bool
	middleChanged       bool
	conflict            int // the unresolved conflict it shows, one-based, or 0
	kind                chunkKind
}

// sideRow is one aligned row of Local and Remote: a line index on each, or -1 for a
// filler where that side has no line.
type sideRow struct {
	local, remote int
	chunk         int // the chunk it belongs to, or -1
	middle        int // the Result row level with it, for scrolling
}

// middleRow is one row of Result as shown.
type middleRow struct {
	text     string
	line     int // the draft line it shows, or -1 for a conflict's base line
	kind     string
	conflict int // one-based conflict number, or 0
	chunk    int // or -1
	baseLine int // the base line it shows inside an unresolved conflict, or -1
}

// mergeLayout is everything the merge editor draws for one draft.
type mergeLayout struct {
	base, local, remote []string
	sides               []sideRow
	middle              []middleRow
	chunks              []mergeChunk
	// per Local and Remote line, the chunk it belongs to, or -1
	localChunk, remoteChunk []int
}

// sideHunks caches the diffs of the base against Local and Remote, which never change
// while a file is open.
type sideHunks struct {
	file          *mergeFile
	local, remote []lineHunk
}

// conflictSentinel stands in for an unresolved conflict when Result is diffed against
// the base, so the conflict is one changed line wherever its markers are.
func conflictSentinel(n int) string { return fmt.Sprintf("\x01rift-conflict-%d\x01", n) }

// buildMergeLayout lays out a draft. editing shows each conflict's alternatives in
// Result, so they can be edited; otherwise a conflict shows the base's lines.
func buildMergeLayout(ctx context.Context, file *mergeFile, draft *mergeDraft, cache *sideHunks, editing bool) (*mergeLayout, error) {
	if cache.file != file {
		local, err := textHunks(ctx, file.base, file.current)
		if err != nil {
			return nil, err
		}
		remote, err := textHunks(ctx, file.base, file.incoming)
		if err != nil {
			return nil, err
		}
		*cache = sideHunks{file: file, local: local, remote: remote}
	}

	// Result as diffed: the draft's lines, with each conflict as one sentinel line.
	type stand struct{ line, conflict int }
	var stands []stand
	var shown []string
	lines := draft.lines
	if n := len(lines); n > 0 && lines[n-1].start == len(draft.text) {
		lines = lines[:n-1]
	}
	blocks := draft.blocks
	if draft.problem != nil {
		blocks = nil
	}
	block := 0
	for i, line := range lines {
		for block < len(blocks) && line.start >= blocks[block].whole.end {
			block++
		}
		if block < len(blocks) && line.start >= blocks[block].whole.start {
			if line.start == blocks[block].whole.start {
				stands = append(stands, stand{-1, block + 1})
				shown = append(shown, conflictSentinel(block+1))
			}
			continue
		}
		stands = append(stands, stand{i, 0})
		shown = append(shown, draft.text[line.start:line.end])
	}
	middleText := strings.Join(shown, "\n")
	if len(shown) > 0 {
		middleText += "\n"
	}
	middleHunks, err := textHunks(ctx, file.base, middleText)
	if err != nil {
		return nil, err
	}

	layout := &mergeLayout{base: textLines(file.base), local: textLines(file.current), remote: textLines(file.incoming)}
	chunks, shownSpans := groupChunks([3][]lineHunk{cache.local, cache.remote, middleHunks})

	// Result's display rows. A conflict expands to the base's lines while reviewing, or
	// to its alternatives while editing.
	chunkOf := make([]int, len(shown))
	for i := range chunkOf {
		chunkOf[i] = -1
	}
	for c, span := range shownSpans {
		for k := span.start; k < span.end && k < len(shown); k++ {
			chunkOf[k] = c
		}
	}
	rowOf := make([]int, len(shown)+1)
	for k, stand := range stands {
		rowOf[k] = len(layout.middle)
		c := chunkOf[k]
		if stand.conflict == 0 {
			line := lines[stand.line]
			layout.middle = append(layout.middle, middleRow{text: draft.text[line.start:line.end], line: stand.line, chunk: c, baseLine: -1})
			continue
		}
		if c >= 0 {
			chunks[c].conflict = stand.conflict
		}
		if editing {
			for _, review := range draft.review {
				if review.conflict == stand.conflict {
					line := lines[min(review.line, len(lines)-1)]
					row := middleRow{line: review.line, kind: review.kind, conflict: stand.conflict, chunk: c, baseLine: -1}
					if review.kind != "marker" {
						row.text = draft.text[line.start:line.end]
					}
					layout.middle = append(layout.middle, row)
				}
			}
			continue
		}
		if c >= 0 && shownSpans[c] == (lineSpan{k, k + 1}) && chunks[c].base.len() > 0 {
			for b := chunks[c].base.start; b < chunks[c].base.end; b++ {
				layout.middle = append(layout.middle, middleRow{text: layout.base[b], line: -1, conflict: stand.conflict, chunk: c, baseLine: b})
			}
			continue
		}
		layout.middle = append(layout.middle, middleRow{line: -1, conflict: stand.conflict, chunk: c, baseLine: -1})
	}
	rowOf[len(shown)] = len(layout.middle)
	for c := range chunks {
		span := shownSpans[c]
		chunks[c].middle = lineSpan{rowOf[min(span.start, len(shown))], rowOf[min(span.end, len(shown))]}
	}

	// Local and Remote, aligned: shared base lines side by side, and each chunk as tall
	// as its taller side.
	local, remote, b := 0, 0, 0
	shift := 0 // Result rows minus base lines, past the last chunk
	common := func(until int) {
		for ; b < until; b++ {
			layout.sides = append(layout.sides, sideRow{local: local, remote: remote, chunk: -1, middle: b + shift})
			local++
			remote++
		}
	}
	for c := range chunks {
		chunk := &chunks[c]
		common(chunk.base.start)
		chunk.local = lineSpan{local, local + chunk.local.len()}
		chunk.remote = lineSpan{remote, remote + chunk.remote.len()}
		rows := max(chunk.local.len(), chunk.remote.len())
		chunk.sides = lineSpan{len(layout.sides), len(layout.sides) + rows}
		for j := range rows {
			row := sideRow{local: -1, remote: -1, chunk: c, middle: chunk.middle.start + min(j, max(0, chunk.middle.len()-1))}
			if j < chunk.local.len() {
				row.local = chunk.local.start + j
			}
			if j < chunk.remote.len() {
				row.remote = chunk.remote.start + j
			}
			layout.sides = append(layout.sides, row)
		}
		local, remote, b = chunk.local.end, chunk.remote.end, chunk.base.end
		shift = chunk.middle.end - chunk.base.end
		chunk.kind = classifyChunk(*chunk, layout)
	}
	common(len(layout.base))
	for local < len(layout.local) || remote < len(layout.remote) {
		// Only reached when a side's text and its diff disagree; keep every line visible.
		row := sideRow{local: -1, remote: -1, chunk: -1, middle: len(layout.middle)}
		if local < len(layout.local) {
			row.local = local
			local++
		}
		if remote < len(layout.remote) {
			row.remote = remote
			remote++
		}
		layout.sides = append(layout.sides, row)
	}
	layout.chunks = chunks
	layout.localChunk, layout.remoteChunk = make([]int, len(layout.local)), make([]int, len(layout.remote))
	for _, row := range layout.sides {
		if row.local >= 0 && row.local < len(layout.local) {
			layout.localChunk[row.local] = row.chunk
		}
		if row.remote >= 0 && row.remote < len(layout.remote) {
			layout.remoteChunk[row.remote] = row.chunk
		}
	}
	return layout, nil
}

// groupChunks merges the hunks of the three diffs, which all start from the base, into
// chunks of overlapping or touching base ranges. It returns each chunk's lines in
// Local and Remote, and in the diffed Result.
func groupChunks(diffs [3][]lineHunk) ([]mergeChunk, []lineSpan) {
	type tagged struct {
		lineHunk
		source int
	}
	var all []tagged
	for source, hunks := range diffs {
		for _, hunk := range hunks {
			all = append(all, tagged{hunk, source})
		}
	}
	// A stable insertion sort by base start keeps this free of extra imports and is
	// quick for the few hunks a merge has.
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].aStart < all[j-1].aStart; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	var chunks []mergeChunk
	var shown []lineSpan
	var delta [3]int
	for i := 0; i < len(all); {
		start, end := all[i].aStart, all[i].aStart+all[i].aLen
		j := i
		var grow [3]int
		var changed [3]bool
		for ; j < len(all) && all[j].aStart <= end; j++ {
			end = max(end, all[j].aStart+all[j].aLen)
			grow[all[j].source] += all[j].bLen - all[j].aLen
			changed[all[j].source] = true
		}
		var spans [3]lineSpan
		for s := range spans {
			spans[s] = lineSpan{start + delta[s], end + delta[s] + grow[s]}
			delta[s] += grow[s]
		}
		chunks = append(chunks, mergeChunk{
			base: lineSpan{start, end}, local: spans[0], remote: spans[1],
			localChanged: changed[0], remoteChanged: changed[1], middleChanged: changed[2],
		})
		shown = append(shown, spans[2])
		i = j
	}
	return chunks, shown
}

func classifyChunk(chunk mergeChunk, layout *mergeLayout) chunkKind {
	switch {
	case chunk.conflict != 0:
		return chunkConflict
	case !chunk.middleChanged:
		return chunkRejected
	case chunk.localChanged && chunk.remoteChanged &&
		strings.Join(layout.local[chunk.local.start:chunk.local.end], "\n") != strings.Join(layout.remote[chunk.remote.start:chunk.remote.end], "\n"):
		return chunkResolved
	case chunk.middle.len() == 0:
		return chunkDeleted
	case chunk.base.len() == 0:
		return chunkAdded
	}
	return chunkModified
}
