package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ReleaseStatus, bir sürümün yaşam döngüsündeki yeridir.
//
// Değerler kadranv1.ReleaseStatus ve göç 0002'deki CHECK ile AYNI olmak
// zorundadır; üçü de aynı sayıları kullanır.
type ReleaseStatus int

const (
	// ReleaseBuilding: sürüm kaydedildi, derleme sürüyor.
	ReleaseBuilding ReleaseStatus = 1
	// ReleaseBuilt: imaj üretildi ve kimliği kaydedildi.
	ReleaseBuilt ReleaseStatus = 2
	// ReleaseFailed: derleme başarısız.
	ReleaseFailed ReleaseStatus = 3
)

// ErrReleaseNotFound, istenen sürümün bulunmadığını bildirir.
var ErrReleaseNotFound = errors.New("release not found")

// Release, bir commit'in tek bir derleme denemesidir.
type Release struct {
	AppID string
	ID    string
	Seq   uint32

	CommitSHA string
	Status    ReleaseStatus
	ImageID   string

	StartedAt  time.Time
	FinishedAt time.Time
	Detail     string

	// Image, imajdan kurulan sürümde "ad:etiket@sha256:…" (K-200).
	Image string
}

// StartRelease, yeni bir sürüm kaydı açar ve BUILDING durumunda döner.
//
// # Neden tek transaction?
//
// Sürüm adı `apps.release_seq`'ten türetiliyor. Sayacı okuyup ayrı bir
// deyimle yazmak, iki eşzamanlı dağıtımın aynı adı üretmesine açık
// olurdu — ve o ad host tarafında konteyner etiketidir, yani iki farklı
// sürüm aynı konteynerleri adresler. Sayaç artışı ile ekleme aynı
// transaction'da; ayrıca DSN `_txlock=immediate` kullanıyor, yani yazma
// kilidi en baştan alınıyor.
//
// Derleme BAŞLAMADAN yazılır: istemci düşse bile sürüm veritabanında
// adreslenebilir kalmalı.
func (s *Store) StartRelease(ctx context.Context, appID, commitSHA string) (Release, error) {
	return s.StartImageRelease(ctx, appID, commitSHA, "")
}

// StartImageRelease, StartRelease'in imaj adını da yazan hâli.
func (s *Store) StartImageRelease(ctx context.Context, appID, commitSHA, image string) (Release, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Release{}, fmt.Errorf("could not begin the release transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var seq uint32
	err = tx.QueryRowContext(ctx,
		`UPDATE apps SET release_seq = release_seq + 1, updated_at = ?
		 WHERE id = ? RETURNING release_seq`,
		time.Now().UnixNano(), appID,
	).Scan(&seq)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Release{}, fmt.Errorf("%w: %s", ErrAppNotFound, appID)
	case err != nil:
		return Release{}, fmt.Errorf("could not increment the release counter: %w", err)
	}

	rel := Release{
		AppID:     appID,
		ID:        ReleaseID(seq),
		Seq:       seq,
		CommitSHA: commitSHA,
		Status:    ReleaseBuilding,
		StartedAt: time.Now(),
		Image:     image,
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO releases (app_id, id, seq, commit_sha, status, started_at, image)
		 VALUES (?,?,?,?,?,?,?)`,
		rel.AppID, rel.ID, rel.Seq, rel.CommitSHA, int(rel.Status),
		rel.StartedAt.UnixNano(), rel.Image,
	); err != nil {
		return Release{}, fmt.Errorf("could not write the release: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Release{}, fmt.Errorf("could not commit the release: %w", err)
	}
	return rel, nil
}

// ReleaseID, sıra numarasından sürüm kimliğini üretir.
//
// Sonuç executor'ın `^[a-z0-9]{1,64}$` kısıtına uyar. Kimliğin bir kez
// üretilip SAKLANMASI kasıtlı: host tarafındaki konteyner etiketi bu
// değerdir, dolayısıyla şema değişse bile eski satırlar gerçek
// konteynerleri göstermeye devam etmelidir.
func ReleaseID(seq uint32) string { return "r" + strconv.FormatUint(uint64(seq), 10) }

// SkipReleases, bundan sonraki sürüm numaralarını verilen kimliklerin ötesine
// taşır. Veritabanı bir yedekten geri yüklendiyse (K-211) sunucuda kaydı olmayan
// sürümlerin konteynerleri kalmıştır; aynı ad ikinci kez verilirse dağıtım
// "ad kullanımda" diye düşerdi. Sayaç geri gitmez.
func (s *Store) SkipReleases(ctx context.Context, appID string, onHost []string) error {
	var top uint64
	for _, id := range onHost {
		if digits, ok := strings.CutPrefix(id, "r"); ok {
			if seq, err := strconv.ParseUint(digits, 10, 32); err == nil {
				top = max(top, seq)
			}
		}
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE apps SET release_seq = ? WHERE id = ? AND release_seq < ?`, int64(top), appID, int64(top)); err != nil { //nolint:gosec // 32 bit
		return fmt.Errorf("could not move the release counter: %w", err)
	}
	return nil
}

// FinishRelease, sürümü BUILT olarak mühürler.
//
// imageID boşsa çağrı REDDEDİLİR. Docker'ın klasik derleyicisi derleme
// ortasında ölen bir yapı için de HTTP 200 döner; başarının tek pozitif
// kanıtı `aux` karesinden gelen imaj kimliğidir (K-042). Şemada da aynı
// kısıt var — buradaki kontrol, hatayı SQL hatası yerine anlaşılır bir
// mesajla döndürmek içindir, tek savunma değildir.
func (s *Store) FinishRelease(ctx context.Context, appID, releaseID, imageID string) error {
	if imageID == "" {
		return errors.New("a release cannot be marked BUILT without an image id — " +
			"the aux frame is the only positive proof of a successful build")
	}
	return s.sealRelease(ctx, appID, releaseID, ReleaseBuilt, imageID, "")
}

