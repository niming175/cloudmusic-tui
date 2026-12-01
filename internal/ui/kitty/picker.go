package kitty

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

// ProtocolType identifies the terminal image protocol chosen by Picker.
type ProtocolType int

const (
	ProtocolNone ProtocolType = iota
	ProtocolHalfblocks
	ProtocolSixel
	ProtocolKitty
	ProtocolIterm2
)

// String returns a human-readable protocol name for logging and diagnostics.
func (p ProtocolType) String() string {
	switch p {
	case ProtocolHalfblocks:
		return "halfblocks"
	case ProtocolSixel:
		return "sixel"
	case ProtocolKitty:
		return "kitty"
	case ProtocolIterm2:
		return "iterm2"
	default:
		return "none"
	}
}

// IsGridProtocol reports whether the protocol renders directly inside TUI
// character cells (requiring no external stdout cursor positioning).
func (p ProtocolType) IsGridProtocol() bool {
	return p == ProtocolKitty || p == ProtocolHalfblocks
}

// FontSize stores terminal character cell dimensions in pixels.
type FontSize struct {
	Width  uint16
	Height uint16
}

// Picker holds detected terminal image protocol capabilities.
type Picker struct {
	FontSize        FontSize
	Protocol        ProtocolType
	IsTmux          bool
	TmuxPassthrough bool
}

type capResponseKind int

const (
	capRespKitty capResponseKind = iota
	capRespSixel
	capRespCellSize
	capRespStatus
)

type capResponse struct {
	kind   capResponseKind
	width  uint16
	height uint16
}

type capParseState int

const (
	capStateUnknown capParseState = iota
	capStateCSI
	capStateKitty
)

// capParser incrementally parses terminal capability query responses.
type capParser struct {
	data  strings.Builder
	state capParseState
}

func (p *capParser) restart() {
	p.data.Reset()
	p.state = capStateUnknown
}

func (p *capParser) push(b byte) []capResponse {
	switch p.state {
	case capStateUnknown:
		s := p.data.String()
		if b == 0x1b {
			p.restart()
			return nil
		}
		if s == "_Gi=31" && b == ';' {
			p.state = capStateKitty
		} else if s == "[" {
			p.state = capStateCSI
		}
		p.data.WriteByte(b)

	case capStateCSI:
		s := p.data.String()
		if s == "[0" && b == 'n' {
			p.restart()
			return []capResponse{{kind: capRespStatus}}
		}
		switch b {
		case 'c':
			if strings.HasPrefix(s, "[?") {
				var resps []capResponse
				for part := range strings.SplitSeq(s[2:], ";") {
					if part == "4" {
						resps = append(resps, capResponse{kind: capRespSixel})
					}
				}
				p.restart()
				return resps
			}
			p.restart()
		case 't':
			var cellW, cellH uint16
			parts := strings.Split(s, ";")
			if len(parts) == 3 {
				if h, err1 := strconv.ParseUint(parts[1], 10, 16); err1 == nil {
					if w, err2 := strconv.ParseUint(parts[2], 10, 16); err2 == nil && w > 0 && h > 0 {
						cellW, cellH = uint16(w), uint16(h)
					}
				}
			}
			p.restart()
			return []capResponse{{kind: capRespCellSize, width: cellW, height: cellH}}
		case 0x1b:
			p.restart()
		default:
			p.data.WriteByte(b)
		}

	case capStateKitty:
		if b == '\\' {
			s := p.data.String()
			p.restart()
			if s == "_Gi=31;OK\x1b" {
				return []capResponse{{kind: capRespKitty}}
			}
			return nil
		}
		p.data.WriteByte(b)
	}
	return nil
}

