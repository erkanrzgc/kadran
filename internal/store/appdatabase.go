package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DatabaseURLKey, uygulamanın veritabanı adresini aldığı değişkendir.
const DatabaseURLKey = "DATABASE_URL"

var (
	// ErrNoDatabase, uygulamanın veritabanı kaydı olmadığını bildirir.
	ErrNoDatabase = errors.New("the app has no database")
	// ErrDatabaseExists, uygulamanın zaten bir veritabanı olduğunu bildirir.
	ErrDatabaseExists = errors.New("the app already has a database")
	// ErrDatabaseURLTaken, DATABASE_URL'i kullanıcının yazdığını bildirir.
	ErrDatabaseURLTaken = errors.New("the app already has a " + DatabaseURLKey)
	// ErrAppHasDatabase, uygulamanın veritabanı yüzünden silinemediğini bildirir.
	ErrAppHasDatabase = errors.New("the app has a database — remove it first")
)

// DatabaseStatus, veritabanı kaydının durumudur; anlamları göç 0012'de.
type DatabaseStatus string

const (
	DatabaseCreating DatabaseStatus = "creating"
	DatabaseReady    DatabaseStatus = "ready"
	DatabaseDeleting DatabaseStatus = "deleting"
)

// AppDatabase, bir uygulamanın Postgres (K-171) ya da Redis (K-172) kaydıdır.
type AppDatabase struct {
	AppID        string
	Status       DatabaseStatus
	SourceCommit string
	DataVolume   string
	MemoryBytes  uint64
	CPUMillis    uint32

	// Secrets, ortam değişkeni adından değere gider. CreateDatabase'e düz
	// verilir, depodan HER ZAMAN mühürlü okunur (K-123).
	Secrets map[string]string

	CreatedAt time.Time
	UpdatedAt time.Time
}

const databaseSelect = `
	SELECT app_id, status, source_commit, data_volume, memory_bytes, cpu_millis,
	       secrets_json, created_at, updated_at
	FROM {table}`

func scanDatabase(sc scanner) (AppDatabase, error) {
	var (
		db               AppDatabase
		secrets          string
		created, updated int64
	)
	if err := sc.Scan(&db.AppID, &db.Status, &db.SourceCommit, &db.DataVolume, &db.MemoryBytes,
		&db.CPUMillis, &secrets, &created, &updated); err != nil {
		return AppDatabase{}, err
	}
	if err := json.Unmarshal([]byte(secrets), &db.Secrets); err != nil {
		return AppDatabase{}, fmt.Errorf("could not decode the database secrets of %s: %w", db.AppID, err)
	}
	db.CreatedAt, db.UpdatedAt = time.Unix(0, created), time.Unix(0, updated)
	return db, nil
}

func (k databaseKind) read(ctx context.Context, q rowQuerier, appID string) (AppDatabase, error) {
	db, err := scanDatabase(q.QueryRowContext(ctx, k.sql(databaseSelect+` WHERE app_id = ?`), appID))
	if errors.Is(err, sql.ErrNoRows) {
		return AppDatabase{}, fmt.Errorf("%w: %s", k.errNone, appID)
	}
	if err != nil {
		return AppDatabase{}, fmt.Errorf("could not read the %s record: %w", k.noun, err)
	}
	return db, nil
}

// GetDatabase, uygulamanın veritabanı kaydını okur; yoksa ErrNoDatabase.
func (s *Databases) GetDatabase(ctx context.Context, appID string) (AppDatabase, error) {
	return s.kind.read(ctx, s.db, appID)
}

// ReadyDatabases, kurulumu bitmiş ve silinmeyen veritabanlarını döndürür.
func (s *Databases) ReadyDatabases(ctx context.Context) ([]AppDatabase, error) {
	rows, err := s.db.QueryContext(ctx, s.kind.sql(databaseSelect+` WHERE status = ? ORDER BY app_id`), DatabaseReady)
	if err != nil {
		return nil, fmt.Errorf("could not list %ss: %w", s.kind.noun, err)
	}
	defer func() { _ = rows.Close() }()

	var out []AppDatabase
	for rows.Next() {
		db, err := scanDatabase(rows)
		if err != nil {
			return nil, fmt.Errorf("could not list %ss: %w", s.kind.noun, err)
		}
		out = append(out, db)
	}
	return out, rows.Err()
}

