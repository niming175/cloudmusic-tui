package ui

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
)

func TestPlaceBackoffTransitions(t *testing.T) {
	r := &CoverRenderer{}
	now := time.Now()

	if r.placeBackoffActive(now) {
		t.Fatal("backoff should be inactive initially")
	}

	// First failure: 1s window.
	r.recordPlaceFailure(now)
	if !r.placeBackoffActive(now) || !r.placeBackoffActive(now.Add(999*time.Millisecond)) {
		t.Fatal("expected an active 1s backoff window after the first failure")
	}
	if r.placeBackoffActive(now.Add(time.Second)) {
		t.Fatal("backoff should expire after 1s")
	}

	// Consecutive failures double the window: 2s, then 4s.
	secondFailure := now.Add(time.Second)
	r.recordPlaceFailure(secondFailure)
	if !r.placeBackoffActive(secondFailure.Add(2*time.Second - time.Millisecond)) {
		t.Fatal("expected an active 2s backoff window after the second failure")
	}
	if r.placeBackoffActive(secondFailure.Add(2 * time.Second)) {
		t.Fatal("second backoff window should expire after 2s")
	}

	thirdFailure := secondFailure.Add(2 * time.Second)
	r.recordPlaceFailure(thirdFailure)
	if !r.placeBackoffActive(thirdFailure.Add(4*time.Second - time.Millisecond)) {
		t.Fatal("expected an active 4s backoff window after the third failure")
	}
	if r.placeBackoffActive(thirdFailure.Add(4 * time.Second)) {
		t.Fatal("third backoff window should expire after 4s")
	}

	// Repeated failures cap the window at 30s.
	failureTime := thirdFailure.Add(4 * time.Second)
	for range 10 {
		r.recordPlaceFailure(failureTime)
	}
	if r.placeBackoff != placeBackoffMax {
		t.Fatalf("backoff should be capped at %v, got %v", placeBackoffMax, r.placeBackoff)
	}
	if !r.placeBackoffActive(failureTime.Add(placeBackoffMax - time.Millisecond)) {
		t.Fatal("capped backoff window should still be active just before expiry")
	}
	if r.placeBackoffActive(failureTime.Add(placeBackoffMax)) {
		t.Fatal("capped backoff window should expire")
	}

	// Success resets the backoff entirely.
	r.recordPlaceSuccess()
	if r.placeBackoffActive(time.Now()) || r.placeBackoff != 0 || !r.placeFailAt.IsZero() {
		t.Fatal("success should reset the backoff state")
	}
}

// stripTmuxWrapped removes every DCS tmux; passthrough packet from s,
// unwrapping ESC-doubled payloads with the same rules tmux uses: ESC ESC
// inside the payload is a literal ESC, a lone ESC \ terminates the packet. A
// plain regex is not enough because the doubled inner terminators would
// confuse a non-greedy match.
func stripTmuxWrapped(s string) string {
	const dcs = "\x1bPtmux;"
	var b strings.Builder
	for {
		i := strings.Index(s, dcs)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+len(dcs):]
		j := 0
		for j < len(rest) {
			if rest[j] == 0x1b {
				if j+1 < len(rest) && rest[j+1] == 0x1b {
					j += 2
					continue
				}
				if j+1 < len(rest) && rest[j+1] == '\\' {
					break
				}
			}
			j++
		}
		if j >= len(rest) {
			b.WriteString(rest)
			return b.String()
		}
		s = rest[j+2:]
	}
}

// TestBuildAnimationSequenceTmuxWrapsAllAPCs asserts that in tmux passthrough
// mode every Kitty APC of the assembled animation sequence — including the
// animation control commands SetFrameGap/StartAnimation, not just the
// placement payload — travels inside the DCS passthrough packet: tmux
// consumes bare APCs as pane titles (dropping or polluting them), so the
// animation would silently never start. Tests mutate the kitty package's
// global passthrough mode and must not run in parallel.
func TestBuildAnimationSequenceTmuxWrapsAllAPCs(t *testing.T) {
	kitty.SetTmuxPassthroughForTest(true)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	const (
		animID   = 7
		oldAnimD = 5
		row      = 5
		col      = 1
	)
	seq, ok := buildAnimationSequence(animID, oldAnimD, 33, row, col, 20, 1, 0, 74)
	if !ok {
		t.Fatal("expected the placement to succeed")
	}

	if n := strings.Count(seq, "\x1bPtmux;"); n != 1 {
		t.Fatalf("expected exactly one DCS passthrough packet, got %d", n)
	}
	rest := stripTmuxWrapped(seq)
	if strings.Contains(rest, "\x1b_G") {
		t.Fatalf("found a bare Kitty APC outside the passthrough packet: %q", rest)
	}
	// The wrapped payload must carry the outer-terminal absolute CUP
	// (pane top 0 + row 5, pane left 74 + col 1) and the cursor save/restore.
	if !strings.Contains(seq, "\x1b[5;75H") || !strings.Contains(seq, "\x1b7") || !strings.Contains(seq, "\x1b8") {
		t.Fatalf("expected absolute CUP (row 5, col 75) with cursor save/restore in the payload: %q", seq)
	}
}

