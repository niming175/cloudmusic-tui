package ui

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-musicfox/netease-music/service"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/player"
	"github.com/go-musicfox/go-musicfox/internal/playlist"
	"github.com/go-musicfox/go-musicfox/internal/storage"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/track"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

func TestSongInfoShowsVIPAndCommentCount(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	_, _ = app.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	total := int64(42)
	netease.nowPlayingPage = &NowPlayingPage{
		commentPanel: &commentPanel{loadedSongID: 1, total: &total},
	}
	const title = "测试歌曲 [vip]"
	const artist = "歌手"
	song := structs.Song{
		Id: 1, Name: "测试歌曲", VIP: true,
		Artists: []structs.Artist{{Name: artist}},
	}
	renderer := NewSongInfoRenderer(netease, songInfoTestState{song: song})
	favoriteTotal := int64(1234)
	renderer.favoriteRequest = &song.Id
	renderer.favoriteTotal = &favoriteTotal
	view, _ := renderer.View(app, app.MustMain())
	rows := strings.Split(ansi.Strip(view), "\n")
	artistGap := strings.Repeat(" ", runewidth.StringWidth(title)-runewidth.StringWidth(artist)+2)
	if len(rows) != SongInfoLines ||
		!strings.HasPrefix(rows[0], "  "+title+"  "+strings.TrimSuffix(favoriteIconTop, "⠀⠀")+"1234 "+strings.TrimSuffix(commentIconTop, "⠀ ")+"42") ||
		!strings.HasPrefix(rows[1], "  "+artist+artistGap+favoriteIconBottom+"   "+commentIconBottom) {
		t.Fatalf("unexpected playbar: %q", rows)
	}
	heartCol := runewidth.StringWidth("  "+title+"  ") + 1
	for row := range SongInfoContentLines {
		if got := renderer.HitTest(row, heartCol); got != PlaybarElementHeart {
			t.Fatalf("heart hit on row %d = %v", row, got)
		}
	}

	song.VIP = false
	renderer.state = songInfoTestState{song: song}
	view, _ = renderer.View(app, app.MustMain())
	if strings.Contains(ansi.Strip(view), " [vip]") {
		t.Fatalf("non-VIP track displays badge: %q", view)
	}

	song.VIP = true
	renderer.state = songInfoTestState{song: song}
	_, _ = app.Update(tea.WindowSizeMsg{Width: 63, Height: 24})
	view, _ = renderer.View(app, app.MustMain())
	if !strings.Contains(ansi.Strip(view), "♥ 1234 💬 42") {
		t.Fatalf("compact playbar is missing controls: %q", view)
	}
}

func TestSongInfoHoverDoesNotLeakANSISequences(t *testing.T) {
	app, netease := newFormPageTestApp(t)
	song := structs.Song{
		Id:   1,
		Name: "粗糙",
		Artists: []structs.Artist{
			{Name: "测试歌手"},
		},
	}
	state := songInfoTestState{song: song}
	renderer := NewSongInfoRenderer(netease, state)

	tests := []struct {
		name    string
		hovered PlaybarElement
		want    string
	}{
		{name: "song name", hovered: PlaybarElementSongName, want: song.Name},
		{name: "artist", hovered: PlaybarElementArtist, want: song.Artists[0].Name},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			netease.playbarHoveredElement = tt.hovered
			view, _ := renderer.View(app, app.MustMain())
			plain := ansi.Strip(view)
			if !strings.Contains(plain, tt.want) {
				t.Fatalf("rendered song info does not contain %q: %q", tt.want, plain)
			}
			if strings.Contains(plain, "[38;") || strings.Contains(plain, "[m") {
				t.Fatalf("hover leaked ANSI escape text: %q", plain)
			}
			var textColumn, textRow int
			for rIdx, line := range strings.Split(plain, "\n") {
				if idx := strings.Index(line, tt.want); idx >= 0 {
					textRow = rIdx
					textColumn = runewidth.StringWidth(line[:idx])
					break
				}
			}
			cell := formStyledScreen(view).CellAt(textColumn, textRow)
			if cell == nil {
				t.Fatal("hovered text cell is missing")
			}
			if cell.Style.Underline != ansi.UnderlineNone {
				t.Fatalf("hovered text underline = %v, want none", cell.Style.Underline)
			}
		})
	}
}

