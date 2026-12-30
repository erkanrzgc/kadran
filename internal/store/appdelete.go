package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrAppIsLive, uygulamanın canlı bir sürümü olduğu için silinemediğini
// bildirir.
//
// Bu, Faz 1'de silmenin KASITLI sınırıdır. Canlı bir uygulamayı silmek
// yıkıcı bir işlemdir ve şartname §1.3 o sınıfı TOTP kapısına koyuyor.
// Kapı Faz 2'de gelince buradaki kısıt GEVŞETİLECEK — kısıtlanmayacak —
// ve gevşetme geriye dönük uyumludur. Gerekçenin tamamı api.proto'da.
var ErrAppIsLive = errors.New("the app has a live release — remove its traffic first")

// DeletedCounts, silmenin NEYİ yok ettiğini sayar.
type DeletedCounts struct {
	Releases    uint32
	Deployments uint32
}

// DeleteApp, uygulamayı ve kontrol düzlemindeki bütün kayıtlarını siler.
//
// ── Sıra veritabanı tarafından ZORLANIYOR ───────────────────────────
//
//	deployments → releases → apps
//
// `deployments` hem `apps(id)`'ye hem `releases(app_id, id)`'ye bakıyor;
// `releases` de `apps(id)`'ye. Ters sırada silme `FOREIGN KEY constraint
// failed` ile düşer. Bu ölçüldü: gerçek veritabanının bir kopyasında
// önce `releases` silinmeye çalışıldı ve reddedildi.
//
// ⚠ İlk ölçüm YETERSİZDİ ve bunu göstermedi: sıfır dağıtımı olan bir
// uygulama (`blog`) seçilmişti, yani bileşik yabancı anahtar hiç
// çalışmadı. Dağıtımı olan bir uygulamayla tekrarlanınca ortaya çıktı.
//
// ── Canlılık kontrolü İŞLEMİN İÇİNDE ────────────────────────────────
//
// Çağıran tarafta kontrol etmek yetmezdi: kontrol ile silme arasında bir
// dağıtım tamamlanabilir ve canlı bir uygulamanın kaydını silerdik —
// konteynerleri çalışmaya devam eder ama onlara ulaşacak hiçbir kayıt
// kalmazdı. Değişmez, onu koruyabilecek TEK yerde duruyor.
func (s *Store) DeleteApp(ctx context.Context, appID string) (DeletedCounts, error) {
	var out DeletedCounts

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("could not begin the delete transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM apps WHERE id = ?`, appID).Scan(&exists); err != nil {
		return out, fmt.Errorf("could not read the app: %w", err)
	}
	if exists == 0 {
		return out, ErrAppNotFound
	}

	var live string
	err = tx.QueryRowContext(ctx,
		`SELECT release_id FROM deployments
		 WHERE app_id = ? AND deactivated_at IS NULL`, appID).Scan(&live)
	switch {
	case err == nil:
		// Hangi sürümün canlı olduğunu SÖYLÜYORUZ: "silinemez" tek
		// başına operatöre ne yapacağını göstermiyor.
		return out, fmt.Errorf("%w (live release: %s)", ErrAppIsLive, live)
	case !errors.Is(err, sql.ErrNoRows):
		return out, fmt.Errorf("could not query the live release: %w", err)
	}

	// Kayıt silinseydi parolaların tek mühürlü kopyası da giderdi (K-171).
	if err := refuseAppWithDatabases(ctx, tx, appID); err != nil {
		return out, err
	}

	deployments, err := deleteRows(ctx, tx,
		`DELETE FROM deployments WHERE app_id = ?`, appID)
	if err != nil {
		return out, fmt.Errorf("could not delete the deployment history: %w", err)
	}
	// Yalnız liste: dökümler, uygulamanın öbür diskleri gibi yerinde kalır.
	if err := deleteBackupLists(ctx, tx, appID); err != nil {
		return out, err
	}
	releases, err := deleteRows(ctx, tx, `DELETE FROM releases WHERE app_id = ?`, appID)
	if err != nil {
		return out, fmt.Errorf("could not delete releases: %w", err)
	}
	if _, err := deleteRows(ctx, tx, `DELETE FROM apps WHERE id = ?`, appID); err != nil {
		return out, fmt.Errorf("could not delete the app: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("could not commit the delete: %w", err)
	}
	out.Deployments, out.Releases = deployments, releases
	return out, nil
}

// deleteRows, silmeyi çalıştırır ve etkilenen satır sayısını döndürür.
func deleteRows(ctx context.Context, tx *sql.Tx, query, appID string) (uint32, error) {
	res, err := tx.ExecContext(ctx, query, appID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return uint32(n), nil //nolint:gosec // satır sayısı negatif olamaz
}

// AppIDs, path'teki veritabanının uygulamalarını (önizlemeler dahil) döner.
// kadrand çalışırken de okunur; dosyayı değiştirmez (K-213).
func AppIDs(ctx context.Context, path string) (ids []string, err error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, fmt.Errorf("could not open the database: %w", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT id FROM apps ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("could not read the apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("could not read the apps: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("could not read the apps: %w", err)
	}
	return ids, nil
}
