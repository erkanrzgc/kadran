# Uygulama başına Postgres, PR 2: kurulum, durum, silme

**Amaç:** `kadran db create/status/delete` çalışır; veritabanı durursa ve sunucu yeniden başlarsa kendiliğinden kalkar.

**Mimari:** İmaj Kadran'ın deposundan derlenir. `internal/appdb` kurulum akışını yürütür, `internal/store`
kaydı tutar, `internal/api` RPC'leri sunar. Yürütücüye eklenen tek şey `db` sürümünün ağ takma adıdır.

**Tasarım:** [docs/specs/2026-12-23-uygulama-postgres-design.md](../specs/2026-12-23-uygulama-postgres-design.md), bölüm 1, 2, 3, 5, 8, 9 (K-171).
Bu PR tek başına yayınlanmaz: yedek (PR 3) ve geri yükleme (PR 4) olmadan sürüm yok.

## Genel kurallar

- Yeni yetenek, `--privileged`, sunucu dizini bağı, açık port, imaj çekme yetkisi yok.
- Yürütücü sınırı 2981 satır. Takma ad eklendikten sonra ölçülür; aşarsa sayıyla **kullanıcıya** sorulur.
- Veritabanı işlemlerinin hepsi uygulama kilidini (`acquireApp`) alır.
- Parola ekrana, günlüğe, denetim kaydına yazılmaz. Yorum ve belge Türkçe, kullanıcı metni İngilizce.
- Önce test. Yazan Claude, inceleyen ayrı.

## Tasarıma eklenen kararlar

1. **İmaj etiketi çakışması.** Etiket `kadran/<app_id>:<commit>`. Uygulamanın kaynağı da
   `erkanrzgc/kadran` ise iki imaj aynı etiketi alabilir ve onarım, uygulama yerine Postgres başlatır.
   `db create` bu kaynakta reddeder (büyük/küçük harf ayrımı yapmadan). Yürütücü değişmez.
2. **Giriş denemesi `dbjob` ile.** Aynı imajdan tek seferlik bir konteyner, `db` adına uygulama rolüyle
   bağlanıp sorgu çalıştırır ve o işe özel rastgele değeri yazar. Postgres sürücüsü bağımlılığı gelmez;
   takma ad ve parola aynı anda kanıtlanır. PR 3 ve 4 aynı iş yolunu kullanır.
3. **Kayıt konteynerden önce yazılır.** Durum `creating` → `ready` → `deleting`. Yarıda kalan kurulum
   kayıtta görünür; `app delete` konteynerin yanında kayda da bakar.

## İnceleme odağı

1. `db create` her adımda yarıda kesilirse: tekrar çalıştırmak ya tamamlar ya da açık bir hata verir.
2. `DATABASE_URL`, `pgdump` ya da veritabanı zaten varsa: hiçbir şey değişmeden reddedilir.
3. `--allow-repo` listesinde Kadran deposu yoksa: ne ekleneceğini söyler, kayıt ve konteyner kalmaz.
4. Çalışan ama yanıt vermeyen veritabanı: yeniden başlatılmaz, alarm verilir.
5. Bir veritabanının açılmaması diğer uygulamaların açılışını bekletmez.

## Görev 1: imaj

Dosyalar: `deploy/postgres/Dockerfile`, `deploy/postgres/entrypoint.sh`, `scripts/check-postgres-image.sh`, CI adımı.

- [ ] `FROM postgres:18-trixie@sha256:…`, `USER 999`. Betik geçici alt dizinde kurar, rolleri ve `app`
      veritabanını oluşturur, düzgün kapatır, `rename` ile yerine koyar, `exec postgres`.
- [ ] Denetim, `dockerdrv` ile aynı kısıtlarla koşar: kurulum her aşamada `SIGKILL` ile kesilir, sonraki
      başlangıçta gerçek sorgu başarılı olur; uygulama rolü süper kullanıcı değildir; parolasız bağlantı
      reddedilir; `SIGTERM` düzgün kapatır. Kontrol: `rename` kaldırılınca denetim kırmızı olur.

## Görev 2: takma ad

Dosyalar: `internal/dockerdrv/container.go`, testi.

- [ ] Yalnız `db` sürümü `Aliases: ["db"]` alır; `r1` ve `dbjob` almaz. Gerçek Docker testinde aynı ağdan
      `db` çözülür, başka ağdan çözülmez. Satır sayısı ölçülür.

## Görev 3: tam commit damgası

Dosyalar: `internal/version`, `scripts/build-linux.sh`, `build-release.sh`, `package-release.sh`, `ci.yml`.

- [ ] `version.SourceCommit` 40 hane. Boşsa (geliştirme derlemesi) `db create` açık hatayla durur.
      Yeniden üretilebilir derleme denetimi yeşil kalır.

## Görev 4: kayıt

Dosyalar: `internal/store/migrations/0012_app_databases.sql`, `internal/store/appdatabase.go`, `appdelete.go`.

- [ ] Alanlar: `app_id`, durum, imaj commit'i, veri diski, bellek, CPU, mühürlü parolalar, zaman.
      `app delete` kayıt varken reddeder ve `db delete`'i gösterir. Yedek/geri yükleme ve göç testleri.

## Görev 5: kurulum, durum, silme akışı

Dosyalar: `internal/appdb/create.go`, `status.go`, `delete.go`, `job.go`, `password.go`, testleri.

- [ ] Sıra: ön denetimler → kayıt → imaj → ağ → konteyner → giriş denemesi → `DATABASE_URL` → `ready`.
- [ ] Parolalar `crypto/rand`; kullanılacakları bütün değişken adlarıyla burada mühürlenir.
- [ ] Bellek: istenen miktar boş bellekten çoksa reddeder; sayıları yazar.
- [ ] Silme konteyneri, kaydı ve kendi eklediği `DATABASE_URL`'i kaldırır; veri dizini diskte kalır.
      Son yedek PR 3'te eklenir; o güne kadar komut yalnız `-skip-backup` ile çalışır.

## Görev 6: RPC ve CLI

Dosyalar: `proto/kadran/v1/api.proto`, `internal/api/appdatabase.go`, `internal/cli/db.go`, belgeler.

- [ ] `CreateDatabase` (akış), `GetDatabase`, `DeleteDatabase`. Dağıtım anahtarı üçünü de çağıramaz.
      Eski sunucuya karşı CLI anlaşılır hata verir. Denetim kaydında parola yok (test).

## Görev 7: sağlık ve açılış

Dosyalar: `internal/appdb/probe.go`, `internal/health/database.go`, `cmd/kadrand/main.go`.

- [ ] Yoklama: Postgres başlangıç iletisi, parola sorusu beklenir. Durmuşsa başlatır; yanıt yoksa alarm.
      Açılışta veritabanları uygulamalardan önce, sınırlı süreyle.

## Görev 8: kanıt

- [ ] `scripts/mutate-database.sh`; K-171'e ölçülen sonuçlar; bütün testler, `-race`, lint, linux vet;
      bağımsız güvenlik incelemesi; PR.