func TestSongInfoPaintsDarkerBackgroundOnGlyphs(t *testing.T) {
	app, netease := newFormPageTestApp(t)

	appBg := lipgloss.Color("#1E1E2E")
	theme := style.DefaultDarkTheme()
	theme.AppBackground = style.Highlight{Bg: appBg}
	style.SetStyleSet(style.NewStyleSet(theme))
	t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })

	song := structs.Song{
		Id:      1,
		Name:    "背景测试",
		Artists: []structs.Artist{{Name: "测试歌手"}},
	}
	renderer := NewSongInfoRenderer(netease, songInfoTestState{song: song})
	view, _ := renderer.View(app, app.MustMain())

	plain := ansi.Strip(view)
	textIndex := strings.Index(plain, song.Name)
	if textIndex < 0 {
		t.Fatalf("rendered song info does not contain %q: %q", song.Name, plain)
	}
	textColumn := runewidth.StringWidth(plain[:textIndex])
	cell := formStyledScreen(view).CellAt(textColumn, 0)
	if cell == nil {
		t.Fatal("song name glyph cell is missing")
	}
	if cell.Style.Bg == nil {
		t.Fatalf("song name glyph cell has transparent background; " +
			"cover image would bleed through the text")
	}
	wantBg := lipgloss.Color("#1B1B29")
	if !colorsEqual(cell.Style.Bg, wantBg) {
		t.Fatalf("song name glyph background = %v, want %v", cell.Style.Bg, wantBg)
	}
}

func TestSongInfoFillsEntireRowWithDarkerBackground(t *testing.T) {
	app, netease := newFormPageTestApp(t)

	appBg := lipgloss.Color("#1E1E2E")
	theme := style.DefaultDarkTheme()
	theme.AppBackground = style.Highlight{Bg: appBg}
	style.SetStyleSet(style.NewStyleSet(theme))
	t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })

	song := structs.Song{
		Name:    "测试歌曲",
		Artists: []structs.Artist{{Name: "歌手"}},
	}
	renderer := NewSongInfoRenderer(netease, songInfoTestState{song: song})
	view, _ := renderer.View(app, app.MustMain())

	// Inspect both content rows across full terminal width.
	screen := formStyledScreen(view)
	width := netease.WindowWidth()
	for y := 0; y < SongInfoContentLines; y++ {
		for x := 0; x < width; x++ {
			cell := screen.CellAt(x, y)
			if cell == nil || cell.Width == 0 {
				continue
			}
			if !colorsEqual(cell.Style.Bg, lipgloss.Color("#1B1B29")) {
				t.Fatalf("song-info cell (%d,%d) background = %v, want #1B1B29", x, y, cell.Style.Bg)
			}
		}
	}

	for x := 0; x < width; x++ {
		cell := screen.CellAt(x, SongInfoContentLines)
		if cell == nil || !colorsEqual(cell.Style.Fg, lipgloss.Color("#1B1B29")) || !colorsEqual(cell.Style.Bg, appBg) {
			t.Fatalf("bottom padding cell %d must use the playbar color above the app background: %v", x, cell)
		}
	}
}

