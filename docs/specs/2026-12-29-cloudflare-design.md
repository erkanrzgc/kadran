# Cloudflare: eksik DNS kaydını Kadran ekler (K-198)

## Neden

Uygulamaya adres verirken en çok takılınan yer DNS: kullanıcı başka bir siteye gidip kaydı elle ekliyor, turuncu bulutu açık bırakıyor ya da
yanlış adresi yazıyor. Hedef: alan adı Cloudflare'deyse `-domain blog.example.com` yazmak yetsin; kayıt eklensin, sertifika gelsin.
Hedef değil: var olan kaydı değiştirmek ya da silmek, Cloudflare vekilini (turuncu bulut) yönetmek, öteki DNS firmaları.

## Yaklaşımlar

1. **Anahtar kullanıcının bilgisayarında, istek oradan (seçilen).** `kadrand`ın ağı yok ve olmayacak; sunucu ele geçse DNS etkilenmez.
2. Anahtarı sunucuya koymak: sızarsa bütün alan adları gider, `kadrand`a ağ gerekir. Elendi.
3. Wrangler'ın oturumunu kullanmak: DNS yazma yetkisi vermiyor. Elendi.

## Kullanıcının gördüğü

```
kadran cloudflare connect       anahtarı gizli sorar, alan adlarını listeler, saklar
kadran cloudflare status        bağlı mı, hangi alan adları
kadran cloudflare disconnect    anahtarı bu bilgisayardan siler
```

Anahtar Cloudflare'in "Edit zone DNS" şablonuyla açılır; istenirse tek alan adına daraltılır. Bağlıyken `app create`, `app install`, `app update` ve
yönlendirme adları (www), DNS önkontrolü DURDUĞUNDA kaydı ekler ve yeniden bakar. Ayrı bayrak yok: bağlamak bu izni vermektir ve ekran söyler.
`-skip-dns-check` ekleme de yapmaz. `domain check` yalnız okur, eklemez.

## Kurallar

- Eklemenin dört şartı: karar "dur"; ad sunucuları Cloudflare'in; saklı anahtar var; sunucunun genel adresi biliniyor (`Fix.Add` boş değil).
- **Var olan kayda dokunulmaz.** Aynı adda A, AAAA ya da CNAME varsa Kadran durur ve onu gösterir. Joker (`*`) kayıt aynı ad sayılmaz: tam ada yeni
  kayıt eklemek jokeri bozmaz. `Fix.Remove` kullanılmaz; o liste cevaplardır, bölgedeki satırlar değil.
- Kayıt "DNS only" eklenir: turuncu bulut Caddy'nin sertifikasını ve ziyaretçi adresini gizler.
- Ekledikten sonra karar Cloudflare'in kendi ad sunucularından alınır; bu makinenin önbelleğindeki eski "kayıt yok" cevabı beklenmez.
- Anahtar Windows'ta DPAPI ile mühürlenir (yalnız o Windows hesabı açar), ötekilerde 0600 dosyadır. Argümana, günlüğe, `-json`a, denetime ve MCP'ye
  girmez; hata metninde görünmez. Yönlendirme izlenmez: anahtar başka bir adrese gitmez.
- `connect` anahtarı alan adlarını listeleyerek dener; hiçbir alan adı görmüyorsa kaydetmez. Yazma yetkisi yazmadan denenemez, ekran bunu söylemez
  sanılmasın: ilk kayıtta reddedilirse ileti "Edit zone DNS" şablonunu gösterir.

Kaynaklar: `GET /zones` (`per_page` en çok 50), `GET|POST /zones/{id}/dns_records` (`name.exact`), developers.cloudflare.com/api, 29 Aralık 2026.
"Edit zone DNS" yetkisinin alan adlarını listelemeye yettiği certbot'un Cloudflare eklentisinin belgesinden alındı; gerçek hesapla ÖLÇÜLMEDİ.

## Masaüstü

Integrations sayfasında gerçek logolu Cloudflare kartı: bağlı mı, hangi alan adları; Connect ve Disconnect komutu konsola yazar.
