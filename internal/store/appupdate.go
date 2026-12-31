package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/erkanrzgc/kadran/internal/appnames"
)

// ErrDomainTaken, alan adının BAŞKA bir uygulamaya ait olduğunu bildirir.
//
// ErrAppExists'ten ayrı olması şart. İkisi de SQLite'ta aynı hata sınıfını
// (SQLITE_CONSTRAINT_UNIQUE) üretiyor ve tek bir hataya indirgemek,
// "yeni-uygulama zaten var" gibi hem yanlış hem de yanlış alanı gösteren
// bir mesaj demekti — kullanıcı var olmayan bir kimliği aramaya çıkardı.
var ErrDomainTaken = errors.New("domain belongs to another app")

// AppUpdate, bir uygulama tanımında DEĞİŞTİRİLEBİLİR alanlardır.
//
// ── Neden işaretçi? ──────────────────────────────────────────────────
//
// `nil` = "dokunma", işaret edilen değer = "bu yap". Ayrım gerçek bir
// ihtiyaç: boş dize hem `Domain` hem `HealthPath` için GEÇERLİ bir değer
// ("ters vekilde görünme", "HTTP yoklaması yapma"). Düz bir struct'ta
// "belirtilmedi" ile "temizle" aynı sıfır değere düşerdi ve alanı
// doldurmayan her istemci onları SESSİZCE silerdi.
//
// `Replicas` aynı hataya düşse doğrulayıcıya çarpardı (0 replika
// reddediliyor) — yani sessizce kaybolabilecek iki alan, tam da bu işin
// var olma sebebi olan ikisi.
//
// ── Neden bu dört alan? ──────────────────────────────────────────────
//
// Her biri için "bu değişiklik NE ZAMAN etkili olur" sorusunun ölçülmüş
// bir cevabı var:
//
//	Domain     → uzlaştırma anında (rota apps.domain'den JOIN'le üretilir)
//	Replicas   → BİR SONRAKİ dağıtımda (uzlaştırıcı konteyner yaratmaz)
//	HealthPath → BİR SONRAKİ dağıtımda (kapı yoklamayı orada okur)
//	GitBranch  → istemcinin bir sonraki sha çözümünde (sunucu kullanmaz)
//
// ⚠ `ContainerPort` KASTEN YOK. store.Deployment onu `apps`'ten JOIN'le
// CANLI okuyor (deployments.go), yani değiştirmek bir sonraki uzlaştırmada
// ters vekili — çalışan konteynerlerin DİNLEMEDİĞİ — yeni porta yönlendirir
// ve siteyi anında düşürür. Portu değiştirmek yeni bir dağıtım gerektirir;
// dağıtımsız temsil edilebilir olması bir tuzaktı.
//
// Git kaynağı (host/owner/repo) da yok: deponun değişmesi güncelleme değil,
// başka bir uygulamadır.
type AppUpdate struct {
	AddPart           *AppPart
	RemovePart        string
	SleepAfterMinutes *uint32
	RequestLimit      *uint32
	Pages             *SitePages
	Previews          *Previews
	Domain            *string
	GitBranch         *string
	HealthPath        *string
	Replicas          *uint32

	// Env, EKLENECEK ya da GÜNCELLENECEK ortam değişkenleridir; adı
	// geçmeyen anahtarlara dokunulmaz. EnvRemove ise silinecek
	// anahtarlardır.
	//
	// ── Neden işaretçi DEĞİL, neden birleştirme? ─────────────────────
	//
	// Yukarıdaki dört alanın işaretçi olma sebebi presence: "belirtilmedi"
	// ile "temizle" ayrımı. Harita alanlarında bu ayrım proto3'te ZATEN
	// TEMSİL EDİLEMEZ — `map<string,string>` alanının presence'ı yoktur,
	// yani tel üzerinde "hiç verilmedi" ile "boş harita gönderildi" aynı
	// şeydir. İşaretçi eklemek bu gerçeği değiştirmez, yalnızca Go
	// tarafında var olmayan bir bilgiyi varmış gibi gösterirdi.
	//
	// Dolayısıyla "tamamen değiştir" semantiği dürüstçe uygulanamaz:
	// `-env` yazmayan HER güncelleme bütün env'i silerdi. Birleştirme bir
	// kullanılabilirlik tercihi değil, şemanın temsil edebildiği tek
	// doğru davranış.
	//
	// Silme bu yüzden AYRI bir alan: birleştirme tek başına bir anahtarı
	// kaldıramaz ve boş dizeye ayarlamak silmek değildir (konteyner
	// değişkeni tanımlı ama boş görür — "tanımlı mı" diye bakan uygulama
	// yanlış cevap alır).
	//
	// Etki zamanı: BİR SONRAKİ dağıtımda. Docker çalışan bir konteynerin
	// ortamını değiştiremez; bu altyapının kısıtı, bizim tercihimiz
	// değil. Çağıran bunu kullanıcıya SÖYLEMEK zorunda.
	Env       map[string]string
	EnvRemove []string

	// Volumes, EKLENECEK ya da GÜNCELLENECEK hacimlerdir; VolumeRemove
	// ise AYIRILACAK hacim adlarıdır.
	//
	// Semantik env ile aynı ve sebebi de aynı: proto3'te `repeated`
	// alanların da presence'ı yoktur, yani "hiç verilmedi" ile "boş liste
	// gönderildi" tel üzerinde ayırt edilemez. Tamamen değiştirme
	// semantiği, `-volume` yazmayan her güncellemenin bütün bağlamaları
	// silmesi demekti.
	//
	// Birleştirme ADA göre yapılır: aynı ada sahip bir hacim, bağlama
	// noktası değişse bile AYNI hacimdir — diskte aynı dizini gösterir.
	// Bağlama noktasına göre eşleştirmek, yolu değiştiren bir
	// güncellemenin diskte ikinci bir dizin doğurmasına yol açardı.
	//
	// ⚠ VolumeRemove VERİYİ SİLMEZ, yalnızca bağlamayı kaldırır.
	// Diskteki dizin olduğu gibi kalır. Yıkıcı olan asla örtük olmaz.
	Volumes      []VolumeMount
	VolumeRemove []string

	// WWW, www eşini açar/kapatır (nil = dokunma). RedirectAdd/RedirectRemove
	// açık adları env gibi BİRLEŞTİRİR: proto3'te repeated alanın presence'ı
	// yok. Önce eklenir sonra çıkarılır; olmayan adı çıkarmak sessizdir.
	WWW            *bool
	RedirectAdd    []string
	RedirectRemove []string

	// Gate, Kadran parolasının özetini değiştirir (nil = dokunma, "" = kaldır).
	Gate         *string
	StartSeconds *uint32
	StopFirst    *bool
	DailyBackup  *bool

	Image     *string
	ImageUser *string

	// PreDeploy ve PostDeploy, dağıtım komutları (nil = dokunma, "" = kaldır).
	PreDeploy  *string
	PostDeploy *string

	Build *AppBuild
}

