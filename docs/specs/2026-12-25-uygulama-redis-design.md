# Uygulama başına Redis: `kadran redis`

Karar kaydı: K-172 (uygulama başlayınca açılır). Tasarım konuşması 25 Aralık 2026.
**(kullanıcı)** onun kararını, **(benim kararım)** bu belgede verdiğim kararı gösterir.
**Durum: ONAYLANDI (kullanıcı, 25 Aralık 2026).** Deneme aynı gün yapıldı
(aşağıda); "ölçülecek" yazan her şey hâlâ varsayımdır.

## Neden

Oturum, iş kuyruğu ya da önbellek isteyen bir uygulama bugün Kadran'da Redis bulamıyor: her uygulama kendi
kapalı ağında ve yalnız depodan derlenen imaj çalışıyor. Postgres aynı boşluğu K-171 ile kapattı.

Kararlar **(kullanıcı)**: Postgres'ten sonra Redis, aynı yapının üstüne; seçimler gerçekten daha iyiyse benim
önerdiğim gibi: kalıcı veri ve Valkey.

## Amaç

```text
kadran redis create site            kurar, REDIS_URL'i siteye ekler
kadran redis status site            sürüm, durum, bellek sınırı, son yedek
kadran redis backup site            şimdi yedek alır
kadran redis backups site           yedekleri listeler
kadran redis restore site <yedek>   seçilen yedeğe döner
kadran redis upgrade site           aynı ana sürümün yeni yamasına geçer
kadran redis delete site            son yedeği alır, konteyneri kaldırır, veriyi diskte bırakır
```

Başarı ölçütü: uygulama kuyruğa iş yazar, sunucu yeniden başlar, iş yerindedir; gece alınan yedek geri yüklenir
ve anahtarların özeti aynı çıkar; bir uygulamanın Postgres'i ve Redis'i birbirine zarar vermeden yan yana çalışır.

**Olursa başarısız sayılır:** bellek dolunca sessizce silinen veri; boş açılıp "hazır" görünen Redis; başka
uygulamanın Redis'ine erişebilen uygulama; Postgres'in bugünkü davranışının bozulması.

## Kapsam dışı (ilk sürüm)

Önbellek kipi (eski veriyi silen ayar; istenirse sonra bir seçenek); küme ve çoğaltma; modüller (arama, JSON); internete
açık port; ana sürüm yükseltmesi; masaüstü ekranı.

## Yaklaşımlar

**Hangi sunucu?**

| | Artı | Eksi |
|---|---|---|
| **A. Valkey 9 (seçildi)** | Redis istemcileriyle çalışır; BSD lisansı; resmi amd64 ve arm64 imajı | Redis 8'in yeni özellikleri yok |
| B. Redis 8 | Adı bilinen, en yeni özellikler | AGPL, RSAL ya da SSPL; dağıtan ve kullanan için daha çok soru |

**Kalıcı mı, önbellek mi?** Kalıcı seçildi. Yanlış seçimin bedeli eşit değil: kalıcı kurulup önbellek olarak
kullanılan Redis biraz disk harcar; önbellek kurulup kuyruk olarak kullanılan Redis işleri sessizce kaybeder.

**Kod nasıl büyür?**

| | Artı | Eksi |
|---|---|---|
| **A. Ortak çekirdek (seçildi, benim kararım)** | İş kilidi, gece döngüsü, gözetim ve sonuç satırı tek yerde; düzeltme ikisine birden gider | Önce çalışan Postgres kodu taşınır |
| B. `dbsetup`'ı kopyala | Postgres'e hiç dokunulmaz | Aynı ~1.500 satır iki kez; hatalar iki yerde düzeltilir |

Taşıma davranış değiştirmez; kanıtı, Postgres'in bugünkü testleri, mutantları ve gerçek Docker denetimidir.

## Denemede ölçülenler

25 Aralık 2026, geliştirme makinesinde Docker 29.9.3, `valkey/valkey:9-trixie` (9.2.2). Kısıtlar `dockerdrv`'dekiyle aynı:
`CapDrop ALL`, `no-new-privileges`, 512 süreç; 128 MB, 0,5 çekirdek. Sunucularda hiçbiri denenmedi.

