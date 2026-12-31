package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/erkanrzgc/kadran/internal/appnames"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrAppNotFound, istenen uygulamanın tanımlı olmadığını bildirir.
var ErrAppNotFound = errors.New("app not found")

// ErrAppExists, aynı kimlikle bir uygulamanın zaten var olduğunu bildirir.
var ErrAppExists = errors.New("app already exists")

// VolumeMount, kalıcı bir hacmin uygulamaya nasıl bağlandığıdır.
//
// Alan adları JSON'da SABİT: sütun serileştirilmiş hâlde saklandığı için
// bir alanı yeniden adlandırmak, diskteki mevcut satırları sessizce
// okunamaz hâle getirir. Değiştirmek gerekirse göç yazılmalı.
type VolumeMount struct {
	// Name, ^[a-z0-9][a-z0-9-]{0,63}$ — executor'ın kısıtıyla aynı.
	Name string `json:"name"`
	// MountPath, konteyner İÇİNDEKİ bağlama noktasıdır.
	MountPath string `json:"mount_path"`
	// ReadOnly, bağlamanın salt-okunur olduğunu söyler.
	//
	// ⚠ Kaybolması SESSİZ BİR YETKİ GENİŞLEMESİDİR: salt-okunur olması
	// istenen bir hacim yazılabilir bağlanır ve kimse fark etmez.
	ReadOnly bool `json:"read_only,omitempty"`
}

// AppBuild, Dockerfile'ı Kadran'ın yazdığı uygulamanın ayarları (K-209). Auto
// kapalıyken ötekiler boştur; açıkken boş olan depodan bulunur.
type AppBuild struct {
	Auto        bool
	Kind, Start string
}

