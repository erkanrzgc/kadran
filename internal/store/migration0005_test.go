package store

import (
	"context"
	"database/sql"
	"testing"
)

// TestMigration0005CarriesExistingDeploymentsForward, göçün MEVCUT
// dağıtımları kaybetmediğini doğrular.
//
// ── Bu test neden ayrı yazıldı? ─────────────────────────────────────
//
// Diğer bütün depo testleri BOŞ bir `:memory:` veritabanıyla başlıyor ve
// bütün göçler tek seferde uygulanıyor. Yani 0005'in
//
//	INSERT INTO deployments_new ... SELECT ... FROM deployments
//
// satırı o testlerde HİÇ satır taşımıyor — sıfır satırlık bir kopya her
// zaman başarılıdır. Göç, gerçek sunucuda (canlı `portfolio` dağıtımıyla)
// ilk kez veri taşıyacaktı ve yanlışsa siteyi düşürürdü.
//
// Bu test göçleri ELLE, sırayla uyguluyor: 0004'e kadar getir, ESKİ şemaya
// bir dağıtım satırı yaz, sonra 0005'i uygula ve satırın AÇIK olarak
// hayatta kaldığını ölç.
func TestMigration0005CarriesExistingDeploymentsForward(t *testing.T) {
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

	// ── 0005 ÖNCESİ duruma getir ────────────────────────────────────
	for _, m := range []string{
		"0001_init.sql", "0002_apps.sql",
		"0003_deployments.sql", "0004_app_domain_unique.sql",
	} {
		if err := s.applyMigration(ctx, m); err != nil {
			t.Fatalf("%s uygulanamadı: %v", m, err)
		}
	}

	// ⚠ `CreateApp` KULLANILMIYOR ve bu kasıtlı.
	//
	// Bu test şemayı 0004'te donduruyor, ama `CreateApp` DAİMA en güncel
	// sütun listesini yazar. İkisi bir süre uyuştu; göç 0006 `env_json`
	// ekleyince test "table apps has no column named env_json" ile kırıldı.
	//
	// Kırılma testin HAKLI olduğunun kanıtıydı: geçmişteki bir şemayı
	// taklit eden bir kurulum, bugünkü yazma koduna dayanamaz. Aynı gerekçe
	// birkaç satır aşağıda `deployments` için zaten yazılmıştı; oraya
	// uyulmuş, buraya uyulmamıştı.
	//
	// Ham INSERT 0002'nin sütunlarını kullanıyor, yani testin kurulumu
	// artık gelecekteki sütunlardan ETKİLENMEZ.
	const activatedAt = 1_700_000_000_000_000_000
	const insertOldApp = `
		INSERT INTO apps (
			id, git_host, git_owner, git_repo, git_branch,
			dockerfile_path, build_args_json,
			container_port, replicas, health_path, domain,
			memory_bytes, cpu_millis, blkio_weight,
			release_seq, created_at, updated_at
		) VALUES (?,?,?,?,?, ?,?, ?,?,?,?, ?,?,?, 1,?,?)`
	if _, err := db.ExecContext(ctx, insertOldApp,
		"portfolio", "github.com", "erkanrzgc", "kadran", "main",
		"Dockerfile", "{}",
		8080, 2, "/healthz", "kadran.erkanrzgc.dev",
		256<<20, 500, 500,
		activatedAt, activatedAt,
	); err != nil {
		t.Fatalf("eski şemaya uygulama yazılamadı: %v", err)
	}
	// Sürüm de ham yazılıyor: buildRelease bugünkü sütunları kullanır.
	rel := Release{ID: "r1"}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO releases (app_id, id, seq, commit_sha, status, image_id, started_at, finished_at)
		VALUES ('portfolio', 'r1', 1, ?, 2, ?, ?, ?)`,
		hexSHA(3), "sha256:"+hexSHA(3), activatedAt, activatedAt); err != nil {
		t.Fatalf("eski şemaya sürüm yazılamadı: %v", err)
	}

	// ESKİ şemaya doğrudan yazılıyor: bu noktada `deactivated_at` sütunu
	// YOK, yani SetActiveRelease'in güncel hâli burada çalışamaz. Testin
	// göçten önceki gerçeği taklit etmesi gerekiyor.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO deployments (app_id, release_id, activated_at) VALUES (?, ?, ?)`,
		"portfolio", rel.ID, activatedAt); err != nil {
		t.Fatalf("eski şemaya dağıtım yazılamadı: %v", err)
	}

	// ── GÖÇ ──────────────────────────────────────────────────────────
	if err := s.applyMigration(ctx, "0005_deployment_history.sql"); err != nil {
		t.Fatalf("0005 uygulanamadı — CANLI VERİTABANI GÖÇEMEZ: %v", err)
	}

	// Okuma kodu (ActiveDeployment) EN GÜNCEL sütunları seçer; 0005 sonrası
	// göçler yalnızca sütun ekler, bu yüzden veri taşıma iddiası değişmez.
	for _, m := range []string{
		"0006_app_env.sql", "0007_app_volumes.sql", "0008_alarms.sql",
		"0009_env_seal.sql", "0010_app_redirects.sql", "0017_app_gate.sql", "0018_app_start.sql",
		"0021_app_backups.sql",
		"0022_app_image.sql", "0023_deploy_commands.sql", "0024_previews.sql", "0025_app_sleep.sql", "0026_app_build.sql", "0027_request_limit.sql", "0029_site_pages.sql",
	} {
		if err := s.applyMigration(ctx, m); err != nil {
			t.Fatalf("%s uygulanamadı: %v", m, err)
		}
	}

	// ── Dağıtım hayatta ve AÇIK olmalı ──────────────────────────────
	live, err := s.ActiveDeployment(ctx, "portfolio")
	if err != nil {
		t.Fatalf("göçten sonra aktif dağıtım kayboldu: %v", err)
	}
	if live.ReleaseID != rel.ID {
		t.Errorf("aktif sürüm %q, %q bekleniyordu", live.ReleaseID, rel.ID)
	}
	if live.Domain != "kadran.erkanrzgc.dev" {
		t.Errorf("alan adı taşınmadı: %q — ters vekil rotası üretilemez", live.Domain)
	}
	if got := live.ActivatedAt.UnixNano(); got != activatedAt {
		t.Errorf("aktivasyon zamanı değişti: %d, %d bekleniyordu", got, activatedAt)
	}

	// Tam olarak BİR satır olmalı ve o satır AÇIK olmalı.
	var total, open int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE deactivated_at IS NULL)
		 FROM deployments`).Scan(&total, &open); err != nil {
		t.Fatalf("satırlar sayılamadı: %v", err)
	}
	if total != 1 || open != 1 {
		t.Fatalf("göçten sonra %d satır (%d açık) — 1 açık satır bekleniyordu", total, open)
	}

	// ── Göçten SONRA yeni şema tam işlevli olmalı ────────────────────
	//
	// Kontrol grubu: göç yalnızca veriyi taşımakla kalmayıp çalışan bir
	// şema bırakmalı. Bırakmasaydı ilk dağıtımda anlaşılırdı.
	next := buildRelease(t, s, "portfolio", hexSHA(4))
	if err := s.SetActiveRelease(ctx, "portfolio", next.ID); err != nil {
		t.Fatalf("göçten sonra dağıtım yapılamıyor: %v", err)
	}
	prev, err := s.PreviousActiveRelease(ctx, "portfolio")
	if err != nil {
		t.Fatalf("göçten sonra geri alma hedefi bulunamıyor: %v", err)
	}
	if prev != rel.ID {
		t.Errorf("geri alma hedefi %q, %q bekleniyordu — göçten önceki "+
			"dağıtım geçmişe girmemiş", prev, rel.ID)
	}
}
