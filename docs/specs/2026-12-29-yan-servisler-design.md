# Yan servisler, uzun açılış, önce durdur (K-194) — tasarım

## Amaç

MySQL, MongoDB ya da ikinci bir konteyner isteyen uygulamalar (WordPress, BookStack, Chatwoot, Immich…) tek
komutla kurulsun; 90 saniyede açılmayan ve aynı diske iki sürüm birden yazamayan uygulamalar da çalışsın.

## Yaklaşımlar

| Yaklaşım | Artı | Eksi |
|---|---|---|
| **A. Parça, uygulama tanımının içinde (seçilen)** | Yeni RPC yok; aynı depo, aynı commit, aynı dağıtım, aynı silme | Dağıtım birden çok imaj derler |
| B. Her veritabanı için `db create` benzeri ayrı motor | Yedek ve sürüm yükseltme motora özel olur | MySQL, Mongo, ClickHouse… her biri ayrı kod |
| C. Compose dosyası çalıştırmak | Hazır tarif çok | Serbest yapılandırma = host bağlama, ayrıcalık, port; ürünün sınırını yıkar |

## Sınırlar (değişmiyor)

- Parça da uygulamayla aynı kapta çalışır: `cap_drop ALL`, `no-new-privileges`, bellek/CPU/pid sınırı, kök
  olmayan kullanıcı, salt kadran dizinindeki hacimler. Host portu, host yolu, docker.sock, serbest seçenek yok.
- Yürütücü yalnız ad kuralını genelleştirir. Yeni RPC, yeni alan yok; toplam ayrıcalıklı satır ≤ 3000.
- Parça yalnız kendi uygulamasının ağındadır; başka uygulama ona ulaşamaz, ters vekilde rotası olmaz.

## Ad kuralı

Parçanın sürüm kimliği `part-<ad>`. Yürütücü bu önekten iki şey türetir:

- ağ takma adı `<ad>` (`db` ve `redis` için bugünkü davranış aynı kalır; bu iki ad parça olamaz),
- imaj etiketi `kadran/<app>:part-<ad>-<commit>`.

Uygulamanın kendi sürüm kimlikleri bu öneki alamaz. Tek yer: `appdb/names.go` benzeri ayrılmış ad denetimi;
budama, iyileştirme, kaynak listesi ve silme bu denetimden geçer. Tek tek `if` eklenmez.

## Dağıtım

1. Uygulama imajı ve parçaların imajları aynı commit'ten derlenir. Biri derlenmezse hiçbir şey değişmez.
2. Her parça için istenen hâlin özeti (imaj kimliği + sınırlar + env + hacimler) çalışanınkiyle karşılaştırılır.
   Aynıysa DOKUNULMAZ. Farklıysa eski durur, yenisi başlar (parça iki kopya çalışmaz: veritabanı dosyası tektir).
3. Parçanın portu TCP bağlantısı kabul edene kadar beklenir (`start_seconds`).
4. Uygulamanın sürümü bugünkü gibi açılır, denetlenir, trafik geçer.
5. Yeni parça açılmazsa eski parça geri başlatılır, dağıtım başarısız sayılır, trafik eskisinde kalır.

Geri alma (`rollback`) parçalara dokunmaz: veritabanı sürümü geriye gidince dosyalarını okuyamayabilir. Çıktı bunu
söyler.

## Önce durdur (`stop_first`)

Eski replikalar durur → yenisi başlar → sağlık kapısı → trafik. Kapı geçilmezse yeni kaldırılır, eski
yeniden başlatılır ve trafiği geri alır; ancak o zaman hata döner. kadrand arada ölürse açılıştaki uzlaştırma
kayıtlı aktif sürümü başlatır; yarım sürüm trafik almaz. Geri alma da aynı sırayı izler.

## Uzun açılış (`start_seconds`)

0 = varsayılan 90 sn; 30–900 kabul edilir. Dağıtım, geri alma ve parça beklemesi bunu kullanır. İstemcinin
zaman aşımı sunucununkinden kısa kalmamalı: CLI uygulamanın değerini okuyup kendi sınırını uzatır.
Çökme sonrası iyileştirme kapısı (15 sn) değişmez; ama uzun açılan uygulama iyileştirme döngüsüne girmesin
diye başlatılalı `start_seconds` geçmemiş konteyner "çöktü" sayılmaz.

## Gözetim

Parça çökerse kadrand yeniden başlatır (uygulama ve Postgres için olan gözetmenin aynısı), alarm üretir.
Sunucu açılınca parçalar uygulamadan önce başlar. `app show` her parçayı durumuyla yazar.

## Silme

`app delete` parçaların konteynerlerini kaldırır; hacimler uygulamanınkiler gibi diskte kalır ve adları yazılır.

## Kabul ölçütü

- Eski istemci + yeni sunucu ve tersi bozulmaz; parça isteyen kurulum eski sunucuda açık hatayla durur.
- Parça değişmediyse dağıtım onu yeniden başlatmaz (test).
- Parçanın env değeri denetim kaydında, hata metninde ve günlükte görünmez (test).
- Yürütücü `part-` dışındaki hiçbir adla takma ad vermez (test + mutasyon).
