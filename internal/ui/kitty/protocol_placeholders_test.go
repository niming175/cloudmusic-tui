package kitty

import (
	"image"
	"image/color"
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"
)

func TestTransmitVirtualChunkingInTmux(t *testing.T) {
	// Build a noisy image large enough to require multiple 4096-byte base64 chunks.
	const size = 200
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*37 + y*13) & 0xff),
				G: uint8((x*17 + y*53) & 0xff),
				B: uint8((x*97 + y*29) & 0xff),
				A: 255,
			})
		}
	}

	seq, err := TransmitVirtual(img, 14, 7, 42, true)
	if err != nil {
		t.Fatalf("TransmitVirtual failed: %v", err)
	}
	// Every chunk must be wrapped in its own DCS tmux; packet.
	nPackets := strings.Count(seq, "\x1bPtmux;")
	if nPackets < 2 {
		t.Fatalf("expected multiple per-chunk DCS tmux packets, got %d", nPackets)
	}
	if !strings.Contains(seq, "i=42,a=T,U=1,f=100,t=d,c=14,r=7,m=1;") {
		t.Fatalf("missing virtual placement header in first chunk")
	}
	if !strings.Contains(seq, "m=0;") {
		t.Fatalf("missing final chunk m=0 marker")
	}
	// Each individual packet must be well below tmux's input-buffer-size (1 MiB).
	for pkt := range strings.SplitSeq(seq, "\x1bPtmux;") {
		if len(pkt) > 16*1024 {
			t.Fatalf("single DCS packet unexpectedly large: %d bytes", len(pkt))
		}
	}
}

func TestRenderKittyPlaceholdersGridWidthAndID(t *testing.T) {
	const (
		cols = 6
		rows = 3
		id   = 0x010A0B0C
	)
	lines := RenderKittyPlaceholders(id, cols, rows)
	if len(lines) != rows {
		t.Fatalf("got %d rows, want %d", len(lines), rows)
	}
	for y, line := range lines {
		if !strings.HasPrefix(line, "\x1b[38;2;10;11;12m") {
			t.Fatalf("row %d missing 24-bit ID foreground color: %q", y, line)
		}
		if !strings.HasSuffix(line, "\x1b[39m") {
			t.Fatalf("row %d missing fg reset \\x1b[39m: %q", y, line)
		}
		if w := xansi.StringWidthWc(line); w != cols {
			t.Fatalf("row %d StringWidthWc = %d, want %d", y, w, cols)
		}
		if w := xansi.StringWidth(line); w != cols {
			t.Fatalf("row %d StringWidth = %d, want %d", y, w, cols)
		}
		// Truncating to window width must keep the placeholders intact.
		if tr := xansi.TruncateWc(line, cols, ""); tr != line {
			t.Fatalf("TruncateWc altered placeholder row %d", y)
		}
	}
}

func TestRenderHalfblocks(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	img.SetRGBA(1, 0, color.RGBA{R: 0, G: 255, B: 0, A: 255})
	img.SetRGBA(0, 1, color.RGBA{R: 0, G: 0, B: 255, A: 255})
	img.SetRGBA(1, 1, color.RGBA{R: 0, G: 0, B: 0, A: 0}) // transparent bottom-right

	lines := RenderHalfblocks(img, 2, 1, color.RGBA{R: 30, G: 30, B: 46, A: 255})
	if len(lines) != 1 {
		t.Fatalf("got %d rows, want 1", len(lines))
	}
	if w := xansi.StringWidthWc(lines[0]); w != 2 {
		t.Fatalf("halfblocks width = %d, want 2", w)
	}
	if !strings.Contains(lines[0], "▀") {
		t.Fatalf("expected halfblock rune in %q", lines[0])
	}
	if !strings.HasSuffix(lines[0], "\x1b[48;2;30;30;46m") {
		t.Fatalf("expected trailing app background restore in %q", lines[0])
	}
}

func TestEncodeIterm2AndSixel(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}

	itermSeq, err := EncodeIterm2(img, 4, 2, true)
	if err != nil {
		t.Fatalf("EncodeIterm2 failed: %v", err)
	}
	if !strings.HasPrefix(itermSeq, "\x1bPtmux;\x1b\x1b]1337;File=inline=1;") || !strings.HasSuffix(itermSeq, "\x07\x1b\\") {
		t.Fatalf("unexpected iTerm2 tmux payload: %q", itermSeq)
	}

	sixelSeq, err := EncodeSixel(img, true)
	if err != nil {
		t.Fatalf("EncodeSixel failed: %v", err)
	}
	if !strings.HasPrefix(sixelSeq, "\x1bPtmux;\x1b\x1bP0;1;0q") || !strings.HasSuffix(sixelSeq, "\x1b\x1b\\\x1b\\") {
		t.Fatalf("unexpected Sixel tmux payload: %q", sixelSeq)
	}
}
