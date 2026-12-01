//go:build darwin

package ui

import (
	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/mattn/go-runewidth"
)

func renderBigTitleMaskLines(title string, maxWidth, maxRows int) ([]string, bool) {
	if title == "" || maxWidth < 24 || maxRows < 3 {
		return nil, false
	}

	for _, fontSize := range []float64{28, 24, 20, 16, 12} {
		if lines := tryRenderBigTitleAtSize(title, fontSize, maxWidth, maxRows); len(lines) > 0 {
			return lines, true
		}
	}

	// Title still wider than maxWidth at 12px: binary-search rune prefix + "..."
	// so every visible glyph remains intact.
	runes := []rune(title)
	if len(runes) <= 2 {
		return nil, false
	}
	lo, hi := 1, len(runes)-1
	var best []string
	for lo <= hi {
		mid := (lo + hi) / 2
		candidate := string(runes[:mid]) + "..."
		if lines := tryRenderBigTitleAtSize(candidate, 20, maxWidth, maxRows); len(lines) > 0 {
			best = lines
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if len(best) > 0 {
		return best, true
	}
	return nil, false
}

func tryRenderBigTitleAtSize(text string, fontSize float64, maxWidth, maxRows int) []string {
	pixels, w, h := cocoa.RenderTextMask(text, fontSize)
	if len(pixels) == 0 {
		return nil
	}
	lines := bitmapToBrailleLines(pixels, w, h, brailleMaskThreshold)
	if len(lines) == 0 || len(lines) > maxRows {
		return nil
	}
	for _, line := range lines {
		if runewidth.StringWidth(line) > maxWidth {
			return nil
		}
	}
	return lines
}