func TestProgressPaintsDarkerBackground(t *testing.T) {
	app, netease := newFormPageTestApp(t)

	appBg := lipgloss.Color("#1E1E2E")
	theme := style.DefaultDarkTheme()
	theme.AppBackground = style.Highlight{Bg: appBg}
	style.SetStyleSet(style.NewStyleSet(theme))
	t.Cleanup(func() { style.SetStyleSet(style.DefaultStyleSet()) })

	song := structs.Song{
		Name:     "测试歌曲",
		Duration: 4*time.Minute + 30*time.Second,
	}
	renderer := NewProgressRenderer(netease, progressTestState{song: song, passed: time.Minute})
	view, _ := renderer.View(app, app.MustMain())

	plain := ansi.Strip(view)
	if runewidth.StringWidth(plain) != netease.WindowWidth() {
		t.Fatalf("progress width = %d, want full width %d", runewidth.StringWidth(plain), netease.WindowWidth())
	}
	if plain != strings.Repeat("🮂", netease.WindowWidth()) {
		t.Fatalf("progress view must use upper quarter blocks: %q", plain)
	}

	screen := formStyledScreen(view)
	width := netease.WindowWidth()
	for x := 0; x < width; x++ {
		cell := screen.CellAt(x, 0)
		if cell == nil || cell.Width == 0 {
			continue
		}
		if !colorsEqual(cell.Style.Bg, lipgloss.Color("#1B1B29")) {
			t.Fatalf("progress cell (%d,0) background = %v, want #1B1B29", x, cell.Style.Bg)
		}
	}

	infoRenderer := NewSongInfoRenderer(netease, progressTestState{song: song, passed: time.Minute})
	infoView, _ := infoRenderer.View(app, app.MustMain())
	if strings.Contains(ansi.Strip(infoView), "01:00/04:30") {
		t.Fatalf("footer still displays playback time: %q", ansi.Strip(infoView))
	}
}

type songInfoTestState struct {
	song structs.Song
}

func (s songInfoTestState) CurSong() structs.Song     { return s.song }
func (s songInfoTestState) CurSongIndex() int         { return 0 }
func (s songInfoTestState) PassedTime() time.Duration { return 0 }
func (s songInfoTestState) State() types.State        { return types.Paused }
func (s songInfoTestState) Volume() int               { return 50 }
func (s songInfoTestState) Mode() types.Mode          { return types.PmListLoop }
func (s songInfoTestState) Playlist() []structs.Song  { return []structs.Song{s.song} }

type progressTestState struct {
	song   structs.Song
	passed time.Duration
}

func (s progressTestState) CurSong() structs.Song     { return s.song }
func (s progressTestState) CurSongIndex() int         { return 0 }
func (s progressTestState) PassedTime() time.Duration { return s.passed }
func (s progressTestState) State() types.State        { return types.Playing }
func (s progressTestState) Volume() int               { return 50 }
func (s progressTestState) Mode() types.Mode          { return types.PmListLoop }
func (s progressTestState) Playlist() []structs.Song  { return []structs.Song{s.song} }

