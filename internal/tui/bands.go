package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/LoneWolf38/rift/internal/config"
)

// Terminals that speak the Kitty graphics protocol, Rex among them, can show the
// connector strip as a real image: bands with smooth, anti-aliased curves instead of
// shapes built from characters. rift sends the image as a virtual placement and fills
// the strip's cells with Kitty's Unicode placeholders, which Bubble Tea treats as
// ordinary text, so the image scrolls and redraws with the rest of the screen.

const (
	bandImageID = 0x524946 // "RIF": the diff viewer's strip, also its placeholders' color
	bandQueryID = 0x524947 // the support query, answered with OK by Kitty terminals
	// the merge editor's strips, between Local and Result and between Result and Remote
	mergeLeftImageID  = 0x524948
	mergeRightImageID = 0x524949
)

// bandImage tracks whether the terminal can show images and what it was last sent.
type bandImage struct {
	supported bool
	cellW     int // the terminal's cell size in pixels, once it reports it
	cellH     int
	sent      map[int]uint64 // per image, a hash of the last one sent, to skip resending it
}

// probeImages asks the terminal whether it supports Kitty graphics and how big its
// cells are. Terminals without Kitty graphics ignore the query.
func probeImages() tea.Cmd {
	query := fmt.Sprintf("\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", bandQueryID)
	return tea.Raw(query + "\x1b[16t")
}

// handleImageMsg takes the replies to probeImages. It reports whether msg was one.
func (b *bandImage) handleImageMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case uv.KittyGraphicsEvent:
		if msg.Options.ID == bandQueryID {
			b.supported = strings.HasPrefix(string(msg.Payload), "OK")
			b.sent = nil
		}
		return true
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			b.cellW, b.cellH, b.sent = msg.Width, msg.Height, nil
		}
		return true
	}
	return false
}

// useImage reports whether the strip is drawn as an image right now.
func (v *diffView) useImage() bool {
	return v.bands.supported && v.connectorMode == config.ImageConnectors
}

// placeholderStrip fills the strip with Kitty placeholders: each cell names its row
// and column in the image with diacritics, and the image by its foreground color.
func placeholderStrip(id, width, height int) []string {
	color := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	rows := make([]string, height)
	for y := range rows {
		var line strings.Builder
		line.WriteString(color)
		for x := 0; x < width; x++ {
			line.WriteRune(kitty.Placeholder)
			line.WriteRune(kitty.Diacritic(y))
			line.WriteRune(kitty.Diacritic(x))
		}
		line.WriteString("\x1b[39m")
		rows[y] = line.String()
	}
	return rows
}

// imageBand is one band to draw, in cell units, with its colors.
type imageBand struct {
	block     screenBlock
	tint, ink color.NRGBA
	// the rows of the copy arrows: > at the strip's left, < at its right; -1 for none
	toAfterRow, toBeforeRow int
	outline                 bool // edge the band with a thin line in ink
}

// bandsCmd returns a command that sends the strip's image when it changed since the
// last one sent, or nil.
func (v *diffView) bandsCmd() tea.Cmd {
	if !v.useImage() || v.width <= 0 || v.height <= 2 {
		return nil
	}
	height := v.height - 2
	return v.bands.send(bandImageID, v.imageBands(height), v.layout().middleWidth, height)
}

// send returns a command that sends one strip's image when it changed since the last
// one sent with that id, or nil.
func (b *bandImage) send(id int, bands []imageBand, cols, rows int) tea.Cmd {
	if !b.supported || cols <= 0 || rows <= 0 {
		return nil
	}
	cellW, cellH := b.cellW, b.cellH
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 10, 20
	}
	scale := 1
	if cellH < 24 {
		scale = 2 // draw at twice the cell size so edges stay sharp on dense screens
	}
	key := bandsKey(bands, cols, rows, cellW, cellH)
	if b.sent == nil {
		b.sent = make(map[int]uint64)
	}
	if key == b.sent[id] {
		return nil
	}
	b.sent[id] = key
	img := renderBands(bands, cols, rows, cellW*scale, cellH*scale)
	return tea.Raw(transmitImage(id, img, cols, rows))
}

