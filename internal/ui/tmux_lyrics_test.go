package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type recordedTmuxCall struct {
	args []string
}

type fakeTmuxServer struct {
	mu             sync.Mutex
	sessionID      string
	sessionOptions map[string]string
	globalOptions  map[string]string
	calls          []recordedTmuxCall
}

func newFakeTmuxServer(sessionID string) *fakeTmuxServer {
	return &fakeTmuxServer{
		sessionID:      sessionID,
		sessionOptions: make(map[string]string),
		globalOptions: map[string]string{
			"status-right":        "%H:%M",
			"status-right-length": "40",
			"status-left":         "[#S] ",
			"status-left-length":  "10",
		},
	}
}

func (f *fakeTmuxServer) run(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	cp := append([]string(nil), args...)
	f.calls = append(f.calls, recordedTmuxCall{args: cp})
	if len(args) == 0 {
		return nil, nil
	}

	switch args[0] {
	case "display-message":
		return []byte(f.sessionID + "\n"), nil
	case "show-options":
		isGlobal := false
		opt := args[len(args)-1]
		for _, a := range args {
			if a == "-g" {
				isGlobal = true
			}
		}
		if isGlobal {
			return []byte(f.globalOptions[opt] + "\n"), nil
		}
		return []byte(f.sessionOptions[opt] + "\n"), nil
	case "set-option":
		unset := false
		for _, a := range args {
			if a == "-u" {
				unset = true
			}
		}
		if unset {
			opt := args[len(args)-1]
			delete(f.sessionOptions, opt)
			return nil, nil
		}
		if len(args) >= 2 {
			opt := args[len(args)-2]
			val := args[len(args)-1]
			f.sessionOptions[opt] = val
		}
		return nil, nil
	case "refresh-client":
		return nil, nil
	default:
		return nil, fmt.Errorf("unexpected tmux command: %v", args)
	}
}

func (f *fakeTmuxServer) callCount(cmd string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, c := range f.calls {
		if len(c.args) > 0 && c.args[0] == cmd {
			count++
		}
	}
	return count
}

func waitForCondition(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

func TestTmuxLyricsDisabledOrOutsideTmuxIsNoop(t *testing.T) {
	srv := newFakeTmuxServer("$1")

	disabled := newTmuxLyricsControllerWithDeps(configs.TmuxLyricsConfig{Enable: false}, true, "%1", srv.run)
	disabled.Update(types.Playing, "Song", "Lyric line")
	disabled.Close()

	outside := newTmuxLyricsControllerWithDeps(configs.TmuxLyricsConfig{Enable: true}, false, "", srv.run)
	outside.Update(types.Playing, "Song", "Lyric line")
	outside.Close()

	if len(srv.calls) != 0 {
		t.Fatalf("expected zero tmux calls when disabled or outside tmux, got %v", srv.calls)
	}
}

func TestTmuxLyricsRightUpdatesEscapesAndRestoresGlobalFallback(t *testing.T) {
	srv := newFakeTmuxServer("$3")
	ctrl := newTmuxLyricsControllerWithDeps(configs.TmuxLyricsConfig{
		Enable:      true,
		Position:    "right",
		MaxWidth:    30,
		HideOnPause: true,
	}, true, "%7", srv.run)

	// Lyric contains '#' (tmux format/shell sequence) and translation newline.
	ctrl.Update(types.Playing, "Track", "#(echo evil) 第一行\n第二行")
	waitForCondition(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return srv.sessionOptions["status-right"] != ""
	})

	srv.mu.Lock()
	gotRight := srv.sessionOptions["status-right"]
	gotLen := srv.sessionOptions["status-right-length"]
	srv.mu.Unlock()

	if !strings.HasPrefix(gotRight, "♪ ##(echo evil) 第一行 · 第二行") || !strings.HasSuffix(gotRight, " %H:%M") {
		t.Fatalf("status-right = %q, want escaped lyric prepended to %%H:%%M", gotRight)
	}
	if strings.Contains(gotRight, " #(echo") || strings.Contains(gotRight, "\n") {
		t.Fatalf("status-right must escape '#' and strip newlines: %q", gotRight)
	}
	if gotLen == "" || gotLen == "40" {
		t.Fatalf("expected status-right-length expanded beyond 40, got %q", gotLen)
	}

	// Identical lyric updates should be debounced without running tmux again.
	beforeCount := srv.callCount("set-option")
	ctrl.Update(types.Playing, "Track", "#(echo evil) 第一行\n第二行")
	ctrl.Update(types.Playing, "Track", "#(echo evil) 第一行\n第二行")
	time.Sleep(20 * time.Millisecond)
	if afterCount := srv.callCount("set-option"); afterCount != beforeCount {
		t.Fatalf("duplicate updates triggered %d extra set-option calls", afterCount-beforeCount)
	}

	// Pausing with HideOnPause=true removes session override cleanly.
	ctrl.Update(types.Paused, "Track", "第一行")
	waitForCondition(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		_, exists := srv.sessionOptions["status-right"]
		return !exists
	})

	ctrl.Close()
	srv.mu.Lock()
	_, rightExists := srv.sessionOptions["status-right"]
	_, lenExists := srv.sessionOptions["status-right-length"]
	srv.mu.Unlock()
	if rightExists || lenExists {
		t.Fatalf("expected session overrides unset on Close(), got %v", srv.sessionOptions)
	}
}

func TestTmuxLyricsLeftRestoresExistingSessionOptionOnClose(t *testing.T) {
	srv := newFakeTmuxServer("$9")
	srv.sessionOptions["status-left"] = "[custom] "
	srv.sessionOptions["status-left-length"] = "25"

	ctrl := newTmuxLyricsControllerWithDeps(configs.TmuxLyricsConfig{
		Enable:      true,
		Position:    "left",
		MaxWidth:    20,
		HideOnPause: false,
	}, true, "%2", srv.run)

	ctrl.Update(types.Playing, "Falling Back Song Name", "")
	waitForCondition(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return strings.Contains(srv.sessionOptions["status-left"], "♪ Falling")
	})

	// Paused with HideOnPause=false keeps pause marker cleanly.
	ctrl.Update(types.Paused, "Falling Back Song Name", "Paused Lyric")
	waitForCondition(t, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return strings.Contains(srv.sessionOptions["status-left"], "❚❚ Paused Lyric")
	})

	ctrl.Close()
	srv.mu.Lock()
	gotLeft := srv.sessionOptions["status-left"]
	gotLen := srv.sessionOptions["status-left-length"]
	srv.mu.Unlock()
	if gotLeft != "[custom] " || gotLen != "25" {
		t.Fatalf("expected original session options restored, got left=%q len=%q", gotLeft, gotLen)
	}
}
