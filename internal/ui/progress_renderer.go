package ui

import (
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/model"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"

	"github.com/go-musicfox/go-musicfox/internal/configs"
)

// brailleTwoRowDots renders two horizontal rows of Braille dots within one
// terminal cell (dots 2,3,5,6 -> U+2836 "⠶").
const brailleTwoRowDots = "\u2836"

// ProgressRenderer is a dedicated UI component for rendering the playback progress bar.
type ProgressRenderer struct {
	netease *Netease
	state   playerRendererState

	progressLastWidth float64
	progressRamp      []color.Color

	cachedView     string
	cachedLines    int
	cachedFullSize int
	cachedWidth    int
	cachedMode     progressRenderMode
	cachedAnimSec  int
	cachedStyleGen uint64
}

// NewProgressRenderer creates a new progress bar renderer component.
func NewProgressRenderer(netease *Netease, state playerRendererState) *ProgressRenderer {
	return &ProgressRenderer{
		netease: netease,
		state:   state,
	}
}

// Update handles UI messages.
func (r *ProgressRenderer) Update(msg tea.Msg, a *model.App) {}

func (r *ProgressRenderer) getRenderMode() progressRenderMode {
	if configs.AppConfig.Theme.Progress.RenderMode != "" {
		switch configs.AppConfig.Theme.Progress.RenderMode {
		case "smooth":
			return progressRenderModeSmooth
		case "wave":
			return progressRenderModeWave
		case "glow":
			return progressRenderModeGlow
		}
	}

	return progressRenderModeSmooth
}

// View renders the progress bar component.
func (r *ProgressRenderer) View(a *model.App, main *model.Main) (view string, lines int) {
	song := r.state.CurSong()
	width := r.netease.WindowWidth()
	if width <= 0 {
		return "", ProgressBarLines
	}

	allDuration := int(song.Duration.Seconds())
	passedDuration := int(r.state.PassedTime().Seconds())
	var progress float64
	if allDuration > 0 {
		if passedDuration >= allDuration {
			progress = 1
		} else if passedDuration > 0 {
			progressPct := passedDuration * 100 / allDuration
			progress = float64(progressPct) / 100.0
		}
	}

	fullSize := min(width, max(0, int(math.Round(float64(width)*progress))))
	mode := r.getRenderMode()
	animSec := 0
	if mode != progressRenderModeSmooth && fullSize > 0 {
		animSec = passedDuration
	}

	// Output caching: skip rebuild when nothing changed.
	// styleGen guards against replaying stale-colored output after a theme switch.
	styleGen := style.StyleGeneration()
	if fullSize == r.cachedFullSize && width == r.cachedWidth &&
		mode == r.cachedMode && animSec == r.cachedAnimSec &&
		styleGen == r.cachedStyleGen && r.cachedView != "" {
		return r.cachedView, r.cachedLines
	}

	ss := style.CurrentStyleSet()
	appBg := ss.AppBackground.GetBackground()
	primaryColor := util.GetPrimaryColor()
	mutedColor := ss.Muted.GetForeground()
	if mutedColor == nil {
		mutedColor = lipgloss.Color("#666666")
	}

	var ramp []color.Color
	if fullSize > 0 && (mode == progressRenderModeWave || mode == progressRenderModeGlow) {
		ramp = progressRampForMode(width, fullSize, r.state.PassedTime().Seconds(), mode)
	}

	renderCells := func(count int, fg color.Color) string {
		s := lipgloss.NewStyle().Foreground(fg)
		if appBg != nil {
			s = s.Background(appBg)
		}
		return s.Render(strings.Repeat(brailleTwoRowDots, count))
	}

	var b strings.Builder
	if fullSize > 0 {
		if len(ramp) >= fullSize {
			for i := 0; i < fullSize; i++ {
				b.WriteString(renderCells(1, ramp[i]))
			}
		} else {
			b.WriteString(renderCells(fullSize, primaryColor))
		}
	}
	if unplayed := width - fullSize; unplayed > 0 {
		b.WriteString(renderCells(unplayed, mutedColor))
	}
	view = b.String()

	// Store output cache
	r.cachedView = view
	r.cachedLines = ProgressBarLines
	r.cachedFullSize = fullSize
	r.cachedWidth = width
	r.cachedMode = mode
	r.cachedAnimSec = animSec
	r.cachedStyleGen = styleGen

	return r.cachedView, r.cachedLines
}
