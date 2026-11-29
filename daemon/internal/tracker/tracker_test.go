package tracker

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestSplitArtists(t *testing.T) {
	tests := []struct {
		input    string
		expected []string
	}{
		{"Palak Muchhal & Arijit Singh", []string{"Palak Muchhal", "Arijit Singh"}},
		{"Tulsi Kumar & KK", []string{"Tulsi Kumar", "KK"}},
		{"Drake feat. Rihanna", []string{"Drake", "Rihanna"}},
		{"Alan Walker, Sabrina Carpenter & Farruko", []string{"Alan Walker", "Sabrina Carpenter", "Farruko"}},
		{"Mustafa Zahid", []string{"Mustafa Zahid"}},
		{"Arko & Puneet Sharma", []string{"Arko", "Puneet Sharma"}},
	}

	for _, tt := range tests {
		res := SplitArtists(tt.input)
		if !reflect.DeepEqual(res, tt.expected) {
			t.Errorf("SplitArtists(%q) = %v; want %v", tt.input, res, tt.expected)
		}
	}
}

func TestSQLiteTracker(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "quazaar_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	tr, err := NewMusicTracker(tempDir)
	if err != nil {
		t.Fatalf("Failed to initialize tracker: %v", err)
	}
	defer tr.Close()

	// 1. YouTube should NOT be recorded
	if tr.RecordPlay("com.google.android.youtube", "Some Video", []string{"Youtuber"}, "", "phone", "Phone", 0) {
		t.Errorf("Expected YouTube play to be ignored")
	}

	// 2. Apple Music play should be recorded
	artists := SplitArtists("Palak Muchhal & Arijit Singh")
	recorded := tr.RecordPlay("com.apple.android.music", "Meri Aashiqui", artists, "Aashiqui 2", "mobile-tb132fu", "TB132FU", 260000)
	if !recorded {
		t.Fatalf("Expected Apple Music play to be recorded")
	}

	data := tr.GetData()
	if data.TotalPlays != 1 {
		t.Errorf("Expected 1 total play, got %d", data.TotalPlays)
	}

	if len(data.Tracks) != 1 {
		t.Fatalf("Expected 1 track, got %d", len(data.Tracks))
	}

	for _, trk := range data.Tracks {
		if trk.Title != "Meri Aashiqui" {
			t.Errorf("Track title mismatch: %s", trk.Title)
		}
		if !reflect.DeepEqual(trk.Artists, []string{"Palak Muchhal", "Arijit Singh"}) {
			t.Errorf("Track artists mismatch: %v", trk.Artists)
		}
		if trk.PlayCount != 1 {
			t.Errorf("Track play count expected 1, got %d", trk.PlayCount)
		}
	}

	// Check that SQLite file exists
	dbFile := filepath.Join(tempDir, "music_history.db")
	if _, err := os.Stat(dbFile); err != nil {
		t.Errorf("SQLite database file not created: %v", err)
	}
}

func TestGetDeviceSyncPayloadIncludesDailyStats(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "quazaar_test_daily_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	tr, err := NewMusicTracker(tempDir)
	if err != nil {
		t.Fatalf("Failed to initialize tracker: %v", err)
	}
	defer tr.Close()

	err = tr.SyncDeviceData(DeviceSyncPayload{
		DeviceID:            "dev-1",
		DeviceName:          "Test Phone",
		OverrideServerStats: true,
		DailyStats: []SyncedDailyStat{
			{Date: "2026-11-28", TotalSeconds: 1200, PlayCount: 6},
			{Date: "2026-11-29", TotalSeconds: 540, PlayCount: 3},
		},
	})
	if err != nil {
		t.Fatalf("SyncDeviceData failed: %v", err)
	}

	payload, err := tr.GetDeviceSyncPayload("dev-1")
	if err != nil {
		t.Fatalf("GetDeviceSyncPayload failed: %v", err)
	}
	if len(payload.DailyStats) != 2 {
		t.Fatalf("Expected 2 daily_stats rows, got %d", len(payload.DailyStats))
	}
	if payload.DailyStats[0].Date != "2026-11-28" || payload.DailyStats[0].TotalSeconds != 1200 || payload.DailyStats[0].PlayCount != 6 {
		t.Errorf("Unexpected first daily stat: %+v", payload.DailyStats[0])
	}
}

func TestRunDailyBackupIfNeeded(t *testing.T) {
	tempDir := t.TempDir()
	tr, err := NewMusicTracker(tempDir)
	if err != nil {
		t.Fatalf("Failed to initialize tracker: %v", err)
	}
	defer tr.Close()

	// Seed older backups to verify retention pruning (keep 7)
	backupDir := filepath.Join(tempDir, "backups")
	for i := 1; i <= 8; i++ {
		oldDate := fmt.Sprintf("2026-01-%02d", i)
		_ = os.WriteFile(filepath.Join(backupDir, fmt.Sprintf("music_history_%s.db", oldDate)), []byte("old"), 0644)
		_ = os.WriteFile(filepath.Join(backupDir, fmt.Sprintf("music_history_%s.json", oldDate)), []byte("{}"), 0644)
	}

	if err := tr.RunDailyBackupIfNeeded(); err != nil {
		t.Fatalf("RunDailyBackupIfNeeded failed: %v", err)
	}

	today := time.Now().Format("2006-01-02")
	for _, ext := range []string{".db", ".json"} {
		todayPath := filepath.Join(backupDir, fmt.Sprintf("music_history_%s%s", today, ext))
		if _, err := os.Stat(todayPath); err != nil {
			t.Errorf("Expected today's backup %s to exist: %v", todayPath, err)
		}
		matches, _ := filepath.Glob(filepath.Join(backupDir, "music_history_????-??-??"+ext))
		if len(matches) != 7 {
			t.Errorf("Expected 7 retained %s backups, got %d", ext, len(matches))
		}
	}
}
