# Canlı trafik — tasarım (K-180, v0.26)

Durum: tasarım (28 Aralık 2026). İncelemeyi Codex yaptı, kararlar burada. Kodlanmadı, hiçbir sayı ölçülmedi.

## Neden

Kullanıcı sunucuya gelen trafiği canlı görmek istiyor: saniyedeki istek, hata oranı, yanıt süresi, en çok açılan sayfalar **ve ziyaretçilerin
IP adresleri**. Bugün yalnız konteynerin ağ baytları var; istek, sayfa ve hata bilgisi hiçbir yerde tutulmuyor.

## Nerede ölçülür: yaklaşımlar

| | Nasıl | Sonuç |
|---|---|---|
| **C (seçildi)** | Kadran'ın kendi Caddy derlemesine küçük bir modül; sayaçlar bellekte | Diske yazmaz, yeni servis ve port yok |
| A | Caddy erişim günlüğünü dosyaya ya da sokete yazmak | 100 istek/sn'de günde ~8 GiB; sorgu metni ve başlıklar da yazılır |
| B | Caddy'nin hazır ölçümleri (Prometheus) | Sayfa ve IP yok; bilinmeyen alan adları belleği şişirebilir |
| D | Caddy'den kadrand'a paket | İstek başına ek iş, yeni soket ve izin |

```text
kadran-caddy  traffic → encode → reverse_proxy   (sayaçlar burada)
   │ admin.sock (var)
kadran-proxy  yalnız sabit /v1/traffic sorgusu
   │ proxy.sock (var)
kadrand       yetki + uygulama eşleştirmesi
   │ SSH / gRPC (var)
masaüstü      sayfa görünürken 2 saniyede bir
```

`kadran-exec` değişmez, yeni yetki, port ya da systemd izni gerekmez.

## Ne tutulur

Hepsi bellekte, hepsi sabit boyutlu; Caddy yeniden başlayınca sıfırlanır.

| Veri | Sınır |
|---|---|
| Saniyedeki istek | son 60 saniye |
| Durum kodları, 4xx ve 5xx | son 60 saniye |
| Yanıt süresi | ortalama ve yaklaşık p95; WebSocket ve SSE ayrı sayılır |
| En çok açılan sayfalar | uygulama başına 16 aday, 10'u gösterilir; yaklaşık sıra |
| Ziyaretçi IP'si | uygulama başına 16 adres, son görülmeden 60 saniye sonra silinir |

- **Saklanmaz:** sorgu metni (`?` sonrası), çerez, `Authorization`, `User-Agent`, `Referer`, gövde.
- Yoldaki uzun belirteç, UUID ve sayılar şablona çevrilir (`/orders/{id}`); kuşkulu yol "other" altında toplanır.
- Sayaç anahtarı yapılandırmadan gelir, istekteki `Host`'tan değil: uydurma alan adı yeni sayaç açamaz.
- Anahtar uygulamanın adından, oluşturulma zamanından ve alan adından türer. Silinip aynı adla kurulan uygulama eskisinin trafiğini görmez.

## Ziyaretçi IP'leri

Kullanıcı kararı: IP'ler görünsün. IP kişisel veridir, bu yüzden:

- **Yalnız bakılırken toplanır.** Masaüstünün IP'li sorgusu 30 saniyelik bir izin açar; sayfa kapanınca izin biter ve tablo silinir.
  Ayrı bir "topla" ayarı ve RPC'si yoktur: açık unutulacak bir şey kalmaz.
- Sayfada "Show visitor IPs" düğmesi var, varsayılan açık; seçim PC'de durur.
- Veritabanına, yedeğe, denetim kaydına, günlüğe, PC'deki saklanan listeye ve hata metnine yazılmaz. Oturum bitince ekrandan da silinir.
- Yalnız yönetici anahtarı okur; TOTP açıksa oturum da ister. Deploy anahtarı okuyamaz.
- Adres bağlantının kendisinden alınır. `X-Forwarded-For` ve `CF-Connecting-IP` uydurulabildiği için okunmaz; Cloudflare arkasındaki sitede
  görünen adres Cloudflare'indir ve sayfa bunu "Peer IP" diye yazar.

## İstek yolu

Ölçüm hiçbir isteği bekletmez: kilit doluysa o isteğin ayrıntısı atlanır ve atlanan sayısı gösterilir. İstek yolunda dosya, soket, sınırsız
tablo ve yeni goroutine yok. Uygulamaya ulaşılamadığında Caddy kodu sonradan yazar; bu durum 200 sayılmaz.

## Ekranda

- **Traffic** sayfası (Monitoring altında) ve uygulama ayrıntısında küçük panel: istek/sn grafiği, hata oranı, süre, kodlar, sayfalar, IP'ler.
- Eski sunucu "yükseltin" der. Yenileme durunca grafik donuk gösterilmez, son okuma zamanı yazar.
- Vercel ve Railway siteleri sayılmaz: trafikleri Kadran'dan geçmiyor.

## Hata olabilecek yerler ve testi

1. **Bellek şişer.** Bir milyon farklı yol, alan adı ve IP; bellek tavanı ölçülür.
2. **Ziyaretçi bilgisi sızar.** Sorgudaki sır, satır sonu ve bozuk UTF-8 RPC'de, günlükte ve PC'deki dosyalarda aranır.
3. **Yanlış uygulamanın trafiği görünür.** Alan adı devri, geri alma, silip yeniden kurma.
4. **Site yavaşlar ya da durur.** Okuyucu ve broker durmuşken istekler sürer; e2-micro'da eklenen süre ölçülür.
5. **Yanıt bozulur.** gzip, zstd, SSE, WebSocket ve kopan istemci.

Yayın ölçütü (e2-micro'da): ek p95 ≤ 100 µs, ek bellek ≤ 16 MiB ve sabit, diske yazma 0, executor satırı +0.

## Parçalar

1. Sayaçlar. 2. Caddy modülü. 3. Caddy sorgusu ve IP izni. 4. Trafik anahtarı ve vekil yapılandırması. 5. Broker. 6. RPC ve yetki.
7. Masaüstü köprüsü. 8. Sayfa ve panel. 9. Kurulum, belgeler, ölçüm.

Caddy ikilisi değiştiği için yükseltmede yeniden başlar: birkaç saniyelik kesinti beklenir ve sürüm notunda yazar.

## Kapsam dışı

Geçmişe dönük trafik grafiği, ülke ve tarayıcı dökümü, IP engelleme, Cloudflare arkasında gerçek ziyaretçi adresi.
