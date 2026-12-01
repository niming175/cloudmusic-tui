package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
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
