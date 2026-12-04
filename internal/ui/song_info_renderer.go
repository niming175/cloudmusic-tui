package ui

import (
	"fmt"
	"image/color"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/buger/jsonparser"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/netease-music/service"
	neteaseutil "github.com/go-musicfox/netease-music/util"
)

// Pixelarticons heart and message adapted to two rows of terminal Braille.
const (
	favoriteIconTop    = " ⣔⣦⠀⠀"
	favoriteIconBottom = "⠀⠈⠻⠋⠀"
	commentIconTop     = " ⡔⣒⠀ "
	commentIconBottom  = "⠀⠗⠒⠊ "
)

const (
	prevIconTop     = "⢸⢀⡤⣲"
	prevIconBottom  = "⠸⠀⠙⠻"
	playIconTop     = "⠀⣖⢤⡀"
	playIconBottom  = "⠀⠟⠋⠀"
	pauseIconTop    = "⠀⣶⢰⡆"
	pauseIconBottom = "⠀⠿⠸⠇"
	nextIconTop     = "⣖⢤⡀⡇"
	nextIconBottom  = "⠟⠋⠀⠇"
)

type footerHitBox struct {
	row      int
	startCol int
	endCol   int
	element  PlaybarElement
}

type muteStateProvider interface {
	IsMuted() bool
}

// SongInfoRenderer is a dedicated UI component for rendering the current song's information.
type SongInfoRenderer struct {
	netease *Netease
	state   playerRendererState

	fetchFavoriteCount func(int64) *int64
	favoriteMu         sync.Mutex
	favoriteRequest    *int64
	favoriteTotal      *int64

	cachedView      string
	cachedCoverRows [SongInfoContentLines]string
	cachedCoverCols int
	cachedLines     int
	cachedSongId    int64
	cachedState     types.State
	cachedVolume    int
	cachedMuted     bool
	cachedMode      types.Mode
	cachedQuality   service.SongQualityLevel
	cachedLike      bool
	cachedVIP       bool
	cachedFavorites *int64
	cachedComments  *int64
	cachedWidth     int
	cachedHover     PlaybarElement
	cachedStyleGen  uint64
	hitBoxes        []footerHitBox
}

// NewSongInfoRenderer creates a new song info renderer component.
func NewSongInfoRenderer(netease *Netease, state playerRendererState) *SongInfoRenderer {
	return &SongInfoRenderer{
		netease: netease,
		state:   state,
	}
}

// Update handles UI messages.
func (r *SongInfoRenderer) Update(msg tea.Msg, a *model.App) {}

func fetchSongFavoriteCount(songID int64) *int64 {
	const path = "/api/song/red/count"
	data := map[string]string{"songId": fmt.Sprint(songID)}
	status, body, _ := neteaseutil.CreateRequest("POST", "https://interface3.music.163.com/eapi/song/red/count", data,
		&neteaseutil.Options{Crypto: "eapi", Url: path})
	if status != 200 {
		return nil
	}
	count, err := jsonparser.GetInt(body, "data", "count")
	if err != nil || count < 0 {
		return nil
	}
	return &count
}

func (r *SongInfoRenderer) favoriteCountForSong(songID int64) *int64 {
	r.favoriteMu.Lock()
	defer r.favoriteMu.Unlock()

	if songID == 0 {
		r.favoriteRequest, r.favoriteTotal = nil, nil
		return nil
	}
	if r.favoriteRequest != nil && *r.favoriteRequest == songID {
		return r.favoriteTotal
	}
	if r.fetchFavoriteCount == nil {
		return nil
	}

	request := &songID
	r.favoriteRequest, r.favoriteTotal = request, nil
	go func() {
		total := r.fetchFavoriteCount(songID)
		r.favoriteMu.Lock()
		current := r.favoriteRequest == request
		if current {
			r.favoriteTotal = total
		}
		r.favoriteMu.Unlock()
		if current && total != nil {
			r.netease.Rerender(false)
		}
	}()
	return nil
}

// ModeBounds returns the horizontal [startCol, endCol) range of the "[mode]"
// badge from the last rendered SongInfo row.
func (r *SongInfoRenderer) ModeBounds() (startCol, endCol int, ok bool) {
	if r == nil {
		return 0, 0, false
	}
	for _, box := range r.hitBoxes {
		if box.element == PlaybarElementMode && box.endCol > box.startCol {
			return box.startCol, box.endCol, true
		}
	}
	return 0, 0, false
}

