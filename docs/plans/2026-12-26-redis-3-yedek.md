# Redis PR 3: yedek, alarm, disk arşivi

**Amaç:** `kadran redis backup|backups`, gece yedeği, silmeden önce son yedek. Geri yükleme PR 4'te; o olmadan yayınlanmaz.

**Tasarım:** [2026-12-25-uygulama-redis-design.md](../specs/2026-12-25-uygulama-redis-design.md) §6. Önceki parça: PR #58.

## Değişmeyecekler

- Postgres'in dökümleri (`testdata/postgres.txt`), giriş betiği ve yürütücü (3000/3000 satır).

## Kararlar

| Konu | Karar | Neden |
|---|---|---|
| Kopya | İş konteyneri `valkey-cli --rdb` ile ister, `valkey-check-rdb` tamamını okur | Denemede yarım ve bozuk dosyayı yakaladı |
| Budama ve bildirme kodu | Postgres betiğinden kopyalanır | Paylaşmak çalışan Postgres imajını değiştirirdi |
| RPC | `BackupRedis`, `ListRedisBackups` | PR 2'deki gerekçe: eski sunucu Postgres'e dokunmasın |
| Alarm | Elle alınan yedek yalnız kendi servisinin alarmını kapatır | API bugün Postgres'inkini sabit kapatıyor |
| Gece | İki servis tek `RunNightly` çağrısında | Dökümler sırayla koşsun |

## Adımlar

- [x] **1. İmaj.** `backup` türü; denetim: yeni sunucuya yükleyip veriyi karşılaştırma, yazılırken tutarlılık, dolu bellek, ortasında
  öldürme, dolu disk, yanlış parola, boş Redis, budama, `vm.overcommit_memory=0`.
- [x] **2. `dbsetup`, API, gece döngüsü.** `noBackups` kalkar.
- [x] **3. CLI, masaüstü ve README metinleri.**
- [x] **4. Disk arşivi.** `redisdata-<16 hane>` dışarıda, `redisdump` içeride.
- [x] **5. Uçtan uca, mutasyon, inceleme, K-172, PR.**
