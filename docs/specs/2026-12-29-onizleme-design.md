# Dal ve PR önizlemeleri (K-202)

## Neden

Bir PR birleşmeden önce çalışır hâlde görülsün: her dalın kendi adresi. Rakiplerin hepsinde var.

## Yaklaşımlar

1. **Depodaki dallar yoklanır (seçilen).** Desene uyan her dal bir önizlemedir; PR'ın dalı da odur. Bugünkü GitHub izni (içerik okuma) yeter.
   Başkasının çatalındaki (fork) dal depoda görünmez: yabancı kod sunucuda kendiliğinden çalışmaz.
2. Açık PR'ları okumak: yeni GitHub izni ister, bütün kurulumların onu yeniden onaylaması gerekir; çatal PR'ları ayrıca elemek gerekir. Elendi.
3. GitHub'dan gelen webhook: sunucuda dışa açık yeni bir uç. Elendi.

## Kullanım

`kadran app update -previews 'feature/*' [-preview-domain preview.example.com|auto] [-preview-env KEY …] <uygulama>`; `-previews off` kapatır
ve önizlemeleri siler. Desen `path.Match` kurallarıyla, `*` bölü işaretini de kapsar; uygulamanın kendi dalı hiç sayılmaz.

- **Adres:** `<uygulama>-<dal>.<önizleme alanı>`; dal adı küçük harfe ve `-`'ye indirgenir, 63 karaktere sığmazsa kısaltılıp 6 haneli özet eklenir.
  `auto`: istemci K-199'daki gibi `<a-b-c-d>.sslip.io` yazar. Kendi alanında `*.preview.example.com` kaydı gerekir; komut bunu denetleyip söyler.
- **En çok 3 önizleme**, en yeni commit'i olan dallar. Dördüncü gelince en eskisi silinir.
- Önizleme 30 dakika istek gelmezse uyur (K-204). Dal silinince önizleme de silinir (en geç iki yoklamada; tek boş yanıt silmez).

## Yerler ve gizli değerler

Önizlemeler sabit üç yerde durur: `<uygulama>-pre1`…`-pre3` (uygulama kimliği; kullanıcı bu ekle uygulama açamaz, asıl ad 27 karakterden uzunsa
özellik reddedilir). Mühürlü değer uygulama kimliğine bağlıdır ve kadrand onu açamaz; bu yüzden `-preview-env` değeri geldiği anda üç yer için ayrı
ayrı mühürlenir. Yürütücü ve kasa değişmez.

**Asıl uygulamanın ortam değişkenleri önizlemeye GEÇMEZ:** canlı veritabanı adresi ve anahtarlar denenmemiş koda verilmez. `app show` hangi
adların eksik olduğunu söyler. Diskler, yan servisler, Postgres/Redis de kopyalanmaz; önizleme boş başlar.

## Döngü

`internal/autodeploy` döngüsünün yanında `internal/preview`: dakikada bir `kadran-git`'in yeni `ListBranches`'i (depo başına en çok 100 dal, ad +
commit). Otomatik dağıtımla aynı sırayı (`Serial`), bekleme ve oran sınırı kurallarını kullanır. Yeni commit → aynı yerde dağıtım; başarısız
derleme `preview_failed` alarmı üretmez, önizlemenin sürümünde ve asıl uygulamanın görünümünde görünür (deneme dalı bozuk olabilir).

Önizleme olağan bir uygulama satırıdır (`preview_of`, `preview_branch` sütunları). Uygulama listesinde asıl uygulamanın altında gösterilir; tek
başına `app update` ve `auto-deploy` kabul etmez, `logs`, `deploy`, `app delete` çalışır. Asıl uygulama silinince önce önizlemeleri silinir.

## Şema

`message AppPreviews { string branches = 1; string domain = 2; repeated string env_keys = 3; }`, `AppSpec.previews` (27), `AppSpec.preview_of` (28),
`AppSpec.preview_branch` (29); `UpdateAppRequest.previews` (25), `preview_env` (26, map), `unset_preview_env` (27).
`GitAdminService.ListBranches`. Göç **0024**. Yalnız `github.com` deposu olan uygulama; imaj uygulaması ve mağaza uygulaması reddedilir.

## Sınama

Yabancı değer sızmaz (asıl ortamın adları önizleme satırında yok), dördüncü dal en eskiyi siler, tek hatalı yanıt hiçbir şeyi silmez, desen asıl dalı
kapsasa da atlanır, aynı ada inen iki dal çakışmaz, kapatınca üç yer de boşalır, asıl uygulamanın dağıtımı önizleme yüzünden beklemez.
