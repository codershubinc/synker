package tracker

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"
)

func (mt *MusicTracker) exportSnapshotJSON() {
	data := mt.GetData()
	bytes, err := json.MarshalIndent(data, "", "  ")
	if err == nil {
		_ = os.WriteFile(mt.jsonBackup, bytes, 0644)
	}
}

// RunDailyBackupIfNeeded creates a daily SQLite + JSON snapshot in backupDir if today's backup does not exist yet.
func (mt *MusicTracker) RunDailyBackupIfNeeded() error {
	if mt.backupDir == "" {
		return nil
	}
	if err := os.MkdirAll(mt.backupDir, 0700); err != nil {
		return err
	}

	today := time.Now().Format("2006-01-02")
	dbBackupPath := filepath.Join(mt.backupDir, fmt.Sprintf("music_history_%s.db", today))
	jsonBackupPath := filepath.Join(mt.backupDir, fmt.Sprintf("music_history_%s.json", today))

	if _, err := os.Stat(dbBackupPath); err == nil {
		return nil // Today's backup already exists
	}

	// Atomic SQLite snapshot via VACUUM INTO
	tmpDBPath := dbBackupPath + ".tmp"
	_ = os.Remove(tmpDBPath)
	mt.mu.RLock()
	_, err := mt.db.Conn.Exec(`VACUUM INTO ?`, tmpDBPath)
	mt.mu.RUnlock()
	if err != nil {
		_ = os.Remove(tmpDBPath)
		return fmt.Errorf("daily sqlite backup failed: %w", err)
	}
	if err := os.Rename(tmpDBPath, dbBackupPath); err != nil {
		_ = os.Remove(tmpDBPath)
		return fmt.Errorf("daily sqlite backup rename failed: %w", err)
	}

	// JSON snapshot alongside the SQLite backup
	data := mt.GetData()
	if bytes, err := json.MarshalIndent(data, "", "  "); err == nil {
		_ = os.WriteFile(jsonBackupPath, bytes, 0644)
	}

	mt.pruneOldBackups(7)
	log.Printf("[Backup] Created daily backup: %s", dbBackupPath)
	return nil
}

func (mt *MusicTracker) pruneOldBackups(keepDays int) {
	for _, ext := range []string{".db", ".json"} {
		matches, err := filepath.Glob(filepath.Join(mt.backupDir, "music_history_????-??-??"+ext))
		if err != nil || len(matches) <= keepDays {
			continue
		}
		sort.Strings(matches)
		for _, oldPath := range matches[:len(matches)-keepDays] {
			_ = os.Remove(oldPath)
		}
	}
}

// StartDailyAutoBackup runs an initial backup check and then checks hourly until stopCh is closed.
func (mt *MusicTracker) StartDailyAutoBackup(stopCh <-chan struct{}) {
	if err := mt.RunDailyBackupIfNeeded(); err != nil {
		log.Printf("[Backup] Initial daily backup error: %v", err)
	}
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := mt.RunDailyBackupIfNeeded(); err != nil {
				log.Printf("[Backup] Daily backup error: %v", err)
			}
		case <-stopCh:
			return
		}
	}
}