func TestClickPlayModeCyclesThroughIntelligentMode(t *testing.T) {
	seed := structs.Song{Id: 101, Name: "心动种子", Duration: 3 * time.Minute}
	rec1 := structs.Song{Id: 201, Name: "心动推荐一", Duration: 3 * time.Minute}
	rec2 := structs.Song{Id: 202, Name: "心动推荐二", Duration: 3 * time.Minute}
	rec3 := structs.Song{Id: 203, Name: "心动续拉三", Duration: 3 * time.Minute}

	prevCfg := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = prevCfg })

	opts := model.DefaultOptions()
	opts.EnableStartup = false
	opts.CenterEverything = true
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
	netease := &Netease{App: app}

	pm := playlist.NewPlaylistManager()
	_ = pm.SetPlayMode(types.PmListLoop)
	_ = pm.Initialize(0, []structs.Song{seed})
	backend := &nowPlayingFakeBackend{state: types.Playing}

	fetchCalls := 0
	netease.player = &Player{
		netease:           netease,
		playlistManager:   pm,
		playingPlaylistID: 99,
		Player:            backend,
		fetchIntelSongsFn: func(songID, playlistID int64) ([]structs.Song, error) {
			fetchCalls++
			if fetchCalls == 1 {
				return []structs.Song{seed, rec1, rec2}, nil
			}
			return []structs.Song{rec2, rec3}, nil
		},
	}
	netease.songInfoRenderer = NewSongInfoRenderer(netease, netease.player)
	eh := NewEventHandler(netease)
	netease.SetEventHandler(eh)

	main := app.MustMain()
	_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_, _ = netease.songInfoRenderer.View(app, main)

	startCol, endCol, ok := netease.songInfoRenderer.ModeBounds()
	if !ok || endCol-startCol < 6 {
		t.Fatalf("expected valid centered ModeBounds, got (%d, %d, %v)", startCol, endCol, ok)
	}
	clickY := main.EffectiveWindowHeight(app) - PlayModeRowOffset
	clickMsg := tea.MouseClickMsg{Button: tea.MouseLeft, X: startCol + 1, Y: clickY}

	// Cycle through PmListLoop -> PmOrdered -> PmSingleLoop -> PmListRandom -> PmInfRandom -> PmIntelligent.
	for _, want := range []types.Mode{
		types.PmOrdered,
		types.PmSingleLoop,
		types.PmListRandom,
		types.PmInfRandom,
		types.PmIntelligent,
	} {
		handled, _, _ := eh.MouseMsgHandle(clickMsg, app)
		if !handled {
			t.Fatalf("expected play mode click handled at (%d,%d) before %v", clickMsg.X, clickMsg.Y, want)
		}
		if got := netease.player.Mode(); got != want {
			t.Fatalf("Mode() after click = %v, want %v", got, want)
		}
	}

	// Wait for async intelligence recommendation queue update keeping seed at index 0.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(netease.player.Playlist()) == 3 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := netease.player.Playlist(); len(got) != 3 || got[0].Id != seed.Id || got[1].Id != rec1.Id || got[2].Id != rec2.Id {
		t.Fatalf("intelligent queue mismatch: %+v", got)
	}

	// Reaching the end of intelligent playlist appends fresh recommendations seamlessly.
	_, _ = netease.player.playlistManager.NextSong(true)
	_, _ = netease.player.playlistManager.NextSong(true)
	if !netease.player.appendIntelligentRecommendations() {
		t.Fatal("expected appendIntelligentRecommendations at end of queue to succeed")
	}
	if got := netease.player.Playlist(); len(got) != 4 || got[3].Id != rec3.Id {
		t.Fatalf("expected deduplicated append rec3, got %+v", got)
	}

	// One more click switches cleanly out of PmIntelligent back to PmListLoop.
	if handled, _, _ := eh.MouseMsgHandle(clickMsg, app); !handled || netease.player.Mode() != types.PmListLoop {
		t.Fatalf("expected click on PmIntelligent to cycle back to PmListLoop, got %v", netease.player.Mode())
	}
}

type footerFakeBackend struct {
	nowPlayingFakeBackend
	volume   int
	seeked   time.Duration
	curMusic player.URLMusic
}

func (f *footerFakeBackend) CurMusic() player.URLMusic { return f.curMusic }
func (f *footerFakeBackend) Seek(d time.Duration)      { f.seeked = d }
func (f *footerFakeBackend) Volume() int               { return f.volume }
func (f *footerFakeBackend) SetVolume(v int)           { f.volume = v }

func TestRestorePlaybackPosition(t *testing.T) {
	backend := &footerFakeBackend{}
	backend.curMusic.Song = structs.Song{Id: 1, Duration: time.Minute}
	p := &Player{Player: backend}
	pos := &storage.PlaybackPosition{SongID: 1, Offset: 30 * time.Second}
	p.resumePosition.Store(pos)
	if !p.restorePosition() || backend.seeked != pos.Offset || p.restorePosition() {
		t.Fatal("expected one seek to the saved position")
	}
	p.resumePosition.Store(pos)
	p.Seek(time.Second)
	if p.restorePosition() || backend.seeked != time.Second {
		t.Fatal("manual seek must take precedence")
	}
	backend.curMusic.Id = 2
	p.resumePosition.Store(pos)
	if p.restorePosition() {
		t.Fatal("unexpected seek on another song")
	}
}

