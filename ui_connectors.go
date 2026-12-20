package main

import (
	"math"
	"os"
	"strings"

	"charm.land/lipgloss/v2"
)

// connectorMode picks how the bands between the sides are drawn.
type connectorMode string

const (
	// fillConnectors fills each band with its block's tint, shaped to 1/8 of a cell
	// with the eighth blocks every terminal font has, so the color of the changed lines
	// flows through the strip from one side to the other.
	fillConnectors connectorMode = "fill"
	// brailleConnectors outlines each band in braille dots, 2×4 to a cell, on its tint.
	brailleConnectors connectorMode = "braille"
	// blockConnectors fills bands with half blocks, as rift first did.
	blockConnectors connectorMode = "blocks"
	// imageConnectors draws the strip as an image with anti-aliased bands, in terminals
	// with Kitty graphics, and falls back to fillConnectors elsewhere.
	imageConnectors connectorMode = "image"
)

func connectorModeFromEnv() connectorMode {
	switch mode := connectorMode(strings.ToLower(strings.TrimSpace(os.Getenv("RIFT_CONNECTORS")))); mode {
	case fillConnectors, brailleConnectors, blockConnectors, imageConnectors:
		return mode
	}
	if activeConfig.connectors != "" {
		return connectorMode(activeConfig.connectors)
	}
	return imageConnectors
}

// Eighth blocks from the Block Elements range: lowerBlocks[n] fills the bottom n/8 of a
// cell and leftBlocks[n] its left n/8. Reversing a cell's colors turns them into the
// top and right fills that the range lacks.
var (
	lowerBlocks = []string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	leftBlocks  = []string{" ", "▏", "▎", "▍", "▌", "▋", "▊", "▉", "█"}
)

// connectorCell is one cell of the strip between the sides.
type connectorCell struct {
	text    string
	ink     string
	bg      string
	bold    bool
	reverse bool  // draw text in the background color on an ink-colored cell
	dots    uint8 // braille dots set in this cell, for brailleConnectors
}

// smoothstep eases from 0 to 1 with a flat start and end, so a band's edges leave each
// side level and bend in the middle, like the curves in JetBrains' diff window.
func smoothstep(t float64) float64 {
	t = math.Min(1, math.Max(0, t))
	return t * t * (3 - 2*t)
}

// bandEdge is one edge of a band: it runs from row from on Before to row to on After,
// in screen rows measured at row boundaries.
type bandEdge struct{ from, to float64 }

// at returns the edge's row where the strip is a fraction t of the way to After.
func (e bandEdge) at(t float64) float64 { return e.from + (e.to-e.from)*smoothstep(t) }

// connectors draws the strip between the sides, one string per body row. Each change
// block gets a band from its rows on Before to its rows on After, filled with the block's
// tint and outlined by two curves. The cursor's block also gets the copy arrows: > at its
// Before end copies it to After, and < at its After end copies it to Before.
func (v *diffView) connectors(layout viewLayout, height int) []string {
	width := layout.middleWidth
	if height <= 0 {
		return nil
	}
	cells := make([][]connectorCell, height)
	for y := range cells {
		cells[y] = make([]connectorCell, width)
	}
	theme := v.theme()
	blocks := v.visibleBlocks(height)
	switch v.connectorMode {
	case blockConnectors:
		for _, block := range blocks {
			colors, _ := kindColors(theme, v.rows[block.start].kind)
			drawBlockBand(cells, block, colors)
		}
	case brailleConnectors:
		// Fill every band first, so one band's edges are never hidden by another's fill.
		for _, block := range blocks {
			colors, _ := kindColors(theme, v.rows[block.start].kind)
			fillBand(cells, block, colors.tint)
		}
		for _, block := range blocks {
			colors, _ := kindColors(theme, v.rows[block.start].kind)
			drawBrailleEdge(cells, bandEdge{float64(block.beforeTop), float64(block.afterTop)}, colors.ink)
			drawBrailleEdge(cells, bandEdge{float64(block.beforeEnd), float64(block.afterEnd)}, colors.ink)
		}
		for y := range cells {
			for x := range cells[y] {
				if cells[y][x].dots != 0 {
					cells[y][x].text = string(rune(0x2800 + int(cells[y][x].dots)))
				}
			}
		}
	default:
		for _, block := range blocks {
			colors, _ := kindColors(theme, v.rows[block.start].kind)
			shapeBand(cells, block, colors.tint)
		}
	}
	v.drawArrows(cells, blocks)
	return renderConnectorCells(cells)
}

