# Dağıtım komutları ve uygulama dosyaları (K-201, K-203)

İkisi de K-197'nin iş imajı yöntemini kullanır: uygulamanın kendi yerel imajından türeyen, Kadran'ın kendi commit'indeki Dockerfile ile derlenen
tek seferlik konteyner. Yürütücü değişmez. K-197'deki `ARG BASE` imajı ortak bir `apprun` imajına dönüşür (`/kadran/busybox` + `/kadran/run.sh`).

## K-201: dağıtım öncesi ve sonrası komut

`kadran app update -pre-deploy 'npm run migrate' -post-deploy 'npm run warm' <uygulama>`; boş metin siler.

- **Önce:** derleme bitince, yeni sürüm başlamadan; YENİ imajla, uygulamanın ortamı, kullanıcısı, sınırları ve ağıyla çalışır. Düşerse dağıtım
  durur, eski sürüm yayında kalır.
- **Sonra:** yeni sürüm sağlıklı olup trafik geçince. Düşerse sürüm geri alınmaz; dağıtım çıktısı ve `deploy` komutu bunu açıkça söyler (çıkış kodu 0
  değil), sürüm kaydında kalır.
- Komut `KADRAN_COMMAND` ortam değişkeniyle gider ve uygulamanın kendi `/bin/sh`'ı ile çalışır; imajda kabuk yoksa busybox'ınkiyle. Sonuç, işe özel
  rastgele değerle başlayan satırdır (`internal/dbsetup/job.go`); uygulamanın çıktısı başarıyı taklit edemez. Süre sınırı 10 dakika.
- Çıktı dağıtım akışına canlı yazılır ve derleme günlüğü gibi saklanır.
- **Diskler bağlanmaz:** eski sürüm aynı diske yazıyor olabilir. SQLite kullanan uygulama göçünü kendi açılışında yapmalı; komut diskli uygulamada
  bunu söyler. `stop_first` uygulamada da kural aynıdır.
- Geri alma komut çalıştırmaz. Otomatik dağıtım ve önizleme çalıştırır. Mağaza uygulamasında reddedilir. 4096 bayt, tek satır, NUL yok.

## K-203: uygulama dosyalarına bakma

`kadran app files <uygulama> [yol]` listeler, `kadran app files -get <yol> [-o dosya] <uygulama>` indirir. Yalnız okur.

- İş konteyneri uygulamanın disklerini **salt okunur** bağlar, ağı kullanmaz; uygulamanın kendi kullanıcısının okuyabildiği görülür. İmajın içi
  de görünür (`/app` gibi). `-part <ad>` yan servisin disklerini gösterir.
- Liste en çok 1000 satır (ad, tür, boyut, zaman); aşınca kaç satırın gösterilmediği yazılır. Dosya en çok 5 MB (günlük sürücüsünün sınırı
  ölçülerek kesinleşir), base64 satırlarla gelir ve SHA-256'sı istemcide doğrulanır; uymazsa dosya yazılmaz.
- Yol, ortam değişkeniyle gider; `..` ve NUL reddedilir, dosya adındaki denetim karakterleri kaçırılarak gösterilir. Bağ (symlink) izlenir ama
  konteynerin dışına çıkamaz: hosttan bağlanan tek şey kendi diskleridir. Aygıt, FIFO ve soket okunmaz.
- Dosyalar parola içerebilir: komut `change` sınıfındadır (masaüstünde onay ister), denetim kaydına uygulama ve yol yazılır, MCP sunucusunda
  yoktur.

## Şema

`AppSpec.pre_deploy` (24), `post_deploy` (25); `UpdateAppRequest.pre_deploy` (22), `post_deploy` (23), optional. Göç **0023**.
`rpc ListAppFiles(ListAppFilesRequest) returns (ListAppFilesResponse)`, `rpc ReadAppFile(ReadAppFileRequest) returns (stream ReadAppFileChunk)`.
İş sürüm adları ayrılmış: `part-kadran-run`, `part-kadran-files`.
