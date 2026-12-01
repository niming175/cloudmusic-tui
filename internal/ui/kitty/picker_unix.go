//go:build !windows

package kitty

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func pollStdinReady(fd int, timeout time.Duration) (bool, error) {
	ms := int(timeout.Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, ms)
	if err != nil {
		if err == unix.EINTR {
			return false, nil
		}
		return false, err
	}
	return n > 0 && (fds[0].Revents&unix.POLLIN) != 0, nil
}

func fontSizeFallback() FontSize {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Ypixel == 0 || ws.Col == 0 || ws.Row == 0 {
		return FontSize{}
	}
	return FontSize{
		Width:  ws.Xpixel / ws.Col,
		Height: ws.Ypixel / ws.Row,
	}
}