// buildCapabilityQuery builds the terminal capability probe burst, matching
// ratatui-image's Picker::from_query_stdio_with_options.
func buildCapabilityQuery(isTmux, blacklistKitty, blacklistSixel bool) string {
	var start, esc, end string
	if isTmux {
		start, esc, end = "\x1bPtmux;", "\x1b\x1b", "\x1b\\"
	} else {
		start, esc, end = "", "\x1b", ""
	}

	var b strings.Builder
	b.WriteString(start)
	if !blacklistKitty {
		fmt.Fprintf(&b, "%s_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA%s\\", esc, esc)
	}
	if !blacklistSixel {
		fmt.Fprintf(&b, "%s[c", esc)
	}
	fmt.Fprintf(&b, "%s[16t", esc)
	fmt.Fprintf(&b, "%s[5n", esc)
	b.WriteString(end)
	return b.String()
}

var (
	ensureTmuxPaneAllowPassthrough = func() {
		_, _ = tmuxExec(context.Background(), "set", "-p", "allow-passthrough", "on")
	}

	queryTerminalCapabilities = queryStdioCapabilities
)

// detectTmuxFromEnv checks whether the process is running inside tmux (excluding GNU screen).
func detectTmuxFromEnv(getenv func(string) string) bool {
	if getenv("STY") != "" {
		return false
	}
	if getenv("TMUX") != "" {
		return true
	}
	if strings.HasPrefix(getenv("TERM"), "tmux") {
		return true
	}
	return getenv("TERM_PROGRAM") == "tmux"
}

// tmuxOuterHintFromEnv inspects environment hints for outer terminal protocols in tmux.
func tmuxOuterHintFromEnv(getenv func(string) string) ProtocolType {
	if getenv("ITERM_SESSION_ID") != "" || getenv("WEZTERM_EXECUTABLE") != "" {
		return ProtocolIterm2
	}
	return ProtocolNone
}

// iterm2FromEnv checks TERM_PROGRAM / LC_TERMINAL for terminals supporting OSC 1337.
func iterm2FromEnv(getenv func(string) string) ProtocolType {
	tp := getenv("TERM_PROGRAM")
	for _, needle := range []string{
		"iTerm", "WezTerm", "mintty", "vscode",
		"Tabby", "Hyper", "rio", "Bobcat", "WarpTerminal",
	} {
		if strings.Contains(tp, needle) {
			return ProtocolIterm2
		}
	}
	if strings.Contains(getenv("LC_TERMINAL"), "iTerm") {
		return ProtocolIterm2
	}
	return ProtocolNone
}

// DetectPicker probes terminal and tmux capabilities using the ratatui-image
// strategy: enable pane-level tmux passthrough, query stdio when attached to a
// TTY, apply WezTerm/Konsole blacklists, and fall back to env hints or Halfblocks.
func DetectPicker() Picker {
	if os.Getenv("STY") != "" {
		return Picker{
			FontSize: FontSize{Width: 10, Height: 20},
			Protocol: ProtocolHalfblocks,
		}
	}

	isTmux := detectTmuxFromEnv(os.Getenv)
	var tmuxHint ProtocolType
	if isTmux {
		ensureTmuxPaneAllowPassthrough()
		tmuxHint = tmuxOuterHintFromEnv(os.Getenv)
	}

	isWezterm := os.Getenv("WEZTERM_EXECUTABLE") != ""
	isKonsole := os.Getenv("KONSOLE_VERSION") != ""
	blacklistKitty := isWezterm || isKonsole
	blacklistSixel := isWezterm || isKonsole

	proto, fontSize, gotResp := queryTerminalCapabilities(isTmux, blacklistKitty, blacklistSixel)

	if !gotResp {
		if fontSize.Width == 0 || fontSize.Height == 0 {
			fontSize = fontSizeFallback()
		}
		if proto == ProtocolNone {
			proto = fallbackProtocolFromEnv(isTmux, tmuxHint)
		}
	} else {
		if fontSize.Width == 0 || fontSize.Height == 0 {
			fontSize = fontSizeFallback()
		}
		if proto == ProtocolNone {
			if tmuxHint != ProtocolNone {
				proto = tmuxHint
			} else if iterm := iterm2FromEnv(os.Getenv); iterm != ProtocolNone {
				proto = iterm
			} else if isTmux {
				proto = fallbackProtocolFromEnv(true, tmuxHint)
			}
		}
	}

	if proto == ProtocolNone {
		proto = ProtocolHalfblocks
	}
	if fontSize.Width == 0 || fontSize.Height == 0 {
		fontSize = FontSize{Width: 10, Height: 20}
	}

	return Picker{
		FontSize:        fontSize,
		Protocol:        proto,
		IsTmux:          isTmux,
		TmuxPassthrough: isTmux && (proto == ProtocolKitty || proto == ProtocolIterm2 || proto == ProtocolSixel),
	}
}

