# Masaüstü: girişsiz görünen, zengin Applications ve Databases — tasarım (K-179)

Durum: kodlandı (28 Aralık 2026). Görünüm: C, solda liste, sağda ayrıntı (kullanıcı seçimi bana bıraktı).
Sıra: v0.24.0 yayınından sonra, `main`'den yeni dalda.

## Neden

- Oturum dolunca Applications, Databases ve Alarms boş kalıyor; kullanıcı "giriş yapmadan da görünmeli" dedi.
- Applications beş sütunluk düz bir tablo; açık mı, ne zaman yayınlandı, ne kadar kaynak yiyor görünmüyor.
- Vercel ve Railway'deki siteler ayrı sayfalarda; hepsi tek yerde istendi.
- Kenar çubuğu ve Settings boş duruyor.

## Girişsiz görünme: yaklaşımlar

| | Nasıl | Sonuç |
|---|---|---|
| **A (seçildi)** | PC son okunan listeyi saklar | Sunucuda hiçbir şey açılmaz; bilgi eski olabilir ve yaşı yazılır |
| B | Sunucu listeyi oturumsuz verir | Çalınan SSH anahtarı TOTP'ye takılmadan listeyi okur |
| C | Oturum hiç dolmaz | Kullanıcı zaten seçebiliyor (K-177, `ssh`) |

### Neyin saklandığı

`%APPDATA%\kadran-desktop\fleet.json`, atomik yazılır ve Windows DPAPI ile şifrelenir (yalnız bu Windows
kullanıcısı açabilir; bu hesapta çalışan kötü yazılıma karşı korumaz). 30 günden eski kayıt gösterilmez ve silinir. İçine yalnız **izin listesindeki** alanlar girer:

| Liste | Saklanan |
|---|---|
| Uygulama | ad, alan adı, dal, depo adı, replika, sürüm sayısı, son yayının zamanı, durumu ve kısa commit'i |
| Veritabanı | uygulama adı, tür, durum, son yedeğin zamanı ve boyutu, bellek sınırı |
| Alarm | tür, hedef, önem, başlangıç |

- **Hiç saklanmaz:** ortam değişkenlerinin adları ve değerleri, derleme argümanları, alarm ayrıntı metni, günlük, denetim kaydı,
  jeton, bağlantı adresi. Dosyayı Go tarafı yazar ve alanları tek tek kopyalar; sunucuya eklenen yeni bir alan kendiliğinden girmez.
- Yalnız başarılı okuma yazar. Hata ve yarım yanıt eski kaydı silmez ve "yok" sayılmaz.
- Yazmadan hemen önce sunucunun hâlâ listede ve saklamanın açık olduğu aynı kilit altında denetlenir: sürerken kaldırılan
  sunucunun geç gelen yanıtı kaydı geri getirmesin.
- Sunucu listeden kaldırılınca kaydı da silinir. Settings'te kapatma ve temizleme var; kapatmak dosyayı siler.
- Bozuk ya da tanınmayan sürümlü dosya yok sayılır. Okunan her alan yeniden doğrulanır.
- Audit girişsiz görünmez: kimin ne yaptığı PC'de durmasın.

### Ekranda

- Saklanan satırda "Seen 2 hours ago" yazar; canlıymış gibi gösterilmez. Durum rengi soluk.
- Üstte kısa bir satır: "hetzner and gcp need a sign-in. You see what Kadran saw last." ve giriş düğmeleri.
- Saklanan alarmlar menüdeki sayıya **katılmaz**: kapanmış bir alarm hâlâ açık görünürdü.
- Sunucuya giden düğmelerde kilit simgesi durur; basınca giriş komutu konsola yazılır (K-174).

## Site açık mı: PC'den ölçüm

Go tarafı alan adına `https://<alan adı>/` isteği atar. Sunucuya giriş gerekmez.

- Sayfa görünürken 60 saniyede bir, aynı anda en çok sekiz istek; pencere gizliyken hiç. Önce ekranda görünen satırlar. Süren tur
  bitmeden yenisi başlamaz.
- 5 saniye sınır. Yönlendirme izlenmez, gövde okunmaz, çerez ve kimlik gönderilmez.
- 2xx ve 3xx "Open" ve süresi; 4xx "Responds (404)" gibi koduyla; 5xx "Error (502)", yanıt yoksa "No answer", sertifika hatası "Certificate problem".
- Alan adı sunucudan geldiği için güvenilmez: biçimi doğrulanır, özel ve yerel adreslere (10/8, 127/8, 192.168/16, 169.254/16,
  `fc00::/7` …) bağlanılmaz. Denetim çözümlenen adrese bağlanırken yapılır; ad sonradan başka adrese çözülürse kaçamaz.
  Vekil sunucu (proxy) ayarı kullanılmaz: adı vekil çözseydi bu denetim boşa düşerdi.
- Alan adı olmayan uygulamada ölçüm yok, "No domain" yazar.
- PC internetsizse bütün siteler "No answer" olurdu: hiçbiri yanıt vermiyorsa sayfa "This PC may be offline" der.

## Applications sayfası

- **Sol:** arama, yer süzgeci (hetzner, gcp, Vercel, Railway) ve liste: ad, yer, durum noktası. Sorunlu olanlar üstte.
- **Sağ:** ad, yer, adres, durum ve yanıt süresi; düğmeler; CPU ve bellek (canlı, `resources` okumasından; girişsizken yok); bağlı Postgres/Redis; son yayınlar.
- **Canlı sürüm ile son yayın ayrı yazılır:** son yayın başarısızsa eskisi çalışıyordur. "Hiç yayınlanmadı" ve eski sunucunun
  bilinmeyen canlı sürümü de ayrı metin.
