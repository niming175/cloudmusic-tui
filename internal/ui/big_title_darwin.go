//go:build darwin

package ui

import (
	"github.com/go-musicfox/go-musicfox/internal/macdriver/cocoa"
	"github.com/mattn/go-runewidth"
)

const fixedBigTitleFontSize = 20.0

func renderBigTitleMaskLines(title string, maxWidth, _ int) ([]string, bool) {
	if title == "" || maxWidth < 24 {
		return nil, false
	}

	if lines := tryRenderBigTitleAtSize(title, fixedBigTitleFontSize, maxWidth); len(lines) > 0 {
		return lines, true
	}

	// Title wider than maxWidth: keep the same fixed font size and binary-search
	// rune prefix + "..." so glyph size stays uniform across all songs.
	runes := []rune(title)
	if len(runes) <= 2 {
		return nil, false
	}
	lo, hi := 1, len(runes)-1
	var best []string
	for lo <= hi {
		mid := (lo + hi) / 2
		candidate := string(runes[:mid]) + "..."
		if lines := tryRenderBigTitleAtSize(candidate, fixedBigTitleFontSize, maxWidth); len(lines) > 0 {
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

func tryRenderBigTitleAtSize(text string, fontSize float64, maxWidth int) []string {
	pixels, w, h := cocoa.RenderTextMask(text, fontSize)
	if len(pixels) == 0 {
		return nil
	}
	lines := bitmapToBrailleLines(pixels, w, h, brailleMaskThreshold)
	if len(lines) == 0 {
		return nil
	}
	for _, line := range lines {
		if runewidth.StringWidth(line) > maxWidth {
			return nil
		}
	}
	return lines
}
