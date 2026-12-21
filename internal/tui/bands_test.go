package tui

import (
	"image/color"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/LoneWolf38/rift/internal/config"
)

var testTint = color.NRGBA{40, 80, 160, 255}

func TestBandImageFillsBetweenItsEdges(t *testing.T) {
	// A level band over rows 2–3 of a 9 × 6 strip, at 8 × 16 pixels a cell.
	band := imageBand{block: screenBlock{beforeTop: 2, beforeEnd: 4, afterTop: 2, afterEnd: 4}, tint: testTint, toAfterRow: -1, toBeforeRow: -1}
	img := renderBands([]imageBand{band}, 9, 6, 8, 16)
	if got := img.Bounds().Size(); got.X != 72 || got.Y != 96 {
		t.Fatalf("image size = %v", got)
	}
	if got := img.NRGBAAt(36, 48); got != testTint {
		t.Fatalf("inside the band = %v", got)
	}
	for _, y := range []int{10, 80} {
		if got := img.NRGBAAt(36, y); got.A != 0 {
			t.Fatalf("outside the band at y=%d = %v, want transparent", y, got)
		}
	}
}

func TestBandImageEdgesAreAntiAliased(t *testing.T) {
	// The band's top edge falls from row 0 to row 4 across the strip, so pixels along it
	// are partly covered.
	band := imageBand{block: screenBlock{beforeTop: 0, beforeEnd: 6, afterTop: 4, afterEnd: 6}, tint: testTint, toAfterRow: -1, toBeforeRow: -1}
	img := renderBands([]imageBand{band}, 9, 6, 8, 16)
	partial := 0
	for y := 0; y < 96; y++ {
		for x := 0; x < 72; x++ {
			if a := img.NRGBAAt(x, y).A; a > 0 && a < 255 {
				partial++
			}
		}
	}
	if partial < 50 {
		t.Fatalf("only %d partly covered pixels along a sloped edge", partial)
	}
}

func TestEmptySideBandsStayVisible(t *testing.T) {
	// After has no lines in the block: the band narrows to nothing at the right, but a
	// thin line still reaches the edge.
	band := imageBand{block: screenBlock{beforeTop: 1, beforeEnd: 3, afterTop: 4, afterEnd: 4}, tint: testTint, toAfterRow: -1, toBeforeRow: -1}
	img := renderBands([]imageBand{band}, 9, 6, 8, 16)
	found := false
	for y := 0; y < 96; y++ {
		found = found || img.NRGBAAt(71, y).A > 0
	}
	if !found {
		t.Fatal("the band vanishes before the right edge")
	}
}

func TestPlaceholdersNameEachCell(t *testing.T) {
	rows := placeholderStrip(bandImageID, 3, 2)
	if len(rows) != 2 || ansi.StringWidth(rows[1]) != 3 {
		t.Fatalf("strip = %q", rows)
	}
	want := string([]rune{kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(2)})
	if !strings.Contains(rows[1], want) || !strings.Contains(rows[1], "38;2;82;73;70") {
		t.Fatalf("row 1 = %q", rows[1])
	}
}

func TestImagesTurnOnOnlyWhenTheTerminalSaysOK(t *testing.T) {
	view, _ := twoFileView(t, "a\nb\n", "a\nc\n")
	view.connectorMode = config.ImageConnectors
	if view.useImage() || view.bandsCmd() != nil {
		t.Fatal("images are on before the terminal answered")
	}
	ok := uv.KittyGraphicsEvent{Payload: []byte("OK")}
	ok.Options.ID = bandQueryID
	view.Update(ok)
	if !view.useImage() {
		t.Fatal("an OK reply did not turn images on")
	}
	view.Update(uv.CellSizeEvent{Width: 8, Height: 16})
	if view.bands.cellW != 8 || view.bandsCmd() == nil && view.bands.sent[bandImageID] == 0 {
		t.Fatalf("cell size not taken: %+v", view.bands)
	}
	if view.bandsCmd() != nil {
		t.Fatal("an unchanged strip was sent again")
	}
	if !strings.Contains(view.View().Content, string(kitty.Placeholder)) {
		t.Fatal("the strip is not drawn with placeholders")
	}

	failed := uv.KittyGraphicsEvent{Payload: []byte("ENOTSUPPORTED")}
	failed.Options.ID = bandQueryID
	view.Update(failed)
	if view.useImage() || strings.Contains(view.View().Content, string(kitty.Placeholder)) {
		t.Fatal("an error reply left images on")
	}
}
