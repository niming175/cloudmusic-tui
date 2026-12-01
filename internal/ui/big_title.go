package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/mattn/go-runewidth"
)

const brailleMaskThreshold byte = 76

// bitmapToBrailleLines trims blank margins from a top-to-bottom 8-bit grayscale
// mask and packs 2x4 pixel blocks into Unicode Braille strings.
func bitmapToBrailleLines(pixels []byte, width, height int, threshold byte) []string {
	if width <= 0 || height <= 0 || len(pixels) < width*height {
		return nil
	}

	minX, maxX := width, -1
	minY, maxY := height, -1
	for y := range height {
		rowOff := y * width
		for x := range width {
			if pixels[rowOff+x] >= threshold {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return nil
	}

	trimW := maxX - minX + 1
	trimH := maxY - minY + 1
	rows := (trimH + 3) / 4
	cols := (trimW + 1) / 2

	lines := make([]string, rows)
	for br := range rows {
		var b strings.Builder
		b.Grow(cols * 3)
		for bc := range cols {
			var bits byte
			for dy := range 4 {
				py := minY + br*4 + dy
				if py > maxY {
					break
				}
				rowOff := py * width
				for dx := range 2 {
					px := minX + bc*2 + dx
					if px <= maxX && pixels[rowOff+px] >= threshold {
						bits |= brailleDotBits[dx][dy]
					}
				}
			}
			b.WriteRune(brailleCell(bits))
		}
		lines[br] = strings.TrimRight(b.String(), string(rune(0x2800)))
	}
	return lines
}

func (p *NowPlayingPage) renderTitleLines(title string, maxWidth, maxRows int, titleStyle lipgloss.Style) []string {
	if maxWidth <= 0 {
		return nil
	}
	styleKey := style.StyleGeneration()
	cacheKey := fmt.Sprintf("%s|%d|%d|%d", title, maxWidth, maxRows, styleKey)
	if p.bigTitleKey == cacheKey && len(p.bigTitleStyled) > 0 {
		return p.bigTitleStyled
	}

	rawLines, ok := renderBigTitleMaskLines(title, maxWidth, maxRows)
	if !ok || len(rawLines) == 0 {
		fallback := []string{titleStyle.Render(runewidth.Truncate(title, maxWidth, "..."))}
		p.bigTitleKey = cacheKey
		p.bigTitleStyled = fallback
		return fallback
	}

	styled := make([]string, len(rawLines))
	for i, line := range rawLines {
		styled[i] = titleStyle.Render(line)
	}
	p.bigTitleKey = cacheKey
	p.bigTitleStyled = styled
	return styled
}