func (v *diffView) imageBands(height int) []imageBand {
	theme := v.theme()
	toBefore, toAfter := v.canPut()
	toAfterRow, toBeforeRow, arrows := v.arrowRows(height)
	first := -1
	if arrows {
		first = v.pos.cursor - (v.rowIndexInHunk() - v.blockStartIndex())
	}
	var bands []imageBand
	for _, block := range v.visibleBlocks(height) {
		colors, _ := kindColors(theme, v.rows[block.start].kind)
		band := imageBand{block: block, tint: hexColor(colors.tint), ink: hexColor(colors.ink), toAfterRow: -1, toBeforeRow: -1}
		if block.start == first {
			if toAfter {
				band.toAfterRow = toAfterRow
			}
			if toBefore {
				band.toBeforeRow = toBeforeRow
			}
		}
		bands = append(bands, band)
	}
	return bands
}

func hexColor(hex string) color.NRGBA {
	c := mustHex(hex)
	r, g, b := c.RGB255()
	return color.NRGBA{r, g, b, 0xff}
}

func bandsKey(bands []imageBand, width, height, cellW, cellH int) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, width, height, cellW, cellH)
	for _, band := range bands {
		fmt.Fprint(h, band)
	}
	return h.Sum64() | 1 // never 0, which means nothing sent
}

// renderBands draws the strip: each band filled between two S-curves, anti-aliased,
// on a transparent background. cellW and cellH are the pixel size of one cell.
func renderBands(bands []imageBand, cols, rows, cellW, cellH int) *image.NRGBA {
	width, height := cols*cellW, rows*cellH
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	const samples = 4 // subcolumns per pixel column
	for _, band := range bands {
		top := bandEdge{float64(band.block.beforeTop) * float64(cellH), float64(band.block.afterTop) * float64(cellH)}
		bottom := bandEdge{float64(band.block.beforeEnd) * float64(cellH), float64(band.block.afterEnd) * float64(cellH)}
		for px := 0; px < width; px++ {
			var upper, lower [samples]float64
			low, high := math.Inf(1), math.Inf(-1)
			for s := range samples {
				t := (float64(px) + (float64(s)+0.5)/samples) / float64(width)
				upper[s], lower[s] = top.at(t), bottom.at(t)
				// A band with no lines on one side still shows as a thin wedge, at least
				// a pixel tall where it would otherwise vanish.
				if lower[s]-upper[s] < 1 {
					middle := (upper[s] + lower[s]) / 2
					upper[s], lower[s] = middle-0.5, middle+0.5
				}
				low, high = math.Min(low, upper[s]), math.Max(high, lower[s])
			}
			for py := max(0, int(low)); py < min(height, int(math.Ceil(high))); py++ {
				coverage := 0.0
				for s := range samples {
					coverage += math.Max(0, math.Min(float64(py+1), lower[s])-math.Max(float64(py), upper[s]))
				}
				blend(img, px, py, band.tint, coverage/samples)
			}
		}
		if band.outline {
			strokeEdge(img, top, band.ink, float64(cellH)/16)
			strokeEdge(img, bottom, band.ink, float64(cellH)/16)
		}
		if band.toAfterRow >= 0 {
			drawArrow(img, 0, band.toAfterRow, cellW, cellH, rows, true, band.ink)
		}
		if band.toBeforeRow >= 0 {
			drawArrow(img, cols-1, band.toBeforeRow, cellW, cellH, rows, false, band.ink)
		}
	}
	return img
}

