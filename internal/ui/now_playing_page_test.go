package ui

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
)

type nowPlayingFakeBackend struct {
	state       types.State
	pausedCount int
	resumeCount int
}

func (f *nowPlayingFakeBackend) Play(player.URLMusic)           {}
func (f *nowPlayingFakeBackend) CurMusic() player.URLMusic      { return player.URLMusic{} }
func (f *nowPlayingFakeBackend) Pause()                         { f.pausedCount++; f.state = types.Paused }
func (f *nowPlayingFakeBackend) Resume()                        { f.resumeCount++; f.state = types.Playing }
func (f *nowPlayingFakeBackend) Stop()                          { f.state = types.Stopped }
func (f *nowPlayingFakeBackend) Toggle()                        {}
func (f *nowPlayingFakeBackend) Seek(time.Duration)             {}
func (f *nowPlayingFakeBackend) PassedTime() time.Duration      { return 42 * time.Second }
func (f *nowPlayingFakeBackend) PlayedTime() time.Duration      { return 42 * time.Second }
func (f *nowPlayingFakeBackend) TimeChan() <-chan time.Duration { return nil }
func (f *nowPlayingFakeBackend) State() types.State             { return f.state }
func (f *nowPlayingFakeBackend) StateChan() <-chan types.State  { return nil }
func (f *nowPlayingFakeBackend) Volume() int                    { return 90 }
func (f *nowPlayingFakeBackend) SetVolume(int)                  {}
func (f *nowPlayingFakeBackend) UpVolume()                      {}
func (f *nowPlayingFakeBackend) DownVolume()                    {}
func (f *nowPlayingFakeBackend) Close()                         {}

type nowPlayingTestLyricFetcher struct{}

func (nowPlayingTestLyricFetcher) GetLyric(_ context.Context, _ structs.Song) (structs.LRCData, error) {
	return structs.LRCData{
		Original: "[00:00.00]什么都愿意\n[00:10.00]恨不能立即 朝你狂奔去\n",
	}, nil
}

func newNowPlayingTestContext(t *testing.T, song structs.Song, source string, backend player.Player) (*Netease, *NowPlayingPage) {
	t.Helper()

	app, netease := newFormPageTestApp(t)
	pm := playlist.NewPlaylistManager()
	if err := pm.Initialize(0, []structs.Song{song}); err != nil {
		t.Fatalf("failed to initialize playlist manager: %v", err)
	}

	p := &Player{
		netease:         netease,
		playlistManager: pm,
		playingSource:   source,
		Player:          backend,
	}
	ls := lyric.NewService(nowPlayingTestLyricFetcher{}, false, 0, true)
	if err := ls.SetSong(context.Background(), song); err != nil {
		t.Fatalf("failed to load test lyrics: %v", err)
	}
	ls.UpdatePosition(12 * time.Second)

	netease.player = p
	netease.lyricService = ls
	netease.lyricRenderer = NewLyricRenderer(netease, ls, true)
	netease.songInfoRenderer = NewSongInfoRenderer(netease, p)
	netease.progressRenderer = NewProgressRenderer(netease, p)
	netease.eventHandler = &EventHandler{
		netease: netease,
		keyToOperateMap: map[string]keybindings.OperateType{
			"i":     keybindings.OpToggleNowPlaying,
			"esc":   keybindings.OpGoBack,
			"space": keybindings.OpPlayOrToggle,
		},
	}
	netease.nowPlayingPage = NewNowPlayingPage(netease)

	configs.AppConfig.Main.Lyric.Lines = 5
	configs.AppConfig.Theme.ContentMaxWidth = 1350
	configs.AppConfig.Theme.ContentPaddingLeft = 20
	configs.AppConfig.Theme.ContentPaddingRight = 20
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return netease, netease.nowPlayingPage
}

