# Vynk: mağazadan kurulum ve parola saklama (v0.32) — tasarım

## Amaç

Kadran'ın bir kez gösterdiği parolalar ve sunucunun kasa anahtarı bugün kullanıcının eline bırakılıyor. Vynk
(yerel parola yöneticisi, aynı geliştiricinin, Apache-2.0) mağazadan bu bilgisayara kurulsun; Kadran gizli
değerleri oraya kaydedebilsin ve oradan alabilsin.

Kullanıcının kararları (30 Aralık 2026): mağazada dursun ve kurulabilsin; sunucuya değil bu bilgisayara kurulsun;
kasa anahtarı ve parolalar Vynk'te saklansın.

## Yaklaşımlar

| Yaklaşım | Artı | Eksi |
|---|---|---|
| **A. "Bu bilgisayar" uygulaması (seçilen)** | Vynk'in yerel kalma sınırı korunur; kasa internete çıkmaz | Mağazaya ikinci bir kurulum türü girer |
| B. Sunucuya konteyner | Mağazanın bugünkü yolu | Vynk yalnız 127.0.0.1'i kabul ediyor, sunucu tarafında kullanıcı girişi yok |
| C. Yalnız GitHub bağlantısı | En az iş | "Mağazadan kurulsun" isteğini karşılamaz |

Kasa için: **yeni şifreleme yazılmaz.** Sunucudaki değerler bugünkü gibi `vault.key` (age) ile mühürlü kalır, çünkü
yürütücü konteyneri kullanıcı yokken de açabilmeli. Vynk'te anahtarın kopyası ve parolaların okunabilir kopyası
durur. Kasayı Vynk'e taşımak (sunucunun her açılışta Vynk'e sorması) bu yüzden elendi.

## Sınırlar

- Ayrıcalıklı yüzey ve sunucu kodu değişmez; iş yalnız masaüstü ve CLI'dadır.
- Kadran `bridge.token` ve `vault.db` dosyalarını okumaz, köprü adresini çağırmaz. Tek yol `vynk` komutudur.
- Gizli değer komut satırına, ortam değişkenine, geçici dosyaya, konsol geçmişine ya da kayda yazılmaz; `vynk`e
  standart girdiden gider, ondan standart çıktıdan gelir.
- Kadran Vynk'in ana parolasını istemez, görmez.
- Kaydetme ve alma her seferinde kullanıcının tıklaması ve Vynk'teki onayıyla olur.

## 1. Mağazada Vynk

Kart Güvenlik kategorisindedir: V logosu (`assets/vynk-icon-192.png`), "Bu bilgisayar" etiketi. Sunucu, alan adı ve
bellek uyumu sorulmaz. Sunucu tariflerinin listesine (`internal/catalog`) girmez: `app install vynk` diye bir şey yok.

| Durum | Düğme |
|---|---|
| Vynk yok | Kur |
| Var, kapalı | Aç |
| Var, çalışıyor | Aç, Durdur |
| Kadran'ın kurduğu sürüm gömülü sürümden eski | Güncelle |
| Kadran kurdu | Kaldır (kasa verisi kalır) |
| Windows x64 dışı | Kur yok; "Kaynaktan çalıştır" bağlantısı |

**Bulma sırası:** Kadran'ın kurduğu kopya, sonra `toolrun.Find("vynk")` (PATH). PATH'te varsa Kur gösterilmez: ikinci
kopya ikinci bir kasa demektir. PATH'teki kopya kullanıcınındır; Kadran onu güncellemez, kaldırmaz.

**Kurulum:**

1. Sürüm, adres, boyut ve SHA-256 Kadran'ın içinde sabittir. Adres yalnız `github.com/erkanrzgc/vynk/releases/`.
   K-179'daki "Kadran indirmez" kararı Kadran'ın kendi imzasız kurulum dosyası içindi; burada özet zaten kurulu
   olan Kadran'dan geliyor.
2. Boyut sınırıyla geçici dizine iner. Özet tutmazsa silinir, hiçbir şey açılmaz.
3. Zip açılırken dizin dışına çıkan yol, bağ ve sınırı aşan toplam boyut reddedilir.
4. `%LOCALAPPDATA%\Programs\Vynk\<sürüm>` altına taşınır. Kasa verisi ayrı durur: `%LOCALAPPDATA%\Vynk\data`.
5. Güncellemede Vynk durdurulur, yeni sürüm açılır; açılmazsa eski sürüm geri başlatılır. Veri dizinine dokunulmaz.

**Başlatma:** `toolrun.Run` işi bitince bütün süreç ağacını öldürüyor; `vynk up` onunla başlatılırsa arka plandaki
sunucu da ölür. Başlatma için ayrı ve yalnız sabit argüman alan bir yol gerekir.

## 2. Vynk'e kaydet

| Ne | Nereden | Vynk kaydı |
|---|---|---|
| Kasa anahtarı | Sunucu sayfası; CLI `kadran vault save root@sunucu` | `ssh`: `agePublicKey`, `ageSecretKey`, sunucu adı |
| Kurulan uygulamanın üretilen parolası | Gizli kart | `login`: adres, kullanıcı, parola, uygulama ve sunucu adı |
| Kadran parola kapısının parolası | Gizli kart | `login` |
| TOTP kurtarma kodları | Gizli kart | `note` |

