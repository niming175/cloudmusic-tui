package ui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	cookiejar "github.com/juju/persistent-cookiejar"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	apputils "github.com/go-musicfox/go-musicfox/utils/app"
)

func TestRefreshLoginSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookie")
	jar, err := cookiejar.New(&cookiejar.Options{Filename: path})
	if err != nil {
		t.Fatal(err)
	}
	host := &url.URL{Scheme: "https", Host: "music.163.com"}
	jar.SetCookies(host, []*http.Cookie{{Name: "MUSIC_U", Value: "test-cookie", Path: "/", Expires: time.Now().Add(time.Hour)}})

	n := &Netease{loginRefreshEnabled: true}
	ctx := context.Background()
	if got := n.refreshLoginSession(ctx, func() (*cookiejar.Jar, error) { return jar, nil }); got != loginRefreshInterval {
		t.Fatalf("successful refresh delay = %v", got)
	}
	if got := n.refreshLoginSession(ctx, func() (*cookiejar.Jar, error) {
		return nil, errors.New("network unavailable")
	}); got != loginRefreshRetry || !n.loginRefreshEnabled {
		t.Fatalf("transient failure: delay = %v, enabled = %v", got, n.loginRefreshEnabled)
	}
	saved, err := cookiejar.New(&cookiejar.Options{Filename: path})
	if err != nil {
		t.Fatal(err)
	}
	if cookies := saved.Cookies(host); len(cookies) != 1 || cookies[0].Value != "test-cookie" {
		t.Fatal("renewed cookie was not retained on disk")
	}

	if got := n.refreshLoginSession(ctx, func() (*cookiejar.Jar, error) {
		return nil, errSessionStillValid
	}); got != loginRefreshRetry || !n.loginRefreshEnabled {
		t.Fatalf("valid session: delay = %v, enabled = %v", got, n.loginRefreshEnabled)
	}

	if got := n.refreshLoginSession(ctx, func() (*cookiejar.Jar, error) {
		return nil, apputils.ErrLoginSessionExpired
	}); got != loginRefreshInterval || n.loginRefreshEnabled {
		t.Fatalf("expired session: delay = %v, enabled = %v", got, n.loginRefreshEnabled)
	}
	n.refreshLoginSession(ctx, func() (*cookiejar.Jar, error) {
		t.Fatal("refresh attempted after session expired")
		return nil, nil
	})
}

func TestVerifyLoginAccount(t *testing.T) {
	user := &structs.User{UserId: 123}
	tests := []struct {
		name string
		code float64
		body string
		want error
	}{
		{"valid", 200, `{"profile":{"userId":123}}`, errSessionStillValid},
		{"expired", 301, `{}`, apputils.ErrLoginSessionExpired},
		{"network", 520, `{}`, errSessionUnverified},
		{"rate limited", -462, `{}`, errSessionUnverified},
		{"invalid response", 200, `invalid`, errSessionUnverified},
		{"missing profile", 200, `{"profile":null}`, errSessionUnverified},
		{"different account", 200, `{"profile":{"userId":456}}`, apputils.ErrLoginSessionExpired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := verifyLoginAccount(user, tt.code, []byte(tt.body))
			if !errors.Is(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