// CreateDatabase, kurulum kaydını açar ve Secrets'ı mühürler. Dönen kayıt
// mühürlü değerleri taşır.
func (s *Databases) CreateDatabase(ctx context.Context, db AppDatabase) (AppDatabase, error) {
	sealed, err := s.sealEnv(db.AppID, db.Secrets)
	if err != nil {
		return AppDatabase{}, err
	}
	secrets, err := json.Marshal(sealed)
	if err != nil {
		return AppDatabase{}, fmt.Errorf("could not serialize the %s secrets: %w", s.kind.noun, err)
	}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		env, err := readAppEnv(ctx, tx, db.AppID)
		if err != nil {
			return err
		}
		if _, err := s.kind.read(ctx, tx, db.AppID); err == nil {
			return fmt.Errorf("%w: %s", s.kind.errExists, db.AppID)
		} else if !errors.Is(err, ErrNoDatabase) {
			return err
		}
		if _, taken := env[s.kind.urlKey]; taken {
			return s.kind.errURLTaken
		}
		now := time.Now().UnixNano()
		_, err = tx.ExecContext(ctx, s.kind.sql(`
			INSERT INTO {table} (app_id, status, source_commit, data_volume,
				memory_bytes, cpu_millis, secrets_json, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			db.AppID, DatabaseCreating, db.SourceCommit, db.DataVolume,
			db.MemoryBytes, db.CPUMillis, string(secrets), now, now)
		return err
	})
	if err != nil {
		return AppDatabase{}, fmt.Errorf("could not record the %s: %w", s.kind.noun, err)
	}
	return s.GetDatabase(ctx, db.AppID)
}

// FinishDatabaseCreate, kurulumu bitirir ve servisin adresini uygulamaya yazar.
// İkisi tek işlemde: aradaki bir çökme, tekrar çalıştırılan kurulumu
// "adres zaten var" diye kilitlerdi.
func (s *Databases) FinishDatabaseCreate(ctx context.Context, appID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		db, err := s.kind.read(ctx, tx, appID)
		if err != nil {
			return err
		}
		if db.Status != DatabaseCreating {
			return fmt.Errorf("the %s of %s is %s, not %s", s.kind.noun, appID, db.Status, DatabaseCreating)
		}
		env, err := readAppEnv(ctx, tx, appID)
		if err != nil {
			return err
		}
		if _, taken := env[s.kind.urlKey]; taken {
			return s.kind.errURLTaken
		}
		next := map[string]string{s.kind.urlKey: db.Secrets[s.kind.urlKey]}
		for k, v := range env {
			next[k] = v
		}
		if err := writeAppEnv(ctx, tx, appID, next); err != nil {
			return err
		}
		return s.kind.setStatus(ctx, tx, appID, DatabaseReady)
	})
}

// BeginDatabaseDelete, kaydı silinmekte olarak işaretler. Her durumdan
// çağrılabilir: yarıda kalan kurulum da silme de temizlenebilmeli.
func (s *Databases) BeginDatabaseDelete(ctx context.Context, appID string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := s.kind.read(ctx, tx, appID); err != nil {
			return err
		}
		return s.kind.setStatus(ctx, tx, appID, DatabaseDeleting)
	})
}

// FinishDatabaseDelete, kaydı siler. Adres yalnız kayıttaki mühürlü
// metinle birebir aynıysa kaldırılır; kullanıcı değiştirdiyse onundur.
// Kaldırılıp kaldırılmadığını döndürür.
func (s *Databases) FinishDatabaseDelete(ctx context.Context, appID string) (urlRemoved bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		db, err := s.kind.read(ctx, tx, appID)
		if err != nil {
			return err
		}
		if db.Status != DatabaseDeleting {
			return fmt.Errorf("the %s of %s is %s, not %s", s.kind.noun, appID, db.Status, DatabaseDeleting)
		}
		env, err := readAppEnv(ctx, tx, appID)
		if err != nil {
			return err
		}
		if url, ok := env[s.kind.urlKey]; ok && url == db.Secrets[s.kind.urlKey] {
			next := make(map[string]string, len(env))
			for k, v := range env {
				if k != s.kind.urlKey {
					next[k] = v
				}
			}
			if err := writeAppEnv(ctx, tx, appID, next); err != nil {
				return err
			}
			urlRemoved = true
		}
		_, err = tx.ExecContext(ctx, s.kind.sql(`DELETE FROM {table} WHERE app_id = ?`), appID)
		return err
	})
	if err != nil {
		return false, err
	}
	return urlRemoved, nil
}

// RestoreDatabaseURL, hazır bir veritabanının kaybolan adresini geri
// ekler. Değişken varsa, değeri ne olursa olsun, dokunmaz ve false döner.
func (s *Databases) RestoreDatabaseURL(ctx context.Context, appID string) (restored bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		db, err := s.kind.read(ctx, tx, appID)
		if err != nil {
			return err
		}
		if db.Status != DatabaseReady {
			return fmt.Errorf("the %s of %s is %s, not %s", s.kind.noun, appID, db.Status, DatabaseReady)
		}
		env, err := readAppEnv(ctx, tx, appID)
		if err != nil {
			return err
		}
		if _, ok := env[s.kind.urlKey]; ok {
			return nil
		}
		next := map[string]string{s.kind.urlKey: db.Secrets[s.kind.urlKey]}
		for k, v := range env {
			next[k] = v
		}
		restored = true
		return writeAppEnv(ctx, tx, appID, next)
	})
	return restored && err == nil, err
}

// SetDatabaseCommit, veritabanının artık hangi commit'in imajıyla çalıştığını
// kaydeder.
func (s *Databases) SetDatabaseCommit(ctx context.Context, appID, commitSHA string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := s.kind.read(ctx, tx, appID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			s.kind.sql(`UPDATE {table} SET source_commit = ?, updated_at = ? WHERE app_id = ?`),
			commitSHA, time.Now().UnixNano(), appID); err != nil {
			return fmt.Errorf("could not update the %s record: %w", s.kind.noun, err)
		}
		return nil
	})
}

// SetDatabaseVolume, hazır bir servisin verisinin artık hangi diskte olduğunu
// kaydeder. Kayıt from'u göstermiyorsa hiçbir şey değişmez ve hata döner.
func (s *Databases) SetDatabaseVolume(ctx context.Context, appID, from, to string) error {
	res, err := s.db.ExecContext(ctx, s.kind.sql(
		`UPDATE {table} SET data_volume = ?, updated_at = ? WHERE app_id = ? AND status = ? AND data_volume = ?`),
		to, time.Now().UnixNano(), appID, DatabaseReady, from)
	if err != nil {
		return fmt.Errorf("could not update the %s record: %w", s.kind.noun, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not update the %s record: %w", s.kind.noun, err)
	}
	if n != 1 {
		return fmt.Errorf("the %s of %s is not ready or its data is not in %s", s.kind.noun, appID, from)
	}
	return nil
}

func (k databaseKind) setStatus(ctx context.Context, tx *sql.Tx, appID string, status DatabaseStatus) error {
	if _, err := tx.ExecContext(ctx,
		k.sql(`UPDATE {table} SET status = ?, updated_at = ? WHERE app_id = ?`),
		status, time.Now().UnixNano(), appID); err != nil {
		return fmt.Errorf("could not update the %s record: %w", k.noun, err)
	}
	return nil
}

// readAppEnv, uygulamanın mühürlü ortam değişkenlerini işlem içinde okur.
func readAppEnv(ctx context.Context, tx *sql.Tx, appID string) (map[string]string, error) {
	app, err := scanApp(tx.QueryRowContext(ctx, appSelect+` WHERE id = ?`, appID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrAppNotFound, appID)
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the app: %w", err)
	}
	return app.Env, nil
}

// writeAppEnv, ZATEN mühürlü değerleri yazar; yeniden mühürlemez.
func writeAppEnv(ctx context.Context, tx *sql.Tx, appID string, sealed map[string]string) error {
	data, err := json.Marshal(sealed)
	if err != nil {
		return fmt.Errorf("could not serialize environment variables: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE apps SET env_json = ?, updated_at = ? WHERE id = ?`,
		string(data), time.Now().UnixNano(), appID); err != nil {
		return fmt.Errorf("could not update the app (%s): %w", appID, err)
	}
	return nil
}

// inTx, fn'i tek işlemde çalıştırır; hata dönerse hiçbir şey yazılmaz.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("could not begin the transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("could not commit the transaction: %w", err)
	}
	return nil
}

// HasReleaseOfCommit, uygulamanın o commit'ten bir sürümü olup olmadığını
// söyler; derlemesi başarısız olanlar da sayılır.
func (s *Store) HasReleaseOfCommit(ctx context.Context, appID, commitSHA string) (bool, error) {
	var found bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM releases WHERE app_id = ? AND commit_sha = ?)`, appID, commitSHA,
	).Scan(&found); err != nil {
		return false, fmt.Errorf("could not look for a release of the commit: %w", err)
	}
	return found, nil
}
