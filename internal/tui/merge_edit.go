package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type mergeEditMode string

const (
	mergeReviewMode mergeEditMode = ""
	mergeNormalMode mergeEditMode = "NORMAL"
	mergeInsertMode mergeEditMode = "INSERT"
)

func (m *mergeController) setEditMode(mode mergeEditMode) {
	m.editMode = mode
	m.editPrefix = ""
	m.insertEdit = false
	if mode == mergeNormalMode {
		m.draft.normalCursor()
	}
}

func (m *mergeController) handleEditKey(action paneAction) bool {
	key := action.Stroke
	switch key {
	case "ctrl+s", "ctrl+c":
		return false
	case "esc":
		if m.editMode == mergeInsertMode {
			line := m.draft.lines[m.draft.row()]
			if m.draft.cursor > line.start {
				m.draft.cursor = m.draft.previous()
			}
			m.setEditMode(mergeNormalMode)
			m.followCursor()
		} else {
			m.setEditMode(mergeReviewMode)
			m.followConflict()
		}
		m.status = ""
		return true
	}

	before := *m.draft
	if m.editMode == mergeInsertMode {
		if err := m.draft.edit(key, action.Text); err != nil {
			m.status = sentence(err)
			return true
		}
	} else {
		prefix := m.editPrefix
		m.editPrefix = ""
		switch key {
		case "i", "a", "I", "A", "o", "O":
			m.draft.startInsert(key)
			m.setEditMode(mergeInsertMode)
		case "h", "left":
			line := m.draft.lines[m.draft.row()]
			if m.draft.cursor > line.start {
				m.draft.cursor = m.draft.previous()
			}
		case "l", "right":
			line := m.draft.lines[m.draft.row()]
			if m.draft.cursor < line.end {
				m.draft.cursor = m.draft.next()
			}
		case "j", "down":
			_ = m.draft.edit("down", "")
		case "k", "up":
			_ = m.draft.edit("up", "")
		case "0", "home":
			_ = m.draft.edit("home", "")
		case "^":
			m.draft.firstNonBlank()
		case "$", "end":
			_ = m.draft.edit("end", "")
		case "w", "b", "e":
			m.draft.moveWord(key)
		case "g":
			if prefix == "g" {
				m.draft.cursor = m.draft.lines[m.draft.review[0].line].start
			} else {
				m.editPrefix = "g"
			}
		case "G":
			m.draft.cursor = m.draft.lines[m.draft.review[len(m.draft.review)-1].line].start
		case "d":
			if prefix == "d" {
				m.draft.deleteLine()
			} else {
				m.editPrefix = "d"
			}
		case "x", "delete":
			if m.draft.cursor < m.draft.lines[m.draft.row()].end {
				_ = m.draft.edit("delete", "")
			}
		case "D":
			row := m.draft.review[m.draft.reviewRow()]
			line := m.draft.lines[row.line]
			if row.kind == "marker" {
				m.draft.removeMarker()
			} else if m.draft.cursor < line.end {
				m.draft.replace(mergeSpan{m.draft.cursor, line.end}, "")
			}
		case "u":
			if m.editUndo != nil {
				m.draft, m.editUndo = m.editUndo, nil
			}
		case "[", "]", "1", "2", "3", "f", "q", "v":
			return false
		}
	}
	if before.text != m.draft.text {
		m.undo = nil
		if key != "u" || m.editMode == mergeInsertMode {
			if !m.insertEdit {
				m.editUndo = &before
			}
			m.insertEdit = m.editMode == mergeInsertMode
		}
	}
	if m.editMode == mergeNormalMode {
		m.draft.normalCursor()
	}
	m.draft.selectConflict()
	if before.text != m.draft.text || before.selected != m.draft.selected {
		m.followSources()
	}
	m.followCursor()
	m.status = ""
	return true
}

func (d *mergeDraft) normalCursor() {
	row := d.review[d.reviewRow()]
	line := d.lines[row.line]
	d.cursor = min(line.end, max(line.start, d.cursor))
	if row.kind == "marker" {
		d.cursor = line.start
	} else if d.cursor == line.end && line.end > line.start {
		d.cursor = d.previous()
	}
}

func (d *mergeDraft) startInsert(key string) {
	row := d.review[d.reviewRow()]
	line := d.lines[row.line]
	if row.kind == "marker" {
		return
	}
	switch key {
	case "a":
		if d.cursor < line.end {
			d.cursor = d.next()
		}
	case "I":
		d.firstNonBlank()
	case "A":
		d.cursor = line.end
	case "o":
		d.cursor = line.end
		_ = d.edit("enter", "")
	case "O":
		d.cursor = line.start
		_ = d.edit("enter", "")
		d.cursor = line.start
	}
}

func (d *mergeDraft) firstNonBlank() {
	row := d.review[d.reviewRow()]
	line := d.lines[row.line]
	d.cursor = line.start
	if row.kind != "marker" {
		text := d.text[line.start:line.end]
		d.cursor += len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	}
}

func (d *mergeDraft) deleteLine() {
	row := d.review[d.reviewRow()]
	line := d.lines[row.line]
	if row.kind != "marker" && line.start < line.next {
		d.replace(mergeSpan{line.start, line.next}, "")
	}
}

func (d *mergeDraft) wordClass() int {
	row := d.review[d.reviewRow()]
	line := d.lines[row.line]
	if row.kind == "marker" || d.cursor >= line.end {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(d.text[d.cursor:line.end])
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_':
		return 1
	default:
		return 2
	}
}

func (d *mergeDraft) moveWord(key string) {
	direction := "right"
	if key == "b" {
		direction = "left"
	}
	step := func() bool {
		before := d.cursor
		_ = d.edit(direction, "")
		return before != d.cursor
	}
	if key == "w" {
		class := d.wordClass()
		for class != 0 && d.wordClass() == class && step() {
		}
	}
	if key != "w" {
		step()
	}
	for d.wordClass() == 0 && step() {
	}
	if key == "w" || d.wordClass() == 0 {
		return
	}
	class := d.wordClass()
	for {
		before := d.cursor
		if !step() || d.wordClass() != class {
			d.cursor = before
			return
		}
	}
}