func TestIsEnabledInTmuxWithoutOptIn(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Lyric.Cover.Show = true

	kitty.SetTmuxPassthroughForTest(true)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	r := &CoverRenderer{kittySupport: true}

	if !r.IsEnabled() {
		t.Fatal("expected cover enabled inside tmux automatically when show=true")
	}

	configs.AppConfig.Main.Lyric.Cover.Show = false
	if r.IsEnabled() {
		t.Fatal("expected cover disabled when show=false")
	}

	configs.AppConfig.Main.Lyric.Cover.Show = true
	kitty.SetTmuxPassthroughForTest(false)
	if !r.IsEnabled() {
		t.Fatal("expected cover enabled outside tmux")
	}
}

func TestOverlayGridCoverPreservesLineCountAndWidth(t *testing.T) {
	base := "\n  hello world\n\n"
	cover := GridCover{
		StartCol: 1,
		Cols:     4,
		Rows:     2,
		RowsText: kitty.RenderKittyPlaceholders(42, 4, 2),
	}
	out := overlayGridCover(base, cover, 0, 3, 20)
	if strings.Count(out, "\n") != strings.Count(base, "\n") {
		t.Fatalf("newline count changed: got %d, want %d", strings.Count(out, "\n"), strings.Count(base, "\n"))
	}
	if !strings.Contains(out, string(kitty.PlaceholderRune)) {
		t.Fatalf("expected Kitty placeholder rune in overlaid output")
	}
}

func TestGetCoverUrlFallsBackToDefaultNeteaseCover(t *testing.T) {
	if got := getCoverUrl(structs.Song{Id: 1, Name: "无封面"}); !strings.HasPrefix(got, kitty.DefaultCoverURL) {
		t.Fatalf("getCoverUrl empty pic = %q, want prefix %q", got, kitty.DefaultCoverURL)
	}

	djSong := structs.Song{
		Id:               2,
		Name:             "电台节目",
		DjRadioEpisodeId: 99,
		DjRadio:          structs.DjRadio{PicUrl: "https://example.com/dj.jpg"},
	}
	if got := getCoverUrl(djSong); !strings.HasPrefix(got, "https://example.com/dj.jpg") {
		t.Fatalf("getCoverUrl dj song = %q, want dj cover", got)
	}
}

