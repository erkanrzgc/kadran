# Masaüstü kullanım rehberi

Kadran masaüstü, SSH üzerinden kendi sunucunu yönetir. Uygulama özel SSH anahtarını veya Git token'ını okumaz ve saklamaz. Anahtar yönetimi OpenSSH/ssh-agent, sunucu kurulumu `kadran bootstrap` üzerinden yapılır.

## Kurulum

v0.19.0'dan başlayarak yayın dosyaları arasında [`Kadran-Setup.exe`](https://github.com/erkanrzgc/kadran/releases/latest/download/Kadran-Setup.exe) var (K-173). 64 bit Windows 10 ve üstü gerekir; macOS ve Linux'ta masaüstü yok. Yalnız senin Windows hesabına kurar, yönetici izni istemez ve Başlat menüsüne kısayol koyar. İlk kurulumda klasörü seçebilirsin (varsayılan `%LOCALAPPDATA%\Programs\KadranDesktop`); güncelleme aynı klasörde kalır.

v0.32.0'dan başlayarak kurulum iki ek sunar, ikisi de pencerede işaretli gelir (K-212):

- **`kadran` komutu:** terminal ve Agents sayfası içindir. `%LOCALAPPDATA%\Programs\kadran` dizinine kurulur ve kullanıcı `Path`'ine eklenir; komutu görmek için yeni bir terminal aç.
- **Masaüstü kısayolu.**

Sonraki kurulumlar seçimini hatırlar. İşaretini kaldırdığın eki, kurulum koyduysa kaldırır; daha önce `get-kadran.ps1` ile kurduğun komutu yalnız günceller, hiç silmez.