// IsEmpty, hiçbir alanın belirtilmediğini söyler.
func (u AppUpdate) IsEmpty() bool {
	return u.AddPart == nil && u.RemovePart == "" && u.Domain == nil && u.GitBranch == nil &&
		u.SleepAfterMinutes == nil && u.RequestLimit == nil && u.Pages == nil &&
		u.Previews == nil &&
		u.HealthPath == nil && u.Replicas == nil &&
		len(u.Env) == 0 && len(u.EnvRemove) == 0 &&
		len(u.Volumes) == 0 && len(u.VolumeRemove) == 0 &&
		u.WWW == nil && len(u.RedirectAdd) == 0 && len(u.RedirectRemove) == 0 &&
		u.Gate == nil && u.StartSeconds == nil && u.StopFirst == nil &&
		u.DailyBackup == nil && u.Image == nil && u.ImageUser == nil &&
		u.PreDeploy == nil && u.PostDeploy == nil && u.Build == nil
}

// ChangesNames, güncellemenin www değerini ya da sonuç ad listesini
// GERÇEKTEN değiştirip değiştirmediğini söyler (ChangesDomain gibi "değişti
// mi" sorusu: çağıran bunu ters vekili yeniden uzlaştırmak için kullanır).
func (u AppUpdate) ChangesNames(current App) bool {
	next := u.Apply(current)
	return next.WWW != current.WWW ||
		!slices.Equal(sortedNames(next.Redirects), sortedNames(current.Redirects))
}