// App, kontrol düzlemindeki bir uygulama tanımıdır.
//
// Alanlar proto'daki AppSpec ile birebir eşleşir. Dönüşüm internal/api
// içinde yapılır, internal/pbconv'da DEĞİL: pbconv, kadran-exec'in içe
// aktarma grafiğinde olduğu için ayrıcalıklı yüzey bütçesine yazılır
// (bkz. scripts/check-exec-surface.sh). kadrand tarafına ait bir
// dönüştürücüyü oraya koymak, ayrıcalıklı süreçle hiç ilgisi olmayan
// kodu root bütçesinden harcamak olurdu.
type App struct {
	SleepAfterMinutes uint32
	AsleepSince       int64
	// RequestLimit, bir ziyaretçinin dakikadaki istek sınırı (K-210); 0 yok.
	// Önizlemede asıl uygulamanınki okunur.
	RequestLimit uint32
	Pages        SitePages

	Previews                 Previews
	PreviewOf, PreviewBranch string

	ID string

	GitHost   string
	GitOwner  string
	GitRepo   string
	GitBranch string

	DockerfilePath string
	BuildArgs      map[string]string

	// Env, konteynere geçirilecek ortam değişkenleridir.
	//
	// ⚠ Değerleri `docker inspect` çıktısında düz metin görünür — sır
	// taşımamalıdır (göç 0006'daki gerekçeye bakın). Denetim kaydına
	// yalnızca ANAHTARLARI yazılır (audit.RedactEnv).
	//
	// Değişikliği BİR SONRAKİ dağıtımda etkili olur: Docker çalışan bir
	// konteynerin ortamını değiştiremez, bu bir tasarım tercihi değil
	// altyapının kısıtıdır.
	Env map[string]string

	// Volumes, kalıcı disk bağlamalarıdır.
	//
	// ⚠ HOST YOLU TAŞIMAZ — yalnızca hacim adı ve konteyner içindeki
	// bağlama noktası. Yolu executor kuruyor (göç 0007'deki gerekçe).
	//
	// Env gibi, değişikliği BİR SONRAKİ dağıtımda etkili olur: bağlama
	// konteyner oluşturulurken kuruluyor ve Docker onu sonradan
	// değiştiremez.
	Volumes []VolumeMount

	// WWW, www eşinin (example.com <-> www.example.com) açık olup olmadığıdır.
	// Eş domainden TÜRETİLİR ve saklanmaz (appnames.Partner); böylece domain
	// taşınınca eş de taşınır. Alt ad uygulamasında eş yoktur.
	WWW bool

	// Redirects, domaine 308 ile yönlenen ek adlardır (sıralı, tekrarsız;
	// yoksa nil).
	Redirects []string

	// Gate, uygulamanın önündeki Kadran parolasının SHA-256'sı (64 hex); boşsa
	// herkese açık (K-193).
	Gate         string
	Parts        []AppPart
	PartStates   map[string]PartState
	StartSeconds uint32
	StopFirst    bool
	DailyBackup  bool

	// PreDeploy ve PostDeploy, dağıtımda bir kez çalışan kabuk komutları; boşsa
	// yok (K-201).
	PreDeploy  string
	PostDeploy string

	// Image, hazır bir imajdan kurulan uygulamanın imajı; git alanları o zaman
	// sunucunun yazdığı yer tutuculardır (K-200).
	Image     string
	ImageUser string

	Build AppBuild

	ContainerPort uint32
	Replicas      uint32
	HealthPath    string
	Domain        string

	MemoryBytes uint64
	CPUMillis   uint32
	BlkioWeight uint32

	// ReleaseSeq, şimdiye kadar üretilmiş sürüm sayısı.
	ReleaseSeq uint32

	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateApp, yeni bir uygulama tanımı yazar.
//
// Zaman damgaları çağırandan alınmaz; sunucu saatinden yazılır. Çağırana
// bırakmak, geçmişe tarihli kayıtlar üretilebilmesi demekti.
func (s *Store) CreateApp(ctx context.Context, app App) (App, error) {
	if app.PreviewOf != "" || app.PreviewBranch != "" {
		return App{}, errors.New("use CreatePreview for preview slots")
	}
	// Normalleştirme DÖNEN yapıya da yazılıyor. Yalnızca serileştirmede
	// yapılsaydı `CreateApp`'in döndürdüğü kayıt ile `GetApp`'in okuduğu
	// kayıt ayrışırdı: biri nil, diğeri boş harita. Aynı satırı iki farklı
	// şekilde tanımlayan bir API, çağıranı her ikisine de hazırlıklı
	// olmaya zorlar.
	//
	// Değerler YAZILMADAN mühürleniyor (K-123); dönen kayıt da GetApp
	// gibi mühürlü değerleri taşıyor.
	sealed, err := s.sealEnv(app.ID, app.Env)
	if err != nil {
		return App{}, err
	}
	app.Env = sortedArgs(sealed)

	return s.insertApp(ctx, app, nil)
}

func (s *Store) insertApp(ctx context.Context, app App, preview *previewSource) (App, error) {
	now := time.Now()
	app.CreatedAt = now
	app.UpdatedAt = now
	app.ReleaseSeq = 0
	app.AsleepSince = 0

	args, err := json.Marshal(sortedArgs(app.BuildArgs))
	if err != nil {
		return App{}, fmt.Errorf("could not serialize build args: %w", err)
	}

	parts, rawParts, err := s.sealParts(app.ID, app.Parts)
	if err != nil {
		return App{}, err
	}
	app.Parts = parts
	app.PartStates = map[string]PartState{}

	app.Volumes = sortedVolumes(app.Volumes)
	vols, err := json.Marshal(app.Volumes)
	if err != nil {
		return App{}, fmt.Errorf("could not serialize volumes: %w", err)
	}

	app.Redirects = sortedNames(app.Redirects)
	redirects, err := marshalNames(app.Redirects)
	if err != nil {
		return App{}, err
	}

	// Ad denetimi ve yazma AYNI işlemde: arada başka bir yazar giremez.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return App{}, fmt.Errorf("could not begin the create transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if preview != nil {
		app.Env, err = preview.environment(ctx, tx, app)
		if err != nil {
			return App{}, err
		}
	}
	env, err := json.Marshal(app.Env)
	if err != nil {
		return App{}, fmt.Errorf("could not serialize environment variables: %w", err)
	}

	if err := checkNames(ctx, tx, appnames.Owner{
		AppID: app.ID, Domain: app.Domain, WWW: app.WWW, Redirects: app.Redirects,
	}); err != nil {
		return App{}, err
	}

	const q = `
		INSERT INTO apps (
			id, git_host, git_owner, git_repo, git_branch,
			dockerfile_path, build_args_json, env_json, volumes_json,
			container_port, replicas, health_path, domain,
			memory_bytes, cpu_millis, blkio_weight,
			release_seq, created_at, updated_at,
			www, redirects_json, gate, start_seconds, stop_first, parts_json,
			image, image_user, daily_backup, pre_deploy, post_deploy, sleep_after_minutes, preview_of, preview_branch,
			build_auto, build_kind, build_start, request_limit, pages_json
		) VALUES (?,?,?,?,?, ?,?,?,?, ?,?,?,?, ?,?,?, 0,?,?, ?,?,?,?,?,?, ?,?,?,?,?,?,?,?, ?,?,?,?,?)`

	_, err = tx.ExecContext(ctx, q,
		app.ID, app.GitHost, app.GitOwner, app.GitRepo, app.GitBranch,
		app.DockerfilePath, string(args), string(env), string(vols),
		app.ContainerPort, app.Replicas, app.HealthPath, app.Domain,
		app.MemoryBytes, app.CPUMillis, app.BlkioWeight,
		now.UnixNano(), now.UnixNano(),
		app.WWW, redirects, app.Gate, app.StartSeconds, app.StopFirst, rawParts,
		app.Image, app.ImageUser, app.DailyBackup, app.PreDeploy, app.PostDeploy, app.SleepAfterMinutes, app.PreviewOf, app.PreviewBranch,
		app.Build.Auto, app.Build.Kind, app.Build.Start, app.RequestLimit, app.Pages,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return App{}, explainCreateConflict(ctx, tx, app, err)
		}
		return App{}, fmt.Errorf("could not write the app: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return App{}, fmt.Errorf("could not commit the new app: %w", err)
	}
	return app, nil
}

