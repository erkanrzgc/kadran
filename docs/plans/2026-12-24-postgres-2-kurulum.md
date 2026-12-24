# Uygulama başına Postgres, PR 2: kurulum, durum, silme

**Amaç:** `kadran db create/status/delete` çalışır; veritabanı durursa ve sunucu yeniden başlarsa kendiliğinden kalkar.

**Mimari:** İmaj Kadran'ın deposundan derlenir. `internal/dbsetup` (yeni) kurulum akışını ve yoklamayı yürütür,
`internal/store` kaydı tutar, `internal/api` RPC'leri sunar. `internal/appdb` yalnız adları tutan yaprak paket
kalır: `execclient` onu içe aktarıyor, akış oraya konsa döngü olurdu. Yürütücüye eklenen tek şey `db`
sürümünün ağ takma adıdır.

**Tasarım:** [docs/specs/2026-12-23-uygulama-postgres-design.md](../specs/2026-12-23-uygulama-postgres-design.md), bölüm 1, 2, 3, 5, 8, 9 (K-171).
Bu PR tek başına yayınlanmaz: yedek (PR 3) ve geri yükleme (PR 4) olmadan sürüm yok.

## Genel kurallar

- Yeni yetenek, `--privileged`, sunucu dizini bağı, açık port, imaj çekme yetkisi yok.
- Yürütücü tam sınırda: 2981/2981. Artış, `check-exec-surface.sh` ölçümüyle **kullanıcıya** sorulur.
  `internal/version` da bu sayıya girer; oraya kadrand'a özel bir şey eklenmez.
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
3. **İmaj → kayıt → konteyner.** Depo izni reddi derlemede geliyor; kayıt ondan sonra yazılırsa geride bir
   şey kalmaz. Durum `creating` → `ready` → `deleting`; `app delete` konteynerin yanında kayda da bakar.
4. **Kaldığı yerden devam.** `creating` kaydı varken `db create`, aynı veri diskini ve kayıttaki mühürlü
   değerleri kullanır (düz metin artık yok). `DATABASE_URL` ile `ready` tek işlemde (transaction) yazılır,
   silmede de birlikte kalkar. Kadran'ın eklediği URL, kayıttaki mühürlü metinle birebir karşılaştırılarak
   tanınır; kullanıcı değiştirdiyse dokunulmaz.
5. **İş türü mühürlü ortam değişkeniyle verilir.** Yürütücü komut (`Cmd`) kabul etmiyor ve mühürsüz değeri
   reddediyor; `KADRAN_DB_MODE` (`server`, `check`) ve işin rastgele değeri de mühürlenir. Bilinmeyen tür
   hatadır. İş koşucusu başlamadan eski `dbjob`'u, bitince de kendisininkini siler.

## İnceleme odağı

1. `db create` her adımda yarıda kesilirse: tekrar çalıştırmak ya tamamlar ya da açık bir hata verir.
2. `DATABASE_URL`, `pgdump` ya da veritabanı zaten varsa: hiçbir şey değişmeden reddedilir.
3. `--allow-repo` listesinde Kadran deposu yoksa: ne ekleneceğini söyler, kayıt ve konteyner kalmaz.
4. Çalışan ama yanıt vermeyen veritabanı: yeniden başlatılmaz, alarm verilir.
5. Bir veritabanının açılmaması diğer uygulamaların açılışını bekletmez.

## Görev 1: imaj

Dosyalar: `deploy/postgres/Dockerfile`, `deploy/postgres/entrypoint.sh`, `scripts/check-postgres-image.sh`, CI adımı.

- [ ] `FROM postgres:18-trixie@sha256:…`, `USER 999`. Betik geçici alt dizinde kurar, rolleri ve `app`
      veritabanını oluşturur, düzgün kapatır, `rename` ile yerine koyar, `exec postgres`. Geçici ve asıl dizin aynı bağın içindedir; bağ, imajın
      `VOLUME` yolunu örter (yoksa her konteyner adsız bir disk bırakır).
