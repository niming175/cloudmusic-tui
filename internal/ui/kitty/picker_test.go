package kitty

import (
	"strings"
	"testing"
)

func TestCapParserResponses(t *testing.T) {
	var p capParser
	stream := "\x1b_Gi=31;OK\x1b\\" +
		"\x1b[?62;4;22c" +
		"\x1b[6;20;10t" +
		"\x1b[0n"

	var resps []capResponse
	done := false
	for i := 0; i < len(stream); i++ {
		for _, r := range p.push(stream[i]) {
			if r.kind == capRespStatus {
				done = true
			} else {
				resps = append(resps, r)
			}
		}
	}

	if !done {
		t.Fatal("expected DSR CSI 0 n status terminator")
	}
	proto, fs := interpretCapResponses(resps)
	if proto != ProtocolKitty {
		t.Fatalf("proto = %v, want kitty", proto)
	}
	if fs.Width != 10 || fs.Height != 20 {
		t.Fatalf("fontSize = %+v, want {10, 20}", fs)
	}
}

func TestCapParserSixelFallback(t *testing.T) {
	var p capParser
	stream := "\x1b[?62;4c\x1b[0n"

	var resps []capResponse
	for i := 0; i < len(stream); i++ {
		for _, r := range p.push(stream[i]) {
			if r.kind != capRespStatus {
				resps = append(resps, r)
			}
		}
	}
	proto, _ := interpretCapResponses(resps)
	if proto != ProtocolSixel {
		t.Fatalf("proto = %v, want sixel", proto)
	}
}

func TestBuildCapabilityQueryTmuxAndBlacklists(t *testing.T) {
	q := buildCapabilityQuery(true, false, false)
	if !strings.HasPrefix(q, "\x1bPtmux;") || !strings.HasSuffix(q, "\x1b\\") {
		t.Fatalf("expected DCS tmux wrapper, got %q", q)
	}
	if !strings.Contains(q, "\x1b\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\x1b\\") {
		t.Fatalf("expected doubled-ESC kitty query, got %q", q)
	}
	if !strings.Contains(q, "\x1b\x1b[c") || !strings.Contains(q, "\x1b\x1b[16t") || !strings.Contains(q, "\x1b\x1b[5n") {
		t.Fatalf("expected DA1, 16t, 5n queries, got %q", q)
	}

	blacklisted := buildCapabilityQuery(false, true, true)
	if strings.Contains(blacklisted, "_Gi=31") || strings.Contains(blacklisted, "[c") {
		t.Fatalf("expected blacklisted kitty/sixel queries to be omitted, got %q", blacklisted)
	}
	if !strings.Contains(blacklisted, "\x1b[16t\x1b[5n") {
		t.Fatalf("expected 16t and 5n queries, got %q", blacklisted)
	}
}

func TestDetectPickerWeztermAndTmux(t *testing.T) {
	origQuery := queryTerminalCapabilities
	origEnsure := ensureTmuxPaneAllowPassthrough
	t.Cleanup(func() {
		queryTerminalCapabilities = origQuery
		ensureTmuxPaneAllowPassthrough = origEnsure
	})

	ensureCalled := false
	ensureTmuxPaneAllowPassthrough = func() { ensureCalled = true }

	clearTerminalEnv(t)
	t.Setenv("TMUX", "/tmp/nonexistent,123,0")
	t.Setenv("TERM", "tmux-256color")
	t.Setenv("WEZTERM_EXECUTABLE", "/usr/bin/wezterm")

	var gotBlacklistedKitty, gotBlacklistedSixel bool
	queryTerminalCapabilities = func(isTmux, bk, bs bool) (ProtocolType, FontSize, bool) {
		gotBlacklistedKitty = bk
		gotBlacklistedSixel = bs
		return ProtocolNone, FontSize{Width: 9, Height: 18}, true
	}

	p := DetectPicker()
	if !ensureCalled {
		t.Fatal("expected tmux allow-passthrough auto-enable to be called")
	}
	if !gotBlacklistedKitty || !gotBlacklistedSixel {
		t.Fatal("expected WezTerm to blacklist Kitty and Sixel queries")
	}
	if p.Protocol != ProtocolIterm2 {
		t.Fatalf("protocol = %v, want iterm2 for WezTerm in tmux", p.Protocol)
	}
	if !p.IsTmux || !p.TmuxPassthrough {
		t.Fatalf("expected IsTmux & TmuxPassthrough true, got %+v", p)
	}
	if p.FontSize.Width != 9 || p.FontSize.Height != 18 {
		t.Fatalf("fontSize = %+v, want {9, 18}", p.FontSize)
	}
}

func TestDetectPickerHalfblocksFallback(t *testing.T) {
	origQuery := queryTerminalCapabilities
	t.Cleanup(func() { queryTerminalCapabilities = origQuery })

	clearTerminalEnv(t)
	t.Setenv("TERM", "xterm-256color")
	queryTerminalCapabilities = func(_, _, _ bool) (ProtocolType, FontSize, bool) {
		return ProtocolNone, FontSize{}, false
	}

	p := DetectPicker()
	if p.Protocol != ProtocolHalfblocks {
		t.Fatalf("protocol = %v, want halfblocks fallback", p.Protocol)
	}
	if !p.Protocol.IsGridProtocol() {
		t.Fatal("halfblocks must report as a grid protocol")
	}
}