// explainCreateConflict, benzersizlik ihlalinin HANGİ kısıttan geldiğini
// veritabanına sorar.
//
// ── Neden gerekli? ───────────────────────────────────────────────────
//
// Göç 0004'ten önce `apps` tablosundaki tek benzersizlik kısıtı birincil
// anahtardı, dolayısıyla "ihlal ⇒ kimlik zaten var" çıkarımı DOĞRUYDU.
// Alan adı indeksi o çıkarımı geçersiz kıldı: aynı hata sınıfı artık iki
// sebepten doğuyor ve eski eşleme, alan adı çakışmasını "uygulama zaten
// var: <henüz-yaratılmamış-kimlik>" diye raporlardı.
//
// Bu, K-056'nın sınıfı: bir mekanizma değişince ona dayanan çıkarımlar
// sessizce yalana döner. Sürücünün hata KODU bu ayrımı taşımıyor (ikisi
// de SQLITE_CONSTRAINT_UNIQUE) ve mesaj metnine bakmak sürücü sürümüne
// bağımlılık olurdu; tek dürüst kaynak veritabanının kendisi.
func explainCreateConflict(ctx context.Context, q rowQuerier, app App, cause error) error {
	// Kimlik ÖNCE sorulur. İki kısıt birden ihlal edilmişse kullanıcının
	// çözmesi gereken ilk şey kimliktir: alan adını düzeltmek yaratmayı
	// yine de geçirmezdi.
	var one int
	if err := q.QueryRowContext(ctx,
		`SELECT 1 FROM apps WHERE id = ?`, app.ID).Scan(&one); err == nil {
		return fmt.Errorf("%w: %s", ErrAppExists, app.ID)
	}
	return domainConflict(ctx, q, app.Domain, app.ID, cause)
}