- [ ] Denetim, `dockerdrv` ile aynı kısıtlarla koşar: kurulum her aşamada `SIGKILL` ile kesilir, sonraki
      başlangıçta gerçek sorgu başarılı olur; uygulama rolü süper kullanıcı değildir; parolasız bağlantı
      reddedilir; **bağlı bir istemci varken** durdurma süresi içinde düzgün kapanır (Postgres'te `SIGTERM`
      istemcileri bekler, `SIGINT` beklemez: `STOPSIGNAL SIGINT` doğrulanır); `/dev/shm` ve dolu disk ölçülür. Kontrol: `rename` kaldırılınca denetim kırmızı olur.

## Görev 2: takma ad

Dosyalar: `internal/dockerdrv/container.go`, testi.

- [ ] İlk iş budur: sınır kararı buradan çıkar. `dockerdrv`, `appdb`'yi içe aktarmaz (paket sayıma girerdi);
      sabitin `appdb.ReleaseID` ile aynı olduğunu test söyler.
- [ ] Yalnız `db` sürümü `Aliases: ["db"]` alır; `r1` ve `dbjob` almaz. Gerçek Docker testinde aynı ağdan
      `db` çözülür, başka ağdan çözülmez. Satır sayısı ölçülür.

## Görev 3: tam commit damgası

Dosyalar: `cmd/kadrand/main.go`, `scripts/build-linux.sh`, `build-release.sh`, `package-release.sh`, `ci.yml`.

- [ ] `main.sourceCommit` 40 hane, yalnız kadrand'da. Boşsa (geliştirme derlemesi) `db create` açık hatayla durur.
      Yeniden üretilebilir derleme denetimi yeşil kalır.

## Görev 4: kayıt

Dosyalar: `internal/store/migrations/0012_app_databases.sql`, `internal/store/appdatabase.go`, `appdelete.go`.

- [ ] Alanlar: `app_id`, durum, imaj commit'i, veri diski, bellek, CPU, mühürlü parolalar, zaman.
      `app delete` kayıt varken reddeder ve `db delete`'i gösterir. Yedek/geri yükleme ve göç testleri.

## Görev 5: kurulum, durum, silme akışı

Dosyalar: `internal/dbsetup/create.go`, `status.go`, `delete.go`, `job.go`, `password.go`, testleri.

- [ ] Sıra: ön denetimler → imaj → kayıt → ağ → konteyner → giriş denemesi → `DATABASE_URL` + `ready`.
      Her adımdan sonra kesilip yeniden çalıştırma testi.
- [ ] Parolalar `crypto/rand`; kullanılacakları bütün değişken adlarıyla burada mühürlenir.
- [ ] Bellek: istenen miktar boş bellekten çoksa reddeder; sayıları yazar.
- [ ] Silme konteyneri, kaydı ve kendi eklediği `DATABASE_URL`'i kaldırır; veri dizini diskte kalır.
      Son yedek PR 3'te eklenir; o güne kadar komut yalnız `-skip-backup` ile çalışır.

## Görev 6: RPC ve CLI

Dosyalar: `proto/kadran/v1/api.proto`, `internal/api/appdatabase.go`, `internal/cli/db.go`, belgeler.

- [ ] `CreateDatabase` (akış), `GetDatabase`, `DeleteDatabase`. Dağıtım anahtarı üçünü de çağıramaz.
      Eski sunucuya karşı CLI anlaşılır hata verir. Denetim kaydında parola yok (test).

## Görev 7: sağlık ve açılış

Dosyalar: `internal/dbsetup/probe.go`, `internal/health/database.go`, `cmd/kadrand/main.go`.

- [ ] Yoklama: Postgres başlangıç iletisi, parola sorusu beklenir. Durmuşsa başlatır; yanıt yoksa alarm.
      "Açılıyor" (57P03) ve "bağlantı dolu" (53300) yaşıyor demektir. `ready` kayıtları gezilir, etkin
      dağıtımlar değil: hiç dağıtılmamış uygulamanın veritabanı da korunur. Tur `progress()` çağırır.
      Açılışta veritabanları uygulamalardan önce, sınırlı süreyle.

## Görev 8: kanıt

- [ ] Gerçek kadrand E2E işine bir tur: `create` → `status` → durdur, kalktığını gör → `delete`. Derlenen
      commit GitHub'dan çekilebilir olmalı; PR koşusundaki `GITHUB_SHA` birleşme commit'i, denetlenir.
- [ ] `scripts/mutate-database.sh`; K-171'e ölçülen sonuçlar; bütün testler, `-race`, lint, linux vet;
      bağımsız güvenlik incelemesi; PR.
