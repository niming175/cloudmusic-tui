package ui

import (
	"context"
	"errors"
	"log/slog"
	"time"

	cookiejar "github.com/juju/persistent-cookiejar"

	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

const (
	loginRefreshInterval = 12 * time.Hour
	loginRefreshRetry    = 15 * time.Minute
)

func (n *Netease) setLoginRefreshEnabled(enabled bool) {
	n.loginRefreshMu.Lock()
	defer n.loginRefreshMu.Unlock()
	n.loginRefreshEnabled = enabled
}

func (n *Netease) runLoginRefresh(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(n.refreshLoginSession(ctx, apputils.RefreshCookieJar))
		}
	}
}

func (n *Netease) refreshLoginSession(ctx context.Context, refresh func() (*cookiejar.Jar, error)) time.Duration {
	// Let login and logout wait for any in-flight refresh before changing cookies.
	n.loginRefreshMu.Lock()
	defer n.loginRefreshMu.Unlock()

	if !n.loginRefreshEnabled || ctx.Err() != nil {
		return loginRefreshInterval
	}

	jar, err := refresh()
	if errors.Is(err, apputils.ErrLoginSessionExpired) {
		n.loginRefreshEnabled = false
		slog.Info("网易云会话已失效，请重新登录")
		return loginRefreshInterval
	}
	if err != nil {
		slog.Warn("后台续期失败，稍后重试", "err", err)
		return loginRefreshRetry
	}
	if err := jar.Save(); err != nil {
		slog.Warn("续期成功但保存 Cookie 失败，稍后重试", "err", err)
		return loginRefreshRetry
	}
	return loginRefreshInterval
}
