# Uygulama diski yedeği, geri yükleme ve güvenli güncelleme (K-197)

## Neden

Bugün yalnız Postgres, Redis ve Kadran'ın kendi veritabanı yedekleniyor. Mağazadan kurulan uygulamaların çoğu verisini diskte ya da yan
serviste (MySQL, MongoDB) tutuyor; sunucu bozulursa ya da bir güncelleme veriyi bozarsa geri dönüş yok.

Hedef: bir uygulamanın BÜTÜN verisini (diskleri, yan servislerin diskleri) tutarlı biçimde yedeklemek, geri yüklemek ve mağaza uygulamasını
"önce yedekle, bozulursa geri al" ile yükseltmek. Hedef değil: kesintisiz yedek, artımlı yedek, dosya dosya geri yükleme.

## Yaklaşımlar

1. **Uygulama durdurulup diskleri tek seferlik bir işle arşivlenir (seçilen).** Her veritabanı ve SQLite için tutarlıdır; kesinti arşiv süresi
   kadardır.
2. Çalışırken kopyalamak: SQLite ve MySQL dosyaları yarım kopyalanabilir; yedek ancak geri yüklenince bozuk çıkar. Elendi.
3. Her servis için kendi döküm aracı: 36 servis için ayrı kod ve ayrı sınama. Elendi.
4. Yürütücüye arşivleme işi eklemek: root'un uygulama dosyalarını okuması yeni ayrıcalıklı yüzeydir ve 3 satır pay var. Elendi.

## İşin imajı

`deploy/appbackup/Dockerfile` (Kadran'ın kendi commit'inden, Postgres imajı gibi derlenir):
`ARG BASE` → `FROM busybox@<özet> AS tools` → `FROM ${BASE}` → busybox ve `job.sh` kopyalanır, `ENTRYPOINT` iş betiği.
`BASE` yerel uygulama (ya da parça) imajıdır. Böylece iş, uygulamanın kendi kullanıcısıyla çalışır; yürütücü diskin sahibini imajın `USER`
satırından okuduğu için sahiplik değişmez. `kadran` hiçbir uid tahmin etmez. BASE yalnız `kadran/<uygulama>:<commit>` biçiminde olabilir.

Denendi (deneme makinesi, `POST /build`, PocketBase uid 1000 ve MariaDB uid 999): yerel imajdan türeyen iş imajı derlendi, iş uygulamanın kendi
kullanıcısıyla, bütün yetkiler düşük ve ağsız çalışıp salt okunur diski arşivledi. Yürütücüde satır GEREKMEDİ. İki kural buradan çıktı:

- **Sürüm adı `part-kadran-backup`.** `ImageTag` yalnız `part-<ad>` ve Redis için ön ek koyar; başka bir ad `kadran/<uygulama>:<Kadran commit'i>`
  etiketini alır ve uygulamanın Postgres imajının YERİNE geçerdi. `kadran-backup` ile başlayan parça adları kullanıcıya kapatılır. (Sonradan: her sahibe ayrı ad, `part-kadran-backup-1` gibi. Ortak ad, uygulama kapalıyken
  her sahip değişiminde yeniden derletiyordu.)
- Busybox `/kadran/busybox` yolunda durur: çağrıldığı dosya adından ne yapacağını anlar, `kadran-busybox` adıyla çalışmaz.
- Uygulamanın 16 diski varsa yedek diski sığmaz (yürütücü sınırı 16): `daily_backup` ve `backup` bunu baştan söyler.

## Yedek

- Yer: `appbackup` adlı ayrılmış hacim (`ReservedVolume`), parça için `<parça>-appbackup`. Dosya: `<UTC zaman>.tar.gz` + `.json` (özet, boyut,
  kaynak commit, hacim listesi). Önce `.partial` yazılır, `sync` sonrası adı değişir.
- Sıra: kilit → boş yer denetimi (disklerin `du` toplamı + 512 MB) → uygulama durur → parçalar durur → her sahip için bir iş → parçalar ve
  uygulama başlar → sağlık. Her hata yolunda uygulama YENİDEN BAŞLATILIR; bunun testi şart. Gözetmen aynı kilidi kullanır, araya girmez.
- Uygulamanın kendi Postgres/Redis'i varsa aynı çağrı onların bugünkü yedeğini de alır; yedek kaydı ikisinin adını taşır.
- Saklama: son 7 (elle) + son 7 (gecelik). Geri yükleme öncesi alınan yedek ayrı tutulur, son 2.
- `kadran app update -daily-backup <app>`: gece 03:00–05:00 UTC arasında uygulamaya göre dağıtılmış dakikada. Varsayılan kapalı: kesinti üretir.
- Yedek yoksa ya da 26 saatten eskiyse alarm `app_backup` (hedef uygulama).

## Geri yükleme

`kadran app restore <app> <yedek>`: `ClassDanger`, uygulama adı yazdırılır. Sıra: önce şimdiki hâlin yedeği → durdur → arşiv `restore-<rastgele>`
alt dizinine açılır ve özeti doğrulanır → eski içerikle yer değiştirir → başlat → sağlık. Sağlık gelmezse eski içerik geri konur ve komut hata
verir. Arşivdeki yollar iş betiğinde denetlenir: mutlak yol, `..` ve hacmin dışına çıkan bağ reddedilir.

## Güvenli güncelleme

`kadran app upgrade <app>`: yalnız mağaza uygulaması. Bu sürümün tarifi daha yeniyse: yedek → tarifin yeni commit'iyle `UpdateApp` (yeni ortam
adları eklenir, var olanlar EZİLMEZ) + `Deploy` → sağlık. Olmazsa geri yükleme + eski commit. Çıktı iki sürümü de yazar.

## Şema

- `rpc BackupApp(BackupAppRequest) returns (stream AppBackupProgress)`, `ListAppBackups`, `RestoreApp` (akışlı). Son mesaj kanıttır (`done`).
- `AppSpec.daily_backup` (21, optional bool), `UpdateAppRequest.daily_backup` (19).
- Eski sunucu: CLI `Unimplemented` görünce "bu sunucuyu yükseltin" der.

## Testler

Yarıda kesilen iş uygulamayı durmuş bırakmaz; dolu disk; bozuk arşiv; `..` içeren arşiv; parçalı uygulama; saklama sınırı; geri yükleme sağlıksızsa
eski veri döner; yükseltme bozuksa eski sürüm + eski veri. Gerçek Kadran'da WordPress + MariaDB: yazı ekle, yedekle, sil, geri yükle.
