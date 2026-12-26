# Masaüstü: Databases sayfası — tasarım (K-175)

Durum: kullanıcı onayladı (26 Aralık 2026); kod v0.20.0 yayınından sonra. Seçilen yol (26 Aralık 2026, kullanıcı): "düğmeler komutu konsola yazsın".
Claude ve Codex ayrı ayrı tasarladı; bu belge ikisinin birleşimi.

## Neden

Uygulama başına Postgres (K-171) ve Redis (K-172) yalnız komutla yönetiliyor. Hangi uygulamanın veritabanı var, çalışıyor mu,
son yedeği ne zaman: bugün her uygulama için ayrı komut yazmak gerekiyor.

## Yaklaşımlar

| | Düğme | Sonuç |
|---|---|---|
| **A (seçildi)** | Komutu konsola yazar, Enter'ı kullanıcı basar | Onay kutusu, yönetici izni ve canlı çıktı konsolda zaten var |
| B | Form açar, ilerlemeyi sayfada gösterir | Saatler sürebilen işler için pencere kapanınca da izlenen ikinci bir yol gerekir |
| C | Düğme yok | Sayfa yalnız gösterir |

`db` ve `redis` canlı sunucuda hiç kullanılmadı. Oracle'da denendikten sonra sık kullanılan işlem B'ye çevrilebilir.

**Yer:** sol menüde, Uygulamalar ile Alarmlar arasında. Codex uygulamanın içinde sekme önerdi (bütün sunucuları sormak yavaş ve
eksik olabilir). Kullanıcı sayfa istedi; yavaşlık ve eksik liste aşağıdaki okuma kurallarıyla karşılanır.

## Sayfa

- Üstte başlık, özet ("3 databases on 2 servers") ve **New database**.
- Her veritabanı bir kart: P ya da R karesi, uygulama adı, `Postgres · hetzner`, durum, son yedek, bellek sınırı.
- Kartın altı: **Back up**, **Backups** ve **More** (Upgrade, Delete).
- **Backups** kartta açılır, yalnız okur. Her satırda tarih, boyut ve **Restore** vardır: yedeğin adını elle yazmak hataya açık.
- **New database**: sunucu, uygulama ve tür seçilir. Uygulamada zaten olan tür seçilemez.

| Düğme | Konsola yazılan |
|---|---|
| New database | `db create shop` / `redis create shop` |
| Back up | `db backup shop` |
| Restore (yedek satırında) | `db restore shop 20261226T223000Z` |
| Upgrade / Delete | `db upgrade shop` / `db delete shop` |
| Resume setup / Resume removal | `db create shop` / `db delete shop` |

Kurallar K-174'teki giriş düğmesiyle aynı: konsol o sunucuya geçer, satır çalıştırılmaz, kullanıcının yazdığı satır (geçmişte
gezinirken altta kalan taslak da) silinmez. Kadran'ın hazırladığı ve değiştirilmemiş satırın yerine yenisi yazılabilir. Konsol
meşgulse düğme satırı değiştirmez, nedenini söyler. `-skip-backup` hiçbir düğmede yoktur.

## Veri

- Sunucuda "hepsini listele" çağrısı yok. Yeni RPC eklenmez: v0.18.0 ve sonrası **sunucu yükseltilmeden** çalışır.
- Masaüstünün yardımcı sürecine iki okuma eklenir: `databases.list` (sunucunun uygulamalarını okur, her biri için `GetDatabase` ve
  `GetRedis` sorar, aynı anda en çok dört) ve `databases.backups` (tek uygulama, tek tür, kart açılınca).
- Okuma yalnız sayfa açılınca, **Refresh**'e basınca ve sayfadan hazırlanan komut bitince yapılır. Arka planda yoklama yok.
- Yeni yetki yok: yürütücü, proto, şema ve sunucu kodu değişmez. Yanıtta parola ya da bağlantı adresi yoktur (`Database` mesajı taşımaz).
- Sunucu ya da sayfa değişince geç gelen yanıt atılır.

`NOT_FOUND` "bu uygulamada yok" demektir. `UNIMPLEMENTED` "sunucu bu türü bilmiyor" demektir (Redis v0.18.0, Postgres v0.17.0
ister). **Başka hiçbir hata "yok" sayılmaz.** Bir uygulama okunamazsa ötekiler görünür, üstte okunamayanlar yazar.

## Durumlar (İngilizce metin; Türkçesi birlikte eklenir)

| Durum | Metin | Düğme |
|---|---|---|
| Hazır, konteyner açık | Running | Back up, Backups, More |
| Hazır, konteyner kapalı | Stopped | Back up yok; Backups, More |
| Kurulum sürüyor ya da yarıda | Setup did not finish, or is still running | Resume setup |
| Silme sürüyor ya da yarıda | Removal did not finish, or is still running | Resume removal |
| Yedek yok | None yet | |
| Hiç veritabanı yok | No databases yet | New database |
| Uygulama yok | Create an app first | View applications |
| Giriş gerekli / erişilemiyor | K-174'teki kart ve not | Sign in |
| Eski sunucu | hetzner needs Kadran v0.18.0 for Redis | |

"Running" yalnız konteynerin açık olduğunu söyler; "healthy" yazılmaz. Yanıt vermeyen veritabanını `database_down` alarmı bildirir.

## Hata olabilecek üç yer ve testi

1. **Var olan veritabanı "yok" görünür.** Eski sürüm, `NOT_FOUND`, yetki hatası ve yarım yanıt ayrı ayrı sınanır.
2. **Komut yanlış sunucuya ya da uygulamaya gider.** Hazırlanan satır ve hedef birlikte sınanır; sunucu değişince geç gelen yanıt,
   konsol meşgulken basılan düğme, elle yazılmış satır.
3. **Çok uygulamalı sunucu yavaşlar.** Çağrı sayısı ve aynı anda en çok dört sınırı sayılır; arka arkaya yenileme tek okuma olur.

Pencere testi: sayfa iki temada, kart açma, Restore satırı, dar pencere (760×520). Yeni korumalar mutasyon betiğine eklenir.

## Kapsam dışı

Sorgu çalıştırma, bağlantı adresini ya da parolayı gösterme, boyut ve bağlantı grafiği, yedek indirme, saat ayarı.

## Parçalar

1. Yardımcı süreç ve köprüdeki iki okuma. 2. Sayfa ve kartlar. 3. Konsola satır hazırlama. Tek PR; sunucu yükseltmesi gerekmez.
