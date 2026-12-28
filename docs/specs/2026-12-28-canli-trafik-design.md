# Canlı trafik — tasarım (K-180, v0.26)

Durum: kodlandı ve gerçek bir kurulumda denendi; ölçümler K-180'de. İncelemeyi Codex yaptı, kararlar burada.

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
- Yoldaki uzun belirteç, IP adresi, UUID, e-posta ve sayılar şablona çevrilir (`/orders/{id}`); yazılamayan ya da uzun yol "other"
  altında toplanır.
- Sayaç anahtarı yapılandırmadan gelir, istekteki `Host`'tan değil: uydurma alan adı yeni sayaç açamaz.
- Anahtar uygulamanın adından ve oluşturulma anından türer. Silinip aynı adla kurulan uygulama eskisinin trafiğini görmez; alan adı
  değişen uygulamanın sayaçları sürer.

## Ziyaretçi IP'leri

Kullanıcı kararı: IP'ler görünsün. IP kişisel veridir, bu yüzden:

- **Yalnız bakılırken toplanır.** Masaüstünün IP'li sorgusu 30 saniyelik bir izin açar; sayfa kapanınca izin biter ve tablo silinir.
  Ayrı bir "topla" ayarı ve RPC'si yoktur: açık unutulacak bir şey kalmaz.
- Sayfada "Show visitor IPs" düğmesi var, varsayılan açık; seçim PC'de durur.
- Veritabanına, yedeğe, denetim kaydına, günlüğe, PC'deki saklanan listeye ve hata metnine yazılmaz. Oturum bitince ekrandan da silinir.
- Ters vekilin günlüğüne istek ayrıntısı (adres, sorgu metni, başlıklar) girmez.
  Adres çöken isteğin iletisinde, kopan bağlantının hata metninde ve sertifika doğrulama satırlarında da geçiyor; kendi günlük
  biçimimiz (`build/caddy/privatelog`) satırın bütünündeki adresleri `[ip]` yapar. Yalnız konteyner adresleri (172.16/12) kalır, çünkü
  ulaşılamayan arka ucu onlar söyler. Hatanın sebebi kalır (`build/caddy/privacy_test.go`, gerçek Caddy ile).
- Trafik okuması düşerse hata metnine yalnız durum kodu girer; Caddy'nin yazdığı metin kadrand günlüğüne ulaşmaz.
- Yalnız yönetici anahtarı okur; TOTP açıksa oturum da ister. Deploy anahtarı okuyamaz.
- Adres bağlantının kendisinden alınır. `X-Forwarded-For` ve `CF-Connecting-IP` uydurulabildiği için okunmaz; Cloudflare arkasındaki sitede
  görünen adres Cloudflare'indir ve sayfa bunu yazar.

## İstek yolu

Sayım, istek bittikten sonra uygulamanın kısa bir kilidi altında yapılır: sabit boyutlu iş, bellek ayırmadan ~155 ns (bu bilgisayarda).
İlk düşünce kilit doluyken ayrıntıyı atlamaktı; iş bu kadar kısa olunca atlanan sayısını anlatmak gereksizdi. İstek yolunda dosya, soket,
sınırsız tablo ve yeni goroutine yok. Uygulamaya ulaşılamadığında Caddy kodu sonradan yazar; bu durum 200 sayılmaz.

## Ekranda

- **Traffic** sayfası (Monitoring altında) ve uygulama ayrıntısında küçük panel: istek/sn grafiği, hata oranı, süre, kodlar, sayfalar, IP'ler.
- Eski sunucu "yükseltin" der. Yenileme durunca grafik donuk gösterilmez, son okuma zamanı yazar.
- Vercel ve Railway siteleri sayılmaz: trafikleri Kadran'dan geçmiyor.

## Hata olabilecek yerler ve testi

1. **Bellek şişer.** Bir milyon farklı yol, alan adı ve IP; bellek tavanı ölçülür.
2. **Ziyaretçi bilgisi sızar.** Sorgudaki sır, satır sonu ve bozuk UTF-8 RPC'de, günlükte ve PC'deki dosyalarda aranır.
3. **Yanlış uygulamanın trafiği görünür.** Alan adı devri, geri alma, silip yeniden kurma.
4. **Site yavaşlar ya da durur.** Okuyucu ve broker durmuşken istekler sürer; eklenen süre ölçülür.
5. **Yanıt bozulur.** gzip, zstd, SSE, WebSocket ve kopan istemci.

Yayın ölçütü: ek p95 ≤ 100 µs, ek bellek ≤ 16 MiB, diske yazma 0, executor satırı +0. Bu bilgisayarda ölçüldü (K-180: 1,8 µs ve 1,1 MB);
e2-micro'daki değer yükseltmeden sonra ölçülür.

## Parçalar

1. Sayaçlar. 2. Caddy modülü. 3. Caddy sorgusu ve IP izni. 4. Trafik anahtarı ve vekil yapılandırması. 5. Broker. 6. RPC ve yetki.
7. Masaüstü köprüsü. 8. Sayfa ve panel. 9. Kurulum, belgeler, ölçüm.

Caddy ikilisi değiştiği için yükseltmede yeniden başlar: birkaç saniyelik kesinti beklenir ve sürüm notunda yazar. Sayaç modülü olmayan bir
Caddy ikilisiyle bütün siteler rotasız kalırdı; kurulum gereken modülleri çalışan vekile dokunmadan önce denetler.

## Kapsam dışı

Geçmişe dönük trafik grafiği, ülke ve tarayıcı dökümü, IP engelleme, Cloudflare arkasında gerçek ziyaretçi adresi.