func TestResolveCoverURLFallsBackToArtistThenDefault(t *testing.T) {
	r := &CoverRenderer{
		fetchArtistPicFn: func(artistID int64) string {
			if artistID == 77 {
				return "https://example.com/artist77.jpg"
			}
			return ""
		},
	}

	songWithArtistPic := structs.Song{
		Id:      101,
		Name:    "无专辑图歌曲",
		Artists: []structs.Artist{{Id: 77, Name: "于魁智"}},
	}
	if first := r.resolveCoverURL(songWithArtistPic); first != "" {
		t.Fatalf("expected async resolution empty initial URL, got %q", first)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := r.resolveCoverURL(songWithArtistPic); got != "" {
			if !strings.HasPrefix(got, "https://example.com/artist77.jpg") {
				t.Fatalf("resolved artist cover = %q, want artist77 photo", got)
			}
			goto checkDefaultFallback
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for artist cover resolution")

checkDefaultFallback:
	songWithoutAnyPic := structs.Song{
		Id:      102,
		Name:    "全无封面歌曲",
		Album:   structs.Album{PicUrl: "https://p1.music.126.net/6y-UleORITEDbvrOLV0Q8A==/5639395138885805.jpg"},
		Artists: []structs.Artist{{Id: 88, Name: "无图歌手"}},
	}
	_ = r.resolveCoverURL(songWithoutAnyPic)
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := r.resolveCoverURL(songWithoutAnyPic); got != "" {
			if !strings.HasPrefix(got, kitty.DefaultCoverURL) {
				t.Fatalf("resolved default cover = %q, want prefix %q", got, kitty.DefaultCoverURL)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for default NetEase cover fallback")
}

func TestDimensionsForSpaceRespectsPixelMinMaxAndMaxCols(t *testing.T) {
	_, netease := newFormPageTestApp(t)
	r := &CoverRenderer{
		netease: netease,
		picker:  kitty.Picker{FontSize: kitty.FontSize{Width: 10, Height: 20}},
	}

	// Default windowWidth=80, widthRatio=0.1 -> raw 8 cols, raised to MinSize=300px (30 cols x 15 rows).
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.1
	configs.AppConfig.Main.Lyric.Cover.MinSize = 300
	configs.AppConfig.Main.Lyric.Cover.MaxSize = 500
	cols, rows := r.dimensionsForSpaceWithMaxCols(30, 60)
	if cols != 30 || rows != 15 {
		t.Fatalf("min px clamp got %dx%d, want 30x15", cols, rows)
	}

	// widthRatio=0.8 on 80 cols -> raw 64 cols, capped by MaxSize=500px (50 cols x 25 rows).
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.8
	cols, rows = r.dimensionsForSpaceWithMaxCols(40, 60)
	if cols != 50 || rows != 25 {
		t.Fatalf("max px clamp got %dx%d, want 50x25", cols, rows)
	}

	// Vertical space tighter than rows (12 < 25): preserves aspect ratio inside spaceHeight & maxCols.
	cols, rows = r.dimensionsForSpaceWithMaxCols(12, 30)
	if cols != 24 || rows != 12 {
		t.Fatalf("tight space clamp got %dx%d, want 24x12", cols, rows)
	}
}

func TestFixedSquareDimensionsForSpaceIgnoresWidthRatio(t *testing.T) {
	_, netease := newFormPageTestApp(t)
	r := &CoverRenderer{
		netease: netease,
		picker:  kitty.Picker{FontSize: kitty.FontSize{Width: 10, Height: 20}},
	}

	configs.AppConfig.Main.Lyric.Cover.MinSize = 200
	configs.AppConfig.Main.Lyric.Cover.MaxSize = 600
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.2
	_, _ = netease.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	smallCols, smallRows := r.fixedSquareDimensionsForSpace(30, 80)

	configs.AppConfig.Main.Lyric.Cover.MinSize = 500
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.8
	_, _ = netease.Update(tea.WindowSizeMsg{Width: 240, Height: 40})
	wideCols, wideRows := r.fixedSquareDimensionsForSpace(30, 180)

	if smallCols != 32 || smallRows != 16 {
		t.Fatalf("fixed cover got %dx%d, want 32x16", smallCols, smallRows)
	}
	if wideCols != smallCols || wideRows != smallRows {
		t.Fatalf("fixed cover changed across configs/window widths: %dx%d vs %dx%d", smallCols, smallRows, wideCols, wideRows)
	}

	// Only shrinks proportionally when viewport is physically smaller than targetPx.
	tightCols, tightRows := r.fixedSquareDimensionsForSpace(12, 30)
	if tightCols != 24 || tightRows != 12 {
		t.Fatalf("tight viewport fixed cover got %dx%d, want 24x12", tightCols, tightRows)
	}
}

func TestCoverDebugEnabled(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = nil
	if coverDebugEnabled() {
		t.Fatal("expected debug disabled when AppConfig is nil")
	}

	configs.AppConfig = &configs.Config{}
	if coverDebugEnabled() {
		t.Fatal("expected debug disabled when Main.Debug is false")
	}

	configs.AppConfig.Main.Debug = true
	if !coverDebugEnabled() {
		t.Fatal("expected debug enabled when Main.Debug is true")
	}
}

func TestCoverWriteTraceHelpers(t *testing.T) {
	if coverWriteIsSlow(coverWriteSlowThreshold) {
		t.Fatal("duration equal to the threshold should not be slow")
	}
	if !coverWriteIsSlow(coverWriteSlowThreshold + time.Millisecond) {
		t.Fatal("duration above the threshold should be slow")
	}
	if coverWriteShouldTraceBegin(false, coverWriteTraceMinBytes) {
		t.Fatal("begin/end trace should be off when debug is false")
	}
	if coverWriteShouldTraceBegin(true, coverWriteTraceMinBytes-1) {
		t.Fatal("begin/end trace should skip tiny writes")
	}
	if !coverWriteShouldTraceBegin(true, coverWriteTraceMinBytes) {
		t.Fatal("begin/end trace should run for large writes when debug is on")
	}
}

func TestTmuxImageLimiterTokenBucket(t *testing.T) {
	now := time.Unix(100, 0)
	l := newTmuxImageLimiter(now)

	if decision := l.allow(now, tmuxImageSingleMaxBytes); !decision.allowed {
		t.Fatalf("initial packet should be allowed: %+v", decision)
	}
	if decision := l.allow(now, tmuxImageSingleMaxBytes+1); decision.allowed || decision.reason != "single_packet_limit" {
		t.Fatalf("oversized packet should be rejected: %+v", decision)
	}
	if decision := l.allow(now, tmuxImageSingleMaxBytes); decision.allowed || decision.reason != "rate_limit" {
		t.Fatalf("packet exceeding remaining tokens should be rejected: %+v", decision)
	}
	if decision := l.allow(now.Add(time.Second), tmuxImageSingleMaxBytes); !decision.allowed {
		t.Fatalf("tokens should refill after time advances: %+v", decision)
	}

	state := l.snapshot(now.Add(10 * time.Second))
	if state.tokens != tmuxImageBurstBytes {
		t.Fatalf("tokens should not refill past burst: got %d, want %d", state.tokens, tmuxImageBurstBytes)
	}
}

func TestTmuxImageLimiterCooldown(t *testing.T) {
	now := time.Unix(200, 0)
	l := newTmuxImageLimiter(now)
	slow := coverWriteResult{written: 1, duration: coverWriteSlowThreshold + time.Millisecond}

	want := tmuxSlowCooldownInitial
	for i := 0; i < 5; i++ {
		if pressure := l.report(now, slow, 1); pressure != "slow" {
			t.Fatalf("slow report pressure = %q, want slow", pressure)
		}
		state := l.snapshot(now)
		if state.cooldownRemaining != want {
			t.Fatalf("cooldown %d = %v, want %v", i, state.cooldownRemaining, want)
		}
		if decision := l.allow(now, 1); decision.allowed || decision.reason != "cooldown" {
			t.Fatalf("write during cooldown should be rejected: %+v", decision)
		}
		now = now.Add(want)
		want = min(want*2, tmuxSlowCooldownMax)
	}

	fast := coverWriteResult{written: 1, duration: time.Millisecond}
	if pressure := l.report(now, fast, 1); pressure != "normal" {
		t.Fatalf("fast report pressure = %q, want normal", pressure)
	}
	if state := l.snapshot(now); state.cooldownRemaining != 0 || l.cooldownLevel != 0 {
		t.Fatalf("fast write should reset cooldown: %+v", state)
	}
	l.report(now, slow, 1)
	if state := l.snapshot(now); state.cooldownRemaining != tmuxSlowCooldownInitial {
		t.Fatalf("cooldown after reset = %v, want %v", state.cooldownRemaining, tmuxSlowCooldownInitial)
	}
}

func prepareTmuxWriteTest(t *testing.T) {
	t.Helper()
	origWrite := coverStdoutWrite
	origOffset := coverTmuxPaneOffset
	kitty.SetTmuxPassthroughForTest(true)
	coverTmuxPaneOffset = func() (int, int, bool) { return 2, 3, true }
	t.Cleanup(func() {
		coverStdoutWrite = origWrite
		coverTmuxPaneOffset = origOffset
		kitty.SetTmuxPassthroughForTest(false)
	})
}

func TestWritePositionedTmuxLimiterRejectsWithoutWriting(t *testing.T) {
	prepareTmuxWriteTest(t)
	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		return len(s), nil
	}

	r := &CoverRenderer{tmuxImageLimiter: newTmuxImageLimiter(time.Now())}
	if r.writePositioned(4, 5, strings.Repeat("x", tmuxImageSingleMaxBytes), true) {
		t.Fatal("oversized wrapped image should be rejected")
	}
	if called {
		t.Fatal("stdout must not be called for a limited image")
	}
	if r.placeBackoff == 0 {
		t.Fatal("limiter rejection should arm placement backoff")
	}
}

func TestWritePositionedTmuxRecordsWrappedBytes(t *testing.T) {
	prepareTmuxWriteTest(t)
	var got string
	coverStdoutWrite = func(s string) (int, error) {
		got = s
		return len(s), nil
	}

	now := time.Now()
	r := &CoverRenderer{tmuxImageLimiter: newTmuxImageLimiter(now)}
	const imageSeq = "\x1b_Gf=100;abc\x1b\\"
	if !r.writePositioned(4, 5, imageSeq, true) {
		t.Fatal("expected tmux image write to succeed")
	}
	want := kitty.Wrap(kitty.BuildTmuxPositionedPayload(2, 3, 4, 5, imageSeq, true))
	if got != want {
		t.Fatalf("stdout payload differs from wrapped positioned payload")
	}
	if state := r.tmuxImageLimiter.snapshot(now); state.admittedBytes != int64(len(want)) {
		t.Fatalf("admitted bytes = %d, want %d", state.admittedBytes, len(want))
	}
}

func TestWritePositionedTmuxWriteFailure(t *testing.T) {
	tests := []struct {
		name  string
		write func(string) (int, error)
	}{
		{name: "short write", write: func(s string) (int, error) { return len(s) - 1, nil }},
		{name: "error", write: func(string) (int, error) { return 0, errors.New("write failed") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prepareTmuxWriteTest(t)
			coverStdoutWrite = tt.write
			r := &CoverRenderer{tmuxImageLimiter: newTmuxImageLimiter(time.Now())}
			if r.writePositioned(4, 5, "image", false) {
				t.Fatal("failed stdout write must not count as a successful render")
			}
			if state := r.tmuxImageLimiter.snapshot(time.Now()); state.cooldownRemaining <= 0 {
				t.Fatal("failed stdout write should enter congestion cooldown")
			}
		})
	}
}

func TestWritePositionedDirectBypassesLimiter(t *testing.T) {
	kitty.SetTmuxPassthroughForTest(false)
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })

	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		return 0, errors.New("best effort direct write")
	}
	r := &CoverRenderer{tmuxImageLimiter: newTmuxImageLimiter(time.Now())}
	if !r.writePositioned(1, 1, strings.Repeat("x", tmuxImageBurstBytes+1), false) {
		t.Fatal("direct writes should preserve best-effort success behavior")
	}
	if !called {
		t.Fatal("direct write should reach stdout regardless of tmux limiter")
	}
	if state := r.tmuxImageLimiter.snapshot(time.Now()); state.admittedBytes != 0 {
		t.Fatalf("direct write unexpectedly consumed limiter tokens: %+v", state)
	}
}