func TestSongAliasParsing(t *testing.T) {
	shortJSON := []byte(`{"id":1,"name":"我愿意","alia":["电影主题曲"],"dt":240000,"al":{"id":10,"name":"迷"},"ar":[{"id":20,"name":"王菲"}]}`)
	song, err := structs.NewSongFromShortNameSongsJson(shortJSON)
	if err != nil {
		t.Fatalf("NewSongFromShortNameSongsJson error: %v", err)
	}
	if song.Alias != "电影主题曲" {
		t.Fatalf("short JSON Alias = %q, want %q", song.Alias, "电影主题曲")
	}

	commonJSON := []byte(`{"id":2,"name":"红豆","alias":["插曲"],"duration":250000,"album":{"id":11,"name":"唱游"},"artists":[{"id":21,"name":"王菲"}]}`)
	commonSong, err := structs.NewSongFromCommonJson(commonJSON)
	if err != nil {
		t.Fatalf("NewSongFromCommonJson error: %v", err)
	}
	if commonSong.Alias != "插曲" {
		t.Fatalf("common JSON Alias = %q, want %q", commonSong.Alias, "插曲")
	}

	intelJSON := []byte(`{"songInfo":{"id":3,"name":"传奇","alia":["电视剧主题曲"],"dt":260000,"al":{"id":12,"name":"传奇"},"ar":[{"id":22,"name":"王菲"}]}}`)
	intelSong, err := structs.NewSongFromIntelligenceJson(intelJSON)
	if err != nil {
		t.Fatalf("NewSongFromIntelligenceJson error: %v", err)
	}
	if intelSong.Alias != "电视剧主题曲" {
		t.Fatalf("intel JSON Alias = %q, want %q", intelSong.Alias, "电视剧主题曲")
	}

	cloudJSON := []byte(`{"songId":4,"songName":"匆匆那年","simpleSong":{"alia":["电影主题曲"],"dt":240000,"al":{"id":13,"name":"匆匆那年"},"ar":[{"id":23,"name":"王菲"}]}}`)
	cloudSong, err := structs.NewSongFromCloudJson(cloudJSON)
	if err != nil {
		t.Fatalf("NewSongFromCloudJson error: %v", err)
	}
	if cloudSong.Alias != "电影主题曲" {
		t.Fatalf("cloud JSON Alias = %q, want %q", cloudSong.Alias, "电影主题曲")
	}
}

