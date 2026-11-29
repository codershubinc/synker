package tracker

import (
	"database/sql"
	"encoding/json"
	"os"
	"time"
)

const sqliteTimeLayout = "2006-01-02 15:04:05.999999999 -0700 MST"

func parseSQLiteTime(raw string) time.Time {
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed
	}
	if parsed, err := time.Parse(sqliteTimeLayout, raw); err == nil {
		return parsed
	}
	return time.Time{}
}

func (mt *MusicTracker) GetHistoryStats() StorageData {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	data := StorageData{
		Version:     "0.0.1",
		StorageType: "sqlite3",
		LastUpdated: time.Now(),
		Tracks:      make(map[string]TrackStats),
		RecentPlays: make([]PlayLogEntry, 0),
		Devices:     make([]DeviceInfo, 0),
		DailyStats:  make([]SyncedDailyStat, 0),
	}
	_ = mt.db.Conn.QueryRow(`SELECT COUNT(*) FROM play_logs`).Scan(&data.TotalPlays)
	_ = mt.db.Conn.QueryRow(`SELECT COALESCE(SUM(total_listening_time_sec), 0) FROM device_history`).Scan(&data.TotalSeconds)
	return data
}

func (mt *MusicTracker) GetTracks() map[string]TrackStats {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	tracks := make(map[string]TrackStats)
	rows, err := mt.db.Conn.Query(`
		SELECT s.id, s.title, s.artist, s.album, s.artwork_path,
		       SUM(sph.play_count), MIN(sph.last_played_at), MAX(sph.last_played_at), SUM(sph.total_listen_duration_sec)
		FROM songs s
		LEFT JOIN songs_play_history sph ON s.id = sph.song_id
		GROUP BY s.id
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var t TrackStats
			var artistsJSON string
			var album, artworkPath sql.NullString
			var minTimeStr, maxTimeStr sql.NullString
			var playCount, totalSec sql.NullInt64

			if err := rows.Scan(&t.SongID, &t.Title, &artistsJSON, &album, &artworkPath, &playCount, &minTimeStr, &maxTimeStr, &totalSec); err == nil {
				_ = json.Unmarshal([]byte(artistsJSON), &t.Artists)
				if album.Valid {
					t.Album = album.String
				}
				if artworkPath.Valid && artworkPath.String != "" {
					if _, err := os.Stat(artworkPath.String); err == nil {
						t.ArtworkURL = "/api/v1/artwork/" + t.SongID
					}
				}
				if playCount.Valid {
					t.PlayCount = int(playCount.Int64)
				}
				if minTimeStr.Valid {
					t.FirstPlayed = parseSQLiteTime(minTimeStr.String)
				}
				if maxTimeStr.Valid {
					t.LastPlayed = parseSQLiteTime(maxTimeStr.String)
				}
				if totalSec.Valid {
					t.TotalSeconds = totalSec.Int64
				}
				tracks[t.SongID] = t
			}
		}
	}
	return tracks
}

func (mt *MusicTracker) GetRecentPlays() []PlayLogEntry {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	recent := make([]PlayLogEntry, 0)
	pRows, err := mt.db.Conn.Query(`
		SELECT p.event_id, p.song_id, p.title, p.artists_json, p.album, p.source_app, p.device_id, p.device_name, p.timestamp, p.unix_timestamp, p.duration_ms,
		       d.name, d.created_at,
		       s.title, s.artist, s.album, s.artwork_path, s.duration_sec
		FROM play_logs p
		LEFT JOIN devices d ON p.device_id = d.id
		LEFT JOIN songs s ON p.song_id = s.id
		ORDER BY p.timestamp DESC
		LIMIT 100
	`)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p PlayLogEntry
			var artistsJSON string
			var album sql.NullString
			var timestampStr string
			var d Device
			var s Song
			var dName, cStr sql.NullString
			var sTitle, sArtist, sAlbum, sArt sql.NullString
			var sDur sql.NullInt64

			if err := pRows.Scan(&p.EventID, &p.SongID, &p.Title, &artistsJSON, &album, &p.SourceApp, &p.DeviceID, &p.DeviceName, &timestampStr, &p.UnixTimestamp, &p.DurationMS,
				&dName, &cStr,
				&sTitle, &sArtist, &sAlbum, &sArt, &sDur); err == nil {
				_ = json.Unmarshal([]byte(artistsJSON), &p.Artists)
				if album.Valid {
					p.Album = album.String
				}
				p.Timestamp = parseSQLiteTime(timestampStr)

				if dName.Valid {
					d.ID = p.DeviceID
					d.Name = dName.String
					if cStr.Valid {
						d.CreatedAt = parseSQLiteTime(cStr.String)
					}
					p.DeviceInfo = &d
				}

				if sTitle.Valid {
					s.ID = p.SongID
					s.Title = sTitle.String
					if sArtist.Valid {
						s.Artist = sArtist.String
					}
					if sAlbum.Valid {
						s.Album = sAlbum.String
					}
					if sArt.Valid {
						s.ArtworkPath = sArt.String
					}
					if sDur.Valid {
						s.DurationSec = int(sDur.Int64)
					}
					p.SongInfo = &s
				}

				recent = append(recent, p)
			}
		}
	}
	return recent
}

func (mt *MusicTracker) GetDevices() []DeviceInfo {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	devices := make([]DeviceInfo, 0)
	devRows, err := mt.db.Conn.Query(`
		SELECT d.id, d.name, dh.updated_at, dh.total_listening_time_sec, dh.total_song_plays, dh.total_songs_count
		FROM devices d
		LEFT JOIN device_history dh ON d.id = dh.device_id
		ORDER BY dh.updated_at DESC
	`)
	if err == nil {
		defer devRows.Close()
		for devRows.Next() {
			var d DeviceInfo
			var updatedStr sql.NullString
			var tSec, tPlays, uTracks sql.NullInt64
			if err := devRows.Scan(&d.DeviceID, &d.DeviceName, &updatedStr, &tSec, &tPlays, &uTracks); err == nil {
				if updatedStr.Valid {
					d.LastSync = parseSQLiteTime(updatedStr.String)
				}
				if tSec.Valid {
					d.TotalSeconds = tSec.Int64
				}
				if tPlays.Valid {
					d.TotalPlays = int(tPlays.Int64)
				}
				if uTracks.Valid {
					d.UniqueTracks = int(uTracks.Int64)
				}
				devices = append(devices, d)
			}
		}
	}
	return devices
}

func (mt *MusicTracker) GetDailyStats() []SyncedDailyStat {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	stats := make([]SyncedDailyStat, 0)
	dayRows, err := mt.db.Conn.Query(`
		SELECT date, SUM(total_seconds), SUM(play_count)
		FROM daily_stats
		GROUP BY date
		ORDER BY date DESC
		LIMIT 30
	`)
	if err == nil {
		defer dayRows.Close()
		for dayRows.Next() {
			var ds SyncedDailyStat
			if err := dayRows.Scan(&ds.Date, &ds.TotalSeconds, &ds.PlayCount); err == nil {
				stats = append(stats, ds)
			}
		}
	}
	return stats
}

func (mt *MusicTracker) GetData() StorageData {
	data := mt.GetHistoryStats()
	data.Tracks = mt.GetTracks()
	data.RecentPlays = mt.GetRecentPlays()
	data.Devices = mt.GetDevices()
	data.DailyStats = mt.GetDailyStats()
	return data
}

func (mt *MusicTracker) GetSongs() []Song {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	songs := []Song{}
	rows, err := mt.db.Conn.Query(`SELECT id, title, artist, album, artwork_path, duration_sec FROM songs`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var s Song
			var album, art sql.NullString
			if err := rows.Scan(&s.ID, &s.Title, &s.Artist, &album, &art, &s.DurationSec); err == nil {
				if album.Valid {
					s.Album = album.String
				}
				if art.Valid {
					s.ArtworkPath = art.String
				}
				songs = append(songs, s)
			}
		}
	}
	return songs
}

func (mt *MusicTracker) GetRawDevices() []Device {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	devs := []Device{}
	rows, err := mt.db.Conn.Query(`SELECT id, name, created_at FROM devices`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var d Device
			var cStr string
			if err := rows.Scan(&d.ID, &d.Name, &cStr); err == nil {
				d.CreatedAt = parseSQLiteTime(cStr)
				devs = append(devs, d)
			}
		}
	}
	return devs
}

func (mt *MusicTracker) GetDeviceHistories() []DeviceHistory {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	hists := []DeviceHistory{}
	rows, err := mt.db.Conn.Query(`
		SELECT dh.device_id, dh.total_songs_count, dh.total_song_plays, dh.total_listening_time_sec, dh.updated_at,
		       d.name, d.created_at
		FROM device_history dh
		LEFT JOIN devices d ON dh.device_id = d.id
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var dh DeviceHistory
			var d Device
			var uStr, cStr, dName sql.NullString

			if err := rows.Scan(&dh.DeviceID, &dh.TotalSongsCount, &dh.TotalSongPlays, &dh.TotalListeningTimeSec, &uStr, &dName, &cStr); err == nil {
				if uStr.Valid {
					dh.UpdatedAt = parseSQLiteTime(uStr.String)
				}
				if dName.Valid {
					d.ID = dh.DeviceID
					d.Name = dName.String
					if cStr.Valid {
						d.CreatedAt = parseSQLiteTime(cStr.String)
					}
					dh.DeviceInfo = &d
				}
				hists = append(hists, dh)
			}
		}
	}
	return hists
}

