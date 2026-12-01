package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/layout"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/keybindings"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

const ptNowPlaying model.PageType = "now_playing"

type tickNowPlayingMsg struct{}

// NowPlayingPage renders a pure playback view without the top menu/song list,
// showing the album cover on the left, song metadata header + lyrics on the
// right, and the playback bar + progress bar + status bar at the bottom.
type NowPlayingPage struct {
	netease        *Netease
	bigTitleKey    string
	bigTitleStyled []string
}

// NewNowPlayingPage creates a new NowPlayingPage bound to netease.
func NewNowPlayingPage(netease *Netease) *NowPlayingPage {
	return &NowPlayingPage{netease: netease}
}

func (p *NowPlayingPage) IgnoreQuitKeyMsg(_ tea.KeyMsg) bool {
	return false
}

func (p *NowPlayingPage) Type() model.PageType {
	return ptNowPlaying
}

func (p *NowPlayingPage) Msg() tea.Msg {
	return tickNowPlayingMsg{}
}

func (p *NowPlayingPage) Init(a *model.App) tea.Cmd {
	return a.Tick(time.Nanosecond)
}

func (p *NowPlayingPage) Update(msg tea.Msg, a *model.App) (model.Page, tea.Cmd) {
	main := p.netease.MustMain()

	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		if main != nil {
			main.Update(m, a)
		}
		if p.netease.coverRenderer != nil {
			p.netease.coverRenderer.Update(m, a)
		}
		return p, a.RerenderCmd(true)

	case tea.KeyPressMsg:
		if p.netease.eventHandler != nil {
			if op, ok := p.netease.eventHandler.keyToOperateMap[m.String()]; ok {
				switch op {
				case keybindings.OpGoBack, keybindings.OpToggleNowPlaying:
					return main, a.RerenderCmd(true)
				case keybindings.OpPlayOrToggle, keybindings.OpToggle:
					p.toggleCurrentPlayback()
					return p, nil
				case keybindings.OpCurPlaylist,
					keybindings.OpAlbumOfPlayingSong,
					keybindings.OpArtistOfPlayingSong,
					keybindings.OpOpenSimiSongsOfPlayingSong,
					keybindings.OpAddPlayingToUserPlaylist,
					keybindings.OpRemovePlayingFromUserPlaylist:
					_, newPage, cmd := p.netease.eventHandler.handle(op)
					if newPage != nil {
						return newPage, cmd
					}
					return main, tea.Batch(a.RerenderCmd(true), cmd)
				default:
					_, newPage, cmd := p.netease.eventHandler.handle(op)
					if newPage != nil && newPage != main {
						return newPage, cmd
					}
					return p, cmd
				}
			}
		}
		return p, nil

	case tea.MouseMsg:
		if p.netease.eventHandler != nil {
			_, newPage, cmd := p.netease.eventHandler.MouseMsgHandle(m, a)
			if newPage != nil && newPage != main {
				return newPage, cmd
			}
			return p, cmd
		}
		return p, nil

	case tickNowPlayingMsg:
		return p, nil
	}

	return p, nil
}

func (p *NowPlayingPage) toggleCurrentPlayback() {
	player := p.netease.player
	if player == nil || player.CurSongIndex() >= len(player.Playlist()) {
		return
	}
	switch player.State() {
	case types.Paused:
		player.Resume()
	case types.Playing:
		player.Pause()
	case types.Stopped:
		player.StartPlay()
	}
}

func (p *NowPlayingPage) View(a *model.App) string {
	w, h := a.WindowWidth(), a.WindowHeight()
	if w <= 0 || h <= 0 {
		return ""
	}
	main := p.netease.MustMain()
	if main == nil {
		return ""
	}

	var sections []string
	var topStatusH, bottomStatusH int
	var bottomStatusView string

	if sb := main.StatusBar(); sb != nil {
		switch main.StatusBarPosition() {
		case model.StatusBarTop:
			topView := sb.View(a, main)
			topStatusH = lipgloss.Height(topView)
			sections = append(sections, topView)
		case model.StatusBarBottom:
			bottomStatusView = sb.View(a, main)
			bottomStatusH = lipgloss.Height(bottomStatusView)
		}
	}

	var songInfoView, progressView string
	if p.netease.songInfoRenderer != nil {
		songInfoView, _ = p.netease.songInfoRenderer.View(a, main)
	}
	if p.netease.progressRenderer != nil {
		progressView, _ = p.netease.progressRenderer.View(a, main)
	}
	bottomPlaybar := layout.JoinVertical(lipgloss.Left, songInfoView, progressView)
	bottomPlaybarH := lipgloss.Height(bottomPlaybar)

	targetBodyH := h - bottomStatusH
	middleH := max(1, targetBodyH-topStatusH-bottomPlaybarH)

	middleView := p.renderMiddleSection(a, main, w, middleH)
	sections = append(sections, middleView, bottomPlaybar)

	body := layout.JoinVertical(lipgloss.Left, sections...)
	bodyLines := strings.Split(body, "\n")
	if len(bodyLines) > targetBodyH {
		body = strings.Join(bodyLines[:targetBodyH], "\n")
	}

	var content string
	if bottomStatusView != "" {
		content = lipgloss.JoinVertical(lipgloss.Left, body, bottomStatusView)
	} else {
		content = body
	}
	return model.RenderAppBackground(content, w)
}