| Soru | Sonuç |
|---|---|
| Resmi imaj olduğu gibi kalkıyor mu? | Hayır: root başlıyor, kullanıcı değiştiremiyor, çıkış 127. `USER 999` ile kalkıyor, etkin yetenek 0 |
| `SIGKILL` sonrası? | 50.000 anahtar yerinde, özet aynı, 1,5 sn'de hazır (son yazmadan 1,2 sn sonra öldürüldü). Düzgün durma 0,6 sn |
| Bellek dolunca? | Yeni yazma reddediliyor, okuma çalışıyor, anahtar sayısı düşmüyor |
| Günlük küçültülürken konteyner ölüyor mu? | Hayır. Sınır 64, 80 ve 96 MB iken, neredeyse doluyken bütün anahtarların üzerine yazıldı; ek bellek en çok 18 MB. En kötü durum değil: küçültme yazmadan önce bitti |
| Doluyken ve yazılırken yedek? | Alındı, konteyner ölmedi |
| Yazılırken alınan yedek tutarlı mı? | Evet: hep birlikte artan iki sayaç, 206.638 artışın ortasında alınan yedekte eşit |
| Yarım yedek yakalanıyor mu? | `valkey-check-rdb` yarısı, son baytı eksik ve tek baytı bozuk dosyayı yakalıyor (çıkış 1; sağlamda 0) |
| **AOF açıkken yalnız RDB konursa?** | **Boş açılıyor (0 anahtar) ve hazır görünüyor.** AOF kapalı açılınca 100.004 anahtar, özet aynı; sonra AOF açılıp yeniden başlatılınca da aynı |
| Uygulama kullanıcısı yönetebiliyor mu? | Hayır: ayar değiştirme, kapatma, çoğaltma, `sync`, `acl`, `monitor` reddedildi; `INFO`, `CONFIG GET`, `KEYS`, `EVAL` çalışıyor |
| Başka ağdan erişim? | Adla da IP ile de yok; aynı ağdan var (kontrol) |
| Parolasız `PING`? | `NOAUTH` yanıtı geliyor; sağlık denetimi bunu kullanabilir |

Ölçülmedi: `vm.overcommit_memory` 0 iken arka plan kaydı (deneme makinesinde ve GCP'de 1, Hetzner'de 0), gerçek kuyruk
kitaplığı, yükleme sürerken gelen yanıt, Oracle.

## Tasarım

### 1. İmaj

`deploy/redis/` altında Dockerfile ve giriş betiği: `FROM valkey/valkey:9-trixie@sha256:…`, root olmayan sayısal
kullanıcı. Postgres'teki gibi `erkanrzgc/kadran` deposundan, çalışan sürümün commit'iyle derlenir.

**Etiket çakışması:** imaj adı bugün `kadran/<uygulama>:<commit>`. Postgres ile Redis aynı commit'ten derlenince aynı adı
alırdı ve ikinci derleme birincinin yerine geçerdi. Redis imajı ayrı bir ad alır; Postgres'inki değişmez, yoksa kurulu
veritabanlarının imajı bulunamazdı.

### 2. Yetkili kod (yürütücü)

İki küçük ek: ayrılmış `redis` sürümüne ağda `redis` takma adı ve ayrı imaj adı. Yeni yetenek, bağ ya da port yok.
Sınır bugün dolu (2991 satırda 2991); ölçülen yeni sayıyla **kullanıcıya ayrıca sorulur**.

### 3. Konteyner, ağ, disk

- Ayrılmış sürüm adları `redis` ve tek seferlik işler için `redisjob`. K-171'in süzgeci bunları da kapsar: dağıtım, budama ve
  `app delete` onlara dokunmaz.
- Diskler `redisdata-<16 hane onaltılık>` ve `redisdump`; kullanıcının `-volume` girdisinde reddedilir.
- Her zaman tek kopya; eski durmadan yenisi başlamaz.

### 4. Kalıcılık ve bellek

- Her yazma günlüğe eklenir (AOF), diske saniyede bir işlenir: elektrik kesilirse en çok yaklaşık son bir saniye kaybolur.
  Her yazmada diske işlemek seçilmedi: küçük sunucularda çok yavaş olurdu.
- Bellek dolunca `noeviction`: yeni yazma hata alır, var olan veri silinmez.
- Redis'in sınırı konteynerinkinden düşük tutulur. Günlük küçültülürken bellek geçici olarak artar; pay bırakılmazsa çekirdek
  Redis'i öldürür. Varsayılan: konteyner 128 MB, Redis'in sınırı bunun
  %62,5'i, yani 80 MB.
- Sunucunun çekirdek ayarı (`vm.overcommit_memory`) **değiştirilmez**; varsayılan ayarda (0) arka plan kaydının çalıştığı
  ölçülecek: Hetzner'de değer 0.

### 5. Parolalar

