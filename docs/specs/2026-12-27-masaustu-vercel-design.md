# Masaüstünde Vercel siteleri (K-176)

Durum: kullanıcı onayladı (27 Aralık 2026).

## Amaç

Kullanıcının Vercel'deki siteleri Vercel'de kalır; Kadran masaüstünden görülür ve yönetilir. Sunucusu
Kadran'da, ön yüzü Vercel'de olan biri iki panel arasında gidip gelmez.

Kapsam dışı: siteleri Vercel'den taşımak, proje silmek, ortam değişkeni ve alan adı değiştirmek, ödeme/plan,
kadrand tarafında herhangi bir değişiklik. Vercel bir sunucu değildir; "Add a server" listesine girmez.

## Ölçülenler (Vercel CLI 50.28.0, bu bilgisayar, yalnız okuma)

- `vercel project ls --format json`, `vercel ls <proje> --format json`, `vercel api /v9/projects --raw` JSON verir.
  Dört komut aynı anda koşarken her biri 3,0–4,5 sn sürdü.
- Giriş yoksa çıkış 1 ve "No existing credentials found". Olmayan proje de çıkış 1.
- `redeploy <id> --no-wait`, `rollback <id> --yes`, `inspect <id> --logs`, `logs --json` komutları var.
  Yardım metninden okundu, denenmedi.
- Dağıtım yanıtı commit yazarının e-postasını da taşıyor: ekrana ve arayüze geçirilmeyecek.

## Yaklaşımlar

| | Artı | Eksi |
|---|---|---|
| **1. Kurulu `vercel` aracını çalıştırmak (öneri)** | Kadran jeton saklamaz; ssh'ta izlenen yolun aynısı; giriş/çıkış Vercel'in işi | Araç kurulu olmalı; istek başına 3–4 sn |
| 2. Vercel API'sine jetonla bağlanmak | Hızlı, araç gerekmez | Hesaba yetkili uzun ömürlü bir sırrı saklamak gerekir |
| 3. Yalnız vercel.com bağlantıları | Neredeyse iş yok | Yönetim yok, isteneni karşılamıyor |

## Ekran

Yan menüde Databases'ten sonra **Vercel**. `vercel` aracı kurulu değilse menüde görünmez; Settings'te tek satır
nasıl ekleneceğini söyler.

Site başına bir kart: ad, asıl adres (tarayıcıda açılır), son canlı yayının durumu, zamanı ve commit mesajının ilk
satırı. "Ready" yayının tamamlandığını söyler, sitenin sağlıklı olduğunu değil; ekranda da böyle yazılır.

Düğmeler: **Open**, **Deployments** (kart içinde son yayınlar), **Redeploy**, yayın satırında **Roll back to this**.
Geri alma, Vercel'de otomatik yayını kapatır: yeni push'lar bir yayın elle canlıya alınana kadar siteye çıkmaz
([Vercel belgesi](https://vercel.com/docs/instant-rollback)). Onay penceresi bunu söyler. Projenin `autoAssignCustomDomains`
alanı `false` ise kart da söyler ve **Go live with latest** düğmesini gösterir: Go, en yeni "Ready" canlı yayını kendi
okumasından seçip `vercel promote` çalıştırır. Alan yoksa hiçbir şey iddia edilmez.

Giriş yoksa sayfa tek komut gösterir: `vercel login` (kullanıcı kendi terminalinde çalıştırır).

## Güvenlik

- Kadran jetonu okumaz, istemez, kaydetmez; `-t/--token` hiç kullanılmaz.
- Çalıştırılabilecek alt komutlar Go tarafında sabit bir listedir. Arayüz komut ya da serbest metin gönderemez, yalnız
  doğrulanmış proje adı ve dağıtım kimliği verir. `vercel api` yalnız sabit GET yoluyla çağrılır.
- Windows'ta araç bir `.cmd` dosyasıdır; `cmd.exe` argüman kaçışı tehlikelidir. Kimlikler `^[A-Za-z0-9_-]+$` türü dar
  bir desenle sınırlanır, `-` ile başlayan değer reddedilir.
- Üç işlem de canlı siteyi etkiler: Go tarafındaki yerel onay penceresi site adını ve hedef yayını söyler;
  arayüz bu onayı atlatamaz. Aynı site için aynı anda tek işlem.
- Çıktı boyutu ve süre sınırlıdır. Arayüze yalnız ekrandaki alanlar geçer.

## Veri akışı

`desktop/internal/vercel` paketi aracı bulur, çalıştırır, yanıtı daraltır. Köprüde liste, yayınlar, adresi açma,
iptal ve üç işlem var: yeniden yayınla, geri al, canlıya al. Liste sayfa açılınca, Refresh'te ve bir işlem bitince okunur; yoklama yok. Sayfadan
çıkılınca süren okuma iptal edilir, geç yanıt atılır.

Hatalar ayrı ayrı söylenir: araç yok, giriş yok, ağ/zaman aşımı, tanınmayan yanıt. Tanınmayan yanıt hiçbir zaman
"site yok" sayılmaz. Zaman aşımına uğrayan yeniden yayınlama/geri alma "olmadı" denmez: "sonucu bilinmiyor, yenile".

## Parçalar

1. Okuma: paket, köprü, sayfa, kartlar, yayın listesi.
2. İşlemler: Redeploy, Roll back, Go live with latest; onay, tek işlem kuralı.

## Testler

Sahte `vercel` ile: her hata türü, fazla alanların (e-posta) geçmemesi, seçenek gibi görünen kimliklerin reddi, onaysız
işlem yapılamaması, zaman aşımı metni, iptal. Mutantlar aynı korumalara. Duman testinde iki tema ve 760×520.
Gerçek Vercel'de önce okuma. İşlem denemesi canlı siteye dokunacağı için ayrıca kullanıcı onayı ister.

## Kodlamadan önce ölçülenler (27 Aralık)

- `/v9/projects` tek istekte yetiyor: `targets.production` içinde `id`, `readyState`, `readySubstate`, `createdAt`, `alias` ve
  `meta.githubCommitMessage` var. Proje kimliği `prj_`, yayın kimliği `dpl_` ile başlıyor, ikisi de 32 karakter.
- Ücretsiz (hobby) planda yalnız bir önceki canlı yayına dönülebiliyor; araç daha eskisini reddediyor
  ([Vercel belgesi](https://vercel.com/docs/instant-rollback)). Kullanıcının hesabı bu planda. Düğme bu yüzden yalnız bir önceki canlı
  yayında görünür; başka plan için genişletmek sonraki iş.