- Kasa anahtarı ekranda hiç gösterilmez: root SSH ile okunur, X25519 anahtarı olduğu doğrulanır, doğrudan Vynk'e gider.
  `root@` yerine sudo'lu yönetici hedefi de çalışır. Vynk kaydı köprüye kapalı açılır; onu sonradan yalnız Vynk'in
  kendi ekranı gösterir.
- Bugün gizli kart yalnız TOTP çıktısını gösteriyor; kurulum ve kapı parolaları konsol çıktısına düz yazılıyor
  (`printSignIn`, `printGate`). İkisi de masaüstünde gizli karta taşınır. CLI'da terminale yazılmaya devam eder.
- Kartın metninden değer ayıklanmaz. CLI, gizli çıktının yanında yapılı kaydı da verir; kayıt masaüstünün Go
  tarafında bellekte tutulur, arayüz yalnız "bu koşunun kaydını kaydet" der. Kart kapanınca silinir.
- Kaydetme başarısız olursa kart açık kalır; değer hâlâ görünür. Kullanıcı bugünkü gibi elle de saklayabilir.
- Kasa anahtarının kaydedildiği tarih bilgisayarda tutulur (değer değil) ve sunucu sayfasında yazar. Vynk her
  seferinde yeni kayıt açtığı için ikinci kaydetmeden önce bu tarih gösterilip sorulur.

## 3. Vynk'ten al

Uygulama formundaki ortam değişkenleri bölümünde "Vynk'ten al": köprüye açık `env` kayıtları adlarıyla listelenir,
değişken adları seçilir. Formda yalnız adlar görünür ("3 değişken · Vynk"). Değerler gönderme anında, tek onayla
(`get --fields … --json`) Go tarafında alınır ve bugünkü kayıt yoluna verilir; arayüze hiç gelmez. Aynı ad hem elle
yazılmış hem seçilmişse form göndermez, hangisi olduğunu sorar.

`toolrun` standart girdi desteği kazanır. Vynk çıkış kodlarının karşılığı:

| Kod | Kullanıcıya |
|---|---|
| 10 | Vynk'i açıp kilidini kaldır, köprüyü aç |
| 11 | Vynk'te reddedildi |
| 12 | Onay süresi doldu, yeniden dene |
| 13, 14 | Kayıt yok ya da köprüye kapalı |
| öteki | Vynk yanıt vermedi (ayrıntı gizli değer taşıyabileceği için gösterilmez) |

## Vynk tarafında önce gerekenler

Kullanıcı Vynk oturumunda yapar; Kadran işinin 2. ve 3. bölümü bunları beklemez.

1. `package-windows.ps1` iki `node.exe` bulunca yollarını birleştiriyor; ilkini seçmeli (CI e2e windows bu yüzden kırık).
2. Veri dizini ayarlanabilmeli (`VYNK_DATA_DIR`): bugün `app/data`, program klasörünün içinde.
3. Pakette `vynk.cmd` ve `package.json`: taşınabilir kopyanın CLI'ı ve gerçek sürüm numarası için.
4. `vynk status --json`: çalışıyor mu, köprü açık mı, hangi port.
5. `Vynk-Windows-x64.zip` ile bir GitHub sürümü.

## Kapsam dışı

- Kullanıcının v0.32'den önce girdiği değerleri kendiliğinden aktarmak: `kadrand` onları okuyamaz.
- Değer değişince Vynk ile sunucu arasında eşitleme. Kopya, kaydedildiği andaki değerdir.
- Uzak yedeğin özel anahtarı: kasa anahtarıyla aynı yerde durmamalı; arayüz de bunu söyler.
- macOS ve Linux paketi, Vynk mobil.

## Kabul ölçütleri

- Özeti tutmayan, dizin dışına yazan ya da boyutu aşan paket kurulmuyor; testler denetim kaldırılınca kırmızı.
- Güncelleme ve kaldırma sonrası kasa dosyası bayt bayt aynı (uydurma kasa ile).
- Vynk, Kadran kapanınca da çalışmaya devam ediyor.
- Kaydetme ve alma sırasında değer süreç argümanlarında, konsol geçmişinde, geçici dosyalarda ve arayüze giden
  mesajlarda aranıyor, bulunmuyor.
- Uydurma kasalı ayrı bir Vynk kopyasıyla uçtan uca: kaydet, al, reddet, süre doldur, kilitliyken dene. Kullanıcının
  kendi kasası denemelerde kullanılmaz.
- Vynk'ten geri alınan kasa anahtarının kopyası, deneme sunucusunda mühürlü bir değeri açıyor.

## Sıra

1. `toolrun` standart girdi + `vynk` paketi (sahte `vynk` ile test).
2. Vynk'e kaydet (gizli kart, kasa anahtarı).
3. Vynk'ten al.
4. Mağaza kartı: Aç/Durdur, sonra Vynk sürümü yayınlanınca Kur/Güncelle/Kaldır.
