package tracker

import "time"

// Song represents a row in the 'songs' table.
type Song struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	ArtworkPath string `json:"artwork_path,omitempty"`
	DurationSec int    `json:"duration_sec"`
}

// Device represents a row in the 'devices' table.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// DeviceHistory represents a row in the 'device_history' table.
type DeviceHistory struct {
	DeviceID              string    `json:"device_id"`
	DeviceInfo            *Device   `json:"_info,omitempty"`
	TotalSongsCount       int       `json:"total_songs_count"`
	TotalSongPlays        int       `json:"total_song_plays"`
	TotalListeningTimeSec int64     `json:"total_listening_time_sec"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// SongPlayHistory represents a row in the 'songs_play_history' table.
type SongPlayHistory struct {
	DeviceID               string    `json:"device_id"`
	DeviceInfo             *Device   `json:"_device_info,omitempty"`
	SongID                 string    `json:"song_id"`
	SongInfo               *Song     `json:"_song_info,omitempty"`
	PlayCount              int       `json:"play_count"`
	TotalListenDurationSec int64     `json:"total_listen_duration_sec"`
	LastPlayedAt           time.Time `json:"last_played_at"`
}

// PlayLogEntry represents an individual recorded play event.
type PlayLogEntry struct {
	EventID       string    `json:"event_id"`
	SongID        string    `json:"song_id"`
	SongInfo      *Song     `json:"_song_info,omitempty"`
	Title         string    `json:"title"`
	Artists       []string  `json:"artists"`
	Album         string    `json:"album,omitempty"`
	SourceApp     string    `json:"source_app"`
	DeviceID      string    `json:"device_id"`
	DeviceInfo    *Device   `json:"_device_info,omitempty"`
	DeviceName    string    `json:"device_name"`
	Timestamp     time.Time `json:"timestamp"`
	UnixTimestamp int64     `json:"unix_timestamp"`
	DurationMS    int64     `json:"duration_ms,omitempty"`
}

// TrackStats stores aggregated statistics for a unique song.
type TrackStats struct {
	SongID       string    `json:"song_id"`
	Title        string    `json:"title"`
	Artists      []string  `json:"artists"`
	Album        string    `json:"album,omitempty"`
	PlayCount    int       `json:"play_count"`
	FirstPlayed  time.Time `json:"first_played"`
	LastPlayed   time.Time `json:"last_played"`
	LastDevice   string    `json:"last_device"`
	SourceApps   []string  `json:"source_apps"`
	TotalSeconds int64     `json:"total_seconds"`
	ArtworkURL   string    `json:"artwork_url,omitempty"` // served via /api/v1/artwork/{song_id}
}

// DeviceInfo represents an enrolled/synced mobile or desktop client device.
type DeviceInfo struct {
	DeviceID     string    `json:"device_id"`
	DeviceName   string    `json:"device_name"`
	LastSync     time.Time `json:"last_sync"`
	TotalSeconds int64     `json:"total_seconds"`
	TotalPlays   int       `json:"total_plays"`
	UniqueTracks int       `json:"unique_tracks"`
}

// SyncedTrackPayload represents an incoming track record from a mobile client.
type SyncedTrackPayload struct {
	SongID       string   `json:"song_id"`
	Title        string   `json:"title"`
	Artists      []string `json:"artists"`
	Album        string   `json:"album"`
	PlayCount    int      `json:"play_count"`
	FirstPlayed  int64    `json:"first_played"`
	LastPlayed   int64    `json:"last_played"`
	TotalSeconds int64    `json:"total_seconds"`
	ArtworkData  string   `json:"artwork_data,omitempty"` // Base64-encoded JPEG from client filesystem
}

// SyncedPlayLogPayload represents an incoming play log event from a client.
type SyncedPlayLogPayload struct {
	SongID     string   `json:"song_id"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album"`
	Timestamp  int64    `json:"timestamp"`
	DurationMS int64    `json:"duration_ms,omitempty"`
}

// SyncedDailyStat represents aggregated daily listening time from client.
type SyncedDailyStat struct {
	Date         string `json:"date"`
	TotalSeconds int64  `json:"total_seconds"`
	PlayCount    int    `json:"play_count"`
}

// DailyStatRaw represents a raw row in the daily_stats table.
type DailyStatRaw struct {
	Date         string `json:"date"`
	DeviceID     string `json:"device_id"`
	TotalSeconds int64  `json:"total_seconds"`
	PlayCount    int    `json:"play_count"`
}

// DeviceSyncPayload represents the complete batch sync packet sent by a mobile client.
type DeviceSyncPayload struct {
	DeviceID            string                 `json:"device_id"`
	DeviceName          string                 `json:"device_name"`
	OverrideServerStats bool                   `json:"override_server_stats"`
	TotalSeconds        int64                  `json:"total_seconds"`
	TotalPlays          int                    `json:"total_plays"`
	Tracks              []SyncedTrackPayload   `json:"tracks"`
	Plays               []SyncedPlayLogPayload `json:"plays"`
	DailyStats          []SyncedDailyStat      `json:"daily_stats"`
}

// StorageData is the structured format returned by the tracker and REST endpoints.
type StorageData struct {
	Version      string                `json:"version"`
	StorageType  string                `json:"storage_type"`
	LastUpdated  time.Time             `json:"last_updated"`
	TotalPlays   int                   `json:"total_plays"`
	TotalSeconds int64                 `json:"total_seconds"`
	Devices      []DeviceInfo          `json:"devices"`
	DailyStats   []SyncedDailyStat     `json:"daily_stats"`
	Tracks       map[string]TrackStats `json:"tracks"`
	RecentPlays  []PlayLogEntry        `json:"recent_plays"`
}
