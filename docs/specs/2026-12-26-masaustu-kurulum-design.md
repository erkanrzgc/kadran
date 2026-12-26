# Masaüstü kurulum dosyası — tasarım (K-173)

Durum: ONAYLANDI (kullanıcı, 26 Aralık 2026)

## Amaç

Masaüstü uygulaması bugün yalnız kaynaktan derleniyor. Hedef: Windows
kullanıcısı yayın sayfasından tek dosya indirsin, kursun ve kullansın.

## Yaklaşımlar

| | Artı | Eksi |
|---|---|---|
| A. Çıplak `Kadran.exe` + tek satır kurulum | yeni araç yok | çoğu kullanıcı kurulum dosyası bekler |
| **B. NSIS kurulum dosyası (seçilen)** | alışılmış yol; imza başvurusunda biçim değişmez | derlemeye NSIS eklenir |
| C. Önce imza | yayıncı adı görünür | SignPath, imzalanacak biçimde önceki bir yayın istiyor |

B'yi seçmek **kullanıcının** kararı (26 Aralık); aşağıdaki ayrıntılar benim önerim.

## Ölçülenler (26 Aralık, NSIS 3.13, atılacak deneme)

- `0337b4a`'nın iki temiz klonundaki paketten iki kurulum dosyası: SHA256
  **aynı**. İkincisinin kaynak yolu ve dosya zamanları farklıydı. İçeriğe tek
  bayt eklenince dosya değişti (kontrol grubu).
- Boyut 7,1 MB (`Kadran.exe` 20,4 MB; LZMA).
- Yönetici olmayan oturumda sessiz kurulum 2,1 sn, çıkış 0; kurulan ikilinin
  SHA256'sı kaynağınkiyle aynı. Kaldırma dizini, kısayolu ve kaydı sildi.
- **Tuzak:** `Kadran.exe` kilitliyken sessiz kurulum da çıkış 0 verdi.
  Betik bunu kendisi denetlemeli, yoksa güncellenmeyen kurulum başarılı görünür.
- `Kadran.exe`'nin dosya özelliklerinde ad ve sürüm bugün boş.

Ölçülmedi: kurulum penceresinin görünüşü, SmartScreen uyarısı, Windows 10.

## Davranış

- Yayındaki ad **`Kadran-Setup.exe`**: sürümsüz, böylece README'deki
  `releases/latest/download/` bağlantısı kalıcı olur. Sürüm dosya özelliklerinde.
- Yalnız bu kullanıcı için kurar, yönetici izni istemez. Dizin
  `%LOCALAPPDATA%\Programs\KadranDesktop`. `Programs\kadran` CLI'ın dizini,
  Windows büyük/küçük harf ayırmadığı için `Kadran` adı onunla çakışırdı.
- Sayfalar: karşılama, kurulum, bitiş ("Run Kadran"). Başlat menüsü kısayolu
  var; masaüstü kısayolu ve otomatik başlatma yok. Metinler İngilizce.
- Yeni sürüm eskisinin üstüne kurulur. Uygulama açıksa "close Kadran" deyip
  yeniden dener; sessiz kipte sıfırdan farklı çıkış verir ve hiçbir şey yazmaz.
- Kaldırma yalnız kurduğu dosyaları tek tek siler (özyinelemeli silme yok).
  Ayarlar, sunucu listesi (CLI ile ortak) ve SSH anahtarları kalır.
- Kurulum ağa çıkmaz. WebView2 yoksa uygulama ilk açılışta kendisi sorar
  (Wails'in varsayılan yolu, `wv2installer/download.go`; ekranda denenmedi).

## Parçalar

1. `desktop/installer/kadran.nsi`: kurulum ve kaldırma.
2. `desktop/internal/winres`: ikiliye ad ve sürüm bilgisi (SignPath şartı).
   Sürüm derlemede verilir; depodaki `.syso` değişmez, ağaç kirlenmez.
3. `desktop/scripts/dist.ts`: sürümü dışarıdan alabilir (yayın derlenirken
   etiket henüz yok), kurulum dosyasını üretir, boyut ve damgayı denetler.
4. `scripts/package-release.sh`: masaüstünü SHA256SUMS'tan önce ekler; çift
   derleme karşılaştırması onu da kapsar. Yayın Windows'ta derlenir.
5. CI `Masaüstü (windows)`: sabit sürüm ve SHA256 ile NSIS; gerçek kurulum,
   üstüne kurulum, açıkken kurulum ve kaldırma denetimi.
6. README, `docs/guides/desktop.md`, CHANGELOG: indirme, SHA256 denetimi,
   Windows uyarısının nedeni.

## Kapsam dışı

macOS/Linux, güncelleme bildirimi, winget, imza (ilk yayından sonra SignPath
başvurusu ayrı karar), Windows arm64.

## Güvenlik

Yeni ayrıcalık yok. İmzasız dosyanın tek doğrulaması SHA256SUMS'tır; o da aynı
yayın sayfasındadır, yani indirme bozulmasını yakalar, ele geçirilmiş bir
GitHub hesabını yakalamaz. Rehber bunu açık yazar.
