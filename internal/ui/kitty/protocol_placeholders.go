package kitty

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	xansi "github.com/charmbracelet/x/ansi"
)

// PlaceholderRune is the Unicode Private Use Area codepoint reserved by the
// Kitty graphics protocol for grid-resident Unicode placeholders.
const PlaceholderRune = '\U0010EEEE'

// diacritics is Kitty's official 297-entry row/column diacritic table from
// rowcolumn-diacritics.txt (identical to ratatui-image).
var diacritics = [297]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1,
	0x05A8, 0x05A9, 0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611,
	0x0612, 0x0613, 0x0614, 0x0615, 0x0616, 0x0617, 0x0657, 0x0658,
	0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6, 0x06D7, 0x06D8,
	0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733,
	0x0735, 0x0736, 0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743,
	0x0745, 0x0747, 0x0749, 0x074A, 0x07EB, 0x07EC, 0x07ED, 0x07EE,
	0x07EF, 0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817, 0x0818, 0x0819,
	0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
	0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C,
	0x082D, 0x0951, 0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86, 0x0F87,
	0x135D, 0x135E, 0x135F, 0x17DD, 0x193A, 0x1A17, 0x1A75, 0x1A76,
	0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C, 0x1B6B, 0x1B6D,
	0x1B6E, 0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1,
	0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0, 0x1DC1, 0x1DC3, 0x1DC4,
	0x1DC5, 0x1DC6, 0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1,
	0x1DD2, 0x1DD3, 0x1DD4, 0x1DD5, 0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9,
	0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD, 0x1DDE, 0x1DDF, 0x1DE0, 0x1DE1,
	0x1DE2, 0x1DE3, 0x1DE4, 0x1DE5, 0x1DE6, 0x1DFE, 0x20D0, 0x20D1,
	0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC, 0x20E1, 0x20E7,
	0x20E9, 0x20F0, 0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1, 0x2DE2,
	0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6, 0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA,
	0x2DEB, 0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0, 0x2DF1, 0x2DF2,
	0x2DF3, 0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA,
	0x2DFB, 0x2DFC, 0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D,
	0xA6F0, 0xA6F1, 0xA8E0, 0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4, 0xA8E5,
	0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9, 0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED,
	0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0, 0xAAB2, 0xAAB3, 0xAAB7,
	0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21, 0xFE22, 0xFE23,
	0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38, 0x1D185, 0x1D186, 0x1D187,
	0x1D188, 0x1D189, 0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242, 0x1D243,
	0x1D244,
}

func diacritic(idx int) rune {
	if idx >= 0 && idx < len(diacritics) {
		return diacritics[idx]
	}
	return diacritics[0]
}