// ChangesEnv, güncellemenin ortam değişkenlerine dokunup dokunmadığını
// söyler.
//
// Çağıran bunu kullanıcıyı UYARMAK için kullanıyor: env değişti ama
// çalışan konteynerler hâlâ eskisini taşıyor. "Değişti mi" değil
// "belirtildi mi" sorusu yeterli — aynı değeri yeniden yazan bir
// güncelleme de kullanıcının yeni bir dağıtım beklediğini gösterir.
func (u AppUpdate) ChangesEnv() bool {
	return len(u.Env) > 0 || len(u.EnvRemove) > 0
}

// ChangesVolumes, guncellemenin hacimlere dokunup dokunmadigini soyler.
//
// ChangesEnv ile ayni gerekce: cagiran bunu kullaniciyi UYARMAK icin
// kullaniyor, cunku baglama ancak bir sonraki dagitimda kuruluyor.
func (u AppUpdate) ChangesVolumes() bool {
	return len(u.Volumes) > 0 || len(u.VolumeRemove) > 0
}

// ChangesDomain, güncellemenin alan adını GERÇEKTEN değiştirip
// değiştirmediğini söyler.
//
// "Belirtildi mi" değil "değişti mi" sorusu soruluyor: çağıran bunu ters
// vekili yeniden uzlaştırmak için kullanıyor ve aynı değeri yeniden yazan
// bir güncelleme yüzünden bütün sitelerin yapılandırmasını yeniden
// yüklemenin gereği yok.
func (u AppUpdate) ChangesDomain(current string) bool {
	return u.Domain != nil && *u.Domain != current
}

// Apply, güncellemeyi bir KOPYAYA uygular ve sonucu döner.
//
// Çağıranın (API katmanı) doğrulamayı BİRLEŞTİRİLMİŞ tanıma yapabilmesi
// için var. Deltayı tek başına doğrulamak yetmezdi: tek başına geçerli
// görünen bir değişiklik, mevcut durumla birleşince geçersiz bir tanım
// üretebilir ve o tanım diske yazılırdı.
//
// Değer alıcı KASITLI — girdi struct'ı değişmez, yeni bir kopya döner.
func (u AppUpdate) Apply(app App) App {
	u.applyTo(&app)
	return app
}

func (u AppUpdate) applyTo(app *App) {
	if u.SleepAfterMinutes != nil {
		app.SleepAfterMinutes = *u.SleepAfterMinutes
	}
	if u.Previews != nil {
		app.Previews = *u.Previews
	}
	if u.Domain != nil {
		app.Domain = *u.Domain
	}
	if u.GitBranch != nil {
		app.GitBranch = *u.GitBranch
	}
	if u.HealthPath != nil {
		app.HealthPath = *u.HealthPath
	}
	if u.Replicas != nil {
		app.Replicas = *u.Replicas
	}
	u.applyParts(app)
	applyEnv(app, u.Env, u.EnvRemove)
	applyVolumes(app, u.Volumes, u.VolumeRemove)
	if u.WWW != nil {
		app.WWW = *u.WWW
	}
	applyRedirects(app, u.RedirectAdd, u.RedirectRemove)
	if u.StartSeconds != nil {
		app.StartSeconds = *u.StartSeconds
	}
	if u.StopFirst != nil {
		app.StopFirst = *u.StopFirst
	}
	if u.DailyBackup != nil {
		app.DailyBackup = *u.DailyBackup
	}
	if u.Image != nil {
		app.Image = *u.Image
	}
	if u.ImageUser != nil {
		app.ImageUser = *u.ImageUser
	}
	if u.PreDeploy != nil {
		app.PreDeploy = *u.PreDeploy
	}
	if u.PostDeploy != nil {
		app.PostDeploy = *u.PostDeploy
	}
	if u.RequestLimit != nil {
		app.RequestLimit = *u.RequestLimit
	}
	if u.Pages != nil {
		app.Pages = *u.Pages
	}
	if u.Gate != nil {
		app.Gate = *u.Gate
	}
	if u.Build != nil {
		app.Build = *u.Build
	}
}

