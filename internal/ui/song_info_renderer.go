package ui

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/utils/likelist"
	"github.com/go-musicfox/netease-music/service"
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

	cachedView        string
	cachedLines       int
	cachedSongId      int64
	cachedPassedSec   int
	cachedDurationSec int
	cachedState       types.State
	cachedVolume      int
	cachedMuted       bool
	cachedMode        types.Mode
	cachedQuality     service.SongQualityLevel
	cachedLike        bool
	cachedWidth       int
	cachedHover       PlaybarElement
	cachedStyleGen    uint64
	hitBoxes          []footerHitBox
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

// View renders the song information component.
func (r *SongInfoRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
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
		passedSec      = int(r.state.PassedTime().Seconds())
		durationSec    = int(song.Duration.Seconds())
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

	var isLike bool
	if song.Id > 0 {
		isLike = likelist.IsLikeSong(song.Id)
	}

	// Output caching: skip full rebuild when nothing changed.
	styleGen := style.StyleGeneration()
	if song.Id == r.cachedSongId && passedSec == r.cachedPassedSec && durationSec == r.cachedDurationSec &&
		state == r.cachedState && volume == r.cachedVolume && muted == r.cachedMuted &&
		mode == r.cachedMode && quality == r.cachedQuality && isLike == r.cachedLike &&
		width == r.cachedWidth && hoveredElement == r.cachedHover &&
		styleGen == r.cachedStyleGen && r.cachedView != "" {
		return r.cachedView, r.cachedLines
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

	segmentBg := configs.ResolveBackground(nil)
	renderSegment := func(segment Segment) string {
		s := lipgloss.NewStyle().
			Foreground(segment.color).
			Underline(segment.underline).
			Bold(segment.bold)
		if segmentBg != nil {
			s = s.Background(segmentBg)
		}
		return s.Render(segment.text)
	}
	fillSpaces := func(count int) string {
		if count <= 0 {
			return ""
		}
		return style.CurrentStyleSet().AppBackground.Render(strings.Repeat(" ", count))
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

	leftMax := width / 3
	centerMax := width / 3
	rightMax := width - leftMax - centerMax

	hasSong := song.Id > 0 || r.state.CurSongIndex() < len(r.state.Playlist())

	// ---- Row 0: Left = Heart + SongName | Center = Controls | Right = Quality + Mute ----
	var leftRow0 []Segment
	if hasSong {
		if song.Id > 0 {
			heartColor := heartUnlikedColor
			if isLike {
				heartColor = heartLikedColor
			}
			heartBold := hoveredElement == PlaybarElementHeart
			if heartBold && !isLike {
				heartColor = primaryColor
			}
			leftRow0 = append(leftRow0,
				Segment{text: "♥", color: heartColor, bold: heartBold, element: PlaybarElementHeart},
				Segment{text: " ", color: artistColor},
			)
		}
		songColor := primaryColor
		songBold := hoveredElement == PlaybarElementSongName
		leftRow0 = append(leftRow0, Segment{
			text:    song.Name,
			color:   songColor,
			bold:    songBold,
			element: PlaybarElementSongName,
		})
	}
	leftRow0 = fitSegments(leftRow0, leftMax)

	modeText := fmt.Sprintf("[%s]", mode.Name())
	modeFg := modeColor
	if hoveredElement == PlaybarElementMode {
		modeFg = primaryColor
	}
	prevFg := artistColor
	if hoveredElement == PlaybarElementPrev {
		prevFg = primaryColor
	}
	stateText := "▶"
	stateFg := pausedColor
	if state == types.Playing {
		stateText = "❚❚"
		stateFg = playingColor
	}
	if hoveredElement == PlaybarElementState {
		stateFg = primaryColor
	}
	nextFg := artistColor
	if hoveredElement == PlaybarElementNext {
		nextFg = primaryColor
	}

	gap := "  "
	if centerMax < 22 {
		gap = " "
	}
	centerRow0 := []Segment{
		{text: modeText, color: modeFg, bold: hoveredElement == PlaybarElementMode, element: PlaybarElementMode},
		{text: gap, color: artistColor},
		{text: "|◀", color: prevFg, bold: hoveredElement == PlaybarElementPrev, element: PlaybarElementPrev},
		{text: gap, color: artistColor},
		{text: stateText, color: stateFg, bold: hoveredElement == PlaybarElementState, element: PlaybarElementState},
		{text: gap, color: artistColor},
		{text: "▶|", color: nextFg, bold: hoveredElement == PlaybarElementNext, element: PlaybarElementNext},
	}
	if segmentsWidth(centerRow0) > centerMax {
		// Compact fallback on narrow terminals: drop mode badge first so playback buttons remain usable.
		centerRow0 = []Segment{
			{text: "|◀", color: prevFg, bold: hoveredElement == PlaybarElementPrev, element: PlaybarElementPrev},
			{text: gap, color: artistColor},
			{text: stateText, color: stateFg, bold: hoveredElement == PlaybarElementState, element: PlaybarElementState},
			{text: gap, color: artistColor},
			{text: "▶|", color: nextFg, bold: hoveredElement == PlaybarElementNext, element: PlaybarElementNext},
		}
	}
	centerRow0 = fitSegments(centerRow0, centerMax)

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

	// ---- Row 1: Left = Artist | Center = Time | Right = Empty ----
	var leftRow1 []Segment
	if hasSong {
		artistFg := artistColor
		if hoveredElement == PlaybarElementArtist {
			artistFg = primaryColor
		}
		leftRow1 = fitSegments([]Segment{
			{text: artistsString(song), color: artistFg, bold: hoveredElement == PlaybarElementArtist, element: PlaybarElementArtist},
		}, leftMax)
	}

	var centerRow1 []Segment
	if durationSec > 0 {
		displaySec := min(passedSec, durationSec)
		var times string
		if durationSec/60 >= ProgressLongDurationThreshold {
			times = fmt.Sprintf("%03d:%02d/%03d:%02d", displaySec/60, displaySec%60, durationSec/60, durationSec%60)
		} else {
			times = fmt.Sprintf("%02d:%02d/%02d:%02d", displaySec/60, displaySec%60, durationSec/60, durationSec%60)
		}
		centerRow1 = fitSegments([]Segment{
			{text: times, color: primaryColor},
		}, centerMax)
	}

	var hitBoxes []footerHitBox
	renderThreeColumns := func(rowIdx int, leftSegs, centerSegs, rightSegs []Segment) string {
		var row strings.Builder
		writeSegs := func(startCol int, segs []Segment) {
			col := startCol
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

		leftW := segmentsWidth(leftSegs)
		writeSegs(0, leftSegs)
		row.WriteString(fillSpaces(leftMax - leftW))

		centerW := segmentsWidth(centerSegs)
		cPadL := (centerMax - centerW) / 2
		cPadR := centerMax - centerW - cPadL
		row.WriteString(fillSpaces(cPadL))
		writeSegs(leftMax+cPadL, centerSegs)
		row.WriteString(fillSpaces(cPadR))

		rightW := segmentsWidth(rightSegs)
		rPadL := rightMax - rightW
		row.WriteString(fillSpaces(rPadL))
		writeSegs(leftMax+centerMax+rPadL, rightSegs)

		return row.String()
	}

	lines = SongInfoLines
	row0Str := renderThreeColumns(0, leftRow0, centerRow0, rightRow0)
	row1Str := renderThreeColumns(1, leftRow1, centerRow1, nil)

	// Store output cache
	r.hitBoxes = hitBoxes
	r.cachedView = row0Str + "\n" + row1Str
	r.cachedLines = lines
	r.cachedSongId = song.Id
	r.cachedPassedSec = passedSec
	r.cachedDurationSec = durationSec
	r.cachedState = state
	r.cachedVolume = volume
	r.cachedMuted = muted
	r.cachedMode = mode
	r.cachedQuality = quality
	r.cachedLike = isLike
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