func (mt *MusicTracker) GetSongsPlayHistory() []SongPlayHistory {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	sph := []SongPlayHistory{}
	rows, err := mt.db.Conn.Query(`
		SELECT sph.device_id, sph.song_id, sph.play_count, sph.total_listen_duration_sec, sph.last_played_at,
		       d.name, d.created_at,
		       s.title, s.artist, s.album, s.artwork_path, s.duration_sec
		FROM songs_play_history sph
		LEFT JOIN devices d ON sph.device_id = d.id
		LEFT JOIN songs s ON sph.song_id = s.id
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sp SongPlayHistory
			var d Device
			var s Song
			var lStr, cStr sql.NullString
			var dName, sTitle, sArtist, sAlbum, sArt sql.NullString
			var sDur sql.NullInt64

			if err := rows.Scan(&sp.DeviceID, &sp.SongID, &sp.PlayCount, &sp.TotalListenDurationSec, &lStr,
				&dName, &cStr,
				&sTitle, &sArtist, &sAlbum, &sArt, &sDur); err == nil {
				if lStr.Valid {
					sp.LastPlayedAt = parseSQLiteTime(lStr.String)
				}
				if dName.Valid {
					d.ID = sp.DeviceID
					d.Name = dName.String
					if cStr.Valid {
						d.CreatedAt = parseSQLiteTime(cStr.String)
					}
					sp.DeviceInfo = &d
				}
				if sTitle.Valid {
					s.ID = sp.SongID
					s.Title = sTitle.String
					if sArtist.Valid {
						s.Artist = sArtist.String
					}
					if sAlbum.Valid {
						s.Album = sAlbum.String
					}
					if sArt.Valid {
						s.ArtworkPath = sArt.String
					}
					if sDur.Valid {
						s.DurationSec = int(sDur.Int64)
					}
					sp.SongInfo = &s
				}
				sph = append(sph, sp)
			}
		}
	}
	return sph
}

func (mt *MusicTracker) GetDailyStatsRaw() []DailyStatRaw {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	stats := make([]DailyStatRaw, 0)
	rows, err := mt.db.Conn.Query(`
		SELECT date, device_id, total_seconds, play_count 
		FROM daily_stats 
		ORDER BY date DESC, device_id ASC
	`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var ds DailyStatRaw
			if err := rows.Scan(&ds.Date, &ds.DeviceID, &ds.TotalSeconds, &ds.PlayCount); err == nil {
				stats = append(stats, ds)
			}
		}
	}
	return stats
}

func (mt *MusicTracker) GetTrackedFromDate() string {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	var firstDate string
	err := mt.db.Conn.QueryRow("SELECT MIN(date) FROM daily_stats").Scan(&firstDate)
	if err != nil || firstDate == "" {
		firstDate = "Unknown"
	}
	return firstDate
}
