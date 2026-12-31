package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Deployment, trafiği alan sürümdür.
//
// Alan adı ve port `apps`'ten JOIN'le geliyor: ters vekil
// yapılandırmasını üretmek için gereken her şey TEK sorguda. Ayrı ayrı
// çekmek, iki sorgu arasında değişen bir alan adının yapılandırmayı
// tutarsız bırakmasına kapı açardı.
type Deployment struct {
	SleepAfterMinutes uint32
	// RequestLimit, rotanın parçası (App.RequestLimit).
	RequestLimit uint32
	// Pages de öyle (App.Pages); önizlemeye geçmez.
	Pages       SitePages
	AsleepSince int64

	AppID     string
	ReleaseID string

	Domain        string
	ContainerPort uint32

	// Replicas, uygulamanın İSTENEN replika sayısıdır.
	//
	// Domain ve ContainerPort gibi apps'ten denormalize ediliyor. Sebebi
	// somut: ters vekil yapılandırması bu satırdan üretiliyor ve indeksi
	// bu sayının ÜSTÜNDE kalan replikalar rotalanmamalı. Sayı burada
	// olmasaydı uzlaştırıcı her uygulama için ayrı bir sorgu atardı.
	Replicas uint32

	// WWW ve Redirects, Domain gibi apps'ten denormalize edilir: rota
	// adları (appnames.Names) bu satırdan üretilir.
	WWW       bool
	Redirects []string
	// Gate, Kadran parolasının özeti (App.Gate); rotanın parçası.
	Gate         string
	StartSeconds uint32
	StopFirst    bool

	ActivatedAt time.Time
	// AppCreatedAt, uygulamanın oluşturulduğu an; trafik sayaçlarının anahtarına
	// girer (proxydrv.TrafficKey).
	AppCreatedAt time.Time
}

// ErrNoDeployment, uygulamanın canlı bir sürümü olmadığını bildirir.
var ErrNoDeployment = errors.New("the app has no active release")

// ErrNoPreviousDeployment, geri alınacak bir sürüm olmadığını bildirir.
//
// ErrNoDeployment'tan AYRI: "hiç dağıtılmamış" ile "dağıtılmış ama geri
// alınacak öncesi yok" farklı durumlar ve kullanıcıya farklı şey
// söylenmeli. İlk dağıtımdan sonra geri alma denemesi bu ikincisidir.
var ErrNoPreviousDeployment = errors.New("no previous release to roll back to")

