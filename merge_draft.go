package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type mergeSpan struct{ start, end int }

type mergeLine struct {
	start int
	end   int
	next  int
}

type mergeReviewRow struct {
	line     int
	conflict int // One-based index, or zero for ordinary text.
	kind     string
}

func mergeLines(text string) []mergeLine {
	var lines []mergeLine
	start := 0
	for rest := text; ; rest = text[start:] {
		part, _, newline := strings.Cut(rest, "\n")
		end := start + len(part)
		if !newline {
			return append(lines, mergeLine{start, end, end})
		}
		visible := end
		if strings.HasSuffix(part, "\r") {
			visible--
		}
		lines = append(lines, mergeLine{start, visible, end + 1})
		start = end + 1
	}
}

type mergeBlock struct {
	whole     mergeSpan
	current   mergeSpan
	incoming  mergeSpan
	separator int
}

func scanConflicts(text string, width int) ([]mergeBlock, error) {
	var blocks []mergeBlock
	var block mergeBlock
	var section byte
	for i, line := range mergeLines(text) {
		marker := conflictMarker(text[line.start:line.end], width)
		switch marker {
		case '<':
			if section != 0 {
				return nil, fmt.Errorf("nested conflict marker at line %d", i+1)
			}
			block = mergeBlock{whole: mergeSpan{start: line.start}, current: mergeSpan{start: line.next}}
			section = '<'
		case '|':
			if section != '<' {
				return nil, fmt.Errorf("unexpected base marker at line %d", i+1)
			}
			block.current.end = line.start
			section = '|'
		case '=':
			// A separator on its own can be ordinary text, such as a heading underline.
			if section == 0 {
				continue
			}
			if section == '=' {
				return nil, fmt.Errorf("duplicate conflict separator at line %d", i+1)
			}
			if section == '<' {
				block.current.end = line.start
			}
			block.separator = line.start
			block.incoming.start = line.next
			section = '='
		case '>':
			if section != '=' {
				return nil, fmt.Errorf("unexpected closing conflict marker at line %d", i+1)
			}
			block.incoming.end, block.whole.end = line.start, line.next
			blocks = append(blocks, block)
			section = 0
		}
	}
	if section != 0 {
		return nil, errors.New("unclosed conflict marker")
	}
	return blocks, nil
}

func conflictMarker(line string, width int) byte {
	if width <= 0 || len(line) < width {
		return 0
	}
	marker := line[0]
	switch marker {
	case '<', '|', '=', '>':
	default:
		return 0
	}
	for i := 1; i < width; i++ {
		if line[i] != marker {
			return 0
		}
	}
	if len(line) == width || marker != '=' && line[width] == ' ' {
		return marker
	}
	return 0
}

type mergeDraft struct {
	text       string
	width      int
	cursor     int
	lines      []mergeLine
	blocks     []mergeBlock
	selected   int
	problem    error
	separators map[int]bool
	review     []mergeReviewRow
}

func newMergeDraft(text string, width int) *mergeDraft {
	draft := &mergeDraft{text: text, width: width}
	draft.refresh()
	draft.jump(0)
	return draft
}

func (d *mergeDraft) refresh() {
	d.lines = mergeLines(d.text)
	d.blocks, d.problem = scanConflicts(d.text, d.width)
	if d.problem == nil {
		inside := make(map[int]bool, len(d.blocks))
		for _, block := range d.blocks {
			inside[block.separator] = true
		}
		for _, line := range d.lines {
			if d.separators[line.start] && !inside[line.start] && conflictMarker(d.text[line.start:line.end], d.width) == '=' {
				inside[line.start] = true
				d.problem = errors.New("orphaned conflict separator")
			}
		}
		d.separators = inside
	}
	d.selectConflict()
	d.buildReview()
}

