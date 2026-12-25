package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// RedisURLKey, uygulamanın Redis adresini aldığı değişkendir (K-172).
const RedisURLKey = "REDIS_URL"

// databaseKind, bir servisin kayıtlarını ötekilerden ayıran değerlerdir.
// Tablo adları sorgulara eklendiği için yalnız buradaki sabitlerden gelir.
type databaseKind struct {
	// noun, iletilerdeki ad: "the <noun> of blog".
	noun    string
	table   string
	backups string
	urlKey  string

	errNone, errExists, errURLTaken, errAppHas error
}

var (
	postgresKind = databaseKind{
		noun: "database", table: "app_databases", backups: "app_database_backups", urlKey: DatabaseURLKey,
		errNone: ErrNoDatabase, errExists: ErrDatabaseExists,
		errURLTaken: ErrDatabaseURLTaken, errAppHas: ErrAppHasDatabase,
	}
	redisKind = databaseKind{
		noun: "Redis server", table: "app_redis", backups: "app_redis_backups", urlKey: RedisURLKey,
		errNone:     kindError{"the app has no Redis server", ErrNoDatabase},
		errExists:   kindError{"the app already has a Redis server", ErrDatabaseExists},
		errURLTaken: kindError{"the app already has a " + RedisURLKey, ErrDatabaseURLTaken},
		errAppHas:   kindError{"the app has a Redis server — remove it first", ErrAppHasDatabase},
	}
	databaseKinds = []databaseKind{postgresKind, redisKind}
)

// sql, sorgudaki {table} ve {backups} yerine servisin tablolarını koyar.
func (k databaseKind) sql(query string) string {
	return strings.NewReplacer("{table}", k.table, "{backups}", k.backups).Replace(query)
}

// kindError, ortak hatanın servise özgü metnidir: errors.Is ortak hatayı
// görür, kullanıcı doğru servisin adını okur.
type kindError struct {
	text string
	base error
}

func (e kindError) Error() string { return e.text }
func (e kindError) Unwrap() error { return e.base }

// Databases, tek bir servisin kayıtlarıdır. Bir uygulamanın Postgres'i ile
// Redis'i birbirinin kaydını görmez.
type Databases struct {
	*Store
	kind databaseKind
}

// Postgres, uygulama veritabanlarının kayıtlarını verir (K-171).
func (s *Store) Postgres() *Databases { return &Databases{Store: s, kind: postgresKind} }

// Redis, uygulama Redis'lerinin kayıtlarını verir (K-172).
func (s *Store) Redis() *Databases { return &Databases{Store: s, kind: redisKind} }

// refuseAppWithDatabases, herhangi bir servis kaydı varken hata döner.
func refuseAppWithDatabases(ctx context.Context, tx *sql.Tx, appID string) error {
	for _, k := range databaseKinds {
		if _, err := k.read(ctx, tx, appID); err == nil {
			return k.errAppHas
		} else if !errors.Is(err, ErrNoDatabase) {
			return err
		}
	}
	return nil
}

// deleteBackupLists, uygulamanın yedek listelerini siler; yedeklerin kendisi
// diskte kalır.
func deleteBackupLists(ctx context.Context, tx *sql.Tx, appID string) error {
	for _, k := range databaseKinds {
		if _, err := deleteRows(ctx, tx, k.sql(`DELETE FROM {backups} WHERE app_id = ?`), appID); err != nil {
			return fmt.Errorf("could not delete the %s backup list: %w", k.noun, err)
		}
	}
	return nil
}