// FailRelease, sürümü FAILED olarak mühürler.
//
// ⚠ Host tarafında imaj oluşmuş OLABİLİR: derleme akışı yarıda koparsa
// (istemci düşmesi) Docker derlemeyi tamamlamış olabilir ama aux karesi
// bize ulaşmamıştır. Yön güvenlidir — denetlemediğimiz bir şeyi başarılı
// saymıyoruz — ama Faz 2'nin öksüz imaj temizliği bunu bilmelidir.
func (s *Store) FailRelease(ctx context.Context, appID, releaseID, detail string) error {
	return s.sealRelease(ctx, appID, releaseID, ReleaseFailed, "", detail)
}

// NoteRelease, derlenmiş sürüme neden yayına giremediğini ya da yayındayken
// neyin ters gittiğini yazar (K-201). Durumunu değiştirmez.
func (s *Store) NoteRelease(ctx context.Context, appID, releaseID, detail string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE releases SET detail = ? WHERE app_id = ? AND id = ? AND status = ?`,
		detail, appID, releaseID, int(ReleaseBuilt))
	if err != nil {
		return fmt.Errorf("could not write the release detail: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not read the release detail result: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s/%s", ErrReleaseNotFound, appID, releaseID)
	}
	return nil
}

func (s *Store) sealRelease(
	ctx context.Context, appID, releaseID string,
	status ReleaseStatus, imageID, detail string,
) error {
	// `status = 1` koşulu bir mühürleme kaydını İKİNCİ kez mühürlemeyi
	// engeller: yalnızca BUILDING durumundaki bir satır geçiş yapabilir.
	// Aksi hâlde geç gelen bir hata, başarılı bir sürümü FAILED'a
	// çevirebilirdi.
	res, err := s.db.ExecContext(ctx,
		`UPDATE releases SET status = ?, image_id = ?, detail = ?, finished_at = ?
		 WHERE app_id = ? AND id = ? AND status = ?`,
		int(status), imageID, detail, time.Now().UnixNano(),
		appID, releaseID, int(ReleaseBuilding),
	)
	if err != nil {
		return fmt.Errorf("could not seal the release: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("could not read the release seal result: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s/%s (may already be sealed)",
			ErrReleaseNotFound, appID, releaseID)
	}
	return nil
}

// HasReleaseForCommit, çağıran ve derleme durumundan bağımsız olarak sürüm kaydını arar.
func (s *Store) HasReleaseForCommit(ctx context.Context, appID, sha string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM releases WHERE app_id = ? AND commit_sha = ?)`,
		appID, sha).Scan(&exists)
	return exists, err
}

// ListReleases, uygulamanın sürümlerini en yeniden eskiye döner.
func (s *Store) ListReleases(ctx context.Context, appID string, limit int) ([]Release, error) {
	if limit <= 0 {
		limit = defaultReleaseLimit
	}
	if limit > maxReleaseLimit {
		limit = maxReleaseLimit
	}

	rows, err := s.db.QueryContext(ctx,
		releaseSelect+` WHERE app_id = ? ORDER BY seq DESC LIMIT ?`, appID, limit)
	if err != nil {
		return nil, fmt.Errorf("could not read releases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	releases := []Release{}
	for rows.Next() {
		rel, err := scanRelease(rows)
		if err != nil {
			return nil, fmt.Errorf("could not read a release row: %w", err)
		}
		releases = append(releases, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("could not read the release list: %w", err)
	}
	return releases, nil
}

// GetRelease, tek bir sürümü okur.
func (s *Store) GetRelease(ctx context.Context, appID, releaseID string) (Release, error) {
	row := s.db.QueryRowContext(ctx,
		releaseSelect+` WHERE app_id = ? AND id = ?`, appID, releaseID)

	rel, err := scanRelease(row)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return Release{}, fmt.Errorf("%w: %s/%s", ErrReleaseNotFound, appID, releaseID)
	case err != nil:
		return Release{}, fmt.Errorf("could not read the release: %w", err)
	}
	return rel, nil
}

const (
	defaultReleaseLimit = 20
	maxReleaseLimit     = 500
)

// Sütun sırası TEK BİR YERDE — gerekçe için appSelect'e bakın.
const releaseSelect = `
	SELECT app_id, id, seq, commit_sha, status, image_id,
	       started_at, finished_at, detail, image
	FROM releases`

func scanRelease(sc scanner) (Release, error) {
	var (
		rel            Release
		status         int
		started, ended int64
	)
	err := sc.Scan(
		&rel.AppID, &rel.ID, &rel.Seq, &rel.CommitSHA, &status, &rel.ImageID,
		&started, &ended, &rel.Detail, &rel.Image,
	)
	if err != nil {
		return Release{}, err
	}
	rel.Status = ReleaseStatus(status)
	rel.StartedAt = time.Unix(0, started)
	// finished_at = 0 "bitmedi" demektir; time.Unix(0,0) 1970'i gösterir
	// ve bir arayüzde "1 Ocak 1970'te bitti" diye görünürdü.
	if ended > 0 {
		rel.FinishedAt = time.Unix(0, ended)
	}
	return rel, nil
}
