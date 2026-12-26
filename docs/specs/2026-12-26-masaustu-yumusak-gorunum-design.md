# Masaüstü: daha yumuşak görünüm — tasarım (K-174)

Durum: kullanıcı "sunucular bitince başla" dedi (26 Aralık 2026). Gerçek camlı pencerede iki temada gösterildi; ilk hali
"çok düz" bulundu, derinlik eklenen ikinci hali onaylandı.
Claude ve Codex ayrı ayrı baktı; bu belge ikisinin birleşimi.

## Neden

Kullanıcı: "çok sert duruyor", "hepsi kötü", odak animasyonu yumuşasın. Codex'in bulduğu kök neden hiyerarşi: her bölüm, kap ve
çizgi aynı anda dikkat istiyor. Yalnız köşeleri yuvarlamak bunu çözmez.

## Dokunulmayacaklar (kullanıcı kararları)

- Cam: kenar çubuğunun camı ve sağdaki paneli saran cam çerçeve. `--frame`, `--shell`, `--frame-gap` aynı. Panelin açık
  temadaki rengi ikinci turda `#f7f8fa` oldu: beyaz kart beyaz panelde ayrılmıyordu.
- Düğmeler yalnız renk değiştirir; yer ve boyut değiştirmez. Pano sayfası yok. Başlık çubuğu düz Windows.

## Yön

**Sakin çalışma alanı:** panelin içinde en çok bir kat kart. Ayrımı çizgi değil boşluk, dolgu ve yumuşak gölge yapar.

| | Koyu | Açık |
|---|---|---|
| Kart | `#202124` | `#FFFFFF` |
| Denetim / üstüne gelince | `#292B2F` / `#303237` | `#EFF1F4` / `#E6EAF0` |
| Metin / ikincil | `#F2F3F5` / `#B4BAC4` | `#20242B` / `#525D6B` |
| Odak | `#99CEFF` | `#145CA8` |

- Köşe: panel 16, kart 12, denetim ve menü satırı 10, küçük denetim 8.
- Boşluk: 4/8/12/16/24/32. Yazı en az 12 px; büyük harfli bölüm başlığı yok.
- Hareket: seçim 190 ms, üstüne gelme 130 ms, renk 110 ms. Uzak satıra (Ayarlar) kayma yok, solarak geçer.
- Odak: 2 px halka **anında** gelir, çevresindeki hafif ışık 140 ms'de açılır. Azaltılmış hareket ayarı korunur.
- Seçili satır: hafif geçişli dolgu kalır, çevresindeki çizgi kalkar.
- **Derinlik (ikinci tur):** kart, düğme ve seçili satır aynı dille kabarır: üst kenarda ince ışık, altta yumuşak gölge
  (`--card-shadow`, `--raise`, `--pill-shadow`). İkili seçimler oluk içinde durur (`--groove`). Açık temada camın üstündeki
  seçili satır beyaz cam gibidir.
- Mor düğmede odak halkası beyazdır; konsol satırında halka yerine üst çizgi renklenir, komut sürerken de görünür.

## Ekranlar

- **Kenar çubuğu:** Sunucular, Uygulamalar, Alarmlar, Denetim; en altta Ayarlar ve sürüm. Çalışmayan altı öğe (Ara, Anahtarlar,
  Bildirimler; sunucuda TOTP, yükseltme, budama) ve "Upgrade all" çalışana kadar görünmez.
- **Ayarlar:** en çok 760 px genişlikte tek form; her bölüm tek kart, aralarında boşluk.
- **Sunucular:** genişliğe uyan kartlar (en az 280 px), solda sağlayıcının renkli karesi. Okunamayan uygulama sayısı "0" yazılmaz.
- **Uygulamalar, Denetim:** veri yoksa boş tablo yerine ikonlu tek kart: nedeni ve düğmesi. Bazı sunucular okunabildiyse tablo kalır, üstünde tek not.
- **Nedenler ayrılır:** yükleniyor, gerçekten boş, giriş gerekli, bağlantı hatası. Bugün `useRecentRecords` nedeni atıyor.
- **Giriş gerekli:** düğme, uygulamanın kendi konsolunda o sunucu için `login` komutunu açar.

## Sonraki parçalar

Veritabanları sayfası; bütün sunucuların yedekleri (yararı kesinleşince).

## Etkilenen denetimler

`style-rules`, `fleet`, `smoke/journey` testleri ve `scripts/mutate-desktop.sh` çapaları birlikte güncellenir.