// TransmitVirtual encodes img as PNG and emits a Kitty virtual placement
// (a=T,U=1) sequence for use with Unicode placeholders. When isTmux is true,
// each 4096-byte base64 chunk is wrapped in its own DCS tmux passthrough packet,
// matching ratatui-image and staying well under tmux's input-buffer-size limit.
func TransmitVirtual(img image.Image, cols, rows int, imageID uint32, isTmux bool) (string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("failed to encode image to PNG: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	chunks := splitIntoChunks(encoded, maxChunkSize)
	if len(chunks) == 0 {
		chunks = []string{""}
	}

	var start, esc, end string
	if isTmux {
		start, esc, end = "\x1bPtmux;", "\x1b\x1b", "\x1b\\"
	} else {
		start, esc, end = "", "\x1b", ""
	}

	var out strings.Builder
	for i, chunk := range chunks {
		more := 0
		if i+1 < len(chunks) {
			more = 1
		}
		out.WriteString(start)
		out.WriteString(esc)
		out.WriteString("_Gq=2,")
		if i == 0 {
			fmt.Fprintf(&out, "i=%d,a=T,U=1,f=100,t=d,", imageID)
			if cols > 0 {
				fmt.Fprintf(&out, "c=%d,", cols)
			}
			if rows > 0 {
				fmt.Fprintf(&out, "r=%d,", rows)
			}
		}
		fmt.Fprintf(&out, "m=%d;%s%s\\%s", more, chunk, esc, end)
	}
	return out.String(), nil
}

// RenderKittyPlaceholders builds rows lines of Kitty Unicode placeholder cells
// encoding imageID in the 24-bit foreground color and row/col/id-extra diacritics.
func RenderKittyPlaceholders(imageID uint32, cols, rows int) []string {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	maxDim := len(diacritics)
	if cols > maxDim {
		cols = maxDim
	}
	if rows > maxDim {
		rows = maxDim
	}

	idExtra := int((imageID >> 24) & 0xff)
	idR := byte((imageID >> 16) & 0xff)
	idG := byte((imageID >> 8) & 0xff)
	idB := byte(imageID & 0xff)
	fgSeq := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", idR, idG, idB)

	lines := make([]string, rows)
	var rowBuf strings.Builder
	for y := range rows {
		rowBuf.Reset()
		rowBuf.WriteString(fgSeq)
		rowDia := diacritic(y)
		for x := range cols {
			rowBuf.WriteRune(PlaceholderRune)
			rowBuf.WriteRune(rowDia)
			rowBuf.WriteRune(diacritic(x))
			if idExtra > 0 || x == 0 {
				rowBuf.WriteRune(diacritic(idExtra))
			}
		}
		rowBuf.WriteString("\x1b[39m")
		lines[y] = rowBuf.String()
	}
	return lines
}

// RenderHalfblocks renders img into cols x rows terminal lines using Unicode
// half-block characters ('▀'/'▄') with 24-bit foreground/background colors.
// If appBg is non-nil, transparent pixels and row ends restore appBg.
func RenderHalfblocks(img image.Image, cols, rows int, appBg color.Color) []string {
	if img == nil || cols <= 0 || rows <= 0 {
		return nil
	}

	pixelH := rows * 2
	dst := image.NewRGBA(image.Rect(0, 0, cols, pixelH))
	bilinearScale(dst, img)

	var bgSGR string
	if appBg != nil {
		if r, g, b, a := appBg.RGBA(); a != 0 {
			bgSGR = fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
		}
	}

	lines := make([]string, rows)
	var rowBuf strings.Builder
	for y := range rows {
		rowBuf.Reset()
		for x := range cols {
			top := dst.RGBAAt(x, 2*y)
			bot := dst.RGBAAt(x, 2*y+1)
			topOpaque := top.A >= 128
			botOpaque := bot.A >= 128

			switch {
			case topOpaque && botOpaque:
				fmt.Fprintf(&rowBuf, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀",
					top.R, top.G, top.B, bot.R, bot.G, bot.B)
			case topOpaque && !botOpaque:
				if bgSGR != "" {
					rowBuf.WriteString(bgSGR)
				} else {
					rowBuf.WriteString("\x1b[49m")
				}
				fmt.Fprintf(&rowBuf, "\x1b[38;2;%d;%d;%dm▀", top.R, top.G, top.B)
			case !topOpaque && botOpaque:
				if bgSGR != "" {
					rowBuf.WriteString(bgSGR)
				} else {
					rowBuf.WriteString("\x1b[49m")
				}
				fmt.Fprintf(&rowBuf, "\x1b[38;2;%d;%d;%dm▄", bot.R, bot.G, bot.B)
			default:
				if bgSGR != "" {
					rowBuf.WriteString(bgSGR)
				} else {
					rowBuf.WriteString("\x1b[49m")
				}
				rowBuf.WriteByte(' ')
			}
		}
		rowBuf.WriteString("\x1b[39;49m")
		if bgSGR != "" {
			rowBuf.WriteString(bgSGR)
		}
		lines[y] = rowBuf.String()
	}
	return lines
}

// EncodeIterm2 encodes img as an OSC 1337 inline image escape sequence,
// wrapped in tmux DCS passthrough when isTmux is true.
func EncodeIterm2(img image.Image, cols, rows int, isTmux bool) (string, error) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return "", fmt.Errorf("failed to encode image to PNG: %w", err)
	}
	raw := pngBuf.Bytes()
	encoded := base64.StdEncoding.EncodeToString(raw)

	var start, esc, end string
	if isTmux {
		start, esc, end = "\x1bPtmux;", "\x1b\x1b", "\x1b\\"
	} else {
		start, esc, end = "", "\x1b", ""
	}

	var out strings.Builder
	out.WriteString(start)
	fmt.Fprintf(&out, "%s]1337;File=inline=1;size=%d;width=%d;height=%d;doNotMoveCursor=1:%s\x07%s",
		esc, len(raw), cols, rows, encoded, end)
	return out.String(), nil
}

