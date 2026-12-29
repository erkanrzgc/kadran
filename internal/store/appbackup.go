package store

import (
	"context"
	"encoding/json"
)

type AppBackup struct {
	Name, Kind, Commit string
	SizeBytes          uint64
	Volumes            []string
	Digests            map[string]string
	Database, Redis    string
}

// AppBackupDumps, uygulama yedekleri durdukça silinmemesi gereken dökümleri verir.
func (s *Databases) AppBackupDumps(ctx context.Context, id string) ([]string, error) {
	backups, err := s.ListAppBackups(ctx, id)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, b := range backups {
		name := b.Database
		if s.kind.table == redisKind.table {
			name = b.Redis
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func (s *Store) ListAppBackups(ctx context.Context, id string) ([]AppBackup, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT manifest FROM app_backups WHERE app_id=? ORDER BY name DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []AppBackup
	for rows.Next() {
		var data string
		var b AppBackup
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &b); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
}

// SaveAppBackup, kayıtla birlikte aynı türün eski adlarını düşürür.
// Geri yükleme için seçilen yedek bu işlem sırasında silinmemeli.
func (s *Store) SaveAppBackup(ctx context.Context, id string, b AppBackup, keep string) ([]string, error) {
	data, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, "INSERT INTO app_backups(app_id,name,kind,manifest) VALUES(?,?,?,?)", id, b.Name, b.Kind, string(data))
	if err != nil {
		return nil, err
	}
	limit := 7
	if b.Kind == "before-restore" {
		limit = 2
	}
	rows, err := tx.QueryContext(ctx, `DELETE FROM app_backups WHERE app_id=? AND kind=? AND name NOT IN
(SELECT name FROM app_backups WHERE app_id=? AND kind=? ORDER BY name=? DESC,name=? DESC,name DESC LIMIT ?) RETURNING name`, id, b.Kind, id, b.Kind, b.Name, keep, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var removed []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		removed = append(removed, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return removed, tx.Commit()
}
