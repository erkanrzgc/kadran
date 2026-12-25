package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// databaseBackupLayout, yedek adının biçimidir (UTC).
const databaseBackupLayout = "20060102T150405Z"

// DatabaseBackup, bir uygulama veritabanının diskteki tek yedeğidir.
type DatabaseBackup struct {
	Name      string
	SizeBytes uint64
	SHA256    string
}

// DatabaseBackupName, o anda alınan yedeğin adını üretir.
func DatabaseBackupName(at time.Time) string { return at.UTC().Format(databaseBackupLayout) }

// TakenAt, yedeğin alındığı anı adından okur; ad bozuksa hata döner.
func (b DatabaseBackup) TakenAt() (time.Time, error) {
	at, err := time.Parse(databaseBackupLayout, b.Name)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid backup name %q: %w", b.Name, err)
	}
	return at, nil
}

// ReplaceDatabaseBackups, uygulamanın yedek listesini diskte görülenle
// değiştirir.
func (s *Databases) ReplaceDatabaseBackups(ctx context.Context, appID string, backups []DatabaseBackup) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, s.kind.sql(`DELETE FROM {backups} WHERE app_id = ?`), appID); err != nil {
			return err
		}
		for _, b := range backups {
			if _, err := tx.ExecContext(ctx,
				s.kind.sql(`INSERT INTO {backups} (app_id, name, size_bytes, sha256) VALUES (?, ?, ?, ?)`),
				appID, b.Name, b.SizeBytes, b.SHA256); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("could not save the backup list of %s: %w", appID, err)
	}
	return nil
}

// ListDatabaseBackups, uygulamanın yedeklerini yeniden eskiye döndürür.
func (s *Databases) ListDatabaseBackups(ctx context.Context, appID string) ([]DatabaseBackup, error) {
	rows, err := s.db.QueryContext(ctx,
		s.kind.sql(`SELECT name, size_bytes, sha256 FROM {backups} WHERE app_id = ? ORDER BY name DESC`), appID)
	if err != nil {
		return nil, fmt.Errorf("could not list the backups of %s: %w", appID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []DatabaseBackup
	for rows.Next() {
		var b DatabaseBackup
		if err := rows.Scan(&b.Name, &b.SizeBytes, &b.SHA256); err != nil {
			return nil, fmt.Errorf("could not list the backups of %s: %w", appID, err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
