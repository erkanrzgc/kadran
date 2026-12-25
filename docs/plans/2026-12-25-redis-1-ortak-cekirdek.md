# Uygulama başına Redis, PR 1: ortak çekirdek

**Amaç:** Postgres'i kuran, gözeten ve yedekleyen kod ikinci bir servisi (Redis) de taşıyabilsin. Postgres'in davranışı
değişmez, Redis bu PR'da kurulamaz.

**Mimari:** Yeni paket yok. `dbsetup` içinde servise özgü değerler tek bir düz yapıda (`engine`) toplanır; `Manager` onu
taşır. Gözetmen her servis için ayrı bir izleyici tutar, gece döngüsü tektir ve servisleri sırayla gezer.

**Tasarım:** [docs/specs/2026-12-25-uygulama-redis-design.md](../specs/2026-12-25-uygulama-redis-design.md) (K-172).

## Genel kurallar

- Dokunulmaz: yürütücü ve `dockerdrv` (2991/2991), proto, şema, API, CLI, masaüstü, `deploy/postgres/`.
- v0.17.0'ın imaj sözleşmesi dondu: `KADRAN_DB_*` adları, türler, sonuç satırı, bağ yolu ve mühür adları aynı kalır.
- Var olan testlerin iddiaları değişmez; yalnız kurulum satırı değişebilir. İddia değişmek zorundaysa kod yanlıştır.
- Yorum ve belge Türkçe, kullanıcıya görünen metin İngilizce. Commit konusu `update …`. Yazan ≠ inceleyen.

## İnceleme odağı

1. Aynı uygulamada iki servis: birinin konteyneri ötekinin kurulumunu engellememeli.
2. Birinin süren işi ötekini "meşgul" yapmamalı; birinin yedeği ötekinin denemesini etkilememeli.
3. Biri silinince ötekinin alarmı ve sayaçları kalmalı.
4. İki servisin gece yedekleri aynı anda koşmamalı.
5. Yalnız Postgres için doğru olan yorumlar ortak kodda kalmamalı.

## Görev 1: bugünkü davranışı sabitle

Dosyalar: `internal/dbsetup/contract_test.go`, `internal/dbsetup/testdata/postgres.txt`,
`internal/health/database_contract_test.go`, `internal/health/testdata/postgres.txt`.

- [ ] Eski kodda yazılır ve yeşil görülür: kurulum, yedek, geri yükleme, yükseltme, onarım, silme ve ret yollarında yürütücüye
      giden çağrılar (sürüm, değişken adları, bağ, port, kota, durdurma süresi), adım ve hata metinleri; gözetmende alarm
      kimliği ve metni, denetim kaydı. Ayrı commit; sonraki görevlerde döküm dosyaları değişmez.

## Görev 2: `engine`

Dosyalar: `internal/dbsetup/engine.go`, `manager.go`, `create.go`, `delete.go`, `job.go`, `backup.go`, `revive.go`,
`restore.go`, `upgrade.go`, `password.go`, `engine_test.go`.

Arayüz: `type engine struct` (ad, komut, ürün, sürüm ve iş sürümü, döküm diski, veri diski öneki, bağ yolu, Dockerfile, port,
adres anahtarı, en az kota, yedek alarm türü, `secrets func() map[string]string`, `probe`); `var postgres engine`; `New` onu
kurar.

- [ ] Test: ikinci, yalnız testte olan bir servis aynı uygulamada ve aynı sahte sunucuda kurulur, yedeklenir, silinir; odak 1
      ve 2. Kırmızı → yeşil → commit.
- `Restore` Postgres'e özgü kalır: Redis'in geri yüklemesi başka bir akış (yeni disk), PR 4'ün işi.

## Görev 3: tek gece döngüsü

Dosyalar: `internal/dbsetup/nightly.go`, `nightly_test.go`, `cmd/kadrand/main.go`.

- [ ] `RunNightly(ctx context.Context, progress func(), services ...*Nightly)`; `Nightly.Run` kalkar. Test: iki servisin
      tik'leri üst üste binmiyor (odak 4).

## Görev 4: gözetmen

Dosyalar: `internal/health/database.go`, `supervisor.go`, `database_test.go` (kurulum satırı), `cmd/kadrand/main.go`.

- [ ] Servis başına izleyici: `Databases`, durum haritası, alarm türü, denetim eylemi, ad. Test: iki servisli uygulamada biri
      kaybolunca ötekinin alarmı ve sayaçları duruyor (odak 3).

## Görev 5: mutantlar ve kayıt

- [ ] `mutate-database.sh` çapaları onarılır; yeni mutantlar: konteyner süzgeci kalktı, iki servis aynı anda yedekleniyor,
      izleyiciler durumu paylaşıyor. Bütün mutantlar uygulanıp yakalanır.
- [ ] `docs/decisions.md` K-172; bağımsız inceleme; tam test, `-race`, linux vet, yüzey denetimi; PR. CI'daki gerçek Docker
      Postgres denetimi yeşil olmalı. Birleştirme ayrı onay.