func fallbackProtocolFromEnv(isTmux bool, tmuxHint ProtocolType) ProtocolType {
	if isTmux {
		if tmuxHint != ProtocolNone {
			return tmuxHint
		}
		if detectDirectTerminalSupport(os.Getenv) && tmuxAllowPassthroughEnabled() {
			return ProtocolKitty
		}
		if m := tmuxSessionEnv(); m != nil {
			if detectDirectTerminalSupport(func(k string) string { return m[k] }) && tmuxAllowPassthroughEnabled() {
				return ProtocolKitty
			}
		}
		return ProtocolHalfblocks
	}

	if detectDirectTerminalSupport(os.Getenv) && os.Getenv("WEZTERM_EXECUTABLE") == "" && os.Getenv("KONSOLE_VERSION") == "" {
		return ProtocolKitty
	}
	if iterm := iterm2FromEnv(os.Getenv); iterm != ProtocolNone {
		return iterm
	}
	return ProtocolHalfblocks
}

func interpretCapResponses(resps []capResponse) (ProtocolType, FontSize) {
	var proto ProtocolType
	var fs FontSize
	for _, r := range resps {
		switch r.kind {
		case capRespKitty:
			proto = ProtocolKitty
		case capRespSixel:
			if proto == ProtocolNone {
				proto = ProtocolSixel
			}
		case capRespCellSize:
			if r.width > 0 && r.height > 0 {
				fs = FontSize{Width: r.width, Height: r.height}
			}
		}
	}
	return proto, fs
}

func queryStdioCapabilities(isTmux, blacklistKitty, blacklistSixel bool) (ProtocolType, FontSize, bool) {
	inFd := int(os.Stdin.Fd())
	outFd := int(os.Stdout.Fd())
	if !term.IsTerminal(inFd) || !term.IsTerminal(outFd) {
		return ProtocolNone, FontSize{}, false
	}

	oldState, err := term.MakeRaw(inFd)
	if err != nil {
		return ProtocolNone, FontSize{}, false
	}
	defer func() { _ = term.Restore(inFd, oldState) }()

	query := buildCapabilityQuery(isTmux, blacklistKitty, blacklistSixel)
	if _, err := os.Stdout.WriteString(query); err != nil {
		return ProtocolNone, FontSize{}, false
	}

	var parser capParser
	var resps []capResponse
	deadline := time.Now().Add(400 * time.Millisecond)
	var buf [64]byte

	for time.Now().Before(deadline) {
		remaining := time.Until(deadline)
		ready, err := pollStdinReady(inFd, remaining)
		if err != nil || !ready {
			break
		}
		n, err := os.Stdin.Read(buf[:])
		if err != nil || n <= 0 {
			break
		}
		done := false
		for _, b := range buf[:n] {
			parsed := parser.push(b)
			for _, r := range parsed {
				if r.kind == capRespStatus {
					done = true
				} else {
					resps = append(resps, r)
				}
			}
		}
		if done {
			break
		}
	}

	if len(resps) == 0 {
		return ProtocolNone, FontSize{}, false
	}
	proto, fs := interpretCapResponses(resps)
	return proto, fs, true
}
