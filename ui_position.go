package main

// diffPosition tracks the selected file, the scroll position, and the cursor row.
type diffPosition struct {
	selected   int
	top        int
	cursor     int
	height     int
	rowCount   int
	hunkStarts []int
	file       diffFile
}

func (position *diffPosition) selectFile(files []diffFile, index int) {
	position.selected = min(max(0, index), len(files)-1)
	position.top, position.cursor = 0, 0
	file := files[position.selected]
	position.file = file
	position.rowCount = len(file.Summary)
	position.hunkStarts = position.hunkStarts[:0]
	for _, hunk := range file.Hunks {
		position.hunkStarts = append(position.hunkStarts, position.rowCount)
		position.rowCount += len(hunk.Rows)
		if hunk.Header != "" {
			position.rowCount++
		}
	}
	if file.TrailingContext > 0 {
		position.rowCount++
	}
	position.rowCount = max(1, position.rowCount)
	position.cursor = position.firstChange(0)
	position.follow()
}

// scroll moves the view and keeps the cursor on screen.
func (position *diffPosition) scroll(delta int) {
	position.top = min(position.rowCount-1, max(0, position.top+delta))
	if position.height > 0 {
		position.cursor = min(max(position.cursor, position.top), position.top+position.height-1, position.rowCount-1)
	}
}

// moveCursor moves the cursor and scrolls just enough to keep it on screen.
func (position *diffPosition) moveCursor(delta int) {
	position.cursor = min(position.rowCount-1, max(0, position.cursor+delta))
	position.follow()
}

func (position *diffPosition) follow() {
	if position.cursor < position.top {
		position.top = position.cursor
	}
	if position.height > 0 && position.cursor >= position.top+position.height {
		position.top = position.cursor - position.height + 1
	}
}

// firstChange returns the first changed row at or after row, or row when there is none.
// Every hunk holds a change, so from a hunk's first row this finds that hunk's first change.
func (position *diffPosition) firstChange(row int) int {
	for candidate := row; candidate < position.rowCount; candidate++ {
		if hunk, index, ok := position.rowAt(candidate); ok {
			line := position.file.Hunks[hunk].Rows[index]
			if line.Before.Changed || line.After.Changed {
				return candidate
			}
		}
	}
	return row
}

// rowAt maps a displayed row to its hunk and row within the hunk.
func (position *diffPosition) rowAt(row int) (hunk, index int, ok bool) {
	for i, start := range position.hunkStarts {
		first := start
		if position.file.Hunks[i].Header != "" {
			first++
		}
		if row >= first && row < first+len(position.file.Hunks[i].Rows) {
			return i, row - first, true
		}
	}
	return 0, 0, false
}

// changeBlock returns the run of changed rows around the cursor.
func (position *diffPosition) changeBlock() (hunk, start, end int, ok bool) {
	hunk, index, ok := position.rowAt(position.cursor)
	if !ok {
		return 0, 0, 0, false
	}
	rows := position.file.Hunks[hunk].Rows
	changed := func(i int) bool { return rows[i].Before.Changed || rows[i].After.Changed }
	if !changed(index) {
		return 0, 0, 0, false
	}
	start, end = index, index+1
	for start > 0 && changed(start-1) {
		start--
	}
	for end < len(rows) && changed(end) {
		end++
	}
	return hunk, start, end, true
}
