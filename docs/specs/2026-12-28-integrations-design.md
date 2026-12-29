# Integrations sayfası, birinci parça: GitHub, Telegram, Gmail

**Durum:** kullanıcı onayladı (28 Aralık 2026, yaklaşım A).

## Neden

Kullanıcı dış hizmetleri tek sayfada görmek ve oradan bağlamak istiyor. Bugün GitHub her sunucunun kendi sayfasında; Telegram gönderimi
sunucuda var (K-108) ama kurmak için root olarak dosya düzenlemek gerekiyor. E-posta hiç yok.

**Kullanıcının kararları:** ilk parça GitHub ve Telegram; e-posta "Gmail" kartı olarak gelir; Vercel ve Railway bu sayfada değil (onlar
Servers'ta yer). Çalışmayan hizmete kart konmaz.

## Ne görünecek

```
Integrations
┌ GitHub ─────────────┐ ┌ Telegram ───────────┐ ┌ Gmail ──────────────┐
│ hetzner  erkanrzgc  │ │ hetzner  son 2 sa    │ │ Bağlı değil         │
│ gcp      bağlı değil│ │ gcp      kapalı      │ │                     │
├─────────────────────┤ ├─────────────────────┤ ├─────────────────────┤
│ Bağla  Aç           │ │ Bağla Dene Kapat     │ │ Bağla               │
└─────────────────────┘ └─────────────────────┘ └─────────────────────┘
```

Kart hizmetindir, satır sunucunun. Düğmeler komutu konsola yazar (K-175'teki gibi), Enter'a kullanıcı basar.

## Yaklaşımlar

| | Nasıl bağlanır | Bedeli |
|---|---|---|
| **A. Yönetici SSH'ı (öneri)** | `key add` ve `totp reset` gibi: CLI, `bootstrap`in kullandığı root ya da sudo girişiyle dosyayı yazar | Yönetici girişi gerekir; sunucuda yeni yetki yok |
| B. kadrand yazar | Panel oturumu yeter | kadrand Telegram ve Gmail anahtarını öğrenir; K-108'in ana kararı bozulur |
| C. Ayrı root yardımcısı | Panel oturumu yeter, kadrand anahtarı görür ama saklamaz | Yeni ayrıcalıklı yüzey |

A seçilirse ele geçen bir kadrand yine kullanıcının adına mesaj atamaz.

## Komutlar (hepsi yönetici sınıfı)

- `notify telegram [-sudo] user@server`: bot anahtarını gizli sorar, bota yazılan sohbeti kendisi bulur, deneme mesajı gider.
- `notify gmail [-sudo] user@server`: Gmail adresi, 16 harfli **uygulama parolası** (gizli) ve alıcı adresi. Hesap parolası istenmez;
  uygulama parolası için Google hesabında iki adımlı doğrulama açık olmalı.
- `notify test` ve `notify off telegram|gmail`.

Anahtar yalnız ssh'ın standart girdisinden geçer: argv'ye, konsol tamponuna, geçmişe ve kayda girmez. Deneme mesajı gitmezse dosya eski
hâline döner; yarım kurulum kalmaz.

## Sunucu

- Gönderici aynı birimde kalır, kanal eklenir. Gmail `curl` ile `smtp.gmail.com:587`, STARTTLS zorunlu (`--ssl-reqd`).
  **Ölçüldü (28 Aralık):** Hetzner'den 25 ve 465 zaman aşımı, 587 açık; GCP'den 465 ve 587 açık. İki sunucuda da 587'de TLS 1.3 kuruldu,
  sunucu `AUTH PLAIN` önerdi.
- **Her kanalın kendi imleci olur.** Bugünkü tek imleçle Gmail düşünce Telegram aynı alarmı her dakika yeniden alırdı.
- Durum: gönderici koşunun zamanını, kanal adını, sonucun türünü ve son başarılı gönderimi tek satırda yazar; adres, sohbet kimliği ve
  anahtar yazmaz. Dosyayı (`/run/kadran-notify.status`) systemd root olarak açar. kadrand onu okuyup sayfaya verir; satır yoksa ya da
  eskiyse sayfa "bilinmiyor" der, "çalışıyor" ya da "kapalı" demez.
- Gönderici dosyaları bugün yalnız elle kurulmuş sunucularda var. `bootstrap` onları her sunucuya koyar; zamanlayıcı, kanal bağlanana
  kadar kapalı kalır.
- CLI bağlamadan önce sunucudaki göndericiye tanıdığı kanalları sorar (`kanallar`). v0.27 ve öncesi Gmail'i tanımıyor ama deneme
  komutuna Telegram'dan yanıt verirdi: sahte başarı.

## Parçalar

1. Gönderici: kanallar, ayrı imleçler, Gmail, durum dosyası.
2. CLI `notify` komutları ve konsol.
3. Sayfa: üç kart, sunucu satırları, kenar çubuğunda "Integrations".

Sonraki tasarımlar: Discord, webhook, Cloudflare DNS, GitLab, S3 / R2 yedek.

## Kodlamadan önce ölçülecekler

- ~~`RuntimeDirectory` kadrand'ye açılabiliyor mu~~: hayır, `/run/private` altında kalıyor, başka kullanıcı okuyamadı. Yerine
  `StandardOutput=file:` (K-185).
- ~~Birimin kısıtları altında 587 çalışıyor mu~~: evet, giriş isteği Gmail'e ulaştı ve reddedildi (uydurma hesap, K-185).
- kadrand'nin gerçek kısıtları altından durum dosyası okunuyor mu (şimdiye kadar yalnız `nobody` ile okundu).
- Gerçek bir uygulama parolasıyla gönderim: kullanıcının hesabı gerekir, parolayı kendisi yazar.

## Kapsam dışı

Gelen kutusu okuma, Google ile OAuth girişi, Gmail dışı e-posta sunucuları, uygulama e-postaları (yalnız Kadran'ın bildirimleri).