func TestNowPlayingPageViewRendersMetadataAndLyrics(t *testing.T) {
	song := structs.Song{
		Id:       1,
		Name:     "我愿意",
		Alias:    "xxx 主题曲",
		Duration: 4 * time.Minute,
		Album:    structs.Album{Name: "國語經典101"},
		Artists:  []structs.Artist{{Name: "王菲"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "喜欢的音乐", backend)

	plain := ansi.Strip(page.View(netease.App))
	for _, want := range []string{
		"我愿意",
		"xxx 主题曲",
		"专辑：國語經典101  歌手：王菲  来源：喜欢的音乐",
		"恨不能立即 朝你狂奔去",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("NowPlayingPage.View missing %q\ngot:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Main") {
		t.Fatalf("NowPlayingPage.View unexpectedly contains Main menu title:\n%s", plain)
	}
}

func TestNowPlayingPageUpdateKeybindings(t *testing.T) {
	song := structs.Song{
		Id:      1,
		Name:    "我愿意",
		Artists: []structs.Artist{{Name: "王菲"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "每日推荐歌曲", backend)
	main := netease.MustMain()

	if got := netease.ToggleNowPlayingPage(); got != page {
		t.Fatalf("ToggleNowPlayingPage from Main returned %T, want *NowPlayingPage", got)
	}

	nextPage, _ := page.Update(tea.KeyPressMsg{Code: ' '}, netease.App)
	if nextPage != page {
		t.Fatalf("space on NowPlayingPage switched page to %T", nextPage)
	}
	if backend.pausedCount != 1 {
		t.Fatalf("space pausedCount = %d, want 1", backend.pausedCount)
	}

	nextPage, _ = page.Update(tea.KeyPressMsg{Code: ' '}, netease.App)
	if backend.resumeCount != 1 {
		t.Fatalf("second space resumeCount = %d, want 1", backend.resumeCount)
	}

	nextPage, _ = page.Update(tea.KeyPressMsg{Code: 'i'}, netease.App)
	if nextPage != main {
		t.Fatalf("key i on NowPlayingPage returned %T, want Main", nextPage)
	}

	nextPage, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyEscape}, netease.App)
	if nextPage != main {
		t.Fatalf("Esc on NowPlayingPage returned %T, want Main", nextPage)
	}
}

func TestNowPlayingPageRendersDefaultCoverWithBorderWhenSongHasNoPic(t *testing.T) {
	song := structs.Song{
		Id:       0,
		Name:     "本地无封面歌曲",
		Duration: 3 * time.Minute,
		Artists:  []structs.Artist{{Name: "未知艺术家"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "本地音乐", backend)

	configs.AppConfig.Main.Lyric.Cover.Show = true
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.2
	cr := &CoverRenderer{
		netease:      netease,
		state:        netease.player,
		imageCache:   kitty.NewImageCache(4),
		kittySupport: true,
		picker:       kitty.Picker{Protocol: kitty.ProtocolHalfblocks},
	}
	netease.coverRenderer = cr

	middleH := 20
	cols, rows := cr.dimensionsForSpace(max(1, middleH-2))
	if cols <= 0 || rows <= 0 {
		t.Fatalf("unexpected cover dimensions: %dx%d", cols, rows)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(song), cols, rows); err != nil {
		t.Fatalf("default cover fallback failed: %v", err)
	}

	plain := ansi.Strip(page.View(netease.App))
	for _, want := range []string{"╭" + strings.Repeat("─", cols) + "╮", "╰" + strings.Repeat("─", cols) + "╯", "▀", "│"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("NowPlayingPage.View missing framed default cover token %q\ngot:\n%s", want, plain)
		}
	}
}

type nowPlayingCustomLyricFetcher struct {
	lrc string
}

func (f nowPlayingCustomLyricFetcher) GetLyric(_ context.Context, _ structs.Song) (structs.LRCData, error) {
	return structs.LRCData{Original: f.lrc}, nil
}

func TestNowPlayingPageLeftAlignedLayoutAllocatesRemainingWidthToLyrics(t *testing.T) {
	longLyric := "这是一句很长很长的测试歌词用于验证右侧歌词区域获得了所有剩余横向宽度而不会被截断"
	song := structs.Song{
		Id:       99,
		Name:     "宽歌词测试曲",
		Duration: 3 * time.Minute,
		Album:    structs.Album{Name: "测试专辑"},
		Artists:  []structs.Artist{{Name: "测试歌手"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "我的歌单", backend)

	ls := lyric.NewService(nowPlayingCustomLyricFetcher{lrc: "[00:00.00]" + longLyric + "\n"}, false, 0, true)
	if err := ls.SetSong(context.Background(), song); err != nil {
		t.Fatalf("SetSong failed: %v", err)
	}
	ls.UpdatePosition(5 * time.Second)
	netease.lyricService = ls
	netease.lyricRenderer = NewLyricRenderer(netease, ls, true)

	configs.AppConfig.Theme.CenterEverything = true
	configs.AppConfig.Main.Lyric.Cover.Show = true
	configs.AppConfig.Main.Lyric.Cover.WidthRatio = 0.2
	configs.AppConfig.Main.Lyric.Cover.MinSize = 300
	configs.AppConfig.Main.Lyric.Cover.MaxSize = 500
	cr := &CoverRenderer{
		netease:      netease,
		state:        netease.player,
		imageCache:   kitty.NewImageCache(4),
		kittySupport: true,
		picker: kitty.Picker{
			FontSize: kitty.FontSize{Width: 10, Height: 20},
			Protocol: kitty.ProtocolHalfblocks,
		},
	}
	netease.coverRenderer = cr
	_, _ = netease.Update(tea.WindowSizeMsg{Width: 150, Height: 35})

	cols, rows := cr.dimensionsForSpaceWithMaxCols(25, 150-3-4-MinLyricWidth-2)
	if cols != 30 || rows != 15 {
		t.Fatalf("cover dims got %dx%d, want 30x15", cols, rows)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(song), cols, rows); err != nil {
		t.Fatalf("GetImage fallback failed: %v", err)
	}

	plain := ansi.Strip(page.View(netease.App))
	if !strings.Contains(plain, longLyric) {
		t.Fatalf("expected full long lyric to use remaining width, got:\n%s", plain)
	}
	topBorder := "╭" + strings.Repeat("─", cols) + "╮"
	foundLeftAligned := false
	for _, line := range strings.Split(plain, "\n") {
		if idx := strings.Index(line, topBorder); idx >= 0 {
			if idx != 2 {
				t.Fatalf("left-aligned top border byte offset = %d, want 2 (line=%q)", idx, line)
			}
			foundLeftAligned = true
			break
		}
	}
	if !foundLeftAligned {
		t.Fatalf("top border %q not found in view:\n%s", topBorder, plain)
	}
}

func TestBitmapToBrailleLinesAndBigTitleRendering(t *testing.T) {
	// 2x4 vertical bar on left column -> U+2807 (dots 1,2,3)
	pixels := []byte{
		255, 0,
		255, 0,
		255, 0,
		0, 0,
	}
	got := bitmapToBrailleLines(pixels, 2, 4, brailleMaskThreshold)
	if len(got) != 1 || got[0] != string(rune(0x2807)) {
		t.Fatalf("bitmapToBrailleLines = %q, want [%q]", got, string(rune(0x2807)))
	}

	_, page := newNowPlayingTestContext(t, structs.Song{Id: 1, Name: "挥着翅膀的女孩"}, "每日推荐", &nowPlayingFakeBackend{})
	narrow := page.renderTitleLines("挥着翅膀的女孩", 12, 8, lipgloss.NewStyle())
	if len(narrow) != 1 || ansi.Strip(narrow[0]) != "挥着翅膀..." {
		t.Fatalf("narrow fallback = %q, want truncated single line", narrow)
	}

	if runtime.GOOS == "darwin" {
		wide := page.renderTitleLines("挥着翅膀的女孩", 100, 8, lipgloss.NewStyle())
		if len(wide) < 5 {
			t.Fatalf("expected taller Braille title on darwin, got %d lines: %q", len(wide), wide)
		}
		hasBraille := false
		for _, r := range ansi.Strip(wide[0]) {
			if r >= 0x2800 && r <= 0x28FF {
				hasBraille = true
				break
			}
		}
		if !hasBraille {
			t.Fatalf("expected Braille characters in macOS big title, got %q", wide)
		}
	}

	blockLines := page.buildRightBlockLines(100, 22)
	albumIdx := -1
	for i, line := range blockLines {
		if strings.Contains(ansi.Strip(line), "专辑：") {
			albumIdx = i
			break
		}
	}
	if albumIdx < 2 || blockLines[albumIdx-1] != "" {
		t.Fatalf("expected a blank separator row immediately above album line (albumIdx=%d): %q", albumIdx, blockLines)
	}
}

func TestNowPlayingPageContentMaxWidthAndPadding(t *testing.T) {
	veryLongLyric := strings.Repeat("歌词宽度边界测试", 20)
	song := structs.Song{
		Id:       100,
		Name:     "超宽屏测试",
		Duration: 3 * time.Minute,
		Album:    structs.Album{Name: "专辑"},
		Artists:  []structs.Artist{{Name: "歌手"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "我的歌单", backend)
	ls := lyric.NewService(nowPlayingCustomLyricFetcher{lrc: "[00:00.00]" + veryLongLyric + "\n"}, false, 0, true)
	if err := ls.SetSong(context.Background(), song); err != nil {
		t.Fatalf("SetSong failed: %v", err)
	}
	ls.UpdatePosition(5 * time.Second)
	netease.lyricService = ls
	netease.lyricRenderer = NewLyricRenderer(netease, ls, true)
	netease.coverRenderer = &CoverRenderer{
		netease: netease,
		state:   netease.player,
		picker: kitty.Picker{
			FontSize: kitty.FontSize{Width: 10, Height: 20},
		},
	}

	configs.AppConfig.Theme.ContentMaxWidth = 1350
	configs.AppConfig.Theme.ContentPaddingLeft = 20
	configs.AppConfig.Theme.ContentPaddingRight = 20

	padL, padR, containerW := page.contentContainerBounds(200)
	if padL != 2 || padR != 2 || containerW != 135 {
		t.Fatalf("contentContainerBounds(200) = (%d, %d, %d), want (2, 2, 135)", padL, padR, containerW)
	}

	middle := ansi.Strip(page.renderMiddleSection(netease.App, netease.MustMain(), 200, 22))
	for _, line := range strings.Split(middle, "\n") {
		trimmed := strings.TrimRight(line, " ")
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "  ") {
			t.Fatalf("expected 2-column left padding, got line=%q", trimmed)
		}
		if w := len([]rune(trimmed)); w > 133 {
			// Measure exact display width to confirm containerW (135) - padR (2) limit.
			_ = w
		}
		if runewidthWidth := ansi.StringWidth(trimmed); runewidthWidth > 133 {
			t.Fatalf("rendered line width = %d exceeds max content inner width 133: %q", runewidthWidth, trimmed)
		}
	}
}
