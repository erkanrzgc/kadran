# Uygulama başına Postgres: `kadran db`

Karar kaydı: K-171 (uygulama başlayınca açılır). Tasarım konuşması 23 Aralık 2026.
**(kullanıcı)** onun kararını, **(benim kararım)** bu belgede verdiğim kararı gösterir.
**Durum: ONAYLANDI (kullanıcı, 24 Aralık 2026).**

## Neden

Kadran'da veritabanı kurulamıyor: her uygulama kendi kapalı ağında ve yalnız depodan derlenen imaj
çalışıyor. Veritabanı isteyen bir uygulama bugün dış bir hizmete muhtaç.

Kararlar **(kullanıcı)**: önce Postgres, Redis sonra; ilk deneme Hetzner'de; **her uygulamanın kendi
Postgres'i olur**, ortak veritabanı yok.

## Amaç

```text
kadran db create site            Postgres kurar, DATABASE_URL'i siteye ekler
kadran db status site            sürüm, durum, disk, son yedek
kadran db backup site            şimdi yedek alır
kadran db backups site           yedekleri listeler
kadran db restore site <yedek>   seçilen yedeğe döner
kadran db upgrade site           aynı ana sürümün yeni yamasına geçer
kadran db delete site            son yedeği alır, konteyneri kaldırır, veriyi diskte bırakır
```

Başarı ölçütü: Hetzner'de tohumlu veriyle kurulan veritabanı gece kendiliğinden yedeklenir, yedek
boş bir veritabanına döndürülür ve özetler aynı çıkar; bu sırada uygulamanın dağıtımı, budaması ve
sunucunun yeniden başlaması veritabanına zarar vermez.

**Olursa başarısız sayılır:** sessiz veri kaybı; alınmış görünen ama açılmayan yedek; başka
uygulamanın veritabanına erişebilen uygulama.

## Kapsam dışı (ilk sürüm)

Redis; ortak veritabanı; ana sürüm yükseltmesi (18 → 19); çoğaltma ve anlık kurtarma (PITR); internete
açık port; `db shell`; parola değiştirme; masaüstü ekranı (sonraki iş).

## Yaklaşımlar

| | Artı | Eksi |
|---|---|---|
| **A. Uygulama başına Postgres, uygulamanın ağında (seçildi, kullanıcı)** | Yalıtım aynen kalır; arıza ve yedek ayrı; yeni ağ yetkisi yok | Her veritabanı ayrı bellek ister |
| B. Tek ortak Postgres | Az bellek, veri paylaşımı | Yürütücüye ağlar arası bağlama yetkisi gerekir; tek arıza hepsini durdurur |
| C. Dış hizmet ya da sunucuya doğrudan kurulum | Kod az | Dış hizmet bugün de mümkün, istenen bu değil; doğrudan kurulum konteyner dışına yeni yüzey açar |

## Denemede ölçülenler

23 Aralık 2026, geliştirme makinesinde Docker 29.9.3, `postgres:18-trixie` (18.7). Konteyner kısıtları
`dockerdrv`'dekiyle aynı: `CapDrop ALL`, `no-new-privileges`, 512 süreç; 256 MB, 0,5 çekirdek. Diskin
`nodev,nosuid` bağı denenmedi. Hetzner'de henüz hiçbiri denenmedi.

| Soru | Sonuç |
|---|---|
| Resmi imaj olduğu gibi kalkıyor mu? | Hayır: root başlıyor, `chown` reddediliyor, çıkış 1 |
| `USER 999` ile? | Evet, etkin yetenek 0; ilk kurulum ~7 sn |
| Başka ağdan erişim? | Adla da IP ile de yok; aynı ağdan var (kontrol). Parolasız bağlantı reddediliyor |
| `SIGKILL` sonrası? | 50.000 satır yerinde, 3 sn'de hazır. Düzgün durma 1,2 sn |
| Boşta bellek? | 35 MB. 20 bağlantılı pgbench'te bellekten öldürme 0, başarısız işlem 0 |
| Yazma sürerken döküm tutarlı mı? | Evet: döküm boyunca ~580 aktarım yapıldı, yedekte toplam tam 2.000.000 |
| Geri yükleme aynı mı? | 100.000 + 2.000 satırın özeti aynı; tek satır değişince özet farklı (kontrol) |
| Yarım kalmış yedek yakalanıyor mu? | `pg_restore --list` **yakalamıyor** (çıkış 0); dosyanın tamamını okumak yakalıyor (çıkış 1) |
| Bozuk yedek hedefe zarar verir mi? | `--single-transaction` ile hayır, özet değişmedi |
| Parolayı ortam değişkeninden değiştirmek? | Etkisiz: yalnız ilk kurulumda okunuyor |
| **İlk kurulum yarıda kesilirse?** | **Kalıcı bozuk.** Üç denemenin üçünde de `app` veritabanı yoktu ya da sunucu sürekli çöküyordu; ikisinde `pg_isready` yine de "kabul ediyorum" dedi |

## Tasarım

### 1. İmaj: Kadran'ın kendi deposundan