func (d *mergeDraft) buildReview() {
	d.review = make([]mergeReviewRow, 0, len(d.lines))
	block := 0
	var section byte
	for i, line := range d.lines {
		row := mergeReviewRow{line: i}
		if d.problem != nil {
			// Keep malformed marker lines addressable so they can be removed in the editor.
			marker := conflictMarker(d.text[line.start:line.end], d.width)
			switch marker {
			case '<', '|', '>':
				row.kind = "marker"
				section = marker
				if marker == '>' {
					section = 0
				}
			case '=':
				if section != 0 || d.separators[line.start] {
					row.kind = "marker"
				}
			}
		} else {
			for block < len(d.blocks) && line.start >= d.blocks[block].whole.end {
				block++
			}
		}
		if d.problem == nil && block < len(d.blocks) {
			conflict := d.blocks[block]
			if line.start >= conflict.whole.start {
				row.conflict = block + 1
				switch {
				case line.start >= conflict.current.start && line.start < conflict.current.end:
					row.kind = "current"
				case line.start >= conflict.incoming.start && line.start < conflict.incoming.end:
					row.kind = "incoming"
				case line.start == conflict.whole.start &&
					conflict.current.start == conflict.current.end && conflict.incoming.start == conflict.incoming.end:
					row.kind = "marker"
				default:
					continue
				}
			}
		}
		d.review = append(d.review, row)
	}
}

func (d *mergeDraft) reviewRow() int {
	line := d.row()
	return max(0, sort.Search(len(d.review), func(i int) bool { return d.review[i].line > line })-1)
}

func (d *mergeDraft) selectConflict() {
	d.selected = sort.Search(len(d.blocks), func(i int) bool { return d.blocks[i].whole.end > d.cursor })
	d.selected = min(d.selected, len(d.blocks)-1)
}

func (d *mergeDraft) active() *mergeBlock {
	if d.selected < 0 {
		return nil
	}
	return &d.blocks[d.selected]
}

func (d *mergeDraft) jump(step int) {
	if d.active() == nil {
		return
	}
	d.selected = min(max(0, d.selected+step), len(d.blocks)-1)
	index := sort.Search(len(d.review), func(i int) bool {
		return d.lines[d.review[i].line].start >= d.blocks[d.selected].whole.start
	})
	d.cursor = d.lines[d.review[index].line].start
}

func (d *mergeDraft) accept(choice, currentSource, incomingSource string) {
	block := d.active()
	if block == nil || d.problem != nil {
		return
	}
	current := d.text[block.current.start:block.current.end]
	incoming := d.text[block.incoming.start:block.incoming.end]
	if block.whole.end == len(d.text) {
		if choice == "1" || choice == "3" && incoming == "" {
			current = restoreMergeEOF(current, currentSource)
		}
		if choice == "2" || choice == "3" {
			incoming = restoreMergeEOF(incoming, incomingSource)
		}
	}
	switch choice {
	case "1":
		d.replace(block.whole, current)
	case "2":
		d.replace(block.whole, incoming)
	case "3":
		d.replace(block.whole, current+incoming)
	}
	if d.active() != nil {
		d.jump(0)
	}
}

// Git inserts a newline before an end marker even when the side had none.
func restoreMergeEOF(text, source string) string {
	if source == "" || strings.HasSuffix(source, "\n") || !strings.HasSuffix(text, "\n") {
		return text
	}
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed != "" && strings.HasSuffix(source, trimmed) {
		return trimmed
	}
	trimmed = strings.TrimSuffix(trimmed, "\r")
	if trimmed != "" && strings.HasSuffix(source, strings.ReplaceAll(trimmed, "\r\n", "\n")) {
		return trimmed
	}
	return text
}

func (d *mergeDraft) row() int {
	return sort.Search(len(d.lines), func(i int) bool { return d.lines[i].start > d.cursor }) - 1
}

func (d *mergeDraft) replace(span mergeSpan, text string) {
	separators := make(map[int]bool, len(d.separators))
	for start := range d.separators {
		switch {
		case start >= span.end:
			separators[start+len(text)-(span.end-span.start)] = true
		case start < span.start:
			separators[start] = true
		}
	}
	d.separators = separators
	d.text = d.text[:span.start] + text + d.text[span.end:]
	d.cursor = span.start + len(text)
	d.refresh()
}