// fillBand gives every cell whose center lies inside a band the block's tint.
func fillBand(cells [][]connectorCell, block screenBlock, tint string) {
	height, width := len(cells), len(cells[0])
	top := bandEdge{float64(block.beforeTop), float64(block.afterTop)}
	bottom := bandEdge{float64(block.beforeEnd), float64(block.afterEnd)}
	for x := 0; x < width; x++ {
		t := (float64(x) + 0.5) / float64(width)
		upper, lower := top.at(t), bottom.at(t)
		for y := max(0, int(math.Floor(upper))); y < height && float64(y) < lower; y++ {
			if center := float64(y) + 0.5; center >= upper && center < lower {
				cells[y][x].bg = tint
			}
		}
	}
}

// shapeBand fills a band with its tint, shaping the cells its edges cross to 1/8 of a
// cell. Where an edge moves less than a row across a column, the cell is split
// top-to-bottom at the edge's height; where it's steeper, the cell is split side-to-side
// where the edge crosses the row's middle, so steep edges slide across a column instead
// of stepping a whole column at a time.
func shapeBand(cells [][]connectorCell, block screenBlock, tint string) {
	height, width := len(cells), len(cells[0])
	top := bandEdge{float64(block.beforeTop), float64(block.afterTop)}
	bottom := bandEdge{float64(block.beforeEnd), float64(block.afterEnd)}
	for x := 0; x < width; x++ {
		left, right := float64(x)/float64(width), float64(x+1)/float64(width)
		center := (left + right) / 2
		topLeft, topRight := top.at(left), top.at(right)
		bottomLeft, bottomRight := bottom.at(left), bottom.at(right)
		first := int(math.Floor(math.Min(topLeft, topRight)))
		last := int(math.Ceil(math.Max(bottomLeft, bottomRight)))
		for y := max(0, first); y < min(height, last); y++ {
			cellTop, cellBottom := float64(y), float64(y+1)
			if math.Max(topLeft, topRight) <= cellTop && math.Min(bottomLeft, bottomRight) >= cellBottom {
				cells[y][x] = connectorCell{text: " ", bg: tint}
				continue
			}
			topCrosses := math.Max(topLeft, topRight) > cellTop && math.Min(topLeft, topRight) < cellBottom
			bottomCrosses := math.Max(bottomLeft, bottomRight) > cellTop && math.Min(bottomLeft, bottomRight) < cellBottom
			var cell connectorCell
			switch {
			case topCrosses && bottomCrosses:
				// The band is thinner than a row here: fill the part between its edges
				// that lies nearest the bottom or top of the cell.
				upper, lower := math.Max(top.at(center), cellTop), math.Min(bottom.at(center), cellBottom)
				if (upper+lower)/2 >= cellTop+0.5 {
					cell = lowerFill(cellBottom-upper, tint)
				} else {
					cell = upperFill(lower-cellTop, tint)
				}
			case topCrosses:
				cell = edgeFill(topLeft, topRight, top.at(center), y, true, tint)
			case bottomCrosses:
				cell = edgeFill(bottomLeft, bottomRight, bottom.at(center), y, false, tint)
			default:
				continue
			}
			if cell.text != "" {
				cells[y][x] = cell
			}
		}
	}
}

// edgeFill shapes a cell that one edge crosses. inside is below the edge for a band's
// top edge and above it for its bottom edge.
func edgeFill(atLeft, atRight, atCenter float64, row int, insideBelow bool, tint string) connectorCell {
	cellTop := float64(row)
	if math.Abs(atRight-atLeft) < 1 {
		edge := math.Min(math.Max(atCenter, cellTop), cellTop+1)
		if insideBelow {
			return lowerFill(cellTop+1-edge, tint)
		}
		return upperFill(edge-cellTop, tint)
	}
	across := (cellTop + 0.5 - atLeft) / (atRight - atLeft) // where the edge meets the row's middle
	across = math.Min(math.Max(across, 0), 1)
	// Left of the crossing is below the edge when the edge falls from left to right.
	if insideBelow == (atRight > atLeft) {
		return leftFill(across, tint)
	}
	return rightFill(1-across, tint)
}

func eighths(fraction float64) int { return min(8, max(0, int(math.Round(fraction*8)))) }

func lowerFill(fraction float64, tint string) connectorCell {
	switch n := eighths(fraction); n {
	case 0:
		return connectorCell{}
	case 8:
		return connectorCell{text: " ", bg: tint}
	default:
		return connectorCell{text: lowerBlocks[n], ink: tint}
	}
}

func upperFill(fraction float64, tint string) connectorCell {
	switch n := eighths(fraction); n {
	case 0:
		return connectorCell{}
	case 8:
		return connectorCell{text: " ", bg: tint}
	case 4:
		return connectorCell{text: "▀", ink: tint}
	case 1:
		return connectorCell{text: "▔", ink: tint}
	default:
		return connectorCell{text: lowerBlocks[8-n], ink: tint, reverse: true}
	}
}