func TestFooterThreeColumnPartitionAndControls(t *testing.T) {
	prevCfg := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	configs.AppConfig.Player.SongLevel = service.Standard
	t.Cleanup(func() { configs.AppConfig = prevCfg })

	app, netease := newFormPageTestApp(t)
	pm := playlist.NewPlaylistManager()
	songs := []structs.Song{
		{Id: 1, Name: strings.Repeat("超长歌曲名", 10), Artists: []structs.Artist{{Name: strings.Repeat("超长歌手", 10)}}, Duration: 4 * time.Minute},
		{Id: 2, Name: "下一首歌", Artists: []structs.Artist{{Name: "歌手二"}}, Duration: 3 * time.Minute},
	}
	_ = pm.SetPlayMode(types.PmListLoop)
	_ = pm.Initialize(0, songs)
	backend := &footerFakeBackend{
		nowPlayingFakeBackend: nowPlayingFakeBackend{state: types.Playing},
		volume:                75,
		curMusic:              player.URLMusic{Song: songs[0]},
	}

	var persisted []service.SongQualityLevel
	netease.persistQualityFn = func(q service.SongQualityLevel) error {
		persisted = append(persisted, q)
		return nil
	}
	netease.trackManager = track.NewManager(track.WithSongQuality(service.Standard))
	netease.player = &Player{
		netease:         netease,
		playlistManager: pm,
		Player:          backend,
	}
	netease.songInfoRenderer = NewSongInfoRenderer(netease, netease.player)
	netease.progressRenderer = NewProgressRenderer(netease, netease.player)
	eh := NewEventHandler(netease)
	netease.SetEventHandler(eh)

	main := app.MustMain()
	_, _ = app.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	progView, progLines := netease.progressRenderer.View(app, main)
	infoView, infoLines := netease.songInfoRenderer.View(app, main)

	if progLines != ProgressBarLines || infoLines != SongInfoLines {
		t.Fatalf("unexpected footer lines: prog=%d, info=%d", progLines, infoLines)
	}
	if plain := ansi.Strip(progView); plain != strings.Repeat("🮂", 90) {
		t.Fatalf("progress row does not span the full window: %q", plain)
	}

	infoRows := strings.Split(ansi.Strip(infoView), "\n")
	if len(infoRows) != SongInfoLines {
		t.Fatalf("content rows = %d, want %d", len(infoRows), SongInfoLines)
	}
	for i, row := range infoRows[:SongInfoContentLines] {
		if w := runewidth.StringWidth(row); w != 90 {
			t.Fatalf("content row %d width = %d, want 90", i, w)
		}
		if !strings.HasPrefix(row, "  ") || !strings.HasSuffix(row, "  ") {
			t.Fatalf("content row %d does not have two columns of padding: %q", i, row)
		}
	}

	if infoRows[SongInfoContentLines] != strings.Repeat("▀", 90) {
		t.Fatalf("bottom padding row must use upper half blocks: %q", infoRows[SongInfoContentLines])
	}

	// The 17-column button group is centered, with gaps of two and three columns.
	const controlsStart = (90 - 17) / 2
	const controlsEnd = controlsStart + 17
	for _, control := range []struct {
		top, bottom string
		element     PlaybarElement
		column      int
	}{
		{prevIconTop, prevIconBottom, PlaybarElementPrev, controlsStart},
		{pauseIconTop, pauseIconBottom, PlaybarElementState, controlsStart + 6},
		{nextIconTop, nextIconBottom, PlaybarElementNext, controlsStart + 13},
	} {
		top := strings.Index(infoRows[0], control.top)
		bottom := strings.Index(infoRows[1], control.bottom)
		if top < 0 || bottom < 0 {
			t.Fatalf("missing point pattern for playbar control %v", control.element)
		}
		col := runewidth.StringWidth(infoRows[0][:top])
		if col != control.column || col != runewidth.StringWidth(infoRows[1][:bottom]) ||
			netease.songInfoRenderer.HitTest(0, col) != control.element ||
			netease.songInfoRenderer.HitTest(1, col) != control.element {
			t.Fatalf("misaligned rows or hitboxes for playbar control %v", control.element)
		}
	}

	modeStart, modeEnd, ok := netease.songInfoRenderer.ModeBounds()
	if !ok || modeEnd > controlsStart {
		t.Fatalf("playback mode must appear to the left of the centered buttons: [%d,%d)", modeStart, modeEnd)
	}
	for _, box := range netease.songInfoRenderer.hitBoxes {
		switch box.element {
		case PlaybarElementHeart, PlaybarElementSongName, PlaybarElementArtist:
			if box.startCol < 2 || box.endCol > modeStart {
				t.Fatalf("left element outside its content column: %+v", box)
			}
		case PlaybarElementPrev, PlaybarElementState, PlaybarElementNext:
			if box.startCol < controlsStart || box.endCol > controlsEnd {
				t.Fatalf("center element outside its content column: %+v", box)
			}
		case PlaybarElementQuality, PlaybarElementMute:
			if box.startCol < controlsEnd || box.endCol > 88 {
				t.Fatalf("right element outside its content column: %+v", box)
			}
		}
	}

	findHit := func(el PlaybarElement) (footerHitBox, bool) {
		for _, box := range netease.songInfoRenderer.hitBoxes {
			if box.element == el {
				return box, true
			}
		}
		return footerHitBox{}, false
	}

	contentRow0 := main.EffectiveWindowHeight(app) - PlayModeRowOffset
	paddingRow := contentRow0 + SongInfoContentLines
	if handled, _, _ := eh.handlePlayerBarClick(tea.MouseClickMsg{Button: tea.MouseLeft, X: 2, Y: paddingRow}, app, main); handled {
		t.Fatal("bottom padding handled a playbar click")
	}

	// Click quality switcher -> cycles Standard -> Higher.
	qBox, ok := findHit(PlaybarElementQuality)
	if !ok {
		t.Fatal("missing PlaybarElementQuality hitbox")
	}
	if handled, _, _ := eh.MouseMsgHandle(tea.MouseClickMsg{Button: tea.MouseLeft, X: qBox.startCol, Y: contentRow0}, app); !handled {
		t.Fatal("quality click was not handled")
	}
	if configs.AppConfig.Player.SongLevel != service.Higher {
		t.Fatalf("SongLevel after click = %q, want %q", configs.AppConfig.Player.SongLevel, service.Higher)
	}
	if len(persisted) != 1 || persisted[0] != service.Higher {
		t.Fatalf("persisted quality = %+v, want [higher]", persisted)
	}

	// Click mute toggle twice -> 0 then restores 75.
	mBox, ok := findHit(PlaybarElementMute)
	if !ok {
		t.Fatal("missing PlaybarElementMute hitbox")
	}
	if handled, _, _ := eh.MouseMsgHandle(tea.MouseClickMsg{Button: tea.MouseLeft, X: mBox.startCol, Y: contentRow0}, app); !handled {
		t.Fatal("mute click was not handled")
	}
	if !netease.player.IsMuted() || netease.player.Volume() != 0 {
		t.Fatalf("after mute: muted=%v volume=%d, want true / 0", netease.player.IsMuted(), netease.player.Volume())
	}
	if handled, _, _ := eh.MouseMsgHandle(tea.MouseClickMsg{Button: tea.MouseLeft, X: mBox.startCol, Y: contentRow0}, app); !handled {
		t.Fatal("unmute click was not handled")
	}
	if netease.player.IsMuted() || netease.player.Volume() != 75 {
		t.Fatalf("after unmute: muted=%v volume=%d, want false / 75", netease.player.IsMuted(), netease.player.Volume())
	}

	// Click play/pause -> pauses.
	sBox, ok := findHit(PlaybarElementState)
	if !ok {
		t.Fatal("missing PlaybarElementState hitbox")
	}
	if handled, _, _ := eh.MouseMsgHandle(tea.MouseClickMsg{Button: tea.MouseLeft, X: sBox.startCol, Y: contentRow0 + 1}, app); !handled {
		t.Fatal("state toggle click was not handled")
	}
	if netease.player.State() != types.Paused {
		t.Fatalf("player state = %v, want Paused", netease.player.State())
	}

	progRow := main.EffectiveWindowHeight(app) - ProgressBarRowOffset
	for _, tc := range []struct {
		x    int
		want time.Duration
	}{
		{0, 0},
		{23, 61 * time.Second},
		{89, 237 * time.Second},
	} {
		if handled, _, _ := eh.MouseMsgHandle(tea.MouseClickMsg{Button: tea.MouseLeft, X: tc.x, Y: progRow}, app); !handled {
			t.Fatalf("progress seek click at column %d was not handled", tc.x)
		}
		if backend.seeked != tc.want {
			t.Fatalf("seek at column %d = %v, want %v", tc.x, backend.seeked, tc.want)
		}
	}
}
