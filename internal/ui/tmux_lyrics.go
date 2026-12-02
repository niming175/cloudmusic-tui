package ui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"strconv"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/anhoder/foxful-cli/style"
	"github.com/anhoder/foxful-cli/util"
	"github.com/mattn/go-runewidth"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
	"github.com/go-musicfox/go-musicfox/internal/ui/kitty"
)

type tmuxCommandRunner func(ctx context.Context, args ...string) ([]byte, error)

type tmuxOptionBackup struct {
	captured      bool
	hadSession    bool
	sessionValue  string
	baseEffective string
}

// tmuxLyricsController dynamically renders the active lyric line into the
// runtime tmux status bar (status-right or status-left) for the current
// session without modifying ~/.tmux.conf, restoring the original status bar
// when paused, stopped, or closed.
type tmuxLyricsController struct {
	cfg          configs.TmuxLyricsConfig
	inTmux       bool
	tmuxPane     string
	runTmux      tmuxCommandRunner
	primaryHexFn func() string

	mu              sync.Mutex
	closed          bool
	lastSent        string
	hasSent         bool
	pendingText     string
	pendingDisplayW int
	hasPending      bool
	notifyCh        chan struct{}
	doneCh          chan struct{}
	started         bool

	sessionID     string
	statusBackup  tmuxOptionBackup
	lengthBackup  tmuxOptionBackup
	activeApplied bool
}

func newTmuxLyricsController(cfg configs.TmuxLyricsConfig) *tmuxLyricsController {
	inTmux := os.Getenv("TMUX") != ""
	tmuxPane := os.Getenv("TMUX_PANE")
	return newTmuxLyricsControllerWithDeps(cfg, inTmux, tmuxPane, kitty.RunTmuxCommand)
}

func newTmuxLyricsControllerWithDeps(cfg configs.TmuxLyricsConfig, inTmux bool, tmuxPane string, runner tmuxCommandRunner) *tmuxLyricsController {
	if runner == nil {
		runner = kitty.RunTmuxCommand
	}
	return &tmuxLyricsController{
		cfg:          cfg,
		inTmux:       inTmux,
		tmuxPane:     tmuxPane,
		runTmux:      runner,
		primaryHexFn: resolveThemePrimaryHex,
		notifyCh:     make(chan struct{}, 1),
		doneCh:       make(chan struct{}),
	}
}

func (c *tmuxLyricsController) isEnabled() bool {
	return c != nil && c.cfg.Enable && c.inTmux
}

// Update queues a runtime tmux status update when the formatted status segment
// actually changes; unchanged frames return without invoking tmux.
func (c *tmuxLyricsController) Update(state types.State, songName, lyricText string) {
	if !c.isEnabled() {
		return
	}
	next, displayW := c.formatStatusSegment(state, songName, lyricText)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.hasSent && !c.hasPending && c.lastSent == next {
		c.mu.Unlock()
		return
	}
	if c.hasPending && c.pendingText == next {
		c.mu.Unlock()
		return
	}
	c.pendingText = next
	c.pendingDisplayW = displayW
	c.hasPending = true
	if !c.started {
		c.started = true
		go c.workerLoop()
	}
	c.mu.Unlock()

	select {
	case c.notifyCh <- struct{}{}:
	default:
	}
}

// Close stops the background worker and restores any runtime tmux status
// options that were modified during this session.
func (c *tmuxLyricsController) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		started := c.started
		done := c.doneCh
		c.mu.Unlock()
		if started {
			<-done
		}
		return
	}
	c.closed = true
	started := c.started
	done := c.doneCh
	c.mu.Unlock()

	if started {
		select {
		case c.notifyCh <- struct{}{}:
		default:
		}
		<-done
	}

	c.restore()
}

func (c *tmuxLyricsController) workerLoop() {
	defer close(c.doneCh)
	for {
		<-c.notifyCh

		for {
			c.mu.Lock()
			closed := c.closed
			if closed || !c.hasPending {
				c.mu.Unlock()
				if closed {
					return
				}
				break
			}
			text := c.pendingText
			displayW := c.pendingDisplayW
			c.hasPending = false
			c.mu.Unlock()

			c.applySegment(text, displayW)

			c.mu.Lock()
			c.lastSent = text
			c.hasSent = true
			c.mu.Unlock()
		}
	}
}

func (c *tmuxLyricsController) formatStatusSegment(state types.State, songName, lyricText string) (segment string, displayWidth int) {
	switch state {
	case types.Playing:
	case types.Paused:
		if c.cfg.HideOnPause {
			return "", 0
		}
	default:
		return "", 0
	}

	raw := sanitizeSingleLineLyric(lyricText)
	if raw == "" {
		raw = sanitizeSingleLineLyric(songName)
	}
	if raw == "" {
		return "", 0
	}

	maxW := max(4, c.cfg.EffectiveMaxWidth())
	truncated := runewidth.Truncate(raw, maxW, "...")
	displayWidth = runewidth.StringWidth(truncated)
	escaped := escapeTmuxFormat(truncated)

	var fgHex string
	if c.primaryHexFn != nil {
		fgHex = c.primaryHexFn()
	}
	if fgHex != "" {
		return fmt.Sprintf("#[fg=%s]%s#[fg=default]", fgHex, escaped), displayWidth
	}
	return escaped, displayWidth
}