func leftFill(fraction float64, tint string) connectorCell {
	switch n := eighths(fraction); n {
	case 0:
		return connectorCell{}
	case 8:
		return connectorCell{text: " ", bg: tint}
	default:
		return connectorCell{text: leftBlocks[n], ink: tint}
	}
}

func rightFill(fraction float64, tint string) connectorCell {
	switch n := eighths(fraction); n {
	case 0:
		return connectorCell{}
	case 8:
		return connectorCell{text: " ", bg: tint}
	case 4:
		return connectorCell{text: "▐", ink: tint}
	case 1:
		return connectorCell{text: "▕", ink: tint}
	default:
		return connectorCell{text: leftBlocks[8-n], ink: tint, reverse: true}
	}
}

// drawBrailleEdge plots an edge in braille dots: two columns of four dots to a cell.
func drawBrailleEdge(cells [][]connectorCell, edge bandEdge, ink string) {
	height, width := len(cells), len(cells[0])
	bits := [2][4]uint8{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}
	const samples = 24 // per cell, so steep edges stay unbroken
	for i := 0; i < width*samples; i++ {
		t := (float64(i) + 0.5) / float64(width*samples)
		y := edge.at(t) - 0.125 // a boundary between rows sits on the dot just above it
		row, x := int(math.Floor(y)), i/samples
		if row < 0 || row >= height {
			continue
		}
		dot := min(3, max(0, int((y-float64(row))*4)))
		half := min(1, (i%samples)*2/samples)
		cells[row][x].dots |= bits[half][dot]
		cells[row][x].ink = ink
	}
}

// drawBlockBand fills a band with half blocks, sampling each cell at two heights.
func drawBlockBand(cells [][]connectorCell, block screenBlock, colors paneColors) {
	height, width := len(cells), len(cells[0])
	top := bandEdge{float64(block.beforeTop), float64(block.afterTop)}
	bottom := bandEdge{float64(block.beforeEnd), float64(block.afterEnd)}
	for x := 0; x < width; x++ {
		t := (float64(x) + 0.5) / float64(width)
		upperEdge, lowerEdge := top.at(t), bottom.at(t)
		for y := max(0, int(upperEdge)-1); y < height && float64(y) <= lowerEdge; y++ {
			upper := upperEdge <= float64(y)+0.25 && float64(y)+0.25 < lowerEdge
			lower := upperEdge <= float64(y)+0.75 && float64(y)+0.75 < lowerEdge
			cell := &cells[y][x]
			switch {
			case upper && lower:
				*cell = connectorCell{text: " ", bg: colors.tint}
			case upper:
				*cell = connectorCell{text: "▀", ink: colors.tint}
			case lower:
				*cell = connectorCell{text: "▄", ink: colors.tint}
			case lowerEdge-upperEdge < 0.5 && upperEdge >= float64(y) && upperEdge < float64(y)+1:
				mark := "▔"
				if upperEdge-float64(y) >= 0.5 {
					mark = "▁"
				}
				*cell = connectorCell{text: mark, ink: colors.ink}
			}
		}
	}
}

// drawArrows puts the copy arrows at the ends of the cursor's band.
func (v *diffView) drawArrows(cells [][]connectorCell, blocks []screenBlock) {
	toAfterRow, toBeforeRow, ok := v.arrowRows(len(cells))
	if !ok {
		return
	}
	first := v.pos.cursor - (v.rowIndexInHunk() - v.blockStartIndex())
	for _, block := range blocks {
		if block.start != first {
			continue
		}
		colors, _ := kindColors(v.theme(), v.rows[block.start].kind)
		toBefore, toAfter := v.canPut()
		width := len(cells[0])
		if toAfter {
			cells[toAfterRow][0] = connectorCell{text: ">", ink: colors.ink, bg: colors.tint, bold: true}
		}
		if toBefore {
			cells[toBeforeRow][width-1] = connectorCell{text: "<", ink: colors.ink, bg: colors.tint, bold: true}
		}
	}
}

// blockStartIndex returns the row, within its hunk, where the cursor's block starts.
func (v *diffView) blockStartIndex() int {
	_, start, _, _ := v.pos.changeBlock()
	return start
}

func renderConnectorCells(cells [][]connectorCell) []string {
	out := make([]string, len(cells))
	for y, row := range cells {
		var line strings.Builder
		for _, cell := range row {
			text := cell.text
			if text == "" {
				text = " "
			}
			if cell.ink == "" && cell.bg == "" {
				line.WriteString(text)
				continue
			}
			style := lipgloss.NewStyle().Bold(cell.bold).Reverse(cell.reverse)
			if cell.ink != "" {
				style = style.Foreground(lipgloss.Color(cell.ink))
			}
			if cell.bg != "" {
				style = style.Background(lipgloss.Color(cell.bg))
			}
			line.WriteString(style.Render(text))
		}
		out[y] = line.String()
	}
	return out
}