// strokeEdge draws an edge as a line about thickness pixels wide, anti-aliased by its
// distance from each pixel.
func strokeEdge(img *image.NRGBA, edge bandEdge, ink color.NRGBA, thickness float64) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	half := math.Max(0.75, thickness/2)
	for px := 0; px < width; px++ {
		t := (float64(px) + 0.5) / float64(width)
		y := edge.at(t)
		slope := (edge.at(t+0.5/float64(width)) - edge.at(t-0.5/float64(width)))
		reach := half * math.Sqrt(1+slope*slope)
		for py := max(0, int(y-reach-1)); py < min(height, int(y+reach+2)); py++ {
			distance := math.Abs(float64(py)+0.5-y) / math.Sqrt(1+slope*slope)
			blend(img, px, py, ink, math.Min(1, math.Max(0, half+0.5-distance)))
		}
	}
}

// drawArrow draws a small chevron, > or <, in the cell at column col of a row.
func drawArrow(img *image.NRGBA, col, row, cellW, cellH, rows int, right bool, ink color.NRGBA) {
	row = min(max(row, 0), rows-1)
	x0, y0 := float64(col*cellW), float64(row*cellH)
	w, h := float64(cellW), float64(cellH)
	thickness := math.Max(1.2, w/6)
	for py := int(y0); py < int(y0+h); py++ {
		for px := int(x0); px < int(x0+w); px++ {
			// Distance from the chevron's two strokes, meeting at the cell's middle.
			u := (float64(px) + 0.5 - x0) / w
			v := (float64(py) + 0.5 - y0) / h
			if !right {
				u = 1 - u
			}
			tip := 0.72
			var d float64
			if v < 0.5 {
				d = distanceToSegment(u*w, v*h, 0.28*w, 0.25*h, tip*w, 0.5*h)
			} else {
				d = distanceToSegment(u*w, v*h, tip*w, 0.5*h, 0.28*w, 0.75*h)
			}
			blend(img, px, py, ink, math.Min(1, math.Max(0, thickness/2+0.5-d)))
		}
	}
}

func distanceToSegment(x, y, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	t := math.Max(0, math.Min(1, ((x-x1)*dx+(y-y1)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-(x1+t*dx), y-(y1+t*dy))
}

// blend paints c over the pixel at x, y with the given coverage, 0 to 1.
func blend(img *image.NRGBA, x, y int, c color.NRGBA, coverage float64) {
	if coverage <= 0 {
		return
	}
	coverage = math.Min(1, coverage)
	i := img.PixOffset(x, y)
	dst := img.Pix[i : i+4 : i+4]
	srcA := coverage * float64(c.A) / 255
	dstA := float64(dst[3]) / 255
	outA := srcA + dstA*(1-srcA)
	if outA == 0 {
		return
	}
	mix := func(s, d uint8) uint8 {
		return uint8(math.Round((float64(s)*srcA + float64(d)*dstA*(1-srcA)) / outA))
	}
	dst[0], dst[1], dst[2], dst[3] = mix(c.R, dst[0]), mix(c.G, dst[1]), mix(c.B, dst[2]), uint8(math.Round(outA*255))
}

// transmitImage encodes img as PNG and returns the Kitty commands that store it as the
// strip's image, shown through placeholders over cols × rows cells.
func transmitImage(id int, img *image.NRGBA, cols, rows int) string {
	var data bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	_ = encoder.Encode(&data, img)
	payload := base64.StdEncoding.EncodeToString(data.Bytes())
	var out strings.Builder
	const chunk = 4096
	for i := 0; i < len(payload); i += chunk {
		end := min(i+chunk, len(payload))
		more := 0
		if end < len(payload) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&out, "\x1b_Ga=T,f=100,i=%d,q=2,U=1,c=%d,r=%d,m=%d;%s\x1b\\", id, cols, rows, more, payload[i:end])
		} else {
			fmt.Fprintf(&out, "\x1b_Gm=%d;%s\x1b\\", more, payload[i:end])
		}
	}
	return out.String()
}

// deleteBandImages removes strips' images from the terminal, when rift exits.
func deleteBandImages(ids ...int) {
	for _, id := range ids {
		fmt.Fprintf(os.Stdout, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
}
