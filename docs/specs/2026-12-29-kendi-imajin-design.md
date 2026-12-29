# Kendi Docker imajını yayınlama (K-200)

**İstek:** hazır bir imajı (`ghcr.io/ben/uygulama:1.2`) depo ve Dockerfile yazmadan yayınlamak. v0.31 kapsamında onaylı.

## Kısıtlar

- Yürütücüde imaj adı alanı yok ve eklenmeyecek (K-192). Ayrıcalıklı kod 2997/3000 satır.
- İmaj etiketi `kadran/<uygulama>:<commit>`. İki imaj sürümü aynı commit'e düşerse geri alma yanlış sürümü açar.
- `--allow-repo` verilmiş sunucuda listeyi yalnız root genişletebilir.

## Seçenekler

| | Artı | Eksi |
|---|---|---|
| A. Yürütücüye imaj adı | Dosya gerekmez | Beyaz listeyi boşa düşürür, root kodu büyür |
| B. Sabit commit + `IMAGE` derleme argümanı | Az kod | Her sürüm aynı etiket: geri alma bozulur |
| **C. `kadran-git` iki satırlık Dockerfile'ı kendisi verir (seçildi)** | Yürütücü değişmez, her sürüm ayrı kimlik | `kadran-git`'e bir yönetim çağrısı eklenir |

## Nasıl

1. İstemci (CLI ve masaüstü, ortak `internal/imageapp`) etiketi kayıt defterinden özete çözer (`internal/registry`) ve imajın ayarını okur: kullanıcı, port, disk yolları, mimari.
2. `Deploy` isteği yalnız özeti taşır. kadrand imaj adını kendi kaydından alır, `kadran-git`'e `StageImage` ile ad + özet + kullanıcı verir.
3. `kadran-git` Dockerfile'ı bu alanlardan KENDİSİ yazar (serbest metin almaz), kimliği içeriğin SHA-256'sının ilk 40 hanesidir:
   `FROM ghcr.io/ben/uygulama@sha256:…` ve istenmişse `USER 1000`.
4. kadrand sürümü bu kimlikle açar. Yürütücü kaynağı `github.com/kadran.image/<uygulama>` olarak görür, her derlemede yaptığı gibi arşivi
   `kadran-git`'ten ister. GitHub adında nokta olamadığı için gerçek bir hesapla karışmaz. `kadran-git` cevap vermezse yürütücü o adresi GitHub'da
   arar, bulamaz ve derleme düşer: yanlış bir şey çalışmaz.
5. `--allow-repo` verilmiş sunucuda `kadran.image/<uygulama>` listede yoksa reddedilir. Sınır aynı yerde kalır.

`kadran-git` hazırlanan kaynağı bellekte tutar (en çok 32); her dağıtım yeniden hazırlar, diske yazılmaz.

## Durma kuralları (kurmadan önce, istemcide)

- İmaj root ile başlıyorsa dur: Kadran konteynere yetki vermez, çoğu böyle imaj açılmaz. `-user 1000` ile devam edilir; 0 kabul edilmez.
- İmajın kullanıcısı adla yazılmışsa ve kalıcı disk istenmişse dur: diskin sahibi sayıyla belirlenir, `-user` istenir.
- İmaj sunucunun işlemcisini desteklemiyorsa dur.
- `/var/run/docker.sock` isteyen imajı ayardan anlamak mümkün değildir; soketi zaten hiçbir konteynere vermiyoruz.
- İmajın kaydettiği disk yolları için `-volume` verilmemişse uyar: dağıtımda silinirler.

## Kapsam

`app create|update -image … -user …`, `deploy` (etiketi yeniden çözer), `deploy -digest sha256:…` (CI; tanımı okumaz), masaüstü formu.
Yalnız herkese açık imajlar: özel kayıt defteri parolası yürütücüye alan eklemeyi gerektirir. Otomatik dağıtım ve yan servis yok.