func TestWriteStdoutInvokesStubAndRecordsDuration(t *testing.T) {
	orig := coverStdoutWrite
	t.Cleanup(func() { coverStdoutWrite = orig })

	const payload = "x"
	called := false
	coverStdoutWrite = func(s string) (int, error) {
		called = true
		if s != payload {
			t.Errorf("stub got %q, want %q", s, payload)
		}
		time.Sleep(250 * time.Millisecond)
		return len(s), nil
	}

	r := &CoverRenderer{}
	got := r.writeStdout(payload)
	if !called {
		t.Fatal("expected coverStdoutWrite stub to be invoked")
	}
	if got.written != len(payload) {
		t.Fatalf("written = %d, want %d", got.written, len(payload))
	}
	if !coverWriteIsSlow(got.duration) {
		t.Fatalf("expected write duration to be slow, got %v", got.duration)
	}
}

func TestNewCoverRendererEmptyConfigDoesNotPanic(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	r := NewCoverRenderer(nil, nil)
	if r == nil {
		t.Fatal("expected a renderer")
	}
	r.Close()

	configs.AppConfig = nil
	r = NewCoverRenderer(nil, nil)
	if r == nil {
		t.Fatal("expected a renderer with nil AppConfig")
	}
	r.Close()
}

func TestProcessRSSBytesDoesNotPanic(t *testing.T) {
	_ = processRSSBytes()
}

