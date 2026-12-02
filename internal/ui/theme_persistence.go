package ui

import (
	"log/slog"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	mfoxapp "github.com/go-musicfox/go-musicfox/utils/app"
	"github.com/go-musicfox/netease-music/service"
)

func writeActiveTheme(path, name string) error {
	return configs.SetTOMLValue(path, []string{"theme", "activeTheme"}, name)
}

func writeSongQuality(path string, quality service.SongQualityLevel) error {
	return configs.SetTOMLValue(path, []string{"player", "songLevel"}, string(quality))
}

func (n *Netease) saveActiveTheme(name string) {
	if name == "" {
		return
	}
	if err := writeActiveTheme(mfoxapp.ConfigFilePath(), name); err != nil {
		slog.Error("Failed to persist active theme", "theme", name, "err", err)
		return
	}
	if configs.AppConfig != nil {
		configs.AppConfig.Theme.ActiveTheme = name
	}
}