// GetApp, tek bir uygulamayı okur. Yoksa ErrAppNotFound döner.
func (s *Store) GetApp(ctx context.Context, id string) (App, error) {
	row := s.db.QueryRowContext(ctx, appSelect+` WHERE id = ?`, id)

	app, err := scanApp(row)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return App{}, fmt.Errorf("%w: %s", ErrAppNotFound, id)
	case err != nil:
		return App{}, fmt.Errorf("could not read the app: %w", err)
	}
	return app, nil
}

// ListApps uygulamaları kimliğe göre sıralar, önizlemeleri asıl uygulamanın hemen altına koyar.
func (s *Store) ListApps(ctx context.Context) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, appSelect+` ORDER BY CASE WHEN preview_of = '' THEN id ELSE preview_of END, id`)
	if err != nil {
		return nil, fmt.Errorf("could not read apps: %w", err)
	}
	defer func() { _ = rows.Close() }()

	apps := []App{}
	for rows.Next() {
		app, err := scanApp(rows)
		if err != nil {
			return nil, fmt.Errorf("could not read an app row: %w", err)
		}
		apps = append(apps, app)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("could not read the app list: %w", err)
	}
	return apps, nil
}

// appSelect, sütun sırasını TEK BİR YERDE tutar.
//
// Sorgu başına ayrı bir liste yazmak, scanApp ile sıraların sessizce
// ayrışmasına açık olurdu: `git_owner` ve `git_repo` aynı tipte olduğu
// için yer değiştirdiklerinde derleme geçer, testler de büyük ihtimalle
// geçer, ve hata ancak yanlış depo derlendiğinde görülür.
//
// Önizlemenin parolası asıl uygulamanınkidir (K-202): kopyası tutulmaz, böylece
// değişen parola önizlemede eski hâliyle kalamaz. deploymentSelect de öyle.
const appSelect = `
	SELECT id, git_host, git_owner, git_repo, git_branch,
	       dockerfile_path, build_args_json, env_json, volumes_json,
	       container_port, replicas, health_path, domain,
	       memory_bytes, cpu_millis, blkio_weight,
	       release_seq, created_at, updated_at,
	       www, redirects_json, COALESCE((SELECT p.gate FROM apps p WHERE p.id = apps.preview_of), gate), start_seconds, stop_first, parts_json, part_states_json,
	       image, image_user, daily_backup, pre_deploy, post_deploy, sleep_after_minutes, asleep_since, preview_of, preview_branch, previews_json,
	       build_auto, build_kind, build_start,
	       COALESCE((SELECT p.request_limit FROM apps p WHERE p.id = apps.preview_of), request_limit), pages_json
	FROM apps`

