package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/LoneWolf38/rift/internal/config"
)

func TestBandEdgesCurveBetweenTheirRows(t *testing.T) {
	edge := bandEdge{from: 3, to: 40}
	if edge.at(0) != 3 || edge.at(1) != 40 {
		t.Fatalf("edge runs from %v to %v", edge.at(0), edge.at(1))
	}
	previous := edge.at(0)
	for i := 1; i <= 100; i++ {
		y := edge.at(float64(i) / 100)
		if y < previous {
			t.Fatalf("edge moved backward at %d: %v after %v", i, y, previous)
		}
		previous = y
	}
	// Flat at both ends, steepest in the middle.
	if start, middle := edge.at(0.05)-edge.at(0), edge.at(0.55)-edge.at(0.5); start >= middle/2 {
		t.Fatalf("edge does not leave its side level: %v at the start, %v in the middle", start, middle)
	}
}

func connectorGrid(height, width int) [][]connectorCell {
	cells := make([][]connectorCell, height)
	for y := range cells {
		cells[y] = make([]connectorCell, width)
	}
	return cells
}

// coverage returns how much of a cell a connector cell fills, in eighths.
func coverage(cell connectorCell) int {
	switch {
	case cell.text == "" || cell.text == " " && cell.bg == "":
		return 0
	case cell.text == " " || cell.text == "█":
		return 8
	case cell.text == "▀" || cell.text == "▐":
		return 4
	case cell.text == "▔" || cell.text == "▕":
		return 1
	}
	for n, block := range lowerBlocks {
		if block == cell.text {
			return map[bool]int{false: n, true: 8 - n}[cell.reverse]
		}
	}
	for n, block := range leftBlocks {
		if block == cell.text {
			return map[bool]int{false: n, true: 8 - n}[cell.reverse]
		}
	}
	return -1
}

func TestSteepBandsSlideAcrossColumns(t *testing.T) {
	// A band 37 rows tall on Before that narrows to one row on After, as in a big rewrite.
	cells := connectorGrid(45, 9)
	shapeBand(cells, screenBlock{beforeTop: 3, beforeEnd: 40, afterTop: 3, afterEnd: 4}, "#223344")
	for y := 5; y < 38; y++ {
		full, partial := 0, 0
		for x, cell := range cells[y] {
			switch n := coverage(cell); {
			case n < 0:
				t.Fatalf("cell %d,%d is %q, not an eighth block", y, x, cell.text)
			case n == 8:
				full++
			case n > 0:
				partial++
			}
		}
		// Each row of the steep edge fills whole cells up to it and then part of one cell,
		// so the edge moves by eighths instead of jumping a column at a time.
		if partial > 1 {
			t.Fatalf("row %d has %d partly filled cells", y, partial)
		}
	}
	// The band's lower edge reaches every column on its way: no column is skipped.
	for x := 0; x < 9; x++ {
		filled := false
		for y := 4; y < 45; y++ {
			filled = filled || coverage(cells[y][x]) > 0
		}
		if !filled {
			t.Fatalf("column %d is empty", x)
		}
	}
}

func TestLevelBandsFillWholeRows(t *testing.T) {
	cells := connectorGrid(6, 9)
	shapeBand(cells, screenBlock{beforeTop: 2, beforeEnd: 3, afterTop: 2, afterEnd: 3}, "#223344")
	for x := range 9 {
		if coverage(cells[2][x]) != 8 || coverage(cells[1][x]) != 0 || coverage(cells[3][x]) != 0 {
			t.Fatalf("column %d of a level one-row band: %+v %+v %+v", x, cells[1][x], cells[2][x], cells[3][x])
		}
	}
}

func TestShallowEdgesSplitCellsTopToBottom(t *testing.T) {
	cells := connectorGrid(6, 9)
	shapeBand(cells, screenBlock{beforeTop: 2, beforeEnd: 4, afterTop: 3, afterEnd: 5}, "#223344")
	for x, cell := range cells[2] {
		if slices.Contains(leftBlocks[1:8], cell.text) {
			t.Fatalf("column %d of a shallow edge uses a side-to-side block %q", x, cell.text)
		}
	}
}

func TestEveryConnectorModeKeepsTheStripWidth(t *testing.T) {
	for _, mode := range []config.ConnectorMode{config.FillConnectors, config.BrailleConnectors, config.BlockConnectors} {
		view, _ := twoFileView(t, "a\nb\nx1\nx2\nx3\nc\nd\n", "a\nb\nc\nD\nNEW1\nNEW2\n")
		view.connectorMode = mode
		layout := view.layout()
		strips := view.connectors(layout, view.height-2)
		drawn := false
		for y, strip := range strips {
			if ansi.StringWidth(strip) != layout.middleWidth {
				t.Fatalf("%s: row %d is %d wide: %q", mode, y, ansi.StringWidth(strip), ansi.Strip(strip))
			}
			drawn = drawn || strings.TrimSpace(ansi.Strip(strip)) != ""
		}
		if !drawn {
			t.Fatalf("%s drew nothing", mode)
		}
		if mode == config.BrailleConnectors && !strings.ContainsFunc(strings.Join(strips, ""), func(r rune) bool { return r > 0x2800 && r <= 0x28ff }) {
			t.Fatal("braille mode drew no braille")
		}
	}
	t.Setenv("RIFT_CONNECTORS", "Braille")
	if connectorModeFromEnv() != config.BrailleConnectors {
		t.Fatal("RIFT_CONNECTORS=Braille was ignored")
	}
	t.Setenv("RIFT_CONNECTORS", "fancy")
	if connectorModeFromEnv() != config.ImageConnectors {
		t.Fatal("an unknown RIFT_CONNECTORS did not fall back to image")
	}
}
