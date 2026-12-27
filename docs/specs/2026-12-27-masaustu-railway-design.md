# Masaüstünde Railway (K-178)

Durum: kullanıcı onayladı (27 Aralık 2026).

## Amaç

Railway'de çalışan uygulamalar (ilki Orvane) orada kalır; Kadran masaüstünden görülür ve yönetilir. Vercel'deki
çözümün aynısı: Servers sayfasında bir kart, karta basınca Railway sayfası.

Kapsam dışı: Railway'den taşımak, proje ya da servis silmek, değişken, alan adı, disk, ölçek ve ödeme ayarları,
kadrand tarafında herhangi bir değişiklik.

## Ölçülenler (Railway CLI 5.75.0, bu bilgisayar, yalnız okuma)

- `railway list --json` 1,3 sn: projeler, ortamlar ve servis adları.
- `railway service list -p -e --json` 1,5 sn: servisin durumu, adresi, son yayını, deposu ve kopya sayıları tek yanıtta.
- `railway deployment list -p -e -s --json` 1,6 sn: yayın kimliği, durumu, zamanı, commit mesajı. Yanıt commit yazarını da
  taşıyor: ekrana geçirilmeyecek.
- `redeploy` varsayılan olarak AYNI derlemeyi yeniden başlatır; son kodu almak için `--from-source` gerekir (yardım metni).
- Araçta geri alma komutu görünmüyor. `down` son yayını kaldırır, geri alma değildir; kullanılmayacak.
- Erişimi olmayan proje "You do not have access to this resource" der ve yine `railway login` önerir: giriş yok sayılmamalı.
- Ölçülmedi: giriş yokken verilen yanıt (metin aracın içinden okundu), işlem komutlarının gerçek sonucu.

## Yaklaşımlar

| | Artı | Eksi |
|---|---|---|
| **1. Kurulu `railway` aracını çalıştırmak (öneri)** | Kadran jeton saklamaz; Vercel ile aynı yol ve aynı korumalar | Araç kurulu olmalı |
| 2. Railway API'sine jetonla bağlanmak | Geri alma da yapılabilir | Hesaba yetkili bir sırrı saklamak gerekir |
| 3. Yalnız railway.com bağlantısı | Neredeyse iş yok | Yönetim yok |

## Ekran

Servers'ta Vercel kartının yanında **Railway** kartı; servis adlarını yazar. Yan menüye satır eklenmez. Araç kurulu
değilse kart görünmez, Settings'te tek satır nasıl ekleneceğini söyler.

Sayfada servis ve ortam başına bir kart: ad, proje ve ortam, adres, durum, son yayının zamanı. Commit mesajı yalnız
Deployments listesinde: kartta göstermek servis başına bir istek daha isterdi.

**Sağlayıcı listesi (kullanıcı isteği, 27 Aralık):** kartı olan her şey "Add a server" penceresindeki listede de görünür. Liste iki
gruba ayrılır: SSH ile bağlanan sunucular (AWS dahil) ve platformlar (Vercel, Railway). Platform seçilince SSH alanları yerine
o platformun nasıl bağlanacağı çıkar: araç kurma komutu, giriş komutu, kuruluysa sayfasını açan düğme. Vercel tasarımındaki
"Add a server listesine girmez" kararı bununla değişti.

Düğmeler: **Open**, **Deployments**, **Logs** (son 200 satır), **Deploy latest** (`redeploy --from-source`),
**Restart** (derlemeden yeniden başlatır). İlk sürümde geri alma yok; kart bunu vaat etmez.

## Güvenlik

- Kadran jeton okumaz, istemez, kaydetmez. Alt komutlar Go'da sabit listedir; arayüz yalnız Go'nun son okumada gördüğü
  kimlikleri seçer. Kimlikler UUID desenine uymak zorunda.
- `-p`, `-e` ve `-s` her çağrıda verilir: araç yoksa klasöre bağlı projeyi seçer ve yanlış uygulamaya dokunabilir.
- Deploy latest ve Restart canlıyı etkiler: Go tarafındaki onay penceresi servis, proje ve ortam adını söyler. Aynı servis
  için aynı anda tek işlem. Sonucu bilinmeyen işlem "olmadı" sayılmaz.
- `railway variable` hiç çağrılmaz. Loglar uygulamanın kendi çıktısıdır, sır içerebilir: yalnız düğmeye basınca okunur,
  diske yazılmaz.

## Parçalar

1. Vercel paketindeki araç çalıştırma kısmını (süre, boyut sınırı, süreç ağacını kapatma) ortak pakete ayırmak; davranış aynı kalır.
2. Okuma: servisler, yayınlar, loglar, kart ve sayfa.
3. İşlemler: Deploy latest, Restart.

## Testler

Vercel'deki ölçüt: sahte `railway` ile her hata türü, fazla alanların geçmemesi, onaysız işlem yapılamaması, eksik `-p/-e/-s`
ile çağrı olmaması, zaman aşımı metni; mutantlar aynı korumalara; iki temada gerçek pencere. Gerçek Railway'de önce yalnız
okuma. İşlem denemesi canlı Orvane'ye dokunur, ayrıca kullanıcı onayı ister.
