# Oturum seçenekleri: yalnız SSH, 7 gün, 8 saat

**Tarih:** 27 Aralık 2026
**Durum:** ONAYLANDI (kullanıcı, 27 Aralık). Kodlama v0.22.0 yayınlanınca başlar.
**İlgili:** K-155 (TOTP ve oturum jetonu), [2026-10-24-totp-design.md](2026-10-24-totp-design.md)

## Sorun

TOTP açık sunucuda oturum 8 saat sürüyor ve uzamıyor (`totp.TokenLifetime`). Her gün, her sunucu için yeniden kod girmek
gerekiyor. TOTP'yi kapatmak bugün de mümkün ama yalnız konsoldan; seçenek olarak görünmüyor.

## Üç seçenek

Sunucu başına bir ayar. Sunucuda durur: istemci kendi süresini uzatamaz.

| Seçenek | Kod ne zaman sorulur | Risk |
|---|---|---|
| **Yalnız SSH anahtarı** | Hiç | Anahtarı ele geçiren sunucuyu yönetir |
| **7 gün (öneri)** | Haftada bir, ayrıca tehlikeli her işlemde | Bilgisayarı ele geçiren en çok 7 gün okuyabilir ve yayın yapabilir; silemez, geri yükleyemez |
| **8 saat (bugünkü)** | Her gün | En dar pencere |

Yükseltme hiçbir sunucunun davranışını değiştirmez: TOTP kapalı olan "yalnız SSH", açık olan "8 saat" kalır.

## 7 günde taze kod isteyen işlemler

- Uygulama, veritabanı ve Redis silme.
- Yedekten geri yükleme ve veritabanı sürümü yükseltme.
- GitHub bağlantısını kesme ve yeniden kurma (yeni bağlantı eskisinin yerine geçer).
- Elle yedek alma: her yeni yedek en eskisini düşürür, art arda alınanlar eskileri siler. Zamanlı yedek etkilenmez.
- Oturum seçeneğini değiştirme. (TOTP'yi kapatmak ve yeniden kurmak bugün de istiyor.)

Yayın, uygulama geri alma, uygulama ayarı, günlük ve okuma kod istemez. (Yedek alma, inceleme sonrası listeye girdi.)

Bilinen açık: uygulama ayrıntısı ortam değişkenlerinin değerlerini de döndürür. 7 günlük oturumla okunabilirler; bu seçeneğin
açıklamasında yazılacak.

## Nasıl çalışır

- **Süre sunucudan gelir.** Ayar, `totp` tablosunda yeni bir sütun. Girişte jetonun bitişi ona göre hesaplanır.
- **Seçenek daraltılınca eski jetonlar düşer.** Değişiklik jeton kuşağını artırır; herkes bir kez yeniden girer.
- **7 günlük jetonu eski sunucu tanımaz** (`v2`): sunucu eski sürüme dönerse taze kod denetimi olmadan kabul edilmesin.
- **Taze kod isteğe metadata olarak eklenir**, tek kullanımlıktır ve girişle aynı yanlış kod kilidine sayılır. Tehlikeli
  işlemler tek bir listede tutulur; test, API'ye eklenen her yeni yöntemin "ister" ya da "istemez" diye sınıflandığını denetler.
- **Eski istemci** kod gönderemez: anlaşılır bir hata ve yükseltme önerisi alır, işlem yapılmaz.
- **CI anahtarı** (dağıtım rolü) etkilenmez.

## Ekran

Sunucu sayfasında "Sign-in" kartı: üç seçenek, her birinin altında tek satır risk. Değiştirmek komutu konsola yazar; kod, konsolun
bugünkü gizli giriş kutusunda sorulur. CLI: `kadran session policy <ssh|7d|8h> [hedef]` (hedef sonda: `-s ad` onu sona ekler). `ssh` seçmek `totp disable` ile aynı işi
yapar, `7d` ve `8h` TOTP kurulu değilse önce kurulumu başlatır.

## Değerlendirilen öteki yollar

- **Kullandıkça uzayan oturum:** çalınan jeton da uzar, hiç bitmeyebilir. Seçilmedi.
- **Yalnız süreyi 7 güne çıkarmak:** en az iş, ama çalınan oturum her şeyi silebilir. Seçilmedi.
- **Süreyi istemcide ayarlamak:** saldırgan da ayarlar. Seçilmedi.

## Parçalar

1. Sunucu: ayar, süre, taze kod listesi, göç.
2. CLI: komut ve kod sorma.
3. Masaüstü: Sign-in kartı.

Sunucu kodu değişir: iki sunucunun yükseltilmesi gerekir, onu ayrıca sorarım.