func resolveThemePrimaryHex() string {
	for _, c := range []color.Color{
		style.CurrentStyleSet().Prompt.GetForeground(),
		style.CurrentStyleSet().Title.GetForeground(),
		util.GetPrimaryColor(),
	} {
		if hex, ok := colorToHex(c); ok {
			return hex
		}
	}
	return ""
}

func colorToHex(c color.Color) (string, bool) {
	if c == nil {
		return "", false
	}
	if _, noColor := c.(lipgloss.NoColor); noColor {
		return "", false
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return "", false
	}
	return fmt.Sprintf("#%02X%02X%02X", uint8(r>>8), uint8(g>>8), uint8(b>>8)), true
}

func sanitizeSingleLineLyric(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Collapse multi-line translated lyrics onto a single space-separated line.
	lines := strings.FieldsFunc(s, func(r rune) bool {
		return r == '\n' || r == '\r'
	})
	var parts []string
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	joined := strings.Join(parts, " · ")
	joined = strings.ReplaceAll(joined, "\t", " ")
	return strings.TrimSpace(joined)
}

// escapeTmuxFormat escapes literal '#' characters so lyric content cannot
// trigger tmux format expansion or #(...) shell execution.
func escapeTmuxFormat(s string) string {
	return strings.ReplaceAll(s, "#", "##")
}

func (c *tmuxLyricsController) statusOptionNames() (optName, lenOptName string, defaultLen int) {
	if c.cfg.EffectivePosition() == "left" {
		return "status-left", "status-left-length", 10
	}
	return "status-right", "status-right-length", 40
}

func (c *tmuxLyricsController) ensureSessionAndBackups() bool {
	if c.sessionID == "" {
		args := []string{"display-message", "-p"}
		if c.tmuxPane != "" {
			args = append(args, "-t", c.tmuxPane)
		}
		args = append(args, "#{session_id}")
		out, err := c.runTmux(context.Background(), args...)
		if err != nil {
			return false
		}
		sid := strings.TrimSpace(string(out))
		if sid == "" {
			return false
		}
		c.sessionID = sid
	}

	optName, lenOptName, _ := c.statusOptionNames()
	if !c.statusBackup.captured {
		c.statusBackup = c.captureOptionBackup(c.sessionID, optName)
	}
	if !c.lengthBackup.captured {
		c.lengthBackup = c.captureOptionBackup(c.sessionID, lenOptName)
	}
	return c.statusBackup.captured
}

func (c *tmuxLyricsController) captureOptionBackup(sessionID, optName string) tmuxOptionBackup {
	var backup tmuxOptionBackup
	if out, err := c.runTmux(context.Background(), "show-options", "-t", sessionID, "-q", "-v", optName); err == nil {
		val := strings.TrimRight(string(out), "\r\n")
		if val != "" {
			backup.hadSession = true
			backup.sessionValue = val
			backup.baseEffective = val
			backup.captured = true
			return backup
		}
	}
	if out, err := c.runTmux(context.Background(), "show-options", "-g", "-q", "-v", optName); err == nil {
		backup.baseEffective = strings.TrimRight(string(out), "\r\n")
	}
	backup.captured = true
	return backup
}

func (c *tmuxLyricsController) applySegment(segment string, segDisplayW int) {
	if segment == "" {
		c.restore()
		return
	}
	if !c.ensureSessionAndBackups() {
		return
	}

	optName, lenOptName, defaultLen := c.statusOptionNames()
	baseTemplate := c.statusBackup.baseEffective
	var combined string
	switch {
	case baseTemplate == "":
		combined = segment
	case c.cfg.EffectivePosition() == "left":
		combined = baseTemplate + " " + segment
	default:
		combined = segment + " " + baseTemplate
	}

	baseLen := defaultLen
	if parsed, err := strconv.Atoi(strings.TrimSpace(c.lengthBackup.baseEffective)); err == nil && parsed > 0 {
		baseLen = parsed
	}
	targetLen := baseLen + segDisplayW + 2

	_, _ = c.runTmux(context.Background(), "set-option", "-t", c.sessionID, lenOptName, strconv.Itoa(targetLen))
	_, _ = c.runTmux(context.Background(), "set-option", "-t", c.sessionID, optName, combined)
	_, _ = c.runTmux(context.Background(), "refresh-client", "-S")
	c.activeApplied = true
}

func (c *tmuxLyricsController) restore() {
	if c == nil || !c.activeApplied || c.sessionID == "" {
		return
	}
	optName, lenOptName, _ := c.statusOptionNames()
	c.restoreOption(c.sessionID, optName, c.statusBackup)
	c.restoreOption(c.sessionID, lenOptName, c.lengthBackup)
	_, _ = c.runTmux(context.Background(), "refresh-client", "-S")
	c.activeApplied = false
}

func (c *tmuxLyricsController) restoreOption(sessionID, optName string, backup tmuxOptionBackup) {
	if !backup.captured {
		return
	}
	if backup.hadSession {
		_, _ = c.runTmux(context.Background(), "set-option", "-t", sessionID, optName, backup.sessionValue)
		return
	}
	_, _ = c.runTmux(context.Background(), "set-option", "-t", sessionID, "-q", "-u", optName)
}
