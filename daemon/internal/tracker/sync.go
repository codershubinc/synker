package tracker

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SyncDeviceData merges full or delta batch synchronization payload from mobile clients.
func (mt *MusicTracker) SyncDeviceData(payload DeviceSyncPayload) error {
	if payload.DeviceID == "" {
		payload.DeviceID = "unknown_client"
	}
	if payload.DeviceName == "" {
		payload.DeviceName = "Mobile Device"
	}

	mt.mu.Lock()
	defer mt.mu.Unlock()

	tx, err := mt.db.Conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	now := time.Now()

	// Ensure device exists
	_, _ = tx.Exec(`
		INSERT INTO devices (id, name, created_at) VALUES (?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name
	`, payload.DeviceID, payload.DeviceName, now)

	// Upsert Tracks into 'songs' and 'songs_play_history'
	for _, t := range payload.Tracks {
		if strings.TrimSpace(t.Title) == "" {
			continue
		}
		if len(t.Artists) == 0 {
			t.Artists = []string{"Unknown Artist"}
		}
		songID := t.SongID
		if songID == "" {
			songID = GenerateSongID(t.Title, t.Artists)
		}
		artistsJSON, _ := json.Marshal(t.Artists)
		lastTime := time.UnixMilli(t.LastPlayed)
		if t.LastPlayed == 0 {
			lastTime = now
		}

		// Decode and save artwork to disk if provided
		var artworkPath string
		if t.ArtworkData != "" {
			jpegBytes, decErr := base64.StdEncoding.DecodeString(t.ArtworkData)
			if decErr == nil && len(jpegBytes) > 0 {
				dest := filepath.Join(mt.artworkDir, songID+".jpg")
				if writeErr := os.WriteFile(dest, jpegBytes, 0644); writeErr == nil {
					artworkPath = dest
				}
			}
		}

		if artworkPath != "" {
			_, err = tx.Exec(`
				INSERT INTO songs (id, title, artist, album, artwork_path, duration_sec)
				VALUES (?, ?, ?, ?, ?, 0)
				ON CONFLICT(id) DO UPDATE SET
					album = CASE WHEN excluded.album != '' THEN excluded.album ELSE songs.album END,
					artwork_path = excluded.artwork_path
			`, songID, strings.TrimSpace(t.Title), string(artistsJSON), strings.TrimSpace(t.Album), artworkPath)
		} else {
			_, err = tx.Exec(`
				INSERT INTO songs (id, title, artist, album, artwork_path, duration_sec)
				VALUES (?, ?, ?, ?, '', 0)
				ON CONFLICT(id) DO UPDATE SET
					album = CASE WHEN excluded.album != '' THEN excluded.album ELSE songs.album END
			`, songID, strings.TrimSpace(t.Title), string(artistsJSON), strings.TrimSpace(t.Album))
		}
		if err != nil {
			log.Printf("[Tracker] Sync error inserting song %s: %v", t.Title, err)
		}

		if payload.OverrideServerStats {
			_, err = tx.Exec(`
				INSERT INTO songs_play_history (device_id, song_id, play_count, total_listen_duration_sec, last_played_at)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(device_id, song_id) DO UPDATE SET
					play_count = excluded.play_count,
					total_listen_duration_sec = excluded.total_listen_duration_sec,
					last_played_at = MAX(songs_play_history.last_played_at, excluded.last_played_at)
			`, payload.DeviceID, songID, t.PlayCount, t.TotalSeconds, lastTime)
		} else {
			_, err = tx.Exec(`
				INSERT INTO songs_play_history (device_id, song_id, play_count, total_listen_duration_sec, last_played_at)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(device_id, song_id) DO UPDATE SET
					last_played_at = MAX(songs_play_history.last_played_at, excluded.last_played_at)
			`, payload.DeviceID, songID, t.PlayCount, t.TotalSeconds, lastTime)
		}
		if err != nil {
			log.Printf("[Tracker] Sync error inserting play history %s: %v", t.Title, err)
		}
	}

	// Insert Play Logs
	for _, p := range payload.Plays {
		if strings.TrimSpace(p.Title) == "" {
			continue
		}
		if len(p.Artists) == 0 {
			p.Artists = []string{"Unknown Artist"}
		}
		songID := p.SongID
		if songID == "" {
			songID = GenerateSongID(p.Title, p.Artists)
		}
		artistsJSON, _ := json.Marshal(p.Artists)
		playTime := time.UnixMilli(p.Timestamp)
		if p.Timestamp == 0 {
			playTime = now
		}
		eventID := fmt.Sprintf("sync_%s_%d", songID, playTime.UnixNano())

		res, err := tx.Exec(`
			INSERT OR IGNORE INTO play_logs (event_id, song_id, title, artists_json, album, source_app, device_id, device_name, timestamp, unix_timestamp, duration_ms)
			VALUES (?, ?, ?, ?, ?, 'Apple Music (Client)', ?, ?, ?, ?, ?)
		`, eventID, songID, strings.TrimSpace(p.Title), string(artistsJSON), strings.TrimSpace(p.Album), payload.DeviceID, payload.DeviceName, playTime, playTime.UnixMilli(), p.DurationMS)
		if err != nil {
			log.Printf("[Tracker] Error inserting play log: %v", err)
			continue
		}

		rowsAff, _ := res.RowsAffected()
		if rowsAff == 0 {
			continue
		}

		dateStr := playTime.Format("2006-01-02")
		_, _ = tx.Exec(`
			INSERT INTO daily_stats (date, device_id, total_seconds, play_count)
			VALUES (?, ?, ?, 1)
			ON CONFLICT(date, device_id) DO UPDATE SET
				total_seconds = daily_stats.total_seconds + excluded.total_seconds,
				play_count = daily_stats.play_count + 1
		`, dateStr, payload.DeviceID, p.DurationMS/1000)

		_, _ = tx.Exec(`
			INSERT INTO songs_play_history (device_id, song_id, play_count, total_listen_duration_sec, last_played_at)
			VALUES (?, ?, 1, ?, ?)
			ON CONFLICT(device_id, song_id) DO UPDATE SET
				play_count = songs_play_history.play_count + 1,
				total_listen_duration_sec = songs_play_history.total_listen_duration_sec + excluded.total_listen_duration_sec,
				last_played_at = MAX(songs_play_history.last_played_at, excluded.last_played_at)
		`, payload.DeviceID, songID, p.DurationMS/1000, playTime)

		_, _ = tx.Exec(`
			INSERT INTO songs (id, title, artist, album, artwork_path, duration_sec)
			VALUES (?, ?, ?, ?, '', 0)
			ON CONFLICT(id) DO UPDATE SET
				album = CASE WHEN excluded.album != '' THEN excluded.album ELSE songs.album END
		`, songID, strings.TrimSpace(p.Title), string(artistsJSON), strings.TrimSpace(p.Album))
	}

	// Upsert Daily Stats
	for _, ds := range payload.DailyStats {
		if strings.TrimSpace(ds.Date) == "" {
			continue
		}
		if payload.OverrideServerStats {
			_, _ = tx.Exec(`
				INSERT INTO daily_stats (date, device_id, total_seconds, play_count)
				VALUES (?, ?, ?, ?)
				ON CONFLICT(date, device_id) DO UPDATE SET
					total_seconds = excluded.total_seconds,
					play_count = excluded.play_count
			`, ds.Date, payload.DeviceID, ds.TotalSeconds, ds.PlayCount)
		} else {
			_, _ = tx.Exec(`
				INSERT OR IGNORE INTO daily_stats (date, device_id, total_seconds, play_count)
				VALUES (?, ?, ?, ?)
			`, ds.Date, payload.DeviceID, ds.TotalSeconds, ds.PlayCount)
		}
	}

	// Delta calculation for device_history
	var newSongsCount, newTotalPlays int
	var newTotalSec int64
	_ = tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(play_count), 0), COALESCE(SUM(total_listen_duration_sec), 0) FROM songs_play_history WHERE device_id = ?`, payload.DeviceID).Scan(&newSongsCount, &newTotalPlays, &newTotalSec)

	_, err = tx.Exec(`
		INSERT INTO device_history (device_id, total_songs_count, total_song_plays, total_listening_time_sec, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			total_songs_count = excluded.total_songs_count,
			total_song_plays = excluded.total_song_plays,
			total_listening_time_sec = excluded.total_listening_time_sec,
			updated_at = excluded.updated_at
	`, payload.DeviceID, newSongsCount, newTotalPlays, newTotalSec, now)
	if err != nil {
		log.Printf("[Tracker] Device record update error: %v", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit failed: %w", err)
	}

	go mt.exportSnapshotJSON()
	return nil
}

// GetDeviceSyncPayload returns a full batch payload for a specific device, used for client restores.
func (mt *MusicTracker) GetDeviceSyncPayload(deviceID string) (DeviceSyncPayload, error) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	payload := DeviceSyncPayload{
		DeviceID:   deviceID,
		Tracks:     make([]SyncedTrackPayload, 0),
		Plays:      make([]SyncedPlayLogPayload, 0),
		DailyStats: make([]SyncedDailyStat, 0),
	}

	err := mt.db.Conn.QueryRow(`
		SELECT d.name, COALESCE(dh.total_listening_time_sec, 0), COALESCE(dh.total_song_plays, 0)
		FROM devices d
		LEFT JOIN device_history dh ON d.id = dh.device_id
		WHERE d.id = ?
	`, deviceID).Scan(&payload.DeviceName, &payload.TotalSeconds, &payload.TotalPlays)
	if err != nil {
		return payload, fmt.Errorf("device not found or has no history")
	}

	tRows, err := mt.db.Conn.Query(`
		SELECT s.id, s.title, s.artist, s.album,
		       sph.play_count, sph.total_listen_duration_sec,
		       (SELECT MIN(unix_timestamp) FROM play_logs WHERE device_id = ? AND song_id = s.id) as first_played,
		       sph.last_played_at
		FROM songs s
		JOIN songs_play_history sph ON s.id = sph.song_id
		WHERE sph.device_id = ?
	`, deviceID, deviceID)
	if err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var t SyncedTrackPayload
			var artistStr string
			var lpStr string
			var fp sql.NullInt64
			if err := tRows.Scan(&t.SongID, &t.Title, &artistStr, &t.Album, &t.PlayCount, &t.TotalSeconds, &fp, &lpStr); err == nil {
				if fp.Valid {
					t.FirstPlayed = fp.Int64
				}
				if parsed := parseSQLiteTime(lpStr); !parsed.IsZero() {
					t.LastPlayed = parsed.UnixMilli()
				}
				json.Unmarshal([]byte(artistStr), &t.Artists)
				payload.Tracks = append(payload.Tracks, t)
			}
		}
	}

	pRows, err := mt.db.Conn.Query(`
		SELECT song_id, title, artists_json, album, unix_timestamp, duration_ms
		FROM play_logs
		WHERE device_id = ?
	`, deviceID)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p SyncedPlayLogPayload
			var artistStr string
			if err := pRows.Scan(&p.SongID, &p.Title, &artistStr, &p.Album, &p.Timestamp, &p.DurationMS); err == nil {
				json.Unmarshal([]byte(artistStr), &p.Artists)
				payload.Plays = append(payload.Plays, p)
			}
		}
	}

	dRows, err := mt.db.Conn.Query(`
		SELECT date, total_seconds, play_count
		FROM daily_stats
		WHERE device_id = ?
		ORDER BY date ASC
	`, deviceID)
	if err == nil {
		defer dRows.Close()
		for dRows.Next() {
			var ds SyncedDailyStat
			if err := dRows.Scan(&ds.Date, &ds.TotalSeconds, &ds.PlayCount); err == nil {
				payload.DailyStats = append(payload.DailyStats, ds)
			}
		}
	}

	return payload, nil
}