- Düğmeler: **Open site**, **Deploy**, **Roll back**, **Logs**, **Settings**. Hepsi bugünkü onay ve köprü yollarını kullanır; Open site için doğrulanmış alan adını açan
  yeni bir köprü yöntemi gerekir (Vercel ve Railway'dekinin eşi).
- Vercel ve Railway satırları kendi sayfalarındaki işlemleri kullanır; o sayfalar kalır. Platform bağlı değilse satırı yok;
  okuma yarım kaldıysa (`incomplete`) söylenir. Listeleri sayfa açılınca ve Refresh'te okunur, filo yenilemesinde değil.
- Dar pencerede liste ve ayrıntı ayrı ekran olur, geri düğmesiyle.

## Databases sayfası

Aynı düzen: solda liste, sağda durum, bellek, yedekler ve bugünkü düğmeler (K-175: komutu konsola yazar). Veritabanları internete
açık olmadığı için girişsizken yalnız son görülen durum yazar.

## Kenar çubuğu ve Overview

- Üç başlık: **Projects** (Applications, Databases), **Infrastructure** (Servers), **Monitoring** (Alarms, Audit). Üstte **Overview**.
- Overview: açık/sorunlu site sayısı, son yayınlar, açık alarmlar, son yedekler; her biri kendi sayfasına gider.
- Vercel ve Railway kenar çubuğuna konmaz (kullanıcı kararı, K-176).
- İçi hazır olmayan sayfanın satırı eklenmez: Deployments, Domains ve Backups kendi işleriyle gelir.

## Vercel ve Railway kartları (kullanıcı isteği, 28 Aralık)

Servers sayfasında sunucu kartlarıyla aynı görünür: durum noktası, sağ altta sürüm yerine son yayının zamanı, ölçerlerin yerinde
site başına bir satır (ad ve son yayının durumu; en çok üç, fazlası "+2"). "Not a server:" yazısı kalkar, yerine "Hosting platform" yazar.
Açılınca üstte sunucular gibi sekmesi olur. Kenar çubuğuna konmaz. CPU ve bellek uydurulmaz: verisi okunmuyorsa ölçer yok.

## Veri

- Sunucuya yeni RPC yok, sunucu yükseltmesi gerekmez.
- Son yayın bilgisi `ListApps`'te yok. Yardımcı sürece `apps.overview` eklenir: listeyi okur, her uygulama için `GetApp` sorar,
  aynı anda en çok dört. Yanıtta ortam değişkeni taşınmaz. Yalnız sayfa açılınca, Refresh'te ve hazırlanan komut bitince çağrılır;
  15 saniyelik filo yenilemesine **bağlanmaz** (100 uygulamada her turda 101 çağrı olurdu).
- `status` okunamasa da başarıyla gelen liste atılmaz (bugün atılıyor).
- Yayın geçmişi yalnız seçilen uygulama için okunur.

## Hata olabilecek yerler ve testi

1. **Sır PC'ye yazılır.** Ortam değişkeni ve derleme argümanı dolu bir yanıtla yazılan dosyanın tamamı taranır.
2. **Eski bilgi canlı sanılır.** Oturum dolunca, sunucu ulaşılamayınca ve yarım yanıtta satırın yaşı görünür.
3. **Site ölçümü yerel ağa gider.** Özel adrese çözülen, yönlendiren ve sonradan adres değiştiren alan adları sınanır.
4. **Düğme yanlış uygulamaya gider.** Seçim değişirken geç gelen yanıt ve aynı adlı iki uygulama (iki sunucuda) sınanır.

Pencere testi iki temada, geniş ve 760×520. Yeni korumalar mutasyon betiğine eklenir.

## Sonradan eklenenler (28 Aralık)

- **Üst çubuk:** yalnız sekmeler. Ekmek kırıntısı ve durum hapı aynı bilgiyi yineliyordu, kalktı. Konsol `>_` düğmesiyle açılır.
- **Sayfalar:** Deployments (bütün yerlerin son yayınları, güne göre), Domains (yanıt, sertifika günü, DNS yeri), Backups (sunucu başına).
- **Overview'a üç ek:** bakılması gerekenler listesi, en yakın sertifika bitişi, son yedekler.
- **Marka logoları:** sağlayıcı seçme listesi aranır ve klavyeyle gezilir; logo kaynağı ve ticari marka notu `scripts/notices.mjs`'te.
- **Arama (Ctrl+K):** uygulama, sunucu, sayfa, Settings bölümü ve eylem. Sonuç var olan bir sayfayı açar; yeni yetki getirmez.
- **Settings → Updates:** github.com'a tek `HEAD` isteği, yalnız düğmeyle. Eski sunucu için yükseltme komutu yazar.
- **Settings → Notifications:** varsayılan açık. Kapalıyken yoklama da yapılmaz.
- **Settings → Security, Connections:** sunucuların giriş süresi, saklanan liste, Vercel, Railway ve GitHub bağlantıları.

## Parçalar

1. Saklama, site ölçümü ve `apps.overview` (Go). 2. Applications. 3. Databases ve Alarms. 4. Kenar çubuğu ve Overview.
Sonra ayrı işler: canlı trafik (K-180), push'la otomatik yayın ve yayın öncesi komut.

## Kapsam dışı

Audit'i girişsiz göstermek, geçmiş erişilebilirlik grafiği, PC kapalıyken ölçüm (alarmlar sunucuda zaten var).
