package main

import "github.com/charmbracelet/x/ansi"

const mergeBodyStart = 2

func mergeBodyHeight(role paneRole, height int) int {
	reserved := 3
	if role == resultPane {
		reserved++
	}
	return max(0, height-reserved)
}

func mergeControlRows(role paneRole, height int) (toolbar, actions, status int) {
	toolbar, actions, status = -1, -1, -1
	if role == resultPane && height >= 2 {
		actions = height - 1
	}
	if height >= 2 && actions != 1 {
		toolbar = 1
	}
	if role == resultPane && height >= 4 {
		status = height - 2
	} else if role != resultPane && height >= 3 {
		status = height - 1
	}
	return toolbar, actions, status
}

func (m *paneModel) mergeClick(x, y int) paneAction {
	view := m.merge
	if view == nil || x < 0 || x >= m.width || y < 0 || y >= m.height {
		return paneAction{}
	}
	if key := m.buttonAt(x, y); key != "" {
		return paneAction{Key: "pointer", Stroke: key, Revision: view.Revision}
	}

	geometry := m.mergeGeometry()
	index := y - mergeBodyStart
	if index < 0 || index >= len(geometry.rows) {
		return paneAction{}
	}
	row := geometry.rows[index]
	if row.Click == "" {
		return paneAction{}
	}
	target := row.Target
	if row.Click == "place-cursor" {
		column := max(0, x-geometry.gutter+geometry.left)
		target += mergeByteAtColumn(row.Text, column)
	}
	return paneAction{Key: "pointer", Stroke: row.Click, Step: target, Revision: view.Revision}
}

func mergeByteAtColumn(text string, column int) int {
	offset, x := 0, 0
	for offset < len(text) && x < column {
		cluster, _ := ansi.FirstGraphemeCluster(text[offset:], ansi.GraphemeWidth)
		width := ansi.StringWidth(visibleText(cluster, true))
		if x+width > column {
			break
		}
		x += width
		offset += len(cluster)
	}
	return offset
}
