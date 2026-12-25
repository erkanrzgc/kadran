# Redis PR 2: kurulum, durum, silme, sağlık

**Amaç:** `kadran redis create|status|delete` ve gözetim. Yedek, geri yükleme ve yükseltme bu PR'da yok; bu yüzden tek başına
yayınlanmaz.

**Tasarım:** [2026-12-25-uygulama-redis-design.md](../specs/2026-12-25-uygulama-redis-design.md) (onaylı). Önceki parça: PR #57.

## Değişmeyecekler

- `internal/dbsetup/testdata/postgres.txt` ve `internal/health/testdata/postgres.txt` birebir aynı kalır.
- Kurulu Postgres'lerin imaj adı (`kadran/<uygulama>:<commit>`) değişmez.
- Yeni yetenek, bağ, açık port ya da serbest alan yok.

## Kararlar

| Konu | Karar | Neden |
|---|---|---|
| İmaj adı | `kadran/<uygulama>:redis-<commit>` | Uygulama adı `blog-redis` olabilir; etiketin 40 haneli commit'le çakışması olanaksız |
| Takma ad | Yalnız `redis`; `redisjob` almaz | İş konteyneri sunucuya giden bağlantıyı kapardı |
| Kayıt | Ayrı tablolar (`app_redis`, `app_redis_backups`), ortak kod | Göç 0012'deki kısıtlara dokunulmaz |
| RPC | Yeni üç RPC; `*Database` isteklerine alan EKLENMEZ | v0.17.0 sunucusu bilmediği alanı yok sayar, `redis delete` uygulamanın Postgres'ini silerdi |
| Parola ve bellek sınırı | Konteynerin her kuruluşunda verilir | Postgres parolayı diskte tutuyor, Redis tutmuyor; verilmezse parolasız açılırdı |
| Silme | PR 3'e kadar `-skip-backup` şart, yoksa açık ret | Alınamayan yedek alınmış gibi görünmesin |

## Adımlar

- [x] **1. Yürütücü ve ayrılmış adlar.** `appdb`, `dockerdrv.ImageTag`, takma ad. Ölçüm: 2991 → 3000 satır; sınır kullanıcı onayıyla yükselir.
- [x] **2. Kayıt.** Göç 0014; `store` yöntemleri hizmete göre (tablo, adres değişkeni); `DeleteApp` Redis varken reddeder.
- [x] **3. İmaj.** `deploy/redis/{Dockerfile,entrypoint.sh}` (`server`, `existing`, `check`) ve `scripts/check-redis-image.sh`:
  parola ya da sınır eksikse açılmaz; veri kaybolmuşsa boş açılmaz; `SIGKILL`; bellek dolu; yönetim komutları; yabancı ağ; BullMQ;
  yükleme sırasındaki yanıt; `vm.overcommit_memory=0` (CI'da).
- [x] **4. `dbsetup` redis motoru ve yoklama.** `TestEnginesShareNoNames` gerçek motorla; kendi disk adları.
- [x] **5. API ve CLI.** Üç RPC, denetim kayıtları, `app delete` doğru komutu gösterir; masaüstünün onay metinleri.
- [x] **6. Gözetim.** İkinci izleyici, `redis_down` alarmı, `redis.start` kaydı; `main.go`.
- [x] **7. Uçtan uca ve mutasyon.** Postgres ile yan yana, konteyner kaybı, `mutate-redis.sh`.
- [x] **8. İnceleme, K-172, PR.**
