# Uygulama başına Postgres, PR 3: yedek

**Amaç:** Her veritabanı her gece kendiliğinden yedeklenir, elle de yedek alınır; yedek alınamıyorsa ya da eskidiyse alarm
gelir; şifreli disk arşivi dökümleri alır, çalışan veri dizinini almaz.

**Mimari:** Döküm, giriş denemesinin yolundan geçer: aynı imajdan tek seferlik `dbjob` konteyneri, sonunda yalnız o işe özel
rastgele değeri taşıyan sonuç satırı. `internal/dbsetup` işi yürütür, `internal/store` sonucu tutar, zamanlayıcı
`cmd/kadrand`'dadır. Yürütücü değişmez (2991/2991).

**Tasarım:** [2026-12-23-uygulama-postgres-design.md](../specs/2026-12-23-uygulama-postgres-design.md), bölüm 6 (K-171).
Bu PR tek başına yayınlanmaz: geri yükleme (PR 4) olmadan sürüm yok.

## Genel kurallar

PR 2 ile aynı: yeni yetenek, açık port, sunucu dizini bağı yok; parola günlüğe, ekrana, denetim kaydına yazılmaz; yorum
Türkçe, kullanıcı metni İngilizce; önce test; yazan Claude, inceleyen ayrı.

## Tasarıma eklenen kararlar

1. **Yedek, uygulama kilidini almaz.** Büyük bir döküm dakikalar sürebilir; o sırada çöken uygulama onarılamaz, dağıtım da
   beklerdi. `dbjob`'u kullanan işler (yedek, giriş denemesi, silme) veritabanı başına ayrı bir kilit alır. Sıra her yerde
   aynıdır: önce uygulama kilidi, sonra iş kilidi. Süren bir iş varken `db delete` ve `db backup` beklemez, reddeder.
2. **Yedeklerin listesi kayıtta durur.** kadrand diski okuyamıyor. İş, budamadan sonra diskte kalan dosyaların adını, boyutunu
   ve özetini de bildirir; tablo buna eşitlenir. Satırlar uygulamaya bağlıdır, veritabanı kaydına değil: `db delete`
   sonrasında eski yedekten dönülebilmeli.
3. **Zaman, "son 22:30 UTC'den beri yedek var mı" diye sorulur.** Zamanlayıcı birkaç dakikada bir bakar; sunucu 22:30'da
   kapalıysa yedek açılışta alınır. Başarısız deneme bir saat sonra yinelenir. Veritabanları sırayla yedeklenir. Uzun bir
   döküm zamanlayıcının nabzını durdurmamalı: iş ayrı koşar, döngü nabzı sürdürür.
4. **`db delete` son bir yedek alır.** `-skip-backup` bunu atlar ve bozuk veritabanı için gereklidir. Son yedek alınamazsa
   hiçbir şey silinmez.

## İnceleme odağı

1. Döküm yarıda kesilir ya da disk dolarsa: başarılı görünmez, eski yedekler durur, geçici dosyayı sonraki iş siler.
2. Yedek sürerken `db delete`, dağıtım ve uygulama onarımı: ilki anlaşılır biçimde reddedilir, öteki ikisi beklemez.
3. Sunucu 22:30'da kapalıysa ya da kadrand yeniden başlarsa: gece atlanmaz, iki kez de alınmaz.
4. Bir veritabanının yedeği düşerse öbürlerininki yine alınır.
5. Arşiv kuralı kullanıcının `pgdata`, `pgdata-yedek`, `db-data` disklerini ve iç dizinlerdeki aynı adları dışarıda bırakmaz.

## Görev 1: döküm işi (imaj)

Dosyalar: `deploy/postgres/entrypoint.sh`, `scripts/check-postgres-image.sh`.

- [ ] `KADRAN_DB_MODE=backup`, `KADRAN_DB_BACKUP_NAME=<YYYYAAGGTSSDDSSZ>` (biçimi betikte de denetlenir). Eski `*.tmp` silinir;
      `pg_dump -Fc` yönetici rolüyle geçici ada yazar; `pg_restore -f /dev/null` ile **tamamı** okunur; `sync`, `mv`, `sync`.
- [ ] Ancak ondan sonra en eski dökümler silinir, 7 kalır. Kalan her dosya için `<değer> file <ad> <bayt> <sha256>`, en sonda
      `<değer> done`. Özet her dosyada yeniden okunmaz: yanındaki `.sha256`'dan gelir.
- [ ] Denetim: gerçek veriyle döküm açılıyor; yarıda `SIGKILL`; kesilmiş dosya reddediliyor; dolu disk; 8. yedekte yalnız en
      eskisi gidiyor; yedek düşünce hiçbiri gitmiyor.

## Görev 2: kayıt

Dosyalar: `internal/store/migrations/0013_*.sql`, `internal/store/databasebackup.go`.

- [ ] `app_database_backups(app_id, name, size_bytes, sha256, created_at)`, anahtar `(app_id, name)`. `ReplaceDatabaseBackups` tek
      işlemde eşitler; `ListDatabaseBackups` yeniden eskiye. `app delete` satırları da kaldırır.

## Görev 3: iş akışı ve kilit

Dosyalar: `internal/dbsetup/{backup,job,delete}.go`.

- [ ] `checkLogin`'in iş koşucusu ortaklaşır. `Backup(ctx, appID)`: `ready` değilse ret; iş kilidi; sonuç satırları; kayıt.
      `done` satırı yoksa ya da yeni ad listede yoksa başarısız. Süre sınırı 2 saat.
- [ ] `Delete`, `skipBackup` yoksa önce yedek alır.

## Görev 4: zamanlayıcı ve alarm

Dosyalar: `cmd/kadrand/databasebackup.go`, `internal/alarm/alarm.go`, `cmd/kadrand/main.go`.

- [ ] Karar saf bir işlevdir: `dbBackupDue(now, createdAt, lastBackup, lastTry)`. Alarm `database_backup:<app>`: deneme düşünce ya da
      son yedek (yoksa kurulum) 26 saatten eskiyse; başarılı yedek ve `db delete` kapatır.

## Görev 5: API, CLI, masaüstü metni

- [ ] `BackupDatabase`, `ListDatabaseBackups`; dağıtım anahtarı ikisini de çağıramaz. `db backup`, `db backups`; `db status` son
      yedeği ve dökümün **aynı diskte** durduğunu yazar. "Kadran does not back up app databases yet" metinleri kalkar.

## Görev 6: disk arşivi

Dosyalar: `deploy/offsite/kadran-volume-backup.sh`, `scripts/check-offsite.sh`, `deploy/offsite/README.md`.

- [ ] Yalnız `<uygulama>/pgdata-<16 onaltılık>` dışarıda kalır. Kontrol: kural kaldırılınca denetim kırmızı.

## Görev 7: kanıt

- [ ] `scripts/e2e-database.sh`'a gerçek yedek turu; yeni mutantlar; bütün testler, `-race`, lint, linux vet, yürütücü sınırı;
      bağımsız güvenlik incelemesi; K-171'e ölçülen sonuçlar; PR. Birleştirme kullanıcıya sorulur.
