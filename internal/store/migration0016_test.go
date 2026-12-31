package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestMigration0016AutoDeploy(t *testing.T) {
	ctx := context.Background()

	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("veritabanı açılamadı: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at INTEGER NOT NULL
		) STRICT;`); err != nil {
		t.Fatalf("schema_migrations oluşturulamadı: %v", err)
	}
	for _, m := range []string{
		"0001_init.sql", "0002_apps.sql", "0003_deployments.sql",
		"0004_app_domain_unique.sql", "0005_deployment_history.sql",
		"0006_app_env.sql", "0007_app_volumes.sql", "0008_alarms.sql",
		"0009_env_seal.sql", "0010_app_redirects.sql", "0011_totp.sql",
		"0012_app_databases.sql", "0013_app_database_backups.sql",
		"0014_app_redis.sql", "0015_session_policy.sql",
	} {
		if err := s.applyMigration(ctx, m); err != nil {
			t.Fatalf("%s uygulanamadı: %v", m, err)
		}
	}

	// Ham INSERT: CreateApp güncel sütunları yazar, 0009 şemasında yok.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO apps (
			id, git_host, git_owner, git_repo, git_branch,
			dockerfile_path, build_args_json,
			container_port, replicas, health_path, domain,
			memory_bytes, cpu_millis, blkio_weight,
			release_seq, created_at, updated_at
		) VALUES (?,?,?,?,?, ?,?, ?,?,?,?, ?,?,?, 0,?,?)`,
		"portfolio", "github.com", "erkanrzgc", "kadran", "main",
		"Dockerfile", "{}",
		8080, 2, "/healthz", "example.com",
		256<<20, 500, 500,
		1_700_000_000_000_000_000, 1_700_000_000_000_000_000,
	); err != nil {
		t.Fatalf("eski şemaya uygulama yazılamadı: %v", err)
	}

	if err := s.applyMigration(ctx, "0016_autodeploy.sql"); err != nil {
		t.Fatalf("0016 uygulanamadı: %v", err)
	}
	// GetApp en güncel sütunları seçer.
	if err := s.applyMigration(ctx, "0017_app_gate.sql"); err != nil {
		t.Fatalf("0017 uygulanamadı: %v", err)
	}

	if err := s.applyMigration(ctx, "0018_app_start.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0019_app_parts.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0021_app_backups.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0023_deploy_commands.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0022_app_image.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0024_previews.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0025_app_sleep.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0026_app_build.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0027_request_limit.sql"); err != nil {
		t.Fatal(err)
	}
	if err := s.applyMigration(ctx, "0029_site_pages.sql"); err != nil {
		t.Fatal(err)
	}
	app, err := s.GetApp(ctx, "portfolio")
	if err != nil {
		t.Fatalf("göçten sonra uygulama okunamadı: %v", err)
	}
	a, err := s.AutoDeploy(ctx, app.ID)
	if err != nil || a.Enabled || a.SeenSHA != "" || app.GitBranch != "main" {
		t.Fatal(a, err)
	}
	var repoID int64
	if err := db.QueryRowContext(ctx, "SELECT repo_id FROM auto_deploy").Scan(&repoID); err != nil || repoID != 0 {
		t.Fatal(repoID, err)
	}
	if _, err = s.DeleteApp(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AutoDeploy(ctx, app.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