func TestCoverCloseWithDebugDoesNotHang(t *testing.T) {
	prev := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = prev })

	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Main.Debug = true
	r := NewCoverRenderer(nil, nil)

	done := make(chan struct{})
	go func() {
		r.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung with debug enabled")
	}
}

func newTestPNGServer(t *testing.T, fill color.RGBA) *httptest.Server {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, img)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestGridCoverNoFlickerOnWindowSizeAndDelayedDelete(t *testing.T) {
	prevWrite := coverStdoutWrite
	var writes []string
	coverStdoutWrite = func(s string) (int, error) {
		writes = append(writes, s)
		return len(s), nil
	}
	t.Cleanup(func() { coverStdoutWrite = prevWrite })

	kitty.SetTmuxPassthroughForTest(false)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	srvA := newTestPNGServer(t, color.RGBA{R: 200, G: 40, B: 40, A: 255})
	srvB := newTestPNGServer(t, color.RGBA{R: 40, G: 40, B: 200, A: 255})

	songA := structs.Song{Id: 101, Name: "Song A", Album: structs.Album{PicUrl: srvA.URL + "/a.png"}}
	songB := structs.Song{Id: 102, Name: "Song B", Album: structs.Album{PicUrl: srvB.URL + "/b.png"}}
	backend := &nowPlayingFakeBackend{state: types.Stopped}
	netease, _ := newNowPlayingTestContext(t, songA, "测试", backend)

	configs.AppConfig.Main.Lyric.Cover.Show = true
	cr := &CoverRenderer{
		netease:      netease,
		state:        netease.player,
		imageCache:   kitty.NewImageCache(4),
		kittySupport: true,
		picker:       kitty.Picker{Protocol: kitty.ProtocolKitty},
	}
	netease.coverRenderer = cr

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(songA), 10, 5); err != nil {
		t.Fatalf("warmup songA failed: %v", err)
	}

	gridA, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5)
	if !ok || len(gridA.RowsText) != 5 {
		t.Fatalf("expected songA grid cover when stopped, got ok=%v rows=%d", ok, len(gridA.RowsText))
	}
	id1 := cr.activeVirtualID
	if id1 == 0 || len(writes) != 1 {
		t.Fatalf("expected initial upload (id=%d, writes=%d)", id1, len(writes))
	}

	// WindowSizeMsg must not invalidate fixed-dimension grid cache or re-upload.
	cr.Update(tea.WindowSizeMsg{Width: 160, Height: 45}, netease.App)
	gridAAfterResize, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5)
	if !ok || gridAAfterResize.Key != gridA.Key || len(writes) != 1 {
		t.Fatalf("expected zero re-transmit after WindowSizeMsg (ok=%v writes=%d)", ok, len(writes))
	}

	// Switching to songB before its image finishes must retain songA cover without DeleteImage.
	_ = netease.player.playlistManager.Initialize(1, []structs.Song{songA, songB})
	gridWhileLoading, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5)
	if !ok || gridWhileLoading.Key != gridA.Key || len(writes) != 1 {
		t.Fatalf("expected previous cover kept during async load (ok=%v writes=%d)", ok, len(writes))
	}

	// Once songB finishes caching, transmitting id2 must NOT prepend DeleteImage(id1).
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(songB), 10, 5); err != nil {
		t.Fatalf("warmup songB failed: %v", err)
	}
	gridB, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5)
	if !ok || gridB.Key == gridA.Key || len(writes) != 2 {
		t.Fatalf("expected songB upload (ok=%v writes=%d)", ok, len(writes))
	}
	if strings.Contains(writes[1], cr.wrapForTmux(kitty.DeleteImage(id1))) {
		t.Fatalf("expected DeleteImage(%d) deferred past replacement transmit, got %q", id1, writes[1])
	}
	id2 := cr.activeVirtualID

	// ClearDisplayed must clean up both active id2 and pending id1.
	cr.ClearDisplayed()
	joined := strings.Join(writes[2:], "")
	if !strings.Contains(joined, cr.wrapForTmux(kitty.DeleteImage(id2))) || !strings.Contains(joined, cr.wrapForTmux(kitty.DeleteImage(id1))) {
		t.Fatalf("expected ClearDisplayed to delete both id2=%d and id1=%d, got %q", id2, id1, joined)
	}
}