Dosya henüz imzalı değil: Windows "bilinmeyen yayıncı" uyarısı gösterebilir. Çalıştırmadan önce özetini yayındaki [`SHA256SUMS`](https://github.com/erkanrzgc/kadran/releases/latest/download/SHA256SUMS) satırıyla karşılaştır:

```powershell
(Get-FileHash .\Kadran-Setup.exe).Hash.ToLower()
```

Bu, bozuk ya da eksik inen dosyayı yakalar. Özet de aynı yayın sayfasından geldiği için ele geçirilmiş bir GitHub hesabına karşı korumaz.

**Güncelleme:** Kadran'ı kapat, yeni `Kadran-Setup.exe`'yi çalıştır. Yeni sürüm bildirimi yok. **Kaldırma:** Windows Ayarlar > Uygulamalar > Kadran. Sunucu listen, ayarların ve SSH anahtarların kalır; ayarları da silmek istersen `%AppData%\kadran-desktop` dizinini sil (sunucu listesi `%AppData%\kadran`'da ve CLI ile ortaktır). **Sessiz kurulum:** `Kadran-Setup.exe /S`, eklerle `/S /CLI=1 /DESKTOP=1` (sorulmadan kurulmazlar); çıkış kodu 0 değilse kurulum tamamlanmadı, uygulama açıksa 2 döner ve hiçbir şey değişmez.

## Derleme

Bugün yalnız Windows'ta derlenir ve çalışır (Wails, K-165). Gerekenler: Go 1.26.12+, Node 22.18+, NSIS 3.13 (`winget install --id NSIS.NSIS --exact --version 3.13`), [`buf`](https://buf.build/docs/installation) ve `buf.gen.yaml`'daki iki yerel eklenti. Depo kökünde `buf generate`, sonra `desktop/` içinde `npm ci` ve `npm run dist`. Çıktı `desktop/dist/` altında: tek başına çalışan `Kadran.exe`, `kadran-cli.exe` (`kadran` komutu), `THIRD_PARTY_NOTICES.txt` ve hepsini kuran `Kadran-Setup.exe`; hiçbiri imzalı değil. `npm run check:installer` kurulum dosyasını hesabında gerçekten kurar, günceller ve kaldırır; Kadran kuruluysa başlamaz. Pencereyi Windows'un WebView2'si çizer; Windows 10 ve 11'de kurulu gelir. Kenar çubuğundaki sürüm, ikilinin derlendiği etikettir.

## İlk bağlantı

1. Sunucuyu README'deki kurulumla hazırla; yönetici açık anahtarın `kadran-client` kullanıcısına kaydedilmiş olsun.
2. Bu bilgisayarda OpenSSH kurulu olmalı. Parola korumalı anahtarın varsa önce ssh-agent'a ekle.
3. Sunucunun SSH host anahtarını sağlayıcı konsolu veya güvenilir bir kanaldan doğrula, sonra OpenSSH'nin bilinen sunucu kaydını hazırla. Masaüstü `BatchMode=yes` kullanır: ilk güven veya parola istemi açmaz.
4. **Sunucular** ekranında **Makine bağla** düğmesine bas. Sunucuda Kadran yoksa **Yeni sunucu** sekmesinde adresi yaz (`root@sunucu`): pencere kurulum komutunu hazırlar, sen kopyalayıp bu bilgisayarın terminalinde çalıştırırsın, bitince **Bağlan** dersin. Kadran komutu kendisi çalıştırmaz. Sunucuda Kadran varsa **Kadran kurulu** sekmesinde `kadran-client@sunucu` veya `kadran-client@sunucu:2222` hedefini yaz. Profil adı bu bilgisayarda saklanır. Hata metni kimlik, host güveni veya ağ sorununu ayırt etmek için korunur.

Sunucu listesi CLI ile ortaktır (K-162): `kadran server add` ile eklenen sunucu, pencereye dönünce kart olarak görünür; masaüstünde eklenen de `kadran status -s <ad>` ile kullanılır. Liste yapılandırma dizininde durur (`%AppData%\kadran\servers.json`, Linux'ta `~/.config/kadran/servers.json`) ve anahtar, parola ya da jeton taşımaz. Electron sürümündeki eski profil listesinin bu dosyaya bir kez taşınması Wails sürümünde yok (K-165); eski `profiles.json` olduğu yerde durur.

Uygulama **Sunucular** ekranında açılır: kayıtlı her sunucu bir kart. Karta basınca sunucu açılır; üst çubuktaki `Sunucular / ad ⌄` menüsünden başka sunucuya geçilir, iki ya da daha çok sunucu açıkken üst çubukta sekmeler çıkar. Eski sunucunun geç gelen yanıtı yeni sunucunun ekranını değiştirmez. Başlatılmış bir işlem, ekranı kapatınca otomatik olarak geri alınmış sayılmaz; yeniden bağlanıp sürüm geçmişini kontrol et.

## Uygulamalar

**Applications / Uygulamalar** altında uygulama oluştur, kaynak deposunu seç. Depo adı yazılınca Kadran oraya bakar: Dockerfile varsa onu kullanır, yoksa tanıdığı türü (Go, Python, Node.js, site) söyler; tür ve başlatma komutu değiştirilebilir (K-209). Port, sağlık yolu, alan adı, replika ve zorunlu kaynak sınırlarını belirle. Kaynak ve konteyner portu oluşturulduktan sonra bu formdan değişmez; ayrı uygulama tanımı gerektirir.

Uygulama ayrıntısında canlı sürüm ile derleme durumu ayrı gösterilir. “Built” bir imajın üretildiğini söyler; “Live” trafiğin o sürüme yönlendirildiğini söyler. Eski sunucu canlı sürüm bilgisini sağlamazsa arayüz “bilinmiyor” gösterir.

**Deploy / Dağıt** dal, etiket veya tam 40 haneli küçük harf commit kabul eder. Dal çözümü bu bilgisayarda yapılır; sunucuya sabit commit gider. Özel depoda tam commit kullan. İşlem sırasında düğmeler kilitlenir; çıktı en fazla 512 KiB tutulur. Zaman aşımı kesin geri alma anlamına gelmez: yeniden dağıtmadan önce geçmişi yenile. **Rollback / Geri al** önceki aktif sürüme döner; keyfi bir eski sürüm seçimi desteklenmez.

Dağıtım, geri alma ve silme penceresinde uygulamanın adını birebir yaz. Durum değiştiren HER işlem (oluşturma, değiştirme, dağıtım, geri alma, silme, yedek) ayrıca ana süreçte yerel onay ister; varsayılan düğme Vazgeç'tir ve aynı anda tek onay kutusu açılır. Kutu sunucuyu, uygulamayı ve neyin değişeceğini gösterir; ortam değişkenlerinin ve build argümanlarının yalnız adları görünür, değerleri asla. Kutuda vazgeçersen işlem penceresi kapanır ve ekranda "vazgeçildi" iletisi kalır. Canlı uygulama, sayfasındaki **Uninstall / Kaldır** ile veritabanı ve yan servisleriyle birlikte kaldırılır; verinin kalıp kalmayacağını sen seçersin (K-221). Veriyi de silmek ikinci bir onay ister.

**Maintenance / Bakım** anahtarı ziyaretçiye kısa bir sayfa gösterir, uygulama çalışmaya devam eder (K-220).

## Yapılandırma ve veri

Ortam değişkenlerinin mevcut değerleri sunucudan geri okunmaz. Bir alan adını değiştirirken gizli değerlerin korunması gerekir; düzenleyicide yalnız açıkça değiştirdiğin değerler gönderilir. Yeni değerler age ile mühürlenir, ancak çalışan konteyner ortamında düz metin bulunur. Dockerfile çıktısına veya build argümanlarına sır yazma.

Parola yöneticisi [Vynk](https://github.com/erkanrzgc/vynk)'i mağazadan bu bilgisayara kurabilirsin (64 bit Windows). Kasası `%LOCALAPPDATA%\Vynk\data` altındadır; güncelleme ve kaldırma ona dokunmaz. Onu Kadran'dan aç: program klasöründeki `Vynk.bat` ayrı, boş bir kasa açar.

Bilgisayarında Vynk varsa ortam değişkenlerini **Vynk'ten al** ile de seçebilirsin. Formda yalnız değişken adları görünür; değerler Kadran'ın onay kutusundan ve Vynk'teki onayından sonra okunup doğrudan sunucuya gider. Yalnız Vynk'te köprüye açtığın kayıtlar listelenir. Kadran'ın ürettiği parolalar bir kez kartta görünür: **Vynk'e kaydet** onları kasana yazar, kartı kapatınca silinirler. Sunucunun kasa anahtarını Güvenlik sayfasından aynı şekilde kaydet; o anahtar ekrana hiç gelmez.

Hacimler ada göre birleştirilir; bağlamayı kaldırmak diskteki veriyi silmez. Replikalar ve eski/yeni sürüm aynı dizini kullanır. SQLite veya tek yazarlı veritabanını blue-green sırasında iki sürüme açma. Harici veritabanı ya da uygulamaya özel bakım prosedürü kullan.

## Log, alarm, yedek ve denetim

- **Logs / Loglar** son 100, 500 veya 1000 satırı getirir. Sürekli akış değildir. Yenile düğmesi yeni bir görüntü alır; çıktı boyut sınırına ulaşınca kesildiği belirtilir.
- **Alarms / Alarmlar** etkin arızaları gösterir. Yerel liste dışarı bildirim teslimini kanıtlamaz; Telegram isteğe bağlı ayrı kurulumdur.
- **Backups / Yedekler** kontrol veritabanı yedeklerini listeler ve yeni yedek alır. Bunlar uygulama hacimlerini içermez. Kurtarma için [operasyon rehberini](operations.md) kullan.
- **Audit / Denetim** kayıtların aktörünü, parametrelerini ve sonucunu ayrıntıda gösterir. Doğrulama başarısızsa eski yeşil sonuç güncel gösterilmez. Son başarılı zaman görünür; sonuç beş dakika sonra eski sayılır. Önceden gözlenen bozuk zincir kanıtı hata ile silinmez.

## Agents

Claude, ChatGPT (Codex ile), Gemini (Antigravity ile) ve açık modelleri (OpenCode, Ollama, LM Studio) sunucuya MCP ile bağlar. **Connect / Bağla** kutusundaki komutu kendi
terminalinde bir kez çalıştır; `kadran` komutu kurulu olmalı. **What can it do? / Ne yapabilir?** altında o sunucu için okuma, dağıtma, geri alma ve yedek alma izni verilir;
dağıtma ve geri alma yalnız seçtiğin uygulamalarda geçer. İzin genişleten her değişiklik onay ister. **Recent work / Son işler** yardımcının yaptıklarını ve reddedilenleri gösterir.
İzinler yalnız MCP bağlantısını sınırlar: bu bilgisayarda komut çalıştırabilen bir yardımcı `kadran`ı kendisi de çalıştırabilir (K-208).

## Ayarlar ve Yardım

- **Notifications / Bildirimler:** hangi alarmların bu bilgisayarda bildirim çıkaracağı ve sessiz saatler. Kritik alarm sessiz saatte de çıkar; Telegram ve e-posta değişmez.
- **Updates / Güncellemeler:** masaüstü, sunucular ve güncellemesi olan mağaza uygulamaları.
- **Move settings / Ayarları taşı:** sunucu listesi ve görünüm bir dosyaya yazılır, başka bilgisayarda okunur. Anahtar, kod ve ajan izni dosyada yoktur (K-223).
- **Help / Yardım:** hata metniyle aranan çözümler, sunucuyu ve siteyi denetleyen **Check** düğmesi ve sırları çıkarılmış hata özeti (K-224).

## Görünüm

**Settings / Ayarlar** altında iki tema var: **Açık** (varsayılan) ve **Koyu**. İkisinde de kenar çubuğu ve üst çubuk camdır: arkasında masaüstü bulanık görünür. İçerik camın içindeki opak panellerdedir. Windows 11'de pencere arka plana geçince de cam kalır. Bunu sağlayan Windows çağrısı yüklenemezse çerçeve arka planda opak olur. Yerel bulanıklığı olmayan sistemde ya da Windows'un saydamlık efektleri kapalıyken çerçeve hep opaktır. Eski sürümde **Cam** seçiliyse ayar **Açık**'a geçer. Dil ve yazı tipleri de buradadır; ayarlar bu bilgisayarda kalır.

En küçük desteklenen pencere 760×520'dir. Küçük pencerede içerik dikey kayar; formlar ve kartlar yeniden düzenlenir. Görünüm yalnız Windows 11'de gerçek pencerede doğrulandı (K-161); macOS, Linux ve Windows 10 ölçülmedi.