func (d *mergeDraft) previous() int {
	if d.cursor == 0 {
		return 0
	}
	if strings.HasSuffix(d.text[:d.cursor], "\r\n") {
		return d.cursor - 2
	}
	_, size := utf8.DecodeLastRuneInString(d.text[:d.cursor])
	return d.cursor - size
}

func (d *mergeDraft) next() int {
	if d.cursor == len(d.text) {
		return d.cursor
	}
	if strings.HasPrefix(d.text[d.cursor:], "\r\n") {
		return d.cursor + 2
	}
	_, size := utf8.DecodeRuneInString(d.text[d.cursor:])
	return d.cursor + size
}

func (d *mergeDraft) lineBreak() string {
	line := d.lines[d.row()]
	if line.end < line.next {
		return d.text[line.end:line.next]
	}
	for _, line := range d.lines {
		if line.end < line.next {
			return d.text[line.end:line.next]
		}
	}
	return "\n"
}

func (d *mergeDraft) removeMarker() {
	row := d.review[d.reviewRow()]
	if d.problem == nil || row.kind != "marker" {
		return
	}
	separators := make(map[int]bool)
	for _, visible := range d.review {
		line := d.lines[visible.line]
		if visible.kind == "marker" && d.text[line.start] == '=' {
			separators[line.start] = true
		}
	}
	d.separators = separators
	line := d.lines[row.line]
	d.replace(mergeSpan{line.start, line.next}, "")
}

func (d *mergeDraft) edit(stroke, text string) error {
	index := d.reviewRow()
	visible := d.review[index]
	line := d.lines[visible.line]
	hidden := visible.kind == "marker"
	d.cursor = min(line.end, max(line.start, d.cursor))
	if hidden {
		d.cursor = line.start
	}
	before, after := d.previous(), d.next()
	previous, next := before, after
	if hidden || d.cursor == line.start {
		previous = d.cursor
		if index > 0 {
			target := d.review[index-1]
			previous = d.lines[target.line].end
			if target.kind == "marker" {
				previous = d.lines[target.line].start
			}
		}
	}
	if hidden || d.cursor == line.end {
		next = d.cursor
		if index+1 < len(d.review) {
			next = d.lines[d.review[index+1].line].start
		}
	}
	switch stroke {
	case "up", "down":
		target := max(0, index-1)
		if stroke == "down" {
			target = min(len(d.review)-1, index+1)
		}
		if target != index {
			column := utf8.RuneCountInString(d.text[line.start:d.cursor])
			line = d.lines[d.review[target].line]
			d.cursor = line.start
			for column > 0 && d.cursor < line.end && d.review[target].kind != "marker" {
				d.cursor = d.next()
				column--
			}
		}
	case "left":
		d.cursor = previous
	case "right":
		d.cursor = next
	case "home":
		d.cursor = line.start
	case "end":
		if !hidden {
			d.cursor = line.end
		}
	case "backspace":
		if !hidden && previous == before && before < d.cursor {
			d.replace(mergeSpan{previous, d.cursor}, "")
		}
	case "delete":
		if !hidden && next == after && after > d.cursor &&
			(d.cursor < line.end || d.review[index+1].kind != "marker") {
			d.replace(mergeSpan{d.cursor, next}, "")
		}
	case "enter":
		if !hidden {
			d.replace(mergeSpan{d.cursor, d.cursor}, d.lineBreak())
		}
	case "tab":
		if !hidden {
			d.replace(mergeSpan{d.cursor, d.cursor}, "\t")
		}
	default:
		if !hidden && text != "" {
			if !mergeText(text) {
				return errors.New("edit must be UTF-8 text without NUL bytes")
			}
			d.replace(mergeSpan{d.cursor, d.cursor}, text)
		}
	}
	d.selectConflict()
	return nil
}
