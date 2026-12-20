package ui

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/buger/jsonparser"
	"github.com/go-musicfox/netease-music/util"
	cookiejar "github.com/juju/persistent-cookiejar"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

const (
	loginRefreshInterval = 12 * time.Hour
	loginRefreshRetry    = 15 * time.Minute
)

var (
	errSessionStillValid = errors.New("续期被拒绝，但账号仍在线")
	errSessionUnverified = errors.New("暂时无法确认账号状态")
)

func verifyLoginAccount(user *structs.User, code float64, body []byte) error {
	if code == 301 {
		return apputils.ErrLoginSessionExpired
	}
	if code != 200 || user == nil || user.UserId <= 0 {
		return errSessionUnverified
	}

	id, err := jsonparser.GetInt(body, "profile", "userId")
	if err != nil || id <= 0 {
		return errSessionUnverified
	}
	if id != user.UserId {
		return apputils.ErrLoginSessionExpired
	}
	return errSessionStillValid
}

func (n *Netease) refreshSavedLogin() (*cookiejar.Jar, error) {
	jar, err := apputils.RefreshCookieJar()
	if err == nil {
		slog.Info("续期成功")
		return jar, nil
	}
	if !errors.Is(err, apputils.ErrLoginSessionExpired) {
		return nil, errSessionUnverified
	}

	slog.Warn("续期失败，正在验证登录状态")
	activeJar := util.GetGlobalCookieJar()
	code, body, err := util.CallWeapi(
		"https://music.163.com/weapi/nuser/account/get",
		map[string]interface{}{"csrf_token": util.GetCsrfToken(activeJar)},
		activeJar,
	)
	if err != nil {
		slog.Warn("登录状态验证失败")
		return nil, errSessionUnverified
	}
	result := verifyLoginAccount(n.user, code, body)
	slog.Info("登录状态验证完成", "code", code, "result", result.Error())
	return nil, result
}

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
			timer.Reset(n.refreshLoginSession(ctx, n.refreshSavedLogin))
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
	if errors.Is(err, errSessionStillValid) {
		slog.Info("账号在线，稍后重试续期")
		return loginRefreshRetry
	}
	if err != nil {
		slog.Warn("后台续期失败，稍后重试", "err", err)
		return loginRefreshRetry
	}
	if err := jar.Save(); err != nil {
		slog.Warn("续期成功但保存 Cookie 失败，稍后重试", "err", err)
		return loginRefreshRetry
	}
	slog.Info("后台续期成功")
	return loginRefreshInterval
}