// HitTest returns the interactive footer element at (row, col), where row is
// 0-based relative to the first content row of the footer.
func (r *SongInfoRenderer) HitTest(row, col int) PlaybarElement {
	if r == nil {
		return PlaybarElementNone
	}
	for _, box := range r.hitBoxes {
		if box.row == row && col >= box.startCol && col < box.endCol {
			return box.element
		}
	}
	return PlaybarElementNone
}

func playbarBackground() color.Color {
	if bg := configs.AppBackgroundColor(); bg != nil {
		r, g, b, _ := bg.RGBA()
		return color.RGBA{
			R: uint8((r >> 8) * 9 / 10),
			G: uint8((g >> 8) * 9 / 10),
			B: uint8((b >> 8) * 9 / 10),
			A: 0xff,
		}
	}
	if style.HasDarkBackground() {
		return lipgloss.Color("#181818")
	}
	return lipgloss.Color("#E8E8E8")
}

// View renders the song information component.
func (r *SongInfoRenderer) View(a *model.App, main *model.Main) (string, int) {
	return r.view(true)
}

func (r *SongInfoRenderer) view(showCover bool) (view string, lines int) {
	type Segment struct {
		text      string
		color     color.Color
		underline bool
		bold      bool
		element   PlaybarElement
	}

	var (
		song           = r.state.CurSong()
		state          = r.state.State()
		volume         = r.state.Volume()
		mode           = r.state.Mode()
		width          = r.netease.WindowWidth()
		hoveredElement = r.netease.playbarHoveredElement
		quality        = service.Standard
	)
	if configs.AppConfig != nil && configs.AppConfig.Player.SongLevel.IsValid() {
		quality = configs.AppConfig.Player.SongLevel
	}
	muted := volume <= 0
	if mp, ok := r.state.(muteStateProvider); ok {
		muted = mp.IsMuted()
	}

	if width <= 0 {
		return "", SongInfoLines
	}

	hasOnlineSong := song.Id > 0 && !song.UnMatched && song.DjRadioEpisodeId == 0
	var isLike bool
	var favoriteTotal, commentTotal *int64
	if hasOnlineSong {
		isLike = likelist.IsLikeSong(song.Id)
		favoriteTotal = r.favoriteCountForSong(song.Id)
		if page := r.netease.nowPlayingPage; page != nil && page.commentPanel != nil {
			commentTotal = page.commentPanel.totalForSong(song.Id)
		}
	}

	if !hasOnlineSong {
		r.favoriteCountForSong(0)
	}

	var (
		appColors         = configs.GetCurrentAppColors()
		artistColor       = configs.SafeGetForeground(appColors.PlaybarArtist, configs.PlaybarArtistColor)
		modeColor         = configs.SafeGetForeground(appColors.PlaybarMode, configs.PlaybarModeColor)
		volumeColor       = configs.SafeGetForeground(appColors.PlaybarVolume, configs.PlaybarVolumeColor)
		playingColor      = configs.SafeGetForeground(appColors.PlaybarPlaying, configs.PlaybarPlayingColor)
		pausedColor       = configs.SafeGetForeground(appColors.PlaybarPaused, configs.PlaybarPausedColor)
		heartLikedColor   = configs.SafeGetForeground(appColors.PlaybarHeartLiked, configs.PlaybarHeartLikedColor)
		heartUnlikedColor = configs.SafeGetForeground(appColors.PlaybarHeartUnliked, configs.PlaybarHeartUnlikedColor)
		primaryColor      = util.GetPrimaryColor()
		mutedColor        = style.CurrentStyleSet().Muted.GetForeground()
	)
	if mutedColor == nil {
		mutedColor = artistColor
	}

	barBg := playbarBackground()
	background := lipgloss.NewStyle().Background(barBg)
	renderSegment := func(segment Segment) string {
		return background.
			Foreground(segment.color).
			Underline(segment.underline).
			Bold(segment.bold).
			Render(segment.text)
	}
	fillSpaces := func(count int) string {
		if count <= 0 {
			return ""
		}
		return background.Render(strings.Repeat(" ", count))
	}
	segmentsWidth := func(segs []Segment) int {
		total := 0
		for _, seg := range segs {
			total += runewidth.StringWidth(seg.text)
		}
		return total
	}
	fitSegments := func(segs []Segment, maxW int) []Segment {
		if maxW <= 0 {
			return nil
		}
		used := 0
		out := make([]Segment, 0, len(segs))
		for _, seg := range segs {
			if seg.text == "" {
				continue
			}
			remain := maxW - used
			if remain <= 0 {
				break
			}
			w := runewidth.StringWidth(seg.text)
			if w > remain {
				seg.text = truncateWithEllipsis(seg.text, remain)
				w = runewidth.StringWidth(seg.text)
			}
			if w > 0 {
				out = append(out, seg)
				used += w
			}
		}
		return out
	}

	start := min(SongInfoHorizontalPadding/2, width/2)
	contentWidth := width - 2*start
	centerMax := contentWidth / 3
	gap := "  "
	if centerMax < 28 {
		gap = " "
	}
	nextGap := gap + " "
	compactState := "▶"
	if state == types.Playing {
		compactState = "❚❚"
	}
	controlWidth := runewidth.StringWidth(prevIconTop + gap + playIconTop + nextGap + nextIconTop)
	useDotControls := controlWidth <= centerMax
	if !useDotControls {
		controlWidth = min(centerMax, runewidth.StringWidth("|◀"+gap+compactState+nextGap+"▶|"))
	}

	// Center the transport buttons independently of the playback mode label.
	controlsStart := (contentWidth - controlWidth) / 2
	modeText := fmt.Sprintf("[%s]", mode.Name())
	modeWidth := runewidth.StringWidth(modeText) + len(gap)
	showMode := controlsStart-modeWidth >= min(20, centerMax)
	leftMax := controlsStart
	if showMode {
		leftMax -= modeWidth
	}
	centerWidth := controlsStart + controlWidth - leftMax
	rightMax := contentWidth - leftMax - centerWidth
	var coverRows [SongInfoContentLines]string
	coverCols, coverSpace := 0, 0
	if cr := r.netease.coverRenderer; showCover && cr != nil && configs.AppConfig != nil &&
		configs.AppConfig.Main.Lyric.Cover.Show && (song.Id != 0 || song.Name != "") {
		cellW, cellH := cr.cellPixelSize()
		cols := max(1, (SongInfoContentLines*cellH+cellW/2)/cellW)
		if leftMax >= cols+1+16 {
			coverCols, coverSpace = cols, cols+1
			if rows, ok := cr.preparePlaybarCover(song, cols, barBg); ok {
				copy(coverRows[:], rows)
			}
		}
	}

	// Output caching: skip full rebuild when nothing changed.
	styleGen := style.StyleGeneration()
	if song.Id == r.cachedSongId &&
		state == r.cachedState && volume == r.cachedVolume && muted == r.cachedMuted &&
		mode == r.cachedMode && quality == r.cachedQuality && isLike == r.cachedLike &&
		song.VIP == r.cachedVIP && favoriteTotal == r.cachedFavorites && commentTotal == r.cachedComments &&
		width == r.cachedWidth && hoveredElement == r.cachedHover &&
		styleGen == r.cachedStyleGen && coverCols == r.cachedCoverCols &&
		coverRows == r.cachedCoverRows && r.cachedView != "" {
		return r.cachedView, r.cachedLines
	}

	padding := fillSpaces(start)

	hasSong := song.Id > 0 || r.state.CurSongIndex() < len(r.state.Playlist())

	// The left column shows track metadata and a separate engagement group.
	const actionGap = 2
	const vip = " [vip]"
	minTitle := 6
	if song.VIP {
		minTitle = len(vip) + 2
	}
	var leftRow0, actionRow0, actionRow1 []Segment
	titleMax := leftMax - coverSpace
	if hasOnlineSong && titleMax >= minTitle+actionGap+4 {
		heartColor := heartUnlikedColor
		heartHover := hoveredElement == PlaybarElementHeart
		if isLike {
			heartColor = heartLikedColor
		}
		favoriteCount := ""
		if favoriteTotal != nil {
			favoriteCount = formatLikedCount(*favoriteTotal)
		}
		commentCount := "—"
		if commentTotal != nil {
			commentCount = formatLikedCount(*commentTotal)
		}
		separator := Segment{text: " ", color: artistColor}
		heartText := favoriteIconTop
		if favoriteCount != "" {
			heartText = strings.TrimSuffix(heartText, "⠀⠀") + favoriteCount
		}
		heart := Segment{text: heartText, color: heartColor, bold: heartHover, element: PlaybarElementHeart}
		comment := Segment{text: strings.TrimSuffix(commentIconTop, "⠀ ") + commentCount, color: artistColor}
		heartBottomWidth := runewidth.StringWidth(favoriteIconBottom)
		heartWidth := max(runewidth.StringWidth(heart.text), heartBottomWidth)
		heart.text += strings.Repeat(" ", heartWidth-runewidth.StringWidth(heart.text))
		comment.text += strings.Repeat(" ", max(0, runewidth.StringWidth(commentIconBottom)-runewidth.StringWidth(comment.text)))
		actionRow0 = []Segment{heart, separator, comment}

		if segmentsWidth(actionRow0)+actionGap+minTitle <= titleMax {
			heart.text = favoriteIconBottom
			actionRow1 = []Segment{
				heart,
				{text: strings.Repeat(" ", heartWidth-heartBottomWidth+1), color: artistColor},
				{text: commentIconBottom, color: artistColor},
			}
		} else {
			actionRow0[0].text = "♥"
			if favoriteCount != "" {
				actionRow0[0].text += " " + favoriteCount
			}
			actionRow0[2].text = "💬 " + commentCount
			if segmentsWidth(actionRow0)+actionGap+max(minTitle, min(titleMax/2, 8)) > titleMax {
				actionRow0[0].text = "♥"
				actionRow0[2].text = "💬"
			}
		}
		titleMax -= segmentsWidth(actionRow0) + actionGap
	}
	if hasSong {
		title := song.Name
		showVIP := song.VIP && titleMax > len(vip)
		if showVIP {
			title = truncateWithEllipsis(title, titleMax-runewidth.StringWidth(vip))
		}
		leftRow0 = fitSegments([]Segment{{
			text:    title,
			color:   lipgloss.Color("#FFFFFF"),
			bold:    hoveredElement == PlaybarElementSongName,
			element: PlaybarElementSongName,
		}}, titleMax)
		if showVIP {
			leftRow0 = append(leftRow0, Segment{text: vip, color: lipgloss.Color("#FF4040"), bold: true})
		}
	}

	modeFg := modeColor
	if hoveredElement == PlaybarElementMode {
		modeFg = primaryColor
	}
	prevFg := artistColor
	if hoveredElement == PlaybarElementPrev {
		prevFg = primaryColor
	}
	stateTop, stateBottom := playIconTop, playIconBottom
	stateFg := pausedColor
	if state == types.Playing {
		stateTop, stateBottom = pauseIconTop, pauseIconBottom
		stateFg = playingColor
	}
	if hoveredElement == PlaybarElementState {
		stateFg = primaryColor
	}
	nextFg := artistColor
	if hoveredElement == PlaybarElementNext {
		nextFg = primaryColor
	}

	controls := []Segment{
		{text: prevIconTop, color: prevFg, bold: hoveredElement == PlaybarElementPrev, element: PlaybarElementPrev},
		{text: gap, color: artistColor},
		{text: stateTop, color: stateFg, bold: hoveredElement == PlaybarElementState, element: PlaybarElementState},
		{text: nextGap, color: artistColor},
		{text: nextIconTop, color: nextFg, bold: hoveredElement == PlaybarElementNext, element: PlaybarElementNext},
	}
	var centerRow1 []Segment
	if useDotControls {
		centerRow1 = append([]Segment(nil), controls...)
		centerRow1[0].text = prevIconBottom
		centerRow1[2].text = stateBottom
		centerRow1[4].text = nextIconBottom
	} else {
		controls[0].text = "|◀"
		controls[2].text = compactState
		controls[4].text = "▶|"
	}
	centerRow0 := controls
	if showMode {
		centerRow0 = append([]Segment{
			{text: modeText, color: modeFg, bold: hoveredElement == PlaybarElementMode, element: PlaybarElementMode},
			{text: gap, color: artistColor},
		}, controls...)
		if len(centerRow1) > 0 {
			centerRow1 = append([]Segment{{text: strings.Repeat(" ", modeWidth)}}, centerRow1...)
		}
	}
	centerRow0 = fitSegments(centerRow0, centerWidth)

	qualityText := fmt.Sprintf("[%s]", qualityDisplayName(quality))
	qualityFg := modeColor
	if hoveredElement == PlaybarElementQuality {
		qualityFg = primaryColor
	}
	muteText := fmt.Sprintf("[♪ %d%%]", volume)
	muteFg := volumeColor
	if muted {
		muteText = "[× 静音]"
		muteFg = mutedColor
	}
	if hoveredElement == PlaybarElementMute {
		muteFg = primaryColor
	}
	rightRow0 := fitSegments([]Segment{
		{text: qualityText, color: qualityFg, bold: hoveredElement == PlaybarElementQuality, element: PlaybarElementQuality},
		{text: " ", color: artistColor},
		{text: muteText, color: muteFg, bold: hoveredElement == PlaybarElementMute, element: PlaybarElementMute},
	}, rightMax)

	// The second row shows the artist and the bottom of each icon.
	var leftRow1 []Segment
	if hasSong {
		artistFg := artistColor
		if hoveredElement == PlaybarElementArtist {
			artistFg = primaryColor
		}
		leftRow1 = fitSegments([]Segment{
			{text: artistsString(song), color: artistFg, bold: hoveredElement == PlaybarElementArtist, element: PlaybarElementArtist},
		}, titleMax)
	}

	actionStart := max(segmentsWidth(leftRow0), segmentsWidth(leftRow1)) + actionGap
	var hitBoxes []footerHitBox
	renderThreeColumns := func(rowIdx int, leftSegs, actions, centerSegs, rightSegs []Segment) string {
		var row strings.Builder
		row.WriteString(padding)
		writeSegs := func(startCol int, segs []Segment) {
			col := start + startCol
			for _, seg := range segs {
				w := runewidth.StringWidth(seg.text)
				if seg.element != PlaybarElementNone && w > 0 {
					hitBoxes = append(hitBoxes, footerHitBox{
						row:      rowIdx,
						startCol: col,
						endCol:   col + w,
						element:  seg.element,
					})
				}
				row.WriteString(renderSegment(seg))
				col += w
			}
		}

		if coverSpace > 0 {
			if coverRows[rowIdx] != "" {
				row.WriteString(coverRows[rowIdx])
				hitBoxes = append(hitBoxes, footerHitBox{
					row: rowIdx, startCol: start, endCol: start + coverCols, element: PlaybarElementCover,
				})
			} else {
				row.WriteString(fillSpaces(coverCols))
			}
			row.WriteString(fillSpaces(1))
		}
		leftW := coverSpace + segmentsWidth(leftSegs)
		writeSegs(coverSpace, leftSegs)
		if len(actions) > 0 {
			row.WriteString(fillSpaces(coverSpace + actionStart - leftW))
			writeSegs(coverSpace+actionStart, actions)
			leftW = coverSpace + actionStart + segmentsWidth(actions)
		}
		row.WriteString(fillSpaces(leftMax - leftW))

		writeSegs(leftMax, centerSegs)
		row.WriteString(fillSpaces(centerWidth - segmentsWidth(centerSegs)))

		rightW := segmentsWidth(rightSegs)
		rPadL := rightMax - rightW
		row.WriteString(fillSpaces(rPadL))
		writeSegs(leftMax+centerWidth+rPadL, rightSegs)
		row.WriteString(padding)

		return row.String()
	}

	lines = SongInfoLines
	row0Str := renderThreeColumns(0, leftRow0, actionRow0, centerRow0, rightRow0)
	row1Str := renderThreeColumns(1, leftRow1, actionRow1, centerRow1, nil)

	// Store output cache
	r.hitBoxes = hitBoxes
	paddingStyle := lipgloss.NewStyle().Foreground(barBg)
	if appBg := configs.AppBackgroundColor(); appBg != nil {
		paddingStyle = paddingStyle.Background(appBg)
	}
	bottomPadding := paddingStyle.Render(strings.Repeat("▀", width))
	r.cachedView = row0Str + "\n" + row1Str + strings.Repeat("\n"+bottomPadding, PlaybarBottomPadding)
	r.cachedCoverRows = coverRows
	r.cachedCoverCols = coverCols
	r.cachedLines = lines
	r.cachedSongId = song.Id
	r.cachedState = state
	r.cachedVolume = volume
	r.cachedMuted = muted
	r.cachedMode = mode
	r.cachedQuality = quality
	r.cachedLike = isLike
	r.cachedVIP = song.VIP
	r.cachedFavorites = favoriteTotal
	r.cachedComments = commentTotal
	r.cachedWidth = width
	r.cachedHover = hoveredElement
	r.cachedStyleGen = styleGen

	return r.cachedView, r.cachedLines
}

func truncateWithEllipsis(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return runewidth.Truncate(s, 1, "")
	}
	return runewidth.Truncate(s, maxWidth, "…")
}

// artistsString joins the artists' names into a comma-separated string.
func artistsString(song structs.Song) string {
	if len(song.Artists) == 0 {
		return ""
	}
	var b strings.Builder
	for i, v := range song.Artists {
		if i != 0 {
			b.WriteString(",")
		}
		b.WriteString(v.Name)
	}
	return b.String()
}
