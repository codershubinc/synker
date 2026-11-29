package tracker

import (
	"crypto/sha256"
	"encoding/hex"
)

func (mt *MusicTracker) CreateAdmin(password string) error {
	hash := sha256.Sum256([]byte(password))
	hashHex := hex.EncodeToString(hash[:])

	_, err := mt.db.Conn.Exec(`
		INSERT INTO admin_users (id, password_hash) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET password_hash = excluded.password_hash
	`, hashHex)
	return err
}

func (mt *MusicTracker) VerifyAdmin(password string) bool {
	hash := sha256.Sum256([]byte(password))
	hashHex := hex.EncodeToString(hash[:])

	var storedHash string
	err := mt.db.Conn.QueryRow(`SELECT password_hash FROM admin_users WHERE id = 1`).Scan(&storedHash)
	if err != nil {
		return false
	}
	return storedHash == hashHex
}
