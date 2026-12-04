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
)

const (
	ptNowPlaying         model.PageType = "now_playing"
	nowPlayingLyricLines                = 8
)

type tickNowPlayingMsg struct{}

// NowPlayingPage renders a pure playback view without the top menu/song list,
// showing the album cover on the left, song metadata header + lyrics on the
// right, and the playback bar + progress bar + status bar at the bottom.
type NowPlayingPage struct {
	netease        *Netease
	bigTitleKey    string
	bigTitleStyled []string
	commentPanel   *commentPanel

	loadMoreHovered bool
	loadMoreBox     commentLoadMoreBox
}

// NewNowPlayingPage creates a new NowPlayingPage bound to netease.
func NewNowPlayingPage(netease *Netease) *NowPlayingPage {
	return &NowPlayingPage{
		netease:      netease,
		commentPanel: newCommentPanel(netease),
	}
}

func (p *NowPlayingPage) clearAvatars() {
	if p != nil && p.netease != nil && p.netease.coverRenderer != nil {
		p.netease.coverRenderer.ClearAvatarGrid()
	}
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

	case tea.FocusMsg:
		if p.netease.coverRenderer != nil {
			p.netease.coverRenderer.Update(m, a)
		}
		return p, a.RerenderCmd(false)

	case tea.KeyPressMsg:
		if p.netease.eventHandler != nil {
			if op, ok := p.netease.eventHandler.keyToOperateMap[m.String()]; ok {
				switch op {
				case keybindings.OpGoBack, keybindings.OpToggleNowPlaying:
					p.clearAvatars()
					return main, a.RerenderCmd(true)
				case keybindings.OpPlayOrToggle, keybindings.OpToggle:
					p.toggleCurrentPlayback()
					return p, nil
				case keybindings.OpMoveUp:
					if p.commentPanel != nil && p.commentPanel.scrollBy(-1) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case keybindings.OpMoveDown:
					if p.commentPanel != nil && p.commentPanel.scrollBy(1) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case keybindings.OpPageUp:
					if p.commentPanel != nil && p.commentPanel.scrollPage(-1) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case keybindings.OpPageDown:
					if p.commentPanel != nil && p.commentPanel.scrollPage(1) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case keybindings.OpEnter:
					if p.commentPanel != nil && p.commentPanel.canLoadMoreAtBottom() && p.commentPanel.loadMore() {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case keybindings.OpCurPlaylist,
					keybindings.OpAlbumOfPlayingSong,
					keybindings.OpArtistOfPlayingSong,
					keybindings.OpOpenSimiSongsOfPlayingSong,
					keybindings.OpAddPlayingToUserPlaylist,
					keybindings.OpRemovePlayingFromUserPlaylist:
					_, newPage, cmd := p.netease.eventHandler.handle(op)
					p.clearAvatars()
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
		if p.commentPanel != nil {
			switch m.String() {
			case "up":
				if p.commentPanel.scrollBy(-1) {
					return p, a.RerenderCmd(false)
				}
			case "down":
				if p.commentPanel.scrollBy(1) {
					return p, a.RerenderCmd(false)
				}
			case "pgup":
				if p.commentPanel.scrollPage(-1) {
					return p, a.RerenderCmd(false)
				}
			case "pgdown":
				if p.commentPanel.scrollPage(1) {
					return p, a.RerenderCmd(false)
				}
			case "enter":
				if p.commentPanel.canLoadMoreAtBottom() && p.commentPanel.loadMore() {
					return p, a.RerenderCmd(false)
				}
			}
		}
		return p, nil

	case tea.MouseMsg:
		mouse := m.Mouse()
		var leaveLoadMore bool
		switch m.(type) {
		case tea.MouseWheelMsg:
			if p.commentPanel != nil {
				switch mouse.Button {
				case tea.MouseWheelUp:
					if p.commentPanel.scrollBy(-3) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				case tea.MouseWheelDown:
					if p.commentPanel.scrollBy(3) {
						return p, a.RerenderCmd(false)
					}
					return p, nil
				}
			}
			return p, nil
		case tea.MouseClickMsg:
			if mouse.Button == tea.MouseLeft && p.loadMoreBox.hit(mouse.X, mouse.Y) && p.commentPanel != nil {
				if p.commentPanel.loadMore() {
					p.loadMoreHovered = false
					return p, tea.Batch(a.SetMousePointer("default"), a.RerenderCmd(false))
				}
				return p, nil
			}
		case tea.MouseMotionMsg:
			if p.loadMoreBox.hit(mouse.X, mouse.Y) && p.commentPanel != nil {
				pointerCmd := a.SetMousePointer("pointer")
				if !p.loadMoreHovered || p.netease.playbarHoveredElement != PlaybarElementNone {
					p.loadMoreHovered = true
					p.netease.playbarHoveredElement = PlaybarElementNone
					return p, tea.Batch(pointerCmd, a.RerenderCmd(false))
				}
				return p, pointerCmd
			}
			leaveLoadMore = p.loadMoreHovered
			p.loadMoreHovered = false
		}
		if p.netease.eventHandler != nil {
			handled, newPage, cmd := p.netease.eventHandler.MouseMsgHandle(m, a)
			if leaveLoadMore {
				if !handled {
					cmd = tea.Batch(cmd, a.SetMousePointer("default"))
				}
				cmd = tea.Batch(cmd, a.RerenderCmd(false))
			}
			if newPage != nil {
				return newPage, cmd
			}
			return p, cmd
		}
		if leaveLoadMore {
			return p, tea.Batch(a.SetMousePointer("default"), a.RerenderCmd(false))
		}
		return p, nil

	case tickNowPlayingMsg:
		return p, nil
	}

	return p, nil
}

func (p *NowPlayingPage) toggleCurrentPlayback() {
	p.netease.toggleCurrentPlayback()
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
	var bottomStatusH int
	var bottomStatusView string

	if sb := main.StatusBar(); sb != nil {
		if main.StatusBarPosition() == model.StatusBarBottom {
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
	bottomPlaybar := layout.JoinVertical(lipgloss.Left, progressView, songInfoView)
	bottomPlaybarH := lipgloss.Height(bottomPlaybar)

	targetBodyH := h - bottomStatusH
	middleH := max(1, targetBodyH-bottomPlaybarH)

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

func (p *NowPlayingPage) contentContainerBounds(w int) (containerStartCol, padLeftCols, padRightCols, containerW int) {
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
	containerStartCol = max(0, (w-containerW)/2)
	return containerStartCol, padLeftCols, padRightCols, containerW
}

func (p *NowPlayingPage) contentTopMarginRows() int {
	cellH := 20
	if p.netease != nil && p.netease.coverRenderer != nil {
		_, cellH = p.netease.coverRenderer.cellPixelSize()
	}
	padTopPx := 20
	if configs.AppConfig != nil {
		padTopPx = configs.AppConfig.Theme.ContentPaddingTop
	}
	if padTopPx <= 0 {
		return 0
	}
	return max(1, (padTopPx+cellH/2)/cellH)
}

func (p *NowPlayingPage) renderMiddleSection(a *model.App, _ *model.Main, w, h int) string {
	const (
		coverGap          = 3 // 3 spaces between cover and metadata/lyrics
		minCommentReserve = 4 // 至少为下方评论区预留空间（间隔 + 评论面板）
	)
	topMarginRows := p.contentTopMarginRows()
	containerStartCol, padLeftCols, padRightCols, containerW := p.contentContainerBounds(w)
	innerStartCol := containerStartCol + padLeftCols
	containerEndCol := containerStartCol + containerW
	coverBaseCol0 := innerStartCol

	var coverCols, coverRows int
	if p.netease.coverRenderer != nil && p.netease.coverRenderer.IsEnabled() {
		maxCoverCols := containerW - padLeftCols - coverGap - MinLyricWidth - padRightCols
		coverSpaceH := max(1, h-topMarginRows)
		if h >= 22 {
			coverSpaceH = max(MinSpaceHeight, h-topMarginRows-minCommentReserve)
		}
		if maxCoverCols > 0 && coverSpaceH >= MinSpaceHeight {
			coverCols, coverRows = p.netease.coverRenderer.fixedSquareDimensionsForSpace(coverSpaceH, maxCoverCols)
		}
	}

	var coverCol0, rightCol0 int
	if coverCols > 0 {
		coverCol0 = coverBaseCol0
		rightCol0 = coverCol0 + coverCols + coverGap
	} else {
		rightCol0 = innerStartCol
	}
	rightWidth := max(MinLyricWidth, containerEndCol-rightCol0-padRightCols)

	maxRightH := max(1, h-topMarginRows)
	if h >= 22 {
		maxRightH = max(nowPlayingCoverRows, h-topMarginRows-minCommentReserve)
	}
	targetBlockH := coverRows
	if targetBlockH <= 0 {
		targetBlockH = min(nowPlayingCoverRows, maxRightH)
	}
	rightLines := p.buildRightBlockLines(rightWidth, targetBlockH)
	rows := make([]string, h)
	rightTop := min(topMarginRows, max(0, h-1))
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

	topSectionBottom := rightTop + len(rightLines)
	if coverCols > 0 && coverRows > 0 {
		coverBoxBottom := rightTop + coverRows
		if coverBoxBottom > topSectionBottom {
			topSectionBottom = coverBoxBottom
		}
	}

	p.loadMoreBox = commentLoadMoreBox{}
	if p.commentPanel != nil && p.netease != nil && p.netease.player != nil {
		commentTop := topSectionBottom + 1
		if availRows := h - commentTop; availRows >= commentAvatarRows {
			commentLines, box := p.commentPanel.renderLines(a, p.netease.player.CurSong(), innerStartCol, containerW-padLeftCols-padRightCols, availRows, p.loadMoreHovered)
			if box.visible {
				box.y += commentTop
				p.loadMoreBox = box
			}
			for i, line := range commentLines {
				rowIdx := commentTop + i
				if rowIdx >= 0 && rowIdx < h && line != "" {
					rows[rowIdx] = line
				}
			}
		}
	}

	middle := strings.Join(rows, "\n")
	if coverCols > 0 && coverRows > 0 && p.netease.coverRenderer != nil {
		coverTop := min(topMarginRows, max(0, h-coverRows))
		if gridCover, ok := p.netease.coverRenderer.PrepareGridCoverWithBoundsAllowStopped(a, coverCol0, coverCols, coverRows); ok {
			middle = overlayGridCover(middle, gridCover, coverTop, h, w)
		} else {
			middle = overlayGridCover(middle, buildCoverPlaceholder(coverCol0, coverCols, coverRows), coverTop, h, w)
		}
	}
	return middle
}

func buildCoverPlaceholder(coverCol0, cols, rows int) GridCover {
	rowText := lipgloss.NewStyle().Background(lipgloss.Color("#D8D8D8")).Render(strings.Repeat(" ", cols))
	gridRows := make([]string, rows)
	for i := range gridRows {
		gridRows[i] = rowText
	}
	return GridCover{
		StartCol: coverCol0,
		Cols:     cols,
		Rows:     rows,
		RowsText: gridRows,
	}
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
		lyricLines = p.netease.lyricRenderer.PrepareLinesForWidth(maxWidth, nowPlayingLyricLines)
	}
	if len(lyricLines) > maxHeight {
		lyricLines = lyricLines[:maxHeight]
	}

	alias := strings.TrimSpace(song.Alias)
	reservedMetaRows := 2 // subtitle/alias placeholder row + album/artist/source line
	targetLyricsRows := max(nowPlayingLyricLines, len(lyricLines))
	maxTitleRows := max(1, maxHeight-reservedMetaRows-targetLyricsRows-1)

	var lines []string
	if maxHeight >= 12 && maxWidth >= 24 {
		lines = append(lines, p.renderTitleLines(song.Name, maxWidth, maxTitleRows, titleStyle)...)
	} else {
		lines = append(lines, titleStyle.Render(runewidth.Truncate(song.Name, maxWidth, "...")))
	}
	if alias != "" {
		lines = append(lines, metaStyle.Render(runewidth.Truncate(alias, maxWidth, "...")))
	} else {
		lines = append(lines, "")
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
	for len(lyricLines) < nowPlayingLyricLines && maxHeight >= nowPlayingLyricLines+len(lines)+1 {
		lyricLines = append(lyricLines, "")
	}
	if len(lines)+len(lyricLines) > maxHeight && len(lyricLines) > 0 {
		keep := max(0, maxHeight-len(lines))
		lyricLines = lyricLines[:keep]
	}
	gapRows := max(0, maxHeight-len(lines)-len(lyricLines))
	for range gapRows {
		lines = append(lines, "")
	}
	lines = append(lines, lyricLines...)
	if len(lines) > maxHeight {
		lines = lines[:maxHeight]
	}
	return lines
}
