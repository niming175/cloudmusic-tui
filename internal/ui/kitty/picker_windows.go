//go:build windows

package kitty

import "time"

func pollStdinReady(_ int, _ time.Duration) (bool, error) {
	return false, nil
}

func fontSizeFallback() FontSize {
	return FontSize{}
}