func TestPrepareGridAvatarDoesNotEvictMainCoverCache(t *testing.T) {
	prev := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = prev })

	srvCover := newTestPNGServer(t, color.RGBA{R: 120, G: 180, B: 80, A: 255})
	srvAvatar := newTestPNGServer(t, color.RGBA{R: 80, G: 120, B: 180, A: 255})

	mainURL := srvCover.URL + "/cover.png"
	cr := &CoverRenderer{
		imageCache:       kitty.NewImageCache(1),
		avatarImageCache: kitty.NewImageCache(8),
		kittySupport:     true,
		picker:           kitty.Picker{Protocol: kitty.ProtocolHalfblocks},
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, mainURL, 10, 5); err != nil {
		t.Fatalf("main cover fetch failed: %v", err)
	}

	avatarURL := srvAvatar.URL + "/avatar.png"
	_, _ = cr.PrepareGridAvatar(nil, avatarURL, 6, 3)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if rows, ok := cr.PrepareGridAvatar(nil, avatarURL, 6, 3); ok && len(rows) == 3 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, ok := cr.imageCache.PeekImage(mainURL, 10, 5); !ok {
		t.Fatal("expected avatar cache to remain isolated and never evict main cover")
	}
}

func TestTmuxHiddenPaneDefersTransmitAndReuploadsCoverAndAvatarsOnReturn(t *testing.T) {
	prevWrite := coverStdoutWrite
	var writes atomic.Int32
	coverStdoutWrite = func(s string) (int, error) {
		writes.Add(1)
		return len(s), nil
	}
	t.Cleanup(func() { coverStdoutWrite = prevWrite })

	kitty.SetTmuxPassthroughForTest(true)
	t.Cleanup(func() { kitty.SetTmuxPassthroughForTest(false) })

	srvCover := newTestPNGServer(t, color.RGBA{R: 20, G: 160, B: 220, A: 255})
	srvAvatar := newTestPNGServer(t, color.RGBA{R: 220, G: 120, B: 40, A: 255})

	song := structs.Song{Id: 901, Name: "Background Switch", Album: structs.Album{PicUrl: srvCover.URL + "/bg.png"}}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, _ := newNowPlayingTestContext(t, song, "测试", backend)

	var paneVisible atomic.Bool
	paneVisible.Store(false)

	configs.AppConfig.Main.Lyric.Cover.Show = true
	cr := &CoverRenderer{
		netease:          netease,
		state:            netease.player,
		imageCache:       kitty.NewImageCache(4),
		avatarImageCache: kitty.NewImageCache(8),
		kittySupport:     true,
		picker:           kitty.Picker{Protocol: kitty.ProtocolKitty, IsTmux: true},
		tmuxVisibleCheck: func(bool) bool { return paneVisible.Load() },
	}
	t.Cleanup(cr.Close)
	netease.coverRenderer = cr

	avatarURL := srvAvatar.URL + "/avatar.png"

	// While pane is hidden in another tmux window, images download into RAM
	// caches without emitting Kitty TransmitVirtual packets that tmux would drop.
	if _, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5); ok {
		t.Fatal("expected cover transmit deferred while tmux pane is hidden")
	}
	if _, ok := cr.PrepareGridAvatar(netease.App, avatarURL, 6, 3); ok {
		t.Fatal("expected avatar transmit deferred while tmux pane is hidden")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, cOK := cr.imageCache.PeekImage(getCoverUrl(song), 10, 5)
		_, aOK := cr.avatarImageCache.PeekImage(avatarURL+"?param=128y128", 6, 3)
		if cOK && aOK {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if writes.Load() != 0 {
		t.Fatalf("expected zero stdout Kitty transmits while hidden, got %d", writes.Load())
	}

	// Switch back to the tmux pane: both cover and avatar upload immediately from memory.
	paneVisible.Store(true)
	coverGrid, ok := cr.PrepareGridCoverWithBoundsAllowStopped(netease.App, 4, 10, 5)
	if !ok || len(coverGrid.RowsText) != 5 {
		t.Fatalf("expected cover uploaded immediately on pane return, got ok=%v rows=%d", ok, len(coverGrid.RowsText))
	}
	avatarRows, ok := cr.PrepareGridAvatar(netease.App, avatarURL, 6, 3)
	if !ok || len(avatarRows) != 3 {
		t.Fatalf("expected avatar uploaded immediately on pane return, got ok=%v rows=%d", ok, len(avatarRows))
	}
	if writes.Load() != 2 {
		t.Fatalf("expected 2 Kitty virtual uploads after return, got %d", writes.Load())
	}
}
