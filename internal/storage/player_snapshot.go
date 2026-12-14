package storage

import (
	"time"

	"github.com/go-musicfox/go-musicfox/internal/structs"
	"github.com/go-musicfox/go-musicfox/internal/types"
)

type PlayerSnapshot struct {
	CurSongIndex     int            `json:"cur_song_index"`
	Playlist         []structs.Song `json:"playlist"`
	PlaylistUpdateAt time.Time      `json:"playlist_update_at"`
}

func (p PlayerSnapshot) GetDbName() string {
	return types.AppDBName
}

func (p PlayerSnapshot) GetTableName() string {
	return "default_bucket"
}

func (p PlayerSnapshot) GetKey() string {
	return "playlist_snapshot"
}

type PlaybackPosition struct {
	SongID int64         `json:"song_id"`
	Offset time.Duration `json:"offset"`
}

func (PlaybackPosition) GetDbName() string    { return types.AppDBName }
func (PlaybackPosition) GetTableName() string { return "default_bucket" }
func (PlaybackPosition) GetKey() string       { return "playback_position" }

// PlayingSource persists the display name of the current playback source
// (e.g. playlist or menu title) independently of playlistManager snapshots.
type PlayingSource struct {
	Name string `json:"name"`
}

func (p PlayingSource) GetDbName() string {
	return types.AppDBName
}

func (p PlayingSource) GetTableName() string {
	return "default_bucket"
}

func (p PlayingSource) GetKey() string {
	return "playing_source"
}
