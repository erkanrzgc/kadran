# Redis PR 4: geri yükleme ve yükseltme

**Amaç:** `kadran redis restore` ve `kadran redis upgrade`. Bununla Redis yayınlanabilir hale gelir.

**Tasarım:** [2026-12-25-uygulama-redis-design.md](../specs/2026-12-25-uygulama-redis-design.md) §7. Önceki parça: PR #59.

## Değişmeyecekler

- Postgres'in giriş betiği, iletileri, `testdata/postgres.txt`; yürütücü (3000/3000 satır).

## Kararlar

| Konu | Karar | Neden |
|---|---|---|
| Değiştirme sırası | Konteyneri kaldır, kaydı yeni diske çevir, konteyneri kur, giriş dene; dönüş de aynı sırayla | Kaydın göstermediği diskte hiç konteyner olmaz: arada ölen kadrand uygulamayı eski veriye sessizce döndüremez |
| Disk adı | Bugünkü adın son hanesinin eşi; iki disk dönüşümlü | Yarıda kalan deneme sahipsiz disk bırakmaz. Eski veri sonraki geri yüklemeye kadar durur, Postgres'teki `app_old` gibi |
| Sayım | Yüklenen + yüklerken süresi dolan = yedekte okunan; AOF'a çevirdikten sonra yeniden | Süresi dolmuş anahtar bozukluk değildir (sabit imajda ölçüldü) |
| Bellek | Boş bellek Redis'in sınırından azsa başlamaz | Yükleme bellekte ikinci bir kopya açar |
| Giriş denemesi | "Yükleniyor" yanıtı deneme sayılmaz | Büyük veri 60 denemede açılmazsa iyi bir geri yükleme geri alınırdı |

## Adımlar

- [x] **1. İmaj:** `load`, `discard`, sabırlı `check`.
- [x] **2. `store` ve `dbsetup`.** Her çağrıda kesme testi: konteynerin diski = kaydın diski.
- [x] **3. RPC, CLI, masaüstü, README.**
- [ ] **4. Uçtan uca, mutasyon, inceleme, K-172, PR.**