// SetActiveRelease, trafiği bir sürüme çevirir.
//
// ⚠ Bu çağrı ters vekile DOKUNMAZ; yalnızca kontrol düzlemindeki gerçeği
// günceller. Caddy'ye yükleme ayrı bir adım ve SIRASI ÖNEMLİ: önce
// buraya yazılır, sonra yapılandırma üretilip yüklenir. Ters yapılsaydı,
// arada düşen bir kadrand canlıda kayıtsız bir rota bırakırdı ve bir
// sonraki uzlaştırma onu SESSİZCE silerdi.
//
// ── Ekle-sadece: eskisi KAPATILIR, yenisi EKLENİR ───────────────────
//
// Göç 0005'ten beri `deployments` bir GEÇMİŞ. Aktivasyon artık üzerine
// yazmıyor; açık satır kapanıyor ve yeni bir satır açılıyor. İkisi TEK
// transaction'da: arada düşen bir kadrand, uygulamayı hiç aktif sürümü
// olmayan bir durumda bırakırdı ve bir sonraki uzlaştırma siteyi
// internetten düşürürdü.
//
// Sürümün BUILT olduğu burada kontrol edilmiyor: şemadaki tetikleyici
// zorluyor ve orada olması, bu yolu atlayan bir çağıranın da aynı
// kısıta çarpmasını sağlıyor.
func (s *Store) SetActiveRelease(ctx context.Context, appID, releaseID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("could not write the active release (%s/%s): %w", appID, releaseID, err)
	}
	defer func() { _ = tx.Rollback() }()

	var current string
	err = tx.QueryRowContext(ctx,
		`SELECT release_id FROM deployments
		 WHERE app_id = ? AND deactivated_at IS NULL`, appID).Scan(&current)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Aktif sürüm yok; doğrudan açılacak.
	case err != nil:
		return fmt.Errorf("could not read the open deployment (%s): %w", appID, err)
	case current == releaseID:
		// ZATEN AKTİF — hiçbir şey yapılmıyor.
		//
		// Kapatıp yeniden açmak geçmişe sahte bir giriş eklerdi ve geri
		// alma "önceki sürüm" diye AYNI sürümü bulurdu. Yani bu dal bir
		// verimlilik kısayolu değil, doğruluk şartı.
		return tx.Commit()
	}

	// Dağıtım ve geri alma yeni sürümle aynı işlemde uyandırır.
	if _, err := tx.ExecContext(ctx, `UPDATE apps SET asleep_since=0 WHERE id=? AND asleep_since<>0`, appID); err != nil {
		return fmt.Errorf("could not clear sleep state of %s: %w", appID, err)
	}
	now := time.Now().UnixNano()

	// MAX(...) neden: sistem saati NTP düzeltmesiyle GERİ gidebilir ve
	// şemadaki `deactivated_at >= activated_at` kısıtı patlardı — yani bir
	// saat düzeltmesi dağıtımı başarısız kılardı. Sıralamanın otoritesi
	// zaten `seq`; zaman damgaları insan içindir.
	if _, err := tx.ExecContext(ctx,
		`UPDATE deployments SET deactivated_at = MAX(activated_at, ?)
		 WHERE app_id = ? AND deactivated_at IS NULL`, now, appID); err != nil {
		return fmt.Errorf("could not close the previous deployment (%s): %w", appID, err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO deployments (app_id, release_id, activated_at)
		 VALUES (?, ?, ?)`, appID, releaseID, now); err != nil {
		return fmt.Errorf("could not write the active release (%s/%s): %w", appID, releaseID, err)
	}

	return tx.Commit()
}

// ClearActiveRelease, uygulamayı trafikten çeker.
//
// Satır SİLİNMEZ, KAPATILIR. Silmek geri almanın dayandığı geçmişi yok
// ederdi: trafikten çekilmiş bir uygulamayı tekrar canlıya almak, en son
// hangi sürümün çalıştığını bilmeyi gerektirir.
func (s *Store) ClearActiveRelease(ctx context.Context, appID string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE deployments SET deactivated_at = MAX(activated_at, ?)
		 WHERE app_id = ? AND deactivated_at IS NULL`,
		time.Now().UnixNano(), appID); err != nil {
		return fmt.Errorf("could not close the active release (%s): %w", appID, err)
	}
	return nil
}

// PreviousActiveRelease, geri almanın hedefini döndürür: en son KAPANMIŞ
// dağıtım satırının sürümü.
//
// ── Neden `releases.seq - 1` DEĞİL ──────────────────────────────────
//
// Sürüm sırası aktivasyon geçmişi değildir. r5 canlıyken r3'e geri
// alınırsa, bir sonraki geri alma r2'ye değil r5'e gitmelidir — çünkü
// gerçekten canlı olan en son önceki sürüm odur. Bu soruyu yalnızca
// geçmiş cevaplayabilir.
//
// Sıralama `seq` ile: zaman damgası iki aktivasyonu aynı nanosaniyeye
// düşürebilir ve hedef belirsizleşirdi.
func (s *Store) PreviousActiveRelease(ctx context.Context, appID string) (string, error) {
	var releaseID string
	err := s.db.QueryRowContext(ctx,
		`SELECT release_id FROM deployments
		 WHERE app_id = ? AND deactivated_at IS NOT NULL
		 ORDER BY seq DESC LIMIT 1`, appID).Scan(&releaseID)

	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w (%s)", ErrNoPreviousDeployment, appID)
	}
	if err != nil {
		return "", fmt.Errorf("could not read the previous deployment (%s): %w", appID, err)
	}
	return releaseID, nil
}

