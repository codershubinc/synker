package tracker

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/quazaar/synker/daemon/internal/db"
)

// MusicTracker handles listening history logging, plays counting, and SQLite storage.
type MusicTracker struct {
	db         *db.Database
	dbPath     string
	jsonBackup string
	artworkDir string // directory where synced artwork JPEGs are stored
	backupDir  string // directory where daily auto-backups are stored
	mu         sync.RWMutex
	lastTrack  string
	lastPlayAt time.Time
}

// NewMusicTracker creates or connects to SQLite database at configDir/music_history.db
func NewMusicTracker(configDir string) (*MusicTracker, error) {
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create tracker directory: %w", err)
	}

	artworkDir := filepath.Join(configDir, "artworks")
	if err := os.MkdirAll(artworkDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create artworks directory: %w", err)
	}

	backupDir := filepath.Join(configDir, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create backups directory: %w", err)
	}

	dbPath := filepath.Join(configDir, "music_history.db")
	jsonBackup := filepath.Join(configDir, "music_history.json")

	database, err := db.New(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database at %s: %w", dbPath, err)
	}

	mt := &MusicTracker{
		db:         database,
		dbPath:     dbPath,
		jsonBackup: jsonBackup,
		artworkDir: artworkDir,
		backupDir:  backupDir,
	}

	mt.migrateSchemaIfNeeded()
	mt.migrateFromJSONIfEmpty()

	totalTracks, totalPlays := mt.getCounts()
	log.Printf("[Tracker] DB ready at %s (%d tracks, %d total plays)", dbPath, totalTracks, totalPlays)

	return mt, nil
}

func (mt *MusicTracker) migrateSchemaIfNeeded() {
	_, _ = mt.db.Conn.Exec(`
		CREATE TABLE IF NOT EXISTS admin_users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			password_hash TEXT NOT NULL
		);
	`)
}

func (mt *MusicTracker) Close() error {
	if mt.db != nil {
		return mt.db.Conn.Close()
	}
	return nil
}

// SplitArtists splits multiple artists separated by delimiters (&, ',', 'feat.', 'ft.', 'vs.', ';') into an array.
func SplitArtists(artistRaw string) []string {
	raw := strings.TrimSpace(artistRaw)
	if raw == "" {
		return []string{}
	}

	re := regexp.MustCompile(`(?i)\s*(?:&|feat\.?|ft\.?|vs\.?|,|;|/|×)\s*`)
	parts := re.Split(raw, -1)

	var artists []string
	seen := make(map[string]bool)
	for _, p := range parts {
		cleaned := strings.TrimSpace(p)
		if cleaned != "" {
			lower := strings.ToLower(cleaned)
			if !seen[lower] {
				seen[lower] = true
				artists = append(artists, cleaned)
			}
		}
	}

	if len(artists) == 0 && raw != "" {
		return []string{raw}
	}
	return artists
}

// GenerateSongID produces a deterministic hash from lowercase title + primary artists.
func GenerateSongID(title string, artists []string) string {
	cleanTitle := strings.TrimSpace(strings.ToLower(title))
	primaryArtist := ""
	if len(artists) > 0 {
		primaryArtist = strings.TrimSpace(strings.ToLower(artists[0]))
	}
	h := sha256.Sum256([]byte(cleanTitle + "|" + primaryArtist))
	return hex.EncodeToString(h[:8])
}

// ShouldTrack returns true if the app or player represents Apple Music (ignoring YouTube/others).
func ShouldTrack(appName, title string) bool {
	if strings.TrimSpace(title) == "" {
		return false
	}

	lowerApp := strings.ToLower(appName)

	if strings.Contains(lowerApp, "youtube") || strings.Contains(lowerApp, "yt") {
		return false
	}

	if strings.Contains(lowerApp, "apple") ||
		strings.Contains(lowerApp, "music") ||
		strings.Contains(lowerApp, "mpris") ||
		lowerApp == "com.apple.android.music" {
		return true
	}

	return false
}