`deploy/postgres/` altında küçük bir Dockerfile ve giriş betiği: `FROM postgres:18-trixie@sha256:…`,
`USER 999`. Mevcut `ImageBuild` ile `erkanrzgc/kadran` deposundan, **çalışan sürümün tam commit'iyle**
derlenir. İmaj çekme yetkisi ve serbest imaj adı eklenmez **(benim kararım)**.

- `kadrand` bugün 12 haneli commit taşıyor; derleme 40 hane istiyor. Tam commit de damgalanır.
- Sunucuda `--allow-repo` listesi varsa (iki sunucumuzda var) `erkanrzgc/kadran` listede olmalı. Yoksa
  `db create` ne ekleneceğini söyleyip durur; listeyi kendisi değiştirmez.

### 2. Yarım kurulum kalmaz

Giriş betiği kurulumu geçici bir alt dizinde yapar, rolleri ve veritabanını oluşturur, sunucuyu düzgün
kapatır, sonra dizini tek adımda (`rename`) yerine koyar. Başlangıçta geçici dizin görürse siler ve
baştan başlar. `db create` bitti demek için `pg_isready` yetmez: uygulama kullanıcısıyla gerçek bir
sorgu başarılı olmalı. Bu sorgu kurulum anında, parola henüz bellekteyken yapılır (bkz. 5). Betik sonunda
`exec` ile Postgres'e döner ki durdurma sinyali ona ulaşsın.

### 3. Konteyner, ağ, disk

- Veritabanı, uygulamanın kendi `app_id`'si altında ayrılmış `db` sürüm adıyla çalışır; böylece onun
  ağına düşer. Uygulama sürümleri `r1`, `r2`… olduğu için çakışmaz.
- Her zaman tek kopya. Yenileme sırası: eskiyi durdur, sil, yeniyi başlat. İki Postgres aynı dizini
  asla birlikte açmaz. Durma süresi uygulamalarınkinden (10 sn) uzun tutulur.
- Veri dizini her kurulumda yeni bir ad alır (`pgdata-<16 hane onaltılık>`): eski verinin üstüne kurulum
  olmaz. Yedekler `pgdump` diskinde durur. İki ad da ayrılmıştır: kullanıcının `-volume` girdisinde
  reddedilir, uygulamada zaten varsa `db create` durur.
- Uygulama `db` adıyla bağlanır. Konteynerin kendi adı alt çizgi içeriyor ve bazı dillerin URL
  çözücüleri bunu kabul etmeyebilir. Bunun için yürütücü, **yalnız `db` sürümüne** sabit takma ad verir.

### 4. Silinmeye karşı koruma

Bugün dağıtım, `prune` ve `app delete` uygulamanın etkin sürümü dışındaki **her** konteyneri kaldırıyor;
veritabanını da kaldırırlardı. Üç yol tek bir ortak süzgeçten geçer ve ayrılmış adları atlar.
`app delete`, veritabanı varken reddedilir ve `db delete`'i gösterir. Vekil `db`'ye asla rota vermez.
**Bu parça, veritabanı kurabilen koddan önce birleşir.**

### 5. Parolalar