`default` kullanıcısı uygulamanındır, çünkü bazı eski istemciler adresteki kullanıcı adını desteklemez. Yönetim komutlarını
(kapatma, ayar değiştirme, çoğaltma, modül) çalıştıramaz. Kuyruk araçlarının okuduğu bilgi komutları açık kalır; denenen
izinler çalıştı, tam liste gerçek istemcilerle ölçülecek. Yedek için ayrı bir yönetici vardır. Parolalar `kadrand`'da üretilir, mühürlenir, ekrana ve günlüğe
yazılmaz. `REDIS_URL` uygulamada zaten varsa kurulum reddeder.

### 6. Yedek

- Her gece Postgres yedekleriyle aynı döngüde ve elle. Tek seferlik iş Redis'ten tutarlı bir kopya (RDB) ister, tamamını
  `valkey-check-rdb` ile okur, özetini yazar, sonra asıl adına geçirir. Son 7 yedek kalır.
- Sonuç kuralı aynı: işe özel rastgele değerle biten satır yoksa yedek başarısızdır. Başarısız ya da geciken yedek alarm verir.
- Şifreli disk yedeği `redisdump`'ı taşır, `redisdata-…`'yı dışarıda bırakır.

### 7. Geri yükleme

Postgres'teki sıra: hazırla, yedekle, değiştir.

1. Yedek **yeni bir diske** konur, orada önce AOF kapalı açılır, sonra AOF'a çevrilir ve okunur; çalışan Redis'e dokunulmaz.
2. Bugünkü halin yedeği alınır; alınamazsa durulur.
3. Redis yeni diskle yeniden kurulur ve gerçek bir giriş denenir. Açılmazsa eski diske dönülür. Eski disk silinmez.

**Ölçülen tuzak:** AOF açıkken yalnız RDB dosyası konan sunucu boş açılıyor ve sağlıklı görünüyor. Bu yüzden 1. adım anahtar
sayısını yedektekiyle karşılaştırır; tutmazsa geri yükleme durur.

2 ile 3 arasında yazılanlar yeni veriye geçmez, eski diskte kalır. Komut bunu söyler.

### 8. Sağlık

Denetçi parolasız `PING` yollar; "parola gerekli" yanıtı sağlıklı demektir. "Yükleniyor" yanıtı da arıza değildir. Durmuş Redis
başlatılır; çalışan ama yanıt vermeyen yeniden başlatılmaz, alarm verilir. Açılışta veritabanlarıyla birlikte, uygulamalardan
önce kalkar.

## Güvenlik

- Yeni yetenek, `--privileged`, sunucu dizini bağı, `docker.sock` ya da açık port **yok**.
- Parola zorunlu; ağ ayrılığı tek savunma değildir.
- Ele geçirilmiş uygulama yalnız kendi Redis'ine ulaşır ve onu yönetemez, ama içindeki veriyi silebilir. Yedekler bunun için var.

## Test

Önce test; her birinin mutantı yakalanır:

- Postgres'in bütün bugünkü testleri taşımadan sonra değişmeden geçiyor;
- aynı uygulamada Postgres ve Redis: iki imaj karışmıyor, biri silinince öteki çalışıyor;
- `SIGKILL` sonrası veri yerinde; bellek dolunca yazma reddediliyor, anahtar sayısı düşmüyor;
- sınıra kadar doluyken günlük küçültme konteyneri öldürmüyor;
- tohumlu veri → yedek → geri yükleme → aynı özet; yarım ve bozuk yedek reddediliyor;
- geri yükleme her aşamada öldürülünce Redis ya eski ya yeni veriyle açılıyor, boş açılmıyor;
- uygulama kullanıcısı yönetim komutlarını çalıştıramıyor, gerçek bir kuyruk kitaplığı (BullMQ) çalışıyor;
- başka uygulamanın ağından bağlantı yok (kontrol: aynı ağdan var).

## İş sırası

Atılacak deneme yapıldı ve belge düzeltildi. Sırada dört PR var **(benim kararım)**:

1. Ortak çekirdek: davranış değişmeden taşıma.
2. Yürütücü eki, imaj, `redis create/status/delete`, sağlık.
3. Yedek, alarm, disk arşivi.
4. Geri yükleme ve `redis upgrade`.

2 ve 3 tek başına yayınlanmaz. Canlı deneme Oracle sunucusunda, ayrı onayla.

## Uygulayana kalanlar

Tablo şeması, RPC adları, hata metinleri, yoklama aralıkları ve kesin komut izin listesi.