// ActiveDeployment, tek bir uygulamanın canlı sürümünü döndürür.
func (s *Store) ActiveDeployment(ctx context.Context, appID string) (Deployment, error) {
	row := s.db.QueryRowContext(ctx, deploymentSelect+` AND d.app_id = ?`, appID)

	d, err := scanDeployment(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Deployment{}, fmt.Errorf("%w (%s)", ErrNoDeployment, appID)
	}
	if err != nil {
		return Deployment{}, fmt.Errorf("could not read the active release (%s): %w", appID, err)
	}
	return d, nil
}

// ActiveDeployments, TÜM uygulamaların canlı sürümlerini döndürür.
//
// ── Neden hepsi? ────────────────────────────────────────────────────
//
// Caddy'nin `POST /load` ucu kök nesnenin TAMAMINI değiştiriyor. Tek bir
// uygulamadan üretilmiş bir yapılandırma, diğer uygulamaların rotalarını
// SİLER — yani bir dağıtım, alakasız bir siteyi internetten düşürür.
//
// Bu yüzden ters vekil yapılandırması her seferinde BURADAN, tüm
// dağıtımlardan üretiliyor. K-054 aynı hatayı geri okuma tarafında da
// yakalıyor: eksik üretilmiş bir yapılandırma artık doğrulamadan geçmez.
//
// Sıralama BELİRLENİMLİ (app_id): aynı durumdan aynı JSON çıkmazsa
// "yüklediğim şey canlıda mı" karşılaştırması gürültüye boğulurdu.
func (s *Store) ActiveDeployments(ctx context.Context) ([]Deployment, error) {
	rows, err := s.db.QueryContext(ctx, deploymentSelect+` ORDER BY d.app_id`)
	if err != nil {
		return nil, fmt.Errorf("could not read active releases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Deployment
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			return nil, fmt.Errorf("could not decode an active release row: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		// Yutulmuyor: yarım okunmuş bir liste, ters vekilde EKSİK bir
		// yapılandırma demek — yani sessizce düşen siteler.
		return nil, fmt.Errorf("error while reading active releases: %w", err)
	}
	return out, nil
}

// deploymentSelect, YALNIZCA açık (canlı) dağıtımları seçer.
//
// ⚠ `deactivated_at IS NULL` filtresi burada, sabitin İÇİNDE duruyor ve
// çağıranlara bırakılmıyor. Göç 0005'ten sonra tablo geçmiş tuttuğu için
// filtresiz bir sorgu, her uygulamanın ESKİ sürümlerini de döndürürdü;
// ters vekil yapılandırması Caddy'ye `POST /load` ile KÖK nesne olarak
// gittiği için bu, tek seferde TÜM siteleri yanlış upstream'lere
// bağlardı. Filtreyi unutmayı mümkün kılmamak, hatırlamaktan güvenli.
const deploymentSelect = `
	SELECT d.app_id, d.release_id, d.activated_at, a.domain, a.container_port, a.replicas,
	       a.www, a.redirects_json, COALESCE((SELECT p.gate FROM apps p WHERE p.id = a.preview_of), a.gate), a.start_seconds, a.stop_first, a.created_at, a.sleep_after_minutes,a.asleep_since,
	       COALESCE((SELECT p.request_limit FROM apps p WHERE p.id = a.preview_of), a.request_limit), a.pages_json
	FROM deployments d
	JOIN apps a ON a.id = d.app_id
	WHERE d.deactivated_at IS NULL`

func scanDeployment(sc scanner) (Deployment, error) {
	var (
		d           Deployment
		activatedAt int64
		createdAt   int64
		redirects   string
	)
	if err := sc.Scan(&d.AppID, &d.ReleaseID, &activatedAt,
		&d.Domain, &d.ContainerPort, &d.Replicas,
		&d.WWW, &redirects, &d.Gate, &d.StartSeconds, &d.StopFirst, &createdAt, &d.SleepAfterMinutes, &d.AsleepSince, &d.RequestLimit, &d.Pages); err != nil {
		return Deployment{}, err
	}
	var err error
	if d.Redirects, err = unmarshalNames(redirects); err != nil {
		return Deployment{}, err
	}
	d.ActivatedAt = time.Unix(0, activatedAt)
	d.AppCreatedAt = time.Unix(0, createdAt)
	return d, nil
}