// applyRedirects, açık adları YENİ bir dilime birleştirir (applyEnv ile aynı
// gerekçe: dilim kopyası alttaki diziyi paylaşır). Önce ekle, sonra çıkar.
func applyRedirects(app *App, add, remove []string) {
	if len(add) == 0 && len(remove) == 0 {
		return
	}
	merged := make([]string, 0, len(app.Redirects)+len(add))
	merged = append(merged, app.Redirects...)
	merged = append(merged, add...)
	merged = slices.DeleteFunc(merged, func(n string) bool { return slices.Contains(remove, n) })
	app.Redirects = sortedNames(merged)
}

// applyEnv, birleştirmeyi YENİ bir haritaya yapar.
//
// ── Neden kopya? ─────────────────────────────────────────────────────
//
// `Apply` değer alıcılı ve kopya döndürüyor, ama Go'da struct kopyası
// haritayı DERİN kopyalamaz: kopyadaki `Env` ile orijinaldeki aynı
// haritayı gösterir. Doğrudan üzerine yazmak, API katmanının yalnızca
// DOĞRULAMAK için aldığı geçici birleşimin mevcut kaydı da değiştirmesi
// demekti — ve o kayıt hemen ardından "eski değer" olarak okunuyor.
// Doğrulama, doğruladığı şeyi değiştiremez.
//
// ── Sıra: önce yaz, sonra sil ────────────────────────────────────────
//
// Aynı anahtar hem Env'de hem EnvRemove'da geçerse silme kazanır. Bu
// durum API katmanında zaten ÇELİŞKİ olarak reddediliyor, yani buraya
// ulaşmamalı; yine de davranış belirsiz bırakılmıyor. Belirsiz bırakılan
// her sıra, bir gün haritanın gezilme sırasına bağlı bir hata üretir.
func applyEnv(app *App, set map[string]string, remove []string) {
	if len(set) == 0 && len(remove) == 0 {
		return
	}
	merged := make(map[string]string, len(app.Env)+len(set))
	for k, v := range app.Env {
		merged[k] = v
	}
	for k, v := range set {
		merged[k] = v
	}
	for _, k := range remove {
		delete(merged, k)
	}
	app.Env = merged
}

// applyVolumes, hacim birleştirmesini YENİ bir dilime yapar.
//
// ── Neden kopya? ─────────────────────────────────────────────────────
//
// applyEnv ile aynı gerekçe, bir derece daha sinsi: Go'da dilim kopyası
// ALTTAKİ DİZİYİ paylaşır. Yerinde değiştirmek yalnızca geçici birleşimi
// değil, `current` olarak tutulan mevcut kaydı da bozardı.
//
// ── Eşleştirme ADA göre ──────────────────────────────────────────────
//
// Bağlama noktasına göre eşleştirmek akla yakındı ama yanlış olurdu:
// yolu değiştiren bir güncelleme, diskte AYNI dizini gösteren ikinci bir
// giriş doğururdu. Ad, hacmin diskteki kimliğidir.
//
// Sıra: önce yaz, sonra ayır — API katmanı çelişkiyi zaten reddediyor,
// yine de davranış belirsiz bırakılmıyor.
func applyVolumes(app *App, set []VolumeMount, remove []string) {
	if len(set) == 0 && len(remove) == 0 {
		return
	}
	merged := make([]VolumeMount, 0, len(app.Volumes)+len(set))
	merged = append(merged, app.Volumes...)

	for _, v := range set {
		replaced := false
		for i := range merged {
			if merged[i].Name == v.Name {
				merged[i] = v
				replaced = true
				break
			}
		}
		if !replaced {
			merged = append(merged, v)
		}
	}

	for _, name := range remove {
		for i := range merged {
			if merged[i].Name == name {
				merged = append(merged[:i], merged[i+1:]...)
				break
			}
		}
	}
	app.Volumes = sortedVolumes(merged)
}

