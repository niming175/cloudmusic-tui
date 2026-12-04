package ui

import (
	"context"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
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
	upVolCount  int
	dnVolCount  int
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
func (f *nowPlayingFakeBackend) UpVolume()                      { f.upVolCount++ }
func (f *nowPlayingFakeBackend) DownVolume()                    { f.dnVolCount++ }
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
	netease.nowPlayingPage.commentPanel.fetchPageFn = func(int64, int, int64) (structs.CommentPage, error) {
		return structs.CommentPage{}, nil
	}

	configs.AppConfig.Main.Lyric.Lines = 5
	configs.AppConfig.Theme.ContentMaxWidth = 1350
	configs.AppConfig.Theme.ContentPaddingTop = 20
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
	cols, rows := cr.fixedSquareDimensionsForSpace(max(1, middleH), 120-2-3-MinLyricWidth-2)
	if cols <= 0 || rows <= 0 {
		t.Fatalf("unexpected cover dimensions: %dx%d", cols, rows)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(song), cols, rows); err != nil {
		t.Fatalf("default cover fallback failed: %v", err)
	}

	plain := ansi.Strip(page.View(netease.App))
	if !strings.Contains(plain, "▀") && !strings.Contains(plain, "▄") {
		t.Fatalf("NowPlayingPage.View missing default halfblock cover\ngot:\n%s", plain)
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

	cols, rows := cr.fixedSquareDimensionsForSpace(25, 135-2-3-MinLyricWidth-2)
	if cols != 32 || rows != 16 {
		t.Fatalf("cover dims got %dx%d, want 32x16", cols, rows)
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
	// Width 150, containerW 135 -> containerStartCol=(150-135)/2=7, innerStartCol=7+2=9.
	gridCover, ok := cr.PrepareGridCoverWithBounds(netease.App, 9, cols, rows)
	if !ok || len(gridCover.RowsText) == 0 {
		t.Fatalf("expected prepared gridCover, got ok=%v", ok)
	}
	firstCoverRowPlain := ansi.Strip(gridCover.RowsText[0])
	coverTopLineIdx := -1
	for i, line := range strings.Split(plain, "\n") {
		if idx := strings.Index(line, firstCoverRowPlain); idx >= 0 {
			coverTopLineIdx = i
			if idx != 9 {
				t.Fatalf("centered container cover offset = %d, want 9 (line=%q)", idx, line)
			}
			break
		}
	}
	if coverTopLineIdx < 0 {
		t.Fatalf("halfblock cover first row not found in view:\n%s", plain)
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
		shortTitle := page.renderTitleLines("半壶纱", 100, 8, lipgloss.NewStyle())
		longTitle := page.renderTitleLines("四郎探母-听他言吓得浑身是汗", 70, 8, lipgloss.NewStyle())
		if len(shortTitle) < 4 || len(longTitle) != len(shortTitle) {
			t.Fatalf("expected uniform fixed title height across lengths, short=%d long=%d", len(shortTitle), len(longTitle))
		}
		hasBraille := false
		for _, r := range ansi.Strip(shortTitle[0]) {
			if r >= 0x2800 && r <= 0x28FF {
				hasBraille = true
				break
			}
		}
		if !hasBraille {
			t.Fatalf("expected Braille characters in macOS big title, got %q", shortTitle)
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
		t.Fatalf("expected blank placeholder row beneath title when alias is empty (albumIdx=%d): %q", albumIdx, blockLines)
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

	containerStartCol, padL, padR, containerW := page.contentContainerBounds(200)
	if containerStartCol != 32 || padL != 2 || padR != 2 || containerW != 135 {
		t.Fatalf("contentContainerBounds(200) = (%d, %d, %d, %d), want (32, 2, 2, 135)", containerStartCol, padL, padR, containerW)
	}

	innerPrefix := strings.Repeat(" ", containerStartCol+padL)
	maxEndCol := containerStartCol + containerW - padR
	middle := ansi.Strip(page.renderMiddleSection(netease.App, netease.MustMain(), 200, 22))
	for _, line := range strings.Split(middle, "\n") {
		trimmed := strings.TrimRight(line, " ")
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, innerPrefix) {
			t.Fatalf("expected %d-column centered container+left padding, got line=%q", len(innerPrefix), trimmed)
		}
		if runewidthWidth := ansi.StringWidth(trimmed); runewidthWidth > maxEndCol {
			t.Fatalf("rendered line end col = %d exceeds centered max end col %d: %q", runewidthWidth, maxEndCol, trimmed)
		}
	}
}

func TestNewCommentsFromJson(t *testing.T) {
	hotJSON := []byte(`{
		"code": 200,
		"more": true,
		"total": 123,
		"hotComments": [
			{"commentId": 101, "content": "经典老歌\n真好听", "time": 1700000000000, "timeStr": "2023-11-14", "likedCount": 12345, "user": {"userId": 7, "nickname": "音乐旅人", "avatarUrl": "https://example.com/a.jpg"}}
		],
		"comments": [
			{"commentId": 101, "content": "重复的热门评论", "timeStr": "2023-11-14", "likedCount": 12345, "user": {"userId": 7, "nickname": "音乐旅人"}},
			{"commentId": 202, "content": "普通评论", "timeStr": "刚刚", "likedCount": 1, "user": {"userId": 8, "nickname": "路人", "avatarUrl": ""}}
		]
	}`)
	page, err := structs.NewCommentPageFromJson(hotJSON, true)
	if err != nil || !page.HasMore || len(page.Comments) != 2 || page.Comments[0].CommentId != 101 || page.Comments[1].CommentId != 202 {
		t.Fatalf("unexpected hotComments+comments page parse: err=%v, page=%+v", err, page)
	}

	if page.Total == nil || *page.Total != 123 {
		t.Fatalf("unexpected comment total: %v", page.Total)
	}

	regularOnlyJSON := []byte(`{
		"code": 200,
		"more": false,
		"hotComments": [],
		"comments": [
			{"commentId": 202, "content": "普通评论", "timeStr": "刚刚", "likedCount": 3, "user": {"userId": 8, "nickname": "路人", "avatarUrl": ""}}
		]
	}`)
	page, err = structs.NewCommentPageFromJson(regularOnlyJSON, false)
	if err != nil || page.HasMore || len(page.Comments) != 1 || page.Comments[0].CommentId != 202 {
		t.Fatalf("unexpected fallback comments parse: err=%v, page=%+v", err, page)
	}
}

func TestNowPlayingPageTopAlignedWithCommentPanels(t *testing.T) {
	song := structs.Song{
		Id:       555,
		Name:     "海阔天空",
		Duration: 5 * time.Minute,
		Album:    structs.Album{Name: "乐与怒"},
		Artists:  []structs.Artist{{Name: "Beyond"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "经典怀旧", backend)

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

	loadedOffsets := make(chan int, 2)
	page.commentPanel.fetchPageFn = func(_ int64, offset int, _ int64) (structs.CommentPage, error) {
		loadedOffsets <- offset
		return structs.CommentPage{
			Comments: []structs.Comment{
				{
					CommentId:  3,
					Content:    "追加的第二页评论内容",
					TimeStr:    "2024-06-01",
					LikedCount: 88,
					User:       structs.User{UserId: 12, Nickname: "新访客"},
				},
			},
			HasMore: false,
		}, nil
	}

	page.commentPanel.loadedSongID = song.Id
	page.commentPanel.hasMore = true
	page.commentPanel.nextOffset = 30
	page.commentPanel.comments = []structs.Comment{
		{
			CommentId:  1,
			Content:    strings.Repeat("百听不厌的经典青春回忆旋律", 12),
			TimeStr:    "2024-05-01",
			LikedCount: 15800,
			User:       structs.User{UserId: 10, Nickname: "听歌少年"},
		},
		{
			CommentId:  2,
			Content:    "第二条短评",
			TimeStr:    "2024-05-02",
			LikedCount: 42,
			User:       structs.User{UserId: 11, Nickname: "晚风"},
		},
		{
			CommentId:  21,
			Content:    "第三条评论内容用于超出可视高度测试滚动浏览功能",
			TimeStr:    "2024-05-03",
			LikedCount: 15,
			User:       structs.User{UserId: 13, Nickname: "夜雨"},
		},
		{
			CommentId:  22,
			Content:    "第四条评论内容用于验证翻页到达底部并展示加载更多按钮",
			TimeStr:    "2024-05-04",
			LikedCount: 9,
			User:       structs.User{UserId: 14, Nickname: "晨光"},
		},
	}

	middleH := 32
	coverCols, coverRows := cr.fixedSquareDimensionsForSpace(middleH-1-4, 135-2-3-MinLyricWidth-2)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(song), coverCols, coverRows); err != nil {
		t.Fatalf("default cover fallback failed: %v", err)
	}

	_, _ = netease.Update(tea.WindowSizeMsg{Width: 140, Height: 38})
	middle := page.renderMiddleSection(netease.App, netease.MustMain(), 140, 32)
	plain := ansi.Strip(middle)
	lines := strings.Split(plain, "\n")
	if len(lines) != 32 {
		t.Fatalf("middle section rows = %d, want 32", len(lines))
	}
	if strings.TrimSpace(lines[0]) != "" {
		t.Fatalf("expected 1 empty top margin row (20px), got row0=%q", lines[0])
	}
	trimmedRow1 := strings.TrimSpace(lines[1])
	if !strings.Contains(trimmedRow1, "▄") && !strings.Contains(trimmedRow1, "▀") {
		t.Fatalf("expected top-aligned cover first row at row 1, got:\n%s", plain)
	}
	if strings.Contains(plain, "╭"+strings.Repeat("─", coverCols)+"╮") {
		t.Fatalf("did not expect cover frame border:\n%s", plain)
	}

	foundHeaderPair := false
	for _, l := range lines {
		if strings.Contains(l, "听歌少年") && strings.Contains(l, "2024-05-01  ♥ 1.6w") {
			foundHeaderPair = true
			break
		}
	}
	if !foundHeaderPair {
		t.Fatalf("expected username left and time/likes right on same line:\n%s", plain)
	}

	// Render full page so scroll bounds reflect actual viewport, then scroll down to load more.
	_ = page.View(netease.App)
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyDown}, netease.App)
	if page.commentPanel.scrollOffset != 1 {
		t.Fatalf("scrollOffset after Down = %d, want 1", page.commentPanel.scrollOffset)
	}
	_, _ = page.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}, netease.App)
	if backend.dnVolCount != 0 || backend.upVolCount != 0 {
		t.Fatalf("mouse wheel unexpectedly adjusted volume: up=%d down=%d", backend.upVolCount, backend.dnVolCount)
	}
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyPgDown}, netease.App)
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyPgDown}, netease.App)
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyPgDown}, netease.App)

	bottomView := ansi.Strip(page.View(netease.App))
	if !strings.Contains(bottomView, "[ 加载更多 ]") || !page.loadMoreBox.visible {
		t.Fatalf("expected load more button visible at bottom (box=%+v):\n%s", page.loadMoreBox, bottomView)
	}
	if !strings.Contains(bottomView, strings.Repeat("─", 20)) {
		t.Fatalf("expected gray divider line between comment panels:\n%s", bottomView)
	}

	// Click the load more button and verify offset=30 fetch appends comment 3.
	_, _ = page.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: page.loadMoreBox.colStart + 1, Y: page.loadMoreBox.y}, netease.App)
	select {
	case off := <-loadedOffsets:
		if off != 30 {
			t.Fatalf("loadMore requested offset = %d, want 30", off)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for loadMore fetch")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		page.commentPanel.mu.Lock()
		n := len(page.commentPanel.comments)
		page.commentPanel.mu.Unlock()
		if n == 5 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Re-render once with newly appended comment so lastTotalRows updates, then scroll to bottom.
	_ = page.View(netease.App)
	_, _ = page.Update(tea.KeyPressMsg{Code: tea.KeyPgDown}, netease.App)
	finalView := ansi.Strip(page.View(netease.App))
	if !strings.Contains(finalView, "追加的第二页评论内容") {
		t.Fatalf("expected appended comment after load more:\n%s", finalView)
	}
}

func TestNowPlayingPageShowsGrayWhitePlaceholderWhileCoverLoading(t *testing.T) {
	song := structs.Song{
		Id:      777,
		Name:    "占位测试曲",
		Artists: []structs.Artist{{Id: 0, Name: "未知歌手"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Playing}
	netease, page := newNowPlayingTestContext(t, song, "我的歌单", backend)

	configs.AppConfig.Main.Lyric.Cover.Show = true
	configs.AppConfig.Main.Lyric.Cover.MinSize = 320
	configs.AppConfig.Main.Lyric.Cover.MaxSize = 500
	netease.coverRenderer = &CoverRenderer{
		netease:          netease,
		state:            netease.player,
		imageCache:       kitty.NewImageCache(4),
		kittySupport:     true,
		picker:           kitty.Picker{FontSize: kitty.FontSize{Width: 10, Height: 20}, Protocol: kitty.ProtocolHalfblocks},
		fetchArtistPicFn: func(int64) string { return "" },
		resolvingSong:    map[int64]bool{777: true},
	}

	rawMiddle := page.renderMiddleSection(netease.App, netease.MustMain(), 140, 30)
	// Width 140, containerW 135 -> containerStartCol=(140-135)/2=2, padLeft=2 -> cover starts at col 4, row 1.
	screen := formStyledScreen(rawMiddle)
	cell := screen.CellAt(4, 1)
	if cell == nil || cell.Style.Bg == nil || !colorsEqual(cell.Style.Bg, lipgloss.Color("#D8D8D8")) {
		t.Fatalf("expected gray-white (#D8D8D8) background placeholder cell at (4, 1), got cell=%+v", cell)
	}
}

func TestNowPlayingPageHidesTopStatusBarButMainKeepsIt(t *testing.T) {
	prevConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = prevConfig })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.StatusBarPosition = model.StatusBarTop
	opts.StatusBar = &model.DefaultStatusBar{}
	opts.MainMenu = &pageLayoutTestMenu{}
	opts.MainMenuTitle = &model.MenuItem{Title: "网易云音乐"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	opts.TeaOptions = []tea.ProgramOption{
		tea.WithContext(ctx),
		tea.WithInput(nil),
		tea.WithOutput(io.Discard),
	}

	app := model.NewApp(opts)
	_ = app.Run()
	_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	netease := &Netease{App: app}
	pm := playlist.NewPlaylistManager()
	_ = pm.Initialize(0, []structs.Song{{Id: 1, Name: "测试歌曲"}})
	netease.player = &Player{
		netease:         netease,
		playlistManager: pm,
		Player:          &nowPlayingFakeBackend{state: types.Playing},
	}
	page := NewNowPlayingPage(netease)
	page.commentPanel.fetchPageFn = func(int64, int, int64) (structs.CommentPage, error) {
		return structs.CommentPage{}, nil
	}

	nowPlayingPlain := ansi.Strip(page.View(app))
	if strings.Contains(nowPlayingPlain, "网易云音乐") || strings.Contains(nowPlayingPlain, "»") {
		t.Fatalf("NowPlayingPage should hide top status bar, got:\n%s", nowPlayingPlain)
	}

	mainPlain := ansi.Strip(app.MustMain().View(app))
	if !strings.Contains(mainPlain, "网易云音乐") {
		t.Fatalf("Main page should still render top status bar after returning, got:\n%s", mainPlain)
	}
}

func TestNowPlayingPageLoadsCoverWhenPlayerStopped(t *testing.T) {
	song := structs.Song{
		Id:       0,
		Name:     "未播放封面测试",
		Duration: 3 * time.Minute,
		Artists:  []structs.Artist{{Name: "测试歌手"}},
	}
	backend := &nowPlayingFakeBackend{state: types.Stopped}
	netease, page := newNowPlayingTestContext(t, song, "本地音乐", backend)

	configs.AppConfig.Main.Lyric.Cover.Show = true
	cr := &CoverRenderer{
		netease:      netease,
		state:        netease.player,
		imageCache:   kitty.NewImageCache(4),
		kittySupport: true,
		picker:       kitty.Picker{Protocol: kitty.ProtocolHalfblocks},
	}
	netease.coverRenderer = cr

	cols, rows := cr.fixedSquareDimensionsForSpace(20, 120-2-3-MinLyricWidth-2)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err := cr.imageCache.GetImage(ctx, getCoverUrl(song), cols, rows); err != nil {
		t.Fatalf("cover cache warmup failed: %v", err)
	}

	plain := ansi.Strip(page.View(netease.App))
	if !strings.Contains(plain, "▀") && !strings.Contains(plain, "▄") {
		t.Fatalf("expected NowPlayingPage to render cover when stopped, got:\n%s", plain)
	}
}

func TestNowPlayingPageEqualHeight16RowsAnd8LyricLines(t *testing.T) {
	var lrcBuilder strings.Builder
	for i := 1; i <= 12; i++ {
		sec := i * 10
		lrcBuilder.WriteByte('[')
		lrcBuilder.WriteByte(byte('0' + (sec/60)/10))
		lrcBuilder.WriteByte(byte('0' + (sec/60)%10))
		lrcBuilder.WriteByte(':')
		lrcBuilder.WriteByte(byte('0' + (sec%60)/10))
		lrcBuilder.WriteByte(byte('0' + (sec%60)%10))
		lrcBuilder.WriteString(".00]第")
		lrcBuilder.WriteByte(byte('A' + i - 1))
		lrcBuilder.WriteString("行歌词内容\n")
	}

	song := structs.Song{
		Id:       888,
		Name:     "等高八行歌词",
		Duration: 3 * time.Minute,
		Album:    structs.Album{Name: "测试专辑"},
		Artists:  []structs.Artist{{Name: "测试歌手"}},
	}
	_, netease := newFormPageTestApp(t)
	pm := playlist.NewPlaylistManager()
	_ = pm.Initialize(0, []structs.Song{song})
	netease.player = &Player{
		netease:         netease,
		playlistManager: pm,
		playingSource:   "测试歌单",
		Player:          &nowPlayingFakeBackend{state: types.Playing},
	}
	ls := lyric.NewService(nowPlayingCustomLyricFetcher{lrc: lrcBuilder.String()}, false, 0, true)
	if err := ls.SetSong(context.Background(), song); err != nil {
		t.Fatalf("SetSong failed: %v", err)
	}
	configs.AppConfig.Main.Lyric.Show = true
	configs.AppConfig.Main.Lyric.Lines = 5
	ls.UpdatePosition(42 * time.Second)
	netease.lyricService = ls
	netease.player.lyricService = ls
	netease.lyricRenderer = NewLyricRenderer(netease, ls, true)
	netease.lyricRenderer.isVisible = true

	page := NewNowPlayingPage(netease)
	block := page.buildRightBlockLines(100, nowPlayingCoverRows)
	if len(block) != 16 {
		t.Fatalf("right block height = %d, want 16 to match fixed cover rows", len(block))
	}

	// Count rendered lyric rows appended at the bottom of the 16-row right block.
	lyricCount := 0
	for _, line := range block {
		if strings.Contains(ansi.Strip(line), "行歌词内容") {
			lyricCount++
		}
	}
	if lyricCount != 8 {
		t.Fatalf("rendered lyric rows = %d, want 8 (block=%q)", lyricCount, block)
	}
}