func scanApp(sc scanner) (App, error) {
	var (
		app                     App
		argsJSON                string
		envJSON                 string
		volsJSON                string
		created, upd            int64
		redirectsJSON           string
		parts, states, previews string
	)
	err := sc.Scan(
		&app.ID, &app.GitHost, &app.GitOwner, &app.GitRepo, &app.GitBranch,
		&app.DockerfilePath, &argsJSON, &envJSON, &volsJSON,
		&app.ContainerPort, &app.Replicas, &app.HealthPath, &app.Domain,
		&app.MemoryBytes, &app.CPUMillis, &app.BlkioWeight,
		&app.ReleaseSeq, &created, &upd,
		&app.WWW, &redirectsJSON, &app.Gate, &app.StartSeconds, &app.StopFirst, &parts, &states,
		&app.Image, &app.ImageUser, &app.DailyBackup, &app.PreDeploy, &app.PostDeploy, &app.SleepAfterMinutes, &app.AsleepSince, &app.PreviewOf, &app.PreviewBranch, &previews,
		&app.Build.Auto, &app.Build.Kind, &app.Build.Start, &app.RequestLimit, &app.Pages,
	)
	if err != nil {
		return App{}, err
	}
	if err := json.Unmarshal([]byte(previews), &app.Previews); err != nil {
		return App{}, fmt.Errorf("could not decode preview settings: %w", err)
	}
	if err := json.Unmarshal([]byte(parts), &app.Parts); err != nil {
		return App{}, errors.New("invalid app parts")
	}
	if err := json.Unmarshal([]byte(states), &app.PartStates); err != nil {
		return App{}, errors.New("invalid part state")
	}
	if err := json.Unmarshal([]byte(argsJSON), &app.BuildArgs); err != nil {
		return App{}, fmt.Errorf("could not decode build args: %w", err)
	}
	if err := json.Unmarshal([]byte(envJSON), &app.Env); err != nil {
		return App{}, fmt.Errorf("could not decode environment variables: %w", err)
	}
	// "{}" nil DEĞİL boş harita üretir, ama "null" nil üretir — göç
	// öncesi yazılmış bir satır ya da elle yapılmış bir müdahale bunu
	// döndürebilir. Normalleştirme burada kapanıyor ki okuyucuların
	// hiçbiri nil kontrolü yapmak zorunda kalmasın.
	app.Env = sortedArgs(app.Env)
	if err := json.Unmarshal([]byte(volsJSON), &app.Volumes); err != nil {
		return App{}, fmt.Errorf("could not decode volumes: %w", err)
	}
	app.Volumes = sortedVolumes(app.Volumes)
	if app.Redirects, err = unmarshalNames(redirectsJSON); err != nil {
		return App{}, err
	}
	app.CreatedAt = time.Unix(0, created)
	app.UpdatedAt = time.Unix(0, upd)
	return app, nil
}

// sortedArgs, nil haritayı boş haritaya çevirir.
//
// encoding/json nil bir map'i "null" olarak yazar ve okurken nil'e
// çözer; şema ise DEFAULT '{}' diyor. İkisinin ayrışması, "argüman yok"
// durumunun yazma yoluna göre farklı temsil edilmesi demekti.
// (Anahtar sırası zaten encoding/json tarafından sıralanır.)
func sortedArgs(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// sortedVolumes, nil dilimi boş dilime çevirir ve ADA göre sıralar.
//
// ── Neden sıralama GEREKLİ? ──────────────────────────────────────────
//
// Haritalarda `encoding/json` anahtarları kendisi sıralıyor, dilimlerde
// SIRALAMIYOR. Sıralamadan yazmak, aynı hacim kümesinin çağrı sırasına
// göre farklı JSON üretmesi demekti: `-volume a -volume b` ile
// `-volume b -volume a` diskte FARKLI satırlar bırakır, `app show`
// çıktısı değişir ve iki kaydı karşılaştıran her şey yanlış "değişti"
// der.
//
// Ada göre sıralamak aynı kümeyi daima aynı bayta indirger.
func sortedVolumes(v []VolumeMount) []VolumeMount {
	if v == nil {
		return []VolumeMount{}
	}
	out := make([]VolumeMount, len(v))
	copy(out, v)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// isUniqueViolation, hatanın birincil anahtar/benzersizlik ihlali olup
// olmadığını söyler.
//
// Mesaj metnine bakmak yerine sürücünün hata KODUNA bakılıyor: metin
// yerelleştirilebilir ve sürücü sürümleri arasında değişir, kod değişmez.
func isUniqueViolation(err error) bool {
	var serr *sqlite.Error
	if !errors.As(err, &serr) {
		return false
	}
	// Birincil (SQLITE_CONSTRAINT) ve genişletilmiş (…_PRIMARYKEY,
	// …_UNIQUE) kodların hepsi aynı sınıfı gösterir.
	switch serr.Code() {
	case sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY, sqlite3.SQLITE_CONSTRAINT_UNIQUE:
		return true
	}
	return false
}

// SetAsleep uyku başlangıcını Unix saniyesi olarak yazar. Sıfır uyandığını gösterir.
func (s *Store) SetAsleep(ctx context.Context, id string, since int64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE apps SET asleep_since=? WHERE id=?`, since, id)
	if err != nil {
		return fmt.Errorf("could not save sleep state of %s: %w", id, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrAppNotFound, id)
	}
	return nil
}