func (p *NowPlayingPage) contentContainerBounds(w int) (padLeftCols, padRightCols, containerW int) {
	cellW := 10
	if p.netease != nil && p.netease.coverRenderer != nil {
		cellW, _ = p.netease.coverRenderer.cellPixelSize()
	}
	var maxWidthPx, padLeftPx, padRightPx int
	if configs.AppConfig != nil {
		maxWidthPx = configs.AppConfig.Theme.ContentMaxWidth
		padLeftPx = configs.AppConfig.Theme.ContentPaddingLeft
		padRightPx = configs.AppConfig.Theme.ContentPaddingRight
	}
	if padLeftPx > 0 {
		padLeftCols = max(1, (padLeftPx+cellW/2)/cellW)
	}
	if padRightPx > 0 {
		padRightCols = max(1, (padRightPx+cellW/2)/cellW)
	}
	containerW = w
	if maxWidthPx > 0 {
		if maxCols := (maxWidthPx + cellW/2) / cellW; maxCols > 0 {
			minUseful := MinCoverCols + 4 + MinLyricWidth + padLeftCols + padRightCols
			containerW = min(w, max(minUseful, maxCols))
		}
	}
	return padLeftCols, padRightCols, containerW
}

func (p *NowPlayingPage) renderMiddleSection(a *model.App, _ *model.Main, w, h int) string {
	const coverGap = 4 // right frame border + 3 spaces before metadata/lyrics
	padLeftCols, padRightCols, containerW := p.contentContainerBounds(w)
	coverBaseCol0 := padLeftCols + 1

	var coverCols, coverRows int
	if p.netease.coverRenderer != nil && p.netease.coverRenderer.IsEnabled() {
		maxCoverCols := containerW - coverBaseCol0 - coverGap - MinLyricWidth - padRightCols
		if maxCoverCols > 0 {
			coverCols, coverRows = p.netease.coverRenderer.dimensionsForSpaceWithMaxCols(max(1, h-2), maxCoverCols)
		}
	}

	var coverCol0, rightCol0 int
	if coverCols > 0 {
		coverCol0 = coverBaseCol0
		rightCol0 = coverCol0 + coverCols + coverGap
	} else {
		rightCol0 = padLeftCols
	}
	rightWidth := max(MinLyricWidth, containerW-rightCol0-padRightCols)

	rightLines := p.buildRightBlockLines(rightWidth, h)
	rows := make([]string, h)
	rightTop := max(0, (h-len(rightLines))/2)
	for i, line := range rightLines {
		rowIdx := rightTop + i
		if rowIdx < 0 || rowIdx >= h {
			continue
		}
		if line == "" {
			continue
		}
		rows[rowIdx] = strings.Repeat(" ", rightCol0) + line
	}

	middle := strings.Join(rows, "\n")
	if coverCols > 0 && coverRows > 0 && p.netease.coverRenderer != nil {
		if gridCover, ok := p.netease.coverRenderer.PrepareGridCoverWithBounds(a, coverCol0, coverCols, coverRows); ok {
			coverTop := max(0, (h-coverRows)/2)
			middle = overlayGridCover(middle, gridCover, coverTop, h, w)
		}
	}
	return middle
}

func (p *NowPlayingPage) buildRightBlockLines(maxWidth, maxHeight int) []string {
	if p.netease == nil || p.netease.player == nil {
		return []string{styleLyricText(runewidth.Truncate("当前暂无播放，按 i 打开歌单菜单", maxWidth, ""), lyricInactiveColor())}
	}
	song := p.netease.player.CurSong()
	if song.Id == 0 && song.Name == "" {
		return []string{styleLyricText(runewidth.Truncate("当前暂无播放，按 i 打开歌单菜单", maxWidth, ""), lyricInactiveColor())}
	}

	primary := util.GetPrimaryColor()
	bg := style.CurrentStyleSet().AppBackground.GetBackground()

	titleStyle := lipgloss.NewStyle().Foreground(primary).Bold(true)
	metaStyle := lipgloss.NewStyle().Foreground(primary)
	if bg != nil {
		if _, noColor := bg.(lipgloss.NoColor); !noColor {
			titleStyle = titleStyle.Background(bg)
			metaStyle = metaStyle.Background(bg)
		}
	}

	var lyricLines []string
	if p.netease.lyricRenderer != nil {
		lyricLines = p.netease.lyricRenderer.PrepareLinesForWidth(maxWidth, fullLyricLines())
	}

	alias := strings.TrimSpace(song.Alias)
	reservedMetaRows := 2 // blank separator after title + album/artist/source line
	if alias != "" {
		reservedMetaRows++
	}
	if len(lyricLines) > 0 {
		reservedMetaRows++
	}
	maxTitleRows := max(1, maxHeight-reservedMetaRows-len(lyricLines))

	var lines []string
	if maxHeight >= 14 && maxWidth >= 24 {
		lines = append(lines, p.renderTitleLines(song.Name, maxWidth, maxTitleRows, titleStyle)...)
	} else {
		lines = append(lines, titleStyle.Render(runewidth.Truncate(song.Name, maxWidth, "...")))
	}
	lines = append(lines, "")
	if alias != "" {
		lines = append(lines, metaStyle.Render(runewidth.Truncate(alias, maxWidth, "...")))
	}

	album := strings.TrimSpace(song.Album.Name)
	if album == "" {
		album = "未知"
	}
	artist := strings.TrimSpace(song.ArtistName())
	if artist == "" {
		artist = "未知"
	}
	metaLine := fmt.Sprintf("专辑：%s  歌手：%s", album, artist)
	if src := strings.TrimSpace(p.netease.player.PlayingSource()); src != "" {
		metaLine += fmt.Sprintf("  来源：%s", src)
	}
	lines = append(lines, metaStyle.Render(runewidth.Truncate(metaLine, maxWidth, "...")))
	lines = append(lines, "")

	lines = append(lines, lyricLines...)
	return lines
}