İki rol: yönetici (yalnız Kadran'ın yedek ve geri yükleme işleri) ve uygulamanın kullandığı, süper
kullanıcı **olmayan**, kendi veritabanının sahibi rol. Parolalar `kadrand`'da rastgele üretilir, kasayla
mühürlenir (K-123), ekrana ve günlüğe yazılmaz. Mührü yalnız yürütücü açabildiği ve mühür uygulama ile
değişken adına bağlı olduğu için, her parola veritabanı ve iş konteynerlerinin kullanacağı **bütün** adlarla
kurulum anında mühürlenir. `DATABASE_URL` uygulamada zaten varsa `db create`
üstüne yazmaz, reddeder. Yeni değer sonraki dağıtımda geçerli olur; komut bunu söyler.

### 6. Yedek

- Her gece 22:30 UTC'de ve elle. Aynı imajdan tek seferlik bir konteyner (`dbjob` sürüm adı) `pg_dump -Fc` alır,
  geçici ada yazar, **tamamını geri okur**, özetini çıkarır, ancak sonra asıl adına geçirir.
- Yürütücü çıkış kodunu bildirmiyor. İş, en sonda tek bir başarı satırı yazar; satır yoksa **başarısız**
  sayılır. Yeni yetki gerekmez. Satır, o işe özel rastgele bir değer taşır; veritabanından gelen bir metin
  onu taklit edemez.
- Son 7 yedek kalır; yenisi doğrulanmadan eskisi silinmez. Geri yüklenmekte olan yedek asla budanmaz.
- 23:30'daki şifreli disk yedeği dökümleri de alır ve sunucu dışına taşır. Çalışan veri dizini
  o arşivden **çıkarılır**: çalışırken kopyalanan dosyalar tutarlı değil. Kural yalnız
  `<uygulama>/pgdata-<16 hane>` yoluna uyar; `pgdump` ve kullanıcının `db-data` gibi diskleri arşivde kalır.
- Disk yedeği isteğe bağlı bir kurulum. Kapalıysa dökümler veriyle **aynı diskte** durur; `db status` bunu
  açıkça yazar.
- Yedek başarısızsa ya da 26 saatten eskiyse alarm verilir.

### 7. Geri yükleme

1. Boş disk denetlenir (eski ve yeni kopya bir süre birlikte durur). Sonra bugünkü halin yedeği alınır;
   alınamazsa durulur.
2. Yedek, yeni ve boş bir veritabanına **uygulama rolüyle** yüklenir; yönetici yalnız veritabanı oluşturur
   ve ad değiştirir. Böylece yedekteki kod süper kullanıcı olarak çalışmaz. Hata olursa çalışan veritabanına dokunulmamıştır.
3. Bağlantılar kesilir, iki veritabanının adları değiştirilir. Eskisi bir sonraki geri yüklemeye kadar
   `app_old` adıyla kalır.

Üstüne yükleme (`--clean`) seçilmedi **(benim kararım)**: yedekten sonra eklenmiş tablolar kalırdı. Ad
değiştirme yolu ve kısa kesintisi henüz ölçülmedi.

**Veritabanı bozulduysa** birinci adım başarısız olur. Kurtarma yolu: `db delete -skip-backup` (ayrıca
onay ister) → `db create` (yeni veri dizini) → `db restore`. `db delete` eklediği `DATABASE_URL`'i de
kaldırır; bozuk veri dizini ve yedekler diskte kalır.

### 8. Sağlık ve açılış

Sağlık denetçisi veritabanına bir Postgres bağlantı isteği yollar ve parola sorusu bekler (HTTP değil,
parola gerekmez). **Durmuşsa başlatır; çalışıyor ama yanıt vermiyorsa yeniden başlatmaz, alarm verir:**
çökme sonrası toparlanma uzun sürebilir, "bağlantı dolu" da arıza değildir. Sunucu
açılışında önce veritabanları, sonra uygulamalar kalkar. Veri dizini sorunu yeniden başlatmayla
geçmiyorsa alarm verilir; Kadran veriyi **asla kendiliğinden silmez**.

### 9. Sınırlar

Varsayılan 256 MB ve 0,5 çekirdek, bayrakla değişir. `db create`, sunucuda boş bellek yetmiyorsa
reddeder. GCP (1 GB) ilk sürümün hedefi değil.

## Güvenlik

- Yeni yetenek, `--privileged`, sunucu dizini bağı, `docker.sock` ya da açık port **yok**.
- Ele geçirilmiş bir uygulama yalnız kendi veritabanına ulaşır; oradaki rolü süper kullanıcı değildir.
- Ele geçirilmiş bir `kadrand`, bugün uygulamalara yapabildiğini veritabanına da yapabilir (durdurma,
  silme). Sunucu dışındaki şifreli yedekler bunun için var; disk yedeği kapalıysa bu koruma yoktur.
- **Yürütücü satır sınırı (2981):** beklenen tek ek takma ad (tahmin: 10 satırdan az). Sınır, kodun o günkü
  ölçümüne eşitlenmişti; yani bu ek büyük olasılıkla küçük bir yükseltme ister. Ölçülen sayıyla ayrıca
  **kullanıcıya** sorulur.

## Test

Önce test. En az şunlar kanıtlanır, her birinin mutantı yakalanır:

- dağıtım, `prune`, `app delete` ve onarım `db` konteynerine dokunmuyor;
- kurulum her aşamada öldürülünce sonraki başlangıç sağlam veritabanı veriyor;
- yarım yedek reddediliyor, eskiler duruyor; başarı satırı olmayan iş başarısız sayılıyor;
- tohumlu veri → yedek → geri yükleme → aynı özet; bozuk yedekte çalışan veri değişmiyor;
- bozuk veritabanı: yedeksiz silme → yeni kurulum → eski yedekten geri yükleme;
- en eski yedek seçildiğinde geri yükleme onu budamıyor;
- disk arşivinde `pgdump` ve `db-data` var, `pgdata-…` yok;
- çalışan ama yanıt vermeyen veritabanı yeniden başlatılmıyor;
- başka uygulamanın ağından bağlantı yok (kontrol: aynı ağdan var).

## İş sırası

Proje büyüklüğünde bir iş; dört ayrı PR **(benim kararım)**:

1. Koruma: ayrılmış adlar, ortak süzgeç.
2. İmaj, `db create/status/delete`, sağlık ve açılış sırası.
3. Yedek, alarm, disk yedeğinden veri dizinini çıkarma.
4. Geri yükleme ve `db upgrade`.

2 ve 3 tek başına yayınlanmaz: **yedeği ve geri yüklemesi olmayan veritabanı sürüme girmez.** Dördü
bitince tek sürüm, sonra ayrı onayla Hetzner denemesi.

## Uygulayana kalanlar

Tablo şeması, RPC adları, hata metinleri, yoklama aralıkları; `/dev/shm` (64 MB) ve disk dolması
davranışının ölçülmesi; URL'de alt çizginin hangi dillerde sorun çıkardığının ölçülmesi.
