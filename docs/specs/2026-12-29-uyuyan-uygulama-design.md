# Kullanılmayan uygulamayı uyutma (K-204)

## Neden

Küçük sunucuda (1 GB) ayda birkaç kez açılan uygulamalar belleği boşuna tutuyor. `kadran app update -sleep-after 30m <uygulama>`: 30 dakika
istek gelmezse uygulama ve yan servisleri durur, ilk istekte yeniden başlar. Varsayılan kapalı.

## Yaklaşımlar

1. **Sayaç Caddy'de, karar kadrand'da (seçilen).** Uyuyan uygulamanın rotası sabit bir "uyanıyor" sayfasıdır; Caddy'nin sayacı istek geldiğini
   söyler, kadrand uygulamayı başlatıp rotayı geri koyar. Yeni port, soket ve yetki yok.
2. Caddy'nin kadrand'a haber vermesi: internetten gelen istek denetim düzlemine doğrudan ulaşırdı. Elendi.
3. İsteği uygulama kalkana kadar bekletmek: yapılandırma değişince eski sunucudaki istek yeni adrese gidemez. Elendi.

## Etkinlik

`build/caddy/traffic`: `Scope` iki alan tutar: `last` (son sayılan isteğin Unix saniyesi) ve `active` (süren istek sayısı; WebSocket ve büyük
indirme bitmeden de görünsün diye). 4xx yanıt `last`'i ilerletmez: internet tarayıcıları uygulamayı uyanık tutmasın. Yeni yol
`GET /kadran/activity` → `{"at":ms,"apps":{"<anahtar>":{"last":n,"active":n}}}`; `kadran-proxy` onu yalnız sorgusuz `GET /v1/activity` olarak
geçirir. Adres, yol ve IP taşımaz.

Bilinmeyen = etkin: Caddy yeniden başlayınca `last` 0'dır; kadrand süreyi o andan yeniden sayar. Okuma düşerse kimse uyutulmaz.

## Uyuyan rota

`RouteSet`'teki rota upstream yerine `asleep` taşır; sabit yanıtı `FixedConfig` üretir, kadrand gövde metni veremez. Zincir: parola kapısı (varsa)
→ `kadran_traffic` (`"wake": true`: her istek `last`'i ilerletir) → `static_response` 503, `Retry-After: 5`, `Cache-Control: no-store`, 3 saniyede
bir yenilenen kısa HTML sayfası (dış kaynak yok, uygulama adı yok). Kapı önde: parolayı bilmeyen uygulamayı uyandıramaz.

## Döngü (`internal/sleep`)

- Uyuyan varken saniyede bir, yoksa 30 saniyede bir etkinlik okunur. Uyutma ve uyandırma uygulamanın `Coordinator` kilidini alır; kilit
  meşgulse (dağıtım, yedek) bu tur atlanır.
- **Uyutma:** kilit → etkinlik yeniden okunur → `apps.asleep_since` yazılır → rota uzlaştırılır → uygulama, sonra yan servisler durur. Uygulamanın
  kendi Postgres/Redis'i çalışmaya devam eder.
- **Uyandırma:** yan servisler → uygulama → hazır kapısı → `asleep_since` silinir → rota. Kapı düşerse de `asleep_since` silinir: bundan sonrası
  gözetmenin olağan iyileştirmesi ve alarmıdır; uyuyan bir uygulama sessizce ölü kalmaz.
- Gözetmen, açılış turu ve yan servis denetimi uyuyanı atlar. kadrand kapanıp açılınca uyuyan uyur; konteyneri çalışıyor bulunursa durdurulur.
- Dağıtım, geri alma ve `-sleep-after 0` uyuyanı uyandırır. Yedek (K-197) uyuyan uygulamayı uyur hâlde bırakır.

## Kurallar

- 5 dakika – 7 gün; `0` kapatır. Alan adı olmayan uygulamada reddedilir: onu uyandıracak istek gelmez.
- `kadran status`, `app list`, `app show` ve masaüstü "Sleeping" yazar; bu bir hata ya da alarm değildir.
- Zamanlanmış iş yapan ya da başka uygulamanın iç ağdan kullandığı uygulama uyutulmamalı: Kadran bunu bilemez, komut bir satırla söyler.

## Şema

`AppSpec.sleep_after_minutes` (26), `UpdateAppRequest.sleep_after_minutes` (24, optional), `App.asleep_since_unix` (sunucu doldurur). Göç **0025**.
Eski sunucu alanı düşürürse komut "ayarlandı" demez (K-193'teki gibi geri okunur).

## Sınama

Çit: sahte saatle uyutma/uyandırma sırası, WebSocket açıkken uyumama, 4xx'in saymaması, Caddy yeniden başlayınca uyumama, uyuyan uygulamanın
iyileştirilmemesi, uyandırma düşünce alarm yolu, uyuyan rotanın başka uygulamanın rotasına dokunmaması; gerçek Caddy'de 503 sayfası ve parola kapısı.
Deneme makinesi: bellek kazancı ve ilk isteğin kaç saniyede yanıt aldığı ölçülür.