// UpdateApp, var olan bir uygulamanın değiştirilebilir alanlarını yazar.
//
// ── Neden oku-değiştir-yaz, dinamik SQL değil? ───────────────────────
//
// Belirtilen alanlara göre SQL cümlesi kurmak akla yakın ama sütun listesi
// çalışma zamanında oluşurdu. Bunun yerine satır aynı transaction içinde
// OKUNUYOR, bellekte değiştiriliyor ve SABİT bir UPDATE ile geri
// yazılıyor. Değişmeyen alanlar kendi değerleriyle yeniden yazılır.
//
// Asıl kazanç, cümlenin ADLANDIRMADIĞI sütunlar: `release_seq`,
// `created_at`, `container_port`, `id`, git kaynağı ve limitler burada
// hiç geçmiyor, yani bu yoldan DEĞİŞTİRİLEMEZLER. Sayacın sıfırlanması
// özellikle sinsi olurdu: bir sonraki sürüm yine "r1" adını alır ve hostta
// VAR OLAN konteynerleri adresler — iki farklı commit, aynı ad.
func (s *Store) UpdateApp(ctx context.Context, id string, upd AppUpdate) (App, error) {
	// Yeni değerler birleştirmeden ÖNCE mühürleniyor: birleşik haritada
	// hangisinin düz olduğu artık bilinmezdi (K-123).
	if err := s.sealUpdate(id, &upd); err != nil {
		return App{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return App{}, fmt.Errorf("could not begin the update transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	app, err := scanApp(tx.QueryRowContext(ctx, appSelect+` WHERE id = ?`, id))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return App{}, fmt.Errorf("%w: %s", ErrAppNotFound, id)
	case err != nil:
		return App{}, fmt.Errorf("could not read the app: %w", err)
	}

	// Ad denetimi yalnız domain ya da ad kümesi DEĞİŞİNCE: önceden var olan
	// bir çakışma (eski sürümden kalmış) ilgisiz -replicas/-env/-branch
	// güncellemelerini kilitlememeli. Değişim sorusu yazılmadan ÖNCE sorulur.
	namesMoved := upd.ChangesDomain(app.Domain) || upd.ChangesNames(app)
	upd.applyTo(&app)
	app.UpdatedAt = time.Now()

	if namesMoved {
		if err := checkNames(ctx, tx, appnames.Owner{
			AppID: app.ID, Domain: app.Domain, WWW: app.WWW, Redirects: app.Redirects,
		}); err != nil {
			return App{}, err
		}
	}
	redirects, err := marshalNames(app.Redirects)
	if err != nil {
		return App{}, err
	}

	// Birleştirilmiş harita yeniden serileştiriliyor. Sütun cümleye
	// EKLENMEZSE `-env` sessizce işlemsiz kalır: fonksiyon güncellenmiş
	// struct'ı döndürür, kullanıcı "başarılı" görür, diskteki satır
	// değişmez. Bu, ölçek küçültmedeki hatanın (K-080) birebir şekli.
	env, err := json.Marshal(sortedArgs(app.Env))
	if err != nil {
		return App{}, fmt.Errorf("could not serialize environment variables: %w", err)
	}

	vols, err := json.Marshal(sortedVolumes(app.Volumes))
	if err != nil {
		return App{}, fmt.Errorf("could not serialize volumes: %w", err)
	}

	parts, err := json.Marshal(app.Parts)
	if err != nil {
		return App{}, err
	}

	states, err := json.Marshal(app.PartStates)
	if err != nil {
		return App{}, err
	}

	previews, err := json.Marshal(app.Previews)
	if err != nil {
		return App{}, fmt.Errorf("could not encode previews: %w", err)
	}
	const q = `
		UPDATE apps SET
			parts_json = ?, part_states_json = ?, previews_json = ?,
			git_branch = ?, health_path = ?, domain = ?, replicas = ?,
			env_json = ?, volumes_json = ?, updated_at = ?,
			www = ?, redirects_json = ?, gate = ?, start_seconds = ?, stop_first = ?,
			image = ?, image_user = ?, daily_backup = ?, pre_deploy = ?, post_deploy = ?, sleep_after_minutes = ?,
			build_auto = ?, build_kind = ?, build_start = ?, request_limit = ?, pages_json = ?
		WHERE id = ?`

	if _, err := tx.ExecContext(ctx, q, string(parts), string(states), string(previews),
		app.GitBranch, app.HealthPath, app.Domain, app.Replicas,
		string(env), string(vols), app.UpdatedAt.UnixNano(),
		app.WWW, redirects, app.Gate, app.StartSeconds, app.StopFirst,
		app.Image, app.ImageUser, app.DailyBackup, app.PreDeploy, app.PostDeploy, app.SleepAfterMinutes,
		app.Build.Auto, app.Build.Kind, app.Build.Start, app.RequestLimit, app.Pages, app.ID,
	); err != nil {
		if isUniqueViolation(err) {
			// Kimlik değişmiyor, dolayısıyla ihlal edilebilecek TEK kısıt
			// alan adı indeksidir.
			return App{}, domainConflict(ctx, tx, app.Domain, app.ID, err)
		}
		return App{}, fmt.Errorf("could not update the app (%s): %w", id, err)
	}

	if err := tx.Commit(); err != nil {
		return App{}, fmt.Errorf("could not commit the update (%s): %w", id, err)
	}
	return app, nil
}

// rowQuerier, *sql.DB ve *sql.Tx'in ortak yüzeyidir.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// domainConflict, alan adı çakışmasını SAHİBİNİ adlandırarak anlatır.
//
// ── Neden yazmadan ÖNCE kontrol edilmiyor? ───────────────────────────
//
// "Bu alan adı başkasında mı?" diye önden sormak akla yakın, ama o sorgu
// uygulamanın KENDİ satırını da bulur: `WHERE domain = ?` yazan bir
// kontrol, alan adına hiç dokunmayan bir güncellemeyi bile "çakışma" diye
// reddederdi ve `AND id != ?` yazmayı hatırlamaya bağlı kalırdı.
//
// Yazmayı DENEYİP hatayı açıklamak o sınıfı tamamen siler: bir satırı
// kendi değeriyle güncellemek benzersizlik indeksini zaten ihlal etmez.
// Kendiyle çakışma temsil edilemez hâle gelir — doğrulanan değil.
//
// Ek fayda: başarılı yolda fazladan sorgu yok.
func domainConflict(ctx context.Context, q rowQuerier, domain, selfID string, cause error) error {
	var owner string
	err := q.QueryRowContext(ctx,
		`SELECT id FROM apps WHERE domain = ? AND id != ?`, domain, selfID).Scan(&owner)
	if err != nil {
		// Sahibi bulunamadı. UYDURMUYORUZ: yanlış bir açıklama, hiç
		// açıklama olmamasından kötüdür — kullanıcıyı var olmayan bir
		// çakışmayı aramaya gönderir.
		return fmt.Errorf(
			"could not write the app (uniqueness violation, cause unknown): %w", cause)
	}
	return fmt.Errorf("%w: %q is already on app %q", ErrDomainTaken, domain, owner)
}

// Yalnız yeni parça mühürlenir. Diğerleri veritabanından mühürlü gelir.
func (s *Store) sealUpdate(id string, upd *AppUpdate) error {
	sealed, err := s.sealEnv(id, upd.Env)
	if err != nil {
		return err
	}
	upd.Env = sealed
	if upd.AddPart != nil {
		parts, _, err := s.sealParts(id, []AppPart{*upd.AddPart})
		if err != nil {
			return err
		}
		upd.AddPart = &parts[0]
	}
	return nil
}