// EncodeSixel encodes img into a 6x6x6 quantized Sixel DCS sequence,
// wrapped in tmux DCS passthrough when isTmux is true.
func EncodeSixel(img image.Image, isTmux bool) (string, error) {
	if img == nil {
		return "", fmt.Errorf("nil image")
	}
	rgba := EnsureRGBA(img)
	bounds := rgba.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return "", fmt.Errorf("empty image bounds")
	}

	// Quantize to 216-color 6x6x6 cube (indices 1..216); 0 reserved for transparent.
	indices := make([]uint8, w*h)
	used := make([]bool, 217)
	for y := range h {
		for x := range w {
			c := rgba.RGBAAt(bounds.Min.X+x, bounds.Min.Y+y)
			if c.A < 128 {
				continue
			}
			ri := (int(c.R)*5 + 127) / 255
			gi := (int(c.G)*5 + 127) / 255
			bi := (int(c.B)*5 + 127) / 255
			idx := uint8(1 + ri*36 + gi*6 + bi)
			indices[y*w+x] = idx
			used[idx] = true
		}
	}

	var sixel strings.Builder
	fmt.Fprintf(&sixel, "\x1bP0;1;0q\"1;1;%d;%d", w, h)
	for idx := 1; idx <= 216; idx++ {
		if !used[idx] {
			continue
		}
		v := idx - 1
		ri := (v / 36) * 20
		gi := ((v / 6) % 6) * 20
		bi := (v % 6) * 20
		fmt.Fprintf(&sixel, "#%d;2;%d;%d;%d", idx, ri, gi, bi)
	}

	bandMasks := make([]byte, w)
	for bandY := 0; bandY < h; bandY += 6 {
		if bandY > 0 {
			sixel.WriteByte('-')
		}
		bandColors := make([]bool, 217)
		for dy := 0; dy < 6 && bandY+dy < h; dy++ {
			rowOff := (bandY + dy) * w
			for x := range w {
				if c := indices[rowOff+x]; c != 0 {
					bandColors[c] = true
				}
			}
		}
		firstColor := true
		for c := 1; c <= 216; c++ {
			if !bandColors[c] {
				continue
			}
			if !firstColor {
				sixel.WriteByte('$')
			}
			firstColor = false
			fmt.Fprintf(&sixel, "#%d", c)

			clear(bandMasks)
			for dy := 0; dy < 6 && bandY+dy < h; dy++ {
				bit := byte(1 << dy)
				rowOff := (bandY + dy) * w
				for x := range w {
					if indices[rowOff+x] == uint8(c) {
						bandMasks[x] |= bit
					}
				}
			}
			writeSixelRLE(&sixel, bandMasks)
		}
	}
	sixel.WriteString("\x1b\\")

	raw := sixel.String()
	if isTmux {
		return xansi.TmuxPassthrough(raw), nil
	}
	return raw, nil
}

func writeSixelRLE(b *strings.Builder, masks []byte) {
	n := len(masks)
	for i := 0; i < n; {
		m := masks[i]
		j := i + 1
		for j < n && masks[j] == m {
			j++
		}
		count := j - i
		ch := byte(63 + m)
		if count >= 4 {
			fmt.Fprintf(b, "!%d%c", count, ch)
		} else {
			for range count {
				b.WriteByte(ch)
			}
		}
		i = j
	}
}
