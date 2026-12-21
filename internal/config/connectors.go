package config

// ConnectorMode picks how the bands between the sides are drawn.
type ConnectorMode string

const (
	// FillConnectors fills each band with its block's tint, shaped to 1/8 of a cell
	// with the eighth blocks every terminal font has, so the color of the changed lines
	// flows through the strip from one side to the other.
	FillConnectors ConnectorMode = "fill"
	// BrailleConnectors outlines each band in braille dots, 2×4 to a cell, on its tint.
	BrailleConnectors ConnectorMode = "braille"
	// BlockConnectors fills bands with half blocks, as rift first did.
	BlockConnectors ConnectorMode = "blocks"
	// ImageConnectors draws the strip as an image with anti-aliased bands, in terminals
	// with Kitty graphics, and falls back to FillConnectors elsewhere.
	ImageConnectors ConnectorMode = "image"
)