// RecordPlay records an Apple Music play event in SQLite with array of artists and avoids rapid duplicate spam.
func (mt *MusicTracker) RecordPlay(appName, title string, artists []string, album, deviceID, deviceName string, durationMS int64) bool {
	if !ShouldTrack(appName, title) {
		return false
	}

	if len(artists) == 0 {
		artists = []string{"Unknown Artist"}
	}

	songID := GenerateSongID(title, artists)
	now := time.Now()

	mt.mu.Lock()
	defer mt.mu.Unlock()

	if mt.lastTrack == songID && now.Sub(mt.lastPlayAt) < 30*time.Second {
		return false
	}

	mt.lastTrack = songID
	mt.lastPlayAt = now

	eventID := fmt.Sprintf("evt_%d_%s", now.UnixNano(), songID[:6])
	artistsJSON, _ := json.Marshal(artists)

	tx, err := mt.db.Conn.Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()

	_, _ = tx.Exec(`
		INSERT INTO devices (id, name, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name
	`, deviceID, deviceName, now)

	_, _ = tx.Exec(`
		INSERT INTO songs (id, title, artist, album, artwork_path, duration_sec)
		VALUES (?, ?, ?, ?, '', 0)
		ON CONFLICT(id) DO UPDATE SET
			album = CASE WHEN excluded.album != '' THEN excluded.album ELSE songs.album END
	`, songID, strings.TrimSpace(title), string(artistsJSON), strings.TrimSpace(album))

	_, err = tx.Exec(`
		INSERT INTO songs_play_history (device_id, song_id, play_count, total_listen_duration_sec, last_played_at)
		VALUES (?, ?, 1, ?, ?)
		ON CONFLICT(device_id, song_id) DO UPDATE SET
			play_count = songs_play_history.play_count + 1,
			total_listen_duration_sec = songs_play_history.total_listen_duration_sec + excluded.total_listen_duration_sec,
			last_played_at = excluded.last_played_at
	`, deviceID, songID, durationMS/1000, now)
	if err != nil {
		log.Printf("[Tracker] Error updating play history in SQLite: %v", err)
		return false
	}

	_, _ = tx.Exec(`
		INSERT INTO play_logs (event_id, song_id, title, artists_json, album, source_app, device_id, device_name, timestamp, unix_timestamp, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, eventID, songID, strings.TrimSpace(title), string(artistsJSON), strings.TrimSpace(album), appName, deviceID, deviceName, now, now.UnixMilli(), durationMS)

	_, _ = tx.Exec(`
		INSERT INTO device_history (device_id, total_songs_count, total_song_plays, total_listening_time_sec, updated_at)
		VALUES (?, 1, 1, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			total_songs_count = (SELECT COUNT(*) FROM songs_play_history WHERE device_id = excluded.device_id),
			total_song_plays = device_history.total_song_plays + 1,
			total_listening_time_sec = device_history.total_listening_time_sec + excluded.total_listening_time_sec,
			updated_at = excluded.updated_at
	`, deviceID, durationMS/1000, now)

	if err := tx.Commit(); err != nil {
		return false
	}

	go mt.exportSnapshotJSON()
	return true
}

func (mt *MusicTracker) getCounts() (tracks int, plays int) {
	_ = mt.db.Conn.QueryRow(`SELECT COUNT(*) FROM songs`).Scan(&tracks)
	_ = mt.db.Conn.QueryRow(`SELECT COUNT(*) FROM play_logs`).Scan(&plays)
	return
}

// GetArtworkPath returns the local file path to a song's JPEG artwork if it exists.
func (mt *MusicTracker) GetArtworkPath(songID string) string {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	p := filepath.Join(mt.artworkDir, songID+".jpg")
	if info, err := os.Stat(p); err == nil && info.Size() > 0 {
		return p
	}

	var artworkPath sql.NullString
	_ = mt.db.Conn.QueryRow(`SELECT artwork_path FROM songs WHERE id = ?`, songID).Scan(&artworkPath)
	if artworkPath.Valid && artworkPath.String != "" {
		if info, err := os.Stat(artworkPath.String); err == nil && info.Size() > 0 {
			return artworkPath.String
		}
	}
	return ""
}

// SaveArtwork writes artwork bytes to disk and updates tracks table.
func (mt *MusicTracker) SaveArtwork(songID string, jpegBytes []byte) error {
	if songID == "" || len(jpegBytes) == 0 {
		return nil
	}
	dest := filepath.Join(mt.artworkDir, songID+".jpg")
	if err := os.WriteFile(dest, jpegBytes, 0644); err != nil {
		return err
	}
	_, _ = mt.db.Conn.Exec(`UPDATE songs SET artwork_path = ? WHERE id = ?`, dest, songID)
	return nil
}

func (mt *MusicTracker) migrateFromJSONIfEmpty() {
	// disabled because schema changed
}

func (mt *MusicTracker) GetDBForTest() *sql.DB { return mt.db.Conn }
