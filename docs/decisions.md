# Mimari Kararlar

Panely'nin şekline yön veren kararlar ve — mümkün olduğunda — onları
destekleyen **ölçülmüş kanıt**. "Böyle olması lazım" ile "denedim, böyle
oluyor" arasındaki fark burada kayıt altına alınır.

---

## K-001 — Kontrol düzlemi masaüstü + CLI, web paneli yok

**Karar.** Panely bir web uygulaması değil; sunucuda `panelyd` daemon'ı,
iş istasyonunda Electron GUI ve `panely` CLI çalışır. Bağlantı SSH üzerinden.

**Gerekçe.** Web paneli tüm bir güvenlik sınıfını beraberinde getiriyordu:
çerez, CSRF, SameSite, XSS, oturum jetonu, CORS. Masaüstü istemcide bunların
hiçbiri yok. Kimlik doğrulama SSH anahtarına iner ki bu zaten sunucudaki en
güçlü kimlik katmanıdır.

**Sonuç.** Şartname §9.3'teki "frontend Vercel'de dursun ki sunucu çökünce
panel ayakta kalsın" maddesi gereksizleşti — masaüstü uygulaması zaten
kullanıcının makinesinde.

**Açık varsayım.** Sunucu ölünce uygulama ayakta kalır ama yönetecek bir API
kalmaz. Gerçek felaket *yönetimi* Faz 5'te yedek düğümün de `panelyd`
çalıştırmasını gerektirir. O zamana kadar §9 "gözlem + geri yükleme"
seviyesindedir, "canlı devralma" değil.

---

## K-002 — Üç binary, üç yetki seviyesi

**Karar.** `panelyd` yetkisiz (kullanıcı `panely`), `panely-exec` ayrıcalıklı
(root) ve aralarındaki sözleşme tipli bir protobuf şeması.

**Gerekçe.** Docker soketine erişim pratikte root yetkisidir. "Panel root
çalışmasın" şartını gerçekten karşılamanın tek yolu, ayrıcalıklı yüzeyi
denetlenebilir küçük bir binary'ye hapsetmektir. Coolify/Dokploy dahil
mevcut panellerin hiçbirinde bu ayrım yok.

**Değişmez.** `internal/exec` 2000 satırı geçerse ne eklendiği sorgulanır.
Ayrıcalıklı yüzey büyüdükçe "en az yetki" iddiası anlamını yitirir.

---

## K-003 — SSH erişimi zorlanmış komutla, soket yönlendirmesiyle değil

**Karar.** İstemcinin `authorized_keys` girdisi:

```
command="/usr/local/lib/panely/panely-connect",restrict ssh-ed25519 AAAA...
```

**Reddedilen alternatif.** İlk taslakta `direct-streamlocal@openssh.com` ile
unix soketi yönlendirmesine izin verilmesi düşünülmüştü.

**Neden reddedildi.** OpenSSH'ta unix soketi yönlendirmesini açmak
`port-forwarding` iznini gerektirir; bu da istemciye sunucudaki **her TCP
portuna** tünel açma yetkisi verir — örneğin `localhost:5432`'deki
veritabanına. `restrict` + zorlanmış komut ile bu sınıf tamamen kapanır:
anahtar yalnızca `panely-connect` binary'sini çalıştırabilir, o da sokete
bayt taşımaktan başka bir şey yapmaz.

**Yan fayda.** OpenSSH'ın ince yönlendirme semantiğine hiç bağımlı değiliz.
Faz 7'deki veritabanı tünelleri de SSH yönlendirmesi yerine denetim
günlüğüne yazılan bir RPC üzerinden geçecek.

---

## K-004 — İki ayrı unix grubu: `panely` ve `panely-client`

**Karar.**

| Yol | Sahiplik | Mod | Erişebilen |
|---|---|---|---|
| `/run/panely-exec/` | `root:panely` | 0750 | yalnızca panelyd |
| `/run/panely-exec/exec.sock` | `root:panely` | 0660 | yalnızca panelyd |
| `/run/panely/` | `panely:panely-client` | 0750 | panelyd + istemci |
| `/run/panely/api.sock` | `panely:panely-client` | 0660 | panelyd + istemci |

**Yakalanan kaçak.** Tek grup kullanılsaydı, istemci SSH kullanıcısı
`api.sock`'a erişebilmek için `panely` grubunda olmak zorunda kalırdı — ve
aynı grup `exec.sock`'u da açtığı için istemci **panelyd'yi atlayıp doğrudan
executor'a** bağlanabilirdi. İki grup bu yolu kapatır.

**Bootstrap değişmezi.** `SO_PEERCRED` yalnızca sürecin **birincil** gid'ini
bildirir, ek grup üyeliklerini değil. Bu yüzden istemci kullanıcısı
`useradd -g panely-client` ile oluşturulmalıdır, `-G` ile değil. Yanlış
yapılırsa hata mesajı çıkmaz; her bağlantı sessizce reddedilir.

---

## K-005 — Kontrol veritabanı SQLite, Postgres değil

**Karar.** `modernc.org/sqlite` (saf Go, CGO'suz), WAL modu,
`_txlock=immediate`.

**Gerekçe.** Kontrol düzleminde yüksek eşzamanlı yazma yok. Postgres ayrı bir
servis, ayrı bir yedekleme yolu ve bir tavuk-yumurta problemi getirirdi:
"Panely'nin veritabanını Panely mi yönetsin?" SQLite gömülüdür, yedeği tek
dosyadır ve Faz 5'te Litestream ile R2'ye sürekli replike edilebilir.

**CGO'suz olması şart.** Windows iş istasyonundan `linux/amd64` ve
`linux/arm64` hedeflerine çapraz derleme buna bağlı; `panely bootstrap`'in
"tek komut kurulum" vaadi de öyle.

**Ölçülmüş kanıt.** `_txlock=immediate`'in sürücü tarafından gerçekten
ayrıştırıldığı doğrulandı: `_txlock=zirvana` verildiğinde sürücü
`unknown _txlock "zirvana"` hatası döndürüyor, yani değeri yok saymıyor.
(Bilinmeyen *diğer* parametreler sessizce yok sayılıyor, bu yüzden bu
kontrol anlamlıydı.)

---

## K-006 — Denetim zinciri kanonik JSON değil, uzunluk-önekli ikili kodlama

**Karar.** `audit.ComputeHash`, alanları uzunluk öneki ile SHA-256'ya besler.

**Gerekçe.** JSON kanonikleştirmesi ince tuzaklarla dolu: anahtar sıralaması,
unicode kaçışları, ondalık gösterim, boşluk. Farklı bir kütüphane sürümü aynı
kayıt için farklı bayt üretip zinciri sebepsiz kırabilir.

Uzunluk öneki ayrıca klasik zincir hatasını engeller: önek olmadan
`("ab","c")` ile `("a","bc")` aynı baytlara serileşir ve iki farklı kayıt aynı
hash'i üretir. Bu, bir saldırganın alan sınırlarını kaydırarak eylemin
anlamını değiştirmesine izin verirdi.

**Test.** `TestLengthPrefixPreventsFieldBoundaryCollision`.

---

## K-007 — Executor'ın günlüğü düz dosya, SQLite değil

**Karar.** `/var/lib/panely/exec-audit.log`, satır başına bir JSON kaydı,
0640 `root:panely` (panelyd okur, **yazamaz**).

**Gerekçe.** SQLite'ı executor'a bağlamak ~200 bin satırlık bir SQL motorunu
ayrıcalıklı sürecin içine sokardı. Dosya tabanlı günlük ~200 satır. K-002'nin
değişmezi burada test edildi ve kolaylık için taviz verilmedi.

**Neden ayrı bir günlük?** panelyd'nin ele geçirilmesi tehdit modelinin
merkezinde. Kayıtlar yalnızca panelyd'de tutulsaydı, ele geçirilmiş bir
panelyd kendi yaptığı ayrıcalıklı çağrıları hiç kaydetmeyebilirdi.

**Okuma anında yeniden doğrulama.** `Journal.Read`, açılıştaki doğrulamaya
güvenmez; her çağrıda zinciri seq 1'den yeniden doğrular. Aksi hâlde
executor çalışırken dosyaya eklenen sahte bir satır "gerçek" gibi teslim
edilir ve panelyd'nin çapraz doğrulaması iki doğrulanmamış zinciri
karşılaştırmış olurdu — yani hiçbir şey kanıtlamazdı.
Test: `TestReadRejectsLineForgedWhileOpen`.

---

## K-008 — §1.1'deki seccomp ifadesinin yerine konan gerçek kontroller

**Şartnamede yazan.** "Çekirdek seviyesinde süreçlerin yetkisiz bellek veya
doğrudan donanım alanlarına erişimini engelleyen kısıtlama kuralları."

**Sorun.** seccomp *sistem çağrılarını* filtreler; bellek veya donanım
erişimini değil. Madde olduğu gibi uygulanabilir değil.

**Yerine konan.** İş yükü konteynerlerinde Docker varsayılan seccomp profili
+ `no-new-privileges` + düşürülmüş yetenekler. Daemon'ın kendisinde systemd
sıkılaştırması: `NoNewPrivileges`, `ProtectSystem=strict`,
`CapabilityBoundingSet=`, `SystemCallFilter=@system-service`,
`MemoryDenyWriteExecute`, `PrivateDevices`, `RestrictAddressFamilies`.

Özel bir seccomp katmanı **yazılmayacak**.

---

## K-009 — gRPC unix soketi sertleştirme altında çalışıyor (ölçüldü)

**Endişe.** `RestrictAddressFamilies=AF_UNIX` panelyd'nin `exec.sock`'a
bağlanmasını kırabilir mi? Go'nun çözümleyicisi bazı yollarda `AF_NETLINK`
kullanır.

**Ölçüm.** WSL Ubuntu (systemd çalışır durumda) üzerinde bir gRPC sunucu +
istemci sondası, `panelyd.service`'in kısıtlarıyla çalıştırıldı:
`RestrictAddressFamilies=AF_UNIX`, `NoNewPrivileges`,
`SystemCallArchitectures=native`, `SystemCallFilter=@system-service`,
`SystemCallFilter=~@privileged @resources @obsolete @mount @debug
@cpu-emulation @swap @raw-io`, `MemoryDenyWriteExecute`, `LockPersonality`.

**Sonuç.** Her iki bağlanma yöntemi de başarılı:

| Yöntem | Kısıtsız | Kısıtlı |
|---|---|---|
| `unix://` hedefi, gRPC çözümleyicisi | bağlandı | bağlandı |
| `passthrough:///` + özel dialer | bağlandı | bağlandı |

**Karar.** Endişe gerçekleşmedi, ancak kodda yine de **passthrough + özel
dialer** kullanılacak. Bedeli sıfır ve çözümleyiciyi tamamen devreden
çıkararak bir bilinmeyeni kalıcı olarak siliyor.

---

## K-011 — Uygulanmamış RPC derlemeyi kırar (ölçüldü)

**Karar.** `buf.gen.yaml`'da `require_unimplemented_servers=false` — gRPC
varsayılanının **tersi**. Sunucular `UnimplementedXxxServer` yapısını gömmez.

**Gerekçe.** Varsayılan (`true`) ileriye uyumluluk sağlar: şemaya yeni bir RPC
eklendiğinde mevcut sunucular derlenmeye devam eder ve yeni metot sessizce
`codes.Unimplemented` döner. `exec.proto` bir güvenlik sınırıdır; oraya
ayrıcalıklı bir yetenek eklenip uygulamasının unutulması sessiz bir boşluktur.

**Ölçüm.** Şemaya `TehlikeliYeniYetenek` adında bir RPC eklendi, uygulaması
yazılmadı, `buf generate` çalıştırıldı:

```
cmd/panely-exec/main.go:128:49: cannot use service (variable of type
*exec.Server) as panelyv1.ExecutorServiceServer value: *exec.Server does not
implement panelyv1.ExecutorServiceServer (missing method TehlikeliYeniYetenek)
```

Derleme kırıldı, değişiklik geri alındı.

**Bedeli.** İleriye uyumluluk kaybı. Panely'de üç binary birlikte sürümlenip
`panely bootstrap` ile birlikte kurulduğu için bu bedel yok sayılabilir; sürüm
uyumu ayrıca `version.Protocol` sabitiyle çalışma anında denetlenir.

---

## K-010 — `buf` uzak eklentileri değil, yerel eklentiler

**Karar.** `buf.gen.yaml` yalnızca `local:` eklentiler kullanır.

**Gerekçe.** buf'ın `remote:` eklentileri `.proto` tanımlarını kod üretimi
için buf.build sunucularına yükler. `exec.proto` projenin güvenlik sınırıdır
ve yetki modelinin tamamını tarif eder. Üçüncü taraf bir servise
gönderilmesi için hiçbir gerekçe yok.

---

## K-012 — Yerel istemci kimlik önsözünü kendisi yazar (hata düzeltmesi)

**Karar.** `panely` yerel unix soketine bağlanırken kimlik önsözünü
(`connproto.Identity{Origin: "local"}`) kendisi yazar. SSH yolunda YAZMAZ —
orada önsözü sunucudaki `panely-connect` yazıyor.

**Bulunan hata.** `internal/client` yerel yolda hiç önsöz yazmıyordu, oysa
`api.callerCreds.ServerHandshake` önsözü koşulsuz okuyor. Sunucuda argümansız
`panely status` — yani birincil kullanım — gRPC'nin HTTP/2 önsözünü uzunluk
sanıp ölürdü: `PRI ` dizisi big-endian okunduğunda 1.347.703.584 eder ve
`ErrPreambleTooLarge` döner. Operatörün gördüğü mesaj `broken pipe` idi;
gerçek nedenle hiçbir ilgisi yok.

**Ölçüm.** Önsöz yazımı geçici olarak devre dışı bırakıldı ve testler gerçek
Linux'ta koşturuldu:

```
--- FAIL: TestLocalDialWritesIdentityPreamble    önsöz hiç gelmedi
--- FAIL: TestGRPCWorksOverRealSocketAfterPreamble
    rpc error: code = Unavailable desc = write unix ...: broken pipe
```

Yazım geri konunca ikisi de geçti.

**Önsöz neden dialer'ın İÇİNDE yazılıyor?** gRPC bağlantı kurucusunu bağlantı
başına çağırır: ilk bağlantıda ve kopma sonrası her yeniden bağlanmada
(GOAWAY, geçici hata). `Dial()` içinde bir kez yazmak ilk bağlantıda çalışır,
sonrakilerin hepsinde sessizce bozulurdu. `TestReconnectWritesPreambleAgain`
sunucuyu kasten düşürüp bunu doğruluyor.

**Bu, önsözü uydurulabilir yapmıyor mu?** Hayır. Önsözün bütünlüğü "api.sock'a
yalnızca panely-connect yazabilir" varsayımına dayanmıyor; "`SSH_AUTH_INFO_0`'ı
yalnızca sshd ayarlayabilir" varsayımına dayanıyor. İstemci kullanıcısı olarak
rastgele kod çalıştırabilen biri, `panely-connect`'i düzmece bir ortamla
çağırarak istediği kimliği zaten yazdırabilirdi — yerel yol yeni bir saldırı
yüzeyi açmıyor. Bu yüzden `Origin` sabit tutuldu ve geçersiz kılacak bir
bayrak konmadı: kimlik uydurmak bir sömürü adımı olarak kalmalı, hazır bir kod
yolu haline gelmemeli.

**Asimetri korunmalı.** SSH yolunda istemci de önsöz yazsaydı panelyd iki
önsöz görürdü: ilkini okur, ardından HTTP/2 beklediği yerde dört baytlık bir
uzunluk artı JSON bulurdu. `TestSSHTransportWritesNoPreamble` sahte bir `ssh`
alt süreciyle boruya yazılan ilk baytları yakalayıp HTTP/2 önsözü olduğunu
doğruluyor.

---

## K-013 — Zincir doğrulaması üç durumlu, iki bool değil

**Karar.** `VerifyAuditChainResponse`'taki `valid` ve `executor_chain_valid`
bool alanları kaldırıldı (1 ve 5 `reserved`), yerlerine `ChainStatus` enum'u
geldi: `VALID`, `INVALID`, `UNREACHABLE`. `version.Protocol` 1 → 2.

**Gerekçe.** "Doğrulanamadı" ile "geçersiz" AYRI durumlardır ve operatörün
tepkisi tamamen farklıdır:

- `UNREACHABLE` bir işletim sorunudur (executor kapalı, veritabanı okunamıyor)
  ve zincir hakkında hiçbir şey söylemez.
- `INVALID` kurcalama şüphesidir ve araştırılmalıdır.

Eski kod erişilemeyen executor'ı `executor_chain_valid = false` diye
raporluyordu. Cron'a konulan bir `panely audit verify`, executor'ın kapalı
olduğu her an sahte bir güvenlik alarmı üretirdi — ve tekrarlayan sahte
alarmların sonu, gerçek olanın da yok sayılmasıdır.

Daemon tarafında ayrım `errors.Is(err, audit.ErrChainBroken)` ile yapılıyor:
zincir bütünlüğü hatası `INVALID`, veritabanı G/Ç hatası `UNREACHABLE`.

**Çıkış kodlarına yansıması.** `panely audit verify`:

| Durum | Kod |
|---|---|
| iki zincir de `VALID` | 0 |
| herhangi biri `INVALID` | 3 |
| kurcalama yok ama biri doğrulanamadı | 1 |

Kurcalama, erişilememeyi bastırır: gerçek bulgu öncelikli.

**Alan silmek neden protokol sürümünü artırdı?** `version.Protocol` kuralı
"alan eklemek artırmaz, silmek veya anlamını değiştirmek artırır" diyor. Henüz
dağıtılmış bir sunucu olmasa da kuralın kendisine uyulmasının nedeni budur:
istisna tanınan bir kural, kural değildir.

---

## K-014 — CLI uçtan uca gerçek daemon'a karşı doğrulanıyor

**Karar.** `scripts/e2e-cli.sh`, gerçek `panelyd`'yi WSL'de başlatıp gerçek
`panely` ile konuşur. Root gerektirmez.

**Gerekçe.** Birim testleri istemciyi sahte bir sunucuya karşı sınıyor. Sahte
sunucu, gerçeğinin yaptığı iki şeyi yapmıyor: `SO_PEERCRED` ile çağıranı
doğrulamak ve kimlik önsözünü okumak. İkisi de yalnızca Linux'ta çalışır ve
K-012'deki hata tam olarak bu boşlukta yaşıyordu.

Betik istemci grubu olarak kullanıcının kendi birincil grubunu kullanıyor;
üretimde bu `panely-client` olur. Ayrıcalık izolasyonunun root gerektiren
doğrulaması ayrı kalıyor (`scripts/e2e-executor.sh`).

**Doğrulanan halkalar.** unix soketi → SO_PEERCRED → kimlik önsözü → gRPC →
SQLite denetim zinciri → CLI çıktısı ve çıkış kodu. Ayrıca sidecar'ın stdio
JSON-RPC yolu gerçek sunucudan yanıt alıyor.

---

## K-015 — CI güvenlik kontrolleri, kendileri sınanmadan sayılmaz

**Karar.** Ayrıcalıklı yüzey denetimleri `scripts/check-exec-surface.sh`'a
taşındı ve o betiğin KENDİSİ `scripts/check-exec-surface-test.sh` ile
sınanıyor. CI önce testi, sonra kontrolü çalıştırır.

**Neden.** İlk sürümde kontroller CI YAML'ının içine gömülüydü ve biri
sessizce yanlış çalışıyordu: yorum satırlarını da tarıyordu. `exec.proto`
gelecekteki alan şekillerini yorum içinde örnekliyor —

```
//     repeated string command = 4;  // argv — konteyner İÇİNDE, kabuk yok
```

— ve tarama bunu gerçek bir alan sanıp temiz ağaçta hata veriyordu. Yanlış
alarm veren bir kontrol kapatılmaya mahkûmdur; kapatıldığında da geriye
yeşil bir rozet ve hiçbir koruma kalmaz.

Ters yön daha sinsi: hiçbir zaman ATEŞLENMEYEN bir kontrol de aynı yeşil
rozeti verir ve kimse fark etmez. Bu yüzden test betiği kasten bozulmuş
şemalar üretiyor ve kontrolün onları yakaladığını doğruluyor:

```
✓ gerçek exec.proto temiz
✓ yorumdaki örnekler yanlış alarm üretmiyor
✓ privileged alanı yakalandı
✓ cap_add alanı yakalandı
✓ serbest argv yakalandı
✓ serbest kabuk alanı yakalandı
✓ satır sınırı uygulanıyor
```

**Kontrol ettiği değişmezler.** Ayrıcalıklı kodun 2000 satırı geçmemesi
(K-002); `privileged`, `cap_add`, `host_network` gibi seçeneklerin şemada
TEMSİL EDİLEMEMESİ; serbest argv/kabuk alanı bulunmaması. Temsil edilemeyen
bir seçenek, doğrulanan bir seçenekten güçlüdür — kazara kabul edilemez.

---

## K-016 — Üretilen kod depoda tutulmuyor, CI her işte üretiyor

**Karar.** `*.pb.go` `.gitignore`'da. CI'daki her iş, ortak bir bileşik
eylemle (`.github/actions/setup`) önce `buf generate` çalıştırır ve
üretimin gerçekten dosya yazdığını doğrular.

**Gerekçe.** Üretilen kodu depoda tutmak, şema ile kodun sessizce ayrışması
demektir: biri `.proto`'yu değiştirip `buf generate` çalıştırmayı unutursa
derleme geçer ve fark edilmez. Üretmeden derlenemeyen bir ağaçta bu sınıf
hata imkânsız.

Bedeli: her CI işine bir üretim adımı. Bu bedel, eklentilerin YEREL
kurulmasıyla birlikte ödeniyor (K-010) ve üretim boş çıkarsa adım hemen
hata veriyor — yoksa sonraki adımlar anlaşılmaz derleme hatalarıyla patlardı.

**Yan bulgu.** `internal/exec/dockerprobe.go` linux'a etiketlenirken
`DefaultDockerSocket` sabiti de içeride kalmıştı ve Windows derlemesi
kırıldı. Ayrım kuralı `internal/exec/docker.go`'ya yazıldı: platforma özgü
olan DAVRANIŞTIR, yapılandırma değil.

---

## K-017 — Profiller anahtarlıkta değil düz JSON'da

**Karar.** Masaüstü uygulaması sunucu profillerini `app.getPath('userData')`
altında düz JSON olarak saklar. Plandaki "OS anahtarlığı" maddesi düşürüldü.

**Gerekçe.** Bu tasarımda bir profil `panely-client@1.2.3.4` gibi bir hedef
dizesinden ibaret ve İÇİNDE SIR YOK. Kimlik doğrulamayı `ssh` yapıyor;
anahtar ssh-agent'ta ya da `~/.ssh` altında duruyor ve uygulama onu hiç
görmüyor. Anahtarlık, sıfır kazanç karşılığında bir arıza kipi eklerdi:
anahtarlık sıfırlandığında çözülemeyen bir bloba dönüşen profiller.

---

## K-018 — `bootstrap` tek tar akışı gönderir, betiği uzakta çalıştırır

**Karar.** Kurulum için gereken her şey (üç binary, systemd birimleri,
tmpfiles, istemci açık anahtarı, kurulum betiği) bellekte bir tar'a
konur ve TEK bir SSH bağlantısında gönderilir.

**Gerekçe.** Dosya başına `scp` hem yavaş hem de yarım kalmaya açık:
üçüncü dosyada kopan bir bağlantı, yarı kurulmuş bir sunucu bırakır.
Betik paketin içinde olduğu için uzak kabuk komutu dört satırda kalıyor
ve betik değiştiğinde güncellenmesi gerekmiyor.

**Mimari önce sorulur.** `uname -m` ile sunucunun mimarisi öğrenilip
eşleşen binary gönderiliyor. Yanlış mimari "exec format error" ile ölür
ve neden günlükte kolayca gözden kaçar; sormak bu sınıfı tamamen siler.

**Özel anahtar kontrolü.** `--client-key`'e kazara özel anahtar verilmesi
felaket olurdu: sunucuya yüklenir ve `authorized_keys`'e yazılırdı.
`validatePublicKey` bunu yakalıyor ve `TestRejectsPrivateKey` sınıyor.

---

## K-019 — İstemci kullanıcısının kabuğu `nologin` OLAMAZ

**Bulgu.** İlk tasarımda `panely-client` kullanıcısına — daemon kullanıcısı
gibi — `nologin` verilecekti. Bu, taşımayı tamamen kırardı.

sshd zorlanmış komutu (`command="..."`) kullanıcının GİRİŞ KABUĞU üzerinden
çalıştırır: `$SHELL -c "<komut>"`. `nologin` ise ne verilirse verilsin
reddeder. Sonuç: her bağlantı, sebebi belirsiz biçimde kapanırdı.

**Karar.** İstemci kabuğu `/bin/sh`. Hesabı kısıtlayan şey kabuk değil,
`authorized_keys`'teki `command=...,restrict` ikilisi: istemci ne isterse
istesin yalnızca `panely-connect` çalışır, pty/port yönlendirme/ajan
yönlendirme kapalıdır.

`TestInstallScriptDoesNotUseNologinForClient` bu tuzağı bekliyor.

---

## K-020 — Kurulum kendi değişmezlerini kurulum sonunda ÖLÇER

**Karar.** `install.sh` bitmeden önce beş kontrol yapar ve biri bile
başarısızsa kurulumu başarısız sayar:

1. panelyd `panely` kullanıcısı olarak mı çalışıyor (root DEĞİL)
2. `panely` kullanıcısı Docker'a erişebiliyor mu (ERİŞEMEMELİ)
3. `api.sock` = 660 panely:panely-client
4. `panely-client` `exec.sock`'a erişebiliyor mu (ERİŞEMEMELİ)
5. `authorized_keys` zorlanmış komut içeriyor mu

Ayrıca kullanıcılar oluşturulduktan hemen sonra iki değişmez doğrulanır:
`panely-client`'ın BİRİNCİL grubu `panely-client` mi, ve `panely`
grubunda DEĞİL mi.

**Gerekçe.** "Kurulum başarılı" mesajı, kurulan şeyin iddia edilen
özellikleri taşıdığı ölçülmeden verilemez. Bu kontroller olmadan yanlış
bir `useradd -G` sessizce geçer ve sorun ancak ilk bağlantı denemesinde,
hiçbir açıklama olmadan görünür.

---

## K-021 — Ayrıcalık izolasyonu ÖLÇÜLDÜ: SO_PEERCRED gerçekten reddediyor

**Durum: doğrulandı** (2026-08-03, WSL Ubuntu, gerçek Linux çekirdeği).

Ürünün merkezî iddiası buydu ve şimdiye kadar yalnızca birim testleriyle
destekleniyordu. Kök E2E testi artık koştu: **7 doğrulamanın 7'si geçti.**

**Kritik olan doğrulama.** Soket dizini `0755`, soket `0666` yapıldıktan
sonra — yani dosya izinleri savunma olmaktan çıktıktan sonra — yetkisiz
kullanıcı hâlâ reddediliyor:

| Kullanıcı | İzinler | `connect()` | Yanıt |
|---|---|---|---|
| yetkisiz | 0666 | **başarılı** | `ConnectionResetError` |
| izinli | 0666 | başarılı | **15 bayt** (gRPC SETTINGS) |

İki kullanıcı arasındaki TEK fark uid/gid. İzinler birebir aynı. Farklı
sonuç, ayrımın gerçekten çekirdekten gelen kimliğe dayandığını kanıtlıyor.

**Testin naif hâli boş yere geçiyordu.** Önceki sürüm "bağlanamadıysa
geçti" diyordu. Ama `connect()` işletim sistemi izinleri yüzünden
başarısız olsaydı SO_PEERCRED hiç devreye girmemiş olurdu — test,
kanıtladığını sandığı şeyi kanıtlamazdı. Şimdi `connect()`'in BAŞARILI
olması zorunlu; engellendiyse test "geçersiz" sayılıyor.

**Testin kendisi de sınanıyor.** `PANELY_E2E_ALLOW_INTRUDER=1` ile
executor davetsiz kullanıcıyı kabul edecek şekilde başlatılıyor ve
doğrulamanın gerçekten KALDIĞI görülüyor:

```
[KALDI]  İZİNLER GEVŞEKKEN YETKİSİZ ÇAĞIRAN KABUL EDİLDİ — SO_PEERCRED çalışmıyor
[KALDI]  izinli kullanıcı da reddedildi — executor herkesi reddediyor olabilir
==> Sonuç: 5 geçti, 2 kaldı
```

CI her iki geçişi de koşuyor: önce testin bozuk politikayı yakaladığı,
sonra gerçek doğrulama.

---

## K-022 — WSL'de root için `sudo` gerekmiyor: `wsl.exe -u root`

**Bulgu.** Kök E2E testi "sunucu gelene kadar bekliyor" sanılıyordu,
çünkü WSL'de parolasız `sudo` yok. Bu yanlış bir çıkarımdı:
`wsl.exe -d Ubuntu -u root` doğrudan root veriyor ve `sudo`'ya hiç
uğramıyor. PID 1 de systemd.

Yani test ilk günden çalıştırılabilirmiş. Engel teknik değil, varsayımdı.

**Ders.** "X yok" ile "X'e giden tek yol kapalı" aynı şey değil. Bir
doğrulama engellenmiş görünüyorsa, engelin kendisi de ölçülmeli.

**Testler `/mnt/c` üzerinde DEĞİL `/tmp` altında koşuyor:** `/mnt/c`
Windows dosya semantiği taşır ve doğrulanan şey tam olarak unix
izinleri.

---

## K-023 — CI'ın ilk koşusu gerçek bir güvenlik açığı buldu: grpc 1.70 → 1.82.1

**Bağlam.** Boru hattı yazılmıştı ama hiç çalışmamıştı: uzak depo yoktu.
İlk gerçek koşuda `govulncheck` iki açığı çağrı iziyle raporladı.

```
GO-2026-4762  Authorization bypass in gRPC-Go via missing leading slash in :path
              Found in: google.golang.org/grpc@v1.70.0   Fixed in: v1.79.3
              internal/grpcserve/serve.go:35: grpcserve.Run calls grpc.Server.Serve

GO-2026-6061  xDS RBAC + HTTP/2 transport server
              Found in: google.golang.org/grpc@v1.70.0   Fixed in: v1.82.1
```

`GO-2026-4762` bu projede sıradan bir bağımlılık uyarısı değil.
Panely'nin tüm modeli executor'ın YALNIZCA beyaz listedeki RPC'leri kabul
etmesine dayanıyor; `:path` üzerinden yetkilendirme atlatma o beyaz
listenin altını oyan sınıf. Şema-beyaz-liste tasarımı, altındaki gRPC
yönlendirmesi doğru çalıştığı sürece anlamlı.

**Karar.** grpc v1.82.1'e yükseltildi (ikisini birden kapatan alt sınır).

**Doğrulama.** `govulncheck ./...` → "No vulnerabilities found", çıkış 0.
12 paketin tamamı `-race` ile geçiyor. Bu ikincisi önemsiz değil:
1.70 → 1.82 büyük bir sıçrama ve `peercred`'in dayandığı
`credentials.TransportCredentials` el sıkışma yolu tam orada yaşıyor.

**Ders.** Hiç çalıştırılmamış bir CI, yeşil rozet bile üretmez — hiçbir
şey üretmez. Boru hattının değeri yazıldığı an değil, ilk koştuğu an
başlıyor.

---

## K-024 — `ssh` argüman enjeksiyonu: `-` ile başlayan hedef reddediliyor

**Bulgu.** golangci-lint v2 yükseltmesi G204 bayrağı kaldırdı. İnceleme
gerçek bir açığa çıktı.

`ssh` kabuk üzerinden çağrılmıyor; argümanlar exec'e dizi olarak
veriliyor. Bu kabuk enjeksiyonunu TAMAMEN kapatır — ve tam da bu yüzden
insanı rahatlatıp ikinci sınıfı gözden kaçırtıyor: `-` ile başlayan bir
konumsal argümanı `ssh` SEÇENEK olarak okur, `-oProxyCommand=<komut>`
iş istasyonunda keyfî yerel komut çalıştırır.

`ParseTarget` ilk `@`'te böldüğü için kullanıcı adı saldırganın
denetimindeydi. Kırmızı test bunu doğrudan yazdırdı:

```
seçenek benzeri hedef kabul edildi: -oProxyCommand=touch /tmp/pwned@sunucu
(ssh'a geçecek argüman: "-oProxyCommand=touch /tmp/pwned@sunucu")
```

**"Kullanıcı kendi ayağına sıkar" savunması geçerli değil.** Hedef dizesi
yalnızca komut satırından gelmiyor: sidecar hedefleri GUI profillerinden
alıyor. Kaynağı operatörün kendi yazdığı komut olmayan bir yol var.

**Karar.** İki katmanda reddediliyor: `ParseTarget` (erken, anlaşılır
hata) ve `dialSSH` (çözümlemeyi atlayan, doğrudan kurulan `Target` için).
Bootstrap'ta hedef tek parça argüman olduğu için kontrol de tek satır.

**Neden `--` ile ayırmak değil?** `--` desteği OpenSSH sürümüne göre
değişir. Taşınabilir ve kesin olan, girdiyi kaynağında reddetmek. Meşru
hiçbir kullanıcı veya sunucu adı `-` ile başlamaz.

**Ölçüm düzeneğinin kendisi de sınandı.** Sahte `ssh` artık aldığı argv'yi
kaydediyor. Negatif test "argv dosyası yok ⇒ exec edilmedi" diyor; bu
BOŞ YERE geçebilirdi, çünkü alt süreç dosyayı eşzamansız yazıyor ve
"henüz yazmadı" da dosyasız görünür. Pozitif kontrol AYNI bekleme
süresiyle dosyayı görüyor — yani yokluğu artık bir şey ifade ediyor.
(Aynı hata sınıfı K-021'de yakalanmıştı.)

---

## K-025 — Linter sabitlenirken sürüm yetmez, derleme araç zinciri de sabitlenmeli

**Bulgu.** `.golangci.yml` v1.62.2 ile yerelde doğrulanmıştı. CI ilk
koştuğunda aynı sürüm, aynı yapılandırma, farklı sonuç:

```
can't load config: the Go language version (go1.23) used to build
golangci-lint is lower than the targeted Go version (1.25.0)
```

golangci-lint KENDİSİNİN derlendiği Go sürümünü `go.mod`'un hedefiyle
karşılaştırıyor. Yereldeki kurulum `go install` ile, yani yerel araç
zinciriyle (go1.26.5) derlenmişti ve geçiyordu. CI ise yayınlanmış
binary'yi indiriyor — o go1.23 ile derlenmiş.

**Ders.** Bir aracın *sürümü* ile *nasıl elde edildiği* ayrı iki
değişken. "Yerelde çalışıyor" burada bilgi taşımıyordu.

**Karar.** golangci-lint v2.12.2 + action v9. Üçü tek küme olarak hareket
ediyor: action v6 yalnızca v1'i, v7+ yalnızca v2'yi destekliyor ve
`.golangci.yml` şeması da sürüme bağlı.

**Doğrulama varsayımla değil ölçümle:** CI'ın indireceği linux-amd64
artefaktı indirilip `--version` çalıştırıldı → `built with go1.26.2`.

**Yükseltmenin bulduğu 5 gerçek sorun** (v1.62 hiçbirini görmüyordu):
argüman enjeksiyonu (K-024), sarmalanmış hatada `==` karşılaştırması, ve
`panely-connect`'te zaman aşımsız `Dial` — ayrıcalıklı vekil yolunda
askıda kalan bir bağlantı SSH oturumunu süresiz açık tutuyordu.

**Bilerek ertelendi.** v2 göçü, v1'de ÖRTÜK olan varsayılan hariç
tutmaları (`legacy`, `common-false-positives`) açık hâle getirdi. Bunlar
bir kısım gosec bulgusunu susturuyor ve güvenlik sınırı olan bir projede
ayrıca gözden geçirilmeli. Göçle sıkılaştırmayı aynı değişikliğe koymak,
CI kızardığında sebebi ayırt edilemez kılardı.

---

## K-026 — Gerçek sunucuda ilk koşu dört hata buldu

`panely bootstrap` haftalarca yazılı ve testli durdu, ama hiç gerçek
sunucuda çalıştırılmadı. İlk koşuda **dört ayrı hata** çıktı; hiçbiri
birim testleri, WSL veya CI ile yakalanamazdı.

| # | Belirti | Kök neden |
|---|---|---|
| 1 | `226/NAMESPACE`, birim hiç başlamıyor | `BindReadOnlyPaths=/run/docker.sock` — taze sunucuda Docker yok, `-` öneki eksikti |
| 2 | `2/INVALIDARGUMENT`, sonsuz yeniden başlatma | Birim `--config /etc/panely/panelyd.toml` geçiyordu; ne bayrak ne dosya vardı |
| 3 | `31/SYS` (SIGSYS), çekirdek öldürüyor | `~@privileged` chown ailesini kapatıyordu; daemon api.sock'un grubunu ayarlayamıyordu |
| 4 | `error reading server preface: EOF` | ssh alt süreci gRPC'nin deneme bağlamına bağlıydı ve el sıkışmadan sonra öldürülüyordu |

**Neden hiçbiri yakalanamamıştı.** Birim testleri binary'leri sınıyordu;
birim DOSYALARINI kimse sınamıyordu (1, 2). Seccomp ve systemd ad alanı
yalıtımı yalnızca gerçek çekirdekte kurulur (1, 3). SSH taşıması ilk kez
gerçekten kullanıldı; testler `dialSSH`'ı iptal edilmeyen bağlamla
çağırıyordu (4).

**Kabul ölçütü servisin ayakta olması DEĞİL.** 3. hatadan sonra bootstrap
"Kurulum tamamlandı" dedi ve kurulum sonrası altı kontrolün hepsi geçti —
ama istemci hâlâ bağlanamıyordu (4. hata). "Servis active" ile "istemci
konuşabiliyor" farklı iddialar; doğrulama ikincisini ölçmeli.

**Sonuç (<hetzner>, Ubuntu 24.04, cx23/nbg1):**

```
panely status panely-client@<ip>        → tam çıktı, çıkış 0
panely audit verify panely-client@<ip>  → daemon GEÇERLİ (2 kayıt),
                                          executor GEÇERLİ (0 kayıt)
panely bootstrap root@<ip>  (2. kez)    → idempotan, servis kesintisiz
```

CAX11 (ARM) seçilmişti ama Hetzner'da üç EU lokasyonunda da kapasite
yoktu; cx23 aynı özellikleri (2 vCPU / 4 GB / 40 GB) daha ucuza veriyor
(8,05 vs 8,67 EUR/ay). Tek fark x86; ARM kapasitesi dönünce geçilebilir.

---

## K-027 — systemd birim dosyaları artık test ediliyor

1. ve 2. hatalar aynı boşluktan geldi: **binary sınanıyordu, birim
dosyası sınanmıyordu.** İkisi de çevrimdışı doğrulanabilir gerçekler.

`internal/bootstrap/units_test.go`:

- `TestUnitsDoNotHardRequireForeignPaths` — Panely'nin oluşturmadığı bir
  yola zorunlu bind kurulmuş mu (kural: `-` öneki şart).
- `TestDockerSocketBindIsOptional` — somut gerilemenin nöbetçisi.
- `TestUnitExecStartFlagsExist` — `ExecStart`'taki her `--bayrak`
  binary'de gerçekten tanımlı mı.

Üçü de düzeltme geri alınarak sınandı; hepsi hatayı yakalıyor. Her biri
"hiç bulgu yoksa test bir şey ölçmüyor" koruması taşıyor, çünkü dosya
taşınırsa sessizce geçmeleri mümkündü.

**Seccomp için karşılık gelen test YOK ve yazılmayacak.** `@privileged`
çıkarmasının chown'u kapattığı yalnızca gerçek çekirdek + gerçek systemd
ile görülebilir. Zayıf bir vekil test, olmayandan kötü olurdu.

---

## K-028 — Alt sürecin ömrü bağlantıya bağlanır, denemeye değil

`dialSSH`, ssh'ı `exec.CommandContext(ctx, ...)` ile başlatıyordu.
Buradaki ctx gRPC'nin **bağlantı denemesi** bağlamı; gRPC onu el sıkışma
biter bitmez iptal eder ve `CommandContext` iptalde süreci **öldürür**.
Yani ssh, bağlantı kurulur kurulmaz ölüyordu.

Belirti yanıltıcıydı: `error reading server preface: EOF` sunucuyu
suçluyor. Teşhisi ayıran ölçüm şuydu — aynı sunucuda `panely-client`
kullanıcısı YEREL sokete bağlanınca tam çıktı alıyordu. Daemon
sağlamdı, kopan taşımaydı.

Yerel yol neden etkilenmiyordu: unix soketine bağlandıktan sonra bağlamın
iptali bağlantıyı etkilemez. Bu asimetri hatayı SSH'a özel kıldı ve
gerçek sunucuya kadar gizledi.

**Karar.** `exec.Command` kullanılıyor; süreç `Close()` içinde toplanıyor,
süre sınırı dolarsa öldürülüyor. İki test bunu iki yönden kilitliyor:

- `TestSSHProcessSurvivesDialContextCancel` — iptalden sonra taşıma yaşar
- `TestSSHProcessDiesWhenConnectionCloses` — ama bağlantı kapanınca ölür

İkincisi olmadan birincisi "süreci hiç öldürme" diyerek de geçerdi ve her
bağlantı arkada asılı bir ssh bırakırdı.

---

## K-029 — Faz 1'in ilk dilimi: şema, sürücü değil

Faz 1'in sekiz maddesi tek pushta yapılsaydı CI kızardığında sebebi ayırt
etmek imkânsız olurdu. İlk dilim **yalnızca sözleşmedir**: konteyner yaşam
döngüsü RPC'leri, doğrulayıcılar, kaçış testleri ve doğrulayıp
`Unimplemented` dönen handler'lar. Docker'a dokunan tek satır yok.

Gerekçe sıralamada: şema güvenlik sınırının kendisi. Önce sabitlenirse
sürücü onu kazara genişletemez. Ters sırada yazılsaydı sürücünün ihtiyaç
duyduğu her alan şemaya "geçici olarak" eklenir ve beyaz liste erirdi.

### Şemadaki üç karar

**1. `container_id` kabul edilmez.** Serbest konteyner tutamağı, hostta
çalışan HERHANGİ bir konteynere root seviyesinde işaretçidir. Adresleme
`(app_id, release_id[, replica])` üçlüsüyle; executor bunu kendi
`panely.app_id=` etiketine çevirip yalnızca kendi konteynerlerine dokunur.

Bunun doğurduğu yükümlülük: **etiketle adreslenen her konteyner sayılabilir
ve silinebilir olmalı.** Aksi hâlde dağıtım ortasında çöken panelyd, bir
daha adresleyemeyeceği öksüz konteyner bırakırdı. Bu yüzden
`ContainerRemove` varsayılan olarak SÜRÜM düzeyindedir (replika daraltma),
ve `ContainerList` yalnızca `app_id` alır — hatta boş `app_id` ile
Panely'nin yönettiği tüm konteynerleri döner. Uygulama kaydı tamamen
kaybolsa bile temizlik yolu kapanmıyor.

**2. `image` alanı yok, etiket KURULUR.** `panely/<app_id>:<commit_sha>`.
Serbest imaj alanı, beyaz listenin tamamını anlamsız kılan tek alandı.
`commit_sha` yalnızca hex; `:` veya `/` girseydi etiket başka bir imaja
kayabilirdi.

⚠ `release_id ↔ commit_sha` bağı bir **daemon** değişmezidir. Executor'ın
veritabanı yok; R sürümünün X commit'ine karşılık geldiğini doğrulayamaz.
Ele geçirilmiş panelyd konteyneri `release=R` etiketleyip başka bir imaj
çalıştırabilir ve geri almayı sessizce bozar. Executor ikisini de günlüğe
yazıyor; sapma sonradan yakalanabilir. Bu, proto yorumunda açıkça yazılı —
okuyanın executor'ın zorladığını sanmaması için.

**3. Host yolu hiç temsil edilmez.** Yalnızca hacim adı. `mount_path`
konteyner içi ve `path.Clean(p) == p` şartına tabi: bu tek kontrol `..`,
`//`, `/a/./b` ve sondaki `/` durumlarını birlikte eler. Elenmeselerdi aynı
yeri gösteren iki farklı yazım, çakışma kontrolünü atlatırdı.

### Yüzey denetçisinde iki gerçek boşluk kapandı

Yasak alan deseni `[A-Za-z0-9_.]+` ile tip eşleştiriyordu ve **iki şekli
kaçırıyordu**:

| Alan tanımı | Eski desen | Yeni desen |
|---|---|---|
| `bool privileged = 1;` | YAKALAR | YAKALAR |
| `map<string,string> sysctls = 2;` | **KAÇIRIR** | YAKALAR |
| `optional bool privileged = 3;` | **KAÇIRIR** | YAKALAR |

İkisi de teorik değildi: bu dilim şemaya `map<string,string> env` ve
`optional uint32 replica` soktu, yani her iki şekil de artık gerçekten
kullanılıyor. Boşluk grep ile doğrudan ölçüldü (yukarıdaki tablo o ölçümün
çıktısı), sonra kapatıldı.

Yasak liste artık `--list-forbidden` ile dışa veriliyor ve test betiği her
öğe için ayrı kanıt üretiyor. **Kanıtsız desen eklemek yapısal olarak
imkânsız.** 17 desen, 17 kanıt, artı dört şekil kanıtı.

### Testlerin ateşlediği ölçüldü

Üç mutasyon uygulandı, üçü de yakalandı:

| Mutasyon | Sonuç |
|---|---|
| `path.Clean` kontrolü kaldırıldı | `/var/./lib` ve `/var/lib/app/..` kabul edildi → FAIL |
| Çakışma kontrolü kaldırıldı | iç içe bağlamalar kabul edildi → FAIL |
| `ContainerCreate` doğrulamayı atladı | kötü istek `Unimplemented` aldı → FAIL |

Üçüncüsü en önemlisi: diğer testlerin hepsi doğrulayıcıları DOĞRUDAN
çağırıyor, yani handler onları hiç çağırmasa da geçerlerdi.
`TestHandlersValidateBeforeAnythingElse` tam olarak o boşluğu kapatıyor —
kötü istek `InvalidArgument`, iyi istek `Unimplemented` almalı.

### Sürücü dilimine devredilen yükümlülükler

Doğrulayıcının sağlayamayacağı, çalışma anında verilen kararlar
`internal/exec/container.go` başında yazılı:

1. **İmaj asla çekilmez.** `panely/<app>:<sha>` kayıtsız bir addır; Docker
   çözemezse `docker.io/panely/<app>` olarak yorumlar. Engine API'nin
   `POST /containers/create` ucu kendiliğinden çekmiyor (404 dönüyor) —
   sürücü buna yaslanmalı, hiçbir yola pull koymamalı.
2. Ağ adı `panely-<app_id>` olarak kurulur, istekten alınmaz.
3. Hacimler `nodev,nosuid` ile bağlanmalı.
4. Etiket eşleşmesi tam olmalı.

`ImageBuild` kasten bu dilimde YOK: derleme bağlamını kimin çektiği
kararlaştırılmadı. panelyd'nin birimi `RestrictAddressFamilies=AF_UNIX`
taşıdığı için git çekemez; executor çekerse git URL'i root koduna ulaşır ve
`ext::sh -c` / `--upload-pack=` K-024'le aynı sınıftır.

Ayrıcalıklı kod: **1242 / 2000 satır.**

---

## K-030 — `buf generate` geçmesi `buf lint` hakkında hiçbir şey söylemiyor

K-029 push edildiğinde CI kırmızı döndü, yerelde her şey temizken:

```
proto/panely/v1/exec.proto:86:59: RPC response type "ContainerLogChunk"
should be named "ContainerLogsResponse" or
"ExecutorServiceContainerLogsResponse".
```

Yerelde `buf generate` koşturulmuştu, `buf lint` koşturulmamıştı. İkisi
farklı iş yapıyor: biri Go kodu üretiyor, diğeri API/stil kurallarını
zorluyor (`RPC_RESPONSE_STANDARD_NAME`). Generate'in geçmesi lint hakkında
bilgi taşımıyor.

Boşluk sekiz commit boyunca görünmedi çünkü Faz 0'dan sonra `exec.proto`'ya
yeni RPC eklenmemişti. İlk yeni RPC kümesi onu anında ortaya çıkardı.

**Bu, K-025'in aynısı.** Orada da "yerelde çalışıyor" bilgi taşımıyordu,
çünkü yerelde koşturulan şey CI'ın koşturduğu şey değildi. Kural:

> Yerel doğrulama listesi CI iş akışından TÜRETİLİR, hafızadan değil.

`.github/workflows/ci.yml`'deki "Biçim ve statik analiz" işi ne koşuyorsa
yerelde de o koşulmalı. Liste `CONTRIBUTING.md` ve PR şablonuna eklendi;
`buf lint` ve `buf format --diff --exit-code` artık açıkça yazılı.

Adlandırma değişikliği davranışı etkilemiyor — `ContainerLogChunk` →
`ContainerLogsResponse`, tek kullanıcısı `internal/exec/container.go`'daki
akış imzası.

---

## K-031 — `restrict`, ortam değişkeni geçirmeyi KAPATMAZ

`internal/sshenv` paketinin doküman yorumu şunu iddia ediyordu:

> `restrict` seçeneği user-rc, X11 ve ortam geçirmeyi
> (`PermitUserEnvironment`) kapatır

İkinci yarısı yanlış. sshd(8), restrict'i şöyle tanımlıyor:

> Enable all restrictions, i.e. disable port, agent and X11 forwarding, as
> well as disabling PTY allocation and execution of ~/.ssh/rc.

Ortam işleme bu listede yok. `environment="AD=deger"` seçeneğini kapatan
şey ayrı bir sshd_config yönergesidir: `PermitUserEnvironment`.

**Neden önemli?** panely-connect, denetim kaydının aktör kimliğini
`SSH_AUTH_INFO_0`'dan okuyor. sshd(8) `environment=` için "override other
default environment values" diyor — yani o seçenek açık olsaydı,
authorized_keys'e yazılan bir satır sshd'nin KENDİ yazdığı parmak izini
ezebilirdi. Denetim izi "kim yaptı" sorusuna yalan söylerdi.

Gerçek koruma iki yerden geliyordu ve ikisi de sshd VARSAYILANIYDI:

| Yol | Kapatan | Panely bunu pinliyor muydu? |
|---|---|---|
| `authorized_keys`'te `environment=` | `PermitUserEnvironment no` | Hayır — varsayılana güveniliyordu |
| İstemcinin `SendEnv`'i | `AcceptEnv` (varsayılan: hiçbiri) | Hayır — varsayılana güveniliyordu |

Yani model doğruydu ama **yanlış mekanizmaya atfediliyordu** ve hiçbir
yerde zorlanmıyordu. Bir dağıtımın genel yapılandırması
`PermitUserEnvironment yes` deseydi, `restrict` bunu geri almazdı.

**Düzeltme.** `PermitUserEnvironment no` bootstrap'ın sshd drop-in'ine
açıkça yazıldı. `AcceptEnv` BİLEREK yazılmadı: varsayılanı zaten
"hiçbirini kabul etme" ve yönerge eklemeli çalıştığı için boş bir değerle
sıfırlanamaz — yazılacak her isim yüzeyi yalnızca genişletirdi.

**Düzeltme sırasında ikinci bir hata yakalandı.** `PermitUserEnvironment`
ilk denemede `Match User panely-client` bloğunun İÇİNE konmuştu. O anahtar
kelime sshd_config(5)'in Match içinde izin verdiği listede DEĞİL; sshd
yapılandırmanın tamamını reddeder. install.sh yeniden yüklemeden önce
`sshd -t` çalıştırdığı için sunucu kilitlenmezdi — ama bootstrap taze bir
sunucuda ölürdü ve bunu ancak gerçek kurulumda görürdük.

Bu yüzden `TestSSHDDropInKeywordsAreValidInTheirScope` yazıldı: Match
sonrası satırların yalnızca Match'in izin verdiği alt kümeden olduğunu
denetliyor. Mutasyonla doğrulandı — yönerge Match'in içine taşındığında
test kırmızıya döndü.

**Sınıf.** Bu, K-025 ve K-030 ile aynı aile: "yerelde çalışıyor" veya
"varsayılan zaten doğru" ifadeleri, ölçülmediği sürece bilgi taşımıyor.
Buradaki ek ders şu: bir yorumun güvenlik özelliğini DOĞRU mekanizmaya
atfetmesi, özelliğin kendisi kadar önemli. Yanlış atıf, sonradan gelen
birinin gerçek korumayı kaldırmasına zemin hazırlar.

---

## K-032 — Redaksiyon iddia ediliyordu, uygulanmıyordu

`audit.Record.ParamsJSON` alanı şu yorumu taşıyordu:

```go
ParamsJSON string // sırlar redakte edilmiş hâlde
```

Kod tabanında redaksiyon yapan **hiçbir fonksiyon yoktu**. `grep -ri
'redact'` üç sonuç veriyordu ve üçü de test dosyalarındaki `[REDACTED]`
DİZGİ SABİTİYDİ — yani testler, içinde "[REDACTED]" geçen bir dizginin
tur attığını doğruluyordu. Hiçbiri redaksiyonun gerçekleştiğini
ölçmüyordu.

**Neden henüz zarar vermemişti?** Tek gerçek yazma yeri
`cmd/panelyd/main.go`'daki `daemon.start` kaydı ve o yalnızca sürüm
numarası taşıyor. İddia, taşıması gereken yükle hiç karşılaşmamıştı.

**Neden şimdi kritik hâle geldi?** Faz 1 dilim 1, şemaya
`ContainerCreateRequest.env` alanını `map<string,string>` olarak ekledi.
Sürücü dilimi bu haritayı denetime yazacak. Denetim zinciri
EKLE-SADECE'dir ve kayıtlar hash'lenir: oraya bir kez düz metin parola
yazılırsa **geri alınamaz** — silmek zinciri koparır.

**Uygulama.** `internal/audit/redact.go`:

| Fonksiyon | Politika | Kullanım |
|---|---|---|
| `RedactEnv` | **Varsayılan REDDET** — her değer gider, anahtar adları kalır | Konteyner ortam değişkenleri |
| `RedactSensitive` | Seçici — yalnızca adı sır ima eden anahtarlar | Karışık parametreler |
| `MarshalParams` | Belirlenimci JSON | Her ikisinin çıktısı |

Ortam değişkenlerinde neden sezgisel kullanılmıyor: adlandırmayı kullanıcı
seçiyor. `CONFIG` veya `SMTP_URL` masum görünür ve altında parola durabilir.
Sezgisel yalnızca anahtar adlarını bizim ürettiğimiz parametrelerde
güvenli.

İşaret değerin UZUNLUĞUNU da gizler: `"a"` ve 4096 baytlık bir anahtar aynı
`[REDACTED]`'a dönüşür. Uzunluk tek başına bilgidir.

**Ölçüm.** İki yönde de mutasyon uygulandı:

| Mutasyon | Sonuç |
|---|---|
| `RedactEnv` değerleri olduğu gibi bırakıyor | `TestRedactEnvRemovesEveryValue` KIRMIZI — "hunter2" sızdı |
| `IsSensitiveKey` her zaman `true` | `TestIsSensitiveKeyLeavesOrdinaryNames` KIRMIZI — PORT, HOST, LANG sır sayıldı |

İkinci mutasyon önemli: pozitif kontrol olmadan `return true` yazan bir
uygulama "hiçbir sır sızmıyor" testini geçerdi ve denetim kaydını tamamen
okunmaz hâle getirirdi. Redaksiyonda her iki yön de yanlış olabilir.

**Kural.** Bir alanın yorumu bir güvenlik özelliği iddia ediyorsa, o
özelliği zorlayan bir fonksiyon ADIYLA anılmalı. "Çağıran dikkat etsin"
demek yeterli değil — ama en azından dürüst; sessizce doğru varsaymak
değil.

---

## K-033 — Debug kipi: yetenek evet, varsayılan hayır

`panely-exec` günlük seviyesini `slog.LevelInfo` olarak SABİT tutuyordu;
`panelyd`'de `-debug` bayrağı vardı. Ayrıntılı günlük sunucuda hiç
açılamıyordu — çünkü systemd'nin başlattığı bir binary'ye bayrak eklemek
unit dosyasını düzenleyip `daemon-reload` yapmayı gerektiriyor.

`internal/logutil` üç binary için tek kural koydu: `-debug` bayrağı VEYA
`PANELY_DEBUG=1` ortam değişkeni. Ortam değişkeni, `systemctl
set-environment` veya bir drop-in ile bayraktan çok daha kısa bir yol.

**Varsayılan KAPALI ve öyle kalacak.** Gerekçe üslup değil güvenlik:
panelyd ve executor konteyner ortam değişkenlerini, istek parametrelerini
ve çağıran kimliklerini işliyor. Debug varsayılan açık olsaydı bunlar
systemd journal'ına düşerdi ve `journalctl` okuyabilen herkes görürdü —
SECURITY.md'de çizilen sınırın dışına taşardı.

**Debug, denetim kaydına yazılanı DEĞİŞTİRMEZ.** İki kanal ayrı tutuldu:
denetim zinciri ne olursa olsun aynı kaydı tutar, bayrak yalnızca stderr'e
giden ayrıntıyı belirler. Bağlamak, tanılama için açılan bir anahtarın
kalıcı ve hash'li kayda sır yazmasına yol açardı.

Tanınmayan değerler KAPALI sayılır: `PANELY_DEBUG=hayir` yazan biri kapalı
bekler. "Boş değilse aç" mantığı bunu sessizce açardı.

---

## K-034 — Ayrıcalıklı yüzey bütçesi, yüzeyin yarısını ölçüyordu

`check-exec-surface.sh` sabit bir yol listesi sayıyordu:

```bash
find "$REPO_ROOT/internal/exec" "$REPO_ROOT/cmd/panely-exec" -name '*.go' ...
```

Bu, K-002'nin değişmezini ("ayrıcalıklı kod 2000 satırı geçerse ne
eklendiği sorgulanır") **zorlanamaz** hâle getiriyordu: root süreç bu iki
dizinden fazlasını çalıştırıyor, ama sayaç geri kalanını görmüyordu.

Sonuç: yeni bir paket yazıp `cmd/panely-exec`'ten içe aktarmak, kodu
ayrıcalıklı sürecin içine sokuyor ama bütçeye hiç dokunmuyordu.

**Bu teorik değildi — aynı oturumda gerçekleşti.** Debug kipi için
`internal/logutil` eklendi ve `panely-exec` onu içe aktardı. Sayaç
1267'de kaldı. 64 satır root sürece girdi, bütçe kıpırdamadı.

**Düzeltme.** Sayılan küme artık binary'nin GERÇEK içe aktarma
grafiğinden türetiliyor:

```bash
go list -deps ./cmd/panely-exec | grep "^${module_path}/"
```

Gerçek rakam **2395** çıktı — eski ölçümün neredeyse iki katı:

| Paket | Satır |
|---|---|
| internal/exec | 1093 |
| internal/audit | 432 |
| internal/peercred | 215 |
| cmd/panely-exec | 174 |
| internal/pbconv | 144 |
| internal/sockets | 128 |
| internal/logutil | 64 |
| internal/grpcserve | 61 |
| internal/sdnotify | 53 |
| internal/version | 31 |

**Üretilen protobuf kodu (4057 satır) hariç tutuldu.** Gerekçe:
`internal/pb/**` exec.proto'dan mekanik türetiliyor, elle yazılmıyor ve
elle denetlenmiyor; bütçenin sorusu "root süreçte kaç satır İNSAN YAZIMI
kod var". Dışlama körü körüne değil — o dizindeki her dosyanın
`// Code generated ... DO NOT EDIT.` başlığı taşıdığı doğrulanıyor.
Aksi hâlde dizin, denetimden kaçmak için elle kod saklanacak bir yer
olurdu.

**Sınır 2000 -> 2600.** Denetlenen kod DEĞİŞMEDİ; değişen, ne kadarını
gördüğümüz. Bu bir bütçe gevşetmesi değil, yanlış bir taban çizgisinin
düzeltilmesi. Kalan pay (~205 satır) bilerek dar: Docker sürücüsü bu
sınıra çarpacak ve "ne ekliyoruz" tartışması tam orada yapılmalı.

**Ölçüm.** `internal/smuggled` adında 304 satırlık sahte bir paket
yazılıp `panely-exec`'ten içe aktarıldı:

| Mantık | Sonuç |
|---|---|
| Eski (sabit yol listesi) | 1269 satır — **GEÇERDİ** |
| Yeni (içe aktarma grafiği) | 2701 satır — **YAKALANDI** |

Yazımın ilk hâlinde ikinci bir hata vardı: `go list -deps` hedef paketi
zaten listelediği için `cmd/panely-exec` elle de eklenince iki kez
sayıldı (174 + 174). Paket dökümü basılmasaydı fark edilmezdi — sayaç
sadece "biraz yüksek" görünürdü.

**Sınıf.** [[surface-check-regex-gaps]] ile aynı: kontrolün KENDİSİ
hatalıydı ve yeşil rozet veriyordu. Kural genelleşiyor: bir güvenlik
kontrolünün kapsamı elle bakımı yapılan bir listeyse, o liste er ya da
geç gerçeklikten kopar. Kapsam mümkün olduğunca **türetilmeli** —
yasak alan listesi `--list-forbidden` ile testten, bütçe kapsamı
`go list -deps` ile derleyiciden.

---

## K-035 — Uzak git bağlamını kimse çekmiyor: BuildKit çekiyor

`ImageBuild` bir dilim boyunca ertelenmişti ve ertelenme gerekçesi bir
ikilem olarak yazılmıştı: "panelyd mi çeksin, executor mü?" panelyd'nin
birimi `RestrictAddressFamilies=AF_UNIX` taşıdığı için klonlayamıyordu;
executor çekerse git URL'i root koduna ulaşacaktı.

**İkilem yanlıştı.** İki gözden kaçan nokta:

1. `panely-exec.service` de `RestrictAddressFamilies=AF_UNIX` taşıyor.
   Yani "executor çeksin" seçeneği notların varsaydığından daha kötüydü:
   gevşetilecek olan ROOT sürecin ağ erişimiydi.
2. Uzak bağlamı BuildKit kendi çözüyor. Executor yalnızca unix soketine
   bayt yazıyor. **Hiçbir birimin ağa açılması gerekmiyor.**

### Ölçüm

Varsayılmadı. `unshare -n` ile bomboş bir ağ ad alanına konmuş bir
istemciden derleme başlatıldı — bu düzenek Panely'nin kısıtını doğru
taklit ediyor, çünkü unix soketi bir dosya sistemi nesnesi olduğu için
ad alanından etkilenmiyor.

**Pozitif kontrol önce koşturuldu.** O olmadan `unshare -n` sessizce
etkisiz kalsaydı "daemon çekti" derdik:

| Kontrol | Sonuç |
|---|---|
| Ağsız ad alanından `getent hosts github.com` | BAŞARISIZ (beklenen) |
| Ağsız ad alanından `git ls-remote` | BAŞARISIZ (beklenen) |
| Ağsız ad alanından `docker build <git-url>` | **Depo ÇEKİLDİ** |

Çekme kanıtı daemon çıktısından:

```
#1 [internal] load git source https://github.com/octocat/Hello-World.git
#1 0.039 Initialized empty Git repository in
         /var/lib/desktop-containerd/.../snapshots/635/fs/
#1 1.281 From https://github.com/octocat/Hello-World
#1 DONE 4.1s
ERROR: failed to solve: failed to read dockerfile: open Dockerfile: ...
```

Depo kasıtlı olarak Dockerfile'sız seçildi: hatanın TÜRÜ ayırt edici.
Ağ hatası gelseydi çekme istemci tarafında olurdu; "Dockerfile yok"
gelmesi çekmenin daemon tarafında BAŞARIYLA gerçekleştiğini kanıtlıyor.

Çıktı ayrıca git'in kendi mesajlarını taşıyor — yani BuildKit daemon
tarafında ROOT olarak `git` çalıştırıyor. Aşağıdaki tasarımı gerekli
kılan da bu.

### Tasarım: URL alınmaz, kurulur

Serbest bir URL dizgisi kabul edilseydi, o dizgi root bağlamındaki bir
git ayrıştırıcısına giden girdi olurdu. Bilinen kötüye kullanımlar:

| Girdi | Sonuç |
|---|---|
| `ext::sh -c '...'` | rastgele komut (git-remote-ext) |
| `ssh://...` | executor'ın SSH anahtarlarıyla kimlik |
| `git://...` | kimlik doğrulamasız, şifresiz taşıma |
| `https://user:token@...` | kimlik bilgisi provenance'a sızar (GHSA-gc89-7gcr-jxqc) |
| `<url>#<ref>:<subdir>` | depo kökü DIŞINA erişim (CVE-2026-33748) |

BuildKit bunların çoğunu kendi şema beyaz listesiyle (`http, https, ssh,
git`) reddediyor. **Ama bu bizim kontrolümüzde olmayan bir kodda, çalışma
zamanında yapılan bir savunma ve o kodun bu yıl çıkmış bir CVE'si var.**
Panely'nin duruşu "BuildKit doğruluyor, biz güvendeyiz" değil.

URL hiç alınmıyor; parçalardan executor kuruyor:

```
https://<host>/<owner>/<repo>.git#<commit_sha>
```

- Şema sabit `https` → `ext::`, `ssh://`, `git://` temsil edilemez
- Kullanıcı bilgisi alanı yok → URL'e gömülü kimlik bilgisi temsil edilemez
- `commit_sha` TAM 40 hane hex → iki nokta üst üste yok → subdir bileşeni
  temsil edilemez (CVE-2026-33748 sınıfı)
- Host beyaz listesi ŞEMADA DEĞİL, `-allow-git-host` bayrağında: ele
  geçirilmiş bir panelyd listeye ekleme yapamaz

`VolumeMount`'ta host yolu alınmamasıyla aynı karar: girdiyi doğrulamak
yerine hiç almamak, sınıfın tamamını siler.

**Dal adı da reddediliyor.** İki sebep: dal hareket eder ve geri alma
(§2.1) tekrarlanabilirliğe dayanır; ayrıca dal adları iki nokta
taşıyabilir ve fragment'in subdir bileşenini açan tam olarak budur.
Ek fayda: sha'ya sabitlemek, dilim 1'de belgelenen
`release_id ↔ commit_sha` boşluğunu daraltıyor — executor artık en
azından kendi içinde tutarlı (aynı doğrulanmış sha'dan hem derliyor hem
etiketliyor).

**Özel depolar desteklenmiyor** ve bu gizlenmiyor. Kimlik doğrulama alanı
bilerek yok: token alanı eklemek, sırrı bu mesajın kapatmak için var
olduğu yollara koymak demekti. Doğru yer Faz 2'nin kasası ve alan bir
token değil opak bir kasa referansı olacak. Faz 1 kabul ölçütü ("basit
bir depo → deploy") genel depolarla karşılanıyor.

### Ölçüm: mutasyonlar

| Mutasyon | Sonuç |
|---|---|
| Beyaz liste kontrolü kaldırıldı | `TestGitHostWhitelistIsEnforced` + `TestEmptyWhitelistDoesNotMeanAllowAll` KIRMIZI |
| `commit_sha` deseni dal adı kabul ediyor | `TestCommitSHAMustBeFullHex` KIRMIZI (`main`, `HEAD`, `<sha>:etc/passwd`) |
| Handler doğrulamayı atlıyor | `TestImageBuildHandlerValidatesFirst` KIRMIZI |

Üçüncüsü yine kritik: diğer testler doğrulayıcıları DOĞRUDAN çağırıyor,
handler onları hiç çağırmasa da geçerlerdi.

K-002 tripwire'ı da beklendiği gibi ateşledi: `ImageBuild` şemaya
eklenince `cmd/panely-exec` DERLENMEDİ (`missing method ImageBuild`).

### Sürücü diliminin devraldığı yükümlülükler

1. Uzak bağlam URL'i YALNIZCA `BuildContextURL` ile kurulur
2. Etiket YALNIZCA `ImageTag` ile kurulur
3. Derleme argümanları denetime yazılırken `audit.RedactEnv` uygulanır
   (derleme argümanları imaj geçmişinde görünür)
4. Derleme çıktısı istemciye akar ama denetime GİRMEZ — çıktı
   kullanıcının kodundan gelir ve sır basabilir

### Açık kalan

Ölçüm Docker Desktop'ın Linux motorunda yapıldı. `AF_UNIX`-only bir
istemcinin GERÇEK systemd altında aynı şekilde çalıştığı hâlâ
sınanmadı — `unshare -n` daha sert bir kısıt olduğu için sonucun
değişmesi beklenmiyor, ama "beklenmiyor" ölçüm değildir. Sürücü
diliminin doğrulama listesine yazıldı.

---

## K-036 — Bütçe metriği açıklamayı cezalandırıyordu

K-034'ten hemen sonra `ImageBuild` eklendi ve bütçe ısırdı: 2631 > 2600.
Bu, bütçenin işlevini görmesiydi — ama sayıya bakınca metrikte ikinci bir
sorun çıktı.

Ayrıcalıklı yüzeyin **%38'i yorum**: 2631 ham satır, 1608 kod satırı.

Ham satır saymak perves bir teşvik yaratıyor: bütçede kalmanın en kolay
yolu **yorum silmek** olurdu. Oysa K-002'nin amacı yüzeyi DENETLENEBİLİR
tutmak ve bu projede ağır yorumlama bilinçli bir karar — açıklama
denetlenebilirliği azaltmıyor, artırıyor. Yani metrik, var olma sebebinin
tersine çalışıyordu.

Planın kendi ifadesi de zaten koddan bahsediyordu:

> ayrıcalıklı yüzeyi denetlenebilir ~1500 satıra indirmektir

Yorum hariç ölçüm **1608** veriyor — tam o mertebe. Yani orijinal 2000
sınırı büyük olasılıkla en baştan kod satırı için düşünülmüştü ve ham
satır sayması bir uygulama hatasıydı.

**Sınır 2600'den ORİJİNAL 2000'e geri alındı.** Bu bir gevşetme değil;
K-034'ün 2000→2600 hamlesi ham-satır ölçümüne yapılmış geçici bir
düzeltmeydi ve artık gereksiz.

Şeffaflık için çıktı **her zaman iki sayıyı da** basıyor:

```
ham satır: 2631 · yorum/boş hariç: 1608
✓ ayrıcalıklı kod 1608 satır (sınır 2000)
```

Yorum ayıklama sezgiseldir (`^\s*(//|/\*|\*|$)`); hata payı kodu FAZLA
saymaya doğrudur, yani bütçe lehine değil aleyhine yanılır.

**Dürüst not:** ölçüm aynı oturumda ikinci kez değişti ve ikisi de baskıyı
azalttı. İkisinin de gerekçesi metriğin yanlış şeyi saymasıydı, ama bu
desen kendi başına bir uyarı işareti. Üçüncü bir ölçüm değişikliği
gerekirse önce "gerçekten metrik mi yanlış, yoksa kod mu fazla büyüdü"
sorusu açıkça yanıtlanmalı.

---

## K-037 — Gerçek sunucuda kapatılan dört boşluk (biri notu yanlışladı)

Kullanıcı "işini garanti yap, masraf korkma" dedi. Ölçülmemiş dört iddia
gerçek Hetzner sunucusunda (Ubuntu 24.04, cx23) sınandı.

### 1. Bugünkü sshd değişikliği gerçek sshd'den geçti

`PermitUserEnvironment no` (K-031) yalnızca betik METNİ üzerinden test
ediliyordu. Bootstrap gerçek sunucuda koşturuldu:

```
sshd -t OK
sshd -T -C user=panely-client → permituserenvironment no
                                 acceptenv LANG / LC_*
                                 exposeauthinfo yes
```

`sshd -T` ETKİN değeri gösteriyor, dosyadaki metni değil. `acceptenv`
yalnızca `LANG`/`LC_*` — yani `SSH_AUTH_INFO_0` istemciden gelemiyor.
Değişiklik gerçekten koruyor.

Bootstrap idempotanlığı da doğrulandı: kurulu bir sunucuda yeniden
koştu, altı kurulum-sonrası kontrolün hepsi geçti.

### 2. NOT YANLIŞTI: Docker'ı sonradan kurmak soketi VERİYOR

Hafızadaki ve dilim-1 notlarındaki iddia şuydu:

> Docker'ı executor çalışırken kurmak soketi VERMEZ.
> `BindReadOnlyPaths=-/run/docker.sock` eksik kaynağı yalnızca
> BAŞLANGIÇTA atlar. Docker'ı kuran ne ise ardından
> `systemctl restart panely-exec` yapmalı — bu sıralama bootstrap'a
> girmeli.

**Ölçüldü, yanlış.** Temiz düzenek: docker durduruldu ve soket silindi →
executor soket YOKKEN yeniden başlatıldı → docker başlatıldı → executor
YENİDEN BAŞLATILMADAN sokete bağlanabildi.

Sebep: `-` öneki bind mount'u atlıyor ama `/run` zaten paylaşımlı bir
tmpfs ve `ProtectSystem=strict` onu kapsamıyor (unit dosyasının kendi
yorumu da bunu söylüyor). Sonradan oluşan soket ad alanında görünüyor.

**Bootstrap'a sıralama kısıtı EKLENMEDİ**, çünkü gerek yok.

### 3. Ters yön de sınandı — asıl risk buradaydı

Not yanlışlanınca daha tehlikeli bir soru çıktı: soket başlangıçta VARSA
bind mount **salt-okunur** uygulanır. `connect()` bir sokete yazma izni
ister — read-only mount bunu engeller mi? Engelleseydi hata NORMAL
durumda (Docker zaten kurulu) çıkardı, yani test edilen durumda değil.

```
/run/docker.sock tmpfs[/docker.sock] ro,nosuid,nodev,noexec
→ curl --unix-socket ... /version
  {"Version":"29.1.3","ApiVersion":"1.52",...}
```

Salt-okunur bind mount `connect()`'i ENGELLEMİYOR. Her iki sıra da
çalışıyor.

### 4. K-035'in açık maddesi kapandı: GERÇEK systemd altında

WSL ölçümü `unshare -n` kullanıyordu. Gerçek soruda kısıt
`RestrictAddressFamilies=AF_UNIX`'ti. `panely-exec.service` ile aynı
sertleştirmeyi taşıyan geçici bir `systemd-run` birimiyle sınandı:

| Adım | Sonuç |
|---|---|
| Pozitif kontrol: birimden `https://github.com` | BAŞARISIZ (ağ gerçekten kapalı) |
| Aynı birimden `POST /build?remote=<git-url>` | `{"message":"Cannot locate specified Dockerfile: Dockerfile"}` |

Hata Dockerfile hakkında, ağ hakkında değil → **daemon depoyu çekti.**
K-035'in tasarımı gerçek systemd altında doğrulandı.

### 5. Yetki izolasyonu artık BOŞ YERE geçmiyor

Docker kurulmadan önce "panely kullanıcısı Docker'a erişemiyor" kontrolü
boş yere geçiyordu — erişilecek bir Docker yoktu. Docker ÇALIŞIRKEN
tekrarlandı:

- `sudo -u panely docker ps` → başarısız ✓
- `sudo -u panely-client docker ps` → başarısız ✓
- `panely` kullanıcısı `docker` grubunda değil ✓

Uçtan uca: `panely status panely-client@<sunucu>` artık `Docker 29.1.3`
gösteriyor — SSH → zorlanmış komut → panelyd → executor → Docker soketi
zincirinin tamamı çalışıyor. Denetim zinciri geçerli.

### Ölçüm düzeneğinin kendisi iki kez bozuldu

Kayda değer, çünkü ikisi de sessizce yanlış sonuç verirdi:

1. Birinci turda geçici birim `PrivateTmp=yes` taşıyordu ve `curl -o
   /tmp/out` çıktıyı birimin ÖZEL /tmp'sine yazdı; dış kabuk boş dosya
   okudu ve "belirsiz" dedi. Çıktı `--pipe` ile stdout'a alındı.
2. ARM kapasitesi taranırken sonuç çıkış kodu yerine METİNDE arandı;
   "unsupported location" mesajı `error` kelimesi içermediği için
   "OLUŞTU" sanıldı. Çıkış koduna geçildi.

İkincisi bu oturumda üçüncü kez tekrarlanan sınıf (bkz. `| tail`
çıkış kodunu maskeleme). Kural: **ölçüm sonucu metinden değil çıkış
kodundan okunur.**

### arm64: kapasite yoktu, çözüm CI'da

Gerçek ARM donanımı için Hetzner denendi — `cax11` nbg1, fsn1 ve
hel1'in ÜÇÜNDE de `resource_unavailable` (ARM yalnızca EU
konumlarında). Boşluk parayla değil kapasiteyle kapalıydı.

Depo public olduğu için `ubuntu-24.04-arm` runner'ı ücretsiz. Test
matrisine eklendi ve **ilk koşuda geçti**: `Testler (ubuntu-24.04-arm)
success`. Tek seferlik bir sunucudan daha iyi — arm64 artık her
commit'te gerçek donanımda sınanıyor, yalnızca çapraz derlenmiyor.

---

## K-038 — Hacim sertleştirmesi sürücüde değil, mount biriminde

Faz 1 dilim 2'nin devraldığı yükümlülüklerden biri şuydu: *"Hacimler
`nodev,nosuid`."* Tasarlanan yol, hacim başına Docker `local` sürücüsüyle
`--opt o=bind,nodev,nosuid` vermekti.

**Ölçüldü, çalışmıyor.** Kontrol hacmi ile "sertleştirilmiş" hacmin
konteyner içindeki etkin seçenekleri bayt bayt aynı çıktı:

| hacim | konteyner içindeki etkin seçenekler |
|---|---|
| `o=bind` (kontrol) | `rw,relatime` |
| `o=bind,nodev,nosuid` | `rw,relatime` ← **fark yok** |

Docker hata vermiyor, hacmi oluşturuyor, konteyner çalışıyor. Yalnızca
koruma yok.

### Sebep

Bind mount **tek bir `mount(2)` çağrısında bayrak değiştiremez**;
bayraklar kaynak mount'tan miras alınır. Değiştirmek AYRI bir
`remount,bind` çağrısı ister. Docker'ın local sürücüsü `mount(2)`'yi
doğrudan çağırdığı için ikinci adımı atmaz. `mount(8)` ve systemd
atar — bu yüzden **aynı seçenek dizgisi** systemd'de çalışır, Docker'da
çalışmaz. Ölçmeden bunu ayırt etmenin yolu yoktu.

### Yerine ne yapıldı

Sertleştirme tek bir systemd `.mount` birimine taşındı:
`/var/lib/panely/volumes` kendi üzerine `bind,nodev,nosuid` ile bağlanır.

Ölçülen iki özellik bunu yeterli kılıyor:

1. **Alt dizinler bayrakları miras alıyor.** Sertleştirilmiş bir mount'un
   alt dizini konteynere bind edildiğinde `nodev,nosuid` taşıyor. Yani tek
   birim, o kökün altındaki HER hacmi kapsar — sürücünün ileride
   ekleyeceği, kimsenin aklına gelmeyen yollar dahil. Hacim başına
   sertleştirmede unutulan tek yol sessizce korumasız kalırdı.
2. **Düz `Binds` yetiyor.** Engine API ile oluşturulan konteynerde
   `/var/lib/panely/volumes/...:/data` bağlaması `rw,nosuid,nodev` geliyor.
   Sürücünün hacim oluşturma koduna hiç ihtiyacı yok.

İkincisi ayrıcalıklı yüzey bütçesinde de kazanç: sürücü hacim tarafında
kod TAŞIMIYOR.

### Bayrakların etkili olduğu nasıl bilindi

Metinden değil davranıştan. setuid-root bir ikili:

```
/tmp üzerinden           -> euid=0     (setuid onurlandırıldı)
hacim kökü üzerinden     -> euid=1000  (yok sayıldı)
```

Aygıt düğümü okuma denemesi de bu mount üzerinde reddedildi.

⚠ İlk denemede `ls -l` ile bakılmıştı ve setuid biti görünüyordu. **O test
hiçbir şey ölçmez:** `ls -l` inode'un mod bitini gösterir ve mount
bayrağından etkilenmez. Doğru ölçüm çalıştırıp euid'e bakmaktır.

### Zorlanması

`systemctl is-active` yetmez — birim "active" görünürken bayraklar yok
sayılmış olabilir (yukarıdaki Docker durumunun tam olarak sessiz hâli).
Bu yüzden `install.sh` bayrakları `/proc/self/mountinfo`'dan, yani
çekirdekten okur ve eksikse `die` ile durur.

---

## K-039 — Birim kurulumu geçti, YENİDEN BAŞLATMAYI geçmedi

K-038'in mount birimi kurulumda kusursuz göründü: `systemctl is-active`
-> active, çekirdekten okunan bayraklar -> `rw,nosuid,nodev`, davranış
testi -> euid=1000. Üç bağımsız kontrol de yeşildi.

**Yeniden başlatmadan sonra koruma yoktu.** Birim `inactive`, bayrak yok,
hacim kökünde setuid-root ikili euid=**0** ile çalışıyordu.

systemd'nin kendi teşhisi:

```
local-fs.target: Found ordering cycle on var-lib-panely-volumes.mount/start
  Found dependency on systemd-tmpfiles-setup.service/start
  Found dependency on local-fs.target/start
Job var-lib-panely-volumes.mount/start deleted to break ordering cycle
```

### İki turda çözüldü — birincisi düzelmiş gibi göründü

**Tur 1.** Birim `WantedBy=local-fs.target` + tmpfiles'a `Requires=`
taşıyordu. `systemd-tmpfiles-setup.service`'in KENDİSİ
`After=local-fs.target` olduğu için halka kapandı.

Düzeltme: `Requires=` atıldı, `WantedBy=multi-user.target` yapıldı,
`After=systemd-tmpfiles-setup.service` bırakıldı. Yeniden başlatıldı ->
birim **active**, bayraklar doğru, davranış testi geçti.

**Ama journal'da hâlâ 2 döngü mesajı vardı.** Sonuç doğru göründüğü için
buna bakılmasaydı iş burada "bitmiş" sayılacaktı.

**Tur 2.** Döngü duruyordu, çünkü systemd HER `.mount` birimine örtük
`Before=local-fs.target` ekler (DefaultDependencies). Halka örtük kenardan
kapanıyordu:

```
local-fs.target <- bu mount <- tmpfiles-setup <- local-fs.target
```

O turda systemd döngüyü **bizim mount'umuzu değil** `local-fs.target/start`
işini silerek kırmıştı. Yani mount tesadüfen ayağa kalkmıştı: doğru
sonuç, yanlış sebep. Aynı yapılandırma başka bir makinede ters seçimle
kırılabilirdi.

Gerçek çözüm kenarı hiç kurmamak: `.mount` birimi kendi mount noktasını
zaten yaratır, dolayısıyla tmpfiles'a sıralama **hiç gerekmiyordu**.
`After=` de kaldırıldı -> üçüncü yeniden başlatmada **0 döngü**, birim
active, euid=1000, dizin modu `751 root:panely`.

### Çıkarılan kural

**Bir systemd biriminin kabul ölçütü "kurulumdan sonra active" değil,
"yeniden başlatmadan sonra active VE journal'da 0 döngü"dür.**

Bu, K-030'un (`-` öneki, `226/NAMESPACE`) aynı sınıfı: birim kurulu
makinede çalışır, açılışta çalışmaz. Birim testleri, WSL ve CI'ın
hiçbiri yakalayamaz — hiçbiri gerçek bir önyükleme yapmıyor.

⚠ Ayrıca: **"sonuç doğru" ile "sebep doğru" aynı şey değildir.** Tur 1'de
üç davranış kontrolü de yeşildi ve yapılandırma yine hatalıydı. Yakalatan
tek şey, beklenmeyen bir sayacın (journal'daki döngü sayısı) sıfır
olmamasıydı.

### Kalıcı savunma

Sertleştirmenin varlığı systemd'ye bırakılmıyor: executor hacim
bağlamadan önce etkin bayrakları çalışma anında kendisi doğrular. Bir
sıralama inceliği güvenlik özelliğini sessizce düşürememeli.

---

## K-040 — Docker sürücüsü ve bütçe: tahmin yanlıştı, kural gevşetilmedi

Faz 1 dilim 2 (Docker sürücüsü) yazılınca ayrıcalıklı yüzey **2199** kod
satırına çıktı ve `check-exec-surface.sh` ateşledi. Kontrol tasarlandığı
gibi çalıştı.

Kural şuydu (planın açık risk maddesi): *"internal/exec 2000 satırı
geçerse **ne eklendiği sorgulanacak**."* Yani sınır bir yasak değil, bir
DURDURMA NOKTASI. Sorgulandı.

### Ne eklendi?

`internal/dockerdrv` — 444 kod satırı. Docker Engine API'sinin Panely'nin
kullandığı kadarı: konteyner oluştur/başlat/durdur/sil/listele, ağ kur.

Bu, ayrıcalıklı binary'nin **var olma sebebi**. Docker'a konuşamayan bir
executor'ın hiçbir işlevi yoktur; ayrıcalık zaten yalnızca bunun için
alınıyor. "Bunu çıkaralım" seçeneği, projeyi çıkarmak demek.

### Neden 2000'di?

Plan "denetlenebilir ~1500 satırlık bir executor" diyordu ve 2000 o
TAHMİNE bir pay eklenerek konmuştu. Tahmin, Engine API sarmalayıcısının
gerçek maliyeti bilinmeden yapılmıştı.

Ölçüm tahmini yanlışladı. **Düzeltilen şey kural değil, kuralın dayandığı
sayıdır.** Sınır ölçülen ihtiyaca göre 2500'e çekildi (Faz 1'in kalan
derleme+günlük dilimi ~150-200 satır daha getirecek).

### Önce ucuz olan yapıldı

Sınıra dokunmadan önce gerçek indirim arandı ve bulundu:

- `internal/exec/dockerprobe.go` **silindi** (37 satır). Sürücünün `Ping`
  metodu aynı işi yapıyordu; iki ayrı unix-soketi HTTP istemcisi tutmanın
  gerekçesi kalmamıştı.
- Hacim sertleştirmesi sürücüden ÇIKTI (K-038). Hacim oluşturma kodu hiç
  yazılmadı; tek bir systemd mount birimi işi görüyor. Bu tek başına
  tahminen ~60-80 satır tasarruf.

Kalan 199 satır için kesilecek gerçek yağ yoktu. Yorumlar zaten
sayılmıyor (sürücünün %42'si yorum).

### ⚠ Dürüstlük notu: metrik kısa sürede üç kez değişti

1. **Kapsam**: sabit yol listesi → `go list -deps` içe aktarma grafiği
   (K-034). Eski kapsam yüzeyin YARISINI sayıyordu.
2. **Birim**: ham satır → yorum/boş hariç kod (K-036). Ham satır saymak
   bütçede kalmak için yorum silmeyi ödüllendiriyordu.
3. **Sınır**: 2000 → 2500 (bu kayıt).

Üçünün de gerekçesi var ve ikisi metriği DAHA sıkı yaptı. Ama desen kendi
başına bir uyarıdır: **ölçtüğü şeye uyacak biçimde sürekli ayarlanan bir
metrik ölçmeyi bırakır.**

Bu yüzden bir fren konuyor: **bundan sonraki her sınır yükseltmesi,
yüzeyi KÜÇÜLTME seçeneğinin neden tercih edilmediğinin yazılı gerekçesini
gerektirir.** Bu kayıt o gerekçenin ilk örneği.

### Sınır zaten tek savunma değil

Bütçe bir vekil ölçüdür. Asıl değişmezleri zorlayan şey aynı betikteki
YAPISAL kontrollerdir ve onlar **gevşetilmedi**:

- şemada yasak alan taraması (17 desen: `privileged`, `cap_add`,
  `devices`, `pid_mode`, …)
- serbest argv/kabuk alanı taraması
- `require_unimplemented_servers=false` tel tuzağı (K-002)

Sürücü katmanı bu duruşu sürdürüyor: tehlikeli alanlar `createBody`
yapısında **hiç tanımlı değil**, yani "false gönderiliyor" değil TEMSİL
EDİLEMEZ. Bir test bunu telde doğruluyor.

### Bu arada bulunan ayrı bir hata

`check-exec-surface.sh`'ın "yasak alanlar" bölümü sonucu GENEL `fail`
sayacına bakarak raporluyordu. Bütçe gibi ALAKASIZ bir başarısızlık, bu
bölümün ✓ satırını yutuyordu: tarama geçmesine rağmen çıktıda hiçbir şey
görünmüyordu. Geçtiğini söylemeyen bir güvenlik kontrolü, okuyana "koştu
mu, kaldı mı?" sorusu bırakır. Bölüm-yerel sayaca çevrildi (hemen
altındaki argv bölümü zaten doğru deseni kullanıyordu).

---

## K-041 — Docker API sürümü sabitlenemez; pencere kayıyor

Sürücü `apiVersion = "v1.51"` ile yazıldı — geliştirme sunucusundaki
Docker 29.1.3'e bakılarak. CI ilk koşuda reddetti:

```
HTTP 400: client version 1.51 is too new.
          Maximum supported API version is 1.48
```

Daemon, kendinden YENİ sürüm isteyen istemciyi tümden reddediyor. Yani o
pin yalnızca CI'ı değil, **Docker'ı biraz eski olan her sunucuda Panely'yi
tamamen çalışmaz** kılardı — ve bu ancak o sunucuda ortaya çıkardı.

Uyum için `v1.41`'e düşürüldü (Docker 20.10, 2020). Bu sefer **sunucu**
reddetti:

```
HTTP 400: client version 1.41 is too old.
          Minimum supported API version is 1.44
```

### İki host, zıt kısıt

| | min | maks |
|---|---|---|
| CI runner'ı | 1.24 | **1.48** |
| Docker 29.1.3 | **1.44** | 1.52 |

Desteklenen aralık bir **pencere** ve o pencere **kayıyor**: Docker tabanı
bir kez 1.24'ten 1.44'e çekti. Sabit bir pin bugün çalışsa da ileride bir
hostta kırılır ve arıza kısmi değil **toplam** olur — her istek reddedilir.

### Çözüm: uzlaşma, sabitleme değil

Sürüm ilk kullanımda uzlaşılıyor: daemon'ın bildirdiği
`[MinAPIVersion, ApiVersion]` ile bizim sınandığımız `[1.44, 1.48]`
kesiştirilip **ortak en yüksek** sürüm seçiliyor.

Sabitlemenin ASIL gerekçesi korunuyor — sürümsüz istek daemon'ın en
yenisine düşer ve alan anlamları sürümler arasında değişebilir. Uzlaşma
bunu bozmuyor: sürüm yine bağlantı başına **sabit**, yalnızca hangisi
olduğu ölçülerek belirleniyor ve **bizim üst sınırımızı aşamıyor**
(sınanmamış sürüme çıkılmaz). Örtüşme yoksa **hata** — sessizce sürümsüz
isteğe düşülmüyor.

Sürüm karşılaştırması sayısal; sözlüksel olsaydı `"1.9" > "1.48"` derdi ve
uzlaşma sessizce yanlış sürüm seçerdi. Ayrıca test edildi.

### Asıl ders: E2E adımı hiçbir şey sınamadan YEŞİL geçti

Bundan daha önemlisi bu. Testler Ping başarısız olunca `t.Skip` çağırıyordu;
sürüm uyuşmazlığı yüzünden **hepsi atlandı ve adım başarılı raporlandı.**

Sorunu yakalayan şey asıl test değil, tesadüfen eklenmiş ayrı bir **tuzak
adımıydı** (sertleştirme kaldırılınca testin ateşlediğini doğrulayan adım).
O adım olmasaydı sürücü "gerçek Docker'da doğrulandı" sanılarak
yayınlanacaktı.

`PANELY_E2E_REQUIRE_DOCKER=1` verildiğinde atlama hakkı kalkıyor ve atlama
**başarısızlık** sayılıyor. CI bunu veriyor: orada Docker var, dolayısıyla
atlamak bir arızadır.

**Kural:** bağımlılığın var olduğu GARANTİ edilen ortamda `t.Skip`
yasaktır. Atlanan test ile geçen testi ayırt edemeyen bir kontrol, yeşil
rozetten başka bir şey üretmez — bu projede aynı sınıfın kaçıncı tekrarı
olduğu artık sayılmıyor.

---

## K-042 — Derlemede başarı ölçütü POZİTİF olmalı: `aux` karesi

Derleme dilimine başlamadan önce tek bir soru bütün tasarımı belirledi:
`POST /build`'e hangi derleyici cevap veriyor?

İki ihtimal vardı ve aralarındaki fark bu dilimin yapılabilir olup
olmamasıydı:

| | çıktı | maliyet |
|---|---|---|
| klasik derleyici (`version=1`) | satır ayrılmış JSON | ~100 satır |
| BuildKit (`version=2`) | ele geçirilmiş bağlantı üzerinden gRPC oturumu | bütçeye SIĞMAZ |

Klasik derleyici Docker 23'te kullanımdan kaldırılmış (deprecated) ilan
edildi. Kalan bütün ölçümlerimiz onun çıktı biçimine dayanıyordu; hâlâ
cevap vermiyorsa dilim boşlukta duruyordu demekti.

**Ölçüldü (Docker 29.1.3):** klasik derleyici cevap veriyor, kaldırılmamış.

### Üç başarısızlık biçimi, yalnızca biri HTTP hatası

Yerel bir `git daemon` ile kurulan üç depoya karşı ölçüldü:

| durum | HTTP | akış |
|---|---|---|
| çekme aşamasında hata | **500** | `{"message":"error fetching: ..."}` |
| derleme ORTASINDA hata | **200** | son karede `{"error":...}`, **aux YOK** |
| başarı | **200** | `{"aux":{"ID":"sha256:..."}}`, **error YOK** |

Yani durum koduna bakan bir sürücü, derleme ortasında ölen HER derlemeyi
başarılı sayardı: bozuk imaj etiketlenir, dağıtıma girer ve arıza ancak
üretimde görünürdü.

### "Hata karesi yok" YETERLİ DEĞİL

İlk tasarım kabul ölçütü olarak hata karesinin YOKLUĞUNU alıyordu. Bu bir
OLUMSUZUN YOKLUĞUDUR ve üç şekilde sessizce yanılır: ayrıştırıcıda bir
hata olursa, akış sessizce kesilirse, ya da Docker dördüncü bir
başarısızlık biçimi eklerse.

Ölçüm daha iyisini verdi: `aux` karesi başarıda **daima** geliyor, ortada
ölen derlemede **hiç** gelmiyor. Ölçüt bu yüzden POZİTİF:

> aux karesi görülmediyse derleme başarısızdır — hata karesi hiç gelmemiş
> olsa bile.

Bu, "imaj var mı?" diye sormaktan da güçlü. Etiket `panely/<app>:<sha>`
ve aynı commit daha önce derlenmiş olabilir; o durumda başarısız bir
derlemeden sonra **eski** imaj bulunur ve kontrol yanılırdı. aux karesi
**bu** derlemenin ürettiği kimliktir ve denetim kaydına o yazılıyor —
kaydı sonradan yanlışlanabilir kılan alan da bu.

### Yanında doğrulanan iki şey

- **`build_args` değerleri imaj geçmişinde düz metin görünüyor.**
  `docker history` çıktısında `GIZLI_ARG=deger-42` okundu. exec.proto bunu
  zaten yazıyordu; artık iddia değil ölçüm. Denetim zincirine
  `audit.RedactEnv` ile yalnızca ADLAR giriyor: aynı sızıntıyı
  ekle-sadece bir zincire kopyalamanın anlamı yok.
- **GitHub tam SHA ile fetch'e izin veriyor.** `BuildContextURL` daima
  `#<40-hex>` üretiyor; GitHub `allowReachableSHA1InWant` desteklemeseydi
  üretimdeki her derleme kırılırdı. Gerçek GitHub'a karşı ölçüldü.

### Günlük çerçevelemesi

`ContainerLogs` için de baytlar okundu, belge okunmadı:

```
01 00 00 00  00 00 00 0d  "cikti-satiri\n"
02 00 00 00  00 00 00 0c  "hata-satiri\n"
```

bayt 0 akış türü, 1-3 dolgu, 4-7 **büyük-uçlu** uzunluk. Uzunluk telden
geldiği için kare tek seferde tamponlanmıyor: sabit 32 KiB'lik tampondan
parçalanarak akıtılıyor. Aksi hâlde bozuk bir daemon AYRICALIKLI süreçte
4 GiB ayırtabilirdi.

---

## K-043 — Test, kurduğu bağımlılığın DOĞRU İÇERİĞİ sunduğunu doğrulamalı

Derleme E2E testi kendi git sunucusunu kuruyor. İlk hâli iki kestirme
yapıyordu: git'in **varsayılan portunu** (9418) kullanmak ve `cmd.Start()`
başarılı dönünce daemon'ı çalışıyor saymak.

İkisi birlikte şunu üretti: makinede önceki ölçümlerden kalmış bir git
daemon aynı portu tutuyordu. Yeni daemon başladı, "address already in
use" ile öldü — ama `Start()` bunu görmez, çünkü süreç gerçekten
başlamıştı. Test sessizce **eski** daemon'a bağlandı ve kendi yazdığı
Dockerfile yerine **bambaşka bir deponun** içeriğini derledi.

Test kırmızı oldu, ama doğru sebeple değil: yalnızca çıktı beklenen izi
taşımadığı için. İçerik tesadüfen uyuşsaydı **yeşil geçecek ve hiçbir şey
kanıtlamayacaktı.**

**Düzeltme:** port işletim sisteminden isteniyor (`127.0.0.1:0`) ve
daemon'ın **bizim depomuzu** yayınladığı `git ls-remote` ile doğrulanana
kadar teste başlanmıyor.

**Kural:** bir test kendi kurduğu bağımlılığı kullanacaksa, "başlattım"
kabul ölçütü değildir. Ölçüt, o bağımlılığın **beklenen içeriği
sunduğunun** gözlenmesidir. Aynı sınıf K-039'da systemd birimi için
("kurulumdan sonra active" yetmedi, yeniden başlatma gerekti) ve K-041'de
atlanan testler için görülmüştü.

### Mutasyon sınaması bir boşluk daha buldu

`ContainerLogs` tekil eşleşme kontrolü (`len(matches) != 1`) `< 1` yapıldı
ve test YİNE geçti. Sebep: iki eşleşmeli durumda çağrı gerçekten hata
döndürüyordu — ama çokluk kontrolünden değil, sahte daemon'ın günlük
biçiminde olmayan gövdesinden. Test **doğru sonucu yanlış sebeple**
geçiyordu.

`if err == nil { t.Error }` zayıf bir iddiadır: herhangi bir hata onu
tatmin eder. Ayırt edici ölçüt davranışsal olmalıydı — istek **tele hiç
çıkmamalı**. Kontrol o hâle getirildi ve mutasyon yakalandı (11/11).

### Aynı sınıfın üçüncü örneği: ARTIK KALMIŞ duruma yaslanmak

Günlük E2E testi konteyneri oluşturup başlatıyor ama ağı kurmuyordu.
Geliştirme sunucusunda **geçti** — `panely-e2etest` ağı önceki
koşulardan kalmıştı. CI'da taze bir runner'da düştü:

```
ContainerStart: HTTP 404: failed to set up container networking:
                network panely-e2etest not found
```

Dosya adı sırası (`build_e2e_test.go` < `e2e_test.go`) bu testi, ağı
kuran yaşam döngüsü testinden **önce** koşturuyor. Yani test hiçbir zaman
kendi başına çalışmıyordu; yalnızca sıra ve artık durum sayesinde yeşildi.

Bu, "gerçek sunucuda koştu" ifadesinin **CI'da koşacak** anlamına
gelmediğinin doğrudan kanıtı: geliştirme sunucusu aylardır birikmiş
durum taşıyor, taze runner taşımıyor.

**Kural:** E2E testi kendi ön koşullarını **kendisi** kurmalı ve tam
temizlenmiş bir daemon'da koşturularak doğrulanmalı. Doğrulama böyle
yapıldı: tüm `panely/*` imajları ve ağları silindikten sonra 33 testin
tamamı yeşil.

---

## K-044 — `http.Client.Timeout` gövde okumasını da kapsıyor; akış uçları onunla ölür

Sürücü istemcisi şöyle kuruluyordu:

```go
http: &http.Client{
    // Akış uçları (logs, build) kendi bağlamlarıyla yönetilir; bu
    // zaman aşımı yalnızca istek/yanıt turları içindir.
    Timeout: 60 * time.Second,
    ...
}
```

Yorum **yanlıştı**. `http.Client.Timeout` bağlantı kurmayı, yönlendirmeleri
**ve gövdenin okunmasını** kapsar — akıp akmadığına bakmaz.

**Ölçüldü** (300 ms sınır, kare kare akan bir yanıt):

```
okunan bayt: 15, hata: context deadline exceeded
             (Client.Timeout or context cancellation while reading body)
```

Üç kare okundu, sonra akış öldü. 60 sn'lik sınır iki şeyi sessizce
bozardı:

- `panely logs -f` **her dakika kopardı**
- 60 sn'den uzun süren **hiçbir derleme başarılı olamazdı** — ki Faz 1'in
  var olma sebebi derleme yapmak. Arıza da kısmi görünmezdi: derleme
  yarıda kesileceği için `aux` karesi hiç gelmez ve K-042'nin pozitif
  ölçütü onu "başarısız" sayardı. Yani kullanıcı, düzgün bir derlemenin
  neden başarısız olduğunu gösteren hiçbir ipucu görmezdi.

### Çözüm

Sınır istemciden kaldırıldı, **akış olmayan** yollara bağlam üzerinden
kondu (`doJSON`, `negotiate`). Akış uçları (`ImageBuild`, `ContainerLogs`)
`do()`'yu doğrudan çağırıyor ve çağıranın bağlamıyla yönetiliyor —
istemci koparsa ctx zaten iptal olur.

Sınırın tamamen silinmesi **yanlış** olurdu: asılı kalan bir daemon
ayrıcalıklı süreci sonsuza kadar bekletirdi. İki taraf da teste bağlandı:
akış uzun sürebilmeli, akış olmayan çağrı sürememeli.

### Bu, yorumun andığı mekanizmanın gerçek olmaması sınıfının tekrarı

Aynı sınıf daha önce iki kez görüldü: `restrict` niteleyicisi ve
"redakte edilmiş" iddiası. Kural yine aynı: bir yorum bir mekanizmaya
dayanıyorsa, o mekanizmayı **yanlışlayacak** bir deney yazılmalı.

### Mutasyon sınaması testin KÖRLÜĞÜNÜ gösterdi

İlk regresyon testi `httptest`'in istemcisiyle kurulmuş bir `Client`
kullanıyordu. Blanket `Timeout` **geri konduğunda test yine geçti** —
çünkü hatanın yaşadığı yer `New()`'di ve test `New()`'i hiç çağırmıyordu.

Testin doğru şeyi ölçmesi için ayırt edici kontrol doğrudan oraya
bakmak zorundaydı:

```go
if to := New("/yok.sock", "/yok").http.Timeout; to != 0 { ... }
```

**Ders:** bir regresyon testi, hatanın YAŞADIĞI kod yolunu çalıştırdığını
kanıtlamalı. Aynı davranışı taklit eden bir kurulum üzerinden geçen test,
o kurulum hatalı olan yeri içermiyorsa hiçbir şey korumaz.

---

## K-045 — Bütçe kapsamı ÖLÇÜLDÜ: üretilen kod dışarıda, `pbconv` içeride

Faz 1 dilim 4a, panelyd tarafına dört yeni RPC ve iki tablo ekliyor. Kod
yazmadan önce yanıtlanması gereken soru şuydu: **api.proto'yu büyütmek
ayrıcalıklı yüzey bütçesini harcar mı?**

Soru boş değil. `internal/pb/panely/v1` **tek bir Go paketidir** ve hem
`api.pb.go` hem `exec.pb.go` oradadır; paket `cmd/panely-exec`'in içe
aktarma grafiğindedir. Cevap "evet" olsaydı, dört RPC ve beş mesaj
eklemek altı satırlık kalan bütçeyi ilk adımda bitirirdi ve çözüm yapısal
olurdu (`go_package` ayırmak) — yani RPC'ler yazıldıktan SONRA değil,
ÖNCE bilinmesi gereken bir şey.

### Ölçüm

`scripts/check-exec-surface.sh` satır 192-199, `internal/pb/*` ile
başlayan her dizinde `continue` ediyor. Doğrulandı:

```
go list -deps ./cmd/panely-exec | grep panely/  →  12 modül-içi paket
scripts/check-exec-surface.sh                   →  "11 paket"
```

Fark tam olarak `internal/pb/panely/v1`. Ampirik olarak da doğrulandı:
api.proto'ya mesajlar ve RPC'ler eklendi, `buf generate` koşuldu, sayaç
**2494'te kaldı**.

### Asıl tuzak proto değil, `internal/pbconv`

`pbconv` (116 kod satırı) `internal/pb/` ALTINDA DEĞİL, yani **bütçeye
yazılıyor** — ve üç tarafın hepsi onu içe aktarıyor:

| dosya | taraf |
|---|---|
| `internal/exec/server.go` | ayrıcalıklı |
| `internal/execclient/client.go` | daemon |
| `internal/api/server.go` | daemon |

Ortak adı ("dönüşümler burada") oraya yeni dönüştürücü koymayı doğal
gösteriyor. App/release dönüştürücüleri oraya konsaydı, root süreçle
hiçbir ilgisi olmayan kod root bütçesinden harcanırdı.

**Kural:** yalnızca panelyd'nin kullandığı dönüşümler `internal/api`
içinde kalır. Bu dilimin dönüştürücüleri `internal/api/apps.go`'da.

### Bu dilimin bütçeye maliyeti: 3 satır (2494 → 2497)

Tek kalem: `internal/exec/container.go`, imaj kimliğini panelyd'ye
gönderen üç satır (bkz. K-046). Sınıra DOKUNULMADI; K-040'ın freni bu
yüzden devreye girmedi.

⚠ **2497/2500 — 3 satır kaldı.** Dilim 4b'nin ilk kararı bu yüzden
"Caddy'ye kim konuşuyor" olmalı: executor üzerinden gitmek bütçeyi kesin
olarak aşar ve K-040 gereği yazılı gerekçe ister.

---

## K-046 — Başarının kanıtı KATMAN ATLAYAMAZ: `image_id` akışa eklendi

Dilim 3, Docker'ın klasik derleyicisinde başarının ölçütünün pozitif
`aux` karesi olduğunu saptadı (K-042) ve executor bunu doğru uyguladı.
Ama kimlik **yalnızca executor'ın kendi denetim günlüğüne** yazılıyordu;
`ImageBuildResponse` sadece `data` ve `is_stderr` taşıyordu.

Yani panelyd'nin elindeki tek ölçüt "akış hatasız bitti"ydi — **olumsuzun
yokluğu**, tam olarak K-042'nin reddettiği şey.

### Eksik, sözleşmeyi KULLANMAYA çalışınca ortaya çıktı

Kontrol düzlemi şeması (göç 0002) imaj kimliği olmayan bir `BUILT`
satırını kabul etmiyor:

```sql
CHECK (status != 2 OR image_id != '')
```

panelyd bir sürümü mühürlemeye kalkınca kimliğin hiç gelmediği görüldü.
Şema, eksik bir sözleşmeyi ilk kullanımda görünür kıldı — kısıtı
veritabanına koymanın beklenmedik getirisi.

### Çözüm ve maliyeti

`ImageBuildResponse.image_id` eklendi; yalnızca SON mesajda ve yalnızca
başarıda dolu. Executor tarafındaki değişiklik üç satır:

```go
if imageID != "" {
    params["image_id"] = imageID
    if opErr == nil {
        opErr = stream.Send(&panelyv1.ImageBuildResponse{ImageId: imageID})
    }
}
```

Gönderim başarısız olursa `opErr` doluyor ve kayıt FAILURE yazıyor. Yön
doğru: panelyd kimliği öğrenmediyse sürümü mühürleyemez, dolayısıyla
sistem açısından derleme teslim edilmemiştir.

### Aynı ölçüt ÜÇ katmanda tekrarlanıyor

| katman | pozitif kanıt |
|---|---|
| dockerdrv | Docker'ın `aux` karesi |
| execclient → api | `ImageBuildResponse.image_id` |
| api → istemci | son mesaj `DeploySucceeded` |

Üçü de "hata görmedim" değil, "kanıtı gördüm" diyor. Tekrar israf değil:
bir katman sessizce gevşerse diğerleri yakalar, ve her katmanın kendi
testi var.

---

## K-047 — panelyd ağa çıkamaz; dal→commit çözümü İSTEMCİDE

`deploy/systemd/panelyd.service` satır 92:

```
RestrictAddressFamilies=AF_UNIX
```

panelyd **TCP soketi açamaz**. Bu, uygulama modelinin şeklini belirledi:
`git ls-remote` de HTTPS de mümkün değil, dolayısıyla "hangi commit"
sorusunu daemon yanıtlayamaz.

### Sonuç: `Deploy` TAM 40 haneli sha alır

Çözümü iş istasyonundaki istemci yapıyor (`cmd/panely/gitref.go`), git'in
smart-HTTP keşif ucuyla. `git` ikilisine kabuk çağrısı YOK: iş
istasyonunda git kurulu olmayabilir ve bir alt sürece dal adı geçirmek,
projenin baştan beri kaçındığı serbest-argv sınıfını istemci tarafında
geri getirirdi. Dal adı burada bir sorgu parametresi bile değil; yalnızca
yanıtta ARANAN bir dize.

Model de zaten bunu istiyor: uygulama bir DALA bakar (hareket eder),
sürüm bir COMMIT'tir (donmuştur). Bu yüzden `AppSpec` `git_branch`,
`GitSource` `commit_sha` taşıyor ve ikisi aynı mesaj değil.

### Kısıt ÖLÇÜLDÜ, birim dosyasından okunmadı

Bir `RestrictAddressFamilies=` satırının orada YAZMASI, çekirdeğin onu
zorladığını kanıtlamaz. Gerçek sunucuda A/B (aynı kullanıcı, tek fark
kısıt):

| koşum | TCP bağlantısı (`/dev/tcp/github.com/443`) |
|---|---|
| A — kısıt YOK | `exit=0` (bağlandı) |
| B — `RestrictAddressFamilies=AF_UNIX` | `exit=1` (engellendi) |
| C — B ile aynı, unix soketi | erişilebilir |

C satırı önemli: kısıt yalnızca ağı kesiyor, daemon'ın kendi soketini
değil. Yani "panelyd ağa çıkamaz ama işini yapabilir" ölçülmüş bir olgu.

### Bu bir eksiklik değil, ölçülebilir en-az-yetki

Faz 4'ün webhook akışı da bunu bozmuyor: GitHub'ın yükü zaten commit
sha'sını taşıyor. Yani daemon'ın ağa çıkması için bilinen bir gerekçe
kalmıyor.

⚠ **Dilim 4b bunu değiştirmek zorunda kalacak.** Sağlık denetçisi
konteynerlere HTTP yoklaması atacak; birimin kendi yorumu bunu zaten
yazıyor ("Faz 1'de … AF_INET AF_INET6 eklenecek"). O an, gevşetmenin
gerekçesi ayrıca yazılmalı — Caddy'nin admin ucu unix soketi olduğu için
gevşetmenin TEK sebebi sağlık yoklamasıdır.

---

## K-048 — Doğrulama kopyası: ne zaman kabul edilir

Daemon, uygulama tanımını `internal/api/appvalidate.go`'da doğruluyor ve
aynı desenler executor'ın doğrulayıcılarında da var. Dilim 3'te
`ImageTag`'in kopyası tam da "iki tanım" gerekçesiyle SİLİNMİŞTİ. İkisi
neden farklı?

### Ayırt edici soru: sapma NE ÜRETİR?

| kopya | sapmanın sonucu |
|---|---|
| `ImageTag` (silindi) | derleme bir etiketle, konteyner başka etiketle → **sessiz çalışma-zamanı uyuşmazlığı** |
| doğrulayıcı (korundu) | biri daha katı → **istek reddedilir** |

Doğrulayıcıda sapma her iki yönde de yalnızca redde yol açıyor; hiçbir
yönde bir kaçış üretmiyor. Ret gürültülüdür ve hemen görülür.

Kopyanın karşılığında alınan şey gerçek: `app create` anında hatalı bir
tanım yakalanıyor. Kopya olmasaydı hata ancak ilk `deploy`'da, executor
tarafında görünürdü.

### Politika ASLA kopyalanmıyor

Daemon "bu bir host adına benziyor mu" diyor; **izinli host listesini
bilmiyor ve bilmemeli**. Liste executor'ın `-allow-git-host` bayrağında
ve bir işletme kararı: ele geçirilmiş bir panelyd ona ekleme yapamamalı.

Kopyalanan şey **karakter kümesi**, kopyalanmayan şey **politika**.

Aynı ayrım göç 0002'deki CHECK'ler için de geçerli — orası ÜÇÜNCÜ katman
ve bazı kısıtlar (`CHECK (status != 2 OR image_id != '')`) yalnızca orada
zorlanabiliyor: uygulama katmanındaki bir hata bile o satırı yazamaz.

---

## K-049 — "active" ikilinin değiştiğini KANITLAMAZ

Dilim 4a'yı gerçek sunucuda koşturmadan önce yeni ikililer kuruldu. Kurulum
betiği `/usr/local/bin` altına yazdı, `systemctl restart` koştu ve şunu
raporladı:

```
== sonra: durum ==
active
active
```

Journal da temizdi: "daemon hazır", hata yok. **Hiçbir şey değişmemişti.**
Birimler `/usr/local/lib/panely/` altını çalıştırıyor:

```
ExecStart=/usr/local/lib/panely/panelyd \
```

Yani eski ikili çalışmaya devam ediyordu ve göç 0002 hiç uygulanmadı.

### Arıza NASIL yakalandı

Yeşil sinyallerle değil, **beklenen bir sonucun yokluğuyla**: yeni tabloların
(`apps`, `releases`) var olması gerekiyordu, yoktular. Kurulumun kendisine
bakan hiçbir kontrol bunu göremezdi — üç sinyal de (exit 0, `is-active`,
temiz journal) doğruydu ve hepsi yanlış soruyu yanıtlıyordu.

Kodun sağlam olduğu ayrıca ölçüldü: aynı göç mantığı sunucu
veritabanının bir KOPYASINA karşı koşturulunca tabloları sorunsuz yarattı.
Yani sorun kodda değil, **değiştirdiğimizi sandığımız dosyadaydı**.

### Kural

Kurulum betiği hedefi TAHMİN ETMEZ, birimden OKUR; ve sonucu ÇALIŞAN
SÜREÇTEN doğrular, kurduğu yoldan değil:

```bash
DEST=$(systemctl cat panelyd | sed -n 's|^ExecStart=\(.*\)/panelyd .*|\1|p' | head -1)
...
pid=$(pgrep -x panelyd)
md5sum "$(readlink /proc/$pid/exe)" "/tmp/panelyd"
```

İki md5 eşitse ve `readlink` beklenen yolu gösteriyorsa, çalışan şey
gerçekten kurduğumuz şeydir. Bu, "servis active" ile
"servis DOĞRU İKİLİYİ çalıştırıyor" arasındaki farkı kapatan tek kontrol.

⚠ **Dilim 4b bunu devralıyor.** `internal/bootstrap/install.sh`'a Caddy
eklenecek ve Hetzner kutusu ZATEN bootstrap'lanmış durumda: yani betik
mevcut kuruluma karşı yeniden koşturulabilir olmalı ve sonucu yine
çalışan süreçten doğrulanmalı.

Aynı ailenin üçüncü örneği: "kurulumdan sonra active" kabul ölçütü değil
(systemd birimi yeniden başlatmayı geçmeli), garanti ortamda `t.Skip`
yasak, ve şimdi bu.

---

## K-050 — Caddy'ye panelyd konuşur; yetkinin sınırı BINARY'de çizildi

> ⚠ K-143 ile yerine geçildi: daemon artık Caddy'nin ham admin soketine
> konuşmuyor; ayrı kullanıcıdaki tipli `kadran-proxy` aracısı sabit
> yapılandırmayı üretiyor. Aşağısı tarihsel kayıttır.

Dilim 4b'nin ilk sorusu "Caddy admin soketine kim konuşuyor"du. İki aday
vardı: panelyd doğrudan (bütçe maliyeti yok) veya executor üzerinden
(şema beyaz listesi, ama bütçeyi kesin aşar — 2497/2500).

Soru kod yazmadan ÖLÇÜLDÜ ve ölçüm ikisini de değiştirdi.

### Ölçüm 1 — dosya izinleri zaten bir sınır çiziyor

| kullanıcı | exec.sock | api.sock |
|---|---|---|
| `nobody` (≈ caddy) | ENGELLENDİ | ENGELLENDİ |
| `panely` | bağlandı | bağlandı |

Yani "ele geçirilmiş panelyd, Caddy'ye `reverse_proxy unix//…/exec.sock`
yazıp executor'ı internete açar" senaryosu, Caddy `panely` grubuna
girmediği sürece **dosya sistemi tarafından** kapalı.

### Ölçüm 2 — asıl tehdit başkaydı: TLS özel anahtarı

Stok Caddy'ye admin soketinden şu yüklendi:

```json
{"handler":"file_server","root":"/var/lib/caddy/.local/share/caddy","browse":{}}
```

ve o dizindeki dosya **düz HTTP üzerinden servis edildi**. Orada alan
adlarının TLS özel anahtarları durur.

Yani stok Caddy ile "panelyd ters vekili yapılandırabilir" yetkisi,
sessizce "panelyd ele geçirilirse alan adının özel anahtarı KALICI olarak
çalınabilir" demek oluyordu. Ele geçirilmiş bir panelyd zaten hangi
sürümün aktif olduğuna karar veriyor (yani alan adında istediği içeriği
servis edebiliyor); anahtarın çalınabilmesi bunun ÜSTÜNE eklenen ve
sunucu kurtarıldıktan sonra da süren gerçek bir delta.

⚠ Bu ölçümün ilk iki denemesi YANLIŞ "güvenli" raporladı — bkz. K-051.

### Karşı önlem olarak "veri dizinini kısıtla" ÇALIŞMIYOR

`file_server` dosyayı Caddy'nin KENDİ kimliğiyle okuyor: aynı süreç,
aynı uid. Süreç içinde sınır yok. systemd sertleştirmesi de yardım etmez,
çünkü Caddy o dizini okuyabilmek zorunda.

### Çözüm: sınır BINARY'de

`build/caddy` — Caddy'nin yalnızca gereken modülleriyle derlenmiş hâli.
`file_server`, `templates` ve `caddyfs` **binary'de hiç yok**.
Doğrulanan değil, TEMSİL EDİLEMEYEN bir yetenek; exec.proto'daki "host
yolu kabul EDİLMEZ, hiç alınmaz" kararının aynısı.

Bedava değildi ama zaten gerekiyordu: Ubuntu'nun Caddy'si 2.6.2 (Kasım
2022) ve admin soketinin modunu ayarlayamıyor (`|0660` sözdizimi 2.7'de
geldi), Faz 2'nin `caddy-dns/cloudflare` eklentisi de özel derleme
istiyor. xcaddy tek başına yetmezdi: o yalnızca modül EKLEYEBİLİYOR,
ÇIKARMAK için özel bir main.go şart.

Ayrı bir Go modülü (`build/caddy/go.mod`): Caddy'nin bağımlılık ağacı
panely'nin go.mod'unu ve `go test ./...` süresini şişirmesin.

### Soket sahipliği: üyelik DEĞİL, grup sahipliği

Caddy soketi kendisi yaratırsa grup olarak kendi birincil grubunu
kullanıyor — ölçüldü: `srw-rw---- caddy:caddy`, panely bağlanamıyor.
(Unix soketine bağlanmak YAZMA izni ister.)

Çözüm systemd soket aktivasyonu: soketi systemd yaratıyor
(`SocketUser=caddy SocketGroup=panely SocketMode=0660`), Caddy `fd/3`
olarak devralıyor. Caddy `panely` grubuna GİRMİYOR; yalnızca soketin
grup sahibi panely.

Değerlendirilen alternatif `ExecStartPost` ile root'un `chgrp` yapmasıydı;
çalışıyor ama doğru izinler Caddy başladıktan SONRA oturuyor ve kurulum
bir zamanlama yarışına bağlanıyor. Soket aktivasyonunda pencere yok.

⚠ `.socket` birimi varsayılan olarak aynı adlı `.service`'i tetikliyor;
`Service=caddy.service` satırı olmadan birim hiç başlamıyor (ölçüldü).

### Nihai tasarımın ölçümü (altısı birlikte)

| # | özellik | sonuç |
|---|---|---|
| 1 | soket `caddy:panely` 0660 | ✓ |
| 2 | caddy `panely` grubunda DEĞİL | ✓ |
| 3 | panely admin API'ye ulaşıyor | ✓ |
| 4 | caddy exec.sock'a ulaşAMIYOR | ✓ |
| 5 | `file_server` yapılandırması REDDEDİLİYOR | ✓ HTTP 400 |
| 6 | `reverse_proxy` ÇALIŞIYOR | ✓ |

6. satır olmadan ölçüm hiçbir şey kanıtlamazdı: her yapılandırmayı
reddeden bozuk bir binary de 5.'i geçerdi.

### Kalan yüzey (açıkça yazılıyor)

Kapatılan şey kalıcı anahtar hırsızlığıydı. Kapatılmayan şey `dial`
hedefinin serbest olması — ve bu, ilk yazdığımdan DAHA GENİŞ:

> ⚠ İlk hâli "panelyd zaten trafiği istediği yere yönlendirebiliyordu"
> diyordu. Yanlış. Önceden yönlendirebildiği şey KENDİ YÖNETTİĞİ
> KONTEYNERLERDİ; Caddy admin erişimiyle `dial` alanına herhangi bir
> adres yazabiliyor — `127.0.0.1:<herhangi bir port>` dahil.
>
> Yani host'ta yerel çağıranlara güvenen bir servis çalışıyorsa, Caddy
> ona açılan public bir köprü hâline gelir. Bugün hostta öyle bir servis
> yok (kontrol düzlemi unix soketlerinde ve onlara Caddy erişemiyor —
> ölçüldü), bu yüzden acil değil. Ama denklik iddiası fazlaydı ve
> düzeltiliyor.

**Yükümlülük (dilim 4b, `internal/proxydrv`):** `dial` alanı çağırandan
ALINMAZ; Panely'nin yönettiği konteyner adreslerinden KURULUR. Aynı
desen ContainerCreate'te imaj alanının olmamasıyla aynı:

	"Serbest bir tutamaç, hostta çalışan HERHANGİ bir şeye işaretçidir."

### İkinci yükümlülük: yükledikten sonra GERİ OKU

`POST /load` 200 dönmesi, canlı yapılandırmanın gönderdiğimiz şey olduğunu
kanıtlamaz. Admin soketine `panely` olarak (veya root olarak) çalışan
başka bir süreç de yazabilir ve kontrol düzlemi bunu göremez; o zaman
SQLite'taki "gerçeğin kaynağı" canlı olmayan bir şeyi tarif eder.

proxydrv, yüklemeden sonra `GET /config/` ile geri okuyup gönderdiğiyle
karşılaştırmalı. Bu, `aux` → `image_id` → `DeploySucceeded` zincirinin
ters vekildeki karşılığı: "hata almadım" değil, "istediğim durumu
doğruladım".

`build/caddy/main.go`'daki dışlama listesi bir "yapılacaklar" değil
GÜVENLİK SINIRIDIR; oraya modül eklemeden önce yukarıdaki ölçüm
tekrarlanmalı.

---

## K-051 — Bir güvenlik ölçümü, ÖLÇEBİLDİĞİNİ kanıtlamadan sonuç vermemeli

K-050'nin sızdırma testi **üç kez** koştu ve ilk ikisi YANLIŞ "güvenli"
raporladı:

| deneme | gerçekte olan | betiğin dediği |
|---|---|---|
| 1 | Caddy hiç başlamamıştı (`bind: permission denied`) | "✓ SIZDIRILAMIYOR" |
| 2 | `/load` 403 aldı, sonra Caddy düştü; istek HTTP 000 | "✓ REDDEDILDI" |
| 3 | gerçekten ölçüldü | ⚠ SIZDIRILABILIYOR |

Her iki yanlış geçişte de mekanizma aynı: **cevapsızlık istenen cevap
sayıldı**. Boş gövde "anahtar servis edilmedi" gibi, HTTP 000 "yapılandırma
reddedildi" gibi okundu.

Bu, bu oturumda görülen diğer iki örnekle aynı aile:
`panelyd -version` boş çıktı verdi (dosya yoktu, `|| true` yuttu) ve
`os._exit()` stdio tamponunu boşaltmadığı için alt süreçlerin çıktısı hiç
görünmedi. Üçünde de "hiçbir şey duymadım" → "sorun yok".

**Why:** Bir güvenlik kontrolünde bu yön ÖLÜMCÜL. Sıradan bir testte
yanlış negatif zaman kaybettirir; güvenlik ölçümünde açık bir deliği
kapalı ilan ettirir.

**How to apply:** Ölçüm betiği, sonucu raporlamadan önce ÖLÇEBİLDİĞİNİ
kanıtlamalı:

```bash
require_live() {
    code=$(curl -s -o /dev/null -w "%{http_code}" ... /config/)
    [ "$code" = "200" ] || { echo "OLCUM GECERSIZ"; exit 1; }
}
```

Ve sonuç kodları AÇIKÇA ayrılmalı — `case` ile 200/400/diğer; "200
değilse reddedilmiştir" varsayımı tam olarak yukarıdaki 2. satırdır.

Ayrıca her güvenlik ölçümünün bir KARŞI KONTROLÜ olmalı: "tehdit
kapandı" ölçümünün yanında "sistem hâlâ işini yapıyor" ölçümü. K-050'de
bu 6. satır; onsuz bozuk bir binary de güvenli görünürdü.

---

## K-052 — Doğrulanan yapılandırma ile GÖNDERİLEN yapılandırma aynı olmalı

K-050'nin altı ölçümü geçti — ama **elle kurulmuş bir durum üzerinde**.
Beş ayrı probe betiği sırayla `/etc/tmpfiles.d/`, birim drop-in'leri ve
`/etc/caddy/config.json` yazmıştı; hiçbiri repoda yoktu.

Bu, K-049'un bir üst seviyesi. Orada "servis active ama ikili eski"ydi;
burada "ölçüm geçti ama ölçülen artefakt gönderilecek olan değil".

### Ölçüm: iki gerçek boşluk

`enable` edilmemişti — yalnızca `start`. Repo artefaktları kurulurken
çıktı bunu gösterdi:

```
Created symlink /etc/systemd/system/sockets.target.wants/caddy-admin.socket → …
```

Yani ilk yeniden başlatmada soket hiç yaratılmayacak ve Caddy `fd/3`
üzerinde `getsockopt: socket operation on non-socket` ile ölecekti.

`/etc/caddy/config.json` de yalnızca bir probe betiğinin ürünüydü. İçindeki
`"origins": ["localhost"]` **taşıyıcı bir alan**: onsuz panelyd'nin her
`POST /load` isteği HTTP 403 "host not allowed" alıyor (ölçüldü).

### Kabul ölçütü: YENİDEN BAŞLATMA

Artefaktlar repoya alındı (`deploy/caddy/config.json`,
`deploy/systemd/panely-caddy-tmpfiles.conf`), sunucuya onlar kuruldu,
elle kurulmuş durum SİLİNDİ ve makine yeniden başlatıldı.

Yeniden başlatma sonrası, kimse bir şeye dokunmadan:

| kontrol | sonuç |
|---|---|
| `caddy-admin.socket`, `caddy`, `panelyd`, `panely-exec` | dördü de `active` |
| `/run/caddy` | `drwxr-x--- caddy panely` (tmpfiles yeniden kurdu) |
| soket | `srw-rw---- caddy panely` |
| journal'da yeniden başlatma döngüsü | 0 |
| K-050'nin altı ölçümü | altısı da geçti |
| dilim 4a regresyonu (`panely deploy`) | r3 derlendi, çıkış 0 |

`/run` bir tmpfs; dizin yeniden başlatmayı geçmiyor ve `systemd-tmpfiles`
onu her açılışta yeniden kuruyor. Bu, elle `mkdir` ile kurulmuş bir
dizinin sessizce kaybolacağı anlamına geliyordu.

**Kural:** bir yapılandırma "doğrulandı" sayılmadan önce (1) repodaki
artefaktlardan kurulmuş, (2) yeniden başlatmayı geçmiş olmalı. Elle
biriktirilmiş durum üzerinde alınan ölçüm, o durumun kendisi hakkındadır
— gönderilecek olan hakkında değil.

---

## K-053 — Bütçe freni çalıştı: yükseltilmedi, KÜÇÜLTÜLDÜ

Ters vekil hostta çalışıyor ve konteynerler host portu yayınlamıyor;
Docker'ın gömülü DNS'i de yalnızca ağın içinden çözüyor. Dolayısıyla
panelyd'nin Caddy'ye verecek bir upstream adresi yok — `ManagedContainer`
adres taşımıyordu.

Eklemenin maliyeti ölçüldü: **~11 kod satırı** (dar `NetworkSettings`
yapısı + çıkarım + proto alanı). Bütçe 2497/2500'dü, yani **aşacaktı**.

### K-040'ın freni: önce küçültmeyi ara

Kural "sınır aşılamaz" değil; "yükseltmeden ÖNCE küçültme seçeneğinin
neden reddedildiği YAZILI olarak gerekçelendirilmeli". Arandı ve bulundu.

`internal/pbconv` her iki dönüşüm yönünü de taşıyordu ve
`cmd/panely-exec`'in içe aktarma grafiğindeydi. Ama ölçüldü:

```
executor   → yalnızca pbconv.AuditRecordsToProto   (kendi günlüğünü dışa yazar)
execclient → yalnızca pbconv.AuditRecordsFromProto (executor'ın yanıtını okur)
```

Çözümleme yönü — `AuditRecordFromProto`, `AuditRecordsFromProto`,
`outcomeFromProto`, `sourceFromProto` — **58 kod satırı** ve root süreçte
**hiç çalışmıyor**. Ayrıcalıklı binary'nin çalıştırmadığı kodu taşıması
için bir sebep yok: hem bütçeyi hem elle denetlenecek yüzeyi büyütüyordu.

`internal/execclient/auditconv.go`'ya taşındı (dışa aktarılmadan).

### Sonuç

| adım | bütçe |
|---|---|
| başlangıç | 2497 |
| pbconv çözümleme yönü taşındı | **2439** |
| `ip_address` eklendi | **2448** |

Sınıra **dokunulmadı**; boşluk 3 satırdan 52'ye çıktı.

### Eklenen alan neden yeni bir YETKİ değil

`ip_address` SALT OKUNUR ve zaten var olan salt okunur bir RPC'ye
ekleniyor. Ele geçirilmiş bir panelyd'ye yeni bir şey yaptırmıyor:
konteynerleri zaten listeleyebiliyordu ve Docker ağları hosttan zaten
erişilebilir. Öğrendiği şey "hangi adres", "neye izinli" değil.

Adresi **executor doldurur**, panelyd'den alınmaz — ve yalnızca
uygulamanın KENDİ ağındaki adres okunur. Konteyner başka bir ağa da
bağlıysa oradaki adres bilerek göz ardı ediliyor.

### Yan kazanç: testin yeri düzeldi

Gidiş-dönüş testleri artık `internal/execclient`'ta — iki yönün de
görünür olduğu tek yer. `pbconv` test dosyasız kaldı ama yönü sınanmıyor
değil: gidiş-dönüş testi `pbconv.AuditRecordsToProto`'yu çağırıyor.

### Bu, metriğin DÖRDÜNCÜ değişimi DEĞİL

K-040 "ölçtüğü şeye uyacak şekilde sürekli ayarlanan bir metrik, ölçmeyi
bırakır" diyordu. Burada metrik değişmedi — kapsam, birim ve sınır aynı.
Değişen şey ÖLÇÜLEN KOD: ayrıcalıklı grafikten oraya ait olmayan bir
parça çıkarıldı. Kural tam olarak bunu üretmek için yazılmıştı.

---

## K-054 — Geri okuma İKİ YÖNLÜ olmalı; tek yön, kontrolün var olma sebebini kaçırıyordu

K-050 panelyd'ye Caddy'nin admin soketini verdi ve karşılığında bir
yükümlülük yazdı: `POST /load` sonrası `GET /config/` ile geri oku, çünkü
"200 aldım" canlı yapılandırmanın benimki olduğunu kanıtlamaz.

Yazılan kod bu yükümlülüğü YARIM karşılıyordu. `verifyApplied`, yalnızca
*gönderdiğim her rota canlıda var mı* diye soruyordu. Canlıdaki FAZLA
rotalar hiç bakılmayan taraftaydı.

### Kaçırdığı iki durum

**1. Kontrolün var olma sebebi.** Yorumun kendisi "admin soketine yazan
başka bir süreç varsa" diyordu. Ama başka bir sürecin yazması, canlıda
benim göndermediğim bir rota BIRAKIR — ve tam da o taraf okunmuyordu.
Yani kod, yorumunun andığı mekanizmayı uygulamıyordu.

**2. Sessiz dağıtım hatası.** `POST /load` kök nesnenin tamamını
değiştiriyor. Dağıtılan uygulamadan üretilmiş bir yapılandırma, diğer
uygulamaların rotalarını siler. Tek yönlü karşılaştırmada "benim rotam
canlıda" der ve YEŞİL geçerdi; ikinci uygulama internetten düşmüş olurdu.

Ayrıca `if len(wantRoutes) == 0 { return nil }` kestirmesi en tehlikeli
durumda susuyordu: bütün rotaların KALDIRILMASI istendiği hâlde canlıda
durmaya devam etmesi.

### Neden yanlış alarm vermiyor — ÖLÇÜLDÜ

Çift yönlü karşılaştırmanın gerçek riski şuydu: Caddy otomatik HTTPS için
HTTP→HTTPS yönlendirme rotaları üretiyor. Bunları saklanan yapılandırmaya
geri YAZSAYDI, kontrol her yüklemede patlardı — ve yanlış alarm veren bir
kontrol kapatılmaya mahkûmdur.

Gerçek sunucuda, gerçek `panely-caddy` binary'siyle iki deney:

| deney | gönderilen | `GET /config/` dönen |
|---|---|---|
| `automatic_https.disable_certificates: true` | 1 rota | **1 rota**, ek alan yok |
| `automatic_https.disable: true` | 1 rota | **1 rota**, ek alan yok |

Caddy'de **saklanan yapılandırma** ile **sağlanmış çalışma zamanı durumu**
ayrı: `GET /config/` POST edileni döndürüyor, otomatik HTTPS
genişlemesinden sonraki hâli değil. Yani dönen yapıdaki her fark Caddy'nin
normalleştirmesi değil, başka bir yazarın izidir.

### Doğrulama

İki yeni test, düzeltmede yeşil ve **mutasyonda kırmızı**: `verifyApplied`
tek yönlü hâline geri döndürüldüğünde ikisi de düşüyor. Mutant DERLENDİ,
yani sonuç geçerli — derlenmeyen bir mutant "yakalandı" sayılmaz (K-043).

### Doğurduğu yükümlülük

Dağıtım akışı, yapılandırmayı **TÜM uygulamaların** aktif sürümlerinden
üretmek zorunda. Tek uygulamadan üretmek artık sessizce geçmiyor —
yükleme hata veriyor — ama doğru davranış zaten baştan buydu.

---

## K-055 — Ters vekil dağıtım paketine bağlanmıyor; birim de depodan geliyor

Önceki tasarım `apt install caddy` yapıp bir systemd drop-in ile
`ExecStart`'ı `panely-caddy`'ye çeviriyordu. Bırakıldı; yerine
`panely-caddy.service`, `panely-caddy-admin.socket`, tmpfiles kuralı ve
`caddy.json` **depodan** gidiyor.

### ÖNCE çürütülen gerekçe

Bırakma sebebi olarak akla ilk gelen şey şuydu: "paket güncellenirse
çalışan ikili stok Caddy'ye döner." Yazılmadı, çünkü **ölçüldü ve YANLIŞ
çıktı**:

```
ÖNCE : /usr/local/lib/panely/panely-caddy
apt-get install --reinstall -y caddy   → exit 0
SONRA: /usr/local/lib/panely/panely-caddy
```

Drop-in mekanizması sağlamdı; dpkg `/etc/systemd/system/` altına
dokunmuyor. Ölçülmeseydi bu, gerekçe diye yazılmış bir yanlış olurdu.

### Gerçek gerekçeler

1. **Taşınabilirlik.** `caddy`, Ubuntu'da `universe` bileşeninde
   (ölçüldü: `noble-updates/universe`), Debian'ın kendi depolarında ise
   hiç yok. `panely bootstrap` bir dağıtım paketinin varlığına bağlı
   olamaz.

2. **K-052.** Doğrulanan yapılandırmanın TAMAMI depoda olmalı. Devralınan
   birimin içeriği depoda değildi: dağıtım onu güncellediğinde
   doğruladığımız kurulum sessizce değişirdi.

3. **Paketin verdiği tek şey** bir kullanıcı, üç dizin ve ezdiğimiz bir
   birimdi. Çalıştırdığımız ikili zaten bizimki. Bu bir bağımlılık değil,
   tören — ve yanında hiç çalıştırmadığımız, dosya servis eden modüller
   içeren bir binary'yi diskte tutuyordu.

Yan kazanç: drop-in bir ALT DİZİN gerektiriyordu
(`caddy.service.d/10-panely.conf`), oysa bootstrap'ın tar üreticisi düz
bir `ad → yol` haritası kullanıyor. Kendi birimimizle bu sorun tamamen
ortadan kalktı.

### Kurulum artık K-050 SINIRINI ÖLÇÜYOR

En değerli parça bu. install.sh, kurduğu binary'ye `list-modules`
soruyor ve dosya servis eden bir modül bulursa **duruyor**. Sınır artık
yalnızca `build/caddy/main.go`'da iddia edilmiyor; kurulum anında,
çalıştırılacak ikilinin üzerinde ölçülüyor.

⚠ **Pozitif kontrol ÖNCE.** Doğrudan "file_server var mı" diye sormak,
binary hiç çalışmasa bile "yok" cevabı üretirdi — boş çıktıda grep hiçbir
şey bulmaz. Bu yüzden önce `http.handlers.reverse_proxy`'nin VARLIĞI
kanıtlanıyor; ancak ondan sonra yokluk iddiası anlam taşıyor. Sıra bir
testle zorlanıyor (`TestInstallScriptProvesTheModuleBoundaryWasMeasured`),
çünkü K-051 aynı hatayı üç kez üretti.

Gerçek sunucuda: **114 modül, dosya servisi 0, reverse_proxy var.**

### `--resume` KULLANILMIYOR — ve bunun bir bedeli var

Caddy `--resume` ile son API yapılandırmasını diskten geri yükler.
Kullanılsaydı Caddy'nin diski ile SQLite ayrı birer "gerçek" olurdu.
Model açık: gerçeğin kaynağı kontrol düzlemi, Caddy onun yansıması.

**Bedeli ölçüldü ve saklanmıyor.** Yeniden başlatmadan sonra:

```
ss -lntp | grep -E ':80 |:443 '   →  (boş)
```

Rota olmadığı için Caddy portları HİÇ DİNLEMİYOR. Yani bir çökme,
`systemctl restart` veya reboot sonrası bütün uygulama trafiği, panelyd
yapılandırmayı geri yükleyene kadar düşer.

**Doğurduğu yükümlülük:** panelyd açılışta — ve ters vekil yeniden
başladığında — Caddy'yi SQLite'tan UZLAŞTIRMAK ZORUNDA. Bu, dilim 4b'nin
dağıtım akışında karşılanıyor.

### Doğrulama: kurulum + REBOOT

Sunucudan `caddy` paketi purge edildi (ikili silindi, `:80` boşaldı),
sonra `panely bootstrap` sıfırdan koşturuldu — yani "paketi olmayan
makine" senaryosu gerçekten sınandı. Kurulum sonrası 13 kontrolün 13'ü
geçti.

Ardından **reboot**:

| kontrol | sonuç |
|---|---|
| dört birim de `active` **ve** `enabled` | ✓ |
| `/run/panely-caddy` (tmpfs) yeniden kuruldu, 750 panely-caddy:panely | ✓ |
| `admin.sock` 660 panely-caddy:panely | ✓ |
| çalışan imaj = kurulan binary (`/proc/<pid>/exe` md5) | ✓ |
| `NRestarts=0` — çökme döngüsü yok | ✓ |
| `panely` olarak `GET /config/` → **200** | ✓ |
| `panely-caddy` olarak `exec.sock` → erişemiyor | ✓ |

Son iki satır modelin can alıcı noktası: kontrol düzlemi ters vekili
yönetebiliyor, ters vekil ayrıcalıklı executor'ı GÖREMİYOR.

---

## K-056 — Özel depo kimliği RPC'den GEÇMEZ; bedeli beyaz listeyle sınırlandı

> ⚠ **BU KAYDIN SEÇTİĞİ MEKANİZMA ÇÜRÜTÜLDÜ — bkz. K-057.**
> "Hostta duran git kimlik bilgisini dockerd kullanır" iddiası gerçek
> sunucuda YANLIŞ çıktı: moby, git'i `HOME=/dev/null` +
> `GIT_CONFIG_NOSYSTEM=1` ile çalıştırıyor. Aşağıdaki *beyaz liste* yarısı
> geçerli ve doğrulandı; *kimlik bilgisi* yarısına göre iş yapmayın.

Kullanıcının üç Vercel projesi de ÖZEL depolarda ve Panely hiçbirini
derleyemiyordu. Ölçüldü, varsayılmadı:

```
panely: depo sorgusu 401 Unauthorized döndü (github.com/erkanrzgc/portfolio)
```

`BuildContextURL` düz `https://host/owner/repo.git#sha` üretiyor — kimlik
bilgisi taşımıyor ve sır kasası Faz 2'de.

### Kimlik bilgisi NEREDEN akmalı? — ölçüldü

Üç aday vardı: (a) token'ı RPC'den geçirmek, (b) istemcinin tarball
göndermesi, (c) hostta duran bir git kimlik bilgisini dockerd'nin
kullanması.

(c)'nin çalışıp çalışmadığı BİLİNMİYORDU. Gerçek token kullanmadan
ölçüldü: root'a *sahte* bir credential helper kuruldu ve çağrılıp
çağrılmadığına bakıldı.

```
=== KONTROL: düz git bu yardımcıya danışıyor mu? ===  EVET (2 kez)
=== ASIL ÖLÇÜM: dockerd uzak git bağlamını çekerken ===
  >>> dockerd YARDIMCIYI ÇAĞIRDI
      === cagrildi: get ===
      protocol=https
      host=github.com
      wwwauth[]=Basic realm="GitHub"
```

Kontrol grubu önce koşuldu: yardımcı düz `git` tarafından çağrılmasaydı,
dockerd'nin çağırmaması bir şey KANITLAMAZDI (K-051).

Seçilen yol (c). Kazandırdıkları: kimlik bilgisi RPC'den geçmiyor, proto
değişmiyor, ayrıcalıklı yüzey bütçesi kimlik için hiç artmıyor, ve token
kontrol düzlemine HİÇ girmiyor — operatör doğrudan hosta koyuyor.

### Bedeli: token'ın erişimi Panely'nin erişimi olur

Somut saldırı: `ImageBuild` çağırabilen biri `owner/repo`'yu kurbanın
özel deposuna çevirir.

⚠ Kurban deposunda Dockerfile OLMASI GEREKMEZ. `dockerfile_path` de
istekten geliyor ve derleme çıktısı `Deploy` üzerinden istemciye AYNEN
akıyor. Yani kaynak, hiçbir konteyner çalışmadan sızar. (İlk
değerlendirmede "Dockerfile'ı olmayan depo sızdırılamaz" diye
düşünülmüştü; YANLIŞTI.)

"İnce taneli token kullanın" yeterli bir cevap değil çünkü
DOĞRULANAMAZ: operatörün token'ı hangi depolara açtığını executor
göremez.

### Zorlanabilir yarı: depo beyaz listesi

`-allow-repo owner/repo,...` — executor'ın YAPILANDIRMASINDAN gelir,
istekten değil. `allowedGitHosts` ile aynı desen.

- **Harfe duyarsız**: GitHub/GitLab owner/repo'da harf ayrımı yapmıyor;
  duyarlı olsaydı kısıt tek harfle aşılırdı.
- **Bozuk girdi KAPALI tarafa düşer**: yazım hatası olan girdi hiçbir
  depoyla eşleşmez, derleme reddedilir. Sessizce fazla izin veren bir
  kısıt, hiç olmayan bir kısıttan kötüdür.
- **Boş liste = kısıt yok**: kimlik bilgisi yokken doğru davranış.

### Zorlanamayan yarı — ve neden gizlenmiyor

Executor "hostta kimlik bilgisi var mı" sorusunu GÜVENİLİR biçimde
yanıtlayamıyor: kimlik başka bir credential helper'da olabilir.
`.gitconfig` varlığına bakmak yanlış pozitif üretir ve başlamayı
reddetmek ağır bir yan etkidir.

Bu yüzden yapılamayan şey yapılıyormuş gibi gösterilmiyor. Yapılan:
durum GÖRÜNÜR kılınıyor — executor açılışta `depo_kisiti=YOK (kısıt
uygulanmıyor)` yazıyor. Operatörün göreceği tek satır bu.

### Bütçe

| adım | satır |
|---|---|
| başlangıç | 2448 |
| ilk (yapılandırmacı + tip'li) beyaz liste | 2478 |
| **sadeleştirilmiş hâli** | **2462** |
| doğrulamaya bağlanması + bayrak | **2479** |

İlk tasarım 30 satır yiyordu ve kalan işle sınırı zorluyordu; K-040'ın
freni uygulandı, tip ve yapılandırmacı atıldı, maliyet 14 satıra indi.
Sınıra DOKUNULMADI.

### Doğrulama

4 test; mutasyonda (kısıt etkisizleştirilince) ikisi KIRMIZI.

---

## K-057 — K-056 YANLIŞTI: dockerd host git kimliğini KULLANAMAZ

K-056, özel depoların "hostta duran bir git kimlik bilgisiyle"
derlenebileceğini söylüyordu ve bunu ölçtüğünü iddia ediyordu. **Yanlış.**
Gerçek sunucuda uçtan uca denendiğinde derleme şu hatayla öldü:

```
docker: HTTP 500: error fetching: fatal: could not read Username
for 'https://github.com': No such device or address
```

Token yerindeydi, doğruydu ve çalışıyordu — sorun oydu ki dockerd onu
okuyamıyor.

### Neden — ölçüldü, tahmin edilmedi

Derleme sırasında dockerd'nin başlattığı git süreci `/proc` üzerinden
yakalandı ve ortamı okundu:

```
git -c protocol.file.allow=never fetch origin -- 6c0b5548403f…
  ppid=1020 (dockerd)
  GIT_CONFIG_NOSYSTEM=1
  HOME=/dev/null
  GIT_PROTOCOL_FROM_USER=0
```

moby, git'i **kasten** hiçbir host yapılandırmasını okuyamayacak biçimde
çalıştırıyor:

| değişken | neyi kapatıyor |
|---|---|
| `HOME=/dev/null` | `~/.gitconfig`, `~/.git-credentials` |
| `GIT_CONFIG_NOSYSTEM=1` | `/etc/gitconfig` |

Yani kimlik bilgisinin **nerede durduğu önemli değil**. Bu bir
yapılandırma hatası değil, moby'nin sertleştirmesi; "doğru yere koymak"
diye bir çözüm yok.

Ara adımlar da ölçüldü ve hepsi elendi:

| deneme | sonuç |
|---|---|
| `git config --global` (root) | dockerd'de HOME yok → görünmez |
| `git config --system` (`/etc/gitconfig`) | dosya ad alanında GÖRÜNÜYOR ama `NOSYSTEM=1` okutmuyor |
| dockerd ortamını birebir taklit + düz git | ÇALIŞIYOR — yani engel ortamda değil, moby'nin eklediği üç değişkende |

### K-056'daki ölçüm neden yanıltıcıydı

K-056'da root'a sahte bir credential helper kurulmuş ve "dockerd
yardımcıyı ÇAĞIRDI" sonucuna varılmıştı. `HOME=/dev/null` +
`NOSYSTEM=1` altında bu **mümkün değil**. Gözlenen çağrı kontrol
grubundaki düz `git`'ten geliyordu ve dockerd'ye atfedildi.

Bu, K-051'in tarif ettiği hatanın ta kendisi — bu sefer kendi karar
kaydımızda. Ders güncelleniyor: **kontrol grubu ile asıl ölçümün
çıktıları ayırt edilebilir olmalı.** İkisi aynı kanala yazıyorsa,
kontrolün başarısı ölçümün başarısı gibi okunur. Ayırt edici olan şey
burada süreç soyağacıydı (`ppid`), çıktının kendisi değil.

### Neyi ETKİLEMİYOR

Depo beyaz listesi (K-056'nın diğer yarısı) geçerli ve gerçek sunucuda
DOĞRULANDI:

| depo | listede | sonuç |
|---|---|---|
| `erkanrzgc/portfolio` | ✓ | kapıdan geçti (`Internal`, kimlik hatası) |
| `erkanrzgc/panely` | ✗ | kapıda reddedildi (`InvalidArgument`) |

İki farklı hata kodu, kapının ayrım yaptığını gösteriyor — her şeyin
birden bozulmadığını.

Ayrıca K-056'nın tehdit modeli de artık geçersiz: dockerd host kimliğini
kullanamadığı için "token'ın gördüğü her özel depo sızdırılabilir"
saldırısı bu yolla KURULAMIYOR. Beyaz liste yine de duruyor: seçilecek
mekanizma kimliği bir biçimde derlemeye ulaştıracak ve kısıt o gün
gerekecek.

### Geriye kalan seçenekler (henüz seçilmedi)

| yol | kimlik nereden | bedeli |
|---|---|---|
| İstemci bağlamı yükler | iş istasyonundaki mevcut git kimliği | akış RPC'si; sunucu hiç token tutmaz |
| Executor kimliği okuyup URL'e gömer | host dosyası | token `/proc/<pid>/cmdline`'da görünür |
| BuildKit + secret | host dosyası | derleyici değişimi, K-042 yeniden ölçülmeli |
| Faz 2 kasasına ertele | kasa | özel depo desteği gecikir |

Karar verilene kadar hostta duran token **atıl**: dockerd onu
kullanamıyor, executor git çalıştırmıyor. Yani ne fayda ne risk
üretiyor.

---

## K-058 — Tek sunucu iki port dinleyince site ŞİFRESİZ servis ediliyordu

Faz 1'in 2. kabul ölçütü ilk kez gerçek alan adıyla koşuldu ve GEÇTİ:

```
issuer  = C=US, O=Let's Encrypt, CN=YE1
subject = CN=panely.erkanrzgc.dev
```

Ama aynı ölçüm bir kusur ortaya çıkardı: `http://` aynı içeriği **308
yerine 200 ile, şifresiz** veriyordu.

### Sebep

Ürettiğimiz Caddy yapılandırmasında tek bir sunucu hem `:80` hem `:443`
dinliyordu. Caddy bu durumda o sunucu için otomatik HTTP→HTTPS
yönlendirmesi EKLEMEZ — aynı sunucu iki portu da servis ettiği için
rotalar düz HTTP üzerinde de eşleşir.

Yani "otomatik HTTPS açık" olması yetmiyordu; sertifika alınıyor,
HTTPS çalışıyor, ama düz metin yolu da açık kalıyordu. Bu, **yalnızca
gerçek bir alan adıyla dışarıdan ölçüldüğünde** görünür: `hello.localhost`
ile yapılan bütün önceki testler bu kusuru göremezdi, çünkü orada zaten
HTTPS'e bakılmıyordu.

### Düzeltme

Sunucu artık YALNIZCA HTTPS portunu dinliyor. Ölçüldü: Caddy bunun
üzerine kendi `:80` sunucusunu kuruyor (ayrı fd) ve o sunucu hem ACME
HTTP-01 doğrulamasını karşılıyor hem yönlendirmeyi yapıyor.

```
listen = [':443']                       (yapılandırma)
:443 users:(("panely-caddy",pid=768,fd=8))
:80  users:(("panely-caddy",pid=768,fd=14))   ← Caddy'nin kendi kurduğu
```

Düz portu bırakmak bir yetenek kaybı değil; tersine, elle üstlendiğimiz
bir işi Caddy'ye geri veriyor.

`http_port`/`https_port` alanları da uygulama düzeyine eklendi: sunucu
varsayılan dışı bir port dinlediğinde Caddy yönlendirme hedefini bu
alanlardan hesaplıyor. Boş bırakılsalardı 443 varsayılır ve yönlendirme
yanlış porta yapılırdı — üstelik SESSİZCE, çünkü HTTPS tarafı yine
çalışırdı.

### Doğrulama

| ölçüm | önce | sonra |
|---|---|---|
| `http://panely.erkanrzgc.dev/` | **200 (şifresiz)** | **308 → https** |
| `https://.../` | 200 | 200 |
| `https://.../privacy` | 200 | 200 |
| `https://.../yok-boyle` | 404 | 404 |
| sertifika vereni | Let's Encrypt | Let's Encrypt |

İki birim testi eklendi; ikisi de düzeltmeden önce KIRMIZI koştu.

### Ders

Bu kusur aylardır koddaydı ve bütün testler yeşildi. Görünür olması için
gereken tek şey **gerçek bir alan adında, dışarıdan, HTTP tarafına
bakmak**tı. `hello.localhost` yönlendirmeyi kanıtlıyordu ama TLS
davranışını hiç sınamıyordu — "trafik akıyor" ile "trafik doğru akıyor"
arasındaki fark burada.

---

## K-059 — Vekil, upstream'in sıkıştırmasını AÇIP düz metin gönderiyordu

Kullanıcı "çok yavaş açılıyor" dedi. Ölçüldü:

| | Panely | Vercel |
|---|---|---|
| JS paketi | **311.929 bayt** | 104.354 bayt |
| `Content-Encoding` | **yok** | `br` |
| toplam süre | ~8,5 sn (bir denemede 20 sn'de timeout) | ~2,6 sn |

### Sebep — katman katman ölçüldü

```
doğrudan nginx (konteyner)  → Content-Encoding: gzip     ✓
Caddy üzerinden             → content-length 311929, encoding YOK
```

Yani sıkıştırma upstream'de VARDI, vekilde kayboluyordu.

Caddy'nin vekil taşıyıcısı (Go `http.Transport`) upstream'den kendiliğinden
`Accept-Encoding: gzip` istiyor ve yanıtı ŞEFFAF biçimde açıyor. Üretilen
yapılandırmada `encode` işleyicisi olmadığı için Caddy açtığı gövdeyi düz
metin olarak gönderiyordu.

Bu tek bir uygulamanın sorunu değildi: **Panely'nin servis ettiği HER
uygulama sıkıştırmasız gidiyordu.** Uygulamanın kendi sunucusunda gzip
açık olması hiçbir şey değiştirmiyor — bu, "uygulama doğru yapılandırılmış"
diye bakıp geçilecek bir kusur değil, vekilin kusuru.

### Düzeltme

Her rotanın işleyici zincirine `encode` eklendi, **reverse_proxy'den ÖNCE**.
Sıra taşıyıcı: sonra gelseydi hiç çalışmazdı, çünkü vekil yanıtı çoktan
yazmış olurdu.

Kodlayıcılar `zstd` ve `gzip` ile sınırlı. brotli YOK: stok Caddy'de
bulunmuyor, eklenti gerektiriyor. Sınırın gerçekliği ölçüldü —
`panely-caddy list-modules` → `http.encoders.gzip`, `http.encoders.zstd`,
`http.handlers.encode`. Olmayan bir kodlayıcı istenseydi Caddy
yapılandırmanın TAMAMINI reddeder ve o an canlı olan bütün rotalar
düşerdi; test bu sınırı sabitliyor.

### Doğrulama

| | önce | sonra | Vercel (CDN) |
|---|---|---|---|
| boyut | 311.929 | **105.822** (zstd) | 104.354 (br) |
| toplam | ~8,5 sn | **1,0–2,0 sn** | 0,6–0,9 sn |

Kalan fark yapısal ve kapatılamaz: Vercel küresel bir CDN kenarından,
Panely Nürnberg'deki TEK bir VPS'ten servis ediyor. TCP el sıkışması
0,67 sn'ye karşı 0,21 sn — bu mesafenin kendisi.

### Ders

Kusur, uygulamayı doğru yapılandırmakla gizlendi: nginx gzip'i açıktı ve
konteynere doğrudan bakan herkes "sıkıştırma çalışıyor" görürdü.
Görünmesi için ölçümün İSTEMCİNİN durduğu yerden yapılması gerekiyordu.
Ara katman, doğru yapılandırılmış iki ucun arasında sessizce bir özelliği
düşürebiliyor.

---

## K-060 — Sağlık kapısı: yoklama panelyd'de, çit systemd'de

Kapı bugüne kadar konteynerin **çalıştığını** ölçüyordu, uygulamanın
**cevap verdiğini** değil. Açılan ama 500 dönen bir uygulama — bozuk bir
commit'in en yaygın hâli — kapıdan geçip canlıya alınırdı. Faz 1'in 4.
kabul ölçütü tam olarak bunu yasaklıyor.

### Yoklama neden panelyd'de, executor'da değil?

| | panelyd | panely-exec |
|---|---|---|
| yetki | uid 999, yeteneksiz | **root**, Docker soketi |
| bütçe | yok | **2479/2500 satır** |

Bir HTTP istemcisi (`net/http` + `net/url` + bağımlılıkları) ayrıcalıklı
bütçeyi tek başına patlatırdı; kalan boşluk 21 satır. Ama asıl gerekçe
bütçe değil **geri alınabilirlik**: yetkisiz bir sürece ağ vermek
`IPAddressAllow` ile çitlenebilir ve istenirse geri alınır; ayrıcalıklı
bir binary'ye eklenen satırlar orada kalır.

### Çit

```
RestrictAddressFamilies=AF_UNIX AF_INET     # AF_INET6 kasten yok
IPAddressDeny=any
IPAddressAllow=172.16.0.0/12
```

Aralık **ölçülerek** seçildi, tahmin edilerek değil:

```
panely-web        172.18.0.0/16
panely-pfprobe    172.19.0.0/16
panely-portfolio  172.20.0.0/16
```

Docker'ın varsayılan yerel havuzu 172.17–172.31 aralığında; hepsi
`172.16.0.0/12` içinde.

**192.168.0.0/16 KASTEN açılmadı.** Docker o havuzu ancak 172.x tükendiğinde
(≈15 ağ) kullanır. Açsaydık panelyd, kalıcı sunucunun (Legion) **ev ağına**
erişebilirdi. Sınıra dayanılırsa yoklama `permission denied` ile düşer ve
dağıtım kapıda durur — sessiz değil, görünür bir arıza.

⚠ **Yükümlülük:** dockerd'nin adres havuzu `daemon.json` ile bu aralığa
sabitlenmeli. Yapılmadı; sınıra dayanmak bugün için uzak ama kalıcı çözüm bu.
(K-150 ile yapıldı: bootstrap dosya yoksa yazıyor, executor havuz dışı ağı
reddediyor.)

### Ölçüm — çit gerçekten ısırıyor mu?

Yoklayıcı, panelyd'nin **cgroup'una girerek** koşturuldu. systemd'nin
`IPAddressAllow` politikası bir BPF programıdır ve birimin cgroup'una
bağlıdır; aynı cgroup'a konan her süreç aynı filtreden geçer. Bu yüzden
ölçülen şey "aynı direktiflerle kurulmuş bir kopya" değil, **çalışan
birimin kendi politikası** (K-052).

| hedef | panelyd içi | kontrol grubu | sonuç |
|---|---|---|---|
| konteyner `172.20.0.3:8080` | BAĞLANDI | BAĞLANDI | izin doğru |
| `1.1.1.1:80` | engellendi | BAĞLANDI | engellendi |
| `169.254.169.254:80` | engellendi | BAĞLANDI | engellendi |
| `127.0.0.1:22` | engellendi | BAĞLANDI | engellendi |

**Her satırda kontrol grubu var.** "1.1.1.1'e ulaşılamadı" tek başına
hiçbir şey kanıtlamaz — sunucunun interneti kapalı da olabilir. Anlamlı
olan fark.

⚠ İlk deneme HTTP ile ölçüyordu ve kontrol grubu "başarısız" göründü:
1.1.1.1 **301** dönüyor, port 22 HTTP konuşmuyor. Betik bunu başarı saymak
yerine "ölçüm geçersiz" dedi. `IPAddressAllow` **soket** katmanında
çalıştığı için doğru ölçüm ham TCP bağlantısıdır; HTTP araya gereksiz bir
çeviri katmanı koyuyordu.

`10.0.0.0/8` gibi "izin listesinde olmayan başka bir özel ağ" hedefi
**kasten yok**: orada dinleyen bir şey olmadığından kontrol grubu da
bağlanamıyor ve "engellendi" ile "zaten kimse yok" ayırt edilemiyor.
Ölçemediğimiz bir şeyi geçmiş saymaktansa hiç sınamamak dürüst.

### Ölçüm — yoklama gerçekten koşuyor mu?

Gerçek bir dağıtım koşturuldu. nginx erişim günlüğü doğrudan tanıklık
ediyor:

```
172.20.0.1 - - [21:28:56] "GET / HTTP/1.1" 200 826 "Go-http-client/1.1"
172.20.0.1 - - [21:28:58] "GET / HTTP/1.1" 200 826 "Go-http-client/1.1"
172.20.0.1 - - [21:29:00] "GET / HTTP/1.1" 200 826 "Go-http-client/1.1"
```

Tam **üç** yoklama, tam **iki** saniye arayla — `DefaultGate.Successes=3`,
`Interval=2s`. `172.20.0.1` Docker köprüsünün geçidi, yani host, yani
panelyd.

### Yönlendirme İZLENMİYOR

İzlenseydi, dağıtılan uygulama 302 döndürerek panelyd'ye istediği adrese
istek attırabilirdi: kontrol düzlemi, iş yükünün seçtiği bir hedefe
bağlanan bir araca dönüşürdü. Çit ikinci katmanda da kapatıyor ama savunma
istemcide başlıyor. Gövde de sınırlı okunuyor (4 KB).

URL bir **yapıdan** kuruluyor, dize birleştirmesinden değil; konak ayrı bir
alan olduğu için hiçbir yol değeri hedefi kaydıramaz.

### Boş sağlık yolu

HTTP yoklamasını **açıkça** kapatır (HTTP konuşmayan iş yükleri için).
Yoklayıcının kendisi ise zorunlu: `nil`'i "yoklama yok" diye kabul etmek,
kapının sessizce eski seviyesine düşmesi demekti.

### Ders

Bu değişiklik dört yorumu birden yalana çevirdi ve biri her dağıtımda
kullanıcının ekranına basılıyordu ("kapı uygulamanın cevap verdiğini
ölçmez"). K-056 tam olarak böyle olmuştu. **Bir mekanizma değiştiğinde,
onu anan her yorum aramayla bulunup düzeltilmeli** — `grep AF_UNIX` beş
yerde eskimiş iddia buldu.

---

## K-061 — Boşaltma: eski sürüm durduruluyor ama SİLİNMİYOR

Gerçekte gözlendi: `panely_portfolio_r1_0` 28 saat boyunca `Up` kaldı.
Trafik almıyordu (uzlaştırıcı yalnızca aktif sürümü rotalar) ama kaynak
tüketiyordu. Her dağıtımda bir konteyner birikiyordu.

### Sıra taşıyıcıdır

```
kapı → SetActiveRelease → Caddy yüklendi → BOŞALTMA → durdur
```

Boşaltma penceresi olmadan: ters vekil yeni upstream'lere çevrilse bile
eski konteynerlere **uçan** istekler var. Anında öldürmek, her dağıtımda
bir avuç kullanıcıya yarım yanıt göstermek demek. Pencereden **önce**
durdurmak daha da kötü olurdu: o an trafiği **alan** konteyner ölürdü.

Testte bu sıra, durdurma anındaki ters vekil yükleme sayısı okunarak
sabitlendi. Yalnızca uykuları saymak yetmiyordu — boşaltma yanlışlıkla
Caddy'den önce yapılsaydı süreler aynı görünürdü.

### En ince durum

Uygulama uzlaştırmada **atlandıysa** trafik taşınmamıştır; ters vekilde
hâlâ eski sürümün rotası duruyordur. Bu durumda boşaltmaya hiç
girilmiyor — aksi hâlde dağıtım, düzeltmeye çalıştığı siteyi kendisi
düşürürdü.

### Durdurma hatası dağıtımı başarısız SAYMAZ

Trafik o noktada zaten taşındı ve site sağlıklı. Ayrı bir `DrainError`
tipi çağıranın farkı görmesini sağlıyor: düz hata dönseydi CLI çalışan bir
dağıtıma "başarısız" der, kullanıcı da muhtemelen geri alırdı.

### Neden silinmiyor?

Duran bir konteyneri yeniden başlatmak saniyeler sürer; imajdan yeniden
kurmak dakikalar. Geri alma bunun üstüne oturacak. Silme politikası
(son N sürümü tut) dağıtım geçmişiyle birlikte gelecek.

## K-063 — Alan adı benzersizliği ŞEMADA, doğrulayıcıda değil

İki uygulama aynı alan adını taşıyabiliyordu. Sonuç tek bir uygulamanın
bozulması değil: `proxydrv.BuildConfig` yinelenen alan adında
yapılandırmanın **tamamını** reddediyor (haklı olarak — hangisinin
kazandığı sıraya bağlı olurdu). Bundan sonra hiçbir uzlaştırma
başarılamaz ve panelyd yeniden başladığında **hiçbir rota kurulmaz**:
sunucudaki bütün siteler düşer.

Bunu bir doğrulayıcıya bırakmak, o doğrulayıcıyı atlayan her yolun (göç
betiği, elle SQL, ileride eklenecek bir RPC) aynı deliği yeniden açması
demekti. Şema kısıtı böyle bir yol bırakmıyor.

İndeks **kısmi** (`WHERE domain != ''`): alan adı olmayan uygulama
geçerli ve yaygın, düz bir UNIQUE ikinci alan adsızı reddederdi.

### Göç canlı veriye uygulanmadan ÖNCE ölçüldü

Başarısız bir göç `schema_migrations`'a yazılmıyor (tek transaction),
yani panelyd **her açılışta** aynı yerde ölürdü — ve onarım aracı
(`panely app update`) o panelyd'nin içinde. Araç kendini kilitler.

Ölçüm: canlı veritabanının kopyasına indeks kuruldu → çıkış 0, indeks
mevcut. **Kontrol grubu zorunluydu**: ikinci bir kopyaya kasten
yinelenen alan adı eklendi → çıkış 19, `UNIQUE constraint failed:
apps.domain`. Kontrol grubu olmadan "kopyada kuruldu" hiçbir şey
kanıtlamazdı; sqlite3 hiç koşmasa da aynı çıktı alınabilirdi.

İlk ölçüm denemesi `RC=True` bastı: PowerShell çift tırnak içindeki `$?`
işaretini uzak kabuğa **göndermeden önce kendisi** genişletti. Ölçülen
şey uzak sqlite3'ün çıkış kodu değil, PowerShell'in kendi durumuydu.

Göç 14 Ağustos akşamı gerçek sunucuda uygulandı ve `schema_migrations`
listesinde doğrulandı.

## K-064 — Çakışma açıklaması yazma DENEMESİNDEN sonra soruluyor

`UpdateApp` alan adı çakışmasını önden kontrol etmiyor. Akla yakın olan
"bu alan adı başkasında mı" diye sormaktı, ama o sorgu uygulamanın
**kendi satırını** da bulur: `WHERE domain = ?` yazan bir kontrol, alan
adına hiç dokunmayan bir güncellemeyi bile çakışma sanıp reddederdi ve
doğruluğu `AND id != ?` yazmayı hatırlamaya bağlı kalırdı.

Yazmayı deneyip hatayı açıklamak o sınıfı tamamen siler: bir satırı
kendi değeriyle güncellemek benzersizlik indeksini zaten ihlal etmez.
**Kendiyle çakışma temsil edilemez hâle geliyor**, doğrulanan değil —
`exec.proto`'daki yasak alan mantığının aynısı. Ek fayda: başarılı yolda
fazladan sorgu yok.

### CreateApp'in eski eşlemesi bu göçle YALANA döndü

Göç 0004'ten önce `apps` tablosundaki tek benzersizlik kısıtı birincil
anahtardı, dolayısıyla "ihlal ⇒ kimlik zaten var" çıkarımı **doğruydu**.
İndeks o çıkarımı geçersiz kıldı: aynı hata sınıfı artık iki sebepten
doğuyor ve eski eşleme, alan adı çakışmasını *"uygulama zaten var:
&lt;henüz-yaratılmamış-kimlik&gt;"* diye raporlardı — hem yanlış hem de
yanlış alanı gösteren bir mesaj.

Bu K-056'nın sınıfı, ama farklı bir biçimi: bir mekanizma değişince ona
dayanan **çıkarımlar** da sessizce yalana döner, yalnızca yorumlar değil.
Sürücünün hata KODU ayrımı taşımıyor (ikisi de `SQLITE_CONSTRAINT_UNIQUE`)
ve mesaj metnine bakmak sürücü sürümüne bağımlılık olurdu; tek dürüst
kaynak veritabanının kendisi.

## K-065 — `app update` alan adı değiştirince UZLAŞTIRMA da koşuyor

`Reconcile` yalnızca iki yerden çağrılıyordu: panelyd açılışı
(`cmd/panelyd/main.go`) ve dağıtım (`internal/deploy/rollout.go`).
Ölçüldü, varsayılmadı.

Yani `app update -domain` tek başına trafiği **taşımazdı**: alan adı
veritabanında değişir, canlıda hiçbir şey olmaz, komut "başarılı" der.
Kullanıcı taşındığını sanır ve bunu ancak yeni alan adı cevap vermeyince
fark eder. Bu işin var olma sebebi apex'i dağıtımsız taşımak olduğu için
uzlaştırıcı API sunucusuna da veriliyor.

### Üç sonuç, üç ayrı cevap

Hepsini "tamam" diye raporlamak en tehlikeli ikisini gizlerdi:

| durum | cevap |
|---|---|
| uzlaştırma başarılı, uygulama rotalı | trafik taşındı |
| uzlaştırma başarılı, uygulama ATLANDI | alan adı kaydedildi ama trafik taşınmadı; `panely deploy` gerekiyor |
| uzlaştırma başarısız | hata — ve mesaj değişikliğin **kaydedildiğini** söylüyor |

Üçüncüsü `DrainError`'ın sınıfı: işlem oldu, arkasından gelen adım
olmadı. Düz bir "güncelleme başarısız" mesajı kullanıcıyı kaydın eski
değerde kaldığını sanmaya iterdi — oysa yeni değerde.

### Uzlaştırma yalnızca alan adı GERÇEKTEN değişince koşuyor

Caddy'nin `POST /load` ucu kök nesnenin tamamını değiştiriyor, yani her
uzlaştırma sunucudaki bütün sitelerin yapılandırmasını yeniden yazıyor.
Dala dokunan bir güncelleme yüzünden bunu yapmak gereksiz risk.

### Gerçek sunucuda ölçüldü — "satır değişti" kabul ölçütü DEĞİL

`web` uygulaması `hello.localhost` → `merhaba.localhost` taşındı:

| ölçüm | önce | sonra |
|---|---|---|
| Caddy rotası | `hello.localhost` | `merhaba.localhost` |
| `hello.localhost` | HTTP 200 | **cevapsız** |
| `merhaba.localhost` | **cevapsız** | HTTP 200 |
| denetim zinciri | — | `app.update · app/web · {"domain":"..."}` |

İki yön de ölçüldü. Yalnızca yeni alan adının cevap verdiğine bakmak
yetmezdi: eski rota da silinmiş olmalı, yoksa iki alan adı aynı
uygulamaya gider ve bir sonraki taşımada çakışırdı. Diğer iki sitenin
(`pf.localhost`, `panely.erkanrzgc.dev`) rotalarına dokunulmadığı ayrıca
doğrulandı — uzlaştırma yapılandırmanın tamamını yeniden yazdığı için bu
gerçek bir risk.

Denetim kaydında **yalnızca** `domain` var; dokunulmayan alanlar
girmemiş.

## K-066 — "Verilmedi" ile "boşalt" üç katmanda birden ayrı

Boş dize hem `domain` hem `health_path` için **geçerli** bir değer
("ters vekilde görünme", "HTTP yoklaması yapma"). Tam-tanım-değiştirme
modelinde alanı doldurmayan bir istemci onları sessizce silerdi — ve bu
iki alan tam olarak bu işin var olma sebebi. `replicas` aynı hataya düşse
doğrulayıcıya çarpıp gürültülü ölürdü; yani sessizce kaybolabilecek iki
alan, en çok önem taşıyan ikisi.

Ayrım üç katmanda da korunuyor: proto3 `optional`, `store.AppUpdate`
işaretçileri ve CLI'da `fs.Visit`. Go'nun `flag` paketi
"`-domain` verilmedi" ile `-domain=""` durumlarını aynı boş dizeye
indirger; `fs.Visit` **yalnızca gerçekten ayarlanmış** seçenekleri gezer.
Bu olmasaydı dala dokunmak isteyen bir kullanıcı alan adını da silerdi.

### `container_port` KASTEN değiştirilemez

`store.Deployment` portu `apps`'ten JOIN'le **canlı** okuyor.
Değiştirmek, bir sonraki uzlaştırmada ters vekili çalışan konteynerlerin
dinlemediği bir porta yönlendirir ve siteyi anında düşürür. Port
değişikliği yeni bir dağıtım gerektirir; dağıtımsız temsil edilebilir
olması bir tuzaktı.

Git kaynağı (host/owner/repo) da değiştirilemez: deponun değişmesi bir
güncelleme değil, başka bir uygulamadır.

### Ayrıcalıklı yüzeye maliyeti SIFIR

Şemaya iki mesaj ve bir RPC eklendi, bütçe 2479/2500'de kaldı.
`check-exec-surface.sh` üretilen protobuf kodunu (`internal/pb/*`)
bütçeden dışlıyor ve dışlamayı körü körüne yapmıyor: o dizindeki her
dosyanın "Code generated ... DO NOT EDIT" başlığı taşıdığı
doğrulanıyor, yani orası elle kod saklanacak bir yer değil.

## K-067 — Dönen struct'a bakan test, diski ölçmez

`UpdateApp` satırı transaction içinde okuyor, bellekte değiştiriyor ve
geri yazıyor; döndürdüğü struct bu **bellek kopyası**. `release_seq`
korunma testi bu kopyaya bakıyordu.

Mutasyon geçişinde ölçüldü: SQL cümlesine `release_seq = 0` eklendiğinde
— yani sayaç diskte gerçekten sıfırlandığında — test **yeşil kaldı**.
Sayaç bellekteki kopyada hâlâ 3'tü.

Sayacın sıfırlanması sinsi bir hata: bir sonraki sürüm yine `r1` adını
alır ve hostta **var olan** konteynerleri adresler — iki farklı commit,
aynı ad.

Düzeltme yalnızca o testi değil üçünü birden kapsadı; aynı kusur
hepsinde vardı. `mustUpdate` yardımcısı artık diskten yeniden okuyor
**ve** dönen değerle diskteki hâli karşılaştırıyor: ayrışırlarsa çağıran,
yazılmamış bir durumu doğru sanır.

Bu, K-047'nin ("yeşil test hiçbir şey korumayabilir") dördüncü örneği ve
ilk üçünden farklı bir biçimi: iddia doğru şeyi kontrol ediyordu ama
**yanlış yerden** okuyordu.

### Zaman damgası testi de saat çözünürlüğüne takıldı

`updated_at > created_at` iddiası kırmızı verdi: bu makinede ardışık iki
`time.Now()` çağrısı **aynı nanosaniyeyi** döndürdü (fark = 0s; Windows
sistem saati ~15ms'de bir ilerliyor). Araya `Sleep` koymak testi saat
çözünürlüğüne bağımlı bırakırdı; damga bilinen eski bir değere çekilerek
iddia saatten tamamen bağımsız hâle getirildi.

## K-068 — İddiayı kullanıcının OKUDUĞU katmana yaz

K-065'te sunucu, alan adı yazıldıktan sonra ters vekil güncellenemezse
hatanın içinde değişikliğin **KAYDEDİLDİĞİNİ** söylüyor; mesajın var olma
sebebi kullanıcının kaydın eski değerde kaldığını sanmasını engellemekti.
Sunucu tarafındaki test bunu doğruluyordu ve yeşildi.

Ama CLI o hatayı diğer komutlardaki gibi sarmalıyordu:

```go
return c.fail(fmt.Errorf("uygulama güncellenemedi: %w", err))
```

Terminalde çıkan satır kendi kendisiyle çelişiyordu:

```
panely: uygulama güncellenemedi: alan adı ... KAYDEDİLDİ, ama ...
```

Operatör ilk üç kelimeyi okuyup **tam ters** sonuca varır. Yani sunucudaki
özenli mesaj, bir satır aşağıda tersine çevriliyordu.

Ön ek artık bir sonuç iddia etmiyor (`app update:`), yalnızca hangi
komutun konuştuğunu söylüyor; sunucunun mesajları zaten kendi kendini
açıklıyor. Mutasyonla doğrulandı: eski ön ek geri konunca yeni test
kırmızıya dönüyor.

**Bu, K-067 ile aynı sınıfın ikinci biçimi.** Orada test doğru şeyi
kontrol ediyordu ama yanlış YERDEN okuyordu (bellek kopyası, disk değil);
burada doğru şeyi kontrol ediyordu ama yanlış KATMANDA (sunucu hatası,
kullanıcının gördüğü satır değil). Aynı dilimde iki kez çıkması tesadüf
değil: bir mesajın değeri onu okuyan yerde ölçülür.

## K-069 — Geçmiş, ikinci tabloya değil AYNI tabloya yazıldı

`deployments` uygulama başına tek satır tutuyordu (`app_id` birincil
anahtar) ve her aktivasyon bir öncekini eziyordu. "Önceki AKTİF sürüm"
sorusunun şemada cevabı yoktu, yani `panely rollback` yazılamıyordu.

İki tasarım vardı:

| | ayrı `deployment_history` tablosu | tabloyu ekle-sadece yapmak |
|---|---|---|
| göç | ucuz (yalnızca CREATE) | tablo yeniden kurulur |
| "hangisi aktif" | **İKİ kaynak** | tek kaynak |
| tutarlılık | tetikleyiciyle sürdürülür | yapısal |

İkincisi seçildi. Gerekçe: iki tablo, "aktif sürüm" sorusuna iki cevap
üretebilen bir sapma sınıfı açar (`deployments` r5 der, geçmişin açık
satırı r3 der) ve bunu tetikleyiciyle senkron tutmak, tek bir indeksin
bedava verdiği garantiden daha fazla makine demektir.

Kaybedilmemesi gereken şey 0003'ün asıl kazancıydı: "bir uygulamanın aynı
anda iki aktif sürümü olamaz" bir kontrol değil, **temsil edilemez** bir
durumdu. Kısmi tekil indeks aynı garantiyi geçmişi silmeden veriyor:

```sql
CREATE UNIQUE INDEX idx_deployments_one_active
    ON deployments (app_id) WHERE deactivated_at IS NULL;
```

Kapanmış satırlar indeksin dışında kaldığı için geçmiş istendiği kadar
birikiyor. Mutasyonla doğrulandı: `UNIQUE` kaldırılınca ilgili test
kırmızıya dönüyor.

### Sıra numarası aktivasyon geçmişi DEĞİLDİR

Geri alma hedefi `releases.seq - 1` olamaz. r5 canlıyken r3'e geri
alınırsa, bir sonraki geri alma r2'ye değil **r5'e** gitmelidir — gerçekten
canlı olan en son önceki sürüm odur. Bu yüzden hedef, son KAPANMIŞ
dağıtım satırından okunuyor.

Testin bunu ayırt ettiği ölçüldü: `releases.seq` tabanlı yanlış uygulama
denendiğinde testin ilk adımı (r5 → r4) **geçiyor**, ayırt edici üçüncü
adımı `"r2" — "r5" olmalıydı` diye kırmızı veriyor.

### UPDATE tetikleyicisi KASTEN geri konmadı

0003'te BUILT kontrolü hem INSERT hem UPDATE'te vardı. Ekle-sadece
şemada aktivasyon yalnızca INSERT; UPDATE sadece açık satırı kapatıyor.
Oraya BUILT kontrolü koymak, aktifken FAILED'a düşmüş bir sürümün satırını
**kapatılamaz** yapardı — yani geri almanın en gerekli olduğu anda geri
almayı engellerdi.

### Mekanizma değişince onu anan her yorum tarandı

`app_id` birincil anahtarı kalktığı için onu gerekçe gösteren iki yorum
yalan oldu ve düzeltildi (`deployments_test.go`, `api/deploy.go`).
Uygulanmış göç 0003'ün gövdesine dokunulmadı (0002'nin gerekçesi), yalnızca
başına "bu dosya tarihseldir, 0005 tabloyu yeniden kurdu" uyarısı eklendi.

## K-070 — Boş veritabanıyla koşan göç testi, göçü sınamaz

Bütün depo testleri boş bir `:memory:` veritabanıyla başlıyor ve göçleri
tek seferde uyguluyor. Bu kurulumda 0005'in

```sql
INSERT INTO deployments_new ... SELECT ... FROM deployments
```

satırı **sıfır satır** taşıyor — ve sıfır satırlık bir kopya her zaman
başarılıdır. Yani göçün asıl işi olan veri taşıma yolu, testler yeşilken
bile hiç çalışmamıştı. İlk gerçek koşusu canlı sunucuda olacaktı.

İki ölçüm eklendi:

1. **Birim testi**, göçleri elle 0004'e kadar getirip ESKİ şemaya bir
   dağıtım satırı yazıyor, sonra 0005'i uyguluyor ve satırın AÇIK olarak
   hayatta kaldığını ölçüyor.
2. **Gerçek veri**, Hetzner yedeğinin (`panely-hetzner-20260817.tgz`)
   kopyası üzerinde koşturuldu:

```
GÖÇ ÖNCESİ         →  GÖÇ SONRASI
pfprobe   r1          pfprobe   r1  pf.localhost
portfolio r3          portfolio r3  panely.erkanrzgc.dev
web       r1          web       r1  hello.localhost
```

Canlı `portfolio r3` dağıtımı olduğu gibi taşındı. Bu, [[K-047]]
sınıfının göç katmanındaki karşılığı: yeşil bir test, sınadığını
sandığın kod yolunu hiç çalıştırmıyor olabilir.

## K-071 — Yeşil kalan mutasyon, testin değil MUTASYONUN zayıflığı olabilir

Mutasyon geçişinde ekle-sadece tetikleyicisi zayıflatıldı ve test **yeşil
kaldı**. İlk okuma "test hiçbir şey ölçmüyor" idi.

Yanlıştı. Mutasyon şu satırı değiştiriyordu:

```sql
WHEN NEW.seq            IS NOT OLD.seq     -- ← yalnızca bu silindi
  OR NEW.app_id         IS NOT OLD.app_id
  OR NEW.release_id     IS NOT OLD.release_id
  ...
```

Yani tetikleyici hâlâ `app_id`, `release_id` ve `activated_at`
değişikliklerini yakalıyordu — testin sınadığı üç şeyin üçünü de. Test
doğru çalışıyordu; **mutasyon** hedefi ıskalamıştı. `WHEN` bloğunun tamamı
etkisizleştirilince test beklendiği gibi kırmızıya döndü.

Ders, mutasyon testinin kendisine dair: bir mutasyonun yeşil kalması iki
şey demek olabilir ve ikisi zıt sonuçlar doğurur —

- test zayıf → testi düzelt
- **mutasyon zayıf** → mutasyonu düzelt

Ayırt etmeden birincisine atlamak, çalışan bir testi "işe yaramıyor" diye
gevşetmeye götürür. Mutasyonun gerçekten hedefi bozduğu, önce
doğrulanmalı. Aynı geçişte bir mutasyon da desen uyuşmazlığından hiç
uygulanamamıştı ve betik bunu sessizce geçmek yerine
`MUTASYON UYGULANAMADI` diye rapor ettiği için fark edildi — ölçüm
aracının kendi başarısızlığını bildirmesi, [[K-047]]'nin araca uygulanmış
hâli.

## K-072 — Geri alma, dağıtımın KUYRUĞUNU paylaşır; başını paylaşamaz

`panely rollback` yazıldı. İlk içgüdü `Rollout.Run`'ı yeniden çağırmaktı;
çalışmıyor. Hedef sürümün konteynerleri hostta **zaten var** — boşaltma
onları durduruyor ama silmiyor (K-061) — ve `Run` doğrudan
`CreateReplica` çağırdığı için Docker aynı adla ikinci konteyneri 409 ile
reddediyor.

Ayrım şurada: **baş** farklı, **kuyruk** aynı.

```
dağıtım:   derle → konteynerleri KUR   ─┐
geri alma: (derleme yok) → VAR OLANI BAŞLAT ─┤
                                            ├→ switchTraffic:
                                            │   KAPI → SetActiveRelease
                                            │   → uzlaştır → boşaltma
                                            └   → eskiyi durdur
```

Kuyruk kopyalansaydı sıranın taşıdığı garantiler iki yerde ayrı ayrı
korunmak zorunda kalırdı ve biri düzeltilirken diğeri unutulurdu; sonuç,
geri alma sırasında siteyi düşüren bir sıra hatası olurdu.

**Paylaşımın gerçek olduğu ölçüldü.** `switchTraffic` içindeki sağlık
kapısı mutasyonla devre dışı bırakıldığında **iki test birden** kırmızıya
döndü: yeni `TestRollbackStopsAtHealthGate` ve mevcut
`rollout_test.go:433` (bozuk commit testi). Tek bir noktanın iki yolu da
koruduğunun kanıtı bu.

### Kapı geri almada da işliyor

"Bu sürüm daha önce çalışıyordu" bir sağlık kanıtı DEĞİL: imaj bozulmuş,
bağımlı bir servis düşmüş olabilir. Kapı atlanırsa geri alma, siteyi
kurtaran değil **ikinci kez düşüren** işlem olur — hem de operatörün en
çaresiz olduğu anda.

### RPC akışlı DEĞİL

`Deploy` akışlı çünkü derleyicinin ham çıktısını taşıyor ve başarının
ölçütü pozitif bir son mesaj (K-042). Geri alma hiçbir şey derlemiyor;
taşınacak çıktı olmayınca akış iki mesajlık bir tören olurdu. Tekil
çağrıda ölçüt zaten pozitif: yanıt geldiyse trafik taşınmıştır.

Yanıt `from` ve `to` sürümlerini birlikte döndürüyor. Operatörün
doğrulaması gereken şey "komut hata vermedi" değil, trafiğin nereden
nereye taşındığı; yalnızca hedefi döndürmek, yanlış uygulamaya komut
verildiğinde bunu görünmez kılardı.

## K-073 — Yan etkisini atlayan sahte, koca bir katmanı sınanamaz yapar

API katmanındaki `fakeRollout`, `Run` çağrıldığında yalnızca çağrıyı
kaydediyordu. Gerçek `Rollout` ise kapıdan sonra `SetActiveRelease`
çağırıyor — **dağıtım geçmişi oradan doğuyor.**

Sonuç: sahte sessizce yalan söylüyordu. Geri alma testleri yazılınca
ortaya çıktı; üç kez dağıtım yapılıp geri alınmak istendiğinde depo
"uygulamanın aktif sürümü yok" dedi, çünkü hiçbir dağıtım geçmişe
girmemişti.

Bu, K-047 ailesinin yeni bir biçimi. Öncekiler testin kendisiyle
ilgiliydi (zayıf iddia, yanlış yerden okuma, yanlış katman); bu ise
**düzenekle**: sahte, gerçeğin bir yan etkisini atlayınca o yan etkiye
dayanan HER davranış — geri almanın hedefi, ardışık geri almalar, denetim
kaydı — o katmanda sınanamaz hâle geliyor. Testler yazılamadığı için de
eksiklik "kapsama düşük" diye bile görünmüyor; hiç akla gelmiyor.

Düzeltme sahteyi gerçeğe yaklaştırmak değil, **yalan söylemesini
engellemek**: `fakeRollout` artık isteğe bağlı bir depo alıyor ve
verildiğinde aktivasyonu gerçekten yazıyor.

Kural: bir sahte, taklit ettiği şeyin **gözlemlenebilir yan etkilerini**
atlıyorsa, o sahteyi kullanan testler o yan etkiye dayanan hiçbir şeyi
kanıtlamaz — ve bunu fark etmenin tek yolu, o davranışı sınamayı
denemektir.
## K-074 — Legion projeden çıktı: üç bağımsız engel, her biri tek başına yeterli

Eski Lenovo dizüstü ("Legion") 17 Ağustos'ta kalıcı sunucu olsun diye
kuruldu: Ubuntu 24.04.4, Docker Hetzner'le birebir aynı sürüme
sabitlendi, LVM elle genişletildi, kapak kapanma davranışı ayarlandı,
insansız yeniden başlatma ölçüldü ve geçti. Yani makine teknik olarak
hazırdı. Buna rağmen sunucu OLAMIYOR ve karar iptaldir.

Üç ayrı engel birikti; üçü de ayrı ayrı ölçüldü ve **her biri tek başına
yeterliydi**:

**1. Gelen bağlantı hiç içeri girmiyor (18 Ağu).** Ev ağı üç kat NAT
arkasında ve en üstte Starlink CGNAT var (`100.64.0.0/10`, RFC 6598).
Zyxel'e 80/443 yönlendirme kuralları girildi ve dışarıdan yine erişim
olmadı; tcpdump paketin modeme HİÇ ulaşmadığını gösterdi, yani sorun
yapılandırmada değil taşıyıcıda. Panely'de şu an yalnızca ACME HTTP-01
var, o da gelen 80'e muhtaç. Anten komşunun olduğu için plan değiştirmek
de kullanıcının elinde değil.

**2. Elektrik kesintisinden sonra kendi açılmıyor (1 Eyl).** BIOS'un
tamamı gezildi: InsydeH20 Setup Utility, sekmeler yalnızca
`Information / Configuration / Security / Boot / Exit`. `Power` ya da
`Advanced` sekmesi yok; Configuration'daki tek "power" girdisi
`Power Beep`. `Restore on AC Power Loss` tüketici Lenovo dizüstülerinde
bulunmuyor. Kısa kesintiyi batarya kurtarır, uzun kesintide makine kapanır
ve elektrik gelince açılmaz.

Wake-on-LAN bunu KURTARMIYOR — ilk düşünüldüğü gibi değil. NIC yeteneği
ölçüldü (`ethtool enp7s0` → `Supports Wake-on: pumbg`, yani magic packet
destekli), ama sihirli paketi gönderecek makine de aynı elektriği
kullanıyor; kesintide o da kapalı. WoL yalnızca makineyi KASTEN kapatıp
başka bir şey ayaktayken uyandırmak için anlamlı.

**3. Makine taşındı ve fiziksel erişim bitiyor (1 Eyl).** Legion başka bir
konuma alındı, yeni WiFi'ye elle bağlandı; kullanıcının ~7 Eylül'den sonra
makineye fiziksel erişimi kalmayacak. Düğmeye basacak kimse yok.

**Sonuç: Hetzner kalıcı barındırıcıdır.** `panely-test`, cx23
(2 vCPU / 4 GB / 40 GB), nbg1, 6,49 €/ay net. Taşıma hiç yapılmadığı için
"geri dönüş" diye bir iş de yok — apex ve portfolyo baştan beri orada.
Legion Ubuntu'suyla duruyor, projeden çıkarıldı; kimseye zararı yok.

**Asıl ders planlamayla ilgili.** Bu plan haftalarca "kalıcı sunucu
Legion olacak" varsayımını taşıdı ve engeller tek tek çıktıkça tek tek
çözülmeye çalışıldı: port yönlendirme kuralları girildi, DDNS düşünüldü,
Tailscale kuruldu, ethernet kablosu alınacaklar listesine yazıldı. Her
adım kendi başına makuldü. Oysa plan **birbirinden bağımsız N şeyin aynı
anda doğru çıkmasına** bağlıydı ve her biri belirsizdi.

Kural: bir plan bağımsız birden çok belirsizliğe aynı anda dayanıyorsa,
engelleri sırayla çözmeye çalışmadan önce planın kendisi yeniden
değerlendirilmeli. Sırayla çözmek, her adımda ilerliyormuş hissi verirken
toplam başarı olasılığının düştüğünü gizler.

**Korunan kazanım:** Tailscale'in adres modeli. Makine bambaşka bir ağa
taşındığında LAN IP'si değişti ama tailnet IP'si (`100.109.233.30`)
değişmedi, çünkü o adres Tailscale'in kayıt defterinde tutuluyor. Ağ
katmanı değişse de kimlik katmanı sabit kalıyor — CGNAT'ı delmek için
kurulan şey, taşınmayı da bedavaya çözdü. Bu, ileride uzak ajan (Faz 6)
tasarlanırken hatırlanmalı.

## K-075 — Gözetmen: iyileştirme UZLAŞTIRMAYLA biter, ve testin bunu şansa bırakmaması gerekir

Faz 1 ölçütü #3 için sağlık gözetmeni yazıldı. En pahalı karar, iyileştirme
yolunun nerede BİTECEĞİYDİ.

**İlk akla gelen yanlış:** çökmüş konteyneri `StartReplica` ile geri
başlatmak. `docker ps` düzelir, konteyner durumu ölçen her iddia geçer —
ama site 502 dönmeye devam edebilir. Sebep, Caddy'nin upstream'lerinin
konteyner IP'sinden türemesi.

**Ölçüm, tuzağın neden sinsi olduğunu gösterdi.** Gerçek sunucuda `web`
konteyneri üç kez öldürülüp başlatıldı; adres ÜÇÜNDE DE aynı geldi
(`172.18.0.2`). Yani `Reconcile`'ı atlayan bir gözetmen tek atışlık bir
testi ŞANSA geçer. Adres ancak konteyner silinip yeniden kurulduğunda ya
da araya başka bir konteyner girdiğinde değişir — yani hata, üretimde
aylar sonra ve teşhisi zor bir biçimde ortaya çıkardı.

**İkinci tuzak sıradaydı ve daha ince.** `Reconcile` yapılandırmayı
sıfırdan kuruyor ve rotalanabilir replikası olmayan uygulamayı ATLIYOR.
Konteyner başlatılıp cevap vermeden uzlaştırılsaydı uygulama
yapılandırmadan düşerdi; bir sonraki turda `Check` onu sağlıklı görür,
gözetmen "iyileşti" der ve BİR DAHA uzlaştırmazdı. Sonuç: sağlıklı
GÖRÜNEN ama dışarıdan erişilemeyen bir uygulama — kalıcı olarak.

Bu yüzden sıra: `ağ → konteynerler → KISA KAPI → uzlaştır`, ve
uzlaştırmanın sonucu pozitif ölçütle okunuyor ("uygulamamız `Routed`
içinde mi"), "hata dönmedi" ile değil.

**Kapı neden AYRI:** dağıtım kapısının 90 saniyesi var, iyileştirmenin
toplam 30. Kapı alandan okunsaydı iyileştirme dağıtımın sınırını miras
alır ve ölçütü tek bir yavaş konteynerle kaçırırdı. `awaitReady` artık
kapıyı parametre alıyor.

**`switchTraffic` kasten KULLANILMADI.** K-072 dağıtımla geri almanın
kuyruğu paylaşmasıyla ilgiliydi. Burada üçüncü bir BAŞ ekleniyor, kuyruk
genişletilmiyor: `SetActiveRelease` iyileştirmede no-op olurdu ve
`drainStale` doğrudan tehlikeli — çökmüş bir uygulamayı kurtarırken
başka sürümleri durdurmanın hiçbir gerekçesi yok.

## Testin kendisiyle ilgili iki ders

**1. Kendi kendine referans veren iddia.** `TestHealWaitsForConsecutive-
Failures` eşiği sabitin KENDİSİNDEN okuyordu
(`DefaultOptions.FailuresBeforeHeal - 1` tur koş). Eşik 1'e düşürülünce
testin beklentisi de onunla kaydı ve mutasyon GÖRÜNMEZ kaldı. Mutasyon
sınaması olmasaydı fark edilmezdi.

Kural: bir testin doğruladığı sayı, testin okuduğu sabitten gelmemeli.
Mekanizma ile seçilen değer AYRI testlerde sınanmalı — biri "eşik neyse
ona uyuluyor mu", diğeri "seçilen eşik doğru mu".

**2. Kabul testi doğru sebeple geçmeli.** Canlı ölçümde `docker kill`
sonrası site 6,82 saniyede döndü. Bu tek başına gözetmeni KANITLAMAZ:
konteynerin restart politikası `always` olsaydı siteyi Docker kurtarırdı
ve gözetmen hiçbir şey yapmadan test geçerdi. Ayırt eden ölçüm
`docker inspect .HostConfig.RestartPolicy.Name` → `no` idi; üstüne
gözetmenin kendi günlüğü ve denetim zincirindeki üç geçiş kaydı
(`app.unhealthy` → `app.heal` → `app.healed`) sıralandı.

Bu, K-047 ailesinin canlı ölçüme uzanan biçimi: doğru sonuç, yanlış
sebep de olabilir.

## Sonuç

Ölçüldü: öldürme 20:12:46.4 · sağlıksız 20:12:51.5 · iyileştirme
20:12:53.0 · ilk 200 **+6,82 sn** (ölçüt 30 sn) · `yeniden_kuruldu=false`
yani imaj derlenmedi, duran konteyner uyandırıldı.

Ayrıcalıklı yüzey 2482/2500 — DEĞİŞMEDİ. Yeni exec RPC'si gerekmedi,
çünkü `StartReplica` zaten `ContainerStart`'a bağlıydı. Bu, işi bir şema
değişikliğinden ~300 satırlık bir dilime indiren ölçümdü ve koda
başlamadan ÖNCE yapıldı.

**Faz 1'in dört kabul ölçütü de geçti.**

## K-076 — Kaydedilmiş bir "yapma" kararı, kapsamı daraltarak çözülebilir

`api.proto` DeleteApp'in **kasten yok** olduğunu yazıyordu: silmek geri
alınamaz, şartname §1.3 bu sınıfı TOTP kapısına koyuyor, kapı Faz 2'de ve
şimdi eklemek kapısız bir yıkıcı işlem bırakırdı. Gerekçenin can alıcı
kısmı şuydu: **sonradan kapı eklemek var olan bir RPC'yi KISITLAMAK
demektir ve kısıtlanan arayüzler geriye dönük uyumsuzdur.**

Bu arada koşullar değişti. Legion iptal olunca (K-074) `pfprobe` ve `web`
Hetzner'de kalıcı hâle geldi; rotalı oldukları için her uzlaştırmada geri
geliyorlar ve temizlenemiyorlar.

**Çözüm kararı çiğnemek değil, kapsamı daraltmak oldu.** "Canlı sürümü
olmayan uygulama" silmek yıkıcı değil: trafik yok, rota yok, gözetmen
izlemiyor, ters vekil yapılandırmasında adı bile geçmiyor. Ve asıl önemli
olan, TOTP geldiğinde yapılacak şey kısıtlamak değil **gevşetmek** olacak
— canlı uygulamalara da izin vermek — ki gevşetme geriye dönük UYUMLUDUR.
Yani orijinal gerekçeyi çürütmeden, bugün güvenle yapılabilen yarısı
bugün yapıldı.

Genel ders: kodda kayıtlı bir "yapma" kararıyla karşılaşınca iki kolay
yanlış var — sessizce üzerine gitmek, ya da maddeyi süresiz dondurmak.
Üçüncü yol genellikle var: kararın gerekçesini oku, o gerekçenin
GEÇMEDİĞİ bir alt kümeyi bul.

## K-077 — Alanın yokluğu, Docker'ın VARSAYILANINI kaldırmaz

Sürücüdeki sertleştirmelerin çoğu alanı hiç tanımlamayarak çalışıyor:
`Privileged`, `CapAdd`, `Devices`, `PidMode` için `hostConfig`'te alan
YOK, dolayısıyla kimse yanlışlıkla true atayamıyor. Bu kural iyi
işliyordu ve tam da bu yüzden bir boşluğu görünmez kıldı.

Yetenek düşürme bu kalıba UYMUYOR. Docker'ın varsayılanı boş değil ~14
yetenek: CHOWN, SETUID, SETGID, MKNOD, NET_RAW ve diğerleri. Alanı
yazmamak onları kaldırmaz, **bırakır**. `no-new-privileges` de yetmez —
o yalnızca yetenek KAZANMAYI engeller, verilmiş olanları düşürmez.

Ölçüldü: canlı sunucuda konteyner içinde root koşan bir uygulamanın
`CapEff` değeri `0xa80425fb`'ydi, yani tam varsayılan set. NET_RAW tek
başına ortak köprüde ARP/DNS sahteciliğine yeter.

75 kararın hiçbirinde bu konu geçmiyordu; yani bilinçli bir tercih değil,
gözden kaçmış bir eksikti. Ayırt edici işaret şuydu: bu depoda her
kasıtlı yokluk yorumla gerekçelendirilmiş. `CapDrop` ve `PidsLimit` ise
yorumsuz yoktu.

**Karar:** `CapDrop: ["ALL"]` ve `PidsLimit` POZİTİF olarak yazılıyor.
`exec.proto`'ya alan EKLENMİYOR — çağıran hâlâ yetenek isteyemez; bu
sabit bir executor politikası, yani tasarım kuralı 3 korunuyor.

Genel ders: "yokluk güvenliktir" kuralı yalnızca güvenli varsayılanın
SIFIR olduğu alanlarda geçerli. Varsayılanı sıfır olmayan her ayar için
koruma pozitif ifade edilmek zorunda.

### Ölçmeden düşürülmedi

`CapDrop: ALL` körlemesine yazmak canlı siteyi düşürebilirdi: 1024
altına bağlanan bir imaj `CAP_NET_BIND_SERVICE` ister. Önce ölçüldü —
üç canlı uygulamanın dinlediği portlar 8080, 8080 ve 8000, yani hiçbiri
ayrıcalıklı porta bağlanmıyor. Sonra üç imaj da `--cap-drop=ALL
--pids-limit=512` ile ayrı ayrı koşturuldu ve üçü de HTTP 200 döndü;
kontrol grubu (düşürmesiz) da 200 döndü, yani ölçüm ayırt ediciydi.

Canlı doğrulamada `CapEff` **bilgi taşımadı**: yeni ve eski konteynerde
de 0'dı, çünkü ikisi de uid 101 koşuyor. Ayırt eden `CapBnd` oldu —
`0x80425fb`'den `0`'a indi. PID sınırı ise sayıyla değil davranışla
sınandı: 700 süreç denendi, tam 512'de durdu, konteyner ayakta kaldı.

## K-078 — Geri alınamaz göç, yedeksiz uygulanamaz

Göçler ileri yönlü: hiçbirinin `.down.sql` karşılığı yok ve `0005`
yıkıcı (`DROP TABLE deployments`). Üstelik `Open()` içinde, daemon
hiçbir şey servis etmeden önce OTOMATİK uygulanıyorlar. Başarısız bir
göç, systemd `Restart=on-failure` ile mutasyona uğramış bir veritabanının
üzerinde çökme döngüsü kurar — ve yedek olmadan bu durumdan çıkış YOK.

**Karar:** ilk bekleyen göçten önce `VACUUM INTO` ile anlık görüntü.
Yedek alınamıyorsa göç DE yapılmıyor; daemon açılmayı reddediyor.
Operatör dolu diski düzeltebilir, kötü bir göçü geri alamaz. Bu, yüzey
denetçisinin "ölçemiyorsak onaylamayız" kuralının aynısı.

Üç ayrıntı taşıyıcı:

- **`cp` değil `VACUUM INTO`.** WAL modunda ham kopya `-wal` dosyasını
  geride bırakır ve son yazmaları içermeyebilir; sessizce eski bir
  duruma dönülür.
- **Taze veritabanında atlanıyor.** Hiç göç uygulanmamışsa kaybedilecek
  şey yok.
- **Tekrar denemede ÜZERİNE YAZILMIYOR.** systemd açılışı tekrar tekrar
  deniyor; her deneme ezseydi ilk denemeden önceki temiz hâl kaybolurdu.

### Test önce ZAYIFTI ve mutasyon bunu gösterdi

"Üzerine yazmıyor" iddiasının ilk testi dosya SAYISINA ve boyutuna
bakıyordu. Mutasyon (var-mı kontrolünü kaldır) **yeşil geçti**: üzerine
yazan bir uygulamada da tek, dolu bir dosya kalıyor, yani iddia ayırt
edici değildi. Test denemeler ARASINA bir işaretçi satır yazacak şekilde
güçlendirildi — yedek ezilirse o satır içine girer — ve mutasyon
yakalandı.

K-071 yeşil bir mutasyonun MUTASYONUN zayıflığı olabileceğini
söylüyordu. Bu vaka ters yönü gösteriyor: bazen gerçekten TEST zayıftır.
Ayrım ancak mutasyonun neyi değiştirdiğine bakarak yapılabilir.

### Varsayılan bir kısıt, ölçünce yok çıktı

Yedek yolu önce SQL dizgesine gömülüyordu, tek tırnaklar elle
kaçırılarak; gosec G202 verdi ve neredeyse `//nolint` eklenecekti.
Küçük bir programla sınandı: **`VACUUM INTO ?` bağlı parametreyi kabul
ediyor.** Yani kısıt hiç yoktu. Bir uyarıyı bastırmadan önce, uyarının
işaret ettiği kısıtın gerçek olup olmadığı ölçülmeli.

## K-079 — Kod, sahip olmadığı bir özelliği anlatmaya devam edebilir

`VerifyAuditChain`'in yorumu "Faz 0'da durum değiştiren executor çağrısı
olmadığı için executor zinciri boş" diyordu. Faz 1 inince
`ContainerCreate` ve `ImageBuild` yazmaya başladı; **yorum
güncellenmedi.** Aynı iddia `exec.proto`'nun tasarım kurallarında da
vardı: "panelyd ele geçirilip kayıt düşürse bile VerifyAuditChain iki
zincir arasındaki farkı yakalar."

Bu bugün YANLIŞ. Çapraz karşılaştırma kodu hiçbir yerde yok; kendi
kayıtlarını düşüren ele geçirilmiş bir panelyd için her iki zincir de
VALID döner. Yani tehdit modelinin merkezindeki senaryo için belge bir
koruma vaat ediyordu, kod vermiyordu.

**Karar:** iddia geri çekildi, eksiklik açıkça yazıldı. Gerçek çapraz
doğrulama executor'ın yanıtında kayıt hash'ini döndürmesini gerektiriyor
— yani `exec.proto` değişikliği ve ayrıcalıklı yüzey bütçesinden yer.
Bütçede 13 satır kaldığı için o iş kendi dilimine ait.

Bu K-068'in ("iddiayı kullanıcının OKUDUĞU katmana yaz") ve "dokümanın
vaadi test altında değilse yalana dönüşür" dersinin üçüncü tekrarı.
Ortak mekanizma şu: **koşullu bir yorum, koşulu değişince kendiliğinden
yanlışa döner ve hiçbir test bunu yakalamaz.** "Faz 0'da … olmadığı
için" gibi tarihe bağlı gerekçeler yazarken, o tarihin geçeceği
varsayılmalı.

Aynı turda `SECURITY.md` de düzeltildi: yetki sınırını `panely` grubu
diye tanımlıyordu, oysa `api.sock`'u **`panely-client`** koruyor
(`panely` grubu `exec.sock`'u koruyor). Yetki sınırını TANIMLAYAN
belgede yanlış grup adı.

## K-080 — Ölçek küçültme: kayıt doğruydu, gerçeklik değişmiyordu

`panely app update -replicas 1` "başarılı" diyor, `apps` satırını da doğru
yazıyordu — ama hostta hiçbir şey olmuyordu. İki bağımsız eksik vardı ve
ikisi birbirini gizliyordu:

- `ensureReplicas` yalnızca `[0, Replicas)` aralığını **kuruyor**;
  indeksi bu aralığın dışında kalan konteynerleri hiç durdurmuyordu.
- `upstreamsFor` indekse hiç bakmadan, aktif sürümün **bütün** ayakta
  replikalarını rotalıyordu.

Sonuç: 3'ten 1'e inen bir uygulamada üç konteyner de trafik almaya devam
ediyordu. Gözetmen de yakalamıyordu, çünkü `ready >= app.Replicas`
karşılaştırması 3 ≥ 1 ile **sağlıklı** diyor.

**Karar:** iki taraf da düzeltildi ve sıra taşıyıcı — **önce rota daralır,
sonra konteyner durur.** Tersi, hâlâ istek alan bir konteyneri koparırdı.
Rota daralması `app update` anında uzlaştırmayla oluyor; durdurma bir
sonraki dağıtımda/iyileştirmede. Yani durdurulan konteyner, o ana kadar
zaten trafik almıyor.

Fazlalıklar siliniyor değil **durduruluyor** — K-061'in aynı gerekçesi:
tekrar büyütmek gerekirse imajdan kurmaya gerek kalmasın.

### `Replicas` sıfırsa sessiz kalınmıyor

Şema `CHECK (replicas BETWEEN 1 AND 64)` ile sıfırı yasaklıyor, yani
sıfır ancak eksik doldurulmuş bir `Deployment`'tan gelebilir. İndeks
filtresi böyle bir değerle **her** replikayı eler ve uygulama tamamen
rotasız kalırdı. Asıl tehlike sessizlik: mesaj "ayakta replikası yok"
olsaydı operatör konteynerlerin peşine düşerdi — oysa konteynerler gayet
ayakta. Artık sebep açıkça yazılıyor.

Bunu testler buldu: yeni alan eklenince mevcut sahtelerde sıfır kaldı ve
üç test birden düştü. Kusur sahtelerdeydi ama **düşüş gerçek bir
başarısızlık kipini gösterdi.**

### Yeşil kalan mutasyonun ÜÇÜNCÜ sebebi

K-071 yeşil bir mutasyonun iki sebebi olabileceğini söylüyordu: test
zayıftır ya da mutasyon zayıftır. Bu dilimde üçüncüsü çıktı ve aynı
mutasyon iki tur boyunca yeşil kaldı, her turda sebep farklıydı:

1. **Test zayıftı.** Sahte dünyada tek sürüm vardı, dolayısıyla sürüm
   filtresi hiçbir şey yapmıyordu. Mavi-yeşil senaryosu eklendi.
2. **Kod tutarsızdı.** Test eklendi, mutasyon hâlâ yeşil geçti. Sebep:
   durdurma çağrısı gezilen replikanın `rep.ReleaseID`'sini değil aktif
   `rel.ID`'yi geçiyordu. Filtre varken ikisi eşit olduğu için sonuç
   doğruydu — ama gezilen öğeyle çağrılan öğe farklı kaynaklardan
   geldiği için aradaki bağ yalnızca filtreye dayanıyordu. `rep.ReleaseID`
   geçilince mutasyon görünür oldu.
3. **Mutasyon zayıftı.** Üçüncü bir mutasyon (ikisini birleştiren)
   yine yeşil kaldı ve bu kez gerçekten geçerliydi: çağrı aktif sürümü
   adlandırdığı için seçici eski sürümün konteynerini bulamıyor, yani
   hiçbir şey durdurulmuyor. Korunan özellik ihlal edilmiyor. Mutasyon
   elendi, gerekçesi betiğe yazıldı.

### Çağrı kaydına bakmak ölçüm değildir

Ara aşamada test `stoppedReplicas` listesindeki **sürüm adını** kontrol
ediyordu. Yetmedi: kaydın kendisi yanlış sürüm adı taşıyabiliyordu, yani
"relNew durduruldu" yazarken fiilen eski sürümün konteyneri inmiş
olabilirdi. İddia dünyanın **durumuna** çevrildi — eski sürümün
replikaları hâlâ RUNNING mı. Kaydın kendisi yanılabiliyorsa kayda bakmak
ölçüm değildir.

Ayrıca her iki yönde de kontrol grubu eklendi: `TestScaleUpRoutesEveryReplica`
ve `TestHealKeepsEveryReplicaWhenCountMatches`. Bunlar olmasaydı "her
zaman ele" ya da "her zaman durdur" diyen bir uygulama da testleri
geçerdi.

## Sıra taşıyıcıdır: kayıt, konteynerlere ulaşmanın TEK yolu

Konteyner adları `app_id`/`release_id`'den türüyor. Kayıtlar önce silinse
ve konteyner kaldırma yarıda kalsa, geriye **kimsenin adını bilemediği**
çalışan konteynerler kalırdı — ne panely görür, ne bir sonraki deneme
bulur. Bu yüzden: konteynerler önce, kayıtlar en sonda; ve kaldırma
başarısız olursa kayıtlara DOKUNULMUYOR, komut yeniden çalıştırılabiliyor.

Canlılık kontrolü hem API'de hem deponun işleminde. İkincisi olmadan,
kontrol ile silme arasında tamamlanan bir dağıtım canlı bir uygulamanın
kaydını sildirebilirdi.

Silme sırası `deployments → releases → apps` ve bunu veritabanı zorluyor
(ters sıra `FOREIGN KEY constraint failed`). **İlk ölçüm bunu
göstermemişti:** sıfır dağıtımı olan bir uygulama (`blog`) seçilmişti,
yani bileşik yabancı anahtar hiç çalışmadı. K-047 ailesi — test, hatanın
YAŞADIĞI yolu çalıştırmalı.

## Dokümanın vaadi test altında değilse yalana dönüşür

Proto `FAILED_PRECONDITION` döneceğini yazıyordu; ilk canlı ölçümde
`InvalidArgument` döndü, çünkü `s.denied()` her zaman onu döndürüyor.
Birim testleri hatayı yakalamıştı ama **kodu** iddia etmiyorlardı, o
yüzden uyumsuzluk sessiz kaldı ve ancak gerçek sunucuda göründü.
Test artık `status.Code(err)`'i de iddia ediyor.

## Bilinçli borç

`panely-<app>` ağı ve `panely/<app>:<sha>` imajları BIRAKILIYOR:
`NetworkRemove`/`ImageRemove` RPC'leri yok ve ayrıcalıklı bütçe
2482/2500. Ağ zararsız — `NetworkEnsure` aynı adla yeniden kullanıyor ve
havuz `/12` içinde ~4096 derin. İmajlar disk yiyor; saklama politikasıyla
birlikte ele alınacak.

**Canlıda ölçüldü:** `portfolio` (canlı) reddedildi, `blog`/`hello`/
`ozelrepo` silindi (2+3+3 sürüm), site 34 yoklamanın hepsinde 200,
denetim zinciri geçerli, artık satır sıfır.

## K-081 — Birleştirme bir tercih değil, şemanın temsil edebildiği tek davranış

`app update -env` için üç semantik düşünüldü: tamamen değiştir,
birleştir, birleştir + ayrı silme. Tartışma kullanılabilirlik üzerinden
başladı ve orada kalsaydı yanlış cevaba varacaktı — çünkü asıl kısıt
kullanıcı deneyimi değil, **tel formatı**.

proto3'te `map<string,string>` alanlarının **presence'ı yoktur** ve
`optional map` geçersizdir. Yani "hiç verilmedi" ile "boş harita
gönderildi" tel üzerinde **aynı şeydir**. Diğer dört güncellenebilir
alan (`domain`, `git_branch`, `health_path`, `replicas`) `optional`
sayesinde bu ayrımı taşıyor; harita taşıyamaz.

Sonuç: "tamamen değiştir" semantiği dürüstçe uygulanamaz. Uygulansaydı
`-env` yazmayan **her** güncelleme — yalnızca alan adını değiştiren bir
komut bile — uygulamanın bütün ortam değişkenlerini silerdi. Go
tarafına işaretçi eklemek bunu çözmez; tel üzerinde var olmayan bir
bilgiyi Go'da varmış gibi göstermek yalnızca hatayı gizlerdi.

Silme bu yüzden **ayrı bir alan** (`env_remove`): birleştirme tek başına
bir anahtarı kaldıramaz ve boş dizeye ayarlamak silmek değildir —
konteyner değişkeni "tanımlı ama boş" görür, "tanımlı mı" diye bakan
uygulama yanlış cevap alır.

Aynı anahtarın hem `env`'de hem `env_remove`'da geçmesi ÇELİŞKİ sayılıp
reddediliyor. Sessizce bir tarafı seçmek, kullanıcının iki niyetinden
hangisinin uygulandığını belirsiz bırakır ve belirsizlik er geç
haritanın gezilme sırasına bağlı bir hataya dönüşür.

**Taşınabilir ders:** bir API kararını kullanılabilirlik gerekçesiyle
savunmadan önce, şemanın o davranışı temsil edip edemediğine bakın.
Temsil edilemeyen bir semantik, ne kadar arzu edilirse edilsin,
uygulandığında sessiz veri kaybına dönüşür.

## K-082 — Env zinciri sekiz katman ve hiçbiri derleme hatası vermez

Ortam değişkeni desteği CLI → proto → doğrulama → depo → göç → rollout →
execclient → sürücü hattından geçiyor. Bu hattın herhangi bir halkasında
alanı düşürmek **derlemeyi kırmaz**: Go'da atlanan alan sıfır değerine
düşer.

En kritik halka `rollout.createReplica`. Ayrıcalıklı katman (executor
doğrulaması, `RedactEnv`, `dockerdrv.envList`) env'i aylardır destekliyor
ve çalışıyordu; eksik olan tek şey `CreateReplicaOptions`'a `Env`
yazılmasıydı. O satır olmadan şema, göç, doğrulama, denetim ve CLI'ın
hepsi doğru çalışır, `app show` değişkeni gösterir, komut "başarılı" der
— ve konteyner ortamsız doğar.

Bu, K-080'in birebir aynısı: **mekanizma bağlandı, son halkası
unutuldu.** Fark şu ki bu kez hata yazılmadan önce arandı ve önce testi
yazıldı.

`createReplica`'ya, alan listesinin elle tutulduğunu ve derleyicinin
yardım etmeyeceğini söyleyen bir uyarı eklendi. `Volumes` hâlâ aynı
durumda ve aynı tuzağı bekliyor.

## K-083 — Yeşil mutasyonun üçüncü sebebi bu kez de çıktı, ama farklı yerden

`mutate-env.sh` ilk koşusunda üç mutasyon yeşil kaldı ve **üçünün sebebi
farklıydı** — K-080'in listelediği üç kategorinin canlı bir örneği:

1. **Zayıf test (yanlış sebeple geçiyordu).** Bayt bütçesi testi
   `string(rune('A'+i))` ile anahtar üretiyordu; i>25 için `[`, `\`, `]`
   çıkıyor ve `validateEnv` bunları **anahtar deseninden** reddediyordu.
   Test "hata döndü" diye geçiyordu ama hata bütçe kontrolünden
   gelmiyordu — bütçeyi kaldıran mutasyon bu yüzden yeşil kaldı.
   Düzeltme: geçerli anahtarlar **ve** hatanın sebebini de iddia etmek.

2. **Eksik test.** `validateEnv`'i `validateAppSpec`'ten çıkaran mutasyon
   hiçbir testi kırmadı: bütün doğrulama testleri fonksiyonu **doğrudan**
   çağırıyordu. Fonksiyon kusursuz çalışıyor, hiç kullanılmıyordu.
   Düzeltme: geçersiz env ile `CreateApp`/`UpdateApp` RPC'lerini çağıran
   testler.

3. **Zayıf mutasyon.** `set["env"]` kontrolünü kaldıran mutasyon korunan
   özelliği **kırmıyor**: `-env` verilmediğinde `stringMapFlag` boş ama
   nil olmayan bir harita döndürüyor (ölçüldü), ve hem `isEmptyUpdate`
   hem `ChangesEnv` `len()`'e bakıyor — boş harita atamak ile hiç
   atamamak aynı sonucu veriyor. Mutasyon betikten ÇIKARILDI, kontrol
   kodda BIRAKILDI: niyeti belgeliyor ve yardımcı bir gün nil dönerse
   koruyacak.

Üçüncüsü `mutate-scaledown.sh`'deki elenen mutasyonla aynı sınıf. Kural
pekişti: **yeşil bir mutasyon bir bulgudur, bir arıza değil** — ama hangi
kategoriye düştüğü ölçülmeden karara bağlanamaz. "Testi güçlendir"
refleksi üçte birinde yanlış cevaptır.

## K-084 — Uyarı mesajını doğru alana yazmak

`app update -env` "kaydedildi ama konteynerler eski ortamla koşuyor"
uyarısı üretmek zorunda (Docker çalışan konteynerin ortamını
değiştiremez). Hazır bir alan vardı: `UpdateAppResponse.proxy_detail`.

Kullanılmadı. O alanın adı "ters vekil" diyor ve içine env mesajı
koymak alanın **adını yalancı** yapardı — K-079'un kaydettiği hatanın
alan adıyla yapılan hâli. Ayrıca iki uyarı **aynı anda** doğru olabilir:
hem alan adı hem env değişmiş bir güncelleme iki farklı şey söylemek
zorunda ve tek alan bunlardan birini yutardı.

`env_detail` açıldı. Maliyeti üretilmiş kodda birkaç satır; kazancı,
istemcinin hangi uyarının hangi mekanizmaya ait olduğunu bilmesi.

**Ayrıca ölçüldü:** `internal/pb/*` ayrıcalıklı yüzey bütçesinden
**hariç** (üretilmiş kod, ve betik dosyaların gerçekten üretilmiş
olduğunu doğruluyor). Yani `api.proto`'ya alan eklemenin bütçe maliyeti
**sıfır**. Hafızadaki "sıradaki iş bütçeye çarpacak" notu executor işleri
için doğru, bu iş için yanlıştı. Bütçe iş öncesi ve sonrası 2493'te
kaldı.

## K-085 — "Aynı son-mil şekli" varsayımı, ölçünce yarısı doğru çıktı

Kalıcı disk işi, env'in ikizi sanılıyordu ve hafızaya öyle yazılmıştı:
ayrıcalıklı katman hazır, eksik olan yalnızca sütun + şema alanı + CLI +
`createReplica`'da doldurma. İlk üçü doğruydu. Dördüncüsü eksikti.

**Ölçüm.** Canlı sunucuda:

```
docker run -v <kök>/_probe/data:/veri --user 101:101 alpine \
  sh -c 'echo x > /veri/test.txt'
→ sh: can't create /veri/test.txt: Permission denied
```

Sebep: hiçbir yerde `MkdirAll` yoktu. Bind kaynağı eksikse Docker onu
kendisi yaratıyor ve sahibi **root:root** oluyor. Panely'nin canlı
imajlarının ikisi `USER 101` ile koşuyor (`Config.User` okundu: `101`,
`101`, `""`).

Sonuç, env'de **karşılığı olmayan** bir arıza sınıfı: hacim bağlanır,
konteyner başlar, hiçbir hata çıkmaz, ve uygulama kendi kalıcı diskine
yazamaz. Belirti dağıtımda değil, uygulamanın kendi günlüğünde ve saatler
sonra görünür.

**Çözüm.** Executor, imajın `Config.User`'ını okuyup dizini o kimliğe
`chown` ediyor. Sayısal olmayan `USER` (ör. `nginx`) **açıkça
reddediliyor**: adı kimliğe çevirmek imajın `/etc/passwd`'ını okumayı,
yani ayrıcalıklı sürece bir dosya sistemi ayrıştırıcısı eklemeyi
gerektirirdi. Sessizce 0'a düşmek en kötü seçenekti — yazamayan bir
hacmi "hazır" ilan ederdi.

**Elenen seçenek: `0777`.** Ucuzdu ve bütçeye sığardı. Reddedildi çünkü
hacim kökü `drwxr-x--x`; `--x` sayesinde hosttaki herhangi bir kullanıcı
bilinen yola geçip yazabilirdi. "Tek yöneticili bir VPS'te önemsiz"
argümanı bu projenin kabul etmediği argümandır.

**Taşınabilir ders:** "X'in aynısı" demek bir hipotezdir, plan değil.
Hipotezi işe başlamadan önce ölçün — burada ölçüm 20 dakika sürdü ve
tasarımın yarısını değiştirdi.

## K-086 — Güvenlik denetçisinin şema taramasında kör nokta vardı

Hacim mesajını `common.proto`'ya taşımak değerlendirilirken ölçüldü:

```
exec.proto'ya   host_path eklendi → ✗ yakalandı
common.proto'ya host_path eklendi → "değişmezler korunuyor" ✓
```

`common.proto`'yu `exec.proto` içe aktarıyor ve `ResourceLimits`
doğrudan `ContainerCreateRequest`'in içinde duruyor. Yani yasak bir alan
oraya yazılsaydı **ayrıcalıklı şemanın parçası olurdu** ve kontrol yeşil
verirdi.

Bu, aynı betiğin **kod tarafında** çözdüğü hatanın şema tarafındaki
ikizi: K-034'te sabit yol listesi yüzünden yeni bir paket sessizce kapsam
dışı kalıyordu. Orada çözüm kapsamı derleyiciden türetmekti; burada
çözüm `import` satırlarından türetmek.

Düzeltmenin **kendi kanıtı** var: `check-exec-surface-test.sh`'e iki vaka
eklendi — içe aktarılan şemadaki yasak alan yakalanıyor, **ve** temiz bir
içe aktarma yanlış alarm üretmiyor. İkincisi olmadan "her içe aktarmada
patla" diyen bir uygulama da geçerdi.

`VolumeMount` sonuçta `exec.proto`'da BIRAKILDI ve api.proto'ya ayrı bir
`AppVolume` kondu. Tarama artık içe aktarmaları kapsasa da, güvenlik
sınırını tarif eden mesajların tek bir denetlenebilir dosyada durması
tercih edildi — ve kullanıcıya görünen sözleşmenin değişmesi ayrıcalıklı
beyaz listeyi kendiliğinden değiştiremiyor.

## K-087 — Ders taşındı: 26 mutasyonun 26'sı İLK koşuda yakalandı

`mutate-env.sh` ilk koşusunda üç mutasyon yeşil kalmıştı (K-083).
`mutate-volumes.sh` ilk koşusunda **hiçbiri** kalmadı. Fark tesadüf
değil; env'de öğrenilen üç şey baştan uygulandı:

1. **Depo testleri diskten okuyor.** env'de `UpdateApp`'in DÖNÜŞÜNE bakan
   testler, SQL hiç yazmasa bile geçiyordu. Hacim testleri en baştan
   `GetApp` ile yeniden okuyor.
2. **Doğrulama RPC seviyesinde de sınanıyor.** env'de bütün doğrulama
   testleri fonksiyonu doğrudan çağırıyordu, yani `validateAppSpec`'ten
   çağrıyı silmek hiçbir testi kırmıyordu.
3. **Her iddianın bir kontrol grubu var.** "Hacimsiz uygulamaya hacim
   uydurulmuyor", "temiz içe aktarma yanlış alarm üretmiyor",
   "`:rw` salt-okunur yapmıyor" — hepsi "her zaman evet de" diyen bir
   uygulamayı eleyen testler.

Ders, mutasyon sayısını artırmak değil: **bir kez ölçülen zayıflık
sınıfını bir sonraki işe ŞABLON olarak taşımak.**

## K-088 — Silme komutu NE SİLMEDİĞİNİ de söylemeli

`app delete` hacim verisine dokunmuyor. Bu bilinçli: geri alınamaz bir
veri kaybının tek bir komutun yan etkisi olarak gerçekleşmesi bu projede
kabul edilmiyor (aynı çizgi `-volume-rm`'de de geçerli — o da yalnızca
bağlamayı kaldırıyor).

Ama **sessiz kalmak** da kabul edilemezdi. Kullanıcı uygulamayı
sildiğinde diskin de gittiğini varsayar; varsaymadığında bile nerede
durduğunu bilmez. Aylarca farkına varmadan yer tüketir.

Yanıt artık `volumes_kept` taşıyor ve CLI onu açıkça basıyor:
"N hacmin VERİSİ DİSKTE DURUYOR (silinmedi)".

Mesaj **yolu adlandırmıyor** ve bu da kasıtlı: hacim kökü executor'ın
yapılandırması, panelyd onu bilmiyor. Bilmediği bir yolu yazmak
doğrulanmamış bir iddia olurdu — K-079'un sınıfı.

**Taşınabilir ders:** "ne yapıldı" kadar "ne yapılmadı" da çıktının
parçasıdır. Bir komutun dokunmadığı şey, kullanıcının dokunulduğunu
sandığı şeyse, susmak yanlış bilgi vermekle aynı kapıya çıkar.

## K-089 — "Budama = imaj silme" varsayımı ölçünce çöktü: sorun günlüktü

Plan aylardır şunu diyordu: imajlar hiç silinmiyor, o yüzden bir
`ImageRemove` RPC'si gerekiyor, o yüzden ayrıcalıklı yüzey bütçesinde
kavga çıkacak. Kod yazmadan önce canlı sunucu ölçüldü ve plan çöktü.

### Ölçüm

```
/var/lib/docker                    408 MB
├─ containers/  (JSON günlükler)   289 MB   ← %71
└─ rootfs/      (BÜTÜN imajlar)    119 MB
```

En büyük dört günlük:

```
panely_portfolio_r5_0   ÇALIŞIYOR   110 MB
panely_web_r1_0         ÇALIŞIYOR    69 MB
panely_pfprobe_r3_0     durmuş       68 MB
panely_pfprobe_r1_0     durmuş       33 MB
```

Yani **tek bir konteynerin günlüğü, sunucudaki bütün imajların toplamından
büyüktü.** Planlanan iş, son 14 bütçe satırını üç sorunun EN KÜÇÜĞÜNE
harcayacaktı.

### ⚠ `docker images` ve `docker system df` bu ölçüm için KULLANILAMAZ

İlk bakış yanıltıcıydı: `docker images` 18 adet `<none>` imaj gösteriyordu
ve neredeyse hepsi **520 MB** yazıyordu. Toplasan ~9 GB eder — oysa disk
toplam 4.5 GB doluydu.

Sebep: paylaşılan katmanlar her imaja AYRI AYRI sayılıyor. Aynı çelişki
`docker system df` çıktısında da göründü:

```
Images   27   5   1.112GB   RECLAIMABLE: -8.495e+08B (-76%)
```

**Negatif geri kazanılabilir alan.** Bir araç imkânsız bir sayı basıyorsa
ölçtüğü şey aradığın şey değildir. Gerçeği `du -sh` söyledi.

Bu K-084'ün akrabası ama yeni bir sınıf: orada yanlış ALANA yazılmıştı,
burada **doğru araç yanlış soruyu cevaplıyordu.**

### Çözüm ve neden bu şekli aldı

`HostConfig.LogConfig` sürücüde **sabit politika** olarak yazıldı:
`json-file` + `max-size=10m` + `max-file=3` → konteyner başına ≤ 30 MiB.

Şekil CapDrop/PidsLimit ile birebir aynı ve sebebi de aynı: Docker'ın
varsayılan günlük tavanı YOKTUR, yani alanı yazmamak "sınırsız"ı seçmek
demek. Sürücüdeki öteki sertleştirmeler alanı HİÇ TANIMLAMAYARAK çalışıyor
(`Privileged`, `CapAdd`, `Devices`); bu öyle çalışamaz, pozitif ifade şart.

`Type` alanı da yük taşıyor ve yazılmaması iki şeyi birden kırardı:
host'un daemon'ı varsayılan sürücüyü değiştirmişse `max-size` geçersiz bir
seçenek olur **ve** `ContainerLogs` yalnızca json-file okuyabildiği için
`panely logs` çalışmaz.

Proto'ya alan EKLENMEDİ: çağıran günlük politikası isteyemez, executor
kendi kararını uygular. Tasarım kuralı 3 korunuyor.

### Rotasyon `panely logs`'u kırıyor mu? — ölçüldü, hayır

```
max-size=1m max-file=3 → docker logs 15.022 satır   diskte 2.3 MB (.log .log.1 .log.2)
KONTROL rotasyonsuz    → docker logs 60.000 satır   diskte 9.0 MB
```

Okuma döndürülmüş dosyaları da kapsıyor. Takas açık ve kabul edildi:
tavanın ötesindeki ESKİ geçmiş silinir. Kontrol grubu olmadan "15.022
satır okundu" tek başına hiçbir şey söylemezdi — 60.000'e karşı okunduğu
için anlamlı.

### İki testi BİRBİRİNE BAĞLAMAK gerekti

İlk hâlde mekanizma testi gövdeyi okuyordu ("max-size boş değil"), sınır
testi sabitleri okuyordu ("10m makul"). İkisi bağlı değildi ve arada
**delik** vardı: gövdeye elle `"max-size": "0"` yazan bir değişiklik
birinci iddiayı geçer (alan dolu), sabitlere dokunmadığı için ikinciyi de
geçer, ve tavan sessizce kalkar.

Mekanizma testi artık gövdeyi SABİTLE karşılaştırıyor. Zincir kapandı:
gövde sabiti taşıyor + sabit sınırlı ⇒ gövde sınırlı. Mutasyon betiğinde
üç mutasyon tam olarak bu deliği ölçüyor ve delik kapanmadan önce
yeşil geçiyorlardı.

**Taşınabilir ders:** iki test aynı değişmezin iki yarısını koruyorsa,
aralarındaki bağ da sınanmalı. Ayrı ayrı yeşil olmaları birleşimlerinin
yeşil olduğunu göstermez.

### ⚠ Sekiz mutasyon betiği CI'da HİÇ KOŞMUYORDU

Bu iş sırasında bulundu: `scripts/mutate-*.sh` ailesi aylardır vardı ama
`ci.yml` hiçbirini çağırmıyordu. Yalnızca elle çalıştırılan bir betik
guard değildir — koruduğu değişmez sessizce kırılır, rozet yeşil kalır.
K-071'in ("yeşil kalan mutasyon") bir üst katmanı: mutasyon hiç
koşmuyorsa yeşil kalıp kalmadığı da bilinmiyor.

Yeni `mutation` işi betikleri **glob'la** buluyor, liste tutmuyor — liste
tutmak yeni betiğin unutulmasına davetiye olurdu, yani bu işi doğuran
hatanın aynısı. İki kendi-kendini-sınama var: boş glob reddediliyor
(9 betikten az bulunursa hata) ve koşu sonunda `git diff --exit-code` ile
ağacın temiz döndüğü kanıtlanıyor (bozuk bir `restore`, SONRAKİ betiğin
ölçümünü sessizce geçersiz kılardı).

### ⚠ Mevcut konteynerler ETKİLENMEZ

Günlük yapılandırması oluşturma anında sabitlenir; env ve hacimlerle aynı
sınıf. Canlı `portfolio_r5_0` ve `web_r1_0` **yeniden dağıtılana kadar**
110 MB ve 69 MB'lık günlüklerini büyütmeye devam eder. Politikayı indirip
"disk sınırlandı" demek K-088'in reddettiği şekil olurdu; bu yüzden iş,
üç canlı uygulamanın yeniden dağıtımı ve `du` ile ölçülen düşüşle
bitiyor.

### Bütçe: 2486 → 2498, ve küçültme kuyusu kurudu

Rotasyon 12 ayrıcalıklı satıra mal oldu. **2 satır kaldı.**

16 Eylül'de `deadcode` 73 satır açmıştı; bu sefer aynı komut üç aday
buldu ve üçü de işe yaramaz: `audit.Verifier.Count` (1 satır ama api ve
store KULLANIYOR, taşınamaz — `audit.Verifier`'ın metodu),
`audit.VerifyAll` (~8 satır, audit'in kendi meşru API'si) ve
`sdnotify.Status` (1 satır, panelyd kullanıyor).

**Bir sonraki executor işi — imaj budama ya da denetim zinciri çapraz
doğrulaması — gerçek bir limit-yükseltme kararıyla karşılaşacak.**
Betiğin kendi kuralı gereği o karar, küçültmenin neden tercih
edilmediğinin yazılı gerekçesini ister; bu paragraf o gerekçenin
ölçülmüş hâlidir.

## K-090 — Budamanın saklama kümesini CANLI SUNUCU doğruladı

`panely prune` saklama politikası: **aktif sürüm + bir önceki AKTİF
sürüm**. Gerisi durdurulup siliniyor.

İki tane, daha azı değil. K-061 duran konteynerleri kasten biriktiriyor
çünkü geri alma duran bir konteyneri **başlatıyor** (saniyeler), imajdan
kurmuyor (dakikalar). Geri alma hedefini budamak, K-061'in bütün
gerekçesini çökertirdi — üstelik "budama başarılı" diyerek.

### Gerçek veri, tasarım kararını kanıtladı

"Bir önceki" dağıtım GEÇMİŞİNDEN okunuyor, `releases.seq`'ten değil. Bu
ayrım teorik değildi; canlı sunucuda `portfolio`'nun geçmişi şöyleydi:

```
seq  sürüm  aktif oldu            bıraktı
 3   r3     2026-08-14 21:29      2026-09-01 18:03
 4   r4     2026-09-01 18:03      2026-09-01 18:04
 5   r3     2026-09-01 18:04      2026-09-01 18:05
 6   r4     2026-09-01 18:05      2026-09-01 18:07
 7   r3     2026-09-01 18:07      2026-09-01 18:08
 8   r5     2026-09-01 18:08      HÂLÂ AKTİF
```

1 Eylül'deki geri alma denemeleri sürüm sırasını aktivasyon sırasından
ayırmış. En son BIRAKAN sürüm **r3**, r4 değil — yani `panely rollback`
r3'e gider.

`releases.seq` kullanan bir uygulama r4'ü korur ve **r3'ü silerdi**:
geri alma hedefinin ta kendisini. Budama "başarılı" der, hata aylar
sonra rollback yavaşlayınca görülürdü.

Göç 0005 tam olarak bu ayrım için yazılmıştı; burada ilk kez bir
TÜKETİCİSİ oldu ve gerekçesi gerçek veriyle doğrulandı.

### Ayrıcalıklı yüzey: 0 satır

`ContainerRemove` RPC'si zaten vardı (`app delete` kullanıyor). Eksik
olan tek şey POLİTİKAYDI ve politika `internal/api`'de — executor'ın
içe aktarma grafiğinin dışında. Yüzey 2498'de kıpırdamadı.

**Taşınabilir ders:** yeni bir yetenek her zaman yeni bir RPC istemez.
Önce var olan yüzeyin ne kadarının kullanılmadığına bakmak, bütçe
tartışmasını tamamen gereksiz kılabiliyor.

### `app_id` ZORUNLU — boş "hepsi" DEĞİL

proto3'te `string` presence taşımaz: "gönderilmedi" ile "boş
gönderildi" telde ayırt edilemez (K-081'in aynı kökü). Boşu "bütün
uygulamalar" saysaydık, alanı doldurmayı unutan bir çağıran **yıkıcı**
bir işlemi her uygulamaya uygulatırdı — hata almadan.

"Hepsini buda" isteği CLI'da `-all` bayrağı ve `ListApps` üzerinden bir
döngü. Orası ayrıcalıksız kod; oradaki bir hata geri alınabilir, şemadaki
bir belirsizlik değil.

Aynı akıl yürütme fail-closed'da da geçerli: aktif sürüm okunamıyorsa
hiçbir şeye dokunulmuyor. "Korunacak sürüm yok, öyleyse hepsini sil",
`app delete`'in yıkıcılığını kapısız bir komuta kaçırmak olurdu.

### ⚠ Bir mutasyon, SEKİZ testin göremediği bir deliği ölçtü

"`PreviousActiveRelease` hatası sessizce yutuluyor" mutasyonu sekiz
testin sekizini de **yeşil** geçti. Sebep: `default:` dalı testte hiç
uyarılmıyordu, çünkü sahte depo yalnızca başarı ya da
`ErrNoPreviousDeployment` döndürüyordu — üçüncü bir hata tipi hiç
üretilmiyordu.

Yutulduğunda ne olurdu: geçici bir okuma hatasında saklama kümesi
`{aktif}` olarak kalır ve budama **geri alma hedefini siler.** Sessiz,
yıkıcı, ve başarılı görünerek.

Düzeltme `deploymentReader` arayüzü oldu. Gerekçe Executor arayüzüyle
birebir aynı: **başarısızlık yolları ancak cevap kontrol edilebilirse
sınanabilir.** Somut `*store.Store`'a bağlı kalındığı sürece o dalı
uyarmanın hiçbir yolu yoktu.

### ⚠ Betiğin KENDİSİNDE iki kusur çıktı

**1. `-run` süzgeci yeni testi kapsamıyordu.** Yeni test
`TestKeepSetFailsOnUnexpectedDeploymentError` adındaydı, süzgeç ise
`TestPrune`. Test yazıldıktan sonra bile mutasyon yeşil kaldı ve sebep
kodda değil ÖLÇÜM ARACINDAYDI. K-071'in tam tekrarı.

**2. Bir mutasyon ZAYIF çıktı.** "Saklama kümesi yalnızca aktif sürümü
tutuyor" mutasyonu erken bir `return` ekliyordu; `prev` kullanılmadan
kaldığı için **derleyici** hata veriyordu ve `go test` sıfırdan farklı
dönüyordu. Betik bunu "yakalandı" sayıyordu ama yakalayan test değil
derleyiciydi.

**Yanlış sebeple kırmızı, yanlış sebeple yeşil kadar değersizdir.**
Mutasyon gerekçesiyle çıkarıldı; aynı değişmezi derlenebilir kod üreten
başka bir mutasyon zaten ölçüyor.

### Canlı ölçüm: 292 MB → 6.0 MB

```
budama öncesi   /var/lib/docker/containers   292 M   16 konteyner
budama sonrası                               186 M    7 konteyner
yeniden dağıtım + ikinci budama                6 M    8 konteyner
```

Kontrol grubu sağ kaldı: `elastic_poincare` ve `strange_nash` — Panely
etiketi taşımayan iki konteyner — hiç dokunulmadan duruyor. Testte de
adlarıyla aranıyorlar; sayı saymak yetmezdi, "9 kaldırıldı" iddiası
yanlış dokuzu kaldırılsa da geçerdi.

Rotasyonun uygulandığı da ayırt edici şekilde ölçüldü:

```
YENİ konteyner       map[max-file:3 max-size:10m]
politika ÖNCESİ      map[]
```

İkisi aynı çıksaydı ölçüm hiçbir şey söylemezdi.

### ⚠ Eski bir konteyner saklama kümesindeyse logu BİR TUR daha kalır

Yeniden dağıtımdan sonra eski konteyner geri alma hedefi oluyor ve
politika onu korumak zorunda — devasa logu dahil. Diskin gerçekten
düşmesi için İKİ tur dağıtım gerekti.

Bu bir kusur değil, politikanın doğru sonucu; ama "rotasyonu indirdim,
disk sınırlandı" demek yanlış olurdu. Sunucuda hâlâ bir tane
politika-öncesi konteyner var (`pfprobe_r6`, geri alma hedefi) ve bir
sonraki dağıtımda düşecek.

## K-091 — Yedekleme ve geri yükleme: yerel, zamanlı, SINANMIŞ dönüş

Kontrol düzlemi veritabanı artık saatlik yedekleniyor ve yedekten
GERİ DÖNÜŞ YOLU var. Üç parça: `Store.Snapshot` (VACUUM INTO, ayrı
dizin, 24 tane saklanır), `store.Restore` (doğrula → güvenlik kopyası →
yan dosyaları sil → yerine koy) ve `panely backup create|list`.

Kabul ölçütü yedeğin VARLIĞI değil, GERİ DÖNÜŞÜN sınanmasıydı — K-078
bunu bir kez öğretmişti ve o ders burada da geçerli.

### Ayrıcalıklı yüzey: 0 satır (ölçüldü, tartışılmadı)

Bütçe 2498/2500'dü, yani iki satır kalmıştı ve bu dilim büyük
görünüyordu. Tartışmaya girmeden önce kapsam ÖLÇÜLDÜ:

```
go list -deps ./cmd/panely-exec | grep panely
→ audit, dockerdrv, pb, pbconv, version, exec, sdnotify,
  grpcserve, logutil, peercred, sockets
```

`internal/store`, `internal/api` ve `cmd/panely` bu listede YOK. Yedek
kodu tamamen bütçe dışı bir bölgede yaşıyor. Yüzey 2498'de kıpırdamadı.

**Taşınabilir ders (K-090'ın ikizi):** bütçe tartışmasına girmeden önce
işin bütçenin İÇİNDE olup olmadığı ölçülmeli. İki iş üst üste bütçeyi
hiç kıpırdatmadan bitti.

### Hacim verisi KAPSAM DIŞI — ve bu ölçülerek saptandı

Varsayım değil, ölçüm. Canlı sunucuda:

```
drwxr-x--x root:panely   /var/lib/panely/volumes
drwxr-x--- root:root     /var/lib/panely/volumes/pfprobe
drwxr-x--- 101:101       /var/lib/panely/volumes/pfprobe/veri

sudo -u panely ls /var/lib/panely/volumes/pfprobe/veri/
→ Permission denied
```

panelyd (uid 999) uygulama dizinine **traverse bile edemiyor**: engel
`veri` dizininde değil, bir üstündeki `root:root 0750`'de. Yani hacim
yedeği yetkisiz daemon'dan İMKÂNSIZ; ya yeni bir executor RPC'si
(bütçe) ya da hacim dizinlerinin `panely` grubuna açılması gerekir —
ikincisi "panelyd uygulama verisini okuyamaz" güvencesini takas eder ve
bu kullanıcının kararıdır, benim değil.

Bu yüzden kapsam dışılık ÜÇ yerde birden yazılı: `CreateBackupResponse`
içinde bir alan, CLI çıktısında bir uyarı satırı, ve `--restore`
sonrasında stderr'e bir uyarı. K-088'in dersi: kullanıcı "yedek aldım"
deyince her şeyin yedeklendiğini varsayar.

### Uzak yedek (R2) neden bu dilimde yok

panelyd'nin systemd birimi `IPAddressDeny=any` + yalnızca
`172.16.0.0/12` veriyor. Yani daemon internete ULAŞAMIYOR — R2'ye
yükleme, ağ politikasının gevşetilmesini gerektiren AYRI bir karar.
Master spec §9 Litestream'i Faz 5'e koyuyor ve o sıralama doğru.

### Mutasyon testi, ASIL iddiayı çürüttü

`TestRestoreRemovesStaleWAL` bu dilimin gurur duyduğum testiydi: bayat
bir WAL üretip geri yüklemenin sessizce etkisiz kalmadığını sınıyor.
Mutasyon betiği yan dosya silmeyi TAMAMEN kaldırdı ve test **YEŞİL
KALDI**.

Sebep ölçüldü: `safetyCopy` veritabanını açıp kapatıyor, SQLite temiz
kapanışta WAL'i checkpoint edip yan dosyaları KENDİSİ siliyor.

```
safetyCopy ÖNCE : -wal var, -shm var
safetyCopy SONRA: -wal yok, -shm yok
```

Yani test, silmenin çalıştığını değil SONUCUN doğru olduğunu
kanıtlıyordu. İkisi aynı şey değil. Bu, K-080'in üç sebebinden
üçüncüsü: gizli kod tutarsızlığı.

Silme yine de gerekli — ama yalnızca güvenlik kopyası KOŞMADIĞINDA:
`.db` yokken yan dosyalar duruyorsa (operatör bozuk dosyayı kenara
aldı) hiçbir şey checkpoint etmez.
`TestRestoreRemovesSidecarsWhenNoSafetyCopy` tam o yolu sınıyor ve
mutasyonu yakalıyor.

### integrity_check'in NE YAKALAMADIĞI ölçüldü

Doğrulayıcının ilk yorumu "sayfa düzeyinde bozulmayı da yakalar"
diyordu. **Yanlıştı.** SQLite sayfa başına sağlama tutmuyor:

| bozulma | integrity_check |
|---|---|
| 1024–2048 XOR (sayfanın boş alanı) | **"ok"** |
| 2. sayfa sıfırlandı | `btreeInitPage() returns error code 11` |
| kuyruk XOR | hata: `disk image is malformed` |
| dosya kesildi | hata: `disk image is malformed` |
| başlık XOR | hata: `file is not a database` |

Güvence "bit düzeyinde sağlam"a değil, "açılabilir ve yapısı tutarlı"ya
eşit. Yorum düzeltildi.

Bu ölçüm iki testi de düzeltti: hem "bozuk dosya reddedilir" testi
yanlış bozulma biçimi kullanıyordu, hem de `result != "ok"` dalı hiç
çalışmıyordu (kesilmiş dosya HATA veriyor, metin değil).

### Mutasyon betiğinin kendisi de zayıf çıktı

`mutate-restore.sh` 11 mutasyon taşıyor. İlk turda BEŞİ yeşil kaldı ve
üçü farklı sebepten:

- **zayıf test:** `SnapshotDir` mutasyonu, testin beklentiyi sınanan
  fonksiyonun kendi çıktısıyla karşılaştırmasından geçti — totolojik
  iddia. Beklenti artık elle yazılıyor.
- **zayıf mutasyon:** "şema sorgusunun hatası yutuluyor" davranışı hiç
  değiştirmiyordu; hemen ardından gelen `n == 0` kontrolü reddi yine
  üretiyor. İki kontrol birbirini yedekliyor, yani mutasyon gerçek bir
  kusur değildi. Yerine şema doğrulamasının TAMAMINI kaldıran mutasyon
  kondu.
- **gizli tutarsızlık:** yukarıdaki WAL bulgusu.

K-080 bu üç sebebi ayrı ayrı saymıştı; bu dilimde ÜÇÜ BİRDEN aynı
betikte çıktı.

### Geri yükleme neden RPC değil

Çalışan daemon'ın altından veritabanını çekmek, açık dosya tanıtıcısı
eski inode'u tuttuğu için "geri yükledim ama hiçbir şey değişmedi"
durumunu üretir. `panelyd --restore <yedek>` sunucuda, daemon KAPALIYKEN
koşuyor ve soketi yoklayarak bunu DOĞRULUYOR (soket dosyasının varlığı
yetmez — temiz kapanmayan daemon onu geride bırakır; ölçülen şey
bağlanabilirlik).

`panely` CLI'ı da kullanılamazdı: o istemci makinesinde duruyor ve
api.sock üzerinden konuşuyor — yani tam da kapalı olması gereken
daemon'a.

### CANLI SUNUCU doğrulaması (17 Eyl)

Binary `/proc/<pid>/exe` ile doğrulandı (`systemctl is-active` YETMEZ —
[[service-active-does-not-prove-new-binary]]):

```
md5sum /proc/3722166/exe → 481283f8ba02dd85a58bad4b1847c783
yerel bin/linux-amd64/panelyd → 481283f8ba02dd85a58bad4b1847c783
```

Açılış yedeği alındı: 131.072 bayt, **12,7 ms**, dizin `0700 panely:panely`.
Sıfır yeniden başlatma, journal temiz, `panely.erkanrzgc.dev` → 200.

#### Geri yükleme TATBİKATI — üretime dokunmadan

Geri yükleme üretim veritabanını takas eden yıkıcı bir işlem. Tatbikat
bu yüzden `--db` ile AYRI bir kopya üzerinde koştu: gerçek binary,
gerçek dosya sistemi, gerçek SQLite, sıfır üretim riski.

Ayırt edici olması için tatbikat veritabanına üretimde OLMAYAN bir
işaretçi kondu:

```
ÖNCE : ISARETCI: geri-yukleme-oncesi   · uygulama sayısı 3
SONRA: isaretci YOK (no such table)    · uygulama sayısı 3
```

İşaretçi gitti, uygulamalar kaldı — yani dosya gerçekten değişti ve
yedeğin içeriği sağlam.

**En güçlü kanıt güvenlik kopyasında:** içinde İKİ işaretçi de var,
`wal-icinde` dahil. O satır WAL modunda yazılmıştı. Yani `VACUUM INTO`,
ham `cp`'nin KAYBEDECEĞİ WAL'deki yazmaları gerçekten taşıyor — bu
dilimin tasarım gerekçesi canlıda ölçülmüş oldu.

Geri yüklemeden sonra dizinde yalnızca `panely.db` ve `backups/` kaldı;
yan dosyalar yok.

#### Denetim zinciri: kasıtlı eylem girer, zamanlayıcı girmez

```
121 | backup.create | {"bayt":"131072","dosya":"panely-20260917T153535Z.db"}
```

Parametre yalnızca dosya ADINI taşıyor, tam yolu değil. Kontrol
grubuyla doğrulandı (`app.prune` satırları dolu döndü) — ilk sorgu
yanlış tablo adı kullanmıştı ve kontrol grubu boş sonucu "sızıntı yok"
diye okumamı ENGELLEDİ.

Zamanlı yedek zincire GİRMİYOR, yalnızca `panely backup create`
giriyor: canlıda ölçüldü (açılış yedeği journal'da var, zincirde yok).
Saatte bir otomatik kayıt yılda ~8.760 satır demek ve asıl önemli
girdileri boğardı.

#### Bu dilimin KAPATMADIĞI şey

- **Hacim verisi** — ölçülerek kapsam dışı bırakıldı (yukarıda).
- **Uzak kopya** — yedekler sunucunun KENDİ diskinde. Disk ölürse
  yedek de ölür. `IPAddressDeny=any` yüzünden panelyd dışarı
  konuşamıyor; çözüm ya ağ politikası ya sunucu dışından `rsync`/
  Litestream. Master spec bunu Faz 5'e koyuyor.
- **Zamanlayıcı daemon'a bağlı** — panelyd çökmüşse yedek de alınmaz.
  Sıradaki iş (alarm) bunu görünür kılacak.

### CI, mutasyonun YANLIŞ SEBEPLE yakalandığını gösterdi

Yerelde (Windows) `mutate-restore.sh` 11/11 yakalıyordu. CI'da (Linux)
biri kaçtı:

```
KIRMIZI OLMADI: damga değişken genişliğe çevrildi
```

Mutasyon `snapshotStamp`'i `20060102T150405Z`'den RFC3339Nano'ya
çeviriyor. Windows'ta yakalanmasının sebebi **sıralamanın bozulması
değildi**: RFC3339Nano dosya adına `:` koyuyor, Windows bu karakteri
dosya adında kabul etmiyor, `VACUUM INTO` başarısız oluyor ve test
kırmızıya dönüyordu. Linux `:` kabul ediyor, dosyalar oluşuyor — ve
testin kullandığı zamanlar TAM DAKİKA olduğu için saniye altı kısım her
zaman boş kalıyor, yani damgalar zaten eşit genişlikte çıkıyor ve
sıralama bozulmuyordu.

Yani mutasyon iki platformda da testin **iddia ettiği şeyi**
sınamıyordu.

Düzeltme, biçimin kendisini ölçen bir test:
`TestSnapshotStampIsFixedWidth` saniye altı kısımları KASTEN farklı
zamanları biçimlendirip uzunluklarının eşit olduğunu doğruluyor
(ve dosya adında geçersiz karakter bulunmadığını). Mutasyon artık doğru
sebeple yakalanıyor: `uzunluk 22, 20 bekleniyordu`.

**Taşınabilir ders:** yakalanan bir mutasyon da sorgulanmalı. K-080
"yeşil kalan mutasyonun üç sebebi"ni sayıyordu; bunun simetriği de var:
**kırmızıya dönen bir mutasyon, beklenen sebeple dönmemiş olabilir.**
Platform farkı bu sınıfı görünür kılan en ucuz araç — mutasyon
betiklerinin CI'da (Linux) koşması, yerel Windows koşusunun tek başına
yeterli olmadığını kanıtladı.

### Budama ÜRETİM YOLUNDAN hiç koşmamıştı

Budamayı sınayan bütün testler `snapshotAt`'i çağırıyordu — yani saati
enjekte edilen TEST yolunu. Üretimde çağrılan `Snapshot()` ise
`time.Now()` kullanıyor ve budamayı ilk kez **24 yedek biriktikten
sonra**, yani kurulumdan bir gün sonra tetikliyor.

Kısacası üretim girişi hiç budama yapmamıştı: ne yerelde, ne canlıda.
Bir hata olsaydı 24 saat sonra, GERÇEK yedekler silinirken ortaya
çıkardı.

Canlı sunucuda ölçüldü. 30 sentetik yedek + 3 gerçek yedek biriktirilip
panelyd yeniden başlatıldı (açılış yedeği → `Snapshot` →
`pruneSnapshots`):

```
ÖNCE : panely-*.db 33 · pre-restore-*.db 1 · göç yedeği 2
SONRA: panely-*.db 24 · pre-restore-*.db 1 · göç yedeği 2
en eski kalan: panely-20260911T000000Z.db  (01–10 silindi)
```

Üç ayrı ad uzayının birbirine karışmadığı da böylece ÖLÇÜLDÜ, akıl
yürütmeyle değil: budama yalnızca kendi desenine dokundu, geri yükleme
güvenlik kopyasına ve göç öncesi yedeklere dokunmadı.

Testte de kapatıldı: `TestSnapshotPrunesViaProductionPath` eski adlı
dosyalar biriktirip GERÇEK `Snapshot`'ı bir kez çağırıyor, ve
`mutate-restore.sh`'a "üretim yolunda budama çağrısı kaldırıldı"
mutasyonu eklendi (12/12 yakalanıyor).

**Taşınabilir ders:** saati enjekte edilebilir yapmak testi mümkün
kılıyor ama bir tuzak da kuruyor — bütün testler enjekte edilen yolu
kullanırsa, ÜRETİM girişi hiç sınanmamış olur. En az bir test gerçek
girişten geçmeli.

### Bilinen ve kabul edilen: kurulum yolu iki yerde yazılı

`panely backup list` çıktısı geri yükleme yordamını yazarken
`/usr/local/lib/panely/panelyd` yolunu **sabit** taşıyor
(`cmd/panely/backup.go`), oysa gerçek kurulum yolu systemd biriminde
duruyor. Bugün doğru ve tatbikat tam o yola karşı koştu, ama bu
`--config /etc/panely/panelyd.toml` yarasıyla aynı sınıf: iki yer, tek
doğruluk kaynağı yok.

Bilerek kontrol YAZILMADI — çıktı metni için birim dosyasını ayrıştıran
bir test, koruduğundan fazla kırılganlık getirirdi. Kayıt burada dursun.

## K-092 — Alarm: TESPİT bitti, TESLİMAT ayrı bir karar

> ✅ **K-095 bu kayda "ölçülmemiş iddia" işareti koymuştu — O İŞARET
> YANLIŞTI, bkz. K-099.** `panely alarms` çıktısına dair iki blok da
> 17 Eyl **20:12:46Z** ve **20:15:05Z**'te, yerel `bin/panely.exe` ile
> `panely-client@` SSH taşıması üzerinden gerçekten koştu — bu kayıt
> 20:16:43Z'te yazıldı. Kaydın tamamı geçerlidir.

Dört arıza koşulu artık kenar tetiklemeli olarak bildiriliyor:
`heal_exhausted`, `backup_failed`, `proxy_unreconciled`, `disk_low`.
Hedef journal ve `panely alarms`.

### Dilim neden ikiye bölündü

Alarmın iki bağımsız yarısı var: **tespit** (hangi koşul, hangi eşik,
ne zaman) ve **teslimat** (baytları Telegram'a götürmek). İkincisinin
bir duvarı var ve duvar ÖLÇÜLDÜ:

```
systemd-run --uid=panely --property=IPAddressDeny=any \
            --property=IPAddressAllow=172.16.0.0/12 \
            curl https://api.telegram.org/
→ status=6   (couldn't resolve host)

KONTROL GRUBU — aynı istek kısıtsız:
→ 302
```

Kontrol grubu şart: `status=6`'yı tek başına okumak "sunucunun
internet'i yok" diye de yorumlanabilirdi. İkisi birlikte, engelin
politikanın kendisi olduğunu kanıtlıyor.

Teslimat için ya panelyd'nin ağ politikası gevşetilmeli (ele geçirilen
daemon'a dışarı sızma yeteneği vermek demek) ya ayrı bir gönderici
süreç yazılmalı. İkisi de bu dilimden büyük ve ikisi de kullanıcının
kararı. Tespit o kararı beklemek zorunda değil — ve teslimatı önce
yapmak, hangi alarmların doğru olduğunu bilmeden boru döşemek olurdu.

### Ayrıcalıklı yüzey: yine 0 satır

`go list -deps ./cmd/panely-exec | grep panely` çıktısında
`internal/health` YOK. Üç iş üst üste (K-090 budama, K-091 yedekleme,
K-092 alarm) bütçeyi hiç kıpırdatmadan bitti; yüzey 2498'de duruyor.

### Kenar tetikleme neden VERİTABANINDA

Alarm durumu panelyd'nin ömründen UZUN yaşamak zorunda. Bellekte
tutulsaydı `Restart=on-failure` ile çöküp kalkan bir daemon her
açılışta BÜTÜN alarmları yeniden ateşlerdi — yani en çok gürültüyü tam
da en kötü durumda üretirdi.

Tekilleştirme uygulama mantığında bir `if` ile değil, BİRİNCİL ANAHTAR
çakışmasıyla yapılıyor (`ON CONFLICT(id) DO NOTHING`): iki eşzamanlı
yükseltme aynı satırı hedefler ve yalnızca biri kazanır.

`since` KORUNUYOR: üzerine yazan bir uygulama, üç gündür bozuk olan bir
şeyi her turda "az önce bozuldu" diye gösterirdi.

### "Bir kez bildir" kuralının açtığı boşluk

Kural tek başına "kötüleştiğini haber verme"ye dönüşüyordu: %9 boş
diskle uyarı açılır, disk %3'e inince ikinci yükseltme sessizce
yutulurdu. `EscalateAlarm` bunu kapatıyor — ciddiyet ARTIYORSA satır
güncellenir ve yeniden bildirilir.

Tersi YAPILMIYOR: kritikten uyarıya düşürme yok. Eşiğin etrafında gidip
gelen bir koşul aksi hâlde her turda ciddiyet değiştirirdi.

Aynı gerekçe disk eşiklerinde HİSTEREZİS olarak duruyor: alarm %15'te
açılıyor ama ancak %20'nin üstünde kapanıyor. Aradaki bant kasten
"ne aç ne kapat" bölgesi.

### Ölçemiyorsak alarm AÇMIYORUZ

Executor'a ulaşılamadığında ya da disk toplamı sıfır okunduğunda alarm
durumu DEĞİŞTİRİLMİYOR. "Ölçemedim" ile "disk doldu" aynı şey değil ve
birincisini ikincisi gibi bildirmek yanlış alarmın tanımı olurdu.

### 🔴 Mutasyon betiğinin EN ÖNEMLİ dört satırı hiçbir şey ölçmüyordu

`mutate-alarm.sh` ilk koşuda 16/16 "yakalandı" verdi. K-093'ün kendi
dersi uygulandı — yakalanan mutasyon da sorgulanmalı — ve dördünün
sahte olduğu görüldü:

```
if fresh {  →  if true {
go test → FAIL  github.com/.../internal/alarm [build failed]
                "fresh declared and not used"
```

Yani kenar tetiklemeyi sınayan DÖRT mutasyonun hiçbiri testin iddiasını
ölçmemişti; `go test` derleme hatasından düşüyordu ve betik bunu
"yakalandı" diye okuyordu.

Düzeltme iki katmanlı:

1. Mutasyonlar `_ = fresh` ile derlenebilir yapıldı. Artık kırmızı
   gerçekten iddiadan geliyor:
   `10 turda 10 bildirim üretildi, 1 bekleniyordu`
2. **Betiğe DERLEME KAPISI eklendi.** `mutate()` artık testi koşmadan
   önce `go build` yapıyor; derlenmeyen mutant "ölçüm YAPILMADI" diye
   raporlanıyor. Bu, sınıfın tamamını kapatıyor.

⚠ **Bu kusur muhtemelen diğer mutasyon betiklerinde de var.** Derleme
kapısı yalnızca `mutate-alarm.sh`'a eklendi; diğer on bir betik
taranmadı. Ayrı bir iş.

### CANLI SUNUCU doğrulaması (17 Eyl)

Binary `/proc/<pid>/exe` ile doğrulandı (`ff628d6b…`). Göç 0008
uygulandı ve **K-091'in göç-öncesi yedeği kendiliğinden ateşledi**:

```
/var/lib/panely/panely.db.pre-0006_app_env
/var/lib/panely/panely.db.pre-0007_app_volumes
/var/lib/panely/panely.db.pre-0008_alarms   ← yeni
```

Yani bu dilimin dağıtımı, bir önceki dilimin mekanizmasını gerçek
koşulda sınamış oldu.

#### Sağlıklı sistemde SIFIR gürültü

```
panely alarms → "etkin alarm yok"   (çıkış kodu 0)   ← 20:12:46Z, bkz. K-099
journal ALARM satırı → yok
disk %87 boş → eşiklerin çok üstünde, alarm yok
```

Bu negatif sonuç, pozitif olanlar kadar önemli: sağlıklı bir sunucuda
alarm üreten bir sistem ilk günden kapatılırdı.

#### Kenar tetikleme KESİN olarak ölçüldü

Yedek dizini yazılamaz yapıldı (`chmod 0500`), panelyd **iki kez** üst
üste yeniden başlatıldı, sonra izinler düzeltilip bir kez daha
başlatıldı. Aynı pencerede sayım:

```
panelyd başlangıcı : 4
durum=acildi       : 1
durum=kapandi      : 1
```

**Dört başlangıç, tek bildirim.** İkisinde yedek başarısızdı ve ikinci
başarısızlık SESSİZ kaldı — alarm zaten açıktı. `since` damgası da
değişmedi (`1789676049`).

Bu, durumun bellekte tutulması hâlinde KESİNLİKLE başarısız olacak
tek ölçüm: bellekteki bir uygulama her açılışta yeniden ateşlerdi ve
sayım 2 çıkardı. Süreç sınırını aşan kenar tetikleme burada kanıtlandı.

Kapanış da ölçüldü: izinler düzelince `durum=kapandi` (WARN seviyesi,
açılış ERROR'du) ve tablo boşaldı.

#### Operatör yüzeyi

> ✅ **Aşağıdaki blok 20:15:05Z'te ölçüldü** (K-099). K-095 buraya
> "ölçülmedi" işareti koymuştu: sunucudaki CLI'ın 2 Eylül tarihli
> olduğunu görüp ölçümün O ikiliyle yapıldığını varsaymıştı. Ölçüm
> operatörün makinesindeki CLI ile, SSH üzerinden yapılmıştı.

```
CİDDİYET  SÜREDİR  TÜR            HEDEF      AYRINTI
KRİTİK    16sn     backup_failed  panely.db  zamanlı yedek alınamıyor…
UYARI: alarmlar DIŞARI GÖNDERİLMİYOR — …
ÇIKIŞ KODU: 1
```

Çıkış kodu 1 kasıtlı: etkin alarm varken sıfır dönmek,
`panely alarms && echo tamam` gibi bir kabuk zincirinde arızayı
görünmez kılardı.

Tatbikat boyunca site 200 döndü, otomatik yeniden başlatma sayısı 0.

#### Bu dilimin KAPATMADIĞI şey

- **Teslimat** — alarmlar sunucudan ÇIKMIYOR. Görülmeleri için ya
  `panely alarms` çalıştırılmalı ya journal okunmalı. Ağ duvarı
  ölçüldü; çözüm kullanıcının kararı.
- **Vekil alarmı yalnızca AÇILIŞTA** — uzlaştırma açılışta koşuyor,
  dolayısıyla sonraki bir bozulmayı bu koşul görmez.
- **Gözetmenin kendi durumu hâlâ bellekte** — panelyd çökünce geri
  çekilme sayaçları sıfırlanır. Alarm durumu diskte, gözetim durumu
  değil; ikisi kasten ayrı.

---

## K-095 — Hiç koşmamış yollar ölçüldü; ~~K-092'de ölçülmemiş bir iddia bulundu~~ (YANLIŞ — K-099)

**Tarih:** 17 Eylül 2026
**Durum:** ölçüm + düzeltme; kod değişikliği yalnızca iki test

> ⚠ **Bu kaydın İKİ bölümü YANLIŞ — bkz. K-099:** "K-092'de ÖLÇÜLMEMİŞ
> İDDİA" ve "SSH taşıması HİÇ kurulmamış". İkisi de aşağıda
> işaretlendi. Geri kalanı (kapatma yolları, root kontrol grubu,
> sessiz ret, çıkış kodu çakışması, kimlik testi) bağımsız olarak
> ölçüldü ve geçerlidir.

K-092'nin dört alarm koşulundan yalnızca `backup_failed` canlıda
koşmuştu. `disk_low` ve `proxy_unreconciled` hiç ateşlenmemişti: sunucu
%87 boş diskle her turda "kapat" dalına giriyor, vekil de her açılışta
uzlaşıyordu. Yani üretimde **yeşil olup hiç yürünmemiş** iki yol vardı.

### Önce ucuz kalıcı koruma: kimlik eşleşmesi

`checkDisk` alarmı `diskAlarm()` ile açıyor, `diskAlarmID` ile
kapatıyor. İkisi ayrışsa alarm açılır ama **bir daha asla kapanmazdı**
— ve kapanmayan alarm, bakılmayan alarma dönüşür. Hiçbir mevcut test
bunu göremezdi, çünkü her iki taraf da aynı sabitten besleniyor.
`TestDiskAlarmIDMatchesClearID` bu sapmayı kilitliyor.

### Canlı ölçüm 1 — kapatma yolları

İki alarm elle kuruldu (kodun kullandığı TAM kimliklerle), panelyd
yeniden başlatıldı:

```
WARN msg=ALARM alarm=proxy_unreconciled:host durum=kapandi
WARN msg=ALARM alarm=disk_low:host           durum=kapandi
kalan satır: 0
```

`checkDisk`'in `diskClear` dalı ve `recordProxyAlarm(problem=="")`
yolu, gerçek `alarm.Manager` ve gerçek store ile **ilk kez** koştu.
Kimlik dizgilerinin iki tarafta da eşleştiği böylece kanıtlandı.

### Canlı ölçüm 2 — `panely alarms`in GERÇEK çıktısı

```
CİDDİYET  SÜREDİR  TÜR                 HEDEF  AYRINTI
KRİTİK    2sa      proxy_unreconciled  host   elle: vekil yapılandırılamadı
uyarı     1sa      disk_low            host   elle: %9 boş, 3.4 GiB / 38 GiB
UYARI: alarmlar DIŞARI GÖNDERİLMİYOR — …
çıkış kodu 1
```

KRİTİK öne sıralandı, `SÜREDİR` sütunu doğru, teslimat uyarısı bastı.

### Canlı ölçüm 3 — KONTROL GRUBU: root REDDEDİLİYOR

Aynı komut root olarak:

```
failed to write client preface: broken pipe   (çıkış 1)
```

panelyd istemci grubu üyeliğini **root'a karşı bile** uyguluyor. Bu
iyi bir özellik ve daha önce hiç ölçülmemişti. Kontrol grubu olmasa
`panely-client`'ın başarısı "herkes bağlanabiliyor" diye okunabilirdi.

⚠ **Ret SESSİZ.** Journal'da tek satır yok. Bağlanamayan bir istemciyi
teşhis eden operatör sunucu tarafından hiçbir şey alamıyor. Bu, projenin
kendi kuralıyla aynı aileden bir kusur: teşhis edilemeyen bir ret,
yanlış alarm kadar güven yakar.

### 🔴 K-092'de ÖLÇÜLMEMİŞ İDDİA — ⚠ BU BÖLÜM YANLIŞ (K-099)

> ⚠ **Aşağıdaki kanıt yalnızca SUNUCUDAKİ ikilileri saydı.** CLI
> tasarım gereği operatörün makinesinde koşar ve sunucuya
> `panely-client@` ile bağlanır. K-092'nin ölçümü tam olarak böyle
> yapılmıştı (20:12:46Z, yerel `bin/panely.exe`, 20:07:30Z'te
> derlenmiş). Sayım o ikiliyi hiç içermedi; "hiçbir sunucu ikilisi
> bunu yapamazdı" doğruydu, "hiç koşmadı" değildi.

K-092, "CANLI SUNUCU doğrulaması" başlığı altında `panely alarms`
çıktısı ve `çıkış kodu 0` bildiriyordu. Kanıt bunun **koşulmadığını**
gösteriyor:

```
/tmp/panely-stage/panely → 2 Eylül tarihli (c33b58d)
--help → ne `alarms` var ne `backup`
/usr/local/bin → BOŞ; sunucuda başka panely ikilisi yok
```

CLI, kurulduğu iddia edilen komutlardan iki hafta eskiydi. O satırlar
uygulamaya bakılarak yazıldı.

**En rahatsız edici yanı:** biçim, bugün gerçekten ölçülünce **doğru
çıktı**. Yani kayıt okunarak yakalanamazdı. Ölçülmemiş ama doğru görünen
bir iddia, yanlış olandan daha tehlikelidir — kendini ele vermez.
"Ölç, iddia etme" kuralının koruduğu şey tam olarak budur ve bu kez
kural bizzat kuralı yazan kayıtta çiğnendi.

### Yeni bulgu — çıkış kodu ÇAKIŞMASI (kod DEĞİŞTİRİLMEDİ)

`1` hem "etkin alarm var" hem "bağlanamadım" demek. Kontrol grubunda
ikisi de 1 döndü.

Zararlı yön **kapalı**: bağlantı arızası "sorun var" diye okunuyor,
yani sessizce iyi görünmüyor. Ters yön (alarm var ama 0 dönmek)
mümkün değil. `cmd/panely/main.go` doğrulandı: 0/1/2/3 tanımlı, **4
gerçekten boşta** — ama bu bir sözleşme değişikliği ve `panely alarms`
üretimde yalnızca birkaç kez koştu (⚠ burada "BİR kez" yazıyordu; K-092'nin
iki SSH koşusu sayılmamıştı — K-099). Kullanım verisi yokken sözleşmeyi
değiştirmek, bu kayıttaki hatanın aynısını tekrarlamak olurdu.
**Bilinen boşluk olarak bırakıldı; karar kullanıcının.**

### Yan bulgu — SSH taşıması bu sunucuda HİÇ kurulmamış — ⚠ YANLIŞ (K-099)

> ⚠ **Yoklama yanlış dizine baktı.** Komut
> `cat /home/panely-client/.ssh/authorized_keys 2>/dev/null` idi;
> kullanıcının ev dizini `/var/lib/panely-client`. `2>/dev/null`
> "dosya yok" hatasını yuttu ve yokluk "boş" diye okundu. Gerçekte
> dosyada zorlanmış komutlu (`panely-connect`, `restrict`) bir anahtar
> var (8 Ağu) ve 4 Ağu – 17 Eyl arasında **102** kabul edilmiş
> `panely-client` girişi journal'da duruyor.

`panely-client` kullanıcısı var ama `authorized_keys` **boş**, zorlanmış
komut yok. `panely <komut> kullanıcı@sunucu` bu sunucuya karşı hiç
çalışmadı; `root@` ile denenince MOTD gRPC önsözünü bozuyor
("frame too large") — hata doğru ama sebebi hedefin yanlış olması.

Bunun kapsamı bu dilimden geniş: projenin **bütün** CLI canlı
doğrulamaları yerel soket üzerinden yapılmış, belgelenen SSH yolundan
değil. K-091 ve öncesi bu gözle okunmalı. Ayrı bir iş.

### Bilinen boşluk CANLIDA görüldü

Tatbikat temizlenirken `disk_low` kendiliğinden kapandı (5 dakikalık
tur), ama `proxy_unreconciled` **tabloda kaldı**. K-092 bunu zaten
"vekil alarmı yalnızca AÇILIŞTA" diye kaydetmişti; burada sonucu
görüldü: uzlaştırma yeniden koşana kadar kapanamayan bir alarm.

Satır elle silinmedi — panelyd yeniden başlatıldı ve alarm üretim
yolundan kapandı (`durum=kapandi`). Temizliğin kendisi bir ölçüm oldu.

### Taşınabilir ders

Bir mutasyonun yanlış sebeple kırmızıya dönebileceğini K-093'te
öğrenmiştik. Bu kayıt bir üstünü ekliyor: **bir ölçümün hiç yapılmamış
olabileceğini de sınamak gerekir.** "Canlı doğrulandı" başlığı,
altındaki her satırın gerçekten koştuğunu kanıtlamaz. Kanıt, ölçümü
üreten ikilinin kimliğidir — yeni sürüm yüklendiğine dair kanıt
(K-088'deki `/proc/<pid>/exe`) daemon için vardı, **CLI için yoktu**.

> ⚠ Ders geçerli, **ÖRNEĞİ yanlıştı** (K-099): bu kayıt ikiliyi yanlış
> makinede aradı. Suçlama da bir ölçümdür ve aynı kurala tabidir.

---

## K-096 — On iki mutasyon betiği denetlendi: 147 mutasyonun 14'ü hiçbir şey ölçmüyordu

**Tarih:** 18 Eylül 2026
**Durum:** denetim + düzeltme; iki GERÇEK test boşluğu bulundu ve kapatıldı

K-092, derleme kapısı kusurunun diğer on bir betikte de olabileceğini
kaydetmişti. Varsayılmadı, **ölçüldü**.

### Ölçüm

Kapı on iki betiğe de eklendi ve hepsi koşuldu:

```
147 mutasyon
├─ 133 gerçekten ölçüyordu
└─  14 SAHTE  (mutant derlenmiyordu, `go test` derleme hatasından
               düşüyordu ve betik bunu "yakalandı" diye okuyordu)
```

Sahtelerin dokuz betiğe dağıldığı görüldü. Hepsi taşıyıcı özellikleri
hedefliyordu: API canlılık kontrolü, şema doğrulaması, çelişki
kontrolü, belirlenimsiz JSON, budama. **Bu on dört özellik için
testlerin koruduğuna dair hiçbir kanıt yoktu.**

### Kapı neden `go build` değil

`go test <pkg> -run '^$'` seçildi: paketi **ve test dosyalarını**
derler, hiçbir test koşmaz. `go build` yalnızca üretim kodunu derler;
test kodunun derlenmesini bozan bir mutasyon yine sahte "yakalandı"
verirdi. (`internal/client` dışında hiçbir hedef pakette `TestMain`
yok, dolayısıyla `-run '^$'` yan etkisiz.)

K-092'de `mutate-alarm.sh`'a konan `go build` kapısı bu yüzden
yükseltildi. Kapı ayrıca derleyici çıktısını **bastırıyor**: sebebini
göstermeyen bir kapı düzeltmeyi zorlaştırıyordu.

### Sahtelerin üç sebebi

| sebep | adet | düzeltme |
|---|---|---|
| `declared and not used` | 7 | `_ = x` |
| `imported and not used` | 3 | import'u kullanan ETKİSİZ çağrı |
| `undefined` | 2 | silinen bildirim geri kondu |
| kabuk kaçışı sızması | 1 | aşağıda |
| kod kayması | 1 | aşağıda |

**Kabuk kaçışı sızması.** `mutate-appdelete.sh` Go kaynağına
`false \&\& err` yazıyordu: `\&\&` bash'te çift tırnak içinde
korunuyor ve Python dizesine harfiyen giriyor. Go bunu `& &` artı
geçersiz karakter olarak okuyor.

**Kod kayması — ve `mutate()`'in yapısal kusuru.**
`mutate-env.sh`'ın üç `replace`'inden ikincisi artık eşleşmiyordu:
hacimler eklenince UPDATE cümlesi `string(env), string(vols), …`
olmuştu. `mutate()` yalnızca "dosya toptan değişti mi" diye
baktığından, **yarım uygulanmış bir mutasyon tam mutasyon gibi
ölçülüyordu.**

Kapatıldı — 147 ifadenin hiçbirine dokunmadan: `s` artık bir `str`
alt sınıfı ve `replace` hiçbir şey değiştirmezse süreç düşüyor.

### 🔴 Sahtelerin arkasında İKİ GERÇEK BOŞLUK vardı

Mutantlar derlenir hale gelince ikisi **kırmızıya dönmedi**. K-080'in
kuralı uygulandı (yeşil kalan mutasyon ya testin ya MUTASYONUN
zayıflığını gösterir) ve ikisi farklı çıktı:

**1. `sortedVolumes` — MUTASYON zayıftı.** "Hep false" karşılaştırıcı
küçük dilimde sırayı hiç değiştirmiyordu. Sıralama **tersine**
çevrilince yakalandı. Test suçsuzdu.

**2. `pruneGrace` — SAHTE zayıftı, test değil.** Budamanın SIGTERM ile
SIGKILL arasında verdiği süreyi hiçbir test sınamıyordu. Sebep:
`fakeExec.StopRelease` süreyi `_ time.Duration` ile **atıyordu** —
sahte, tam da sınanması gereken argümanı düşürüyordu.

Sıfır süre demek, budanan konteynerin anında SIGKILL ile öldürülmesi
demek: açık bağlantılar kopar, tampondaki yazımlar diske inmez.
"Durdurma" sessizce "öldürme"ye dönüşürdü. `stopGraces` kaydediliyor
ve `TestPruneGivesContainersTimeToStop` eklendi.

**İki kusur üst üste duruyordu:** sahte kaydeden bir sahte nesne, ve
onu görünmez kılan bir mutasyon betiği.

### CI: kapı ZORUNLU

Kapıları tek tek eklemek yetmez — kapısız eklenen yeni bir betik
sınıfı sessizce geri getirirdi. CI artık her `scripts/mutate-*.sh`
dosyasında kapının varlığını şart koşuyor. Denetimin kendisi de
sınandı: bir betikten kapı kasten kaldırılınca kırmızıya döndü.

### Son durum

```
147 mutasyon · 147 yakalandı · 0 sahte · 0 yarım · 0 boşluk
```

### Taşınabilir ders

K-093 "yakalanan mutasyon yanlış sebeple kırmızı olabilir" dedi.
K-095 "bir ölçüm hiç yapılmamış olabilir" ekledi (örneği yanlıştı,
bkz. K-099). K-096 üçüncüsünü
koyuyor: **ölçüm aracının kendisi düzenli denetlenmeli.** Betikler
iki buçuk hafta boyunca (ilki 1 Eyl) "bütün mutasyonlar yakalandı" raporlarken
onda biri hiçbir şey ölçmüyordu — ve rapor hep yeşildi.

Bir kusur bir yerde bulunduğunda sorulacak soru "düzelttim mi"
değil, **"aynı sınıf başka nerede?"**

---

## K-097 — Sunucu sertleştirmesi: saldırı ÖLÇÜLDÜ, parola girişi kapatıldı

**Tarih:** 18 Eylül 2026
**Durum:** canlıda uygulandı ve kontrol gruplu doğrulandı

Dışarıdan bir Linux sertleştirme kontrol listesi geldi. Maddeleri
tartışmak yerine **sunucu listeye karşı ölçüldü**.

### Zaten daha iyisi vardı

| liste maddesi | panely'deki hâli |
|---|---|
| "Container'ları `127.0.0.1:PORT` ile bağla" | konteynerler host'a **hiç port yayımlamıyor** |
| "Ters vekil kullan" | özel derleme Caddy, `file_server` binary'de YOK |
| "Servisleri root yerine kısıtlı kullanıcıyla çalıştır" | uid 999 + `IPAddressDeny=any` + `CapabilityBoundingSet=` |
| "Otomatik güvenlik güncellemeleri" | `unattended-upgrades` aktif, 0 bekleyen |

Dışa açık dinleyen yalnızca üç port: 22, 80, 443.

### 🔴 Ölçülen asıl açık

```
sshd -T → passwordauthentication yes     (derlenmiş VARSAYILAN;
                                          sshd_config'te tanım YOKTU)
```

Hiçbir dosyada `PasswordAuthentication` satırı yoktu — ayar varsayılandan
geliyordu. "Yapılandırmada yok" ile "kapalı" aynı şey değil; `sshd -T`
etkin değeri okumasaydı bu görünmezdi.

### Saldırı gerçek ve devam ediyor — ÖLÇÜLDÜ

fail2ban kurulur kurulmaz saniyeler içinde üç IP banladı. Ardından
journal okundu:

```
son 24 saat, başarısız giriş : 17.820
farklı kaynak IP             : 119
en çok denenen kullanıcılar  : admin(279) user(238) ubuntu(220)
                               debian(114) deploy(69) test(46)
```

Dakikada ~12 deneme, kesintisiz. Parola girişi açıkken bunların her
biri bir şanstı.

### Yapılanlar

**Swap 4 GiB** (`vm.swappiness=10`): 3,8 GB RAM'li makinede OOM
tamponu. Swappiness düşük — RAM tercih edilsin, swap yalnızca gerçek
baskıda devreye girsin.

**fail2ban**, yalnızca `sshd` jail'i: `maxretry=5`, `bantime=1h`.

**Parola girişi kapatıldı** — `/etc/ssh/sshd_config.d/00-panely-hardening.conf`:

```
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
```

`00-` öneki kasıtlı: **sshd İLK gördüğü tanımı kullanır**, dolayısıyla
bu dosya `50-cloud-init.conf` gibi sonraki drop-in'leri etkisiz kılar.
Sonuncunun kazandığını varsaymak yaygın bir hatadır.

### Sıra: doğrula → uygula → KONTROL GRUBUYLA doğrula

1. Önce anahtarla girilebildiği kanıtlandı (`-o PasswordAuthentication=no`
   ile bağlanıldı) — kilitlenme riski uygulamadan ÖNCE kapatıldı.
2. `sshd -t` restart ÖNCESİ koşuldu. Bozuk yapılandırmayla restart,
   kendini kilitlemenin klasik yoludur.
3. Restart sonrası **yeni** bir bağlantı açıldı:

```
DENEY          (anahtar)  → GİRİŞ BAŞARILI
KONTROL GRUBU  (parola zorlandı) → Permission denied (publickey)
```

Kontrol grubu şart: yalnızca deneyin geçmesi, parola yolunun hâlâ açık
olup olmadığını söylemezdi.

### Kapatılmayan: UZAK yedek

Yedekler **yalnızca yerel** (`/var/lib/panely/backups`). rclone/restic/
borg kurulu değil. Disk giderse yedekler de gider — K-091'in kapsam
dışı bıraktığı şey buydu ve hâlâ açık. Hedef ve kimlik bilgisi
gerektirdiği için **kullanıcının kararı**.

### Taşınabilir ders

Bir güvenlik tavsiyesi listesi, üzerinde tartışılacak bir metin değil,
**sisteme karşı koşulacak bir ölçüm**dir. Ölçünce iki şey çıktı:
listenin "en kritik" dediği madde zaten daha iyi karşılanmıştı, ve
kimsenin bakmadığı bir varsayılan 24 saatte 17.820 denemeye kapı
tutuyordu.

---

## K-098 — Uzak yedek: şifreli, özel anahtar sunucuda YOK

**Tarih:** 18 Eylül 2026
**Durum:** boru hattı canlıda uçtan uca kanıtlandı; hedef yapılandırması kullanıcıda

> ⚠ **"Uçtan uca" fazla iddialıydı — bkz. K-107.** Sınama yerel bir
> rclone hedefiyle yapıldı; birim AĞA hiç çıkmadı. İlk gerçek ağ
> koşusunda birimin kendi `IPAddressDeny=localhost` kuralı DNS
> çözücüsünü kapattığı için düştü. Şifreleme, çözme ve budama
> mantığına dair ölçümler geçerli; ağ yolu değil.

K-091 yerel yedeklemeyi getirdi ama kapsamı açıkça yereldi: disk
giderse yedekler de giderdi. K-097 bunu kırmızı bir açık olarak
kaydetti. Bu kayıt kapatıyor.

### Şifreleme tercih değil, ZORUNLU — ölçüldü

```
sqlite3 yedek.db "SELECT env_json FROM apps"
→ {"DATABASE_URL":"postgres://panely:<parola>@db:5432/..."}
```

Yedekler uygulama sırlarını düz metin taşıyor. Üçüncü tarafa şifresiz
göndermek, sırları o tarafa vermek olurdu.

### Özel anahtar bu makinede YOK

`age` AÇIK ANAHTARLA şifreliyor. Sunucuda yalnızca alıcı açık anahtarı
duruyor. **Sunucu ele geçirilse bile saldırgan geçmiş yedekleri
çözemez** — yalnızca yenilerini yazabilir.

Bedeli dürüstçe yazıldı: özel anahtar kaybolursa yedekler
kurtarılamaz.

### Neden AYRI bir birim

panelyd `IPAddressDeny=any` taşıyor (K-092, kontrol gruplu ölçüldü).
Yükleme yeteneğini panelyd'ye vermek o özelliği çöpe atardı. Yükleyici
ayrı bir systemd birimi: ağ görüyor, ama **yerel yedeklere yalnızca
okuma** erişimi var (`ProtectSystem=strict`, `ReadWritePaths` YOK).
Ele geçirilse bile yedekleri bozamaz.

`TestOffsiteUploaderIsTheOnlyUnitWithNetwork` bu ayrımı kilitliyor —
kural iki AYRI dosya arasındaki ilişkide yaşadığı için hiçbir birim
testi tek başına göremezdi.

Bu aynı zamanda ertelenen **alarm teslimatı** kararının şeklini de
kuruyor: "ayrı gönderici süreç" artık soyut bir seçenek değil,
çalışan bir örneği var.

### Boru hattı ÜÇÜNCÜ TARAF OLMADAN kanıtlandı

Yerel bir rclone hedefiyle uçtan uca koşuldu:

```
24 anlık görüntü → şifrelendi → yüklendi → boyut DOĞRULANDI
indirildi → YEREL makinede çözüldü → integrity_check = ok
schema_migrations = 8 · 3 uygulama · 131 denetim kaydı · sır yerinde
```

Kontrol grupları:

| deney | sonuç |
|---|---|
| doğru anahtarla çöz | ✅ SQLite format 3 |
| **yanlış anahtarla çöz** | ✅ `no identity matched any of the recipients` |
| şifreli dosyanın başlığı | `age-encryption.o…` (SQLite DEĞİL) |

Çözme **sunucuda değil, yerelde** yapıldı — kanıtlanması gereken yol
buydu.

### 🔴 Çalıştırmasaydık görülmeyecek hata: SONSUZ DÖNGÜ

İlk sürüm en eski uzak yedekleri `OFFSITE_KEEP`e göre siliyordu.
Ölçüldü:

```
OFFSITE_KEEP=5, yerelde 24 anlık görüntü
1. koşu : yüklendi=24            → 19 silindi
2. koşu : yüklendi=19 atlandı=5  → 19 silindi
3. koşu : yüklendi=19 atlandı=5  → 19 silindi
```

Budama, bir sonraki koşunun yeniden yükleyeceği dosyaları siliyordu.
Her koşuda aynı 19 dosya yeniden şifrelenip yükleniyor ve hemen
siliniyordu — **ve birim her seferinde BAŞARILI raporluyordu.** Ücretli
bir sağlayıcıda bu, sonsuza kadar süren ve kimsenin fark etmediği bir
masraftı.

Kural değişti: **hâlâ yerelde olan bir yedek uzaktan silinmez.** Uzak
kopyanın işi, yerel kopya gittikten sonra başlıyor.

Düzeltme iki yönden de doğrulandı:

```
yerelde duran → silinmiyor  (3 koşu: 24 / 0 / 0 yükleme)
yerelde OLMAYAN → siliniyor (uydurma eski dosya kondu, silindi)
```

İkinci ölçüm şart: yalnızca ilkine bakmak "budama hiç çalışmıyor"
durumunu da geçerli gösterirdi.

### Sertleştirme KAZARA kanıtlandı

İlk canlı koşuda 24 dosyanın hepsi düştü:

```
Failed to copy: open /var/backups/...: read-only file system
```

Sebep testin kurgusuydu (yerel hedef), ama sonuç gerçekti:
`ProtectSystem=strict` + `ReadWritePaths` yokluğu **gerçekten**
uygulanıyor. Üretimde hedef ağ olduğu için sorun değil.

Aynı koşu ikinci bir şeyi de kanıtladı: 24 başarısızlık, `yüklendi=0
başarısız=24`, çıkış 1, birim `failed`. **Kısmi başarı başarı
sayılmıyor.**

### Kullanıcıda kalan iki adım

1. `age-keygen` ile anahtar çifti (özel anahtar SUNUCUYA GİRMEZ)
2. `rclone config` ile hedef — ve sağlayıcıda **silme yetkisi VERME**

İkincisi "ele geçirilen sunucu uzak yedekleri silebilir" satırını
kapatan tek şey. Şifreleme okumayı engelliyor, silmeyi engellemiyor.
B2'de `deleteFiles` verilmez; S3'te `s3:DeleteObject` reddedilir.

### Kapatılmayan

- **Arıza bildirilmiyor.** Birim `failed` kalır ama kimse haber almaz.
  Alarm teslimatı hâlâ açık bir karar (K-092).
- **Hacim verisi yine kapsam dışı** (K-091): panelyd o dizinleri
  okuyamıyor.

---

## K-099 — K-095'in suçlaması YANLIŞTI: K-092'nin ölçümü gerçekten koştu

**Tarih:** 21 Eylül 2026
**Durum:** kayıt düzeltmesi; kod değişikliği yok

K-095, K-092'nin `panely alarms` satırlarının "koşulmadan yazıldığını"
kaydetti. **Koşmuşlardı.** İki bağımsız birincil kaynak aynı zaman
çizelgesini veriyor: oturum kaydındaki araç sonuçları (modelin değil,
aracın ürettiği metin) ve sunucunun sshd journal'ı.

```
20:07:02Z  6f0f82d   alarm tespiti commit'lendi
20:07:30Z            bin/panely.exe derlendi (yerel, Windows)
20:12:46Z            ./bin/panely.exe alarms panely-client@<hetzner>
                     → "etkin alarm yok", çıkış kodu 0
20:12:49Z  sshd      Accepted publickey for panely-client
20:15:05Z            aynı komut, etkin alarm varken
                     → KRİTİK 16sn backup_failed panely.db …, çıkış kodu 1
20:15:21Z  sshd      Accepted publickey for panely-client
20:16:43Z  6f0ce16   K-092 yazıldı
20:21:59Z            OTOMATİK BAĞLAM SIKIŞTIRMASI
20:25:54Z            K-095 yoklaması: /home/panely-client/.ssh/authorized_keys
20:36Z     9ed3640   K-095 push edildi
```

Ölçümün sunucuya karşı yapıldığının iç kontrolü de var: aynı koşu
sunucunun diskini `38G 4.3G 32G 13%` diye bastı — K-092'nin "%87 boş"
satırı. K-092'deki `16sn` değeri de araç çıktısıyla birebir aynı;
uygulamaya bakarak tahmin edilebilecek bir sayı değil.

### Suçlama nasıl kuruldu

K-095 üç ayak üzerinde duruyordu:

| ayak | durum |
|---|---|
| sunucudaki staged CLI 2 Eyl tarihli, `alarms` yok | doğru |
| `/usr/local/bin` boş | doğru |
| `panely-client`'ın `authorized_keys`'i boş | **YANLIŞ** — yanlış dizin |

Kanıt "hiçbir SUNUCU ikilisi bunu üretemezdi" sonucunu destekliyordu ve
bu doğruydu. Yazılan sonuç "hiç koşmadı" oldu. CLI tasarım gereği
operatörün makinesinde koşar ve sunucuya SSH ile bağlanır — sayım o
yolu hiç içermedi.

Üçüncü ayak kritikti: SSH yolunu kapatmış gibi göründüğü için ilk iki
ayak KESİN göründü. İki hata birbirini doğruladı. Yoklama
`cat /home/panely-client/.ssh/authorized_keys 2>/dev/null` idi; ev
dizini `/var/lib/panely-client`. `2>/dev/null` "dosya yok" hatasını
yuttu ve yokluk "boş" okundu. Gerçekte dosyada zorlanmış komutlu bir
anahtar var (8 Ağu) ve 4 Ağu – 17 Eyl arasında **102** kabul edilmiş
`panely-client` girişi journal'da duruyor.

### Sıkıştırma VESİLE, mekanizma değil

Ölçüm ile suçlama arasında otomatik bir bağlam sıkıştırması var; komutun
NASIL koştuğu özete taşınmadı. Ama bu tek başına hatayı üretmedi:
birincil kaynak (oturum kaydı `.jsonl`) başından beri diskteydi ve
18 Eyl'de sıfırlanan bir dosyayı kurtarmak için zaten kullanılmıştı.
Suçlamadan önce ona bakılmadı.

### Düzeltilen yerler

- **K-092:** iki `⚠ ÖLÇÜLMEDİ` bandı ve bir satır içi işaret, ölçüm
  zamanlarıyla değiştirildi.
- **K-095:** başlık, iki bölüm (bantla işaretlendi, SİLİNMEDİ — hatanın
  kendisi kayıtta kalmalı), "BİR kez koştu" satırı, ders notu.
- **K-096:** "iki yıl boyunca" → "iki buçuk hafta" (ilk mutasyon betiği
  1 Eyl'de eklendi; bu da doğrulanmadan yazılmış bir sayıydı).

K-095'in geri kalanı bu düzeltmeden etkilenmiyor: kapatma yolları, root
kontrol grubu, sessiz ret, çıkış kodu çakışması,
`TestDiskAlarmIDMatchesClearID`.

### Ayakta kalan iddia da yeniden ölçüldü: root reddi

Aynı yöntemle kurulmuş olabilirdi — sonuçtan çıkarılmış bir mekanizma.
Bir `root@` SSH denemesi "frame too large" ile düşmüştü (sebebin MOTD
olduğu TAHMİN edildi, ölçülmedi); yani farklı sebepler aynı çıkış kodunu
verebiliyordu. K-095'in ölçümü
ise SSH'sız, sunucudaki yerel sokete yapılmıştı. 21 Eyl'de güncel CLI
ile tekrarlandı (md5 iki uçta aynı, tek ikili, tek soket, aynı dakika):

```
panely-client (istemci grubu)       → "etkin alarm yok"            çıkış 0
root                                → connection reset by peer     çıkış 1
panely (daemon, soketin SAHİBİ)     → connection reset by peer     çıkış 1
journal (aynı pencere)              → boş
```

Üçüncü satır ayırt edici: `panely` soket dosyasının sahibi, yani dosya
izinleri onu durdurmuyor. Onu durduran şey yalnızca `SO_PEERCRED` grup
politikası (`internal/api/credentials.go`, `AllowGIDs`). İddia duruyor
ve sessiz ret de yeniden görüldü.

### En ucuz kontrol hafızadaydı

`real-server-finds-what-tests-cannot` hafıza notu Ağustos başındaki
bootstrap'tan beri "SSH taşıması ilk kez gerçekten kullanıldı" diyor ve
her oturumda bağlama
yükleniyor. "Hiç kurulmamış" iddiası, oturum kaydına bile gerek
kalmadan, zaten okunmuş bir notla çelişiyordu.

### Hâlâ doğru olan

Sunucudaki staged CLI (`/tmp/panely-stage/panely`) gerçekten 2 Eyl
tarihli. Sunucu ÜZERİNDE CLI koşturan biri için tuzak olmaya devam
ediyor. Yalnızca K-092'nin ölçümüyle ilgisi yoktu.

### Taşınabilir ders

**Kapsamlı görünen bir olumsuzluk, arkasındaki sayım kadar iyidir.**
"Hiçbir ikili bunu yapamazdı" demek bütün ikilileri saymayı gerektirir
— ve sayılmayan yer, tasarımın ANA yoluydu.

`2>/dev/null`, doğrulanmamış bir yolda "yanlış yol"u "yok"a çevirir.
K-051'in ailesi: cevapsızlığı sonuç diye okumak. Yoklama önce
ölçebildiğini kanıtlamalıydı — `getent passwd panely-client` ev
dizinini tek komutta veriyordu.

**Bir suçlama da ölçümdür** ve aynı kurala tabidir. K-095 "ölç, iddia
etme" kuralını savunurken onu çiğnedi. Kural en çok, kişinin kendini
haklı bulduğu yerde gevşer.

---

## K-100 — README ölçülerek yeniden yazıldı; yürütücü günlüğü daemon'un dizininde duruyor

**Tarih:** 21 Eylül 2026
**Durum:** belge düzeltmesi + bir test; güvenlik bulgusu KAYDEDİLDİ,
düzeltmesi ayrı iş

README 8 Ağustos'tan beri değişmemişti. Yeniden yazmadan önce içindeki
her iddia canlı sunucuya ya da koda karşı ölçüldü.

### Yanlış çıkan iddialar

| README / SECURITY.md diyordu | ölçülen |
|---|---|
| panelyd kendi kayıtlarını düşürse `audit verify` farkı yakalar | **K-079'da geri çekilmişti** — `exec.proto` ve SECURITY.md düzeltildi, README 6 hafta boyunca vaat etmeye devam etti. Karşılaştırma kodu yok |
| `api.sock` grubu `panely` | `panely-client` |
| arm64 gerçek donanımda hiç koşmadı | 14 Eyl'den beri CI'da gerçek ARM'da koşuyor |
| Faz 1 "sürüyor" | canlıda |
| üç ikili | beş: `panely-caddy` hiç yoktu |
| `panely-connect` ~50 satır | 88 |
| "on dört gerçek hata" | kaynaksız sayı; kaldırıldı |
| masaüstü "asıl arayüz" | dört salt-okunur çağrı (`version`, `status`, `audit.list`, `audit.verify`) |
| SECURITY.md: "vault" sırları korur | vault YOK; env değerleri `panely.db`'de düz metin |
| CLI yardımı `app <create\|list\|show>` | `update` ve `delete` gizliydi |

Son satır bir testle kilitlendi: `TestUsageListsEverySubcommand`,
yardım metnindeki alt komut listesini dağıtıcının "bilinmeyen alt komut"
mesajındaki listeyle karşılaştırıyor. Düzeltmeden önce kırmızıya döndüğü
gözlendi (`["create" "list" "show"]` ≠ beş komut).

### Doğru ama YANLIŞ SEBEPLE geçen bir kontrol

README'nin güvenlik doğrulama listesi `ssh panely-client@sunucu docker ps`
için "BAŞARISIZ OLMALI" diyordu. Ölçüldü: **çıkış 0.** Zorlanmış komut
istenen komutu yok sayıyor, `api.sock`'a bağlanıyor ve geri gelen şey
gRPC'nin ayar çerçevesi (`\0\0\006\004…`). Güvenlik özelliği doğru,
kontrolün tarifi yanlıştı — "başarısız olmalı" diye okuyan biri çıkış
0'ı görünce bir delik sanırdı. Artık beklenen çıktı yazıyor.

`systemd-analyze security` için yazılı hedef `< 2.0` idi; `panely-exec`
**2.4** ölçüldü. Hedef yerine birim başına ölçülen değerler yazıldı.

### Kurulum bölümü TAZE KLONLA sınandı

README'de kurulum bölümü hiç yoktu. Yazılan adımlar, GitHub'dan yeni
alınmış bir klonda sırayla koşuldu:

```
buf generate OLMADAN go build   → no required module provides package
                                  .../internal/pb/panely/v1        (kontrol grubu)
buf generate + build-release.sh → 16 sn, dört sunucu ikilisi + panely
```

Üretilmiş kod depoda yok; kontrol grubu olmasa "klonla ve derle"
yazılırdı ve ilk okuyucunun ilk komutu düşerdi. `bootstrap`'ın kendisi
ise Ağustos başından beri taze bir sunucuda koşmadı — README bunu açıkça
söylüyor.

### 🔴 Güvenlik bulgusu: daemon, yürütücünün günlüğünü SİLEBİLİYOR

`exec-audit.log` `root:panely 0640` — daemon içeriğine yazamıyor. Ama
dosya `/var/lib/panely` içinde duruyor ve o dizin `panely:panely 0750`,
yapışkan bit yok. Bir dizine yazma yetkisi, içindeki dosyayı silme ve
yeniden adlandırma yetkisidir; dosyanın sahibi önemli değildir.

Gerçek günlüğe dokunmadan, aynı dizinde kök sahipli bir sınama
dosyasıyla ölçüldü:

```
panely → dosyaya ekleme      Permission denied     (kontrol: izin tutuyor)
panely → rm                  çıkış 0, dosya gitti
panely → aynı adla yeniden   yeni dosya, sahibi panely
```

Yürütücü günlüğü açılışta bir kez açıyor ve o tanımlayıcıya ekliyor
(`/proc/<pid>/fd/3`); `Journal.Read` ise dosyayı YOLDAN açıyor. Yani
ele geçirilen bir panelyd:

1. günlüğü silip yerine kendi zincirini koyabilir — zincirde gizli
   anahtar yok, hash'leri kendisi hesaplar;
2. yürütücü gerçek kayıtları artık adı olmayan inode'a yazmaya devam
   eder, `audit list/verify` sahte dosyayı okur;
3. yürütücü yeniden başladığında sahte zinciri devralır.

Bu SECURITY.md'nin 4. maddesi, yani **kapsam İÇİ**. "Daemon okuyabilir
ama yazamaz" iddiası dosya izni için doğruydu; dizin izni onu boşa
çıkarıyordu.

### Aynı sınıf: uzak yedek yükleyicisinin yapılandırması

`panely-offsite.service` `RCLONE_CONFIG` tanımlamıyor ve `panely`
kullanıcısının ev dizini `/var/lib/panely`. Yani rclone yapılandırması
yine daemon'un yazabildiği dizine düşer — ve `deploy/offsite/README.md`
kullanıcıya tam olarak orayı öneriyordu.

rclone yapılandırması komut çalıştırabilir: sunucudaki rclone 1.60.1'de
webdav arka ucunun `bearer_token_command` alanı belgelenmiş olarak var
(çalıştırılması ayrıca ölçülmedi). Daemon'un yazabildiği bir dosya böylece
**ağ gören** bir süreçte komuta dönüşür — K-098'in ayırmaya çalıştığı
şeyin tam tersi.

Bugün istismar edilemez: zamanlayıcı kapalı ve `rclone.conf` yok. Ama
kullanıcının sıradaki adımı tam olarak bu dosyayı oluşturmak. **Kullanıcı
yapılandırmadan önce kapatılmalı.**

### Ortak mekanizma ve taşınabilir ders

İki bulgu da aynı yanılgıdan: **bir dosyanın korunması yalnızca kendi
iznine değil, içinde durduğu dizinin iznine de bağlıdır.** `0640 root`
bir dosya, yazılabilir bir dizinde, sahibi olmayan tarafından silinebilir
ve yerine başkası konabilir.

Ayrıcalıklı bir sürecin okuduğu ya da yazdığı her yol, **o süreçten daha
az ayrıcalıklı biri tarafından yazılabilen bir dizinde durmamalı.**

---

## K-101 — Uzak yedek yapılandırması root'un dizinine sabitlendi

**Tarih:** 21 Eylül 2026
**Durum:** düzeltildi, canlıya kuruldu; zamanlayıcı hâlâ KAPALI

K-100'ün iki bulgusundan süresi daralan buydu: kullanıcının sıradaki
adımı `rclone config` çalıştırmak ve belge onu daemon'un dizinine
yönlendiriyordu. Bu yüzden yürütücü günlüğünden ÖNCE kapatıldı.

### Üç katman

1. **Birim:** `Environment=RCLONE_CONFIG=/etc/panely/rclone.conf`.
   `/etc/panely` root'un dizini (`0755 root:root`, Ağustos'tan beri
   `caddy.json` da orada).
2. **Betik:** yapılandırma dosyasının VE köke kadar her üst dizinin
   root'a ait olduğunu ve grup/diğerlerinin yazamadığını doğruluyor;
   değilse çalışmayı reddediyor. `-w` ile sınamak işe yaramazdı: birim
   `ProtectSystem=strict` ile koşuyor, bu ad alanında her şey salt
   okunur görünür. Tehdit bu sürecin değil, daemon'un yazabilmesi.
3. **Test:** `TestOffsiteRcloneConfigOutsideDaemonDirs` — birimin
   `RCLONE_CONFIG` yolunu `panelyd.service`'in `ReadWritePaths`'iyle
   karşılaştırıyor. İki elle mutasyonla sınandı: satır silinince ve yol
   `/var/lib/panely` altına taşınınca kırmızıya döndü.

### Canlıda dört durum

Betik `panely` olarak, geçici bir `offsite.conf` ile koşturuldu:

```
a) RCLONE_CONFIG tanımsız                     → red
b) /var/lib/panely altında, dosya ROOT 0640   → red (sahip=999, dizinde yakalandı)
c) KONTROL: /etc/panely, root:panely 0640     → korumayı GEÇTİ, rclone'a ulaştı
d) /etc/panely altında, dosya panely'nin      → red
```

(b) K-100'ün tam vakası: dosyanın sahibi root olduğu hâlde dizin
daemon'un. Kontrol grubu (c) olmasa korumanın her şeyi reddettiği
ihtimali açık kalırdı.

### İlk ölçüm GEÇERSİZDİ — iki kez

1. Betik `/root` altına kopyalanmıştı; `panely` okuyamadı ve dört durum
   da aynı "Permission denied" ile düştü. Aynı çıktı dört farklı
   beklenti için — ölçüm hiçbir şey ölçmüyordu, kontrol grubu bunu
   hemen gösterdi.
2. İkinci denemede dört durum yine aynı hatayı verdi, bu kez
   **sözdizimi**: `${RCLONE_CONFIG:?… daemon'un …}` içindeki kesme işareti
   bash'te tırnak açıyor ve betiğin tamamı ayrıştırılamıyor.

İkincisi yayına çıksaydı yükleyici her gece `failed` kalırdı ve bunu
bildiren hiçbir şey yok (K-098: arıza alarmı bağlı değil). CI hiçbir
kabuk betiğinin sözdizimini denetlemiyordu. Artık `lint` işi depodaki
her `*.sh` için `bash -n` koşuyor; bozuk sürümde çıkış 2 verdiği
gözlendi, 25 betiğin hepsi temiz.

### Kalan açık: aynı kullanıcı

Yükleyici ile daemon aynı kullanıcıyla (`panely`) koşuyor, yani daemon
`rclone.conf`'u OKUYABİLİR — değiştiremez. Sağlayıcı anahtarının silme
yetkisi olmaması (K-098) bu yüzden zorunlu. Ayrı bir kullanıcı daha
güçlü olurdu; bugünkü tehdit (komut çalıştırma) bunsuz kapandı.

Kalıntı temizliği: `/var/lib/panely/.config/rclone` — K-098
denemelerinden kalan boş bir dizin — silindi.

---

## K-102 — Executor denetim günlüğü root'un dizinine taşındı

**Tarih:** 21 Eylül 2026
**Durum:** düzeltildi, canlıda taşındı ve ölçüldü

K-100'ün ikinci bulgusu. Günlük `/var/lib/panely` (daemon'un dizini)
içinden `/var/lib/panely-exec`'e (`0700 root:root`) taşındı. Daemon artık
günlüğü okuyamıyor da — ihtiyacı yok: `panely audit` onu RPC ile
executor'dan alıyor, dosyadan değil. Bu da ölçüldü: taşımadan sonra
`audit verify` executor zincirini yine okudu.

### Değişenler

- `panely-tmpfiles.conf`: `d /var/lib/panely-exec 0700 root root`
- `panely-exec.service`: `--journal /var/lib/panely-exec/exec-audit.log`,
  `ReadWritePaths=/var/lib/panely-exec`. `/var/lib/panely` yalnızca
  hacimler için kaldı.
- `cmd/panely-exec`: varsayılan yol. Ayrıcalıklı yüzey 2498'de, değişmedi.
- `install.sh`: eski günlük varsa executor'ı durdurup taşıyor.
  **Taşımadan önce etkin ExecStart'a bakıyor**: bir drop-in eski yolu
  taşıyorsa durup söylüyor. Canlı sunucuda tam olarak böyle bir drop-in
  vardı (`10-allow-repo.conf`); yalnızca birim güncellenseydi günlük
  taşınır, executor eski yerde BOŞ bir zincir başlatır ve geçmiş sessizce
  kopardı. Kurulum sonrası iki yeni kontrol: `panely` günlük dizinine
  yazamıyor, çalışan executor günlüğü yeni yolda açık tutuyor.

### Testler — ve mutasyonun kendi zayıflığı

`TestExecutorJournalOutsideDaemonDirs` üç dosyayı birlikte okuyor
(executor birimi, daemon birimi, tmpfiles). `TestOwnedPathsAreActuallyCreated`
ise eski bir boşluğu kapatıyor: `panelyOwnedPaths` listesi "bunları biz
yaratıyoruz" diyerek öneksiz `ReadWritePaths`'e izin veriyordu ama bunu
kimse doğrulamıyordu.

Mutasyonlar yeni `scripts/mutate-units.sh`'ta (6/6). İlk koşuda biri
**KIRMIZI OLMADI** — ve kusur testte değil mutasyondaydı: `replace`
ilk eşleşmeyi aldı, o da birimin yorum bloğundaki örnek satırdı. Test
yorumları okumadığı için yeşil kaldı. Mutasyon satır başına
çapalanınca yakalandı. K-080'in "zayıf mutasyon" sebebi, bu kez
betiğin ilk koşusunda.

### Canlı taşıma

`panelyd` executor'ı `Requires=` ile istiyor; executor durunca o da durdu
(ölçüldü: `inactive`) ve ikisi birlikte başlatıldı. Taşıma boyunca site
yoklandı:

```
önce    daemon 131 · executor 166 kayıt, GEÇERLİ · md5 7fff2277…
sonra   daemon 132 · executor 166 kayıt, GEÇERLİ · md5 7fff2277…
site    200 yoklamanın 200'ü → 200
```

### Düzeltme, açığı ölçen yöntemle doğrulandı

Aynı deney iki dizinde — ikincisi kontrol grubu:

```
                                   /var/lib/panely-exec    /var/lib/panely
panely → root dosyasını sil        Permission denied       çıkış 0 (silindi)
panely → aynı adla sahte günlük    Permission denied       —
panely → dizini listele            Permission denied       —
```

Kontrol grubu olmasa "silemedi" sonucu, deneyin hiçbir şeyi
silemeyecek biçimde kurulmuş olmasından da gelebilirdi.

### Kapatılmayan

- **Taşınan günlüğün geçmişi doğrulanamaz.** 166 kayıt açık kaldığı
  süre boyunca değiştirilebilir bir yerdeydi. Zincir geçerli, ama
  gizli anahtarı olmayan bir hash zinciri, yazabilen biri tarafından
  baştan kurulabilir. Bugünkü `GEÇERLİ`, geçmişin sahici olduğunu değil
  yalnızca tutarlı olduğunu söyler.
- **İki zincir hâlâ karşılaştırılmıyor** (K-079).
- **`install.sh`'ın taşıma bloğu gerçek bir kurulumda koşmadı.** Canlı
  taşıma aynı adımları elle, sırayla yaptı; bloğun kendisi bir sonraki
  `bootstrap`'ta ya da taze bir sunucuda ilk kez koşacak.
- Executor günlüğü açarken grubunu `--owner-group` (panely) yapıyor.
  Dizin `0700` olduğu için bu artık etkisiz; ayrıcalıklı yüzeye
  dokunmamak için kod değiştirilmedi.

### K-079'un geri çektiği iddianın KALAN kopyaları

Düzeltmeden sonra "0640 root:panely" ve "karşılaştırır" arandı. K-079
iddiayı `exec.proto`'nun tasarım kurallarından ve SECURITY.md'den
çekmişti, ama iddia yedi yerde daha yaşıyordu — biri **ayrıcalıklı
kodun paket belgesinde** (`internal/exec/journal.go`: "VerifyAuditChain
iki zinciri karşılaştırır ve düşürülen her kayıt fark olarak ortaya
çıkar"), biri **kullanıcıya basılan bir mesajda**:

```
EXECUTOR ZİNCİRİ KIRIK. panelyd bu dosyaya yazamaz (0640 root:panely);
bozulmuşsa root yetkisi kullanılmış demektir.
```

K-102'den önce bu mesajın sonucu yanlıştı: panelyd günlüğü
değiştirebiliyordu. Artık doğru, ama gerekçesi dizin; mesaj buna göre
yazıldı ve disk bozulması ihtimali eklendi. `api.proto`, `exec.proto`
(iki yer), `api/server.go`, `api/record.go`, `cmd/panely/audit.go`,
bir test yorumu ve bir test hata iletisi de düzeltildi. Hepsi yorum ya
da metin; ayrıcalıklı yüzey 2498'de.

Ders K-079'un kendisiyle aynı: **bir iddia geri çekildiğinde bütün
kopyaları aranmalı.** K-079 iki kopyayı buldu, yedisini bıraktı.

---

## K-103 — api.sock reddi artık günlüğe yazılıyor

**Tarih:** 21 Eylül 2026
**Durum:** düzeltildi, canlıda ölçüldü

K-095'in bulduğu kusur: panelyd yetkisiz bir bağlantıyı doğru biçimde
reddediyordu ama journal'da tek satır yoktu. gRPC el sıkışma hatalarını
kendi günlükçüsüne yazıyor ve o günlükçü varsayılan olarak sessiz.
İstemci yalnızca `connection reset by peer` görüyordu.

Somut zararı: `usermod -aG panely-client` ile eklenen ikinci bir
yönetici (SO_PEERCRED yalnızca birincil grubu raporlar, SECURITY.md)
reddedilir ve sunucu tarafında sebebine dair hiçbir iz bulamazdı.

**Karar:** `internal/api/credentials.go`'daki sarmalayıcı her el sıkışma
hatasını `pid/uid/gid` ile WARN olarak yazıyor. `internal/peercred`
executor grafiğinde (yüzeyden yer yer, 2 satır kaldı); daemon tarafındaki
sarmalayıcı grafikte değil — yüzey 2498'de kaldı.

### Ölçüm

`TestRejectedCallerIsLogged` düzeltmeden önce kırmızı gözlendi;
`TestAcceptedCallerIsNotLoggedAsRejected` kontrol grubu. Canlıda
(`e093541`, `/proc/<pid>/exe` md5 ile doğrulandı):

```
root             → reddedildi   pid=… uid=0   gid=0
panely (soket sahibi) → reddedildi   pid=… uid=999 gid=988
panely-client    → "etkin alarm yok", ret satırı YOK
normal kullanım  → 4 SSH komutu, 4 giriş, 0 ret satırı
yeniden başlatma → 120 yoklamanın 120'si 200
```

Son satır gürültü sorusunun cevabı: her bağlantıda "reddedildi" yazan
bir günlük gerçek reddi boğardı. Soket dizini `0750
panely:panely-client` olduğu için oraya ulaşabilen herkes zaten yerel
ve ayrıcalıklı; satırları çoğaltarak journal'ı doldurma riski ihmal
edilebilir.

---

## K-104 — Uzak yedek hedefi olarak Cloudflare R2 hazırlandı

**Tarih:** 21 Eylül 2026
**Durum:** betik + belge; sunucuya KURULMADI, zamanlayıcı KAPALI

Kullanıcı Cloudflare'in ücretsiz hizmetlerini kullanmak istiyor. İlk
aday uzak yedek, çünkü K-098'in mekanizması hazır ve yalnızca bir hedef
bekliyor. Ölçülen: alan adı (`erkanrzgc.dev`) Vercel DNS'te, Cloudflare'de
DEĞİL. R2 alan adına bağlı olmadığı için hemen kullanılabilir; proxy,
WAF, Tunnel ve DNS-01 ise DNS taşımasını gerektirir (kullanıcının kararı).

### R2, K-098'in varsayımını kırıyor

K-098 "sağlayıcıda silme yetkisi verme" diyordu. R2'nin belgesi
(21 Eyl okundu) dört token izni sayıyor: Admin Read & Write, Admin Read,
Object Read & Write, Object Read. **Silmesiz yazma yok** — yazabilen her
token silebilir. Silmeyi durduracak şey kovadaki **bucket lock**
(önek başına saklama süresi).

Bunun iki sonucu var:

1. **Betiğin budaması kilitle çatışır.** Kilitli dosyayı silmeye
   çalışan budama her koşuda hata basardı. `OFFSITE_KEEP=0` bu işi
   GÖRMEZDİ: o değer "yerelde olmayan her şeyi sil" demek. Açık bir
   anahtar eklendi: `OFFSITE_PRUNE=evet|hayir` (varsayılan `evet`,
   bilinmeyen değer reddediliyor). `hayir` iken eskiyenleri R2'nin
   yaşam döngüsü kuralı siliyor.
2. **Kilidin token'a ağır bastığı BELGEDE YAZMIYOR.** Belge kilidin
   silmeyi ve üzerine yazmayı engellediğini söylüyor, ama Object Read &
   Write token'ına karşı da geçerli olduğunu açıkça söylemiyor. Kurulumda
   kontrol gruplu ölçülecek: kilitli önekte silme reddedilmeli, kilitsiz
   önekte aynı token'la silme BAŞARILI olmalı.

### Anahtar sunucuda ölçüldü

Yerel bir rclone hedefiyle, yerelde olmayan eski bir dosya konup betik
koşturuldu:

```
OFFSITE_PRUNE=evet   → "1 tanesi siliniyor", eski dosya SİLİNDİ   (kontrol)
OFFSITE_PRUNE=hayir  → "uzak budama KAPALI",  eski dosya DURUYOR
OFFSITE_PRUNE=belki  → HATA, çıkış 1
```

Şifreli bir yedeğin boyutu da ölçüldü: 143.592 bayt. Günde 24 × 90 gün
≈ 310 MB; ücretsiz katman 10 GB.

### Belgeye eklenen bedel

Kilit silmeyi durduruyor ama YAZMAYI durdurmuyor. Ele geçirilen bir
sunucu kovayı `panely-` önekli büyük dosyalarla doldurabilir; 10 GB'ın
üstü ücretli ve kilit o dosyaların da 30 gün silinmesini engelliyor.
Kilit süresi bu yüzden "fark et ve müdahale et" penceresi kadar
tutuldu (30 gün), yaşam döngüsü 90 gün.

### Koddan okunan, henüz ÖLÇÜLMEYEN bir boşluk

Yükleme döngüsü uzaktaki dosyayı yalnızca ADIYLA atlıyor
(`grep -qxF "$enc" "$remote_list"`). Bir yükleme yanlış boyutla kalırsa
o koşu doğru biçimde başarısız oluyor; ama sonraki koşu dosyayı "zaten
var" diye atlıyor ve yeşil bitiyor. Bozuk kopya kalıcı olur ve R2'de
kilit onu yeniden yazmayı da engeller. Ayrı iş; önce ölçülecek.
→ Ölçüldü ve düzeltildi, bkz. K-105.

---

## K-105 — Uzak yedek, uzaktaki kopyayı yalnızca adıyla doğru saymıyor

**Tarih:** 21 Eylül 2026
**Durum:** ölçüldü, düzeltildi, yeniden ölçüldü

K-104'te koddan okunan boşluk önce ölçüldü. Sunucuda, geçici bir yerel
rclone hedefiyle, gerçek yedekler yalnızca okunarak:

```
KONTROL  boş hedef                      → yüklendi=24, kurban 143.592 bayt
DENEY    kurbanın 100 baytlık KESİK      → atlandı=1, çıkış 0,
         kopyası önceden uzakta            kurban uzakta 100 bayt KALDI
```

Betik bozuk bir yedeği başarı olarak raporluyordu. K-098'in kendi
kuralı — "kesilmiş bir yedek olmayandan kötüdür" — yükleme anında
uygulanıyor ama bir sonraki koşuda ad kontrolüyle atlanıyordu.

### Düzeltme

Uzak liste artık boyutlarıyla alınıyor (`rclone lsf --format ps`).
Her yedek önce şifreleniyor, çünkü beklenen boyutu bilmenin tek
güvenilir yolu bu; sonra uzaktaki boyutla karşılaştırılıyor. Tutmazsa
"UZAK KOPYA BOZUK" yazılıp yeniden yükleniyor.

Bunun mümkün olduğu da ölçüldü: age çıktısının içeriği her seferinde
farklı ama BOYUTU sabit (aynı yedek üç kez → 3 × 143.592 bayt).

### Yeniden ölçüm — dört durum

```
A  boş hedef (kontrol)                  → yüklendi=24
B  ikinci koşu, aynı hedef              → yüklendi=0 atlandı=24
C  kesik kopya uzakta                   → BOZUK yakalandı, yeniden yüklendi,
                                          kurban 143.592 bayt
D  kesik kopya DEĞİŞTİRİLEMEZ           → yüklenemedi, başarısız=1, çıkış 1
   (chattr +i — kilit benzetimi)
```

B, K-098'in sonsuz döngü dersinin kontrolü: düzeltme, sağlam kopyaları
her koşuda yeniden yükleseydi aynı sınıf hata geri gelirdi. D, R2'deki
kilit durumunun benzetimi: bozuk kopya yeniden yazılamıyorsa en azından
sessiz kalmıyor.

### Sınır

AYNI boyutta bozulmuş bir kopya bu denetimden geçer. Şifreli içerik
her seferinde farklı olduğu için karşılaştırılacak bir hash yok. Bunu
yakalayan tek yol bir geri yükleme tatbikatı.

---

## K-106 — R2 kilidi ölçüldü; rclone'un yükleme sonrası HEAD'i R2'de 501

**Tarih:** 24 Eylül 2026
**Durum:** ölçüldü; `rclone.conf`'a `no_head = true` eklendi, belge güncellendi

Kullanıcı R2'yi kurdu: `panely-yedek` kovası (Standard), bucket lock
`panely-` 30 gün, yaşam döngüsü `panely-` 90 gün, token Object Read &
Write yalnız bu kovaya. `/etc/panely/rclone.conf` 640 root:panely.

### Kilit — K-104'ün açık bıraktığı soru

Cloudflare belgesi kilidin token iznine ağır bastığını yazmıyordu.
Aynı token, `panely` kullanıcısı, iki önek:

```
panely-kilit-testi-… (kilitli)   sil          → 409, dosya DURUYOR
                                 üzerine yaz  → 409, boyut değişmedi
kontrol-testi-…      (kilitsiz)  sil          → çıkış 0, SİLİNDİ
```

Kontrol grubu şart: yalnız 409 görülseydi "token'ın silme izni yok"
diye de okunabilirdi. Kilitsiz dosyanın aynı token'la silinmesi reddin
kilitten geldiğini kanıtlıyor. `panely-kilit-testi-…` 30 gün kovada
kalıyor (10 bayt), sonra yaşam döngüsü siliyor.

### Beklenmeyen bulgu: her yükleme "başarısız"

İki test yüklemesi de `501 Not Implemented` ile çıkış 1 verdi — ama
dosyalar kovadaydı. `--dump headers` ile istekler ayrıldı:

```
HEAD /…                  → 404   (var mı? yok — normal)
PUT  /…                  → 200   (yazıldı)
HEAD /…?versionId=…      → 501   (R2 desteklemiyor)
```

Kilitli kovada R2 PUT yanıtında `X-Amz-Version-Id` döndürüyor;
sunucudaki rclone 1.60.1 ardından o sürümü HEAD ile soruyor.
Düzeltilmeseydi betik her yüklemeyi `başarısız` sayar, birim her gece
`failed` kalırdı — ve arıza hâlâ kimseye bildirilmiyor (K-098).

`no_head = true` rclone'un yükleme sonrası HEAD'ini kapatıyor. Bu bir
doğrulamayı kaldırmak değil: betik yüklemeden sonra boyutu kendisi,
LİSTEleyerek ölçüyor (`rclone size --json`) ve o yol R2'de çalışıyor.
Ölçüm, 143.592 baytlık bir dosyayla:

```
KONTROL  ayarsız              → çıkış 1
DENEY    --s3-no-head          → çıkış 0, size=143.592 (yerel 143.592)
         rclone.conf'ta no_head → bayraksız çıkış 0, size doğru
```

Bütün test dosyaları silindi; kovada yalnızca kilit testi dosyası var.

rclone'u güncellemek sorunu başka yoldan çözebilirdi ama dışarıdan ikili
indirmek ayrı bir karar; yapılandırma satırı yeterli ve belgelendi.

---

## K-107 — Uzak yedek ilk kez AĞA çıktı: birim kendi DNS'ini kapatıyordu

**Tarih:** 24-25 Eylül 2026
**Durum:** düzeltildi, gerçek birimle R2'ye yüklendi, kullanıcının
makinesinde çözüldü; zamanlayıcı hâlâ KAPALI

`offsite.conf` yazıldı (`OFFSITE_PRUNE=hayir`) ve ilk yükleme elle
değil gerçek systemd birimiyle başlatıldı. Birim düştü:

```
lookup ….r2.cloudflarestorage.com on 127.0.0.53:53:
write udp 127.0.0.1:…->127.0.0.53:53: write: operation not permitted
```

`IPAddressDeny=localhost` (yükleyici ele geçirilirse host'un yerel
servislerini taramasın diye) systemd-resolved'ın 127.0.0.53'teki
çözücüsünü de kapatıyordu. rclone Go'nun kendi çözücüsünü kullanıyor ve
`/etc/resolv.conf`'taki adrese UDP ile gidiyor.

K-098 bu birimi "uçtan uca kanıtlandı" diye kaydetmişti; sınaması yerel
bir rclone hedefiyle yapıldığı için ağ yolu hiç yürünmemişti. K-098'e
bant eklendi. Doğru olan tek şey: birim hatayı SESSİZ geçmedi, `failed`
kaldı ve hiçbir şey yüklenmedi.

### Düzeltme önce GEÇİCİ birimle ölçüldü

Yüklü birime dokunmadan `systemd-run` ile aynı kısıtlar:

```
KONTROL  birimdeki kısıtlar aynen          → DNS düştü, çıkış 1
DENEY    + IPAddressAllow=127.0.0.53       → R2 listelendi, çıkış 0
YAN ETKİ izinle birlikte 127.0.0.1:22      → KAPALI
KONTROL  kısıtsız süreçten 127.0.0.1:22    → AÇIK
```

Son iki satır istisnanın yalnızca çözücüyü açtığını gösteriyor; kısıtsız
kontrol olmasa "KAPALI" sonucu, deneyin hiçbir şeye bağlanamayacak
biçimde kurulmuş olmasından da gelebilirdi.

(`systemd-run -p IPAddressDeny=localhost` bu sürümde "Failed to parse
IP address prefix" veriyor; ölçümde sembolik adlar açık öneklere
çevrildi. Birim dosyasında sembolik ad çalışıyor — `systemctl show`
çözülmüş hâlini gösterdi.)

### Kilitlendi

`TestOffsiteUploaderCanResolveNamesButNotReachLocalhost` iki yönü de
sınıyor: istisna yoksa ad çözülemez; istisna `localhost` ya da
`127.0.0.0/8` kadar genişse engelin amacı kalmaz. `mutate-units.sh`'a
üç mutasyon eklendi, 9/9 yakalandı.

### Gerçek koşu

```
1. koşu  yüklendi=24 atlandı=0 başarısız=0   birim success
         uzakta 24 × 143.592 bayt (+ K-106'nın 10 baytlık kilit testi)
2. koşu  yüklendi=0  atlandı=24 başarısız=0  (K-105: churn yok)
```

### Geri dönüş yolu — kullanıcının makinesinde

Bir yedek R2'den indirildi ve kullanıcının Windows makinesindeki özel
anahtarla çözüldü:

```
DENEY    doğru anahtar  → çıkış 0, "SQLite format 3", integrity_check=ok
                          md5 528aba4a… = sunucudaki orijinalin md5'i
KONTROL  yeni üretilmiş yanlış anahtar → "no identity matched", çıkış 1,
                          dosya oluşmadı
```

md5 eşitliği bayt bayt aynılık demek: şifreleme, yükleme, indirme ve
çözme zinciri hiçbir şey kaybetmiyor. Çözülen kopya (uygulama sırlarını
taşıyor) ölçümden hemen sonra silindi.

⚠ İlk yanlış-anahtar ölçümü "çıkış 0" gösterdi: komut PowerShell'de bir
boruya bağlanmıştı ve `$LASTEXITCODE` borunun son elemanından geldi.
Dosyanın oluşmaması gerçek kanıttı; ölçüm borusuz tekrarlandı ve çıkış
1 verdi. Eski bir ders yeniden: çıkış kodunu boruyla ölçme.

### Kalan

- Zamanlayıcı **KAPALI** — açmak kullanıcının kararı.
- Arıza bildirimi hâlâ yok: birim düşerse `failed` kalır, kimse haber
  almaz. Bu koşu bunun tam örneğiydi.

> Sonrası: zamanlayıcı kullanıcı onayıyla 24 Eyl'de açıldı; ilk
> otomatik koşu 25 Eyl 00:20 UTC'de `yüklendi=3 atlandı=21
> başarısız=0` ile bitti. Arıza bildirimi K-108'de bağlandı.

---

## K-108 — Alarm teslimatı: ayrı gönderici, journal'dan Telegram'a

**Tarih:** 25 Eylül 2026
**Durum:** kuruldu ve sandbox'ta ölçüldü; gerçek mesaj kullanıcının bot
kurulumunu bekliyor, zamanlayıcı KAPALI

K-092 alarm TESPİTİNİ getirdi, teslimatı kullanıcı kararına bıraktı:
panelyd `IPAddressDeny=any` taşıyor. K-098 "ayrı gönderici süreç"
desenini çalışır hâle getirdi. Bu kayıt onu alarmlara uyguluyor.

### Gönderici NE OKUYOR — karar

İki aday vardı:

| | okunan | anahtar kime açık |
|---|---|---|
| veritabanı | `panely.db` (0600 panely) | gönderici `panely` olarak koşmak zorunda → **daemon anahtarı okur** |
| **journal** | panelyd'nin `msg=ALARM` satırları | gönderici ayrı kullanıcı → daemon okuyamaz |

Journal seçildi. Kenar tetikleme zaten panelyd'de yapılıyor; journal'a
yalnızca GEÇİŞLER düşüyor, yani gönderici yeni bir karar vermiyor,
taşıyor. `/var/log/journal` var — kalıcı; imleç yeniden başlatmadan
sonra kaldığı yerden devam ediyor.

⚠ **Bedel:** `systemd-journal` grubu BÜTÜN sistem journal'ını okur.
Kabul edildi: sürecin dışarıyla tek teması Telegram API'si ve yanıtın
yalnızca HTTP kodu okunuyor. Uzak yedek aynı dengeyi kurmuştu (sırlı
yedekleri okuyan, ağ gören süreç).

### Ölçülen varsayımlar (sunucuda, geçici birimlerle)

```
DynamicUser + systemd-journal   → 8 ALARM satırı okunuyor
DynamicUser, grupsuz (kontrol)  → 0 — hata YOK, SESSİZCE boş
LoadCredential                  → birim anahtarı alıyor
panely kullanıcısı              → anahtar dosyasını OKUYAMIYOR
```

İkinci satır bir teste dönüştü: izinsiz journalctl hata vermiyor,
gönderici "gönderilecek bir şey yok" diye mutlu çıkardı.

```
journalctl --cursor-file  imleci satırları BASTIĞI ANDA ilerletiyor
```

Bu yüzden imlecin geçici bir kopyası ilerletiliyor ve yalnızca gönderim
başarılıysa kalıcı imlecin yerine konuyor (aynı dizinde, atomik).
Telegram'a ulaşılamazsa olay kaybolmuyor, bir sonraki koşuda yeniden
deneniyor. İlk koşu imleci "şimdi"ye koyuyor; geçmiş yağdırılmıyor.

```
dakikada bir koşu, sınırsız        → koşu başına 2 journal satırı
LogLevelMax=notice, başarılı koşu  → 0
LogLevelMax=notice, başarısız koşu → 2 (görünür kalıyor)
LogLevelMax=warning, başarısız     → 1 (bir satır YUTULUYOR — reddedildi)
```

### Uzak yedek arızası: OnFailure

Uzak yedeğin başarısızlığı panelyd'de ALARM üretmiyor. K-098'den beri
her kayıt "arıza kimseye bildirilmiyor" diyordu. `panely-offsite.service`
artık `OnFailure=panely-notify-failure@%n.service` taşıyor. Canlıda:

```
KONTROL  başarılı yedek koşusu            → bildirim birimi tetiklenmedi (0)
DENEY    bilerek bozuk koşu (geçici       → bildirim birimi TETİKLENDİ
         /run drop-in, sonra kaldırıldı)     (243/CREDENTIALS — anahtar
                                             dosyası henüz yok, beklenen)
```

### Sandbox, sahte anahtarla

Birimin kısıtlarıyla geçici bir süreçte, sahte bir anahtarla:

```
izle, ilk koşu   → "imleç şimdiye kondu", çıkış 0
izle, ikinci     → sessiz, çıkış 0
hata             → Telegram http=401 "Unauthorized", çıkış 1
çıktıda anahtar  → 0 kez
```

401, DNS + ağ + TLS yolunun sandbox içinden Telegram'a ulaştığını
kanıtlıyor; K-107'nin DNS dersi baştan uygulandığı için ilk denemede.
Anahtar URL'de ama argv'de değil: `curl -K -` onu standart girdiden
okuyor.

İlk sandbox denemesi 203 (EXEC) ile düştü: betik `/tmp`'ye konmuştu ve
`PrivateTmp` birime ayrı bir `/tmp` veriyor. Kurulum hatası, betik değil.

### Kilitlenenler

- `scripts/check-notify-format.sh` — biçimlendirici, 7 durum, CI'da.
  Elle dört mutasyonla sınandı (tırnaklı ayrıştırma kapatıldı, kapanış
  "uyarı" yapıldı, bilinmeyen durum "düzeldi" yapıldı, kaçışlı tırnak
  çözülmedi); dördü de kırmızı.
- `notifyunit_test.go` — anahtar daemon'a kapalı, journal grubu var,
  DNS istisnası yalnızca çözücü, IPv4+IPv6 açık, OnFailure bağlı,
  LogLevelMax=notice.
- `mutate-units.sh` — 10 yeni mutasyon, toplam 19/19.

### Kapatılmayan

- **Gerçek mesaj henüz gönderilmedi** — kullanıcı botu kurunca
  `panely-notify-failure@deneme.service` ile uçtan uca denenecek.
- **Göndericinin kendisi düşerse** kimse haber almaz. Tek sunucuda bunu
  yakalayacak bir şey yok; dışarıdan bir nabız gerekiyor (ör. Cloudflare
  Worker). Ayrı karar.
- **Çekirdek birimler (panelyd, executor, caddy) OnFailure taşımıyor.**
  `Restart=on-failure` ile varsayılan `RestartMode=normal`'da her
  yeniden başlatma OnFailure'ı tetikleyebilir; davranış ölçülmeden
  eklenmedi.
- `panely bootstrap` ne uzak yedeği ne göndericiyi kuruyor; ikisi de
  elle, belgedeki adımlarla.

### Kurulumda çıkan iki kusur (25 Eyl)

**1. Yapıştırılan anahtarın sonunda boşluk.** Kullanıcının dosyasında
değer 47 karakterdi, son karakter boşluk (değer gösterilmeden, biçim
maskelenerek ölçüldü). Biçim denetimi haklı olarak reddetti ama kullanıcı
sebebi göremedi. Aynı şey `rclone.conf`'ta da olmuştu. Ayrıştırıcı artık
baştaki/sondaki boşluğu ve CR'yi kırpıyor; ortadaki boşluk hâlâ
reddediliyor (kontrol grubu). Test: 5 durum; kırpma kapatılınca 3'ü
kırmızı.

**2. `LogLevelMax=notice` betiğin kendi satırlarını da susturuyordu.**
"İlk koşu" satırı journal'a düşmedi. Ölçüldü: düz satır kayboluyor,
`<5>`/`<3>` önekli satırlar kalıyor. Önek olmasa bir gönderim
başarısız olduğunda SEBEBİ görünmezdi. `log`/`die` artık journal'a
yazarken (`$JOURNAL_STREAM`) önek ekliyor; terminalde eklemiyor. Test:
iki durum; önek kapatılınca kırmızı.

### Uçtan uca — gerçek alarm, gerçek Telegram

Bot kuruldu (@erkanbahcebot), sohbet kimliği `sohbet-bul` ile bulundu,
deneme mesajı gerçek birimle (`panely-notify-failure@deneme`) gitti ve
kullanıcıya ulaştı. Zamanlayıcı açıldı. Tatbikat: yedek dizini `0500`,
panelyd yeniden başlatıldı; sonra geri alındı.

```
ALARM durum=acildi backup_failed:panely.db   → gönderildi, ≤34 sn
ALARM durum=kapandi                          → gönderildi
site                                          → 163/163 yoklama 200
panelyd otomatik yeniden başlatma             → 0
göndericinin başarısız koşusu                 → 0
son durum                                     → dizin 700, etkin alarm 0
```

Kullanıcı iki mesajı (KRİTİK, DÜZELDİ) Telegram'da ekran görüntüsüyle
teyit etti.

---

## K-109 — Dış nabız: gönderici kendi ölümünü bildiremez, Worker bildirir

**Tarih:** 25 Eylül 2026
**Durum:** CANLI — Worker yüklendi, zincir uçtan uca ve kontrol gruplu
ölçüldü (aşağıda "Canlı ölçüm")

K-108'in kapatmadığı satır: alarm göndericisi durursa ya da sunucu
tamamen kapanırsa, bunu bildirecek bir şey sunucuda kalmıyor. Tek
sunucuda çözümü yok; kontrol dışarıda olmak zorunda.

### Tasarım

- **Nabzı gönderici atıyor**, ikinci bir ağ birimi değil. Gönderici zaten
  dakikada bir koşuyor ve ağa çıkabiliyor. Nabız `izle` BAŞARIYLA
  bittikten sonra atıldığı için "sunucu açık" değil "alarm göndericisi
  çalışıyor" kanıtlanıyor — kapatılmak istenen boşluk tam olarak bu.
  Bedeli bağlılık: Telegram'a ulaşılamazsa nabız da kesilir (belgede).
- **Alarm YOKLUKTA çalıyor.** Worker'ın `/ping` yolu yalnızca zamanı
  yazıyor; karar 5 dakikada bir koşan zamanlanmış kontrolde. Alarm ping
  yolunda verilseydi ölü sunucu tam aranan durumda sessiz kalırdı.
- **Eşik 15 dakika**, ölçülen aralıklardan: gönderici 60 sn, nabız ~5 dk
  (seyreltilmiş), kontrol 5 dk. Daha dar bir eşik zamanlayıcı
  oynamasında yanlış alarm üretir.
- **Kenar tetikleme** Worker'da da: `var` / `yok` / `hic` durumları;
  mesaj yalnızca geçişte.

### Ücretsiz katman — belgeden okundu (25 Eyl)

```
Workers   günde 100.000 istek, hesap başına 5 zamanlanmış tetikleyici
KV        günde 1.000 yazma, 100.000 okuma
```

Gönderici dakikada bir koşuyor; her koşuda nabız atsaydı günde 1.440
yazma, sınırın üstü. Nabız 4 dakikadan taze bir nabız varsa atlanıyor:
günde ~300 yazma (canlıda ~320 ölçüldü, aşağıda).

### Kurallar ve testler

- Worker'ın kararı saf bir fonksiyon (`karar.js`), `node --test` ile
  12 durum; Worker'ın kendisi sahte KV ve sahte fetch ile 8 durum. CI'da.
- **Telegram'a ulaşılamazsa durum YAZILMIYOR** — yazılsaydı bir sonraki
  kontrol "zaten alarmda" deyip susardı ve alarm hiç ulaşmazdı.
- Ping anahtarı sabit zamanlı karşılaştırılıyor (iki tarafın SHA-256'sı
  alınıp `timingSafeEqual`). `PING_TOKEN` tanımsızsa hiçbir ping kabul
  edilmiyor (503).
- KV'den bozuk bir damga gelirse (NaN) "taze" sayılmıyor: NaN ile her
  karşılaştırma false döner ve alarm hiç çalmazdı.
- Gönderici tarafında nabız ayarı yarımsa (yalnız URL ya da yalnız
  anahtar, http, kısa anahtar) çalışma reddediliyor — 6 yeni test.

Elle mutasyonlar: karar (sınır `>`→`>=`, kenar tetikleme kaldırma, NaN'ı
taze sayma, ilk gözlemde mesaj) 4/4; Worker (gevşek anahtar
karşılaştırması, PING_TOKEN'sız kabul, durumu hiç yazmama, durumu
Telegram'dan ÖNCE yazma) 4/4.

⚠ Dördüncü Worker mutasyonunun ilk ölçümü GEÇERSİZDİ: satır içi Python,
bash'in `/tmp`'sini göremedi, mutasyon uygulanmadı ve "fail 2" bir
önceki mutasyondan kalmıştı. Yeniden, dosya yerinde değiştirilerek
yapıldı; tam ilgili test düştü. Bu projede tanıdık sınıf (K-096):
mutasyonun uygulandığı ölçülmeden sonucu okunmamalı.

### Canlı ölçüm (25 Eyl)

Saatler UTC. Telegram mesajları kontrol turundan 0–1 dk sonra düştü
(ekranda TR saati, UTC+3). Mesajları kullanıcı Telegram'da gördü;
sunucu tarafı ssh ile, Worker tarafı KV'den okundu.

Önce Worker'ın kapısı, dışarıdan:

```
GET  /                       404
POST /ping, anahtarsız       401
POST /ping, yanlış anahtar   401
```

Sonra zincir. Gönderici zamanlayıcısı elle durduruldu; geri açılması
önceden `systemd-run --on-calendar` ile zamanlandı; aradaki sürede
sunucuya elle müdahale edilmedi:

```
22:35     🟡 NABIZ HİÇ GELMEDİ   Worker yüklü, sunucu henüz nabız atmıyor
22:40     (mesaj yok)            aynı durum, TEKRAR ETMEDİ
22:43:42  ilk nabız              son-nabiz yazıldı (yalnızca HTTP 204'te yazılır)
22:44:11  panely-notify.timer durduruldu
22:45     ✅ NABIZ GERİ GELDİ
22:50     (mesaj yok)            nabız 6 dk bayat, eşiğin altında
22:55     (mesaj yok)            11 dk bayat, eşiğin altında
23:00     🔴 NABIZ YOK           "17 dakikadır haber alınamıyor"
23:05     (mesaj yok)            aynı durum, TEKRAR ETMEDİ
23:07:23  zamanlayıcı kendiliğinden geri açıldı
23:10     ✅ NABIZ GERİ GELDİ
```

- **Eşik karar veriyor, bayatlık tek başına değil:** 6 ve 11 dakikalık
  turlar sustu, 17 dakikalık tur çaldı.
- **Kenar tetikleme iki alarm durumunda da:** 🟡 (`hic`) ve 🔴 (`yok`)
  birer kez geldi; sonraki turlar sustu.
- **Gecikme:** son nabızdan alarma ~17 dk. Tasarım sınırı: eşik 15 dk +
  kontrol aralığı en çok 5 dk.
- **İki taraf aynı nabzı görüyor:** 23:11 nabzı KV'de `23:11:53.980`,
  sunucudaki dosyada `23:11:54`.
- **Kontrol grubu — gönderici çalışırken sessizlik:** 23:15, 23:20 ve
  23:25 turlarında mesaj gelmedi. Bir gece boyunca da (23:10 → ertesi
  gün 10:56, ~140 tur) tek mesaj gelmedi: kullanıcının Telegram ekranı,
  sunucuda 0 başarısız nabız ve 0 başarısız koşu, KV'de `durum=var`.
- **Nabız sıklığı:** 23:11:54 → 23:16:24 → 23:21:03, yani ~4,5 dk.
  Günde ~320 KV yazması; sınır 1000.

Canlıda ölçülMEYEN: Telegram'a ulaşılamadığında durumun yazılmaması —
yalnızca birim testi ve mutasyonla (yukarıda).

### Kalan

- Worker'ın kendisi durursa kimse haber almaz — zincirin son halkası.
  Cloudflare kesintisi ya da hesap sorunu sessiz kalır.
- Çekirdek servislerin çöküşü hâlâ bildirilmiyor; sıradaki iş (→ K-110).

## K-110 — Çekirdek servis çöküşü: OnFailure değil, journal olayı + cgroup

**Tarih:** 26 Eylül 2026
**Durum:** CANLI — kuruldu, gerçek bir çöküşle uçtan uca ölçüldü
(aşağıda "Canlı ölçüm")

panelyd kendi ölümünü bildiremez. panely-exec ve panely-caddy'nin
çöküşünü de kimse bildirmiyordu (K-108 yalnızca panelyd'nin alarmlarını
ve uzak yedeği kapsıyordu).

### Ölçüm önce: OnFailure= ne yapıyor? (systemd 255, `RestartMode=normal`)

Geçici birimler `/run/systemd/system` altında, çekirdek birimlerle aynı
yeniden başlatma ayarıyla (`Restart=on-failure`, `RestartSec=2s`,
varsayılan başlatma sınırı 10 sn'de 5). Çekirdek servislere dokunulmadı.

⚠ İlk koşu GEÇERSİZDİ: `/run` `noexec` bağlı, test betikleri hiç
çalışmadı (203/EXEC) ve her durum "çökme döngüsü" ölçtü. Başlangıç
satırı bunu gösteriyordu ama betik bakmıyordu. Betikler `/bin/sh` ile
çağrıldı ve "başlangıç `running` değilse dur" kapısı eklendi.

```
durum                        OnFailure   sonra
exit 2 (panik benzeri)       1 kez       systemd geri getirdi
SIGKILL (OOM benzeri)        1 kez       systemd geri getirdi
systemctl restart (kontrol)  0           —
systemctl stop (kontrol)     0           —
exit 0                       0           ÖLÜ KALDI — sessiz ölüm
çökme döngüsü, 40 sn         18 kez      döngü SÜRÜYOR (NRestarts=17)
OnFailure hedefi yok         —           birim yine normal yeniden başladı
```

- **Başlatma sınırı hiç dolmuyor.** Her yeniden başlatma ~2,25 sn;
  10 sn'lik pencereye 5 başlatma sığmıyor. Döngü sonsuz. Gerçek hayatta
  da oldu: journal'da panelyd 4 Ağustos 17:57–18:04 arasında **155 kez**
  `core-dump` ile çökmüş (ilk kurulumdaki seccomp SIGSYS). OnFailure'a
  bağlansaydı 2 sn'de bir Telegram mesajı giderdi.
- **`exit 0` sessiz.** `Restart=on-failure` yeniden başlatmıyor,
  OnFailure tetiklenmiyor.

İkisi de OnFailure'ı eledi.

### `systemctl show` de olmuyor

Göndericinin dakikalık turundan birimin durumunu okumak istendi:
`Transport endpoint is not connected`. Sertleştirme satırları tek tek
denendi — hepsi başarısız, **yalnızca `DynamicUser=yes` bile**.
`User=nobody` ile okunuyor. dbus 1.14.10; dbus.service journal'ına ret
satırı düşmüyor. **Sebep kesinleşmedi.** Göndericinin kimlik modelini
(K-108) değiştirip ona bir veri yolu istemcisi vermek yerine başka yol
seçildi.

### Tasarım: yeni yetki yok

- **Çöküş: systemd'nin "Failed with result" olayı**
  (`MESSAGE_ID=d9b373ed55a64feb8242e02dbe79a49c`, `UNIT_RESULT` alanı).
  Sandbox'lı göndericinin kopyasından, bilinen pencerelerle ölçüldü:
  exit 2 → 1, SIGKILL → 1, restart → 0, stop → 0, exit 0 → 0,
  döngü → 18. Birebir.
- **Çalışıyor mu: birimin cgroup'unda süreç var mı.** Sandbox'tan
  okunuyor, root'un gördüğüyle aynı.
- **Kenar tetikleme**, dört durum: `saglam`, `coktu`, `dongu`,
  `calismiyor`. Döngü iki mesaj üretiyor (🟠 ÇÖKTÜ, 🔴 ÇÖKME DÖNGÜSÜ),
  sürdükçe sessiz, bitince ✅. "Çalışmıyor" için iki tur şart:
  yükseltmedeki kısa yeniden başlatma alarm vermesin.
- **En az bir kez teslim**, `izle` ile aynı desen: imleç ve durum ancak
  gönderim başarılıysa ilerliyor.

Ölçümle bulunan iki tuzak:

- **Süzülmüş sorgu imleç YAZMIYOR.** `MESSAGE_ID` ile süzülen sorgu hiç
  eşleşme bulamazsa `--cursor-file` boş kalıyor (ölçüldü). Çöküş geçmişi
  olmayan bir sunucuda her koşu "ilk koşu" olurdu ve ilk çöküş, imleç
  "şimdi"ye konurken yutulurdu. İmleç birimlerin bütün akışında
  tutuluyor, olay sonra süzülüyor.
- **Sahte olay yazılabiliyor.** Sıradan bir süreç `UNIT=` ve
  `MESSAGE_ID=` alanlarını kendisi yazabiliyor (`logger --journald` ile
  ölçüldü). `-u panely-caddy` onu göstermiyor, ama sorgu panelyd'nin
  akışını da okuduğu için ele geçirilen panelyd caddy adına sahte
  çöküş yollayabilirdi. Yalnızca `_PID=1` kabul ediliyor; o alanı
  journald koyuyor.

Mesaj yalnızca systemd'nin alanlarını taşıyor. Servisin kendi çıktısı,
ör. bir panik mesajı, Telegram'a gitmiyor; içinde veri olabilir.

### Testler

`scripts/check-notify-format.sh` (CI): karar 13, ayıklayıcı 5 (satırlar
canlıdan birebir: gerçek, sahte, başka olay, servisin kendi satırı),
mesaj 6, sahte ortamda uçtan uca tur 8 (ilk koşu geçmişi göndermez,
gönderim başarısızsa durum ilerlemez).

Elle mutasyonlar 9/9 yakalandı. Her mutantın tam bir kez uygulandığı ve
`bash -n`'den geçtiği ölçüldü (K-096): iki tur kuralı → bir tur, döngüde
tekrar mesaj, `_PID=1` şartı yok, `MESSAGE_ID` şartı yok, gönderim hatası
yutuldu, ilk koşuda geçmiş okundu, cgroup hep dolu, çöküp kalkmayanın
sayacı başlamadı, düzelme mesajı yok.

Testin kendisinde bir boşluk bulundu: "henüz sessiz" testi mesaj dosyası
hiç yokken de geçiyordu. Sıkılaştırıldı.

### Canlı ölçüm (26 Eyl, UTC)

Kurulumdan önce canlıdaki betik ve birim, önceki commit'le md5 olarak
birebir aynıydı; eski hâlleri `/root/*.yedek-20260926T105947Z`.

```
10:59:48  kuruldu (md5 depoyla aynı)
11:01:53  ilk koşular: servis imleci + durum dosyası, üç birim "saglam",
          mesaj YOK (ilk koşu geçmişi göndermez), başarısız koşu 0
11:03:05  systemctl kill -s SIGKILL panelyd
          → PID 408441 → 545407, NRestarts=1, 4 sn içinde active
          → journal: "Failed with result 'signal'"
11:04:14  🟠 gönderildi (69 sn sonra), durum panelyd=coktu
11:05:24  ✅ gönderildi, durum panelyd=saglam
```

- Site, öldürme dahil 200 saniye boyunca **937/937 200**. Trafik
  caddy'den geçiyor; panelyd'nin ölümü uygulamaları etkilemiyor.
- Gönderici 11:03'ten sonra 0 başarısız koşu.
- Telegram (kullanıcının ekranı, TR saati): 14:04 "🟠 ÇÖKTÜ —
  panelyd.service: 1 kez (signal), systemd yeniden başlattı", 14:05
  "✅ TOPARLANDI — panelyd.service: son kontrolden beri çökmedi". Arada
  ve öncesinde (02:11'den beri) başka mesaj yok.
- `systemctl kill` "auxiliary processes" için `Invalid argument` uyarısı
  verdi; ana süreç yine öldü (PID değişti, NRestarts arttı).

Canlıda ölçülMEYEN: döngü, "çalışmıyor" (iki tur) ve sahte olay yolları —
yalnızca testler ve mutasyonla. caddy'ye bilerek dokunulmadı (trafik
keser).

### Kapsam dışı — açıkça

- **Askıda kalma.** Birimlerde `WatchdogSec` yok. Kilitlenen bir
  panelyd'nin süreci yaşıyor, cgroup'u dolu; "çalışıyor" görünür.
- Gecikme ~1 dakika (gönderici zamanlayıcısı).
- Başlatma sınırının hiç dolmaması çekirdek birimlerin bir özelliği.
  Değiştirmek (ör. `StartLimitIntervalSec`) ayrı karar; bu kayıt
  değiştirmiyor, yalnızca bildiriyor.

## K-111 — Hacim yedeği: her şeyi okuyan, hiçbir yere ulaşamayan birim

**Tarih:** 26 Eylül 2026
**Durum:** CANLI — kuruldu, zamanlayıcı açık; R2'den uçtan uca geri
yükleme tatbikatı geçti (aşağıda "Canlı ölçüm")

K-091 hacim verisini ölçerek kapsam dışı bırakmıştı: panelyd
`/var/lib/panely/volumes/<uyg>` (root:root 0750) dizinine traverse bile
edemiyor. İki yol yazılmıştı, ikisi de bir şey götürüyordu: executor'a
yeni RPC (ayrıcalıklı bütçe 2498/2500) ya da dizinleri `panely` grubuna
açmak ("panelyd uygulama verisini okuyamaz" güvencesi).

### Üçüncü yol: ayrı bir arşivleyici birim

Uzak yedeğin (K-098) ve alarm göndericisinin (K-108) deseni: yetki, işi
tek şey olan ayrı bir birimde. Bu birim **her şeyi okuyabiliyor** ama:

- ağı yok, hiçbir soket açamıyor
- yalnızca kendi çıktı dizinine yazıyor
- dışarı **yalnızca şifreli metin** veriyor: `age` açık anahtarla, özel
  anahtar sunucuda yok

panelyd çıktıyı okuyabilir ama içindeki veriyi okuyamaz. Executor
bütçesi 0 satır; güvence yerinde.

### Ölçüm önce (sunucuda, kontrol gruplu)

```
okuma       CAP_DAC_READ_SEARCH ile pfprobe/veri (101:101 0750) okundu
            KONTROL: yetkisiz → "Permission denied"
Docker      RestrictAddressFamilies=none ile sokete bağlanamadı (curl 7)
            KONTROL: kısıtsız birim BAĞLANDI — root uid soketin sahibi
ağ          PrivateNetwork ile 1.1.1.1'e ulaşılamadı
sembolik    -h olmadan: bağ olarak, 0 bayt içerik
bağ         KONTROL -h ile: /etc/shadow'un 933 baytı arşive girdi
çıktı       640 root:panely, age başlığı; panely OKUYOR, silemiyor,
            üzerine yazamıyor, yanına dosya koyamıyor
alıcı       /etc/panely root:root 0755, offsite.conf root:panely 0640;
anahtarı    panely içine dosya koyamıyor, dosyaya yazamıyor
            KONTROL: panely dosyayı okuyabiliyor (ölçüm panely olarak koştu)
```

Docker satırı tasarımın en önemli bulgusu: yetkileri kırpılmış root
bile Docker soketinin SAHİBİ olduğu için ona bağlanabiliyor, ve Docker'a
ulaşan süreç host'un tamamı. `PrivateNetwork` Unix soketlerini
kapatmıyor; adres ailesi yasağı şart.

Ölçümün kendisinde iki geçersiz koşu vardı: `systemd-run -p` adres
ailesi yasağını kabul etmedi (birim dosyasıyla yeniden ölçüldü);
"panely silebilir: EVET" satırı dosya HİÇ oluşmadığı için sahteydi
(`rm -f` yine başarı döndü). `-h` kontrolü de ilk hâlinde 0 çıkmıştı:
tar akışında içerik satır başına düşmüyor, `^root:` araması boş
kalıyordu. Üçü de düzeltilip yeniden ölçüldü.

### Taşıyıcı duvar: alıcı anahtarı

Alıcıyı değiştirebilen biri kendi anahtarını koyar ve her şeyi okuyan
bu birim bütün uygulama verisini ona şifreler; panelyd çıktıyı
okuyabildiği için güvence biterdi. Bu yüzden:

- `offsite.conf` ve köke kadar her üst dizin root'un olmalı, grup ve
  diğerleri yazamamalı (K-100); değilse çalışma reddediliyor
- dosya `source` EDİLMİYOR, ayrıştırılıyor: her şeyi okuyan süreçte
  `source`, oraya yazılan komutu o yetkiyle çalıştırmak olurdu
- alıcı `^age1[a-z0-9]{58}$` değilse reddediliyor

### Tutarlılık: anlık görüntü DEĞİL

Uygulama durdurulmuyor: durdurmak Docker yetkisi ister, bu da birimi
root'a eşdeğer yapar. cgroup dondurma, bir hata anında konteyneri donmuş
bırakma riski taşıyor. Sonuç: veritabanı taşıyan hacimlerde geri
yüklenen kopya tutarsız olabilir. README veritabanı dökümünü hacme
almayı söylüyor. tar'ın 1 çıkışı ("dosya okunurken değişti") uyarı
olarak yazılıyor, arşiv tutuluyor.

### Yükleyici

Hacim arşivleri zaten şifreli; yeniden şifrelenmiyor, boyut
karşılaştırması yerel şifreli dosyanın boyutuyla (K-105). Veritabanı
yedeği hiç yoksa koşu yine düşüyor: hacim arşivi bunu örtmemeli.

**Mutasyon testi gerçek bir hata buldu:** ilk hâlinde uzak budama
bütün hacim arşivlerini TEK grupta, ADA göre sıralıyordu. Ad sırası
zaman sırası değil: `panely-hacim-aa-2026…` ile `panely-hacim-zz-2019…`
arasında önce uygulama adı karşılaştırılıyor. En eskiler yerine alfabede
önce gelen uygulamanın arşivleri silinirdi. Yerel ayar da sıralamayı
değiştiriyordu (tire yok sayılıyor). Budama artık uygulama başına ve
`LC_ALL=C` ile; eski hâl mutasyon olarak da duruyor ve yakalanıyor.

Hata iki kaçan mutasyonun arkasındaydı; ikisi de önce TEST zayıflığıydı
(K-080'in birinci sebebi): (1) yerel arşiv sayısı saklama sınırına
eşitti, "yereldekini silme" ile "en yeniyi tut" ayırt edilemiyordu; (2)
testteki `rm panely-hacim-web-*` deseni `web-2`'nin arşivini de siliyor,
test amaçladığı durumu kurmuyordu — arşivleyicide kapatılan önek
tuzağına kendi testimde düşmüşüm.

### Testler

- `scripts/check-offsite.sh` (CI, root ile): 34 durum. rclone ve age
  sahte, tar ve zstd gerçek. Sahiplik denetimlerine test için kaçış
  kapısı AÇILMADI; test root olarak koşuyor.
- Elle mutasyonlar 16/16 (arşivleyici 10, yükleyici 6), her mutantın
  uygulandığı ve `bash -n`'den geçtiği ölçüldü (K-096).
- `internal/bootstrap/volumebackupunit_test.go` + `mutate-units.sh`'ye
  9 mutasyon (toplam 28): tek yetki, adres ailesi yasağı, ağ, root
  sahipliği, çıktı dizini daemon'un dizininde değil, ReadWritePaths yok,
  umask, OnFailure, Persistent.

### Canlı ölçüm (26 Eyl, UTC)

Kullanıcının kararı: uygulama DURDURULMAZ, README veritabanı dökümü
ister (yukarıdaki "Tutarlılık").

Kurulumdan önce canlıdaki yükleyici önceki commit'le md5 olarak
birebir aynıydı; eskisi `/root/panely-offsite.sh.yedek-20260926T160027Z`.
Dört dosyanın md5'i depoyla aynı; `systemd-analyze verify` temiz.

```
16:00:13  özgün hâl kaydedildi: pfprobe/veri/test.txt 101:101 0644,
          24 bayt, sha256 f6e27e69…; e2etest/data boş
16:00:39  arşivleyici (gerçek birim): 2 arşiv (303 + 356 bayt), çıkış 0
          dizin 750 root:panely, dosyalar 640 root:panely
          panely OKUYOR (yalnızca age başlığı görünüyor), SİLEMİYOR
          ("Permission denied")
~16:01    yükleyici (gerçek R2): yüklendi=17 (15 veritabanı + 2 hacim)
          atlandı=9 başarısız=0; hacim arşivleri yerel boyutlarıyla
          doğrulandı — yeniden şifrelenmedi
          zamanlayıcı açıldı: arşiv 23:30, yükleyici 00:06 — sıra doğru
```

Geri yükleme tatbikatı, **R2'deki kopyadan**:

```
1. test.txt bozuldu (41 bayt, sha256 4b394086…)
2. arşiv R2'den indirildi → yerel arşivle BAYT BAYT aynı (356 bayt)
3. kullanıcı kendi bilgisayarında `age -d` ile çözdü (özel anahtar
   sunucuya hiç gelmedi); 156 bayt, zstd imzası doğru
4. boş dizine --numeric-owner ile açıldı: tür, kip, sahip, boyut
   özgünle AYNI; sha256 f6e27e69… AYNI
   KONTROL: canlıdaki bozuk dosya 4b394086… — ölçüm farkı görebiliyor
5. canlı yola geri yüklendi: volumes kökünden bütün ağaç (e2etest ve
   kök dizinin izinleri dahil) özgün kayıtla diff'siz
```

Tatbikatın açık metin kopyaları hem bilgisayardan hem sunucudan silindi.

Canlıda ölçülMEYEN: hacmi kullanan ÇALIŞAN bir konteynerle geri yükleme.
Tatbikattaki hacim yalnızca durmuş `pfprobe_r6`'ya bağlıydı; çalışan r7
hacimsiz. README bunu açıkça yazıyor. Döküm tavsiyesi de canlıda
ölçülmedi: gerçek bir veritabanı hacmi olan uygulama yok.

### Kapsam dışı — açıkça

- Anlık görüntü değil (yukarıda).
- `--one-file-system`: hacmin içine bağlanmış başka bir dosya sistemi
  arşive girmez.
- Tam arşiv, artımlı değil; maliyeti README'de hesaplı.
- Silinmiş bir uygulamanın hacim dizini duruyorsa o da arşivleniyor
  (`app delete` veriye dokunmuyor); dizini silinmiş uygulamanın eski
  arşivleri yerelde budanmıyor — o verinin son kopyası onlar.

## K-112 — Taze sunucu: v0.1 öncesi kurulum testi ve bulduğu hatalar

**Tarih:** 26–27 Eylül 2026
**Durum:** CANLI — hepsi boş bir sunucuda ölçüldü (reboot dahil); canlı
sunucu 27 Eylül'de kullanıcı onayıyla v0.1.0'a yükseltildi (aşağıda
"Canlıya kurulum")

README "kurulum bir kez doğrulandı, o günden beri yeniden ölçülmedi"
diyordu. v0.1 etiketinden önce bu cümle ya ölçümle değişecekti ya da
etiket beklemeyecekti. Boş bir Hetzner sunucusu açıldı (cx23, hel1,
Ubuntu 24.04, Docker yok) ve kurulum, yükseltme, ters vekil kesintisi
ve yeniden başlatma baştan ölçüldü. Testlerin hiçbiri aşağıdakileri
göremiyordu; hepsi gerçek bir kurulumu KOŞARAK bulundu.

### 1. Zaman aşımı "exit status 1" diyordu

İlk deneme 10 dakikalık varsayılan sınıra takıldı ve kullanıcıya
yalnızca `kurulum başarısız: exit status 1` dedi — neyin, neden bittiği
yok. `090577e`: sınır dolunca mesaj bunu söylüyor ve `-timeout`
bayrağını öneriyor; varsayılan 30 dakika.

Süre nereye gidiyor: ilk tam kurulum 22 dakika sürdü (18:22:46 →
18:44:53 UTC). Sunucu günlüğünde SSH oturumu 18:22:50'de açılıyor, ilk
`systemctl` 18:44:46'da; arada kurulumdan tek satır yok. systemd
adımından önceki adımlar saniyeler sürüyor (sonraki yükseltmeler TOPLAM
50 sn), yani süre 75,4 MiB'lik paketin yüklenmesinde. Aynı paket
17:58'de 47 saniyede yüklenmişti: darboğaz ev bağlantısının değişken
yükleme hızı. Bu bir çıkarım — yükleme hızı ayrıca ölçülmedi.

`cde0463` kendi hatamı düzeltti: bir yorumda "~14 dk ölçüldü" yazmıştım,
oysa o sayı kısmi bir yüklemeden yapılmış bir TAHMİNDİ. Aynı commit
tar'ın saat uyarısını (`time stamp … in the future`) `-m` ile kapattı.

### 2. Docker yokken "Docker'a erişemiyor" kontrolü GEÇİYORDU

install.sh Docker'ın varlığına bakmıyordu. Kurulum sonrası
"panely kullanıcısı Docker'a erişemiyor ✓" kontrolü Docker HİÇ YOKKEN
de geçiyordu — erişilecek bir şey yoktu. K-051'in sınıfı: cevapsızlığı
"güvenli" okumak.

`090577e`: ön koşul olarak `command -v docker` ve `docker version`;
negatif kontrolden önce pozitif kontrol (root `docker ps` çalışmalı,
yoksa ölçüm geçersiz). Kontrol grubu: Docker'sız sunucuda kurulum
"Docker Engine bulunamadı — önce kurun (Ubuntu: apt-get install -y
docker.io)" diyerek durdu. Sonra docker.io 29.1.3 kuruldu.

### 3. Yeniden kurulum ESKİ ikiliyi çalışır bırakıyordu

`systemctl enable --now` çalışan bir birimi yeniden başlatmıyor. İkinci
kurulumdan sonra panelyd ve panely-exec'in `/proc/<pid>/exe`'si
"(deleted)" gösteriyordu: yeni dosyalar diskteydi, bellekte eski kod
koşuyordu. Yani bir yükseltme yeni kodu HİÇ çalıştırmıyordu ve kurulum
"tamamlandı" diyordu.

`1e23bec`: kontrol düzlemi her kurulumda yeniden başlatılıyor (önce
executor, sonra panelyd); "çalışan ikili kurulan ikili mi" kontrolü
ters vekilden panelyd ve executor'a genişletildi (md5, `/proc/pid/exe`).

Kendi taslağımda bir `set -e` tuzağı vardı: parmak izi işlevi ilk
kurulumda henüz olmayan dosyaları `cat` ediyordu; `x="$(…)"` içindeki
başarısız boru hattı betiği sessizce durdururdu. Yeni
`scripts/check-install-sh.sh` (CI) yardımcıları `set -euo pipefail`
altında koşturuyor ve bunu yakaladı; mutasyonla ölçüldü.

### 4. Ters vekil yeniden başlayınca siteler KAPALI kalıyordu

İkinci kurulumun probu 2505 × 200 ve 9 × 000 verdi. Önce bunu "4,5
saniyelik kesinti" diye yazdım — YANLIŞTI. Kurulum Caddy'yi koşulsuz
yeniden başlatmıştı; Caddy `--resume` olmadan rotasız açılıyor (K-055,
bilinçli) ve site panelyd yeniden başlayana kadar kapalı kaldı. Kesintiyi
bitiren, üçüncü kurulumun panelyd'yi yeniden başlatmasıydı; 4,5 saniye
belirsiz süreli bir kesintinin görebildiğim başıydı.

Kontrol grubu: yalnızca `systemctl restart panely-caddy` → site 40
saniyenin 40'ında kapalı, panelyd tek satır yazmadı. Kök sebep K-055'in
doğurduğu yükümlülük: "panelyd açılışta VE ters vekil yeniden
başladığında uzlaştırır." İlk yarı yapılmıştı, ikinci yarı HİÇ.
Canlıda da aynı: bir Caddy çökmesi, systemd onu geri getirse bile, bütün
siteleri kapalı bırakırdı — ve K-110'un bildirimi "yeniden başlatıldı"
diyerek rahatlatırdı.

`f3912bd`: panelyd içinde vekil izleyicisi. 10 saniyede bir canlı
yapılandırmayı okuyor; beklenen bir alan adı canlıda HİÇ yoksa
(`proxydrv.MissingHosts`, bilerek tek yönlü) uzlaştırıyor. Üst üste üç
başarısız denetim kritik alarm. Onarım ve uzlaştırma aynı kilidi
tutuyor: aksi hâlde bir dağıtımla yarışan onarım eski yapılandırmayı
yükleyebilirdi (test bunu kilitsiz hâlde yakalıyor).

Reddedilenler: `--resume` (K-055'i tersine çevirir, gerçeğin kaynağı
SQLite olmaktan çıkar); birimler arası `PartOf` (Caddy'nin bir çökme
döngüsü panelyd'yi de döndürürdü).

`1e23bec` ayrıca ters vekili yalnızca ikili, yapılandırma ya da birim
dosyası DEĞİŞİNCE yeniden başlatıyor — ama bkz. 6.

### 5. Güvenlik incelemesi: onarım iki şeyi bozuyordu

Otomatik güvenlik incelemesi `f3912bd`'de iki haklı bulgu çıkardı:

- Onarım yüklemesi yalnızca beklenen rotaları gönderiyordu. O an
  sağlıksız olduğu için uzlaştırmanın ATLADIĞI bir uygulamanın canlı
  rotası siliniyordu; uzlaştırma o rotayı bilerek bırakıyor, onarım
  bırakmıyordu.
- İzleyici bir onarımdan sonra alarmı koşulsuz kapatıyordu; açılıştaki
  "rotalanamayan uygulama var" alarmını gizleyebiliyordu.

`6e46d15`: `Repair` artık `RepairResult{Missing, Skipped}` döndürüyor.
Atlanan uygulamanın canlı upstream'leri yüklemeye taşınıyor; canlıya
başkası da yazabileceği için (K-054) her adres `NewUpstream`'den yeniden
geçiyor (`proxydrv.LiveUpstreams`). İzleyici yalnızca atlanan yoksa
kapatıyor. Mutasyon 11/11; M10 ilk turda `netip` importu kullanılmaz
kaldığı için DERLENMEDİ (ölçüm geçersiz, K-096), import korunarak
yeniden koşuldu ve iki testle yakalandı.

Canlıda ölçülMEYEN: "atlanan uygulamanın rotası korunuyor" yolu. Caddy
yeniden başlayınca canlıda hiç rota kalmıyor, taşınacak bir şey yok; bu
yol yalnızca KISMİ bir rota kaybında çalışıyor ve onu sunucuda üretmenin
temiz bir yolu yok. Birim testleriyle korunuyor.

### 6. Ters vekil HER yükseltmede yeniden başlıyordu

`6e46d15` yükseltmesinin çıktısında "ters vekil değişmedi" satırı yoktu,
oysa Caddy'nin kodu değişmemişti. Sunucudaki md5'ler dört yükseltmede
dört ayrı değerdi (492d5bfd17dc → 66b676f99a40 → 331253957e3a →
80bbadba0284). Sebep: Go ikiliye deponun commit'ini gömüyor
(`vcs.revision`); `build/caddy` bu depoda durduğu için her commit farklı
bir ikili üretiyordu. "Yalnızca değişince yeniden başlat" kuralı
yükseltmelerde HİÇ işlemiyordu; her yükseltme trafiği ~1 sn kesiyordu
(probta 2 hata).

"Aynı ikiliyle yeniden kur" ölçümü bunu GÖREMEZDİ: aynı dosyalar tanım
gereği aynı md5. Yalnızca iki farklı commit'ten derleyip karşılaştırmak
gösterdi:

```
                   bayraksız       -buildvcs=false   + -buildid=
f3912bd            331253957e3a    eede5585b145
6e46d15            80bbadba0284    eede5585b145      79cb60d9382a
CRLF'li kopya      —               farklı            79cb60d9382a
```

İkinci sınıf: Go'nun build ID'si kaynak BAYTLARININ özeti. CRLF'li bir
Windows çalışma kopyasından derlenen aynı kod farklı ikili veriyordu
(`main.go`'da yalnızca satır sonları farklı). Yalnızca yorum değişikliği
de aynı sınıf. Boş build ID ile ikisi aynı.

`4a4fccb`: `scripts/build-caddy.sh` — `build-release.sh` ve CI aynı
komutu kullanıyor. CI ikilide `vcs.revision` ya da build ID görürse
düşüyor; derleme bilgisi okunamazsa "ölçüm geçersiz" (pozitif kontrol).
CI adımının METNİ ci.yml'den çıkarılıp yerelde koşuldu: gerçek betik
geçti; bayraklardan birini silen iki mutant, dosya yok ve başka bir Go
ikilisi durumlarının dördü de düştü.

Yan bulgu: benim çalışma kopyamda dört dosya CRLF'ydi (`.gitattributes`
"çalışma kopyasında da LF" diyor; kopya o dosyadan eski). `git status`
bunu göstermiyor. LF'ye çekildi.

### 7. Reboot'tan sonra "TRAFİK AKMIYOR" alarmı HİÇ kapanmıyordu

Reboot testinin görünen sonucu temizdi: dört birim geri geldi, sıfır
yeniden başlatma döngüsü, çalışan ikililer kurulanlarla aynı, site 200,
`panely status` çıkış 0. Ama `panely alarms` kritik bir alarm
gösteriyordu:

```
22:29:46  konteyner hazır değil (restart politikası "no": onu Docker
          değil gözetmen başlatıyor) → açılış uzlaştırması "web"i atladı →
          proxy_unreconciled KRİTİK "açılışta ters vekil
          uzlaştırılamadı, TRAFİK AKMIYOR"
22:29:57  gözetmen iyileştirdi, rota yüklendi, site 200
22:49:48  KONTROL: alarm hâlâ AÇIK (20 dk 6 sn), site bu sürede 200
```

Alarmı yalnızca iki taraf kapatabiliyordu: bir sonraki açılış ve vekil
izleyicisi. İzleyici de yalnızca alarmı KENDİ açtıysa ya da kendisi
ONARDIYSA kapatıyordu (güvenlik incelemesinden sonraki hâli, 5.
bulgu). Gözetmen rotayı yükleyince izleyicinin onaracak bir şeyi
kalmıyordu ve alarm bir sonraki panelyd yeniden başlatmasına kadar açık
kalıyordu. Telegram teslimatı açıkken (K-108) her reboot "trafik
akmıyor" gönderir, "düzeldi" hiç göndermezdi. Açılış alarmı K-092'den
beri var; hata izleyiciden önce de vardı.

İlk aklıma gelen kural ("eksik rota yok, atlanan uygulama yok →
kapat") YANLIŞTI: açılış alarmı canlıda panelyd'nin GÖNDERMEDİĞİ bir
rota yüzünden de açılıyor (Load'un geri okuması, K-054). O hâlde hiçbir
şey eksik değil ve hiçbir uygulama atlanmıyor; o kural, güvenlikle
ilgili bir alarmı on saniye içinde sessizce kapatırdı.

`ce53413`: kapatma koşulu "atlanan yok VE canlı İKİ YÖNLÜ birebir".
`proxydrv.Matches` Load'un geri okumasıyla aynı kontrol;
`RepairResult.Exact` eksik yokken ondan, yükleme yapıldıysa Load'un
kendi doğrulamasından geliyor. Alarmı kimin açtığı artık önemli değil;
`Clear` etkin alarm yoksa sessiz.

Önce kırmızı: yeni reboot testi eski kodda "kapanan: []" ile düştü;
"canlı farklıyken kapatma" testi de eski kodda düştü — izleyici KENDİ
alarmını canlı birebir değilken de kapatıyordu. Mutasyon 16/16, her
mutantın derlendiği ölçüldü; "saf kural" (yalnız atlanan) ve "eski
kural" (yalnız onarınca) mutant olarak duruyor ve yakalanıyor. İlk
turlar elle koşulan bir betikteydi — koruma sayılmaz; 16 mutasyon
`scripts/mutate-proxywatch.sh`'a taşındı ve CI'da koşuyor (derleme
kapısı ve "replace uygulanmalı" kontrolüyle, K-096).

`ce53413` ile yeniden ölçüldü (reboot, UTC):

```
23:11:05  çekirdek açılışı (journal'ın ilk satırı)
23:11:14  docker ve panelyd başladı; konteyner hazır değil →
          alarm AÇILDI (kritik)
23:11:20  gözetmen konteyneri başlattı
23:11:23  iyileştirme uygulandı, rota yüklendi; ilk 200 (23:11:23,9)
23:11:24  izleyici: atlanan yok, canlı birebir → alarm KAPANDI
          açılış probu (sunucunun içinden, 0,5 sn'de bir): ilk 200'den
          SONRA 0 hata
```

Her reboot'ta gerçek bir kesinti var: çekirdek açılışından ilk 200'e
~19 sn, panelyd açıldıktan ~10 sn sonra. Telegram açıkken her reboot
bir kritik alarm ve ~10 sn sonra "düzeldi" gönderir; ikisi de doğru.

Bu ölçümün ilk hâli GEÇERSİZDİ. Yükleme bağlantı kopmasıyla düştü
(`exit status 255`), betik bunu fark etmedi ve reboot'u ESKİ kodla
yaptı. Alarm okuması da `panely alarms` hata verdiğinde "yok" diyordu
(K-051 sınıfı). İkinci hâl:
- kurulan ikiliyi md5 ile doğruluyor,
- asıl kanıt olarak sunucu journal'ını kullanıyor (`durum=acildi` /
  `kapandi`),
- kesintiyi sunucunun İÇİNDEN ölçüyor (geçici birim, ölçümden sonra
  kaldırıldı).

`panely alarms` açık alarm varken bilerek 1 döndüğü için CLI okuması
tek başına kanıt değil. Geçersiz koşu kendiliğinden bir kontrol grubu
verdi: eski kodla yapılan ikinci reboot'ta da alarm kapanmadı (31 dk).

### Ölçümler (test sunucusu, UTC)

```
cde0463  taze kurulum: 15/15 kontrol ✓, `panely status` çıkış 0,
         `audit verify` iki zincir GEÇERLİ; web uygulaması
         (crccheck/docker-hello-world) r1 18 sn'de canlı:
         https 200 "Hello World", http 308, tanımsız alan adı 000
f3912bd  yükseltme probu 94 ✓ / 2 ✗ (~1 sn)
         yalnızca caddy restart → 4 sn kapalı, sonra döndü
         caddy SIGKILL → 8 sn kapalı, sonra döndü
         KONTROL (izleyicisiz): 40 / 40 sn kapalı
6e46d15  yükseltme probu 2 ✗ (~1 sn) — sebebi 6. bulgu
         caddy restart → 3 sn; SIGKILL → 7 sn (NRestarts=1)
         izleyici: "ters vekil rotalarını kaybetmişti — yeniden
         yüklendi eksik=[hello.localhost]"
         aynı ikiliyle yeniden kurulum: "ters vekil değişmedi", caddy
         PID aynı, prob 120 / 120 ✓; panelyd ve executor yeni PID
4a4fccb  caddy ikilisi 80bbadba0284 → 79cb60d9382a (DEĞİŞTİ, beklenen):
         bir kez yeniden başladı, prob 1971 ✓ / 2 ✗ (~1 sn)
         taze klonun caddy'si = çalışma kopyamınki = 79cb60d9382a
b0730fa  yalnız belge: caddy md5 AYNI, "ters vekil değişmedi", caddy
         PID aynı, NRestarts 0, prob 1151 / 1151 ✓; panelyd yeni ikili
         reboot: 4 birim geri, 0 döngü, ikililer doğru, site 200,
         status 0 — ama alarm açık kaldı (7. bulgu)
ce53413  caddy md5 AYNI (üçüncü commit): "değişmedi", PID aynı, prob
         789 / 789 ✓; kurulan panelyd md5 ile doğrulandı
         reboot: alarm 10 sn açık kaldı ve kapandı; ilk 200 çekirdek
         açılışından ~19 sn sonra, sonrasında 0 hata
```

Test sunucusu ölçümlerden sonra silindi; faturalanan bir şey kalmadığı
`hcloud server list` ve `hcloud primary-ip list` ile doğrulandı.

Kesinti üst sınırı: izleyici aralığı (10 sn) + Caddy'nin yeniden
başlama süresi (`RestartSec=5s`, yalnızca çökmede). Ölçülenler bunun
içinde.

### Canlıya kurulum (27 Eylül, UTC, kullanıcı onayıyla)

Önce: canlıda `e093541`'den kalma ikililer çalışıyordu. O sürümle
v0.1.0 arasında veritabanı göçü yok. Kurulumun üzerine yazdığı sekiz
yapılandırma dosyası, SSH drop-in'i ve panely-client anahtarı v0.1.0
ile BİREBİR aynıydı; karşılaştırmanın farkı görebildiği bir kontrol
grubuyla ölçüldü. Yani değişen yalnızca ikililerdi. Elle eklenen
`--allow-repo` drop-in'ine ve yedek, bildirim, hacim yedeği
birimlerine kurulum dokunmuyor.

```
09:14:21  ikililer yedeklendi: /root/panely-lib.yedek-20260927T091421Z
          (md5'ler çalışanlarla aynı)
09:14:29  bootstrap — yükleme İKİ KEZ koptu (28 sn ve 12 dk sonra),
          üçüncü deneme 09:27:39'da bitti
          prob (sunucunun içinden, 3 site × 0,5 sn, 1368 tur):
          üç sitede de 3 hata, 09:27:36,5 → 37,6 (~1,1 sn) — beklenen
          tek caddy yeniden başlatması (canlıdaki caddy commit gömülü
          derlenmişti, 6. bulgu)
09:27:37  "ters vekil uzlaştırıldı" rotalanan=[pfprobe portfolio web]
sonra     üç ikili yeni (md5 = derlenen = kurulan = çalışan),
          NRestarts=0; offsite/notify/hacim yedeği zamanlayıcıları
          active+enabled; `panely status` 0; etkin alarm yok
```

Canlıda ölçülMEYEN: reboot (7. bulgu) ve Caddy çökmesi (4. bulgu).
İkisi de taze sunucuda aynı ikililerle ölçüldü; canlıyı bunun için
yeniden başlatmak ya da Caddy'yi öldürmek kullanıcının kararı.
→ 30 Eylül'de kullanıcı onayıyla canlıda ölçüldü, bkz. K-118.

Kurulum sonrası `systemctl --failed` 23 geçici `run-u*.service`
gösteriyor. Hepsi 26 Eylül 10:32 UTC'den, K-110 ölçümümün artığı
(DynamicUser dbus'a bağlanamıyor). Kurulumla ilgisi yok. Kullanıcı
onayıyla `reset-failed` ile temizlendi; önce 23'ünün de bu artık
olduğu doğrulandı.
`cloud-init-hotplugd` 16 Eylül'den beri başarısız, o da ilgisiz.

### Açık kalanlar

- `ExecReload` bozuk: `systemctl reload panely-caddy` →
  `dial fd: unknown network fd` (admin adresi socket activation'ın
  `fd/3`'ü; Caddy CLI onu çeviremiyor). Zararsız: ne kurulum ne panelyd
  reload kullanıyor.
  **28 Eylül, koddan okundu: "düzeltilmemeli", KALDIRILMALI.**
  - Reload `/etc/panely/caddy.json`'ı yüklüyor. Bu taban yapılandırmada
    hiç HTTP sunucusu ve rota yok (`deploy/caddy/config.json`: 0 sunucu,
    0 rota).
  - Yani `--address` eklenip "çalıştırılan" bir ExecReload, `systemctl
    reload panely-caddy` ile BÜTÜN siteleri kapatırdı; izleyici ~10 sn
    içinde geri getirirdi. Rotaların tek kaynağı panelyd (K-055).
  - Bugünkü bozuk hâl kazara koruyucu.
  - Doğru çözüm satırı silmek; `systemctl` o zaman "reload
    uygulanamaz" der. Ama bu birim dosyasını değiştirir: ters vekilin
    parmak izi değişir ve bir sonraki yükseltme caddy'yi BİR KEZ
    yeniden başlatır (~1 sn, 6. bulgu).
  - Sunucusuz ölçülemediği için sunucuya dokunan bir sonraki işe
    bırakıldı.
  - ✅ **30 Eylül, kullanıcı kararıyla kaldırıldı.** Satır silindi,
    yerine gerekçe yorumu kondu. `TestReverseProxyHasNoReload` önce
    kırmızıydı (eski dosyada satırı buldu); pozitif kontrolü var
    (`ExecStart` okunamıyorsa "yok" bir şey kanıtlamaz).
    `mutate-units.sh`'e "ExecReload geri eklendi" mutantı eklendi ve
    yakalandı.
  - Düzeltilen iddia: taslak yorum hatayı "canlıda ölçüldü" diye
    yazıyordu. Oturum kaydına bakıldı: ölçüm taze test sunucusundaydı.
  - ÖLÇÜLMEDİ: gerçek sunucuda `systemctl reload panely-caddy` şimdi
    ne diyor, yükseltme caddy'yi gerçekten bir kez yeniden başlatıyor
    mu. İkisi de bir sonraki canlı yükseltmeyle ölçülecek.
    → 30 Eylül'de canlıda ölçüldü (K-118): reload "not applicable" ile
    reddediliyor, caddy'ye dokunmuyor; yükseltme ~1,5 sn kesinti verdi.
- ✅ 28 Eylül'de kapandı — UX: `app show`'daki DURUM derlemenin durumunu
  gösteriyordu, hangi sürümün CANLI olduğunu işaretlemiyordu.
  `GetAppResponse.active_release_id` eklendi (`internal/pb` bütçe
  dışında: 0 satır, 2498/2500 aynı). CLI'da sütun adı "DERLEME" oldu,
  yanına "TRAFİK" geldi. Ayrıca bir "Canlı" satırı var; geri almadan
  sonra kesilmiş listenin DIŞINDA kalan canlı sürümü de söylüyor.
  - Önce kırmızı: sunucu testi eski kodda boş alanla düştü, üç CLI
    testi de düştü.
  - `scripts/mutate-appshow.sh` 7/7 (CI'da). En pahalısı "ilk satır
    canlı işaretleniyor": yanlış satırı canlı göstermek, işaretin hiç
    olmamasından kötü.
  - Uçtan uca CI: gerçek panelyd'de `app create` + `app show`. Canlı
    sürüm "yok" diyor, JSON'da da alan var. Dağıtımlı durum CI'da
    ölçülmedi, çünkü Docker orada yok.
  - **İlk hâli yanlıştı (aynı gün, `93f139b`):** alan düz `string`'di.
    - Alan eklemek protokol sürümünü artırmıyor, yani yeni CLI eski
      (v0.1.0) sunucuyla konuşabiliyor. Eski sunucu alanı göndermiyor ve
      CLI bunu "boş" okuyup her canlı uygulama için "yok — trafik
      yönlendirilmiyor" diyordu: trafik akarken akmıyor demek.
    - Danışman incelemesi yakaladı. CI göremezdi, çünkü orada CLI ile
      sunucu aynı commit'ten.
    - Düzeltme: alan `optional`. Yokluğu "bilinmiyor — sunucu bu bilgiyi
      göndermiyor" olarak basılıyor ve TRAFİK hücresi `?`. Yeni sunucu
      alanı dağıtım yokken de BOŞ olarak gönderiyor.
    - Önce kırmızı: eski sunucu testi eski kodda "yok" ve "-" ile düştü.
      `mutate-appshow.sh` artık 9/9.
    - Canlıya karşı ölçülMEDİ (o gün canlıya dokunulmadı). Protobuf'un
      kuralıyla eski sunucu alan 3'ü telde hiç göndermez; CLI'da alan
      `nil` olur, birim testi tam bu durumu sınıyor.
- Ölçülmeyenler: ARM'de taze kurulum (arm64 CI'da gerçek donanımda
  test ediliyor, bootstrap edilmedi); gerçek alan adıyla Let's Encrypt
  (taze sunucu `.localhost` kullandı; canlıda ölçülü, K-058).
- ✅ 28 Eylül'de ölçüldü, artık açık değil: yerel `buf` 1.50.0 ile CI'ın
  sabitlediği 1.47.2 AYNI kodu üretiyor. Taze klon derlemeleri yerel
  buf'la yapılmıştı. Eklentiler iki tarafta da aynı sürümde
  (protoc-gen-go 1.36.4, protoc-gen-go-grpc 1.5.1). Aynı commit'ten iki
  ağaca üretildi: `internal/pb`'de 5 dosya, 0 satır fark. KONTROL:
  `exec.proto`'da tek bir yorum değiştirildi, 9 satır fark çıktı;
  karşılaştırma farkı görebiliyor.

## K-113 — İkinci sunucu (GCP): kurulumun önündeki engeller ve ölçüm planı

**Tarih:** 28 Eylül 2026
**Durum:** TASLAK — kod YOK, hiçbiri sunucuda ölçülmedi; üç karar
kullanıcıda (aşağıda "Kararlar")

Kullanıcı Hetzner'daki sunucuya ek olarak bir GCP sanal makinesini de
Panely ile yönetmek istiyor. Bunun için Faz 6 (çok düğüm) GEREKMİYOR:
- iki bağımsız Panely kurulumu tek istemciden yönetilir,
- CLI her komutta hedef alıyor,
- masaüstü uygulaması sunucu profillerini saklıyor.

Engeller kurulum tarafında.

### Ölçülen (salt okuma, `gcloud`, 28 Eylül)

Hesapta hiçbir şey değiştirilmedi: API açılmadı, anahtar eklenmedi,
güvenlik duvarına dokunulmadı.

```
makine       e2-micro (2 paylaşımlı vCPU, 1 GB RAM), x86_64
disk         10 GB
işletim      Debian 13 (trixie) — Panely yalnızca Ubuntu 24.04'te ölçüldü
güvenlik     gelen: yalnızca 22, 3389, icmp — 80/443 KAPALI
duvarı
SSH          metadata'da yalnızca tarayıcı SSH'sinin GEÇİCİ anahtarları,
anahtarları  süreleri dolmuş; iş istasyonunun anahtarı YOK
```

### Engeller

**1. Kurulum root ister.** `panely bootstrap root@…`; `install.sh` ilk
satırda `id -u` = 0 şartını koyuyor. GCP'de root'a doğrudan SSH anahtarı
yok. İki yol var:

- (a) Kullanıcı konsoldan BİR KEZ root'a açık anahtarını koyar. Bu
  Panely'nin bugünkü modeli; Hetzner'da böyle. Kod değişmez.
- (b) Sudo kipi: `panely bootstrap -sudo kullanıcı@sunucu`, uzak komut
  `sudo -n …` ile çalışır. Root'a SSH hiç açılmaz; bu daha iyi. Karşılığında
  sudo yetkili bir kullanıcı hesabı kalır.

Sudo kipinin riskleri (kod yazılırsa her biri test ve mutantla
korunmalı):
- **SSH argüman enjeksiyonu sınıfı.** Kabuksuz exec bu sınıfı
  kapatmıyor. Hedefin `-` ile başlayamaması bugün `ParseTarget`'ta.
  `sudo` satırı SABİT olmalı; içine kullanıcı girdisi girmemeli.
- **`sudo -n`, `NOPASSWD` yoksa parola istemeden düşmeli** ve bunu açıkça
  söylemeli. Parola ALINMAZ; sırrı görmeme ilkesi korunur.
- **Sudo ortamı temizler.** Koddan okundu: bugünkü uzak komut hazırlama
  dizinini ortam değişkeniyle değil ARGÜMANLA taşıyor
  (`bash "$d/install.sh" "$d"`, `bootstrap.go`). Uzak betiğin tamamı
  `sudo -n` altında koşarsa bu yol bozulmaz; `sudo -E` GEREKMEZ ve
  kullanılmamalı. Sunucuda ölçülmedi.

Hangi yol seçilecek, kullanıcının kararı: güvenlik modelini değiştiriyor.

**2. 80/443 kapalı.** Bulut güvenlik duvarı kuralı gerekiyor; bu
kullanıcının hesabında bir değişiklik. `install.sh` bunu sunucunun
içinden göremez. Kurulumun sonunda "tamamlandı" demesi siteye
dışarıdan ulaşılabildiğini kanıtlamaz. Dışarıdan bir yoklama istemcide
yapılabilir, ama "ulaşılamıyor" üç sebepten gelebilir: güvenlik duvarı,
DNS ya da henüz dağıtılmamış bir uygulama. Kurulum aşamasında bunları
ayırt eden bir ölçüm yok.

**3. Debian 13 hiç ölçülmedi.** Okumayla bilinenler (hiçbiri ölçülmedi):
- **Docker:** Debian'da `docker.io` paketi var. Kurulum mesajı "Ubuntu"
  diyor ama ön koşul kontrolü dağıtımdan bağımsız.
- **systemd 257** (Ubuntu 24.04'te 255). K-110'un ölçtüğü RestartMode ve
  journal davranışları 255'te ölçüldü.
- **sshd:** betik `ssh` ve `sshd` servis adlarının ikisini de deniyor.
  `sshd_config.d` ya da `Include` satırı yoksa açık bir hatayla duruyor.
- **GCP konuk ajanı** `authorized_keys`'i metadata'dan yönetiyor. Asıl
  soru panely-client'ın zorlanmış komut satırına dokunup dokunmadığı.
  Ajan yalnızca metadata'daki kullanıcılara yazıyor olmalı; ölçülmeli.
  Yanlışsa istemcinin forced-command sınırı sessizce kaybolur.

**4. Kaynak.** Panely'nin kendi daemonları canlıda ~30 MB (panelyd 13,
executor 7, caddy 10). Docker, konteynerler ve özellikle imaj derlemesi
1 GB RAM ile 10 GB diskte ÖLÇÜLMEDİ. Canlıda disk 8,5 GB, bunun 4 GB'ı
swap. Kırılmanın en olası yeri derleme.

### Ölçüm planı (kullanıcı onayından sonra)

- **Yer:** GCP makinesinin kendisi ya da önce Hetzner'da Debian 13 bir
  test sunucusu (saatlik ücretli, K-112 gibi).
- **Adımlar:** Docker kur → (root anahtarı ya da sudo kipi) → bootstrap
  → 15/15 kontrol, `status`, `audit verify` → basit bir uygulama dağıt
  (derleme süresi ve bellek zirvesi) → reboot (K-112 yöntemi, sunucu
  içi prob) → metadata'ya anahtar ekleyip konuk ajanın panely-client'a
  dokunup dokunmadığını izle.
- **Kabul:** K-112'nin ölçütleri, artı 1 GB'de derlemenin bellek
  yetersizliğinden (OOM) ölmemesi.

README ve CHANGELOG ölçülene kadar "GCP" ya da "Debian destekleniyor"
DEMEZ.

### Kararlar (kullanıcıda)

1. Root'a bir kez anahtar mı, sudo kipi mi?
2. Güvenlik duvarında 80/443 açılsın mı?
3. Debian 13 ölçümü nerede: GCP makinesinin kendisinde mi, önce ücretli
   bir test sunucusunda mı?

## K-114 — İki test boşluğu: admin istemcisi ve alarm satırı sözleşmesi

**Tarih:** 28 Eylül 2026
**Durum:** KAPANDI — testler ve mutasyonlar CI'da

Kapsam ölçüldü (`go test -cover`). Güvenlik sınırı taşıyan iki yer test
edilmiyordu. İkisi de gerçek sunucuda doğrulanmıştı ama bir sonraki
değişiklikte kırılsalar hiçbir test düşmezdi.

### 1. Ters vekil admin istemcisi (%0 → testli)

`Load`/`Current`/`do` yalnızca canlıda sınanmıştı (K-054). Unix soketi
üzerinde sahte bir admin sunucusuyla şunlar sınanıyor:
- `Load` önce `POST /load` yapıyor, sonra GERİ OKUYOR; Host `localhost`.
- Canlıda gönderilmeyen bir rota ya da farklı bir upstream reddediliyor.
- Caddy'nin hata mesajı ayıklanıyor (ham JSON değil).
- Boş ve `null` yanıt boş yapılandırma sayılıyor.

"Farklı upstream" testi ilk hâlinde YANLIŞ sebeple geçiyordu: bağlantı
hatası da "hata" sayılıyordu. Artık hatanın kendisi doğrulanıyor.

Windows'ta unix soketine `Listen` başarılı ama `Dial` "An invalid
argument was supplied" veriyor. Kısa ad, uzun ad ve `os.TempDir` ile üç
ayrı yolda ölçüldü. İlk tahminim yol uzunluğuydu ve YANLIŞTI; teste o
gerekçeyle yazdığım yorum düzeltildi. Admin istemcisi yalnızca Linux'ta
koşuyor. Testler Windows'ta atlanıyor; Linux'ta atlanmaları yasak
(`Fatal`).

`scripts/mutate-proxyadmin.sh`: 6/6, CI'ın Linux işinde. Yerelde her
mutantın uygulandığı ve DERLENDİĞİ ölçüldü. Mutantlar Linux'ta
yakalandığına göre testler orada gerçekten koşuyor.

### 2. Alarm satırı ↔ Telegram göndericisi

`panely-notify.sh`, panelyd'nin `msg=ALARM` satırlarını ayrıştırıyor
(K-108). Biçim iki yerde yazılı ve aralarında bağ yoktu:
- Go tarafında `alarm.LogSink`, hiç test edilmiyordu (%0).
- `check-notify-format.sh`'taki örnekler canlıdan elle kopyalanmıştı.

`LogSink`'in biçimi değişse betiğin testleri yine geçer ve teslimat
SESSİZCE dururdu.

`internal/alarm/logsink_test.go` ikisini bağlıyor. `LogSink`'in satırı,
panelyd'nin işleyicisinin aynısıyla üretiliyor (`TextHandler`, Info) ve
betikteki örneklerde BAYT BAYT bulunmalı. İlk ölçüm: 6 durumun altısı da
aynıydı; sözleşme bugün sağlam, artık korunuyor. Seviye de sınanıyor:
yalnızca kritik açılış ve tırmanma ERROR, kapanış hiçbir zaman ERROR
değil.

`scripts/mutate-notifycontract.sh` 5/5. Son mutant kontrol grubu:
betikteki örnek elle değiştirilince Go testi düşüyor. Yani bağ iki
yönlü. "Alan sırası" mutantı bilerek katı: betik alanları adla okuyor,
sıra değişse teslimat bozulmaz. Mutant teslimatı değil, örneklerin
"canlıdan birebir" kalmasını ölçüyor.

### 3. Açılış alarmı ↔ vekil izleyicisi: aynı kimlik

K-112'nin reboot düzeltmesi (7. bulgu) tek bir varsayıma dayanıyor:
açılışın açtığı "trafik akmıyor" alarmını vekil izleyicisi
kapatabiliyor, çünkü ikisi AYNI kimliği kullanıyor. `recordProxyAlarm`
%0 kapsamdaydı. İzleyicinin kendi testleri sahte bir yöneticiyle
yalnızca "Clear çağrıldı mı" diye bakıyor, kimliğin açılışınkiyle aynı
olup olmadığını göremiyordu.

`cmd/panelyd/startupalarm_test.go`: gerçek `alarm.Manager` ve gerçek
depoyla şu zincir sınanıyor: açılış alarmı açıldı → izleyici birebir ve
atlanansız gördü → alarm KAPANDI, bildirim sırası açıldı → kapandı.
Temiz bir açılışın önceki alarmı kapattığı da sınanıyor.

`mutate-alarm.sh`'a iki mutant eklendi, ikisi de yakalanıyor.
KONTROL: yeni test dosyası kenara alınınca "açılış alarmı kimliği
ayrıştı" mutantı bütün mevcut testlerden YEŞİL geçti. Boşluk
gerçekti: reboot düzeltmesi bir kimlik değişikliğiyle sessizce geri
kırılabilirdi.

### 4. Zamanlı yedek alarmı: kimlik iki yerde elle yazılmıştı

`takeBackup` %0 kapsamdaydı ve "yedek alınamıyor" alarmının kimliğini
açarken ve kapatırken İKİ AYRI yerde elle kuruyordu
(`alarm.KindBackupFailed + ":panely.db"`). Biri değişse alarm hiç
kapanmazdı.
- Test: gerçek depo. Bellek veritabanının yedeği alınamıyor; bu gerçek
  bir `Snapshot` hatası. Başarısız yedek kritik alarm açıyor, başarılı
  yedek aynı alarmı kapatıyor, sıra açıldı → kapandı. KONTROL: yalnızca
  kapatma kimliği değiştirilince test düştü.
- Yapısal düzeltme: tek sabit `backupAlarmID`. Disk ve vekil
  alarmlarındaki desen bu. Ayrışma artık derleme düzeyinde imkânsız; o
  yüzden onun mutantı yok.
- `mutate-alarm.sh`: "başarılı yedek alarmı kapatmıyor" ve "başarısız
  yedek alarm açmıyor" — ikisi de yakalanıyor.

### 5. Kurulumun ssh çağrısı

`sshArgs` ve mimari eşlemesi %0 kapsamdaydı. İkisi de güvenlik ya da
doğruluk taşıyor:
- `BatchMode=yes`: kurulum hiçbir zaman parola SORMAZ. "Parola veya özel
  anahtar istenmez" iddiası buna dayanıyor.
- Sıra: hedef bütün seçeneklerden sonra, uzak komuttan hemen önce.
- Mimari: tanınmayan her şey HATA. Yanlış mimariye binary göndermek
  "exec format error" ile, sebebi gözden kaçan bir kurulumdur.

Eşleme saf bir fonksiyona ayrıldı (`archFromUname`, davranış aynı).
`sshargs_test.go` dört test içeriyor.

`scripts/mutate-bootstrapssh.sh` 7/7. İçinde `-` ile başlayan hedefin
reddi de var: `TestRejectsOptionLikeHost` o kontrolü koruyordu ama hiçbir
mutasyon bunu ölçmemişti.

### 6. İstemci: protokol uyumu ve argüman enjeksiyonu

`CheckProtocol` her CLI bağlantısında çağrılıyor ama %0 kapsamdaydı.
Uçtan uca test yalnızca "sürümler aynı" yolunu çalıştırıyordu.
Uyumsuz sözleşmeyle konuşmak sessizce yanlış davranmak demek.

⚠ Ama bu kontrol EKLENEN alanları kapsamıyor. Alan eklemek protokol
sürümünü artırmıyor (`internal/version`: "alan eklemek uyumludur"). Yeni
bir CLI eski bir sunucuyla konuşabilir; eski sunucu yeni alanı göndermez
ve proto3'te düz bir alanda bu "boş" ile aynıdır. Bugünkü
`active_release_id` tam olarak buna düştü (aşağıda, K-112'nin `app show`
maddesi). Danışman incelemesi yakaladı; CI göremezdi, çünkü orada CLI
ile sunucu hep aynı commit'ten. Kural: EKLENEN ve yokluğu anlam taşıyan
bir alan `optional` olmalı.

`protocol_test.go` şunları sınıyor:
- bir üst ve bir alt protokol reddediliyor, hata iki sürümü de söylüyor;
- aynı protokol kabul ediliyor ve istemci kendi sürümünü gönderiyor.

Sahte istemci yalnızca `Ping`'i uyguluyor; başka bir RPC çağrılırsa
test panikle düşer.

`scripts/mutate-client.sh` 4/4. `internal/client`'ı hedefleyen İLK
mutasyon betiği bu. İstemci tarafındaki `-` ile başlayan kullanıcı ve
sunucu adı reddi de burada; testleri vardı, hiçbir mutasyon onları
ölçmemişti.

## K-115 — Askıda kalma tespiti (watchdog): tasarım taslağı

**Tarih:** 28 Eylül 2026 (taslak), 30 Eylül 2026 (uygulama)
**Durum:** UYGULANDI — kararlar ve ölçümler en altta ("30 Eylül")

README'nin bilinen boşluğu: "Askıda kalma tespit edilmiyor. Birimler
`WatchdogSec` kullanmıyor; kilitlenmiş bir panelyd canlı görünür."
Çöküş ve durma bildiriliyor (K-110), askıda kalma bildirilmiyor.

### Yanlış çözüm: sayaç goroutine'i

systemd'nin watchdog'u, süreç `WatchdogSec` içinde `WATCHDOG=1`
göndermezse onu öldürüp yeniden başlatıyor. En kolay uygulama, ayrı
bir goroutine'de sabit aralıkla ping atmak. Bu yalnızca SÜRECİN TAMAMI
donduğunda (SIGSTOP, D durumu) ping'i keser. Kilitlenmiş bir döngü ya
da takılmış bir kilit varken sayaç ping atmaya devam eder. Bununla
"askıda kalma tespit ediliyor" demek, K-079 sınıfı bir iddia olurdu:
kod sahip olmadığı bir özelliği anlatır.

### panelyd'de ne takılabilir (koddan okundu)

- Dört arka plan döngüsü: sağlık gözetmeni, vekil izleyicisi, disk
  izleyicisi, yedek zamanlayıcısı. Bir de gRPC sunucusu.
- İki kilit:
  - uzlaştırıcı (`deploy.Reconciler.mu`): Caddy admin çağrısı süresince
    tutuluyor, çağrının 15 sn sınırı var;
  - denetim zincirine ekleme (`store.appendMu`).
- SQLite: tek bağlantı havuzu. Tükenmiş bir havuz bütün RPC'leri bekletir.

### Seçenek: "canlılık = her döngü son N turda ilerledi"

- Her döngü her turda kendi zaman damgasını günceller.
- Watchdog ping'i yalnızca şu ikisi sağlanırsa atılır:
  - her döngünün damgası kendi aralığının k katından (ör. 3) taze;
  - bir veritabanı yoklaması (`PingContext`, kısa sınır) başarılı.
- Uzlaştırıcı kilidi dolaylı yoldan kapsanır: izleyici o kilidi her
  turda alıyor; kilit takılırsa izleyicinin damgası eskir.

Riskler:
- **Yanlış pozitif:** uzun ama meşru bir iş bir döngüyü bekletirse
  panelyd gereksiz yeniden başlar. Trafik etkilenmez; Caddy bağımsız ve
  rotaları panelyd açılışta geri yükler. Ama dağıtım yarıda kalabilir.
  Eşiklerin gerçek sürelerden ölçülerek seçilmesi gerekiyor.
- **Yeniden başlatma döngüsü:** kalıcı bir takılma (ör. bozuk disk)
  sürekli yeniden başlatır. K-110'un bildirimi bunu "döngü" olarak
  zaten görüyor.

### Ölçüm planı

- **CI** (GitHub'ın Ubuntu makinelerinde systemd PID 1): panelyd'yi
  `systemd-run -p Type=notify -p WatchdogSec=…` ile koştur. Her mod
  için pozitif kontrol var:
  - SIGSTOP → systemd "watchdog timeout" ile öldürüp yeniden başlatıyor
    mu;
  - test amaçlı bir döngüyü durdur → ping kesiliyor mu;
  - KONTROL: normal koşuda N dakika boyunca SIFIR yeniden başlatma.
- **Sunucu:** canlıda gerçek döngü sürelerinin dağılımı (eşik seçimi
  için); ardından aynı SIGSTOP testi.
- CI'da `systemd-run`'ın çalıştığı henüz DENENMEDİ; ilk adım bu.

### Kararlar (kullanıcıda)

1. Watchdog eklensin mi? Kazanç: kilitlenmiş panelyd kendiliğinden geri
   gelir. Bedel: yanlış pozitif, yani gereksiz yeniden başlatma riski.
2. Canlılık tanımı: yalnızca süreç (dar ama dürüst adlandırılırsa kabul
   edilebilir) mi, yoksa döngü damgaları + veritabanı mı?
3. CI yalnızca `main`'e push'ta ve PR'da tetikleniyor. `systemd-run`
   olabilirlik deneyi ya bir PR ister (herkese açık) ya da doğrudan
   `main`'e bir deney adımı. Hangisi?

### 30 Eylül: kararlar

1. Eklensin: EVET. 2. Canlılık: döngü damgaları + veritabanı.
3. Ne PR ne `main`: CI `workflow_dispatch` da taşıyor. Deney ayrı bir
   dalda (`watchdog-k115`) elle tetiklendi. Concurrency grubu ref'e bağlı,
   yani `main`'in koşularını iptal etmiyor.

### Uygulama

- `internal/liveness`:
  - `Registry`/`Beat`: her döngünün son ilerleme anı.
  - `Watchdog.Check`: bayat damga ya da düşen yoklama varsa ping yok.
  - `Interval`: systemd sözleşmesi. `WATCHDOG_USEC`'in yarısı alınıyor.
    `WATCHDOG_PID` başka bir süreçse watchdog kapalı sayılıyor.
- İzlenen döngüler: gözetmen, vekil izleyicisi, disk, yedek. Aralığı 0
  olan döngü kaydedilmiyor; kaydedilseydi hiç ilerlemez ve panelyd
  durmadan yeniden başlardı.
- `panelyd.service`: `WatchdogSec=60s`. Ping 30 sn'de bir, yoklama
  sınırı 10 sn. Tek bir düşen yoklama yalnızca bir pingi atlatıyor;
  öldürme için art arda iki başarısızlık gerekiyor.
- `WatchdogSignal` kasten varsayılanda bırakıldı (SIGABRT), çünkü Go bu
  sinyalde yığın dökümü basıyor. SIGKILL takılmanın nerede olduğunu yok
  ederdi.

### Taslaktan sapmalar (danışman incelemesi)

- **Damga ilerleme demek, tur sonu değil.** Gözetmen iyileştirmeyi
  turun içinde, uygulama uygulama yapıyor. Birkaç sağlıksız uygulamalı
  bir tur, uygulama sayısıyla büyüyen bir süre alır. Damga tur başında
  ve her ziyaretten sonra tazeleniyor (`health.Options.Progress`).
  Tur başı şart: uygulamasız sunucuda ziyaret yok.
- **Ayrıcalıklı yüzey:**
  - `sdnotify`'a `Watchdog()` eklemek bir sayılan satır demekti (2499);
    executor bu fonksiyonu hiç çağırmıyor.
  - Onun yerine `send` → `Send` yapıldı. Kod satırı değişmedi, ölçüldü:
    2498/2500 (ham satır 4438 → 4444, yalnız yorum).
- **Yoklamanın dayandığı varsayım test ediliyor.** `PingContext`
  tükenmiş havuzu ancak havuz TEK bağlantılıysa görür, çünkü boş bir
  bağlantı bekliyor. `TestPingDetectsAnExhaustedPool` bunu gerçek
  veritabanında sınıyor:
  - pozitif kontrol: boş havuzda yoklama geçiyor;
  - açık bir işlem varken düşüyor;
  - işlem geri alınınca yine geçiyor.
  - "havuz iki bağlantılı" mutantı yakalandı.

### Eşikler: TÜRETİLDİ, ölçülmedi

`max(3 × aralık, 15 dk)`: gözetmen, vekil izleyicisi ve disk için
15 dk, yedek için 3 sa. Koddaki sınırlar:
- executor'a konteyner çağrısı 60 sn'ye kadar (`containerTimeout`);
- iyileştirme kapısı 15 sn;
- vekil turu 30 sn, önce uzlaştırıcı kilidini bekliyor.

Gerçek bir kilitlenme sonsuz sürdüğü için büyük eşik yalnızca tespiti
geciktirir; küçük eşik meşru yükte panelyd'yi boş yere yeniden
başlatırdı. Gerçek süreler için watchdog saatte bir, her döngünün en
uzun ilerleme aralığını günlüğe yazıyor. Canlıda o dağılım okunmadan
eşik küçültülmemeli.

**1 Ekim: ölçülen dağılım.**
- **Canlı (Hetzner), boşta:** ilk 22 saatlik rapor. Gözetmen 2–3 sn, vekil
  izleyicisi 10 sn, disk 5 dk, yedek 1 sa. `NRestarts=0`.
- **GCP, normal yük altında:** 12:41–12:48 (Türkiye saati) arasında dört
  senaryo tek bir rapor penceresine sığdırıldı. Her iyileştirmenin süresi
  günlüğün "sağlıksız" → "iyileştirme uygulandı" zaman damgalarından
  okundu:
  - A, bir konteyner öldürüldü: 6,5 sn;
  - D, iki konteyner aynı turda: 1,8 + 2,7 sn;
  - C, dağıtım sürerken bir konteyner: 2,7 sn;
  - B, dağıtım: 68 sn. Önbellekten derlendi; ağır bir derleme DEĞİLDİ.
- **Saatlik rapor (üst sınır):** gözetmen **7 sn**, vekil izleyicisi
  10 sn (boştakiyle aynı), disk 5 dk, yedek 1 sa. `NRestarts=0`, watchdog
  zaman aşımı 0.
- **Kilit yarışı gözlenmedi:** vekil izleyicisinin en uzun aralığı kendi
  turunu aşmadı.
- **Kapsam:**
  - bu NORMAL yük. `docker start` hızlı ve dağıtımlar kilidi yalnızca
    kısa Caddy çağrılarında tutuyor;
  - 15 dakikalık tabanın asıl sebebi olan durumlar ölçülmedi: 60 sn'lik
    `containerTimeout`'a dayanan asılı executor, asılı dockerd, uzun kilit
    beklemesi;
  - taban bu veriyle KÜÇÜLTÜLMEDİ; README'deki "derived, not measured"
    kalıyor;
  - bellek izleme bu pencerede başlayamadı (SSH kopukluğu); bellek
    verisi K-121'deki ağır derlemeden.

### Mutasyon

- `scripts/mutate-watchdog.sh` 22/22. Açılıştaki ve ticker'daki `Mark`
  ayrı mutantlar. İlk test taslağında açılış mutantı YEŞİL kalacaktı:
  5 ms'lik ticker ilk turu da tazeliyordu. Bir saatlik aralıkla ayrı bir
  açılış testi eklendi.
- `scripts/mutate-units.sh` +4 (WatchdogSec yok ya da kısa,
  `Restart=no`, `WatchdogSignal=SIGKILL`): 4/4.
- Birim testi önce kırmızıydı: eski birimde `WatchdogSec` yoktu.

### Neyi GÖRMEZ

Hiçbir döngünün ve yoklamanın dokunmadığı bir şeye kilitlenmiş tek bir
RPC işleyicisi. gRPC her isteği ayrı goroutine'de koşturuyor ve geri
kalan her şey ilerlemeye devam ediyor. README bunu böyle adlandırıyor.

### Birim ile ikili BİRLİKTE gider

`WatchdogSec` taşıyan birim altında ping atmayan eski bir panelyd her
60 sn'de öldürülür. Yalnızca ikiliyi geri almak bir yeniden başlatma
döngüsüdür. `panely bootstrap` ikisini birlikte kuruyor.

### Bilinen sınır: `main`'deki bağlama

`Beat.Mark` nil alıcıda sessiz. main bir döngüye damga vermeyi unutursa
derleyici görmez ve birim testi de görmez. Açılışta
`izlenen_donguler=…` satırı basılıyor ve CI deneyi bu satırı
doğruluyor.

### Gerçek systemd'de ölçüldü (CI, `scripts/e2e-watchdog.sh`)

GitHub'ın Ubuntu makinesinde systemd PID 1. Birim üretimdekiyle aynı
watchdog ayarlarını taşıyor. `WatchdogSec` 10 sn: ölçülen sayı değil,
mekanizma. Koşu 36639350499:

- **Başlangıç:** READY geldi. `izlenen_donguler=gözetmen,vekil-izleyici,disk,yedek`
  (main'in bağlaması doğrulandı). `ping_araligi=5s`, yani
  `WATCHDOG_USEC`'in yarısı.
- **1. Kontrol:** 60 sn normal koşu, `NRestarts=0`. Tek başına bir şey
  kanıtlamaz; 2. ölçümle birlikte anlamlı.
- **2. SIGSTOP (pozitif kontrol):** donan süreç öldürüldü ve geri geldi
  (`NRestarts=1`, PID 4516 → 4586). Watchdog kurulu, yani 1'deki sıfır
  pinglerin GELDİĞİ demek. systemd'nin gerçek olay satırı K-110'un
  ayıklayıcısından `watchdog` sonucuyla geçti. Biçimlendiricideki
  fikstür ise türetilmiş bir satır.
- **3. SIGABRT:** journal'a 22 goroutine'lik döküm düştü:
  `main.watchProxy`, `main.runBackupScheduler`,
  `liveness.(*Watchdog).Run`. Varsayılan `GOTRACEBACK` yetiyor.
  `WatchdogSignal`'ı varsayılanda bırakmanın gerekçesi artık ölçülmüş.
- **4. `systemctl stop`:** `Result=success`, durdurma watchdog sayılmadı.

ÖLÇÜLMEDİ:
- canlıda gerçek döngü süreleri (saatlik rapor bunun için);
- canlıda watchdog'un bir yükseltme ve reboot'tan sağ çıkması. İkisi de
  bir sonraki canlı yükseltmeyle birlikte ölçülecek. → 30 Eylül'de
  ölçüldü (K-118): iki olayda da watchdog kuruldu, zaman aşımı yok.
- Kilitlenen bir DÖNGÜNÜN gerçek ikilide tespiti ölçülmedi: test kancası
  eklemeden dışarıdan tetiklenemiyor. Birim testleriyle ve gerçek döngü
  fonksiyonlarıyla sınanıyor (mutasyon 22/22).

## K-116 — Git geçmişi yeniden yazıldı: yazar kimliği ve Claude satırı

**Tarih:** 30 Eylül 2026
**Durum:** UYGULANDI (kullanıcı kararı)

### Sebep (ölçüldü)

- GitHub'ın "Contributors" kenar çubuğunda yalnızca `claude` görünüyordu.
- 162 commit'in yazarı `erkanrzgc@gmail.com` idi ve bu adres
  kullanıcının GitHub hesabına bağlı değil. Contributors API bu
  commit'leri "anonim" sayıyordu (161 katkı).
- 87 commit'te `Co-Authored-By: Claude <noreply@anthropic.com>` satırı
  vardı. Kenar çubuğu ortak yazarları da sayıyor.

### Yapılan

- `git filter-repo` 2.47.0:
  - `--mailmap`: yazar, committer ve tagger → `erkanrizgic2004@gmail.com`.
    Kullanıcı gizli noreply adresi yerine bunu seçti.
  - `--replace-message`: Claude satırı ve önündeki boş satırlar silindi.
- **İçerik DEĞİŞMEDİ, ölçüldü:** 163 eski/yeni commit çiftinin 163'ünde
  de dosya ağacı birebir aynı. `v0.1.0`'ın ağacı da aynı.
- Mesajlarda "claude", "anthropic" ve "co-authored" sayısı 87'den 0'a
  indi. Satır sayısı 4585 → 4411, yani 87 × 2.
- Mesajlardaki kısa SHA atıflarını filter-repo yenilerine çevirdi.
  Örneğin `c75302f`'in mesajı artık `ec6daa4`'ü anıyor.
- Önceki geçmiş yerelde bir `git bundle` yedeğinde duruyor.
- Bundan sonra commit'lerde ortak yazar satırı yok.

### Belgelerdeki eski SHA'lar KASTEN değiştirilmedi

- **Bazıları ölçümün kendisi.** `scripts/build-caddy.sh`'taki tablo "şu
  commit'te bayraksız md5 şuydu" diyor. Gömülü revizyon SHA'nın kendisi
  olduğu için aynı ağaç, yeni SHA'yla derlenince farklı md5 verir. Metni
  yeni SHA'ya çevirmek, ölçmediğimiz bir şeyi ölçmüş gibi yazmak olurdu.
- **`cmd/panely/deploy_test.go`:** `measuredMainSHA`, `git ls-remote`'un
  ölçülmüş ham çıktısının parçası.
- **Eski kayıtlar tarihli;** geriye dönük düzeltilmiyor. Karşılıklar
  aşağıdaki tabloda.
- Değişen tek yer, hata şablonundaki örnek SHA: o bir ölçüm değil, örnek.

### Sonuçlar

- `main` ve `v0.1.0` etiketi force-push edildi. `watchdog-k115` dalı
  `main`'e alındıktan sonra silindi.
- Depoyu fork'layan bir kişinin kopyası eski geçmişle kalıyor.
- Canlıdaki v0.1.0 ikilileri `version.Commit` olarak `e5a464d`
  gösteriyor; karşılığı `94d79bc`. Bir sonraki yükseltmede düzelir.
- CI koşu geçmişi eski SHA'ları anıyor.

### Eski → yeni

| Tarih | Eski | Yeni | Konu |
|---|---|---|---|
| 2026-08-05 | `f2e3040` | `bc1983f` | fix: ssh alt süreci el sıkışmadan hemen sonra ölüyordu |
| 2026-08-07 | `e60b4d2` | `a456b27` | fix: akış uçları 60 saniyede ölüyordu — istemci zaman aşımı gövdeyi de kapsıyor |
| 2026-09-02 | `c33b58d` | `2362373` | fix: canli uygulama reddi InvalidArgument degil FailedPrecondition |
| 2026-09-17 | `6f0ce16` | `55cb11f` | docs: K-092 - alarm CANLI SUNUCUDA dogrulandi, kenar tetikleme olculdu |
| 2026-09-17 | `6f0f82d` | `acced98` | feat: alarm TESPITI - kenar tetiklemeli, dort kosul (K-092) |
| 2026-09-17 | `9ed3640` | `05b2eda` | test: hic kosmamis alarm yollari olculdu; K-092'de OLCULMEMIS iddia bulundu (K-095) |
| 2026-09-21 | `e093541` | `e097136` | fix: api.sock reddi artik gunluge yaziliyor - kimlikle birlikte |
| 2026-09-26 | `090577e` | `3ac573a` | fix: bootstrap - zaman asimi soyleniyor, Docker basta araniyor (K-112) |
| 2026-09-26 | `1e23bec` | `72564ac` | fix: bootstrap - yeniden kurulum eski ikiliyi calisir birakiyordu (K-112) |
| 2026-09-26 | `4a4fccb` | `35d40a7` | fix: ters vekil ikilisi commit'ten bagimsiz - yukseltme trafigi kesmiyor (K-112) |
| 2026-09-26 | `6e46d15` | `2e80be4` | fix: vekil onarimi atlanan uygulamanin rotasini silmiyor, alarmi gizlemiyor (K-112) |
| 2026-09-26 | `cde0463` | `99d5226` | fix: bootstrap - yukleme suresi iddiasi duzeltildi, tar saat uyarisi (K-112) |
| 2026-09-26 | `f3912bd` | `c039c94` | fix: ters vekil yeniden baslayinca siteler kapali kaliyordu - vekil izleyicisi (K-112) |
| 2026-09-27 | `b0730fa` | `c175786` | docs: K-112 taze sunucu testi - bulgular ve olcumler |
| 2026-09-27 | `ce53413` | `fe17707` | fix: reboot sonrasi "trafik akmiyor" alarmi hic kapanmiyordu (K-112) |
| 2026-09-27 | `e5a464d` | `94d79bc` | test: vekil izleyicisi mutasyonlari CI'da (K-112) — `v0.1.0` |
| 2026-09-28 | `507ab67` | `c75302f` | fix: app show eski sunucuda "canli surum yok" demiyor (K-112, K-114) |
| 2026-09-28 | `93f139b` | `ec6daa4` | feat: app show canli surumu gosteriyor (K-112) |
| 2026-09-30 | `c27db52` | `03d8b35` | fix: ters vekil biriminden ExecReload kaldirildi (K-112) |
| 2026-09-30 | `3f19a29` | `6d86542` | feat: askida kalma tespiti - dongu damgalari + veritabani yoklamasi (K-115) |
| 2026-09-30 | `63ca0e7` | `62098a4` | docs: K-115 uygulandi, gercek systemd olcumleri; README/CHANGELOG |

## K-117 — panelyd'nin açılışı systemd'nin başlangıç sınırını aşabiliyordu

**Tarih:** 30 Eylül 2026
**Durum:** UYGULANDI (`TimeoutStartSec=180s`). Senaryo YENİDEN ÜRETİLMEDİ,
sınır koddan türetildi.

### Bulgu (danışman, K-115 incelemesi sırasında)

- READY'den önce panelyd iki iş yapıyor:
  - executor'ı yokluyor (`execclient.DefaultTimeout`, 10 sn);
  - ters vekili SQLite'tan uzlaştırıyor: `startupReconcileTries` (3)
    deneme, her biri `startupReconcileTimeout` (30 sn), aralarında
    1 ve 2 sn bekleme.
- En kötü toplam **103 sn**. `panelyd.service`'te `TimeoutStartSec` yoktu;
  varsayılan **90 sn**.
- **Ne zaman dolar:** executor ya da dockerd cevap vermiyorsa ve en az
  bir uygulama varsa. Replikaları listeleyen çağrı (`ListReplicas`)
  executor'da Docker'ın 60 sn'lik sınırına, panelyd'de her denemenin
  30 sn'sine takılıyor ve her denemeyi sonuna kadar dolduruyor.
- **Sonuç:** systemd panelyd'yi READY'den önce öldürür. Restart=on-failure
  onu aynı duvara geri gönderir. Döngü 90 sn sürdüğü için
  `StartLimitBurst`'e hiç takılmaz ve sonsuza dek sürer. `panely status`
  hiç cevap vermez. Bu, açılış kodunun kaçınmaya çalıştığı durumun ta
  kendisi ("ölümcül değil, görünür kıl"). K-115'in watchdog'u bu süreyi
  kapsamıyor, çünkü systemd onu READY'den sonra kuruyor.

### Düzeltme

- `TimeoutStartSec=180s`: 103 sn + 30 sn pay (store.Open ve göç öncesi
  yedek için TAHMİN), üstüne yuvarlama.
- Davranış değişmiyor. Asılı bir executor'la panelyd ~103 sn sonra READY
  gönderiyor ve STATUS "BOZUK: …" diyor; teşhis araçları çalışıyor.
- Neden koddaki denemeler kısaltılmadı: üç deneme, Caddy'nin admin
  soketinin geç açıldığı sıradan açılışı kurtarıyor (K-055). Beklemek
  ucuz, trafiği kurtarmak değerli.

### Test

- `TestUnitStartTimeoutCoversTheWorstStartup` birimdeki değeri koddaki
  sabitlerden hesaplanan en kötü açılışla karşılaştırıyor. Önce
  kırmızıydı: birimde değer yoktu.
- `TestWorstStartupIsWhatK117Says` 103 sn'yi sabit olarak tutuyor.
  Sabitler değişirse bu kayıt ve birim yorumu da güncellenmeli.
- `mutate-watchdog.sh` +4, hepsi yakalandı: değer yok, değer 90 sn,
  deneme sayısı 5, deneme süresi 60 sn.

### ÖLÇÜLMEDİ

Asılı bir executor ya da dockerd ile gerçek bir açılış. Yeniden üretmek
için ya HTTP/2 el sıkışmasını tamamlayıp sonra susan sahte bir executor,
ya da ListContainers'da asılı kalan sahte bir Docker gerekiyor. Salt
dinleyip hiç cevap vermeyen bir soket muhtemelen yetmez, çünkü gRPC el
sıkışması hiç tamamlanmaz; bu da ölçülmedi. Sayı bu yüzden koddan
türetildi.

## K-118 — 30 Eylül: v0.1.0 Release, canlı yükseltme, çökme ve reboot ölçümleri

**Tarih:** 30 Eylül 2026
**Durum:** ÖLÇÜLDÜ. Canlı adımlar kullanıcı onayıyla yapıldı ("yükseltmeyle
aynı ziyarette").

### Release v0.1.0

- Etiketten (`94d79bc`) LF satır sonlu bir klonda, CI'ın sürümüyle
  (Go 1.25.13) derlendi.
- Önbellek temizlenerek yapılan iki derleme birebir aynı `SHA256SUMS`
  verdi. Arşivler deterministik: ad sırası, sabit zaman ve sahip,
  `gzip -n`.
- Dosyalar:
  - iki sunucu arşivi (`bin/linux-<arch>/`, `bootstrap`'ın beklediği
    düzen, koddan doğrulandı);
  - beş platform için CLI;
  - `SHA256SUMS`.
- Yükleme dersi: `gh release create` dosyaları paralel yükledi. Biri
  **HTTP 408** ile düştü ve gh taslağı sildi. Tek tek yükleme geçti
  (~128 KB/s). Yayından sonra üç dosya geri indirilip
  `sha256sum -c` ile doğrulandı.
- Yalnızca v0.1.0 bölümü kullanıldı. "Unreleased"daki watchdog bu
  ikililerde yok.

### Yükseltme: `e5a464d` → `c71770b` (`v0.1.0-19-gc71770b`)

- **Önce:**
  - `panely backup create` ile yedek alındı;
  - iki sürüm arasında göç yok;
  - geri dönüş hazır: v0.1.0 klonu, birim ve ikiliyle birlikte, çünkü
    WatchdogSec yüzünden yalnızca ikiliyi geri almak döngüdür (K-115).
- **İlk deneme:** yükleme sırasında `Connection reset by peer`
  (exit 255). Kurulum betiği hiç çalışmadı; canlı değişmedi (md5'ler,
  birim tarihleri, sunucu içi yoklamada 0 hata). İkinci deneme ~13 dk'da
  geçti.
- **Kesinti:** sunucunun kendi içinden, ağdan bağımsız, 0,5 sn'lik
  yoklamayla ölçüldü: 10:48:47.08 – 10:48:48.20, yani ~1,5 sn. Tek sebep
  caddy'nin bir kez yeniden başlaması (birim değişti, ExecReload).
- **Dış yoklama bu kesintiyi ölçemedi:** yükleme yerel bağlantıyı
  doldurduğu için yükleme sırasında `000` üretti. Kesinti ölçümü sunucu
  içinden yapılmalı.
- **Doğrulandı:**
  - çalışan üç ikili de kurulanla aynı (`/proc/<pid>/exe`);
  - `WatchdogUSec=1min`, `TimeoutStartUSec=3min` (öncesinde `1min 30s`:
    K-117'nin dayandığı varsayılan canlıda da buydu);
  - `watchdog açık … ping_araligi=30s
    izlenen_donguler=gözetmen,vekil-izleyici,disk,yedek`;
  - `Watchdog timeout` 0;
  - `systemctl reload panely-caddy` → "Job type reload is not
    applicable", caddy PID değişmedi (K-112 kapandı).
- **`app show` (K-114):**
  - yeni CLI eski sunucuya karşı "Canlı: bilinmiyor — sunucu bu bilgiyi
    göndermiyor" ve TRAFİK "?" dedi. Bu iddia şimdiye kadar yalnız birim
    testiyle korunuyordu.
  - yükseltmeden sonra "Canlı: r7" ve r7 satırında "canlı".

### Caddy çökmesi (K-112 4. bulgu, canlıda)

- `systemctl kill -s SIGKILL --kill-whom=main panely-caddy`, 10:50:41.93.
- systemd 5 sn sonra geri getirdi (`NRestarts=1`). İzleyici üç rotayı
  10:50:48.29'da geri yükledi, site 10:50:48.36'da tekrar 200 döndü:
  **~6,4 sn**.
- Taze sunucuda 3 ve 7 sn ölçülmüştü. En kötü durum koddan: RestartSec
  5 sn + izleyici aralığı 10 sn.
- panelyd yeniden başlamadı. Alarm açılmadı: onarım ilk turda başardı.

### Reboot (K-112 7. bulgu, canlıda) — çekirdek de değişti

- Sunucu 7,5 haftadır açıktı. `reboot-required` vardı; kurulu çekirdek
  6.8.0-142, çalışan 6.8.0-137. Reboot aynı zamanda bir çekirdek
  yükseltmesi oldu.
- **Zaman çizelgesi:**
  - reboot 10:52:12;
  - çekirdek 10:52:19;
  - panelyd hazır 10:52:44;
  - site dışarıdan 10:52:55'te 200.
  - Toplam **~43 sn**, çekirdekten sonra ~36 sn. Taze sunucuda ~19 sn
    ölçülmüştü; buradaki fark, izleyicinin bir sonraki turunu beklemek.
- **Açılış alarmı:** açılışta konteynerler hazır değildi ve "trafik
  akmıyor" alarmı 10:52:44'te açıldı. İzleyici rotaları 10:52:54'te
  yükledi, alarm 10:53:04'te **kendiliğinden kapandı**. `ce53413`
  (yeni `fe17707`) canlıda da çalışıyor; eskiden bu alarm her reboot'tan
  sonra açık kalıyordu.
- Watchdog reboot'tan sonra da kurulu. Zaman aşımı 0, çekirdek
  servislerde `NRestarts=0`.
- **"Her şey geri geldi mi"** (danışman incelemesi, salt okuma):
  - zamanlayıcılar (notify, offsite, volume-backup), hacim bağlaması,
    admin soketi, docker ve ssh etkin;
  - `systemctl --failed` boş;
  - hacim kökü yeni çekirdekte de `rw,nosuid,nodev,relatime`;
  - üç konteyner ayakta.
- **Telegram teslimatı canlıda ilk kez uçtan uca ölçüldü (K-110,
  K-108).** Alarm göndericisinin journal'ından yalnızca sonuç satırları
  okundu; içerik ve anahtar okunmadı:
  - 10:51:29 "servis durumu gönderildi" (caddy çöküşü);
  - 10:54:20 "2 alarm olayı gönderildi" (açılış alarmı açıldı ve
    kapandı);
  - 10:54:20 "servis durumu gönderildi" (reboot).
  - Yükseltmedeki kasıtlı caddy yeniden başlatması tasarım gereği mesaj
    üretmedi.

### Açık kalanlar

- **Eşikler:** ilk saatlik rapor tam zamanında geldi (11:52:44, açılıştan
  bir saat sonra). `Run`'ın rapor yolu artık canlıda da gözlendi.
  - Sonuç: `gözetmen=3s vekil-izleyici=10s disk=5m0s yedek=0s`.
    `NRestarts=0`, watchdog zaman aşımı 0.
  - Bu yalnızca BOŞTA bir saatin taban çizgisi. 15 dakikalık taban
    iyileştirme, dağıtım ve kilit beklemesi için var; o saatte hiçbiri
    olmadı. Eşikler bu veriyle doğrulanmış SAYILMIYOR; README'deki "not yet
    measured in production" kalıyor.
  - **Rapordaki kusur bulundu:** `yedek=0s`. Saatlik döngünün aralığı
    raporla aynı anda kapanacaktı; rapor yalnızca TAMAMLANMIŞ aralıkları
    sayıyordu. Aynı kusur, şu an takılmakta olan ama eşiğe varmamış bir
    döngüyü de gizlerdi. Düzeltildi: `Gaps()` sürmekte olan aralığı da
    sayıyor.
    - Önce kırmızı: `TestGapsIncludeTheOngoingInterval` canlıdakiyle aynı
      "yedek=0s"yi üretti.
    - `mutate-watchdog.sh` +1. İlk yazımı derlenmedi (`now` kullanılmadan
      kaldı); derleme kapısı ölçümü durdurdu, mutant yeniden yazıldı.
      27/27.
    - Bu düzeltme canlıda henüz yok; sonraki yükseltmeyle gelir.
- **Yükleme sağlamlığı:** kurulum paketi sıkıştırılmadan gönderiliyor
  (74,7 MiB düz tar; aynı dosyalar gzip'le ~29 MiB). Yavaş bir
  bağlantıda ~10 dk sürüyor ve bu sürede bir kez koptu. Sıkıştırma
  ayrı bir iş.
- **Küçük kullanım bulgusu:** `panely app show <hedef> <uygulama>` ters
  sırayla çağrılınca "error reading server preface: EOF" hatası veriyor;
  sebebi söylemiyor.

## K-119 — Kurulum paketi gzip'leniyor

**Tarih:** 30 Eylül 2026
**Durum:** UYGULANDI

### Sebep (K-118'de ölçüldü)

- `bootstrap` paketi düz tar olarak gönderiyordu: 74,7 MiB. Tek başına
  46 MB'lık ters vekil ikilisi bunun büyük kısmı.
- Canlı yükseltmede yükleme ~13 dk sürdü ve ilk denemede bağlantı
  koptu (`Connection reset by peer`).
- Taze sunucu testinde (K-112) aynı paket 10 dk'lık eski sınırı da
  aşmıştı.

### Yapılan

- `buildArchive` tar'ı `compress/gzip` (varsayılan seviye) üzerinden
  yazıyor. Uzak komut `tar -x -z -m -C "$d"`.
- **Ölçüldü:** canlıya giden aynı ikililerle paket 28,3 MiB oldu (74,7'nin
  %38'i). GNU tar `-tzf` ile sorunsuz açtı.
- `gzip` ve `tar -z` Ubuntu ile Debian'ın temel kurulumunda var. Sunucu
  tarafında yeni bir bağımlılık yok.
- **Süre kazancı boyut oranı kadar DEĞİL, ölçüldü:**
  - gzip'li paket aynı bağlantıdan canlıya `wc -c`'ye (hiçbir şey
    kurmadan) 473 sn'de yüklendi, yani ~62 KB/s;
  - düz paket yükseltmede ~12 dk sürmüştü, yani ~106 KB/s;
  - hat hızı iki ölçüm arasında değişti. Kesin olan boyut: %62 daha az
    bayt. Aynı hızda yükleme süresi ve kopma penceresi de o oranda
    kısalır, ama aynı anda iki paketle yapılmış bir karşılaştırma yok.

### Testler

- `readArchive` paketi sunucunun açtığı gibi açıyor: önce gzip, sonra
  tar. Düz tar üreten her kod burada düşer. Önce kırmızıydı: paketi
  okuyan üç test "gzip: invalid header" ile düştü.
- `TestRemoteExtractionMatchesTheArchiveFormat`: uzak komut `-z`
  taşıyor mu. Paket ile açma komutu ayrı yerlerde yazılıyor; biri
  değişip öbürü değişmezse kurulum sunucuda "not in gzip format" ile
  düşerdi.
- `TestRemoteTarLineExtractsTheRealArchive` (yalnız Linux):
  - uzak komuttaki tar satırını gerçek bash ve tar ile, `buildArchive`'ın
    ürettiği pakete karşı koşturuyor;
  - `install.sh` çalıştırılmıyor;
  - CI'da `bootstrap`'ı uçtan uca koşturan bir adım olmadığı için, gerçek
    tar'la uyum başka türlü ancak canlı kurulumda görülürdü.
- `mutate-bootstrapssh.sh` +2 mutant ("paket gzip'lenmiyor", "sunucu
  gzip açmıyor"), ikisi de yakalandı.
- **Betik hatası da bulundu:** ilk koşuda iki mutant yeşil kaldı. Sebep
  zayıf test değil, betiğin `-run` listesiydi: yeni testleri hiç
  seçmiyordu. Liste düzeltildi. Ders: mutant yeşil kalınca önce
  mutasyonun ve test seçiminin kendisine bak (K-080).

## K-120 — ssh'ın hata mesajı kullanıcıya ulaşmıyordu

**Tarih:** 30 Eylül 2026
**Durum:** UYGULANDI

### Bulgu (K-118'deki kullanım notundan)

- `panely app show <hedef> <uygulama>` ters sırayla çağrılınca yalnızca
  `error reading server preface: EOF` dönüyordu.
- Kök sebep sıraya özgü değildi, ölçüldü: `panely status
  panely-client@yok-boyle-bir-sunucu.invalid` da aynı mesajı verdi.
- Bağlanamayan HER ssh, yani yanlış ad, reddedilen anahtar ve DEĞİŞMİŞ
  host anahtarı, kullanıcıya bu anlaşılmaz gRPC hatası olarak
  ulaşıyordu. Sonuncusu güvenlik açısından önemli: "Host key
  verification failed" uyarısı görünmüyordu.
- **Neden:** ssh'ın stderr'i yakalanıyordu, ama yalnızca bağlantı
  KAPANIRKEN (`cleanup`) okunuyordu. gRPC stdout'taki EOF'u ondan önce
  kendi mesajına çeviriyordu.

### Düzeltme

- Alt süreç TEK KEZ toplanıyor (`sync.Once`); hem kapanış hem okuyucu
  aynı sonucu kullanıyor.
- `pipeConn.Read` io.EOF görünce `onEOF`'a soruyor:
  - ssh hatayla çıktıysa kendi mesajı döndürülüyor;
  - temiz çıktıysa düz io.EOF kalıyor.
- gRPC artık `error reading server preface: ssh: Could not resolve
  hostname …` diyor.
- `cmd.Wait` ancak EOF'tan SONRA çağrılıyor: okumalar bittikten sonra.
  Wait'in borusunu kapatması veri kaybettirmez.

### Test ve ölçüm

- Sahte ssh'a iki kip eklendi:
  - stderr'e "Permission denied (publickey)." yazıp 255 ile çıkan;
  - sessizce 0 ile çıkan (kontrol grubu).
- **Önce kırmızı**, üretimdekiyle aynı mesajla:
  - `TestSSHFailureReachesTheReader`: okuyucu düz EOF aldı;
  - `TestSSHFailureReachesTheUser`: CLI'ın yolu olan Dial + gerçek RPC
    "error reading server preface: EOF" döndü.
- `TestCleanSSHExitIsPlainEOF`: temiz çıkış hâlâ io.EOF.
- `-race` ile yeşil.
- **Gerçek CLI'da ölçüldü:**
  - olmayan sunucu → "ssh: Could not resolve hostname
    yok-boyle-bir-sunucu.invalid: Name or service not known";
  - ters sıra → "Could not resolve hostname portfolio" (hedefin yanlış
    alındığı artık görünüyor);
  - kontrol: canlı sunucuya bağlantı değişmedi.
- `mutate-client.sh` +3, 3/3 yakalandı. Betik artık `pipeconn.go`'yu da
  bozabiliyor ve yeni testleri `-run` listesine alıyor.

### Ek (danışman incelemesi): Wait'in üst sınırı

- **Risk:** okuyucu artık EOF'ta `cmd.Wait`'i bekliyor. ssh ölüp
  stderr'i devralan bir alt süreç bırakırsa (ör. ControlPersist ustası),
  Wait stderr kopyasını o süreç bitene kadar bekler. Kill yalnızca
  doğrudan çocuğa ulaşır. Hızlı bir ssh hatası uzun bir asılmaya
  dönerdi; K-120'nin vaat ettiğinin tersi.
- **Ölçüldü, önce kırmızı:** sahte ssh stderr'i tutan ve 20 sn yaşayan
  bir alt süreç bırakıp ölünce okuyucu 20 sn bekledi
  (`TestSSHFailureIsBoundedWhenAChildHoldsStderr`).
- **Düzeltme:** `cmd.WaitDelay = sshExitGrace` (Go'nun bu durum için
  belgelenmiş sınırı). Okuyucu 5,06 sn'de döndü ve "Permission denied"
  yine ulaştı.
- **Mutasyon:** "Wait'in gecikme sınırı yok" mutantı yakalandı; toplam
  4/4.

## K-121 — İkinci sunucu: GCP e2-micro, Debian 13 — ölçüldü

**Tarih:** 30 Eylül 2026
**Durum:** ÖLÇÜLDÜ. K-113'ün üç kararını kullanıcı verdi:
- root'a anahtar: kurulumda aç, sonra kapat;
- 80/443 açılsın;
- deneme GCP'nin kendisinde.

Kimlik bilgileri (IP, proje, alan adı) bu kayda bilerek yazılmadı.

### Makine ve başlangıç durumu (salt okuma)

- e2-micro: 2 paylaşımlı vCPU, 964 MiB RAM; kullanıcının açtığı 2 GB
  swap dosyası var.
- 10 GB `pd-standard` disk (ücretsiz kotada). Dış IP geçici; makine içten
  yeniden başlatıldığında korunuyor.
- Debian 13 (trixie), systemd 257, çekirdek 6.12.
- OS Login kapalı; metadata anahtarları geçerli.
- **Boş değildi:** varsayılan dağıtım Caddy'si "Caddy works!" sayfasıyla
  80'i tutuyordu. Kurulum çalışan bir Caddy görünce bilerek durur.
  - Kullanıcı onayıyla kaldırıldı; yapılandırması `/root` altında
    yedekli.
  - Güvenlik duvarında 80 kapalıydı, yani dışarıdan hiç görünmüyordu.
- **Root girişi kapalıydı:** `PermitRootLogin no`, `sshd_config`'te iki
  kez (33. ve 83. satır). K-113'ün "root'a bir kez anahtar koy" yolu tek
  başına yetmiyordu.

### Güven zinciri

- **Host anahtarı:** Google'ın kanalından doğrulandı. Guest attributes
  kapalıydı, seri konsolda da parmak izi yoktu. Kullanıcı tarayıcı
  SSH'ında `ssh-keygen -lf` çalıştırdı; üç parmak izi (RSA, ECDSA,
  ED25519) `ssh-keyscan` ile birebir eşleşti ve `known_hosts`'a yazıldı.
- Bundan sonraki her bağlantı `StrictHostKeyChecking=yes` ile yapıldı.
  "accept-new" kullanılmadı; K-120 tam da host anahtarı hatası görünmez
  olmasın diye var.
- **Erişim:**
  - iş istasyonunun anahtarı YALNIZCA bu makinenin metadata'sına eklendi,
    `panely-kurulum` kullanıcısı için. Proje geneline dokunulmadı;
    `gcloud compute ssh` kullanılmadı;
  - `add-metadata` listeyi değiştirdiği için süresi dolmuş eski iki
    tarayıcı anahtarı korunarak yazıldı.

### Kurulum

- **Docker:** `docker.io` 26.1.5, API 1.45; sürücünün 1.44–1.48
  aralığında.
- **Root girişi geçici açıldı:** `sshd_config.d/01-…conf` →
  `PermitRootLogin prohibit-password`. Include en üstte olduğu için ilk
  değer bu oldu; `sshd -T` doğruladı.
- **Güvenlik duvarı:** tek kural, tcp 80/443, `0.0.0.0/0`, HEDEF
  ETİKETLİ, yalnızca bu makine. Dışarıdan doğrulandı: kurulumdan önce
  80'e bağlantı "reddedildi" (duvar açık, dinleyen yok), zaman aşımı
  değil.
- **`bootstrap`:**
  - gzip'li paket (K-119) ilk kez gerçek bir sunucuda: 28,3 MiB, toplam
    1333 sn;
  - neredeyse tamamı yükleme: ABD'ye hat ~30–90 KB/s, sunucu tarafında
    açılan veriden ölçüldü;
  - düz paket bu hızda 30 dk'lık sınırı büyük olasılıkla aşardı.
- **Sonuç:** 17/17 kurulum sonrası kontrol ✓. Hacim kökü `nosuid,nodev`.
  Watchdog kurulu (`ping_araligi=30s`, dört döngü). `status` ve
  `audit verify` ssh + zorlanmış komut üzerinden çalıştı.
- **Root girişi kapatıldı:** dosya silindi, `permitrootlogin no`; root
  denemesi "Permission denied" aldı. Root'un `authorized_keys`'indeki
  anahtar sonraki yükseltme için kaldı, giriş kapalıyken işe yaramıyor.

### Konuk ajanı (K-113'ün güvenlik sorusu)

- **Bulgu:** ajan metadata'dan eklenen HER kullanıcıyı `google-sudoers`'a
  ve `adm,dip,docker,lxd,plugdev,video` gruplarına koyuyor
  (`/etc/default/instance_configs.cfg`). `docker` grubu root'a denk.
  Metadata'ya yazabilen biri zaten root olabilir; bu GCP'nin tasarımı,
  Panely'nin açığı değil.
- **Anlık görüntü:** `panely-client`'ın `authorized_keys` özeti, zorlanmış
  komut satırı, sahip ve kipi, grupları, `60-panely.conf` özeti ve
  `sshd -T -C user=panely-client` çıktısı. Üç durumda karşılaştırıldı:
  1. ilgisiz bir deneme anahtarı eklendi. Pozitif kontrol: ajan onu
     `panely-kurulum`'un dosyasına yazdı;
  2. ajan (`google-guest-agent-manager`) yeniden başlatıldı. Günlükte
     hesapları yeniden işlediği görüldü;
  3. reboot.
- **Üçünde de `panely-client` DEĞİŞMEDİ.** Deneme anahtarı sonra kaldırıldı
  ve ajan onu dosyadan da sildi.
- **ÖLÇÜLMEDİ, bilerek:** `panely-client` metadata'ya eklenirse ne olur.
  Ajan o kullanıcının anahtarlarını yönetmeye ve onu `docker` grubuna
  koymaya başlar; zorlanmış komut sınırı ve yetkisizlik ikisi birden
  kaybolur. Denemek canlı bir yetki yükseltmesi olurdu. README uyarıyor.

### 1 GB RAM'de derleme

Bellek sunucu içinden saniyede bir `/proc/meminfo`'dan kaydedildi.

- **hello-world** (busybox): 22 sn; en düşük `MemAvailable` 429 MiB; swap
  artmadı.
- **portfolio** (Node 22, `npm ci` + derleme + nginx, Hetzner'daki gerçek
  uygulama): 201 sn; en düşük `MemAvailable` 237 MiB; swap 52 → 98 MiB;
  OOM 0.
- **Çekince:** makinede 2 GB swap var. Sonuç "964 MiB RAM + swap ile
  yetti"; swap'sız ölçülmedi.

### HTTPS uçtan uca

- **Ad:** IP'ye kendiliğinden çözülen bir sslip.io adı; kullanıcının
  DNS'ine dokunulmadı.
- **Sertifika:** Let's Encrypt (YE1) HTTP-01 ile alındı.
- **Yanıtlar:** dışarıdan HTTPS 200; HTTP → 308 ile HTTPS'e.

### Reboot

- Makine içten yeniden başlatıldı. Bu reboot'ta da çekirdek değişti
  (6.12.107 → 6.12.111; otomatik güncelleme kurmuş).
- **Ölçüm hatası yakalandı:** reboot komutundan sonra SSH 5 sn'de "geri
  geldi" göründü. Açılış zamanı değişmemişti; makine henüz kapanmamıştı.
  Ölçüm açılış zamanı değişene kadar beklenerek düzeltildi.
- **Zaman çizelgesi (UTC):**
  - komut 19:48:08;
  - çekirdek 19:48:43;
  - panelyd hazır 19:49:27;
  - izleyici rotayı yükledi 19:49:38;
  - ilk dış 200 19:49:41.
  - Kesinti **~94 sn**; ~35 sn'si kapanış.
- **Dış yoklamadaki gürültü:** sonrasında 200'lerin arasına `000`'lar
  serpiştirildi. Kontrol grubu: hiçbir şey olmazken 60 sn'de 28
  yoklamanın 4'ü (%14) `000` döndü. Bu, iş istasyonundan ABD'ye giden
  isteklerde 3 sn'lik yoklama sınırının aşılması; sunucu kesintisi değil.
- **Doğrulandı:**
  - birimler etkin, `--failed` boş, hacim kökü `nosuid,nodev`;
  - watchdog kurulu, zaman aşımı 0, `NRestarts=0`;
  - açılış alarmı açıldı ve 10 sn sonra kendiliğinden kapandı;
  - iki uygulama ayakta, alarm yok.

### Kalıcı değişiklikler (kullanıcının hesabında ve makinesinde)

- **Metadata:** `panely-kurulum` anahtarı (yalnız bu makine). Kullanıcı
  `google-sudoers` ve `docker`'da. Yükseltmelerde root girişini açıp
  kapatmak için gerekli; istenirse kaldırılabilir.
- **Güvenlik duvarı:** `panely-web` kuralı ve makinedeki `panely-web`
  etiketi. Siteler için gerekli.
- **Root'un anahtarı:** `/root/.ssh/authorized_keys`'te iş istasyonunun
  anahtarı. `PermitRootLogin no` iken işe yaramıyor.
- **Makine:** dağıtım Caddy'si kaldırıldı; Docker, Panely, iki uygulama
  (`hello`, `portfolio`) kuruldu.

### Açık kalanlar

- Swap'sız 1 GB'de derleme ölçülmedi.
- arm64 sunucu kurulumu hâlâ hiç yapılmadı.
- **Sudo kipi** (K-113 1b) yazılmadı. Her yükseltmede root girişini elle
  açıp kapatmak gerekiyor. → Aynı gün yazıldı ve ölçüldü, bkz. K-122.

## K-122 — `bootstrap -sudo`: root'a SSH açmadan kurulum ve yükseltme

**Tarih:** 30 Eylül 2026
**Durum:** UYGULANDI ve GCP'de (Debian 13) gerçek bir yükseltmeyle ÖLÇÜLDÜ.

### Neden

Bulut imajlarının çoğu root'a SSH'ı kapalı getiriyor (GCP Debian:
`PermitRootLogin no`, K-121). K-121'de kurulum için sshd politikası elle
açılıp kapatılmıştı; bu her yükseltmede tekrarlanacaktı.

### Tasarım

- **`panely bootstrap -sudo kullanıcı@sunucu`.** Uzak komut SABİT:
  `sudo -n -- bash -c '<aynı betik>'`.
  - İçine kullanıcı girdisi girmiyor; betikler paketin sabitleri.
  - Tırnak `shellQuote` ile atılıyor.
  - `-n`: sudo asla parola sormaz, gerekiyorsa düşer. Parola hiç
    alınmıyor, sırrı görmeme ilkesi korunuyor.
  - `-E` yok: install.sh hazırlık dizinini ortamla değil argümanla
    alıyor.
- **Yetki önkontrolü** 28 MB'lık yüklemeden ÖNCE, kurulumun koşacağı TAM
  biçimle yapılıyor: `sudo -n -- bash -c 'id -u'` çıktısı tam olarak `0`
  olmalı.
  - `sudo -n true` yetmezdi: `bash -c`'ye izin verildiğini ve uid 0'a
    inildiğini göstermez.
  - Hata sudo'nun KENDİ mesajını taşıyor. Genel bir cümle K-120'nin
    hatasını tekrarlardı.
- **Root kipinde de önkontrol var.** Root olmayan bir hedef eskiden 28 MB
  yükleyip ancak install.sh'in ilk satırında düşüyordu. Artık yüklemeden
  önce `-sudo` önerisiyle duruyor.
- **`panely-client` ile kurulum her iki kipte de reddediliyor.** Kullanıcı
  adı verilmeyen hedef ona düşüyordu (`client.DefaultSSHUser`) ve kurulum
  anlaşılmaz biçimde zorlanmış komuta çarpıyordu. O hesaba sudo da
  verilmemeli.
- **Güvenlik çerçevesi:** yetki root anahtarıyla AYNI; sudo'suz root
  olmuyor. Değişen üç şey: sshd politikasına dokunulmuyor, root'a SSH kapalı
  kalıyor, sudo komutu günlüğe yazıyor.

### Test

- **Sahte ssh:** test binary'si kendini ssh yerine çalıştırıyor, çağrıları
  kaydediyor ve senaryoya göre cevap veriyor. Kanıtladığı: argv'nin biçimi
  ve çağrı SIRASI.
- **Sıra testi yanlış sebepten geçemiyor:** sudo'nun parola istediği
  testte `BinaryDir` YOK.
  - Paket önkontrolden önce üretilseydi hata "bulunamadı" olurdu.
  - Gelen, sudo'nun kendi mesajı ("a password is required"). Yani
    önkontrol paket üretiminden ve yüklemeden önce koştu.
- **Tırnak:**
  - Go'da taşınabilir bir POSIX çözücüyle gidiş-dönüş sınanıyor;
    Windows'ta da çalışıyor.
  - Linux'ta gerçek `sh` ile. Ubuntu CI'da `sh` dash; Debian'da useradd'ın
    varsayılan kabuğu `/bin/sh`.
- Önce kırmızı: beş test asıl sebepten düştü (önkontrol yok, sarmalayıcı
  yok, `panely-client` reddi yok).
- **`mutate-bootstrapssh.sh` +7, toplam 16/16:**
  - önkontrol yok;
  - uid denetlenmiyor;
  - sudo'nun mesajı taşınmıyor;
  - betik sudo'suz;
  - `-n` düştü;
  - tırnak kaçırılmıyor;
  - `panely-client` kabul ediliyor.

  Tırnak mutantı ilk yazımda UYGULANAMADI: bash-python kaçışı yanlıştı.
  Kapı ölçümü durdurdu; mutant `chr()` ile yeniden yazıldı.
- **Belge yorumu hatası:** `gofmt`, Go belge yorumundaki `''` dizisini
  tipografik tırnağa çevirdi ve yorum yanlış bilgi verir oldu. Yorum o
  diziyi içermeyecek biçimde yeniden yazıldı.

### Gerçek sunucuda ölçüldü (GCP, Debian 13)

- **Kuru koşu:** kodun ürettiği sudo komutu, hiçbir şey kurmayan küçük bir
  paketle gönderildi. Sahte ssh'ın kanıtlayamadıklarını ölçtü:
  - `uid=0`, `SUDO_USER=panely-kurulum`;
  - hazırlık dizini argümanla geldi;
  - 3 MB rastgele veri sudo'dan bayt bayt eksiksiz geçti;
  - hazırlık dizini temizlendi;
  - giriş kabuğu bash.
- **Gerçek yükseltme:** `v0.1.0-24` → `v0.1.0-26`, `-sudo` ile.
  - **Öncesinde ve sonrasında** `permitrootlogin no`; root denemesi iki
    kez de "Permission denied". Geçici bir sshd dosyası YOK.
  - Önkontrol: "Yetki: parolasız sudo ile root".
  - 17/17 kurulum sonrası kontrol ✓, 980 sn (neredeyse tamamı yükleme).
  - **Sudo günlüğü:** 20:21:00'de `COMMAND=/usr/bin/bash -c 'id -u'`,
    20:21:08'de `COMMAND=/usr/bin/bash -c 'set -e…`. Kurulumun kimin
    adına ve ne zaman koştuğu kayıtlı.
  - **Kesinti 0:** sunucu içinden 0,5 sn'lik 1923 yoklamanın 1923'ü de
    200. Ters vekil değişmedi, yeniden başlatılmadı.
  - Watchdog kurulu, zaman aşımı 0, alarm yok.

### Açık kalanlar

- Sudo için parola isteyen bir hesapla gerçek bir koşu yapılmadı. Hata
  yolu sahte ssh ile sınandı. Kod mesajın metnine bakmıyor, onu olduğu gibi
  taşıyor; ama gerçek sudo'nun o durumda ne yazdığı burada ölçülmedi.
- `requiretty` kullanan eski dağıtımlar ölçülmedi. Önkontrol onları da
  yüklemeden önce durdurmalı (sudo'nun kendi mesajıyla).

## K-123 — Gizli bilgi kasası: tasarım taslağı

**Tarih:** 1 Ekim 2026
**Durum:** CANLIDA (4 Ekim, v0.5.0; anahtar sunucu dışına kaydedildikten
sonra). Yüzey 2581/2600.

README'nin bilinen eksiği: "No secret store. Environment variables are
stored in the daemon's database and are visible to `docker inspect`."

### Bugün değer nerede açıkta (koddan ve canlıdan okundu)

| Yer | Durum |
|---|---|
| panelyd'nin veritabanı | `apps.env_json` sütununda düz JSON; dosya `panely:panely 0600` |
| Yerel yedekler | 24 saatlik `VACUUM INTO` anlık görüntüsü, düz metin, aynı sahip (`0700` dizin) |
| Uzak yedek | `age` açık anahtarıyla şifreli; sunucu kendi yedeğini çözemiyor (K-098) ✅ |
| Denetim zincirleri | yalnız ADLAR (`audit.RedactEnv`) ✅ |
| panelyd → executor RPC | düz metin (`exec.proto` `map<string,string> env`) |
| Konteyner | ortam değişkeni: `docker inspect` (root ya da `docker` grubu), konteynerin içindeki her süreç, çocuk süreçlere miras, hata dökümleri |
| İstemci | CLI yalnız adları basıyor; ama API değerleri de gönderiyor (`app show --json`). İstemci zorlanmış komutlu yetkili operatör, kabul edilebilir. |

### Tehdit modeli: neye karşı?

1. **Disk ve yedek sızıntısı:** sağlayıcı anlık görüntüsü, atılan disk,
   bir yerel yedeğin kopyalanması.
2. **Ele geçirilmiş panelyd:** ağsız ama SSH zorlanmış komutundan
   ulaşılabilir, yetkisiz daemon. Bugün GEÇMİŞ ve gelecek bütün
   değerleri okur.
3. **Konteyner içi sızıntı:** ortam değişkeni çocuk süreçlere geçer,
   hata raporlayıcılar ve `/proc/*/environ` onu döker.
4. **Host root'u ya da `docker` grubu:** kapsam DIŞI. Her şeyi
   okuyabilirler; hiçbir tasarım bunu değiştirmez.

### Seçenekler

**A. Bugünkü hâl + belge.** Maliyet 0; hiçbir tehdidi kapatmaz.

**B. Değerler veritabanında executor'ın anahtarıyla şifreli.**
- **Akış:**
  - panelyd yalnızca AÇIK anahtarı tutuyor ve değeri yazarken `age` ile
    şifreliyor;
  - özel anahtar `/var/lib/panely-exec` altında, root 0600;
  - executor konteyneri kurarken çözüyor.
- **Kapattığı:** (1) tümüyle; veritabanı ve yerel yedekler artık
  şifreli. (2) GEÇMİŞ değerler için.
  - ⚠ (4 Ekim düzeltmesi, ölçüldü) İkisi de yükseltmeden ÖNCEKİ kopyalar
    silinince geçerli. `kadran.db.pre-*` göç kopyaları (yükseltme
    `pre-0009_env_seal`'ı da yazıyor) ve eski saatlik yedekler düz metin
    ve `kadran`'ın: daemon onları okuyabiliyor. GCP provasında dikilen
    değer `pre-0009`'da bulundu. Saatlik yedekler bir günde dönüyor, göç
    kopyaları elle silinmeli.
- **Kapatmadığı:**
  - ele geçirilmiş panelyd YENİ değerleri yazılırken görür; değer
    istemciden panelyd'ye düz metin geliyor;
  - (3) açık kalır.
- **Bedeli:**
  - **ayrıcalıklı yüzey:** şifre çözme executor'a girer (`filippo.io/age`
    + ~40-60 satır). Bütçe 2498/2500 olduğu için bu, gerekçeli bir sınır
    yükseltme kararı demek (betiğin kuralı);
  - **anahtar yönetimi:** anahtar kaybı bütün değerleri kaybettirir.
    Yedeklenmeli; uzak yedek anahtarıyla aynı yere DEĞİL.
  - **göç:** var olan düz değerlerin bir kez şifrelenmesi gerekir.
  - **Davranış değişir:** API değerleri istemciye artık geri veremez
    (`app show --json` yalnız adları gösterir). `app update`'in birleştirmesi
    ise anahtar üzerinden çalıştığı için bozulmaz; bu okundu, ölçülmedi.

**C. Değerler dosya olarak (ortam değişkeni yerine).**
- executor değeri hostta bir tmpfs dizinine
  (`/run/panely-secrets/<uygulama>/<ad>`, root 0700) yazıyor ve konteynere
  salt-okunur bağlıyor (`/run/secrets/<ad>`); dosya konteynerin
  kullanıcısına 0400.
- **Kapattığı:** (3) büyük ölçüde. `docker inspect`'te görünmez,
  çocuklara miras kalmaz. tmpfs olduğu için diske de düşmez.
- **Bedeli:**
  - uygulamanın değeri DOSYADAN okuması gerekir; 12-factor uygulamalar
    ortam değişkeni bekler. O yüzden değişken başına isteğe bağlı olur
    (`-env` yanında `-secret`).
  - executor'a dosya yazma, sahiplik ve temizlik girer: yüzey, yine bütçe
    kararı.
  - reboot sonrası tmpfs boş açılır; executor açılışta yeniden yazmalı.

**D. Dış kasa** (HashiCorp Vault, bulut KMS).
- Tek sunucu ve az bileşen hedefine ters.
- Ağ ister: panelyd'de `IPAddressDeny=any` var.
- Önerilmiyor.

**E. B + C birlikte.** En kapsamlı; iki bütçe kararı birden.

### Öneri

**Önce B**, çünkü kasanın asıl işi bu: veritabanı ve yedekler sızsa da
değerler açılmasın, ele geçirilmiş daemon geçmişi okuyamasın. C, isteyen
uygulamalar için sonraki adım olabilir.

B'yi uygulamadan önce ölçülmesi gerekenler:
- `filippo.io/age`'in executor ikilisine ve yüzey sayımına gerçek etkisi
  (`go list -deps` ile sayılır);
- göçün geri alınabilirliği;
- anahtar kaybı kurtarma yolu.

### Kararlar (kullanıcıda)

1. Hangi seçenek: A, B, C ya da E?
2. B seçilirse ayrıcalıklı yüzey sınırının yükseltilmesi kabul mü? Önce
   gerçek satır etkisi ölçülür, sonra karar.
3. Anahtar yedeği nerede durmalı? Uzak yedek anahtarıyla AYNI yerde
   olmamalı.

### Karar ve ölçüm (3 Ekim)

Kullanıcı: **B**, önce ölç. Atılacak bir çalışma ağacında executor'ın
payına düşen en küçük gerçekçi yol yazıldı (depoya girmedi):

- `-vault-key` bayrağı, açılışta `age.ParseIdentities`;
- `age:` önekli değerler `ContainerCreate`'te çözülüyor, çözülmüş değer
  64 KiB ile sınırlı, anahtar yoksa ya da çözülemezse istek reddediliyor;
- şifresiz değerler olduğu gibi geçiyor (göç dönemi).

| | Bugün | Prototip | Fark |
|---|---|---|---|
| Ayrıcalıklı kod (yorum/boş hariç, `check-exec-surface.sh`) | 2498 | 2568 | **+70** |
| `kadran-exec` (linux/amd64, `-s -w`) | 12 427 426 B | 12 628 130 B | +200 KB (%1,6) |
| Standart dışı paket (`go list -deps`) | 140 | 157 | +17 |

Yeni paketler: `filippo.io/age` v1.3.2, `filippo.io/hpke` v0.4.0,
`golang.org/x/crypto` (chacha20poly1305, curve25519, hkdf, scrypt…).
Üçüncü taraf kod bütçeye sayılmıyor (govulncheck'in işi), ama root
sürecin bağımlılık yüzeyi 17 paket büyüyor.

Sonuç: B, sınırı **~70 satır** aşıyor. Prototip sıkıştırılabilir (yalnız
X25519 kimliği, tek hata yolu) ama 2500'ün altına inmiyor: kalan pay 2
satır. Yani B, gerekçeli bir sınır kararı gerektiriyor (K-040'ın kuralı:
tahmin değil ölçüm, kural sessizce gevşetilmez). Kullanıcı (3 Ekim):
**sınır 2500 → 2600.** `MAX_EXEC_LINES` kasanın kodunu getiren commit'te
değişir, öncesinde değil: ayrı bir commit'te açılan boşluk, gerekçesiz
büyümeyi davet ederdi. Kalan pay ~30 satır.

### Kararlar 3-6 (4 Ekim, kullanıcı)

3. **Anahtar yedeği:** kullanıcının şifre yöneticisinde. Uzak yedek
   anahtarıyla aynı yerde değil.
4. **Kasa zorunlu.** v0.5.0'da düz metin kipi yok. Executor öneksiz
   (şifresiz) değeri reddediyor. `age:` önekinin tek anlamı var.
5. **Geri dönüş:** root olarak çalışan bir çözme betiği. Betik sunucudaki
   anahtarla ve `age` aracıyla değerleri yeniden düz metne çeviriyor, sonra
   v0.4.x kurulabiliyor. Düz kopya saklanmıyor.
6. **Satır sınırı:** kasa 2600'ü aşarsa önce küçültülecek. Anahtar üretimi
   executor'dan çıkıp kurulumda bir kez koşan ayrı bir araca taşınacak.
   Yine aşarsa sınır 2650'ye çekilecek; ölçüm ve gerekçe buraya yazılacak.

### Uygulama tasarımı (4 Ekim)

**Değer kendi yerine bağlı.** Şifrelenen düz metin yalnız değer değil:
`<app_id> NUL <AD> NUL <değer>`. Executor çözdükten sonra uygulama
kimliğinin istekteki uygulamayla, adın haritadaki adla aynı olduğunu
denetliyor; değilse reddediyor. Bağlama olmasaydı ele geçirilmiş bir daemon
eski bir şifreli değeri kopyalayıp açtırabilirdi: A'nın `DB_PASSWORD`'unu
A'nın günlüğe yazdığı bir değişkene ya da kendi uygulamasına koyardı. O
durumda (2) "geçmiş değerler" iddiası çökerdi.

Bağlamanın kapatmadığı: daemon A'yı A'nın şifreli değerleriyle başka bir
imajdan da başlatabilir. İmaj yalnız izinli depolardan derleniyor
(`--allow-repo`, K-056). Liste boşsa daemon her depodan derleyebilir; o
zaman (2) yalnız "imajı sırrı dışarı yazmıyorsa" geçerli. **Depo beyaz
listesi bu garantinin parçası.**

**Göç işareti.** Düz değer `age:` önekinin yokluğundan tanınmıyor: `age:`
ile başlayan gerçek bir eski değer atlanır, sonra executor reddederdi.
Veritabanında tek satırlık bir işaret tutuluyor (`env_seal`: alıcı, zaman).
İşaret yoksa açılışta BÜTÜN değerler şifreleniyor, boş değerler dahil.
İşaret şu durumlarda yok: taze kurulum, eski sürümden yükseltme, eski bir
yedeğin geri yüklenmesi, geri dönüş betiği. Geri dönüş betiği işareti
siliyor; yeniden yükseltme değerleri tekrar şifreliyor. İşaretteki alıcı
yapılandırılan alıcıdan farklıysa daemon açılmıyor. Kayıp anahtarın
yerine sessizce yenisi üretilirse değerler çözülemez olurdu; bu durumda
hata açılışta görünüyor, dağıtımda değil.

Taşımadan sonra `wal_checkpoint(TRUNCATE)` ve `VACUUM` çalışıyor.
`secure_delete` açık. Eski düz metin ne WAL'da ne boş sayfalarda kalıyor;
kabul testi bunu `.db`, `-wal` ve `-shm` dosyalarında grep ile ölçüyor.

**Anahtar yolları bayrak varsayılanı, ExecStart değil.** Executor
`/var/lib/kadran-exec/vault.key` (root 0600), daemon `/etc/kadran/vault.pub`
(root 0644; daemon yazamıyor) okuyor. Birim dosyalarındaki ExecStart
değişmiyor: Hetzner'daki `--allow-repo` drop-in'i ExecStart'ı tümüyle
yeniden yazıyor, yeni bir bayrak orada düşerdi (K-136'nın dersi).

**Executor'ın payı (sayılan kod):**
- yalnız X25519 kimliği;
- şifreli değer base64 çözülmeden önce boyutla sınırlanıyor;
- çözülmüş değer mevcut doğrulamadan geçiyor (NUL, 32 KiB toplam, ad);
- öneksiz değer reddediliyor.

**Anahtar üretimi** kadrand'de değil: kadrand root koşmamalı. Kurulum, root
olarak üretici kodu bir kez çağırıyor. Özel anahtar kurulum çıktısına ve
pakete girmiyor; kurulum yalnız yedekleme komutunu hatırlatıyor.

**API değer döndürmüyor:** `app show --json` yalnız adları gösteriyor.
Kırıcı değişiklik, bu yüzden v0.5.0. İstemciler değerleri okuyup geri
göndermiyor (CLI ve masaüstü okundu); boş dönen değer sessiz silmeye yol
açmıyor.

### Uygulama ve ölçüm (4 Ekim)

**Satır sınırı.** Anahtar üretimi executor'dayken yüzey **2608** ölçüldü
(sınır 2600). Karar 6'nın ilk adımı uygulandı: üretim ayrı bir ikiliye,
`kadran-vault`'a taşındı. O ikili yalnız kurulumda, root olarak, daemon'dan
hiçbir girdi almadan koşuyor. Yüzey **2581**'e indi; 2650'ye gerek kalmadı.
Executor'ın payı: anahtarı okuma (yalnız X25519, kip 0600), base64'ten önce
boyut sınırı, çözme, bağ denetimi ve bağlantı.

**Daemon boyutu açmadan ölçüyor.** Güncelleme birleşik tanımı doğruluyor;
var olan değerler mühürlü olduğu için boyutları `vault.PlainLen` ile
şifreli metinden hesaplanıyor. age'in tek X25519 alıcılı ek boyutu ölçüldü:
bir parçada 200 bayt, her ek 64 KiB'lık parçada +16 (0'dan 130 KiB'a kadar
denendi). Mühürlü metni doğrudan ölçmek sınırı ~1,4 kat erken doldururdu:
24 KiB'lık değeri olan bir uygulama hiçbir değişken ekleyemezdi (test).

**Göçte VACUUM şart, ölçüldü.** İlk kabul testi yalnız mühürlenen değerleri
arıyordu ve VACUUM'suz mutant yeşil kaldı: büyüyen mühürlü değer boşalan
sayfaları hemen yeniden kullanıyor. Gerçek açık silinmiş uygulamalarda:
satır gidiyor, taşma sayfaları içerikleriyle boş listede kalıyor
(`secure_delete` kapalı, ölçüldü). 30 parçalı bir sırla: VACUUM'suz **17**
parça dosyada kaldı, VACUUM'la **0**. WAL'ı kesen checkpoint de gerekli
(mutantı yakalandı); VACUUM'dan önceki ikinci bir checkpoint gerekmiyordu,
ölçülüp kaldırıldı.

**Sınama:**
- executor 14 test: düz değer reddi; başka uygulamaya/ada taşınan değer;
  önek çakışmaları (`blog`/`blog2`, `A`/`AB`); yanlış anahtar; scrypt
  alıcısı; çözmeden önce boyut; açılan değerde NUL ve toplam; meşru en büyük
  istek; anahtar dosyası.
- depo 6 test, kabul testi dahil: düz metin `.db`/`-wal`/`-shm`'de önce var,
  sonra yok.
- geri dönüş betiği gerçek `sqlite3` ve `age` ile 4 test: boş, satır sonlu,
  tırnaklı, Türkçe ve tekrar eden (od -v) değerler birebir döndü, sonra
  yeniden mühürlendi; yanlış anahtar, düşmanca ad ve taşınmış değer
  veritabanına dokunmadan durdu.
- `mutate-kasa.sh` 26 mutant. Her biri kendi testiyle yakalanıyor.

**Kalan düz kopyalar (dürüst liste):**
- yükseltmeden önceki saatlik yerel yedekler (24 saat içinde dönüyor);
- uzak yedekler (uzak yedek anahtarıyla şifreli) kova yaşam döngüsü
  silene kadar;
- `kadran.db.pre-*` göç kopyaları. Yükseltme mühürlemeden önce
  `pre-0009_env_seal`'ı yazıyor. Bunlar ancak sonraki göçler yenilerini
  ekleyince budanıyor; elle silinmeli. Hetzner'da bugün pre-0006, pre-0007 ve
  pre-0008 var;
- çalışan konteynerin ortamı (`docker inspect`, konteynerdeki her süreç):
  C'nin işi.

**GCP provası (4 Ekim, Debian 13, dalın rc1 derlemesi):**

| Adım | Ölçülen |
|---|---|
| v0.4.1'de `hello`'ya benzersiz bir değer ve boş bir değer | düz değer WAL'da 1 kez (kontrol) |
| rc1'e `bootstrap -sudo` | 19/19 kontrol, "YENİ KASA ANAHTARI" uyarısı; özel anahtar çıktıda 0 kez |
| açılış | `kasa açık … muhurlenen_deger=2`; executor ve `vault.pub` aynı alıcı |
| veritabanı dosyaları | `.db`, `-wal`, `-shm`'de 0; `kadran.db.pre-0009_env_seal`'da 1 (beklenen düz kopya) |
| `deploy hello` | r3; konteynerde değer AÇILMIŞ, boş değer boş |
| `app show -json` | adlar var, değerler boş |
| `apt install sqlite3 age` (3.46.1, 1.2.1), `kadran-kasa-coz.sh` | 2 değer düz metne döndü, işaret silindi, önce yedek |
| v0.4.1'e `bootstrap` | 17/17; `app show -json` değeri düz gösteriyor; `deploy` r4, konteynerde değer |
| rc1'e yeniden | 19/19, aynı anahtar (uyarı yok), `muhurlenen_deger=2`, dosyalarda 0; `deploy` r5, konteynerde değer |

Site provanın her adımında 200 döndü; seçimli zamanlayıcılar kapalı kaldı.

### Güvenlik incelemesi (4 Ekim, birleştirmeden önce)

Bağımsız bir inceleme dalın farkını okudu. Executor'ın açma yolunda,
anahtar üretiminde ve açık anahtar dosyasında sömürülebilir bir şey
bulmadı: bağ, ad ve uygulama desenleri yüzünden çakışamıyor; hata ve
günlük yalnız ad taşıyor; boyutlar çözmeden önce sınırlı. Bulduğu altı
sorun ve yapılan:

| # | Önem | Sorun | Yapılan |
|---|---|---|---|
| 1 | YÜKSEK | Geri dönüş betiği root olarak daemon'un dizininde `VACUUM INTO` ve `chmod` çalıştırıyordu; ikisi de sembolik bağ izliyor. Ele geçirilmiş daemon önceden bağ koyup root'a seçtiği yere veritabanı yazdırabilirdi (inceleme bunu aynı SQLite ile root olarak denedi). | sqlite3 artık `kadran` olarak koşuyor; root yalnız anahtarla çözüyor ve SQL'i kendi geçici dosyasından standart girdiye veriyor. `umask 077`. |
| 2 | ORTA | sqlite3 hatadan sonra devam ediyordu: bir UPDATE düşse de işaret siliniyor, değerler mühürlü kalıyordu. | `-bail`, `busy_timeout`; sonuç ölçülüyor (mühürlü değer kalmadı mı, işaret gitti mi). Test: daemon'un koyduğu bir tetikleyici UPDATE'i düşürüyor, işaret ve değerler yerinde. |
| 3 | ORTA | İşaret temizlikten önce yazılıyordu: arada çökülürse temizlik hiç tekrarlanmıyordu. Checkpoint'in "meşgul" sonucu okunmuyordu. Geri dönüşsüz eski sürümün yazdığı düz değer işaret altında düz kalıyordu. | `scrubbed_at` sütunu (göç 0009 yayımlanmadığı için yerinde değişti); temizlik ancak VACUUM ve checkpoint bitince yazılıyor, eksikse açılış tekrarlıyor; checkpoint sonucu okunuyor; işaret altındaki düz değerler mühürleniyor. İki test. |
| 4 | ORTA | `kadran.db.pre-*` göç kopyaları düz ve daemon'un. | Kurulum her seferinde listeliyor ve silme komutunu basıyor. Otomatik silinmiyor: geri alma yolu olabilirler (kullanıcının kararı). |
| 5 | ORTA | `--allow-repo` boşken (varsayılan) ele geçirilmiş daemon kendi seçtiği imajı bir uygulama olarak başlatıp değerlerini günlüğe yazdırabilir. | Kurulum uyarıyor. Hetzner'da liste tanımlı. |
| 6 | DÜŞÜK | 13. kontrol dosyanın iznine bakıyor, dizinin yazılabilirliğine değil. | `/etc/kadran`'a kadran'ın yazamadığı da sınanıyor. |

GCP'de rc1 eski 0009'u (sütunsuz) uygulamıştı. İkinci provada sunucu
Hetzner'in durumuna getirildi; göç yeni hâliyle sıfırdan uygulandı.

**İkinci GCP provası (4 Ekim, inceleme düzeltmeleriyle, rc2):** Hetzner'da
izlenecek sıra birebir denendi.

| Adım | Ölçülen |
|---|---|
| rc1'li sunucuda yeni `kadran-kasa-coz.sh`, gerçek root | root değilken ve kadrand açıkken reddetti; durdurunca 2 değer düz, yedek `999:988` (kadran'ın, root'un değil); ikinci koşu "işaret yok". Çıktıya `PRAGMA busy_timeout`'un sonucu ("5000") karışıyordu: yazma adımının standart çıktısı artık atılıyor, test çıktıyı üç satırla sınıyor |
| v0.4.1'e `bootstrap` | 17/17; `app show -json` değeri düz |
| Hetzner'e benzetme | `env_seal` tablosu, göç 0009 kaydı ve `pre-0009` silindi; rc1 anahtarı sunucudan kaldırıldı |
| önce anahtar: yalnız `kadran-vault -key …` | anahtar 600 root, alıcı basıldı; ikinci koşu aynı alıcı; `kadran` okuyamıyor |
| rc2'ye `bootstrap -sudo` | 19/19; "YENİ KASA ANAHTARI" yok; `pre-0009_env_seal` silme komutuyla listelendi; `--allow-repo` tanımlı, uyarı yok |
| açılış | `muhurlenen_deger=2`; `vault.pub`, `env_seal.recipient`, kadrand ve kadran-exec günlükleri ve anahtardan türetilen alıcı TAM aynı; `scrubbed_at` dolu; değer `.db`, `-wal`, `-shm`'de 0, `pre-0009`'da 1 |
| `deploy hello`, yeni anahtarla ilk konteyner | r6; değer açılmış, boş değer boş |
| kurulu `/usr/local/lib/kadran/kadran-kasa-coz.sh`, yeni şema | 2 değer düz, yedek `999:988` |
| rc2 kadrand yeniden | `muhurlenen_deger=2`, aynı alıcı, temizlendi, dosyalarda 0 |

**Canlı (Hetzner, 4 Ekim 11:40 UTC, v0.5.0 yayın dosyalarıyla):**

| Adım | Ölçülen |
|---|---|
| önce anahtar: yayın paketindeki `kadran-vault` (özeti sunucuda da aynı) | 600 root, 75 bayt; ikinci koşu aynı alıcı; `kadran` okuyamıyor. Kurulum anahtar sunucu dışına kaydedildikten sonra |
| `bootstrap` | 31 sn, 19/19; "YENİ KASA ANAHTARI" yok; ters vekil ikilisi v0.4.1'inkiyle aynı (`1b77b9f9bffd`), yeniden başlamadı |
| yoklama, üç rotalı ad | 225/225 200 (yükseltmeyi kapsayan 85 sn) |
| açılış | `muhurlenen_deger=1` (değeri olan tek uygulama); alıcı beş yerde aynı; temizlendi; uyarı düzeyinde günlük yok |
| düz değer | `.db`, `-wal`, `-shm`'de 0; `pre-0007`, `pre-0008`, `pre-0009`'da 1 (kontrol). `pre-0006` budandı (en fazla üç kopya) |

Sonra, aynı gün:

| Adım | Ölçülen |
|---|---|
| `pre-*` kopyaları | kullanıcı sildi; `kadran.db.pre-*` sayısı 0 |
| değeri olan uygulamayı yeniden dağıtma (canlı anahtarla ilk açılış) | r8; yeni konteynerdeki değerin SHA-256'sı, yükseltmeden önce düz değerle başlamış r7'ninkiyle aynı (değer basılmadan karşılaştırıldı); yoklama 198/198 200 |
| kasa dışı, v0.4.1 sonrası tabanla fark | yalnız beklenenler (dizin zamanları, bildirim imleçleri, `pre-*`); birimler, drop-in'ler, `--allow-repo` ve `authorized_keys` aynı; seçimli betikler v0.5.0'dakiyle aynı (K-138 canlıda çalıştı), üç zamanlayıcı planlı |

Yükseltmeden önceki saatlik yedekler 24 saat, uzak yedekler bucket'ın ömür
kuralı dolana kadar değeri düz taşıyor.

## K-124 — Özel depolardan derleme: tasarım taslağı

**Tarih:** 1 Ekim 2026
**Durum:** ERTELENDİ (3 Ekim, kullanıcı): bugünkü uygulamaların hepsi
herkese açık depo; ihtiyaç doğunca C yolu (aşağıda) uygulanır.

### Bugün (koddan okundu)

- executor, Docker'a uzak bir git bağlamı veriyor:
  `https://<host>/<sahip>/<depo>.git#<40 haneli sha>` (`BuildContextURL`).
  Bağlamı dockerd çekiyor.
- dockerd git'i `HOME=/dev/null` ve `GIT_CONFIG_NOSYSTEM=1` ile
  çalıştırıyor. Hostta duran hiçbir git kimliği kullanılamıyor (ölçüldü,
  K-056'yı çürüten kayıt). Bu yüzden yalnızca herkese açık depolar
  derlenebiliyor.
- Kaynak doğrulaması sıkı: host ve depo izin listesinden geliyor, sha tam
  40 hane, URL'e kullanıcı bilgisi ya da yol enjekte edilemiyor
  (CVE-2026-33748 sınıfı).

### Seçenekler

**A. dockerd'nin ortamına SSH anahtarı** (`GIT_SSH_COMMAND` drop-in'i).
- Docker'ın GENEL yapılandırmasını değiştirir; hosttaki bütün derlemeler
  o anahtarı görür.
- Panely'nin kendi olmayan bir bileşene dokunur.
- Reddedilmeli.

**B. Belirteç URL'de** (`https://x-access-token:<belirteç>@github.com/…`).
- En kısa yol.
- Ama belirteç dockerd'ye, hata mesajlarına ve olası günlüklere düz metin
  girer.
- Bugün URL'e kullanıcı bilgisi koyulamaması bilinçli bir güvenlik
  kararı; bu seçenek onu geri alır. executor'un denetim kayıtları ve
  panelyd'ye dönen hatalar da ayrıca redakte edilmelidir.
- Kırılgan; önerilmiyor.

**C. Kaynağı ayrı bir çekici birim alır, Docker'a tar bağlamı gider.**
- **Çekici birim:**
  - Yeni bir systemd birimi, alarm göndericisi ve uzak yedek deseninde:
    `DynamicUser`, Docker'a erişimi yok, ağı yalnızca izinli git
    hostuna açık.
  - Depo başına bir deploy key ya da belirteç `LoadCredential` ile
    yalnızca o birime veriliyor. panelyd onu hiç görmüyor.
  - Belirli sha'yı sığ bir klonla çekip bir tar üretiyor.
- **executor:** uzak URL yerine o tar'ı yerel bir bağlam olarak
  Docker'a veriyor.
- **Kazanç:**
  - kimlik bilgisi Docker'a, panelyd'ye ve günlüklere hiç girmez;
  - root olan executor yabancı bir depoyu kendisi çekmez.
- **Bedel:**
  - yeni bir birim ve betik;
  - executor'da "tar'dan derle" yolu: ayrıcalıklı yüzey, bütçe kararı;
  - bağlamın boyutu sınırlanmalı (disk doldurma).

**D. BuildKit'in `--ssh` / secret iletimi.**
- BuildKit'in oturum API'sini ister. Bugünkü klasik derleme yolundan
  büyük bir sapma.
- Ayrıcalıklı yüzeye en büyük ekleme.

### Öneri

C. Projede zaten iki kez ölçülerek kurulmuş deseni tekrarlıyor: ayrı,
dar yetkili, kimlik bilgisini `LoadCredential` ile alan birim (K-098,
K-108).

Kimlik bilgisinin depolanması K-123'e bağlı değil. systemd'nin
credential dosyası root 0600 duruyor ve panelyd'nin veritabanına hiç
girmiyor.

### Kararlar (kullanıcıda)

1. Özel depo desteği gerekli mi, yoksa herkese açık depolar yetiyor mu?
2. Gerekliyse C kabul mü? executor'a "tar bağlamından derle" yolunun
   eklenmesi bir yüzey bütçesi kararı demek.
3. Kimlik bilgisi türü: depo başına salt-okunur deploy key (önerilen) ya
   da ince taneli belirteç.

## K-125 — Push ile otomatik dağıtım (webhook / yoklama): tasarım taslağı

**Tarih:** 1 Ekim 2026
**Durum:** TASLAK — kod YOK; seçim kullanıcıda

README'nin yol haritası maddesi: "Webhook receiver, deploy-on-push, cron
manager". README'nin kendi gerekçesi de burada sınır koyuyor: bir
webhook ayrıştırıcısındaki hata, Docker soketini tutan panellerde bütün
hostun ele geçirilmesi demek. Panely'de panelyd Docker'a ulaşamıyor; ama
internete açık yeni bir ayrıştırıcı, şimdiye kadar hiç olmayan bir saldırı
yüzeyi olur. Bugün tek kapı SSH.

### Seçenekler

**A. Gelen webhook alıcısı.**
- Ayrı, yetkisiz bir birim bir unix soketinde dinliyor; Caddy bir yolu
  ona yönlendiriyor.
- GitHub'ın HMAC imzasını gövdeyi ayrıştırmadan ÖNCE doğruluyor; doğruysa
  panelyd'ye "şu uygulamayı dağıt" diyor.
- **Bedel:**
  - internetten erişilen ilk Panely bileşeni;
  - uygulama başına bir HMAC sırrı tutulmalı (K-123'e bağlı);
  - panelyd'de "yalnız dağıtabilen" yeni bir kimlik ve yetki ayrımı
    gerekiyor. Bugün bağlanan her istemci her şeyi yapabiliyor.

**B. Yoklama: dışarıdan hiçbir şey gelmez.**
- Ayrı bir birim; ağı yalnızca izinli git hostuna açık. N dakikada bir
  her uygulamanın dalının ucunu `git ls-remote` ile soruyor.
- Uç değiştiyse panelyd'den dağıtım istiyor.
- **Kazanç:**
  - gelen bağlantı yok; "tek kapı SSH" duruşu korunuyor;
  - herkese açık depo için sır gerekmiyor;
  - özel depoda K-124'ün kimlik bilgisiyle aynı yol kullanılıyor.
- **Bedel:**
  - gecikme, yoklama aralığı kadar;
  - "yalnız dağıtabilen" kimlik bu seçenekte de gerekli;
  - dal ucu her değiştiğinde dağıtım yapıldığı için yanlışlıkla bir
    push'un canlıya gitmesi kolaylaşır. Uygulama başına açık/kapalı
    olmalı ve varsayılanı kapalı.

**C. Panely kodu yok: kullanıcının CI'ı `panely deploy` çalıştırır.**
- GitHub Actions, SSH ile zorlanmış komut üzerinden bağlanıyor.
- **Bedel:** CI'a verilen anahtar bugün TAM yetkili bir istemci anahtarı.
  "Yalnız dağıtabilen" kimlik olmadan önerilemez.

### Ortak ön koşul: yetki ayrımı

Üç seçeneğin üçü de panelyd'de istemci başına yetki ister: "bu kimlik
yalnızca dağıtım yapabilir". Bugün yok. Bu, otomatik dağıtımdan ÖNCE
ayrı bir K kaydı ve testlerle gelmesi gereken iş.

### Öneri

1. Önce yetki ayrımı.
2. Sonra **B (yoklama)**. Gelen saldırı yüzeyi açmadan otomatik dağıtım
   sağlıyor.
3. **A** ancak saniyelik gecikme gerçekten gerekirse ve ayrı bir güvenlik
   incelemesiyle.

### Kararlar (kullanıcıda)

1. Otomatik dağıtım gerekli mi?
2. Gerekliyse A, B ya da C?
3. Yoklama aralığı (B için): 1 dakika mı, 5 dakika mı?

## K-126 — Denetim zincirlerinin çapraz denetimi: tasarım taslağı

**Tarih:** 1 Ekim 2026
**Durum:** C UYGULANDI, v0.4.1 ile yayınlandı (4 Ekim; canlı ölçüm sonda). KARAR
(kullanıcı): **önce C**, B ayrıcalıklı yüzey
kararıyla sonra. C'nin dayandığı kilit artık var ve ölçüldü: R2'de
`kadran-` öneki 30 gün kilitli (K-136, "Canlı göç").

### Sorun (README "Audit log" bölümü)

- İki zincir var, ikisi de ayrı ayrı doğrulanıyor:
  - panelyd'nin zinciri kendi veritabanında;
  - executor'ınki root'a ait bir dizinde. panelyd onu ne okuyabiliyor ne
    değiştirebiliyor (K-100, K-102).
- Ele geçirilmiş bir panelyd kendi zincirini baştan YENİDEN YAZABİLİR:
  - kayıt silebilir;
  - işlemi başka bir istemciye atfedebilir.

  Yeni zincir kendi içinde tutarlı olduğu için `audit verify` iki zinciri
  de "geçerli" bulur.
- Ek bir sınır: executor yalnızca panelyd'yi tanıyor; işlemi hangi SSH
  kimliğinin istediğini bilmiyor.

### Neyi çözebiliriz, neyi çözemeyiz

- **Çözülebilen:** panelyd'nin GEÇMİŞİ sonradan yeniden yazması.
- **Çözülemeyen:** ele geçirilmiş bir panelyd'nin istek ANINDA yalan
  söylemesi. O anda ne dediyse o kaydedilir. Bu, panelyd'nin aracı
  olduğu her tasarımın sınırı.

### Seçenekler

**A. executor her işlemin sonunda kendi kaydının (seq, hash) çiftini
döndürür.**
- panelyd bunu kendi kaydına yazar. `verify`, her executor kaydını
  gösteren bir daemon kaydı arıyor ve hash'in tuttuğunu denetliyor.
- **Yakaladığı:** ayrıcalıklı işlemlere ait daemon kayıtlarının silinmesi
  ya da değiştirilmesi.
- **Yakalamadığı:** executor'a hiç uğramayan işlemler (`app create`, env
  değişikliği, alarmlar).
- **Bedel:** her yanıt mesajına alan eklenir; yüzey az büyür.

**B. Kontrol noktası: panelyd zincirinin ucu executor'ın günlüğüne
yazılır.**
- panelyd, periyodik olarak ve her ayrıcalıklı işlemde kendi zincirinin
  (seq, hash) ucunu yeni bir `Checkpoint` RPC'siyle executor'a bildiriyor.
  executor bunu kendi zincirine kayıt olarak ekliyor.
- `verify`, her kontrol noktasında daemon zincirinin o seq'teki hash'inin
  aynı olduğunu denetliyor.
- **Yakaladığı:** son kontrol noktasına kadar daemon geçmişinin HER türlü
  yeniden yazımı, ayrıcalıksız işlemler dahil.
- **Bedel:** executor'a tek, dar bir RPC (~20-30 satır) ve
  `exec.proto`'ya bir mesaj. İkisi de ayrıcalıklı yüzey: bütçe kararı.
  Yüzey denetçisinin şema kuralları geçerli.

**C. Dış çapa: zincir uçları uzak yedekle birlikte host dışına gider.**
- Uzak yedek birimi zaten R2'ye yüklüyor; uçları ayrı bir dosya olarak
  ekler.
- **Yakaladığı:** host root'u ele geçirse bile son çapaya kadarki geçmişin
  yeniden yazılması. Bunun için bucket'ta sürümleme ya da object lock
  açık olmalı. *(3 Ekim düzeltmesi: "host root'u bile" yalnızca kilit
  süresi içindeki çapalar için doğru; root da daemon da token'ı okuyup
  kilidi dolmuş çapaları silebilir ve sahte yenilerini ekleyebilir.
  Aşağıdaki "Uygulama (C)" bölümüne bakın.)*
- **Bedel:** ayrıcalıklı yüzeye dokunmaz, yalnızca betik. Ama koruması
  bucket ayarına bağlı ve uzak yedek kapalıysa çalışmaz.

### Öneri

**B.** Tek dar bir RPC'yle daemon geçmişinin tamamını kapsıyor ve
README'nin söz verdiği "executor kaydının daemon'a dönmesi" yönünü
genelleştiriyor. C, uzak yedeği açık olanlar için ucuz ve ayrıcalıksız bir
ek katman.

### Kararlar (kullanıcıda)

1. Hangi seçenek: A, B, C ya da B+C?
2. B için yüzey bütçesi: önce gerçek satır etkisi ölçülür, sonra
   gerekçeli karar.
3. Kontrol noktası sıklığı: her ayrıcalıklı işlem ve saatte bir mi?

### Uygulama (C) — 3 Ekim

**Ön koşul ölçüldü:** canlı zincirin 169 kaydı yalnızca API alanlarından
istemcide yeniden hesaplandı: 0 uyuşmaz, uç veritabanından okunanla aynı
(`54b87bf9…`). Yani proto değişmiyor. İlk deneme bütün kayıtları
uyuşmaz buldu: `ListAuditRecordsRequest.after_seq` yorumu "dahil"
diyordu ama sunucu HARİÇ tutuyor (1 verilince ilk kayıt #2); ilk kayıt
atlanınca zincir baştan kaydı. Yorum düzeltildi. O yanlış koşu,
karşılaştırmanın farkı görebildiğinin de kontrolü oldu.

**Akış:**
- **Daemon** (`store.writeAnchor`): her zamanlı yedekten hemen sonra
  `kadran-<damga>.capa` yazıyor (`kadran-capa 1` / `seq N` / `hash <hex>`,
  0600, geçici ad + rename). Uç `VACUUM INTO`'dan SONRA okunuyor; arada
  kayıt eklenmişse çapa bir ileride olur, şart zincirin gerçek bir noktası
  olması. Yazılamazsa yedek başarısız sayılır (alarm). Budama çapayı
  yedeğiyle birlikte siliyor. Çapayı uzak yedek betiğinde `sqlite3` ile
  okumak da seçenekti; GCP'de (taze Debian 13) `sqlite3` YOK, yeni bir
  çalışma bağımlılığı getirmemek için daemon yazıyor.
- **Uzak yedek:** çapaları veritabanı yedeklerinden SONRA, şifrelemeden
  yüklüyor (sır yok; doğrulama özel anahtar istemesin). `kadran-` öneki
  kilit kapsamında. Budama deseni (`.db.age`) onları seçmiyor. Yüklenemezse
  yedek yine gidiyor ama koşu başarısız (alarm).
- **CLI** (`kadran audit verify -anchors <dizin> [-anchors-since <zaman>]`):
  zinciri sayfa sayfa çekip SIFIRDAN hesaplıyor; sunucunun gönderdiği
  `hash`/`prev_hash`'e güvenmiyor. Çapalar katı ayrıştırılıyor (kanonik
  biçim bayt bayt, ad deseni, boyut); bozuk tek dosya bile çıkış 3.
  Çelişen tek çapa ya da çapadan kısa zincir: çıkış 3. Hiç çapa
  denetlenmediyse çıkış 1 (doğrulama değil). Çapası olmayan günler uyarı.
  Dönüşüm (`auditRecordFromProto`) CLI'da: `pbconv` executor'a girdiği
  için ayrıcalıklı yüzeye sayılırdı. Yüzey değişmedi: 2498.

**Tehdit modeli, dürüstçe:**
- Daemon kullanıcısı `rclone.conf`'u okuyabiliyor (640 root:kadran,
  canlıda ölçüldü), uzak yedek de `kadran` olarak koşuyor. Ele geçirilmiş
  bir daemon SAHTE çapa yükleyebilir ve kilidi dolmuş gerçek çapaları
  silebilir. Bu yüzden: herhangi bir çelişki kırmızı (bir çapanın tutması
  yetmez), dosyalar saldırganın girdisi gibi ayrıştırılıyor, eksik günler
  raporlanıyor.
- Kapsam: yalnızca daemon zinciri; executor'ınki çapalanmıyor (B'nin
  işi). Kilit süresi kadar geriye (30 gün) ve en yeni çapaya kadar.
- Veritabanı eski bir yedekten geri yüklenirse zincir çatallanır ve daha
  yeni çapalar çelişir. Bu sahte alarm değil, gerçek bir çatal; kullanıcı
  `-anchors-since` ile açıkça kabul eder.

**Sınama:** `internal/anchor` 11 test (dönen hash alanına güvenmeme,
tutarlı biçimde yeniden yazılmış zincir, kısaltma, çelişen tek çapa, sıfır
çapa, since, eksik günler, katı ayrıştırma); daemon 3 test (uç, boş zincir,
budama); CLI 9 test (sahte sunucu içeriği değiştirip hash alanlarını
bırakıyor → çıkış 3); `check-offsite.sh` 4 senaryo (bayt bayt yükleme,
budamanın dokunmaması, kilitli yüklemede yedeklerin yine gitmesi ve
çıkış≠0). `scripts/mutate-anchor.sh` 14/14 mutant; derleme kapısı bir
mutantı (kullanılmayan import) sahte "yakalandı" saymadan durdurdu.

**Canlı ölçüm (4 Ekim, Hetzner, v0.4.1):**
- Yükseltme 28 sn, 17/17; ters vekil değişmediği için yeniden
  başlamadı. 3 rotalı ad × 39 tur yoklama: 117/117 yanıt 200. Telegram'a
  alarm gitmedi. `authorized_keys` aynı kaldı (2 satır, ikisi de zorlanmış
  komutlu).
- Daemon açılış yedeğinin yanına çapayı yazdı:
  `kadran-20261004T000204Z.capa`, 92 bayt, `kadran:kadran 0600`, `seq 171`.
- ⚠ İlk uzak yedek koşusu çapayı YÜKLEMEDİ: `bootstrap` uzak yedek
  betiğini güncellemiyor (K-138). v0.4.1 betiği elle kuruldu, ikinci koşu:
  `yüklendi kadran-20261004T000204Z.capa (92 bayt, doğrulandı)`,
  başarısız 0.
- Çapa R2'den sunucuda `rclone copy` ile indirildi, iş istasyonuna alındı,
  v0.4.1 CLI ile `kadran audit verify -anchors` çalıştırıldı:

| Girdi | Beklenen | Çıkış | CLI'ın söylediği |
|---|---|---|---|
| R2'deki gerçek çapa | 0 | **0** | "1 çapa denetlendi … bütün çapalar zincirle tutuyor" |
| hash'in ilk hanesi değiştirildi | 3 | **3** | "#171 çapayla çelişiyor — geçmiş sonradan yazılmış" |
| 3. satırı (hash) silinmiş dosya | 3 | **3** | "bozuk çapa: … biçimi tanınmıyor" |
| `seq` 100171 (zincirden uzun) | 3 | **3** | "zincir çapadan kısa (çapa #100171, zincir 171 kayıt)" |

Kontrol grubu, denetimin gerçekten bir şey ölçtüğünü gösteriyor: aynı
dosyanın tek hanesi değişince sonuç 0'dan 3'e dönüyor.

## K-127 — Kaldığı yerden devam eden yükleme, oturumdan ayrılan kurulum

**Tarih:** 1 Ekim 2026
**Durum:** UYGULANDI; gerçek araçlarla (Debian 13 kapsayıcısı, gerçek
`sudo -n`) ölçüldü. Gerçek sunucu ölçümü aşağıda.

### Neden

- 1 Ekim'de v0.2.0 kurulumu için yapılan üç uzun yüklemenin ÜÇÜ de
  "Connection reset by peer" ile koptu: iki kez GCP, bir kez Hetzner. 30
  Eylül'de de bir kez kopmuştu; K-119'da sıkıştırmasız paket de kopmuştu.
- Kopma hattan geliyor, hedeften bağımsız: iki ayrı sağlayıcıda, farklı
  saatlerde.
- Eski akış paketi TEK bir ssh akışıyla gönderip AYNI akışta kuruyordu.
  Her kopma 28 MB'ı baştan göndermek demekti. Yarım kurulum olmuyordu
  (gzip bütünlüğü + `trap`); sunucular her seferinde dokunulmamış çıktı.
  Ama kurulum, hat bir kez bile kopmadan bitmek ZORUNDAYDI.

### Tasarım

Üç ayrı adım; her biri ayrı ssh bağlantısı, ayrı yeniden deneme:

1. **Yükleme.**
   - Paket, bağlanan kullanıcının KENDİ dizinine yazılıyor:
     `~/.panely-upload` (0700). Dosyanın adı paketin sha256'sı.
   - Kopmadan sonra sunucudaki boyut sorulup yalnızca eksik kısım
     gönderiliyor.
   - Yazma AÇIK OFSETLE: `dd seek=<ofset> oflag=seek_bytes conv=notrunc`.
     Ekleme (`>>`) değil. 1 Ekim'de iki sunucuda da ölü oturumların
     süreçleri dakikalarca yaşadı. Böyle bir süreç sonradan yazsa da aynı
     baytları aynı yere yazar; dosyayı kısaltamaz, kaydıramaz.
   - Paket artık belirlenimci: sabit dosya zamanı, sıralı birimler. Aynı
     dosyalar → aynı sha → yarım yükleme yalnızca AYNI pakete devam eder.
   - Bir günden eski artıklar bir sonraki koşuda siliniyor.
2. **Başlatma** (sudo kipinde YALNIZCA bu adım ve yetki denetimi sudo
   altında):
   - `flock -n`: aynı anda tek kurulum. Kilit tutuluyorsa ve AYNI paketin
     bitmemiş günlüğü varsa "zaten sürüyor" (önceki başlatma kopmuş ama
     kurulumu başlatmış) → izlemeye geçiliyor. Yoksa "başka bir kurulum
     sürüyor" → hata.
   - Dosya paket boyutuna kesiliyor (`truncate -c`), sha256 denetleniyor.
     Tutmazsa dosya siliniyor ve istemci BİR KEZ baştan yüklüyor.
   - Kurulum `setsid` ile oturumdan ayrılıyor; çıktısı `<sha>.log`'a.
     Kilidi (fd 9) bitene kadar tutuyor ama alt süreçlerine geçirmiyor
     (`9>&-`): arkada kalan bir süreç kilidi sonsuza dek tutmasın.
   - Bitiş kodu `<sha>.done`'a önce geçici dosyaya yazılıp taşınıyor:
     izleme yarım (boş) bir işaret okumasın.
   - `umask 022`: sudo kipinde günlüğü ve kilidi root yazıyor, izleyen
     yetkisiz kullanıcı okuyor. Dizin 0700, başkası göremiyor.
3. **İzleme.**
   - İstemci günlüğü kaldığı bayttan izliyor. Kopunca aynı bayttan
     yeniden bağlanıyor: günlük ne tekrar ne eksik.
   - Bitiş kodunu işaret dosyasından okuyor.
   - **Ölen kurulum:** kilit boşaldığı hâlde işaret yoksa kurulum süreci
     ölmüş demektir (ör. 1 GB'lık e2-micro'da bellek yetmedi). İzleme bunu
     söylüyor; sonsuza dek beklemiyor.

Ortak kurallar:
- Uzak betikler SABİT; değişkenler (sha, dizin, ofset, boyut) argüman.
  Sunucunun bildirdiği dizin ayrıca sınırlanıyor (mutlak, boşluksuz,
  tırnaksız, `..` yok).
- Yalnızca ssh'ın KENDİ hatası (255) yeniden deneniyor. Özet uyuşmazlığı,
  disk dolması, kurulum hatası gerçek sonuç; tekrar denemek aynısını
  üretir.
- Adım başına 6 deneme (5 kopma tolere), artan bekleme.
- `ServerAliveInterval=15`, `ServerAliveCountMax=4`: RST'siz ölen bağlantı
  (ör. NAT zaman aşımı) ssh'ı sonsuza dek bekletirdi ve yeniden bağlanma
  hiç tetiklenmezdi. İzleme uzun süre sessiz kalabildiği için şart.

**Güvenlik çerçevesi:** sudo kipinde root, kullanıcının dizinindeki
dosyalarla çalışıyor (paket, günlük, kilit). Kullanıcı o dosyaları
değiştirebilir; ama o kullanıcı zaten parolasız sudo'lu, yani root'a
denk. Burada yeni bir yetki sınırı yok. Dizin 0700, başka kullanıcılar
erişemiyor.

### Bulunan hatalar

- **Deneme sayımı bir eksikti (önce kırmızı test).** Başarılı yazmayı
  doğrulayan tur da bir deneme sayılıyordu. 5 kopmadan sonra TAMAMLANAN
  yükleme "bağlantı sürekli kopuyor" diye reddediliyordu. Artık yalnızca
  kopmalar sayılıyor; başarılı yazmadan sonra dosya hâlâ eksikse sonsuz
  döngü yerine duruluyor.
- **Uzun artık sahte hata üretiyordu.** Sunucudaki dosya paketten uzunsa
  her tur baştan yazıyor ve 6 turdan sonra yine "bağlantı sürekli
  kopuyor" diyordu. Artık uzun dosya "tamam" sayılıp başlatmada kesiliyor
  ve özet denetleniyor.
- **Test tamponu veriyi siliyordu (yalnız testte).** Gerçek-betik testinin
  ilk koşusu izlemenin hiçbir şey basmadığını gösterdi. Betik elle
  koşturulunca çalışıyordu. Sebep: test, stdout ve stderr için AYNI
  `bytes.Buffer`'ı verdi. exec.Cmd ikisini ayrı goroutine'lerle
  kopyalıyor ve `Buffer.ReadFrom` öbürünün yazdığını eziyor. Üretimde
  CLI dosya (`os.Stdout`/`os.Stderr`) veriyor, bu yol yok. Test kilitli
  bir tampona geçti.
- **Yorum yanlış mekanizma iddia ediyordu.** `truncate -c` için "olmasa
  root'a ait dosya sonraki yüklemeyi engellerdi" yazmıştım. Yanlış: özet
  tutmayınca dosya zaten siliniyor. Yorum düzeltildi.

### Test

- **Sahte ssh (protokol):** test binary'si sunucuyu taklit ediyor; uzak
  komutu POSIX kelimelerine ayırıp hangi betiğin çağrıldığını tanıyor.
  Dizin ve çalıştırıcı argümanlarını da denetliyor. Senaryolar:
  - tek kopma → doğru ofsetten devam;
  - 5 kopma → başarı; sürekli kopma → 6 denemede vazgeçme, başlatma YOK;
  - uzun artık → yeniden yazılmıyor;
  - bozuk artık → bir kez yeniden yükleme; hep bozuk → hata, izleme YOK;
  - izleme kopması → doğru bayttan devam, günlük bir kez;
  - kurulum hatası → çıkış kodu taşınıyor;
  - "zaten sürüyor" → izleme; "başka kurulum" → hata;
  - ölen kurulum → günlüğün yeriyle hata;
  - başarılı ama eksik yazma → döngü değil hata;
  - beklenmedik dizin → hiçbir şey yazılmıyor.
- **Gerçek araçlar (Linux):** ssh yerine son argümanı `sh -c` ile koşturan
  bir ara betik. Tırnaklar gerçek dash'ten, betikler gerçek dd, flock,
  setsid, sha256sum, truncate ve tar'dan geçiyor. install.sh zararsız bir
  test betiği. Ölçülenler:
  - başlatma, kurulum SÜRERKEN dönüyor (arkadaki süreç ssh borusunu
    tutsaydı beklerdi);
  - devam blok katı olmayan ofsette (100 001) doğru;
  - ölü oturumun gecikmiş yazması dosyayı kısaltmıyor;
  - bozuk paket gerçek sha256sum ile reddediliyor;
  - kilit "bizim" ile "başkası"nı ayırıyor ve pakete dokunmuyor;
  - kurulumun 5 sn yaşayan alt süreci kilidi tutmuyor;
  - `kill -9` ile öldürülen kurulum "bitiş işareti bırakmadan" bildiriliyor.
  - **Sudo:** gerçek `sudo -n`, kullanıcının umask'ı KASTEN 077. Günlüğün
    sahibi uid 0; yetkisiz izleme onu okuyor.
- Koşuldu: Debian 13 kapsayıcısında (GCP ile aynı sürüm), parolasız
  sudo'lu YETKİSİZ bir kullanıcıyla, deponun bütün bootstrap testleri.
  CI'da Linux runner'larında `PANELY_TEST_REAL_SUDO=1` ile; değişken set
  iken test atlanmıyor.
- **`mutate-bootstrapssh.sh` +20, toplam 36/36.** Debian 13
  kapsayıcısında, parolasız sudo'lu yetkisiz kullanıcıyla, CI'daki gibi
  koşuldu.
  - Yükleme: devam yok, `conv=notrunc`, `seek_bytes`, özet, deneme sayımı,
    eksik yazma, sınırsız yeniden yükleme, kopma dışı sonucun yeniden
    denenmesi, dizin doğrulaması.
  - Kurulum: kilit, başkasının kurulumu, `9>&-`, izleme ofseti, ölen
    kurulum, umask, başlatmanın sudo'suz koşması, `sudo -n`,
    `ServerAliveInterval`.
  - Paket: birim sırası, dosya zamanı.
  - Gerçek-betik testlerinin yakaladığı mutantlar Windows'ta yeşil kalır;
    CI'da betik Linux'ta ve `PANELY_TEST_REAL_SUDO=1` ile koşuyor.
- **umask mutantı: yerelde yakalandı, CI'da KAÇTI.** "Debian 13
  kapsayıcısında sudo testi yakalıyor" diye yazmıştım; CI'daki Ubuntu
  runner'ında yeşil kaldı. Sebep ölçüldü (umask 077'li kullanıcı,
  `sudo -n sh -c umask`):
  - Ubuntu 24.04: `0022`. `pam_umask` + `login.defs` `UMASK 022` sudo'nun
    umask'ını sıfırlıyor.
  - Debian 13: `0077`. `login.defs`'te UMASK yok, kullanıcınınki aynen
    geçiyor.

  Yani `umask 022` satırı GCP'nin dağıtımında GEREKLİ, ama sudo testi
  onu yalnızca bazı dağıtımlarda görebiliyor. Test ortamdan bağımsız
  yapıldı: sudo'suz gerçek-betik testi de umask 077 ile koşuyor ve
  günlükle kilidin grup/diğerlerine okunur olduğunu doğrudan denetliyor.
  Mutant şimdi Ubuntu'da da düşüyor ("kipi -rw-------"). Ders: bir
  testin bir ortamda yakaladığı, başka bir ortamda yakalayacağının
  kanıtı değil; CI'ın ortamı ayrıca ölçülmeli.
- **Betiğin kendisinde iki kusur bulundu:**
  - `conv=notrunc` mutantı ilk koşuda YEŞİL kaldı. Sebep test değildi:
    aranan metin dosyada İKİ kez geçiyordu (biri yorumda) ve
    `replace(…,1)` İLKİNİ, yani yorumu değiştirdi. Kod hiç mutasyona
    uğramadan ölçüldü. Betik artık TAM BİR eşleşme şart koşuyor; mutant
    düzeltilince doğru testten doğru sebeple düştü ("paket boyutu 70000").
    Aynı sınıfın diğer 19 betikte taranması ayrı bir iş.
  - "Sınırsız yeniden yükleme" mutantı derlenmiyordu; derleme kapısı
    durdurdu (K-096), mutant derlenir biçimde yeniden yazıldı.
  - Betik artık önce tabanın YEŞİL olduğunu denetliyor: kırmızı taban
    her mutantı "yakalandı" gösterirdi. Sonsuz döngüye sokan mutantlar
    `-timeout` ile düşüyor.

### Gerçek sunucuda ölçüldü (GCP, Debian 13, `-sudo`, 1 Ekim gece)

v0.2.0 yayın dosyalarından (etiketten iki derleme, SHA256SUMS aynı),
yayın notlarındaki yolla kuruldu. Kopmalar KASITLI üretildi: kurulum
kullanıcısıyla koşan bir bekçi, ilgili sürecin sshd oturum atasını
(`sshd-session`, OpenSSH 10.0) öldürdü. Bu, hattın kopmasıyla aynı şeyi
yapıyor: istemcinin bağlantısı sunucu tarafında kapanıyor.

- **logind:** `KillUserProcesses=false`; `logind.conf`'ta tanım yok
  (varsayılan).
- **İzleme kesildi** (1. kurulum, 45 sn):
  - Bekçi izleme sürecini 21:09:32'de gördü, 8 sn sonra oturumu öldürdü.
  - İstemci: "Connection to … closed by remote host", ardından
    "Bağlantı koptu (kurulumu izleme, deneme 1/6)".
  - Kurulum etkilenmedi: işaret `0`, 17/17 ✓.
  - **Bayt bayt:** sunucudaki 1867 baytlık günlük, istemcinin çıktısında
    araya giren iki satır çıkarılınca TAM BİR KEZ ve aynen duruyor.
    Kopma günlüğün 576. baytındaydı; izleme oradan sürdü.
  - Başlatma bağlantısı kurulumdan ÖNCE kapandı ve kurulum sürdü. Bu,
    bu sunucuda oturumdan ayrılmanın sshd/logind altında da işlediğini
    gösteriyor.
- **Yükleme kesildi** (2. kurulum, aynı paket, 40 sn):
  - İstemci: "Connection reset by peer". Bu, 1 Ekim'de üç kez görülen
    gerçek hatanın aynı metni.
  - Ardından "Yükleme kaldığı yerden sürüyor: 10.4 MiB/28.3 MiB", özet
    tuttu, 17/17 ✓.
  - **Ölü oturumun gecikmiş yazması GERÇEKTEN oldu:** öldürmeden hemen
    önce yarım dosya 10 846 208 bayt; 2 sn sonra 10 911 744. Aradaki
    fark tam bir `dd` bloğu (65 536), yani oturum öldükten SONRA yazıldı.
    Açık ofsetle yazma tasarlandığı gibi bunu zararsız kıldı ve özet
    tuttu. Ekleme (`>>`) kullanılsaydı bu blok dosyanın sonuna ikinci
    kez eklenirdi.
- **İki kurulumda da:**
  - kesinti yoklaması (sunucu içinden, 0,5 sn): 148/148 ve 212/212 `200`;
  - `/tmp/panely-bootstrap.*` artığı yok, kalan `dd` yok;
  - başarıda yarım paket silindi;
  - günlük, işaret ve kilit `root:root 0644`, dizin `0700`;
  - panelyd `v0.2.0 (e9f5a17a40ab)`, watchdog 1 dk, 0 yeniden başlatma.
- **Ölçülmeyen:** kendiliğinden bir hat kopması. Bu gece hat hızlıydı,
  28 MiB ~25 sn'de gitti. Kopma kasıtlı üretildi.

### Canlıda (Hetzner, Ubuntu 24.04, `root@`, 1 Ekim 21:31 UTC)

v0.1.0-19'dan v0.2.0'a, aynı yayın dosyalarından:
- Önce `panely backup create`. Geri dönüş ağacının ikilileri, canlıda
  çalışanlarla md5 olarak aynı çıktı.
- 28 sn, kopma yok, 17/17 ✓.
- Çalışan üç ikilinin `/proc/<pid>/exe` sha256'sı sunucu tar'ındakilerle
  aynı.
- Ters vekil değişmedi ve yeniden başlatılmadı (30 Eylül'den beri ayakta).
- Watchdog açık; 3 uygulamanın rotası uzlaştırıldı.
- Sunucu içi yoklama 154/154 `200`; artık yok. Root kipinde yükleme
  dizini `/root/.panely-upload`.

Ardından yayın açıldı. GitHub'dan geri indirilen 7 dosyanın hepsi
`sha256sum -c` ile doğrulandı.

### Açık kalanlar

- `KillUserProcesses=yes` olan bir sunucu ölçülmedi. Orada kurulum
  başlatma oturumuyla birlikte öldürülebilir. İzleme bunu "bitiş işareti
  bırakmadan sona erdi" diye bildirir, sessizce asılı kalmaz; ama kurulum
  yapılmamış olur.
- İşaretin atomik yazımı (geçici dosya + `mv`) bir yarışı kapatıyor; yarış
  belirlenimci olarak üretilemediği için mutasyonla sınanmadı.

## K-128 — Alan adı önkontrolü

**Tarih:** 1 Ekim 2026 (taslak), 2 Ekim 2026 (A uygulandı)
**Durum:** A ve B UYGULANDI, gerçek çözücü ve gerçek alan adlarıyla
ölçüldü (aşağıda "Uygulandı"). C yapılmadı.

Kaynak: Coolify'ın `CheckDomainDns` eylemi (1 Ekim'de okundu, HEAD
`0ed423a`). Fikir alınıyor, kod değil (Apache-2.0, bkz. kopya kararı).

### Bugün ne oluyor

- `app create -domain` / `app update -domain` alan adını yalnız SÖZDİZİMİ
  olarak doğruluyor (`validateDomain`: uzunluk, şema/port/yol yok).
- Alan adı sunucuyu göstermiyorsa ya da 80/443 kapalıysa (GCP'de K-121'de
  ilk başta öyleydi) komut BAŞARILI dönüyor. Sertifika alınamıyor ve bunu
  kullanıcıya söyleyen bir şey yok.
- **Caddy'nin davranışı (belgesinden okundu, sunucuda ÖLÇÜLMEDİ):**
  - başarısız sertifika denemesinden sonra önce bir kez yeniden deniyor,
    sonra diğer doğrulama türüne, sonra diğer sağlayıcıya (ZeroSSL)
    geçiyor;
  - sonra üstel olarak bekliyor: denemeler arası **en çok 1 gün**,
    **30 güne kadar**;
  - yeniden denemelerde Let's Encrypt'in **test ortamına** geçiyor ki
    sınırlara takılmasın.
- **Let's Encrypt sınırı (belgesinden):** hesap ve alan adı başına saatte
  5 doğrulama hatası; 12 dakikada bir hak geri geliyor.

**Asıl sorun hız sınırı DEĞİL** (Caddy onu test ortamıyla yumuşatıyor).
Asıl sorun: kullanıcı DNS'i ya da güvenlik duvarını düzeltince sertifika
hemen gelmiyor. Caddy bir sonraki denemeyi bekliyor ve bu bekleme 1 güne
kadar uzayabiliyor. Kullanıcı "düzelttim, neden HTTPS yok?" diye kalıyor.
Ayrıca hiçbir komut sorunun ne olduğunu söylemiyor.

### Kısıt: denetimi kim yapacak

- **panelyd YAPAMAZ:** `IPAddressDeny=any`, DNS dahil ağa çıkamıyor
  (K-107'de birimlerin DNS'i ayrıca açılmak zorunda kalmıştı). Ona ağ
  açmak, ele geçirilmiş daemon'a dışarı sızma yolu verir.
- **CLI yapabilir:** kullanıcının makinesinde koşuyor, ağı var, ve
  sunucunun genel adresini SSH hedefinden biliyor.
- **Sunucu kendi genel IP'sini bilemeyebilir:** GCP'de arayüzde özel
  adres var, genel adres NAT'ta (K-121). Yani "sunucu kendi adresine
  baksın" yolu güvenilir değil.

### Seçenekler

**A. CLI'da DNS önkontrolü (sunucuya kod yok).**
- `-domain` verilince, RPC'den ÖNCE alan adının A ve AAAA kayıtları
  çözülüyor ve SSH hedefinin adresleriyle karşılaştırılıyor.
- Sonuç üç sınıf:
  - **eşleşiyor** → devam;
  - **açıkça yanlış** (A kaydı var ve hiçbiri sunucu değil, ya da HİÇ
    kayıt yok) → durur, bulunan adresleri ve beklenen adresi yazar;
    `-skip-dns-check` ile geçilebilir;
  - **belirsiz** → uyarır, devam eder:
    - SSH hedefi özel/CGNAT/Tailscale adresi (10/8, 172.16/12,
      192.168/16, 100.64/10): genel adres bilinmiyor;
    - adresler bir vekilin olabilir (ör. Cloudflare);
    - yerel hedef (sunucunun üstündeki CLI): genel adres bilinmiyor.
- **Klasik tuzak, ayrıca yakalanıyor:** A doğru ama AAAA BAŞKA bir yeri
  gösteriyor (kayıt firmasının park sayfası). Let's Encrypt IPv6'yı
  tercih edebildiği için doğrulama düşer. A eşleşse de uyarılır.
- Bedel: küçük. Sunucuya, ayrıcalıklı bütçeye, saldırı yüzeyine dokunmaz.
- Sınır: DNS'i ölçer, 80/443'ün açık olduğunu ÖLÇMEZ.

**B. Sonradan tanı komutu: `panely domain check <app>` (CLI).**
- Kullanıcının makinesinden: DNS (A/AAAA), 80 ve 443'e TCP bağlantısı,
  443'te TLS el sıkışması: sertifika bu alan adını kapsıyor mu, kim
  vermiş, ne zaman bitiyor.
- 80/443 kapalı güvenlik duvarını yakalar (K-121'deki durum).
- "Sertifika neden yok" sorusuna cevap. A ile aynı kodu paylaşır.
- Bedel: küçük, yine yalnız CLI.

**C. Uçtan uca HTTP denetimi (sunucu değişikliği).**
- CLI rastgele bir belirteç üretir; panelyd Caddy'ye o belirteci 80'de
  sunan geçici bir rota ekler; CLI `http://<alan adı>/...` adresinden
  onu okur.
- Gerçekten bu sunucuya ulaşıldığını kanıtlar. Vekil ve NAT arkasında da
  çalışır, güvenlik duvarını da kapsar.
- **Bedel ve risk:**
  - yeni bir API ve geçici Caddy rotası;
  - Caddy'nin 80'deki kendi sunucusu (K-058: `:80`'i Caddy kendisi
    kuruyor) ile nasıl birleşeceği ÖLÇÜLMELİ;
  - ana makine eşleştiricisi olan rota Caddy'ye o ad için sertifika
    ALDIRIR. Yani yanlış yazılırsa önlemeye çalıştığı şeyi tetikler.

### Öneri

1. **A + B birlikte**, yalnız CLI'da. Sunucu kodu yok, yüzey büyümüyor.
   Sertifika sorunlarının çoğunu (DNS, AAAA tuzağı, kapalı port)
   yakalıyorlar ve sebebi adıyla söylüyorlar.
2. **C** yalnız A+B'nin yakalamadığı gerçek bir vaka görülürse.

### Test planı (A+B seçilirse)

- Çözücü bir arayüz arkasında; sahte çözücüyle her sınıf için tablo
  testi: eşleşen, yanlış A, kayıt yok, yanlış AAAA, özel SSH adresi,
  yerel hedef.
- Önce kırmızı: bugün yanlış DNS'le `app update -domain` başarılı dönüyor.
- Gerçek ölçüm: GCP'nin sslip adı (doğru), var olmayan bir alt alan adı
  (kayıt yok), ve 80'i kapalı bir hedef (B'nin port denetimi).

### Kararlar (kullanıcıda)

1. A+B mi, yalnız A mı, C de mi?
2. "Açıkça yanlış" DNS komutu DURDURSUN mu (öneri: durdursun,
   `-skip-dns-check` ile geçilsin), yoksa yalnız uyarsın mı?
3. Cloudflare gibi vekiller: adres listesi CLI'ya gömülsün mü (eskir),
   yoksa eşleşmeyen her adres "belirsiz: vekil olabilir" diye mi
   uyarılsın (öneri: ikincisi)?

### Uygulandı: A (2 Ekim)

Kullanıcı seçimi bana bıraktı ("sen geliştirmeye bak"). Aldığım kararlar
geri alınabilir:
- **Taslaktaki çelişki çözüldü.** Karar 2 "açıkça yanlışta dur" diyordu,
  karar 3 "her eşleşmeyen adres 'vekil olabilir' diye uyarılsın". İkisi
  birlikte olamaz. Seçilen: DUR. Mesaj vekilleri (ör. Cloudflare) ve
  `-skip-dns-check`'i adıyla anıyor; CLI'ya adres listesi gömülmedi.
- **Bir aile için yalnızca sunucunun o ailedeki adresi biliniyorsa
  durulur.** IPv4 değişmeziyle bağlanılan bir sunucunun IPv6'sı bilinmez;
  doğru bir AAAA kaydı reddedilirdi. O durum uyarı.
- **"Kayıt yok" yalnızca iki aile de "bulunamadı" döndüğünde.** Zaman
  aşımı ya da SERVFAIL yalnızca uyarır. Dalgalı DNS bir dağıtımı
  engellemez.
- **Genel adres değil sayılanlar:** özel ağlar, CGNAT/Tailscale
  (100.64.0.0/10; `netip.IsPrivate` onu KAPSAMIYOR, ayrıca eklendi),
  loopback, link-local. IPv4 eşlemeli IPv6 adresler çözülüyor.
- **`.localhost` denetlenmiyor.** Canlıdaki `pf.localhost` ve
  `hello.localhost` rotaları bu muafiyet olmadan güncellenemezdi.
- **Sunucunun adresi** SSH hedefinden, `ssh -G` ile: ssh
  yapılandırmasındaki `HostName` eşlemesi dahil (`prod` gibi takma ad).
  `ssh -G` başarısızsa adın kendisi kullanılıyor.
- **Rapor stderr'e gidiyor;** `-json` stdout'u temiz kalıyor.
- Denetim BAĞLANMADAN önce koşuyor; duran komut sunucuya hiçbir istek
  göndermiyor.

**Windows'ta ölçüldü (Go çözücüsü, kod yazılmadan önce):**
- olmayan ad: iki ailede de `IsNotFound=true`;
- yalnızca A kaydı olan adın AAAA sorgusu boş liste DEĞİL, `IsNotFound`
  dönüyor. "Kayıt yok" kuralı bu yüzden iki aileye birden bakıyor;
- `hello.localhost` Windows'ta çözülmüyor (`IsNotFound`). Muafiyet
  olmasa "kayıt yok" diye DURURDU.

**Gerçek çözücüyle, derlenen CLI'dan ölçüldü (hepsi bağlanmadan, 0 sn):**
- `yok-k128-12345.erkanrzgc.dev`, "olmayan" diye seçilmişti ama
  ÇÖZÜLDÜ: alan adında joker (wildcard) kayıt var ve Vercel'in
  adreslerini gösteriyor. Denetim "A kaydı 64.29.17.65, 216.198.79.1
  gösteriyor, sunucu <canlının IP'si>" diye durdu. Bu, Caddy'nin sessizce
  sertifika alamayacağı gerçek bir durum.
- canlının adı GCP hedefiyle: "A kaydı <canlının IP'si> gösteriyor, sunucu
  <GCP'nin IP'si>", durdu. (Sunucu adresleri depoya yazılmıyor.)
- `yok-k128-12345.example.com`: "DNS kaydı yok", durdu.
- `-json` ile duran komutta stdout 0 bayt.
- Eşleşen ve uyarı veren yollar canlıda koşulmadı: başarılı bir
  `app update -domain` rotaları yeniden yazar. Onlar birim testinde.

**Test:** `internal/domaincheck` için 14 senaryoluk tablo (sahte çözücü;
gerçek DNS CI'da dalgalı). CLI için: yanlış DNS'te bağlantı HİÇ
denenmiyor, `-skip-dns-check` bağlantıya ulaşıyor, `-domain=""`
denetlenmiyor, `.localhost` engellenmiyor, uyarı yalnızca stderr'de,
`ssh -G` takma adı çözülüyor. Önce kırmızı: iskelet `OK` dönerken 12
senaryo düştü; CLI'da bağlantı denendi, bayrak tanımsızdı.

**`mutate-domaincheck.sh` 14/14.** Betiğin ilk koşusu bir kusur buldu:
yedekler DOSYA ADIYLA tutuluyordu ve `internal/domaincheck/domaincheck.go`
ile `cmd/panely/domaincheck.go`'nun adı aynı. İkincisinin yedeği
birincininkini ezdi; geri yükleme paket dosyasını CLI dosyasıyla
değiştirdi (dosyalar henüz git'te değildi). Yedek adı artık tam yoldan
türetiliyor. Betik çıkışta her dosyanın yedeğiyle aynı olduğunu ve iki
dosyanın aynı içeriğe düşmediğini doğruluyor. Paket dosyası elle geri
yazıldı; testler, lint ve mutasyon koşusu sonrası güvenli kopyayla
karşılaştırma bunu doğruladı.

### Uygulandı: B — `panely domain check` (2 Ekim)

- Kullanıcının makinesinden, sırayla ve ilk hatada DURMADAN:
  - DNS, önkontrolle aynı kurallar;
  - 80 ve 443'e TCP;
  - 80'de HTTP yanıtı (yönlendirme izlenmez, yanıtın kendisi okunur);
  - 443'te sertifika: güvenilir mi, veren, kalan gün.
- Bir adım düşerse çıkış 1. RPC yok.
- 7 günden az kalan sertifika ✗: otomatik yenilenen bir sertifikada bu,
  yenilemenin işlemediğini gösteriyor.
- Güvenilmeyen sertifika TARİF ediliyor (konu, veren, adlar). Bunun için
  ikinci bir el sıkışma doğrulamasız yapılıyor; o bağlantı üzerinden
  hiçbir veri gönderilmiyor.
- **Ölçümle bulunan yanıltıcılık:** joker kayıtlı adda port ve sertifika
  satırları ✓ çıktı. Sunucu Vercel'di, sertifika da Vercel'in Let's
  Encrypt sertifikası (YR2); bizim sunucumuz değildi. DNS ✗ olduğunda
  komut artık "aşağıdakiler alan adının şu an gösterdiği sunucuya
  yapıldı, bu sunucuya değil" diyor.
- **Gerçek ölçüm (salt okuma):**
  - canlının adı kendi hedefiyle: beş satır ✓, sertifika Let's Encrypt
    (YE1), 40 gün kaldı;
  - GCP'nin sslip adı: beş satır ✓, 88 gün;
  - canlının adı GCP hedefiyle: DNS ✗, not basıldı, çıkış 1;
  - joker kayıtlı ad: DNS ✗, çıkış 1.
- **Test:** gerçek yerel TLS ve HTTP sunucuları (httptest), sahte DNS,
  bağlantı kancası. Senaryolar:
  - hepsi iyi;
  - güvenilmeyen sertifika;
  - kapalı 80 (diğer denetimler yine koşuyor);
  - yanlış DNS ve not;
  - gerçek, 3 günlük bir sertifikayla bitmek üzere uyarısı;
  - kullanım hatası.
- `mutate-domaincheck.sh` +5, toplam **19/19**:
  - sorun çıkış koduna yansımıyor;
  - sertifika doğrulanmadan kabul ediliyor;
  - bitiş eşiği yok;
  - kapalı port yalnızca uyarıyor;
  - not basılmıyor.

## K-130 — Ad değişikliği: Panely → Kadran (marka katmanı)

**Tarih:** 2 Ekim 2026
**Durum:** UYGULANDI. Depo yeniden adlandırıldı; CI yeşil (`e46976c`'den
sonra). CI'ın bulduğu iki şey:

- **Bayat lint önbelleği.** `e4fbfa8`'in koşusu depo adı değişmeden
  başladı ve golangci-lint önbelleğine ESKİ yolla (`work/panely/panely`)
  bulgu yazdı. Sonraki koşu aynı önbellek anahtarını aldı; dosyalar yeni
  yolda olduğu için "üretilmiş kod" muafiyeti o yollara uygulanamadı ve
  üretilmiş gRPC kodundan errcheck bulguları döküldü. Kod hatası değil:
  `gh cache delete` ile önbellek silinince lint yeşile döndü (teşhis böyle
  doğrulandı). Tek seferlik; adlandırma koşan bir CI'ın ortasında olmamalı.
- **Mutasyon iğnesi.** `mutate-domaincheck.sh` CLI'daki `"panely: uyarı"`
  dizgisini arıyordu; ad `progName+": uyarı"` olmuştu. Tam-bir-eşleşme
  kapısı mutantı "yakalandı" saymadan kırmızı verdi (`e46976c`).

### Karar

- Kullanıcı iki ad arasında kalıp kararı bana bıraktı: Kadran mı, Kadren mi.
  Seçilen **Kadran**:
  - "gösterge/kadran" anlamı bir panelin yaptığı işi anlatıyor;
  - `kadran.sh` boş görünüyor.
- Kadren'in artısı aranabilirlikti: depo yok, `.dev/.io/.app` boş
  görünüyor. Ama anlamsız bir kelime.
- Ölçülen (yalnız DNS kaydına bakılarak; kesinlik kayıt firmasında):
  - `kadran.com/.dev/.io/.app` kayıtlı;
  - aynı adlı 5 küçük GitHub deposu var (en çok 2 yıldız).
- Kapsamı kullanıcı seçti: **önce marka katmanı.**

### Değişen

- **Depo:** `erkanrzgc/panely` → `erkanrzgc/kadran`.
  - 2 yıldız ve 1 fork korundu.
  - Eski adres 301 ile yönlendiriyor (ölçüldü).
- **Go modülü:** `github.com/erkanrzgc/kadran`; import yolları ve proto
  `go_package`.
- **CLI:** `cmd/panely` → `cmd/kadran`.
  - Ad tek sabitte (`progName`): hata öneki, kullanım ve sürüm satırı.
  - `panely <alt komut>` ipuçları her yerde `kadran ...` oldu.
- **Derleme ve CI:** `-X` sürüm yolu artık `go list -m`'den türetiliyor.
  Yanlış bir `-X` yolu HATASIZ yok sayılır ve ikili `dev` der; elle
  yazılan yol bir gün yine kayardı.
- **Masaüstü:** sidecar ikilisinin adı ve pencere başlığı.
- **Belgeler:** ürün adı. Geçmiş K kayıtları ve CHANGELOG'un eski
  bölümleri değiştirilmedi.

### Bilerek değişmeyen ve nedeni

- **systemd birim dosyaları, yorumları dahil.**
  - Kurulum betiği vekilin "değişti mi" kararını
    (`vekil_parmak_izi`) birim dosyalarının TÜM içeriğinden veriyor.
  - Dönüşüm, Caddy biriminin bir yorumundaki `panely status` ipucunu da
    değiştirmişti. Bir sonraki yükseltmede vekil gereksiz yere yeniden
    başlardı (~1,5 sn, K-118).
  - Commit'ten önce yakalandı ve geri alındı.
  - Birimlerdeki `Documentation=` adresi de eski kaldı; yönlendirme
    çalışıyor.
- **`build/caddy` modül yolu.** Caddy ikilisine gömülü; değişseydi
  ikilinin hash'i ve yine vekil yeniden başlatması.
- **Protokolün paket adı `panely.v1`.** Kablodaki servis adı; değişseydi
  yeni CLI eski sunucuyla konuşamazdı.
- **Çalışma zamanı adları:** `panelyd`, `panely-exec`, `panely-connect`,
  `panely-caddy`; `panely` ve `panely-client` kullanıcıları; dizinler;
  konteyner etiketleri (`panely.app_id`); imaj adları (`panely/<uygulama>`);
  `panely.db`; yedek ve R2 önekleri (30 günlük kilit ve silme kuralları bu
  öneke bağlı). Değiştirmek iki canlı sunucuda bir göç işi; ayrı bir K.
- **Electron `package.json` `name`.** Electron kullanıcı verisi dizinini
  ondan türetiyor (`productName` yok, eklenmedi); kayıtlı sunucu
  profilleri orada. Değişseydi sessizce kaybolurlardı.
- **Ortam değişkenleri `PANELY_*`.** `PANELY_BINARY_DIR`,
  `PANELY_SIDECAR_COMMAND`, `PANELY_SMOKE_TEST`; geriye uyum için.
- **`window.panely` köprü adı.** İç API, kullanıcıya görünmüyor.

### Doğrulama

- **Kapı (danışmanın önerisi):** sunucu tarafı dizinlerde eklenen her
  satır ya import yolu (199) ya komut ipucu (37) ya da `cmd` yolu (1)
  olmalıydı. Beklenmeyen: 0. Kaybolan 37 çıplak `panely`'nin 37'si de
  ipucuydu.
  - Bu kapı birim dosyası yorumunu "ipucu" diye geçirdi. Kural, içeriği
    parmak izine giren dosyalar için yetersizdi. O dosyalar ayrıca
    denetlendi.
- **Yüzey bütçesi 2498/2500, değişmedi.** Betik modül yolunu `go list -m`
  ile buluyor. Modül önekiyle süzüp 0 sayarak yeşil geçme ihtimali
  önceden ve sonradan ölçülerek dışlandı.
- **Sürüm enjeksiyonu:** `kadran v9.9.9-olcum (abc)` ve
  `panelyd v9.9.9-olcum`.
- **Testler:** Windows'ta bütün testler, vet ve lint geçti; lint Linux
  için de koşuldu. Masaüstü 18/18. `mutate-appshow` yeni `cmd/kadran`
  yollarıyla tamam.
- **Sonraki yükseltmede:** `panelyd`, `panely-exec` ve `panely-connect`
  ikililerinin hash'i değişecek (modül yolu gömülü; zaten yeniden
  başlıyorlar). `panely-caddy` değişmeyecek.
- **Yayın dosyalarının adı** bir sonraki sürümden itibaren `kadran-…`.

## K-129 — Commit mesajıyla otomatik dağıtımı atlama (`[skip ci]`): K-125'e ek taslak

**Tarih:** 1 Ekim 2026
**Durum:** KAPANDI (2 Ekim): K-125 C ile kuralı GitHub uyguluyor, kod yok;
tuzak ölçüldü ve belgelendi (aşağıda "Güncelleme"). İlk taslak: K-125'e BAĞLI: otomatik dağıtım yoksa bu
kuralın uygulanacağı yer de yok.

Kaynak: Coolify'ın `DetectsSkipDeployCommits` ve GitHub webhook işleyicisi
(1 Ekim'de okundu). Fikir alınıyor, kod değil.

### Kural

- Otomatik dağıtım (K-125) bir push gördüğünde, aşağıdaki işaretlerden
  biri commit mesajındaysa o push için dağıtım YAPILMAZ:
  `[skip ci]`, `[ci skip]`, `[skip cd]`, `[no ci]`, `[skip deploy]`.
  - İlk dördü GitHub'ın ve Coolify'ın tanıdığı yaygın işaretler;
    `[skip deploy]` testleri koşturup dağıtımı atlamak isteyen için.
  - Büyük/küçük harf duyarsız.
- **ELLE dağıtım (`panely deploy`) işaretlere BAKMAZ.** Atlama yalnızca
  otomatik tetikleme içindir. Kullanıcı açıkça istiyorsa dağıtılır.
- Atlanan her push denetim kaydına ve `app show`'a yazılır: "abc1234
  atlandı: [skip ci]". Sessiz atlama yok.

### Asıl ince nokta: bir push'ta BİRDEN ÇOK commit

Örnek: arka arkaya iki commit — A (kod değişikliği), B (`[skip ci]` ile
yalnız belge). Yalnız uçtaki B'ye bakılırsa **A HİÇ dağıtılmaz**; bir
sonraki işaretsiz push'a kadar canlıda eski kod kalır.

- **Coolify'ın kuralı (kodundan okundu):** dağıtım ancak push'taki
  commit'lerin HEPSİ işaret taşıyorsa atlanıyor.
- **Panely'nin kuralı, aynı yönde:** son dağıtılan commit ile yeni uç
  arasındaki commit'lerin HEPSİ işaret taşıyorsa atlanır; biri bile
  taşımıyorsa dağıtılır.

**K-125'in önerdiği yoklamada (B) bu bilgi kendiliğinden gelmiyor:**
- `git ls-remote` yalnız SHA verir, mesaj vermez.
- Aradaki commit'ler için yoklayıcının geçmişi çekmesi gerekir:
  son dağıtılan SHA'dan uca kadar `git fetch`.
- **Bilinemiyorsa DAĞITILIR:**
  - zorla push (son dağıtılan SHA artık uçla bağlı değil);
  - sığ geçmiş, çekme hatası, ilk dağıtım.

  Atlama bir iyileştirmedir. Şüphede dağıtmak normal yoldur; şüphede
  atlamak bir değişikliği sessizce canlıdan uzak tutar.
- Webhook'ta (K-125 A) GitHub push yükünde commit listesi var ama tavanı
  belgede doğrulanmalı. Liste kesikse yine "bilinemiyor → dağıt".

### Güvenlik

- İşareti yalnızca depoya push yetkisi olan biri koyabilir; o kişi zaten
  dağıtılacak kodu belirliyor. Yeni bir yetki doğmuyor.
- İşaret yalnızca ATLATIR, hiçbir şeyi tetiklemez. Mesaj içeriği hiçbir
  komuta, yola ya da ayara girmez; yalnız sabit dizgilerle
  karşılaştırılır.

### Test planı

- Mesaj sınıflandırması için tablo testi: her işaret, büyük/küçük harf,
  işaretin satır ortasında ve sonunda olması, benzer ama farklı
  dizgiler (`[skip]`, `skip ci` köşeli parantezsiz).
- Çoklu commit: hepsi işaretli → atla; biri işaretsiz → dağıt; geçmiş
  bilinmiyor → dağıt.
- Elle `panely deploy` işaretli uçta da dağıtır.
- Mutasyon: "uca bak" mutantı A/B örneğiyle düşmeli; "bilinemiyorsa
  atla" mutantı zorla push örneğiyle düşmeli.

### Kararlar (kullanıcıda)

1. K-125 seçildiğinde bu kural da gelsin mi?
2. `[skip deploy]` eklensin mi, yoksa yalnız yaygın dört işaret mi?

### Güncelleme (2 Ekim): K-125 C seçildi, işareti GitHub uyguluyor

Seçilen yol C (K-135): dağıtımı panelyd değil GitHub Actions tetikliyor.
Bu kuralın uygulanacağı yer panelyd'de artık YOK; push iş akışını
tetiklemezse dağıtım da olmaz. GitHub `push` için `[skip ci]`, `[ci skip]`,
`[no ci]`, `[skip actions]`, `[actions skip]` işaretlerini ve
`skip-checks: true` satırını kendisi tanıyor. Elle tetikleme
(`workflow_dispatch`) işarete bakmaz: yukarıdaki "elle dağıtım işarete
bakmaz" kuralıyla aynı.

Asıl soru yine çoklu commit. GitHub'ın iki resmî kaynağı (2 Ekim'de
okundu) farklı şey söylüyor:

- Belge ("Skipping workflow runs"): işaret "the commit message in a push"
  içindeyse iş akışı tetiklenmez. Birden çok commit olunca hangisine
  bakıldığı yazmıyor.
- 2021 changelog'u: "If any commit message in your push … contains" —
  push'taki HERHANGİ bir commit.

Changelog doğruysa durum K-129'un korktuğundan da kötü: işaretli TEK bir
belge commit'i, aynı push'taki kod commit'lerinin dağıtımını da düşürür.
Hangi kuralın geçerli olduğu bu depoda iki push'la ölçülüyor (yalnız
belge commit'leriyle; atlanan bir CI sonraki push'ta koşar).

**Ölçüm 1 (push `de4171c..df4482c`):** önce işaretli commit (`4bc25ab`,
başlığında `[skip ci]`), uçta işaretsiz commit (`df4482c`). Koşu OLUŞTU
(`37062569684`, push'tan 2 sn sonra). Yani "herhangi bir commit işaretliyse
atla" kuralı bugün geçerli değil; changelog'un cümlesi eski ya da yanlış.
Kalan iki aday: "yalnız uca bak" ya da "hepsi işaretliyse atla".

**Ölçüm 2 (ters sıra):** önce işaretsiz commit (ölçüm 1'in kaydı), uçta
işaretli commit (bu paragraf, başlığında `[skip ci]`). Koşu oluşursa kural
"hepsi işaretliyse atla"dır; oluşmazsa "yalnız uca bak"tır ve K-129'un A/B
tuzağı GitHub'da gerçektir.

**Sonuç (2 Ekim, 21:09 UTC):** ölçüm 2'nin push'u (`df4482c..8231e7f`:
önce işaretsiz `909e3a0`, uçta işaretli `8231e7f`) 22 dakika boyunca HİÇ koşu oluşturmadı; ölçüm 1'de koşu 2 sn'de
oluşmuştu. İkinci bir işaret: `df4482c`'nin süren koşusu iptal edilmedi.
Yeni bir koşu olsaydı eşzamanlılık kuralı (`cancel-in-progress`) onu
iptal ederdi. Kontrol grubu: bu kaydın kendisi işaretsiz bir uçla push
ediliyor ve koşu oluşturması bekleniyor (oluşmazsa ölçüm geçersiz).

**GitHub'ın kuralı: yalnız uca bakılıyor.** K-129'un A/B tuzağı GitHub
Actions'ta GERÇEK: kod commit'i A ile işaretli belge commit'i B aynı
push'ta giderse ve B uçtaysa iş akışı hiç tetiklenmez, A canlıya çıkmaz.
Coolify'ın kuralı ("hepsi işaretliyse atla") GitHub'da yok.

### Karar (K-125 C ile)

- panelyd'de kod YOK: tetikleme GitHub'da, kural orada uygulanıyor.
- `[skip deploy]` gibi bir işaret eklenmiyor: GitHub tanımıyor, iş akışında
  taklit etmek ancak "ucu oku" olabilirdi, yani aynı tuzak.
- Tuzak belgeleniyor (README, otomatik dağıtım bölümü): işaret yalnız
  push'un TAMAMI belgeyse kullanılmalı; kod commit'i atlanan bir push'un
  içinde kaldıysa düzeltme `workflow_dispatch` (Actions → Run workflow),
  o uçtaki commit'i dağıtır.
- Durum: KAPANDI.

## K-131 — Yalnızca dağıtım yapabilen anahtar: yetki ayrımı

**Tarih:** 2 Ekim 2026
**Durum:** UYGULANDI (sunucu tarafı). Anahtar ekleme komutu (`kadran key`)
ayrı adım.

K-125'in üç seçeneğinin ortak ön koşulu. Bugüne kadar `api.sock`'a bağlanan
her istemci her RPC'yi çağırabiliyordu; CI'a verilecek bir anahtar
yönetici anahtarı olurdu.

### Karar

- **Rol, anahtarın authorized_keys satırında:**

  ```
  command="/usr/local/lib/panely/panely-connect -deploy=web,api",restrict ssh-ed25519 AAAA... ci
  ```

  - Argümansız satır yöneticidir. Bugüne kadar kurulan her satır böyle;
    hiçbiri değişmeden çalışıyor.
  - panely-connect rolü önsöze yazıyor (`connproto.Identity.Role/Apps`).
    Önsöz, uzak istemcinin tek baytı okunmadan gönderiliyor.
- **Neden panelyd'nin veritabanında değil:**
  - Anahtarı eklemek zaten root ister: panelyd panely-client'ın ev
    dizinine yazamaz, executor bütçesinde (2498/2500) yer yok.
  - Rolü anahtarın satırına koymak ikisini tek yerde tutuyor. İkinci bir
    depo kayma demekti: silinen anahtarın rolü kalır, eklenen anahtar
    rolsüz kalır.
- **Dağıtım anahtarı yalnızca `Ping` ve `Deploy` çağırabilir;** `Deploy`
  yalnızca kapsamındaki uygulamalar için.
  - `GetApp` BİLEREK dışarıda: ortam değişkenlerinin ve derleme
    argümanlarının DEĞERLERİNİ döndürüyor (`apps.go`). Dağıtım anahtarı
    bu yüzden dalı çözemez; `kadran deploy -commit "$GITHUB_SHA"` ile
    çalışır. CI'ın test ettiği commit'i dağıtmak zaten doğrusu.
    `-commit` verilmezse CLI bunu söylüyor.
  - İzin listesi varsayılan RET: sonradan eklenen her RPC kendiliğinden
    yöneticiye kalıyor.
- **Boş ya da bilinmeyen rol el sıkışmada reddediliyor** ve günlüğe
  yazılıyor (K-095). Boş rolü yönetici saymak eski panely-connect'e uyum
  sağlardı; bedeli, rolü yazmayı unutan her kod yolunun sessizce tam yetki
  vermesiydi.
  - Yükseltmede görülmez: `install.sh` ikilileri panelyd'yi yeniden
    başlatmadan önce değiştiriyor.
  - Geri dönüşte eski panely-connect `-deploy` bayrağını tanımıyor ve
    çıkıyor: dağıtım anahtarı KAPALI kalır, yöneticiye düşmez.
- **Kapsam denetimi** el sıkışmada (rol geçerli mi), önleyicide (yöntem
  listede mi) ve akışın her mesajında (uygulama kapsamda mı).
  - Akış önleyicisi YENİ: sunucu yalnızca tekli önleyici kuruyordu;
    `Deploy` ve `StreamLogs` hiçbir önleyiciden geçmiyordu.
  - Üretilen işleyici `RecvMsg`'i `srv.Deploy`'dan önce çağırıyor
    (`api_grpc.pb.go`); kapsam dışı istekte Deploy'un tek satırı çalışmaz.
- **Karakter kümesi:** kapsam, uygulama adı deseninden geçiyor
  (`^[a-z][a-z0-9-]{0,31}$`). sshd zorlanmış komutu kullanıcının
  kabuğuna `-c` ile verdiği için bu aynı zamanda kabuk enjeksiyonu
  sınırı. Boş öğe, tekrar, joker ve 32'den fazla uygulama reddediliyor.
  Desen api'deki kopyayla bir testle eşitleniyor.
- Rol denetim kaydına (`audit.Actor`) EKLENMEDİ: zincir hash'ini
  değiştirirdi. Parmak izi anahtarı zaten tanımlıyor; rol journal
  satırında (`yetki reddedildi ... rol=`).
  - ⚠ Yazıldığında YANLIŞTI: parmak izi hiçbir kayda yazılmıyordu (K-134).
    "Hangi dağıtım anahtarı dağıttı" sorusu ancak K-134'le ve yalnız
    yükseltilmiş sunucularda yanıtlanabiliyor.

### Kapsamın gerçek sınırı

- **Dağıtım anahtarı, kapsamındaki uygulamanın sırlarına ve verisine
  fiilen sahiptir.** Dağıttığı kod ortam değişkenlerini okur, hacme
  yazar; Dockerfile derleme argümanlarını akan derleme çıktısına
  yazdırabilir. Bu her "push ile dağıt" sisteminde böyle.
- Kapsamın KORUDUĞU: diğer uygulamalar ve yönetim işlemleri (uygulama
  oluşturma/güncelleme/silme, alan adı, yedek, denetim, geri alma,
  günlük okuma). `GetApp`'in dışarıda olması sırrı okumak için GÜRÜLTÜLÜ
  yolu (denetime yazılan, canlıyı değiştiren bir dağıtım) zorunlu kılıyor.
- **Dal denetlenmiyor.** panelyd internete çıkmıyor; commit'in
  yapılandırılmış dalda olduğunu doğrulayamaz. Ölçüldü: GitHub, fork'tan
  açılmış bir PR'ın commit'ini ANA deponun adresinden SHA ile veriyor
  (`git fetch --depth 1 <ana depo> <PR head sha>` → `commit`). Yani
  dağıtım anahtarı, açık PR'lar dahil deponun sunduğu her commit'i
  dağıtabilir. Ölçüm git istemcisiyle; executor'ın BuildKit yolu aynı
  protokolü kullanıyor ama ayrıca ölçülmedi.
  - Sonuç: anahtar yalnızca varsayılan dala push ile tetiklenen iş
    akışında kullanılmalı; `pull_request_target` iş akışına ASLA
    verilmemeli (orada sırlar fork kodunun yanında olur).
- Güven varsayımı parmak iziyle aynı: `panely-client` grubundaki her
  süreç önsöze istediği rolü yazabilir. O grupta yalnızca zorlanmış
  komut çalışıyor; kabuk alan biri zaten yöneticidir.

### Doğrulama

- Testler KABLOLAMAYI sınıyor: sunucu `main.go`'nun kullandığı
  `api.NewGRPCServer` ile kuruluyor, istekler gerçek gRPC'den ve gerçek
  önsözle geçiyor; yalnızca SO_PEERCRED aşaması sahte.
  - Servis tanımındaki HER yöntem çağrılıyor: dağıtım anahtarı Ping ve
    Deploy dışında hepsinde PermissionDenied alıyor; yönetici hiçbirinde
    almıyor (kontrol grubu). Sonradan eklenen RPC kendiliğinden kapsanıyor.
  - Kapsam dışı ve boş uygulama adı reddediliyor; kapsam içi istek
    yetkiyi geçiyor.
- Birim testleri `main.go`'yu GÖREMEZ: panelyd `grpc.NewServer`'a dönse
  hepsi yeşil kalırdı. Bunu E2E kapatıyor (`e2e-cli-runner.sh`, CI'ın
  "Uçtan uca" işi):
  - GERÇEK panelyd, GERÇEK `panely-connect -deploy=e2eblog` (argv
    ayrıştırması dahil) ve GERÇEK SO_PEERCRED. sshd yerine argümanları
    yok sayan sahte bir `ssh`, sshd'nin ortam değişkenleriyle.
  - Ölçülen: `status` reddediliyor, `-commit`'siz dağıtım ipucu veriyor,
    kapsam dışı dağıtım reddediliyor, kapsam içi dağıtım işleyiciye
    ulaşıyor ("derleme başlıyor"), ret journal'da `rol=deploy` ile.
  - Kontrol grubu ölçüldü: `main.go` eski kurucuya (yalnız tekli günlük
    önleyicisi) döndürülünce 11 kontrolden 7'si kızardı. Kapsam dışı
    dağıtım yetkiyi geçip `NotFound`'a kadar ilerledi.
- **sshd üzerinden ÖLÇÜLDÜ (GCP, Debian 13, OpenSSH 10.0p2, 2 Eki;
  kullanıcı onayıyla).**
  - Önce iki sunucuda salt okunur: `authorized_keys`'te tek satır,
    zorlanmış ve restrict'li. Çok satırlı anahtar açığı canlıda yok.
  - GCP `bootstrap -sudo` ile HEAD'e yükseltildi. Sıkılaşan kurulum
    sonrası denetim ("her satırı zorlanmış komutlu") gerçek sunucuda ✓;
    ters vekil yeniden başlamadı.
  - `kadran key add -sudo -deploy hello`: eklendi, parmak izi
    `ssh-keygen -lf` ile aynı; aynı anahtar ikinci kez reddedildi.
  - Temiz bir Linux kapsayıcısından (CI taklidi: yalnız dağıtım anahtarı
    ve host anahtarı) gerçek sshd ve kullanıcının kabuğu üzerinden:
    `status` PermissionDenied, `-commit`'siz deploy ipucu, `portfolio`
    (kapsam dışı) PermissionDenied, `hello` canlı commit'le → r2 canlıda
    (aynı imaj).
  - Son yönetici anahtarının silinmesi reddedildi; test anahtarı
    kaldırıldı, dosya ilk hâline (152 bayt, 0600, sahiplik) döndü.
  - Bütün süre boyunca `hello` saniyede bir yoklandı: 98/98 200.
  - Bu ölçüm, denetim kaydındaki parmak izinin HİÇ yazılmadığını ortaya
    çıkardı (K-134).
- Linux'ta (WSL, root) dört paketin test ikilisi koşturuldu: geçti.
  E2E Debian kapsayıcısında root OLMAYAN kullanıcıyla koşturuldu: geçti.
- `scripts/mutate-authz.sh`: 25 mutant, 25'i yakalandı. Aralarında: akış
  önleyicisi kaydedilmiyor, GetApp/StreamLogs listeye ekleniyor, boş rol
  yönetici sayılıyor, desen denetlenmiyor, `-deploy` iki kez, konumsal
  argüman, yerel kimlik rolsüz.
  - Derleme kapısı bir mutantı yakaladı (`declared and not used`);
    mutant derlenir hâle getirildi, sonra yakalandı.
- Ayrıcalıklı yüzey değişmedi: `connproto` ve `api`, `panely-exec`'in
  içe aktarma grafiğinde yok (`go list -deps ./cmd/panely-exec`).

### Bu iş sırasında bulunan açık: çok satırlı anahtar dosyası

- `install.sh` yönetici satırını `command="…/panely-connect",restrict
  $(cat client_key.pub)` diye kuruyordu. `validatePublicKey` yalnız ilk
  alanın türüne bakıyordu.
- **İki satırlı bir `.pub` dosyasında ikinci satır authorized_keys'e AYRI
  ve KISITSIZ bir anahtar olarak düşüyordu:** zorlanmış komut yok,
  `restrict` yok, panely-client'a kabuk. `https://github.com/<kullanıcı>.keys`
  tam olarak böyle bir dosya verir. SECURITY.md'deki 3. sınır ("panely-connect'i
  atlatmak") bir kazayla aşılabiliyordu. Saldırgan girdisi değil, operatörün
  kendi dosyası; ama sonucu aynı.
- Kırmızı test önce yazıldı: beş çok satırlı biçimin beşi de kabul ediliyordu.
- Düzeltme üç katlı:
  1. `validatePublicKey` içeride satır sonu (`\n`, `\r`) taşıyan dosyayı
     reddediyor. Pakete dosyanın ham hâli değil, doğrulanan TEK satır
     gidiyor (baştaki boş satır Go'da geçip `install.sh`'te kurulumun
     ortasında takılırdı).
  2. `install.sh` satırı `yonetici_satiri_yaz` fonksiyonunda yazıyor;
     fonksiyon tek satır olmayan ya da CR taşıyan dosyayı reddediyor ve
     dosyaya dokunmuyor.
  3. Kurulum sonrası denetim "herhangi bir satırda `command=` var mı"
     diye bakıyordu ve kısıtsız ikinci satırı GEÇİRİRDİ. Artık her satırın
     `panely-connect`'e zorlanmış ve `restrict`'li olması şart
     (`kisitsiz_satir_sayisi`).
- `scripts/check-install-sh.sh` ikisini Linux'ta gerçekten koşturuyor
  (Debian kapsayıcısında ölçüldü): dağıtım satırı yeniden kurulumda
  korunuyor, yönetici satırı tek kalıyor, iki satırlı ve CR'li anahtar
  reddediliyor; kontrol gruplarıyla. Git Bash bu CR senaryosunu
  sınayamıyor: hem grep'i hem `$(…)`'ı CR'yi siliyor (ölçüldü).
- ⚠ **Bir sonraki yükseltmeden önce:** canlı sunucuların
  `~panely-client/.ssh/authorized_keys` dosyasında elle eklenmiş ya da
  eski biçimli bir satır varsa sıkılaşan denetim ✗ verir (kurulumu geri
  almaz, rapor eder). İki sunucuda da salt okunur bakılmalı.

### `kadran key add|list|remove`

- Root yolundan, bootstrap'la aynı (`root@sunucu` ya da `-sudo`).
  panelyd dahil değil; `panely-client` hedefi reddediliyor.
- **İş istasyonu:** anahtarı doğruluyor (tek satır, özel anahtar değil,
  gövde gerçekten o türde ve TAM: uzunluk önekli alanlar gövdeyi
  tüketmeli), kapsamı connproto'nun ayrıştırıcısından geçiriyor, satırı
  kuruyor, listeyi ayrıştırıyor ve parmak izini `ssh-keygen -lf`
  biçiminde hesaplıyor.
- **Sunucu:** sabit bir bash betiği, istemciye GÜVENMİYOR:
  - satırı desenle yeniden doğruluyor (satır sonu taşıyan satır
    eşleşmez) ve satırın, yinelenme denetimine giden gövdeyi taşıdığına
    bakıyor;
  - aynı anahtar gövdesi zaten varsa eklemiyor. sshd İLK eşleşen satırı
    kullanır; yönetici anahtarı dağıtım satırıyla gölgelenemez, tersi de;
  - son yönetici satırının silinmesini reddediyor;
  - dosyayı aynı dizinde geçici dosya + `mv` ile değiştiriyor, sahiplik
    `--reference` ile korunuyor, izin 0600.
  - Eşzamanlı iki işlem (ör. `key add` ile `bootstrap`) birinin
    yazdığını kaybedebilir; kilit yok. Elle yapılan, nadir işlemler.
- `key list` kısıtsız satırı `⚠ KISITSIZ` diye gösteriyor ve sıfırdan
  farklı çıkıyor; sunucudan gelen yorumdaki denetim karakterleri
  basılmadan önce `?` oluyor (terminal kaçış dizisi).
- `install.sh` yeniden koşunca dağıtım satırları korunuyor
  (`check-install-sh.sh`, Linux'ta).
- Testler: uzak betik Linux'ta GERÇEK bash ile koşuyor; sahte ssh uzak
  komutu gerçek kabuğa veriyor, yani tırnaklama da sınanıyor. Sudo
  kipinde önek yoksa sahte ssh düşüyor.
- `scripts/mutate-keys.sh`: 14 mutant, 14'ü yakalandı (Linux
  kapsayıcısında; geri yükleme kaynakla birebir karşılaştırıldı).
  - Bir mutant derlenmedi, düzeltildi. "-deploy zorunlu" mutantı ilk
    koşuda YAŞADI: boş kapsamı ayrıştırıcı da reddettiği için açık
    denetim yalnız mesaj içindi ve test mesaja bakmıyordu; test mesaja
    bağlandı. "Kesik gövde" ve "silmede olmayan anahtar" mutantları ilk
    yazıldıkları hâlde hiçbir şey ölçmeyecekti (eşdeğer mutant; istemci
    zaten önce listede arıyor); mutant ve test düzeltildi.
- README'de GitHub Actions örneği.
- ⚠ Gerçek sunucuda (sshd + sudo) HENÜZ ölçülmedi.
## K-132 — Lisans: MIT → Apache-2.0; yayınlara üçüncü taraf lisansları

**Tarih:** 2 Ekim 2026
**Durum:** UYGULANDI, CI 10/10 yeşil (`9aa49c4`; yeni "Yayın paketi" işi
ilk koşusunda geçti, lisans testi Windows/Linux/arm'da). GitHub lisansı
`Apache-2.0` olarak tanıyor (API'den okundu). Üçüncü taraf lisansları aynı
kayıtta, aşağıda. CI'ın gofmt adımı `tools/`'u görmüyordu; eklendi.

### Karar (kullanıcının)

- Proje Apache License 2.0'a geçti. Kullanıcı sordu, öneri Apache-2.0'dı,
  kullanıcı onayladı.
- **Neden şimdi:** kodun tamamı tek yazarın. Ölçüldü: `git log`'da tek
  yazar adresi, contributors API'de tek hesap (188 commit), hiç PR yok
  (açık ya da kapalı). Katkı geldikten sonra yeniden lisanslamak her
  katkıcının onayını isterdi.
- **Neden Apache-2.0:**
  - açık patent izni ve patent davası açanın izninin düşmesi (§3);
  - katkıların aynı koşullarla gelmesi (§5);
  - marka hakkı vermediğini açıkça yazması (§6): "Kadran" adı;
  - kullanılan altyapı aynı lisansta: Caddy, gRPC, genproto.
- **Zorunluluk değildi:** Coolify'dan (Apache-2.0) kod alınmadı, yalnız
  fikir; K-128'in DNS önkontrolü sıfırdan yazıldı.
- **Geçmiş sürümler MIT kalır:** v0.1.0 ve v0.2.0 MIT ile yayınlandı; o
  izin geri alınamaz. Mevcut 1 fork, aldığı sürümü MIT ile kullanmaya
  devam edebilir.

### Değişen

- `LICENSE`: resmî Apache-2.0 metni, değiştirilmeden. Kaynak seçilirken
  ölçüldü: gRPC, Caddy ve genproto'nun LICENSE dosyaları bayt bayt aynı
  (SHA-256 `cfc7749b…3d30`); LICENSE bunlardan kopyalandı. Ek bölümdeki
  `[yyyy] [name of copyright owner]` şablonu metnin parçası, doldurulmadı;
  telif satırı `NOTICE`'ta.
- `NOTICE`: yalnız ad ve telif. Apache-2.0'da NOTICE yeniden dağıtanların
  taşıması gereken metindir; gereksiz satır onlara yük olur.
- README rozeti ve lisans bölümü; CONTRIBUTING'de katkının lisansı (§5,
  §3) ve başka bir Apache projesinden kod getirilirse NOTICE'ın
  taşınması (§4d).
- Masaüstü `package.json`'a `"license": "Apache-2.0"`; kilit dosyasının
  kök kaydı elle güncellendi, `npm install --package-lock-only` aynı
  dosyayı üretti (ölçüldü).
### Üçüncü taraf lisansları: yayın paketleri hiçbirini taşımıyordu

- **Ölçüldü:** v0.2.0'ın `panely-server-v0.2.0-linux-amd64.tar.gz`
  dosyası indirilip listelendi: yalnız dört ikili, tek bir lisans dosyası
  yok. CLI ikilileri de tek başına yayınlanıyordu.
- İkililer Caddy ve gRPC (Apache-2.0), SQLite ve protobuf (BSD) gömüyor;
  o lisanslar ikiliyle birlikte metinlerinin verilmesini şart koşuyor.
  Bu yükümlülük Kadran'ın kendi lisansından BAĞIMSIZ; MIT'le de vardı.
- **`tools/thirdparty`:** yayınlanan her ikiliyi (`kadran` 5 platform;
  `panelyd`, `panely-exec`, `panely-connect`, `panely-caddy` linux
  amd64/arm64) `go list -deps` ile CGO'suz tarıyor. Her modülün KÖK
  dizinindeki LICENSE/COPYING/NOTICE/PATENTS dosyalarını ve Go standart
  kütüphanesinin lisansını tek dosyada topluyor.
  - Lisansı bulunamayan modül HATA (fail closed). Bugün 148 modül +
    standart kütüphane, hepsinde lisans var.
  - Alt dizindeki LICENSE (vendor'lanmış başka kod) ve `license.go` gibi
    kaynak dosyaları alınmıyor; replace uygulanmış modülün kendi dizini
    okunuyor; indirilmemiş modül (Dir boş) hata.
  - **Bulunan hata:** kök modül ile `build/caddy` aynı modülün farklı
    sürümlerini kullanıyor (`golang.org/x/net` v0.58.0 ve v0.55.0).
    Sıralama yalnız yola bakıyordu ve kararsızdı; iki sürümün sırası
    haritanın dolaşımına kalıyordu. Determinizm testi şans eseri
    geçmişti. Önce kırmızı test (50 tekrar), sonra yol + sürüm sırası.
    Gerçek çıktı iki koşuda bayt bayt aynı (ölçüldü).
  - Taranan hedeflerin derleme betikleriyle aynı kaldığını iki test
    denetliyor (sunucu ikili listesi, CLI platform listesi).
- **`scripts/package-release.sh` depoya alındı** (önceden yalnız
  yerel bir betikti) ve yayın adları `kadran-…` oldu:
  - sunucu tar'ı: `bin/linux-<arch>/` + LICENSE, NOTICE,
    THIRD_PARTY_LICENSES.txt (ikililer 0755, lisanslar 0644);
  - aynı üç dosya tek başına yayın dosyası olarak da (CLI ikilileri için);
  - kirli ağaç, CRLF klon, dolu çıktı dizini ve var olan `bin/` reddediliyor;
    betik hiçbir dizini kendisi silmiyor.
- **CI'da "Yayın paketi" işi** betiği her push'ta uçtan uca koşuyor ve
  tar'ın İÇİNDEN okuyor: dosyalar var mı, THIRD_PARTY Caddy'yi içeriyor
  mu, LICENSE Apache mi.
## K-133 — Mutasyon düzeneği: tek eşleşme ve yeşil taban bütün betiklerde

**Tarih:** 2 Ekim 2026
**Durum:** UYGULANDI.

K-127'de yeni betiklere eklenen iki kapı 19 eski betikte yoktu. Bu oturumda
o sınıf üç kez gerçek hata yakaladı (K-127 `conv=notrunc`, K-130 uyarı
dizgisi, K-131 `validateTarget` iğnesi).

### İki kapı ve neyi engelledikleri

- **Tek eşleşme.** Eski kapı yalnız "hiç eşleşmedi"yi yakalıyordu. İğne
  dosyada iki yerde geçiyorsa `replace(…,1)` İLKİNİ değiştirir; ilki
  hedeflenen yer değilse mutant başka bir şeyi bozar ve başka bir test onu
  "yakalar". Sonuç, hedeflenen özelliğin korunduğuna dair YANLIŞ bir güven.
- **Yeşil taban.** Mutasyonsuz kodda düşen bir test her mutantı
  "yakalandı" gösterir: SESSİZ sahte geçiş. Her betiğin `mutate()`'i artık
  kendi test komutunu, ilk mutantından önce mutasyonsuz kodda bir kez
  koşturuyor (`taban_yesil`); kırmızıysa betik durur.

### Bulunan

- **`mutate-env.sh` — "appSelect'ten env_json düşürüldü" hiçbir şey
  ölçmüyordu.** Sütun listesi INSERT'te de geçiyor; eski kapı İLKİNİ,
  yani INSERT'i değiştiriyordu. INSERT bozulunca testler düştü ve mutant
  "yakalandı" sayıldı, ama hedeflediği SELECT'e hiç dokunmamıştı. İğne
  appSelect'in girintisiyle tekilleştirildi; gerçek mutant (SELECT +
  Scan + Unmarshal) da yakalanıyor (17/17).
- Kalan 18 betiğin iğneleri zaten tekildi.

### Ölçüm

- Değişiklik mekanik: `_S.replace` kalıbı 19 dosyada birebir aynıydı,
  her dosyada tam bir kez değiştirildi; `taban_yesil` her betiğin kendi
  test satırından türetildi ve kullandığı değişkenlerin `restore`'dan
  önce tanımlı olduğu denetlendi.
- 19 betik Linux kapsayıcısında (golang:1.25-trixie, root) baştan sona
  koşturuldu; geri yükleme kaynakla birebir karşılaştırıldı.
- **Kontrol grubu:** kopyada `mutate-heal.sh`'ın süzgecine uyan, her
  zaman düşen bir test eklendi. Betik "TABAN KIRMIZI" deyip 1 ile çıktı ve
  0 mutant "yakalandı" saydı. Kapı olmasaydı 6'sı da sahte yakalanırdı.
  - İlk kontrol denemesi bir şey ölçmüyordu: test adı betiğin `-run`
    süzgecine uymuyordu, taban yeşil kalırdı. Ad süzgece uyacak biçimde
    değiştirilince kapı ateşledi.
- CI artık her betikte üç kapının da varlığını şart koşuyor (derleme,
  tek eşleşme, taban); kapısız eklenen yeni bir betik kırmızı olur.
## K-134 — Denetim kaydı anahtar parmak izini hiç yazmıyordu

**Tarih:** 2 Ekim 2026
**Durum:** DÜZELTİLDİ (kod). Canlıya bir sonraki yükseltmeyle gelir.

### Nasıl bulundu

K-131'in GCP ölçümünde panelyd journal'ı dağıtım anahtarının retlerini
`anahtar=bilinmiyor` diye yazdı. Bakınca:

- GCP'de SSH kökenli bütün denetim kayıtlarında parmak izi boş; yönetici
  işlemleri (`backup.create`, `app.deploy`) dahil.
- **Hetzner'da (canlı) SSH kökenli 56 kaydın 0'ında parmak izi var**
  (salt okunur, `kadran audit list --json`). Yani denetim izi "hangi
  anahtar yaptı" sorusunu baştan beri yanıtlamıyordu; yalnız IP ve
  "ssh" kökeni kayıtlıydı.
- sshd ayarı doğru: `sshd -T -C user=panely-client` → `exposeauthinfo
  yes` (iki sunucuda da).

### Kök neden

- `internal/sshenv` parmak izini `SSH_AUTH_INFO_0` ortam değişkeninden
  okuyordu. O değişken sshd'nin PAM modüllerine verdiği İÇ değişken.
  OpenSSH onu oturuma bilerek geçirmiyor: openssh-portable `session.c`
  `PAM_ENV_DENYLIST "SSH_AUTH_INFO*,SSH_CONNECTION*"` (kaynaktan okundu).
- `ExposeAuthInfo`'nun belgelenmiş arayüzü bir DOSYA: sshd kullanılan
  yöntemleri ve anahtarı geçici bir dosyaya yazar, yolunu `SSH_USER_AUTH`
  ile verir (sunucudaki sshd_config(5) okundu; session.c aynı).
- Testler değişkeni kendileri koyduğu için hiçbiri kızarmadı; E2E de
  aynı değişkeni sahte ssh'ta koyuyordu. Hata ancak GERÇEK sunucunun
  denetim kaydına bakılınca görüldü. [[real-server-finds-what-tests-cannot]]
  sınıfının yeni bir örneği.

### Düzeltme

- `sshenv.Parse(getenv, readFile)`: `SSH_USER_AUTH`'ın gösterdiği dosyayı
  okuyor, ilk `publickey` satırından parmak izini çıkarıyor (birden fazla
  yöntemde diğer satırlar atlanıyor). Dosya yoksa, okunamıyorsa, 64 KB'tan
  büyükse ya da açık anahtar satırı yoksa parmak izi BOŞ kalır, bağlantı
  reddedilmez (eski davranışla aynı ilke: "bilinmiyor" dürüst).
- `SSH_AUTH_INFO_0` artık hiç okunmuyor: tek mekanizma, belgelenmiş olan.
- Güven aynı varsayıma dayanıyor: değişkeni sshd ayarlıyor,
  `environment=` seçeneğini `PermitUserEnvironment no` kapatıyor, istemci
  AcceptEnv ile gönderemiyor; dosyayı değiştirmek için sunucuda kod
  çalıştırmak gerekir, zorlanmış komut buna izin vermiyor.
- Yanlış mekanizmayı anlatan yorumlar (install.sh'in sshd drop-in'i
  dahil, README, connproto, client, test yorumları) düzeltildi.

### Ölçüm

- Eski davranış kırmızı: yeni testler önce imza değiştiği için derlenmedi
  (bu bir davranış kırmızısı DEĞİL). Davranışın kanıtı mutant: eski
  davranışı (`SSH_AUTH_INFO_0`'dan okumak) geri getiren mutant testlerde
  kızarıyor.
- E2E'nin sahte ssh'ı artık sshd gibi dosya yazıp `SSH_USER_AUTH`
  veriyor ve journal'da `anahtar=SHA256:` görmeyi şart koşuyor.
- `mutate-authz.sh`'a 4 mutant (değişkeni eskisine çevir, panely-connect
  dosyayı okumasın, açık anahtar dışı satır, boyut sınırı): 29/29.
- **Gerçek sunucuda ölçüldü (GCP, bu commit'e `bootstrap -sudo`):**
  yükseltmeden sonraki ilk yönetici işleminin (`backup.create`, seq 33)
  kaydında `ssh_key_fingerprint` = `SHA256:iVvT7…`, iş istasyonundaki
  anahtarın `ssh-keygen -lf` çıktısıyla birebir. Aynı sunucuda önceki 7
  SSH kaydı boş: önce/sonra kontrol grubu.
  - Teşhis sırasında çalışan panely-connect'in ortamı `/proc/<pid>/environ`
    üzerinden okundu: `SSH_USER_AUTH=/tmp/sshauth.…`, dosya panely-client'a
    ait 0600, içerik `publickey ssh-ed25519 …`; `SSH_AUTH_INFO_0` YOK.
- ⚠ **Ölçüm hatam:** ilk sayımı (`56/0`) yanlış JSON alan adıyla
  (`key_fingerprint`; doğrusu `ssh_key_fingerprint`) yaptım; o sayım
  sonucu ne olursa olsun 0 verirdi, yani hiçbir şey ölçmüyordu.
  Düzeltmeden sonra GCP'de de "hâlâ boş" gördüm ve ancak ham JSON'a
  bakınca anladım. Doğru alanla yeniden ölçüldü: Hetzner 152 kayıt, 56'sı
  SSH kökenli, 0'ında parmak izi — iddia bu kez gerçekten ölçülmüş
  hâliyle duruyor. Ölçüm aracının kendisi de bir kontrol grubu ister
  ([[security-probe-must-prove-it-measured]]).
### Canlıda (v0.3.0, 2 Ekim, kullanıcı onayıyla)

- v0.3.0 `8eb6971`'den iki ayrı LF klonda `scripts/package-release.sh` ile
  paketlendi; iki paketin SHA256SUMS'ı aynı. Taslak yayına yüklenen
  dosyalar geri indirilip doğrulandı; canlı bu dosyalardan kuruldu.
- Hetzner `bootstrap root@`, v0.2.0'dan: 17/17 kurulum sonrası denetim
  (sıkılaşan authorized_keys denetimi dahil); çalışan ikililer tar'la aynı
  (panelyd `ca82f5a7b87a`, panely-exec `a3c1c1cf9f8b`); ters vekil
  `bf8360893f0f`, aynı süreç (PID 771, 30 Eylül'den beri); NRestarts 0;
  alarm yok; iki zincir geçerli. Canlı site yarım saniyede bir
  yoklandı: 86/86 `200`.
- **K-134 canlıda kapandı:** yükseltmeden hemen önceki `backup.create`
  (seq 153) parmak izsiz, hemen sonraki (seq 155) yönetici anahtarının
  parmak iziyle (`SHA256:iVvT7…`).
- Önceki yedek: `panely-20261002T174923Z.db`; geri dönüş ağacı v0.2.0
  (scratchpad `rt/panely-0.2.0`, md5'ler canlının eskisiyle aynı).
- Yayın açıldı (latest), yayımlanmış dosyalar yeniden indirilip
  `sha256sum -c` ile doğrulandı.

## K-135 — Portfolio'da main'e her push canlıya dağıtılıyor (K-125 C)

**Tarih:** 2 Ekim 2026
**Durum:** CANLIDA. Kullanıcı kararı: "her main push + elle".

### Kurulum

- Canlıya (Hetzner, v0.3.0) yalnız dağıtım yapabilen bir anahtar eklendi:
  `SHA256:KD9+FJp2jVO5HQXbWmHcA9mueZoCMTv2HE5HgDzn99g`, kapsam
  `portfolio`, yorum `portfolio-ci@github`. Özel anahtar iş istasyonunda
  üretildi, GitHub sırrına yazıldı, yereldeki kopyası silindi; şu an
  yalnız GitHub sırrında duruyor.
- erkanrzgc/portfolio sırları: `KADRAN_DEPLOY_KEY`, `KADRAN_HOST_KEY`
  (sunucunun known_hosts satırları), `KADRAN_TARGET`. Sunucu adresi depoya
  yazılmadı; bu kayıtta da yok.
- `.github/workflows/deploy.yml` (portfolio `d96882f`, actionlint temiz):
  `push` (yalnız main) ve `workflow_dispatch`; `permissions: contents:
  read`; `concurrency` iptalsiz (dağıtımlar sıraya girer). v0.3.0 CLI'ı
  `$RUNNER_TEMP`'e indiriyor, `SHA256SUMS` ile doğruluyor, sonra
  `kadran deploy -commit "$GITHUB_SHA" portfolio`. Dağıtım anahtarı
  uygulama tanımını okuyamadığı için commit açıkça veriliyor (K-131).
  `pull_request_target` kullanılmıyor.

### Ölçüm

- İlk koşu 37057223406, başarılı. Günlükte `kadran-v0.3.0-linux-amd64:
  OK`, `kadran v0.3.0 (8eb6971723eb)`, `Sürüm r8 · commit d96882f0424c`
  → `Sürüm r8 canlıda`. Dağıt adımı 19:55:15–19:56:08 UTC (53 sn).
- Denetim kaydı seq 156: `app.deploy`, parmak izi CI anahtarınınki. K-134
  düzeltmesi olmasa bu kayıt "hangi anahtar" sorusunu yanıtlamazdı.
- `sha256sum -c --ignore-missing`: indirme hiç gelmezse adım geçmez mi?
  Ölçüldü: listedeki hiçbir dosya yoksa `no file was verified`, çıkış 1;
  hem GNU coreutils 8.32'de hem 9.4'te (`ubuntu:24.04`, ubuntu-latest'in
  sürümü).
- Canlı site yarım saniyede bir yoklandı, 19:54:43–19:56:28 UTC
  (iş istasyonu saati): 134 `200`, 3 `000`. Üç `000` 19:54:48, :49 ve
  :53'te; koşu 19:55:10'da (GitHub saati) oluşturuldu. Yani hepsi koşu
  var olmadan en az 17 sn önce. İki ayrı saat bu; ama 17 sn olağan
  sapmanın çok üstünde. Dağıt adımının tamamı yoklamanın içinde ve orada
  hiç hata yok. **`000`'ların nedeni ölçülmedi:** curl yanıt alamadı
  (bağlantı, DNS, TLS ya da 5 sn zaman aşımı; betik ayrımı yazmıyordu).
  Sunucu günlüğüne bakılmadı.

### Bulgu: "test edilen commit" doğru değil

README de iş akışının yorumu da "CI'ın test ettiği commit dağıtılır"
diyordu. Portfolio'da tek iş akışı `deploy.yml` ve test koşmuyor; main
korumasız (`branches/main/protection` → 404). Dağıtılan, main'e gelen
commit'in kendisi; test edilmiş olması gerekmiyor. README düzeltildi
(test isteyen `needs:` ile bağlasın). Portfolio'nun iş akışına
dokunulmadı: oraya her push canlıya dağıtım demek, karar kullanıcıda.

## K-136 — Ad değişikliğinin ikinci yarısı: sunucu tarafı panely → kadran

**Tarih:** 2 Ekim 2026
**Durum:** CANLIDA (3 Ekim, v0.4.0); GCP'de üç kez prova edildi.
Kullanıcı kararı: "her şey şimdi" (K-130'un "bilerek
değişmeyen" listesinin tamamı). Kod ayrı dalda; önce GCP'de prova, sonra
canlı.

### Neden ayrı ve neden dikkatli

K-130 yalnız marka katmanını değiştirdi. Kalan adlar sunucuda KALICI
durumdur: kullanıcılar, dizinler, veritabanı dosyası, Docker etiketleri,
yedek adları. Bir sed bunları değiştiremez; canlı iki sunucuda (Hetzner,
GCP) bir göç gerekir. Göç yarıda kalabilir; kaldığı yerden sürmeli ve
geri alınabilmeli.

### Ad eşlemesi

| Eski | Yeni |
|---|---|
| `panelyd`, `panely-exec`, `panely-connect`, `panely-caddy` | `kadrand`, `kadran-exec`, `kadran-connect`, `kadran-caddy` |
| kullanıcı/grup `panely`, `panely-client`, `panely-caddy` | `kadran`, `kadran-client`, `kadran-caddy` (uid/gid AYNI) |
| `/var/lib/panely{,-exec,-caddy,-client,-volume-backup}` | `/var/lib/kadran{…}` |
| `/var/lib/private/panely-notify` (DynamicUser durumu) | `/var/lib/private/kadran-notify` |
| `/etc/panely`, `/usr/local/lib/panely`, `/run/panely*` | `/etc/kadran`, `/usr/local/lib/kadran`, `/run/kadran*` |
| `panely.db` (+ `-wal`, `-shm`, `.pre-*`) | `kadran.db` (…) |
| yedek `panely-<damga>.db`, hacim arşivi `panely-hacim-*` | `kadran-<damga>.db`, `kadran-hacim-*` |
| Docker etiketi `panely.*`, imaj `panely/<uyg>`, ağ `panely-<uyg>`, konteyner `panely_*` | `kadran.*`, `kadran/<uyg>`, `kadran-<uyg>`, `kadran_*` |
| protokol paketi `panely.v1` | `kadran.v1` |
| `PANELY_*` ortam değişkenleri, `window.panely` | `KADRAN_*`, `window.kadran` |
| rclone hedefi `[panely-offsite]` | `[kadran-offsite]` |
| birimler (`panelyd.service`, `var-lib-panely-volumes.mount`, …) | `kadrand.service`, `var-lib-kadran-volumes.mount`, … |

Dokunulmayanlar ve nedeni:

- Geçmiş K kayıtları, CHANGELOG'un eski bölümleri, git geçmişi: tarihtir.
- `panely.erkanrzgc.dev`: bir uygulamanın alan adı, ürün adı değil. DNS
  kullanıcının; `app update -domain` ile taşınabilir (K-065, ölçüldü:
  dağıtımsız taşıma).
- Nabız Worker'ının dağıtılmış adı/adresi ve GCP'deki kaynak adları
  (`panely-kurulum` giriş kullanıcısı, `panely-web` güvenlik duvarı
  kuralı): depoda değil, kullanıcının hesaplarında.

### Uyumluluk kırılıyor (bilerek)

- `kadran.v1` kablodaki servis adı. v0.3.0 CLI v0.4.0 sunucuyla, v0.4.0
  CLI v0.3.0 sunucuyla KONUŞAMAZ. Yeni CLI eski sunucuyu tanıyıp "önce
  bootstrap ile yükseltin" der (gRPC `Unimplemented`).
- Portfolio iş akışı: `KADRAN_VERSION` ve `KADRAN_TARGET`
  (`kadran-client@…`) sunucu göçüyle AYNI anda değişmeli. Göç süresince
  portfolio'ya push yapılmaz.
- Masaüstü: Electron kullanıcı verisi dizini paket adından türüyor;
  ilk açılışta eski dizindeki profiller yeniye kopyalanır.

### Kısıtlar

1. **Executor yüzeyi 2498/2500.** Göç ya da iki adı birden tanıyan kod
   `kadran-exec`'e GİRMEZ. Göç root'un `install.sh`'ında.
2. **Kullanıcılar yerinde yeniden adlandırılır** (`groupmod -n`,
   `usermod -l`, istemci için ev dizini de): uid/gid değişmez, dosya
   sahipliği olduğu gibi kalır. Yeni kullanıcı + chown YOK.
3. **`/var/lib/panely-caddy` TAŞINIR**, yeniden yaratılmaz: ACME hesabı ve
   sertifikalar orada. Ölçüt: göç öncesi/sonrası sertifika seri numarası
   aynı.
4. **Docker etiketleri değiştirilemez.** İmajlar yeni adla etiketlenir
   (ucuz, yeniden derleme yok); yeni konteynerleri daemon'un kendi
   iyileştirme yolu kurar (`Rollout.Heal`: eksik replikayı imajdan kurar,
   ağı yaratır). Eski konteynerler, yeniler trafik alana kadar
   SİLİNMEZ: onlar geri dönüş yoludur.
5. **Bağlama birimi:** dosya adı `Where=` yolunun kaçışlı hâli olmak
   zorunda. Eski birim durdurulup devre dışı bırakılmadan `mv` yapılmaz.
6. **authorized_keys:** zorlanmış komut yolları (dağıtım anahtarı dahil)
   yeniden yazılır; kurulum sonrası denetim yeni yolu ister.
7. **Durum doğrulaması:** göçten önce veritabanı anlık görüntüsü;
   `audit verify` iki zincir için önce ve sonra.
8. **Yerel yedek adları:** yeniden adlandırılır (`kadran-…`). Bedeli: uzak
   yedek onları yeni adla BİR KEZ daha yükler (canlıda ~3,4 MB yedek +
   küçük hacim arşivleri). Kazancı: budayıcı tek önek bilir, iki önekli
   kalıcı kod yok.

### Göç sırası (install.sh, eski kurulum algılanınca)

Amaç: sitenin kesintisi yalnız ters vekil değişirken olsun.

1. Algıla: `/usr/local/lib/panely` ya da `panelyd.service` var mı. Yoksa
   göç adımı atlanır (taze kurulum ya da zaten göçmüş).
2. Ön denetim: `panely-client`'ın açık oturumu (ör. süren bir CI
   dağıtımı) varsa DUR. Veritabanı anlık görüntüsü.
3. İmajları yeniden etiketle: her `panely/<uyg>:<sha>` → `kadran/…`.
4. `panelyd`, `panely-exec` ve zamanlayıcıları durdur. **Eski ters vekil
   ve eski konteynerler çalışmaya devam eder: site açık.**
5. `panely` ve `panely-client` kullanıcı/gruplarını yeniden adlandır;
   dizinleri, veritabanını, yedekleri, yapılandırmayı, rclone hedefini,
   bildirim durumunu taşı; eski birimleri kaldır.
6. Yeni birimleri kur, `kadran-exec` ve `kadrand`'ı başlat. Ters vekil
   henüz eski; `kadrand` ona ulaşamaz ama gözetmen yeni konteynerleri
   kurar ve sağlık kapısından geçirir (uzlaştırma başarısız, konteynerler
   ayakta kalır).
7. Her eski çalışan (uygulama, sürüm, replika) için yeni etiketli
   karşılığı çalışana kadar bekle (zaman aşımlı).
8. **Kesinti burada başlar:** `panely-caddy`'yi durdur, kullanıcısını
   yeniden adlandır, dizinini taşı, `kadran-caddy`'yi başlat.
   `kadrand`'ın vekil izleyicisi (K-055) rotaları yeni konteynerlere
   yazar.
9. Yeni rotalar doğrulanınca eski konteynerleri, `panely-*` ağlarını ve
   `panely/*` etiketlerini kaldır. Doğrulanamazsa eskilere DOKUNMA ve ne
   yapılacağını yaz.

Her adım durumuna bakarak karar verir (eski ad var mı, yeni ad var mı);
ikisi birden varsa ve yeni boş değilse DURUR, hiçbir şeyi silmez.

### Geri dönüş

`scripts/rollback-kadran-to-panely.sh` (root, sunucuda): aynı adımlar
ters yönde; ardından v0.3.0 ağacıyla `bootstrap`. GCP'de ölçülecek: göç →
geri dönüş → yeniden göç, her birinde yoklama açık.

### Ölçüm planı

- GCP önce v0.3.0'a getirilir (şu an `15398e8`), Hetzner'e benzetilir:
  hacimli bir uygulama, bir dağıtım anahtarı satırı, uzak yedek (yerel
  rclone hedefiyle), bildirim birimi.
- Ölçütler: yoklamada `200` dışı yanıtların sayısı ve süresi (curl çıkış
  koduyla); sertifika seri numarası; uid/gid ve dosya sahipliği; iki
  zincirin `audit verify`'ı; `/proc/<pid>/exe`; reboot sonrası birimler.
- Canlıdan önce kullanıcıya durum verilir. R2'de `kadran-` öneki için
  kilit ve yaşam döngüsü kurallarını kullanıcı ekler; kilit, uzak yedek
  README'sindeki yöntemle ölçülür.

### Uygulama (dal `kadran-rename`, PR #1)

- Mekanik kısım: `git mv` + toplu değiştirme (tarih dosyaları hariç);
  Türkçe ekler ünlü uyumuna göre (`Panely'nin` → `Kadran'ın`, 'de→'da,
  'dir→'dır, 'ye→'a). `panelyd'nin` gibi okunuşu "-de" olanlara dokunulmadı.
  Yorumları anlamsızlaştıran iki yer elle düzeltildi (K-130'a atıf yapan
  "bilerek değişmedi" cümleleri).
- `internal/bootstrap/goc.sh` (install.sh `source` eder), geri dönüş
  `geri.sh` (göç başlarken sunucuya `/usr/local/lib/kadran/kadran-geri-donus.sh`
  olarak kurulur). Paket ikisini ve seçimli birimlerin dosyalarını taşıyor;
  test betiklerin okuduğu her `$STAGE/<ad>`'ı pakette arıyor.
- `scripts/check-goc-sh.sh` (CI, sahte kökte root'suz) 51 senaryo;
  `scripts/mutate-goc.sh` 25/25 mutant (güvenlik incelemesi ve ikinci
  provadan sonra; ilk provada 37 ve 15'ti). Kullanıcı adlandırma, systemd ve
  Docker adımları gerçek sunucuda ölçüldü (aşağıda).
- CLI: eski sunucu (`Unimplemented`) ve `panely-client@` hedefi için yol
  gösteren hata; protokol 3. Masaüstü: `panely-desktop` profilleri taşınıyor,
  hedefler `kadran-client@` oluyor (4 test).

### GCP provası (3 Ekim): göç → reboot → geri dönüş → yeniden göç

GCP önce v0.3.0 yayın dosyalarıyla kuruldu (ikililer canlıdakiyle birebir:
`ca82f5a7b87a`, `a3c1c1cf9f8b`, `bf8360893f0f`) ve canlıya benzetildi:
hacimli bir uygulama, dağıtım anahtarı satırı, canlının birebir kopyası
`--allow-repo` drop-in'i, uzak yedek (yerel rclone hedefi, test age
anahtarı), hacim yedeği, bildirim (SAHTE Telegram anahtarı).

Provanın canlıya çıkmadan bulduğu üç hata:

1. **Depo beyaz listesi kaybolacaktı.** Canlıda `--allow-repo` (K-056)
   `panely-exec.service.d/10-allow-repo.conf` drop-in'inde. Göç drop-in'leri
   taşımıyordu: yeni executor KISITSIZ açılacaktı ve hiçbir denetim bunu
   görmeyecekti. Şimdi drop-in'ler yeni birime kopyalanıp çevriliyor ve
   executor başlamadan etkin `--allow-repo` eskisiyle karşılaştırılıyor;
   farklıysa göç DURUYOR. GCP'de: "depo beyaz listesi korundu".
2. **Alan adsız uygulama göçü hiç bitirmeyecekti** (danışman yakaladı).
   Temizlik her konteynerin IP'sini Caddy'de arıyordu; rotasız uygulamanın
   IP'si orada olmaz, "tamam" yazılmaz ve sonraki her bootstrap bayat
   kayıtla göçe girerdi. Bitiş temizlikten ayrıldı; temizliğin ölçütü
   "eski konteynerlerin hiçbiri yapılandırmada yok" (okunamazsa silmez).
3. **İlk sürüm 16 sn kesinti verdi.** Günlükten: eski vekil 07:57:49,6'da
   durdu, yeni vekil 56,2'de açıldı (6,5 sn; ~3 sn'si modül denetimi, ~1,6
   sn'si dört `daemon-reload`), sonra 9,5 sn yeni vekil rotasız bekledi:
   rotaları vekil izleyicisinin 10 sn'lik turu yazdı. Düzeltme: vekil
   kurulumu hazırlık/başlatma diye ikiye bölündü (hazırlık eski vekil
   sunarken), eski birimler durdurulmadan devre dışı bırakılıyor, kadrand
   eski vekilden önce durup yenisinden sonra başlıyor; açılış uzlaştırması
   rotaları hemen yazıyor.

Ayrıca: `goc_gerekli` sahte kökte makinenin GERÇEK kullanıcılarına
bakıyordu; GCP'de (eski kurulumlu) testi koşturunca kızardı, CI'da (o
kullanıcılar yok) asla görülmezdi. Geri dönüş `kadran/` imaj etiketlerini
bırakıyordu.

Ölçümler:

- **Göç 1** (rc3): 90 sn, 17/17 kurulum sonrası denetim. Yoklayıcı
  (curl çıkış koduyla) 4 hata, hepsi `exit=7` (443'te dinleyen yok),
  07:57:52–58:03 arası: ~16 sn.
- **Göçten sonra, tabana karşı:** uid/gid aynı (999/988, 997/986,
  994/985); hacimdeki işaret dosyasının sha256'sı aynı; 24 yedek yeni
  adla; iki zincir geçerli (executor 36→42, daemon 37→44); TLS sertifika
  seri numarası aynı (`062D…A503`); authorized_keys iki satırı da yeni
  yolda; eski konteyner/ağ/etiket kaldırıldı. Uzak yedek yeni adla 25
  nesne yükledi (eskiler duruyor). Bildirim, göçte açılıp kapanan
  "vekil uzlaştırılamadı" alarmını (2 olay) göndermeye çalıştı (sahte
  anahtar: 401). Canlıda bu iki mesaj Telegram'a gider.
- **Dağıtım anahtarı göçten sonra:** yalnız test anahtarıyla
  `deploy -commit` başarılı, denetim kaydında `app.deploy` o anahtarın
  parmak iziyle; aynı anahtarla `app show` → PermissionDenied, kapsam dışı
  uygulamaya deploy → PermissionDenied.
- **Reboot:** bütün birimler active, NRestarts 0, hacim kökü
  `nosuid,nodev`, uygulamalar kendiliğinden iyileşti; site çekirdek
  açıldıktan ~52 sn sonra 200 (e2-micro).
- **Geri dönüş:** betik 9 sn, ardından v0.3.0 bootstrap 17/17; uid/gid,
  dizinler, drop-in'ler, beyaz liste, hacim işareti tabanla aynı; iki zincir
  geçerli (57/59). Kesinti ~75 sn (acil durum yolu, belgelendi).
- **Göç 2** (rc5, yeni sıralama): 64 sn, 17/17. Yoklayıcı 80/80 `200`.
  Günlükten gerçek pencere: eski vekil dinleyiciyi 08:10:48,9'da kapattı,
  yeni vekil rotalarla 08:10:50,2'de sunuyordu: **~1,3 sn**. Yoklayıcının
  çözünürlüğü ~1,1 sn olduğu için pencereye denk gelmedi; betiğin raporladığı
  "~4 sn" 1 sn'lik yoklama döngüsüyle şişmiş bir üst sınır.

Sınırlar: GCP'de yalnız `hello` rotalı (portfolio alan adsız), yoklama
onu ölçüyor. Canlıda bütün rotalı alan adları yoklanmalı.

### Güvenlik incelemesi (3 Ekim, provadan sonra)

`goc.sh`, `geri.sh` ve `install.sh` ayrı bir güvenlik incelemesinden
geçti. Executor'ın beyaz listesiz başlayabileceği bir yol bulunmadı. Yeniden
üretilen bulgular ve kararlar (sıra: canlıyı takılı bırakabilir mi):

| # | Bulgu | Karar |
|---|---|---|
| 6 | `goc_temizle` doğrulamadan ÖNCE koşuyordu ve borularının biri (kullanımdaki ağ/imaj) `set -e` altında kurulumu düşürürdü; kalıntı durduğu için sonraki HER kurulum aynı yerde ölürdü, 17 kontrol hiç koşmazdı. | Düzeltildi: temizlik doğrulama geçtikten SONRA (düşerse eski konteynerler, yani son çalışan sürüm, yerinde kalır); her adım uyarıyla sürer. Sahte `docker` ile senaryo + iki mutant. |
| 4 | `goc_uzak_yedek`'in iki sed'i arasında kesilen koşu (rclone.conf çevrilmiş, offsite.conf değil) her yeniden koşuda DURUYORDU; o noktada eski kontrol düzlemi çoktan durmuş olurdu. | Düzeltildi: her dosya kendi durumuna bakıyor; ikisi birden varsa ya da hiçbiri yoksa durur. Canlıda uzak yedek kurulu: bu yol gerçek. |
| 2 | `goc_yerinde_sed` sabit adlı `$f.goc` kullanıyordu; authorized_keys kadran-client'ın `.ssh`'ında, o kullanıcı oraya bir bağ koyup root'a istediği dosyanın üstüne yazdırabiliyordu (yeniden üretildi: kurbanın içeriği değişti, sahibi istemci uid'i oldu). | Düzeltildi: dosya bağsa durur, kopya `mktemp` (O_EXCL, tahmin edilemez ad), `mv -T`. Kalan dar pencere (dizinin sahibi mktemp ile sed arasında kopyayı değiştirebilir) KABUL: kapatmak kopyayı o kullanıcı olarak yazmayı ister; kadran-client'ın tek yetkisi zorlanmış komut. `install.sh`'taki `yonetici_satiri_yaz` aynı sınıftan (v0.3.0'dan beri), ayrı iş: K-137. |
| 3 | Kopya umask'la 0644 açılıyordu: `rclone.conf`'un anahtarı (0640, `/etc/kadran` 0755) bir an kadran-caddy'ye de okunurdu. | Düzeltildi (`mktemp` 0600 doğuruyor); senaryo `chown` anındaki izni ölçüyor. |
| 8 | `goc_onek` bağlı bir `backups` dizinini izliyordu; `backups` daemon'un yazabildiği `/var/lib/kadran` içinde (K-100'ün sınıfı). | Düzeltildi: dizin bağsa durur. |
| 5 | `systemctl show` okunamazsa boş çıktı "beyaz liste yok" sayılıyordu. | Düzeltildi: komut satırı (`argv[]=`) yoksa durur. Beyaz listede "panely" geçen bir depo `s/panely/kadran/g` ile değişir ve karşılaştırma durdurur (güvenli); canlıda yok (`erkanrzgc/portfolio,crccheck/docker-hello-world`, ölçüldü). |
| 9 | Geri dönüş yeni drop-in'leri siliyordu; göçten sonra daraltılmış bir beyaz liste sessizce eskisine dönerdi. | Düzeltildi: drop-in'ler göç kaydına (`yeni-dropin`) alınıyor, uyarı basılıyor. |
| 1 | Göçte eski ve yeni replikalar aynı hacim dizinine birlikte yazar; temizlik reddederse süresiz. | Belgelendi: mavi-yeşil dağıtım da aynı örtüşmeyi yaşıyor, göç yalnız uzatıyor. Tek yazarlı veritabanı tutan uygulamalar göçten önce durdurulmalı (CHANGELOG, README "Known gaps"). Canlıda hiçbir uygulamanın hacmi yok (ölçüldü). |
| 7 | `60-panely.conf` göçün başında siliniyor, yenisi servislerden önce yazılıyor; arada yeniden adlanmış kullanıcının Match bloğu yok. | Kabul: arada kontrol düzlemi zaten kapalı ve `restrict` yönlendirmeyi/PTY'yi yine kapatıyor; bedeli o pencerede denetim parmak izinin boş kalması. Geri dönüşte v0.3.0 bootstrap dosyayı yeniden yazıyor. |

Kanıt: inceleme betiği düzeltilmiş koda karşı yeniden koşturuldu (kopya
`chown` anında 600; kurban dosyası aynı, authorized_keys düz dosya; bağlı
dizin ve bağlı authorized_keys'te DURDU; yarıda kalan koşu tamamlandı; boş
`systemctl` çıktısında DURDU). Kontrol grubu: aynı betik `HEAD`'deki eski
`goc.sh`'ta her saldırıyı yeniden üretti. Hepsi `check-goc-sh.sh`'ta
senaryo ve `mutate-goc.sh`'ta mutant.

### İkinci GCP provası (3 Ekim, inceleme düzeltmeleriyle)

`install.sh`'ın sırası ilk provadan SONRA değiştiği için (temizlik
doğrulamanın arkasına) canlıdan önce yeniden prova edildi. Normal yükseltme
geri dönüş betiğini GÜNCELLEMEZ (onu yalnızca göç kurar); yeni `goc.sh` ve
`geri.sh` sunucuya elle kondu (özetleri depodakiyle aynı).

- **Geri dönüş (yeni betik):** 17 sn. Göçten sonra elle eklenen işaret
  drop-in'i (`kadran-exec.service.d/20-olcum.conf`) silinmedi, göç kaydının
  `yeni-dropin` dizinine alındı ve uyarı basıldı (bulgu 9, sahada).
- **v0.3.0 bootstrap:** 17/17.
- **Göç (rc6, `c0b80c8`):** 57 sn, 17/17; temizlik doğrulamadan SONRA koştu
  ("eski kalıntılar kaldırıldı"). Günlükten pencere: eski vekil 13:18:22,364'te
  durdu, yeni vekil rotalarla 23,076'da sunuyordu: **~0,7 sn**. Yoklayıcı
  62/63 `200`; tek hata 22,327'de (bağlantı sıfırlandı), pencereyle aynı an.
- **Tabana karşı:** uid/gid, hacim işareti, 24 yedek, authorized_keys,
  drop-in'ler, beyaz liste aynı; `rclone.conf`/`offsite.conf` 640
  root:kadran, `authorized_keys` 600; hiçbir dizinde `.goc*` geçici dosyası
  yok; uzak yedek yeni adla koştu (`success`).

Bu prova bir hata daha buldu: **kurulu ama zamanlayıcısı kapalı seçimli
birimler düşüyordu.** Göç yalnızca etkin zamanlayıcıların birimlerini yeni
adla kuruyordu; GCP'de bildirim zamanlayıcısı kapalıydı ve
`kadran-notify.*` birimleri göçten sonra yoktu (eskileri göç kaydında).
CHANGELOG "taşınır" diyordu. Düzeltme: göç, eski adla kurulu olanları da
kaydediyor (`kurulu`), kurulu ∪ etkin olanları kuruyor, yalnızca etkin
olanları açıyor. Senaryo + iki mutant (mutate-goc 25/25).

GCP'de yeniden ölçüldü: geri dönüş → v0.3.0 (17/17; bildirim birimi kurulu,
zamanlayıcı kapalı) → **göç (rc7)** 66 sn, 17/17. "seçimli birim kuruldu,
zamanlayıcısı eskisi gibi KAPALI: kadran-notify"; `kadran-notify.timer`
disabled, offsite ve volume-backup enabled. Pencere (günlük): eski vekil
13:25:17,253'te durmaya başladı, yeni rotalar 18,527'de: ~1,3 sn. Yoklayıcı
58/58 `200`. Geçici dosya kalıntısı 0.

### Canlı göç (3 Ekim, v0.4.0 yayın dosyalarıyla)

Yayın `b216f23` (iki temiz klon aynı `SHA256SUMS`; GitHub'dan indirilip
doğrulandı). GCP önce aynı dosyalarla v0.4.0'a yükseltildi (17/17, göç
tetiklenmedi). Canlı sunucuda önce salt okunur denetim: v0.3.0, üç rotalı
ad 200, hacimli uygulama yok, beyaz liste `erkanrzgc/portfolio,
crccheck/docker-hello-world`, portfolio CI boşta. R2'de `kadran-` öneki
için kilit (30 g) ve yaşam döngüsü (90 g) kuralları eklendi; kilit
sunucunun kendi token'ıyla ölçüldü (kilitli sil/üzerine yaz 409
`ObjectLockedByBucketPolicy`, kilitsiz kontrol silindi).

- **Göç:** 59 sn, 17/17. 3 eski replika, üç zamanlayıcı da etkin ve yeni
  adla yeniden açıldı; drop-in taşındı, beyaz liste korundu; temizlik
  doğrulamadan sonra ("eski kalıntılar kaldırıldı").
- **Kesinti:** günlükten, eski vekil 19:29:50,178'de durmaya başladı, yeni
  vekil üç uygulamayı (`pfprobe portfolio web`) 50,750'de rotaladı:
  **~0,6 sn**. Yoklayıcı üç adı birlikte yokladı: 188/189 `200`; tek hata
  50,526'da (`hello`, bağlantı sıfırlandı), pencerenin içinde.
- **Tabana karşı:** uid/gid aynı (999/988, 996/987, 993/985); 24 yedek
  `kadran-` adıyla, `panely-` 0; authorized_keys iki satırı yeni yolda,
  dağıtım satırının `-deploy=portfolio` kapsamı korundu (yönetici satırı
  bootstrap'ın kendi yenilemesiyle sona geçti); `rclone.conf`/`offsite.conf`
  640 root:kadran; geçici dosya 0; eski konteyner/ağ/birim 0. İki zincir
  geçerli (executor 199 kayıt).
- **Bildirim:** "vekil uzlaştırılamadı" alarmı 19:29:34'te açıldı (yeni
  kontrol düzlemi eski vekil sunarken başladı), 50,757'de kapandı;
  `kadran-notify: 2 alarm olayı gönderildi`.
- **CI:** göçten hemen sonra portfolio'nun `KADRAN_TARGET` sırrı
  `kadran-client@…` yapıldı ve `KADRAN_VERSION: v0.4.0` commit'i push
  edildi. İş akışı v0.4.0 CLI'ını indirip doğruladı, r10'u 55 sn'de canlıya
  aldı; denetim kaydında `app.deploy r10` dağıtım anahtarının parmak
  iziyle. Eski hedef (`panely-client@`) yeni CLI'da yol gösteren hatayla
  reddediliyor.

Denetim kaydında beklenen bir iz: göç sırasında `app.unhealthy` ve
`app.heal BAŞARISIZ` (portfolio, web; pfprobe yalnız günlükte). Yeni kontrol
düzlemi eski vekil sunarken konteynerleri kuruyor; iyileştirmenin son adımı
(vekile rota yazmak) yeni vekil henüz olmadığı için düşüyor, 2 sn sonraki
turda "iyileşti" yazılıyor ve rotalar vekil değişince yazılıyor. Hata değil,
göçün sırasının sonucu.

Göçten sonra uzak yedek elle bir kez koşturuldu (R2, yeni rclone hedefi
`kadran-offsite`): `success`, "yüklendi=30 atlandı=0 başarısız=0" (24
veritabanı + 6 hacim arşivi, `kadran-` adıyla, yeni kilit kuralının
kapsamında); 409 yok. Dış nabız yeni birimle atılıyor (`son-nabiz` 19:37:15,
"nabız atılamadı" 0): Worker sahte "NABIZ YOK" yazmaz.

## K-137 — Kurulum, kadran-client'ın `.ssh`'ında bağları izliyordu

**Tarih:** 3 Ekim 2026
**Durum:** DÜZELTİLDİ, v0.4.1 ile yayınlandı (4 Ekim; PR #4 — #2 tabanı silinince
kapandı, aynı dal). v0.4.0 yayınına yetişmemişti.

### Nasıl bulundu

K-136'nın güvenlik incelemesinin 2. bulgusu: `goc_yerinde_sed` sabit adlı
bir kopyayla kadran-client'ın `.ssh`'ına yazıyordu. Aynı kalıp `install.sh`'ın
`yonetici_satiri_yaz`'ında da vardı ve "ayrı iş" diye bırakılmıştı. Bu kayıt
o iş.

### Neden önemli

`/var/lib/kadran-client` `useradd --create-home` ile kuruluyor: ev dizini ve
`.ssh` kadran-client'ın. Kurulum orada root olarak, yol üzerinden üç şey
yapıyordu. Üçü de Debian 13'te eski koda karşı ölçüldü:

1. `grep -vF … > "$auth_file.yeni"; mv …`: ad sabit. `.yeni`'nin yerine
   bir kurban dosyasına bağ konunca kurbanın içeriği istemcinin kendi
   satırları ve yönetici satırı oldu; authorized_keys'in kendisi de bağa
   dönüştü. Yani root, istemcinin seçtiği bir dosyaya istemcinin seçtiği
   içeriği yazıyordu.
2. `>> "$auth_file"`: authorized_keys bağsa yönetici satırı bağın HEDEFİNE
   eklendi.
3. `install -d -m 0700 -o kadran-client -g kadran-client "$CLIENT_HOME/.ssh"`:
   `.ssh` bağsa `install` HEDEF dizini `kadran-client:kadran-client 0700`
   yaptı. Hedef root'a ait herhangi bir dizin olabilir: bu doğrudan
   yetki yükseltmesi. İşin tanımında yoktu. Yalnız fonksiyonu düzeltmek saldırıyı
   on beş satır yukarı taşırdı; bu yüzden aynı işe alındı.

Aynı blokta ölçülen öteki iki adım: `chown -R kadran-client:kadran-client
.ssh` bağ argümanını İZLEMİYOR (hedef `root:root 755` kaldı; GNU `chown -R`'nin
varsayılanı `-P`). `chmod 0600 "$auth_file"` İZLİYOR (hedef 600 oldu). O
artık fonksiyon dosyayı yerine koyduktan SONRA koşuyor; ancak aşağıdaki
yarış penceresinde ulaşılabilir.

Tehdit modeli K-136'yla aynı: kadran-client'ın tek yetkisi zorlanmış komut
(`kadran-connect`). Bağ koyabilmesi için önce o yolun aşılmış olması gerekir.
Bu bir derinlemesine savunma katmanı; ama o katman aşıldığı anda kurulum
root'a giden yolu açıyordu.

### Düzeltme

- `yonetici_satiri_yaz`: authorized_keys bağsa ya da düzenli dosya değilse
  (FIFO, dizin) DURUR. Yeni içerik bütünüyle bir `mktemp "$auth_file.XXXXXX"`
  kopyasına yazılır (O_EXCL, tahmin edilemez ad, 0600): önce `grep -vF` ile
  eski satırlar, arkasından yönetici satırı. Dosya varsa sahiplik ve izin
  `--reference` ile aktarılır, kopya `mv -fT` ile yerine konur. Yol üzerinden
  yazma kalmadı. Bu yüzden sabit bağ (hardlink) da artık izlenmiyor.
- Fonksiyon kurulumda `|| die` bağlamında çağrılıyor ve bash orada `set -e`'yi
  fonksiyonun İÇİNDE de kapatıyor. Bu yüzden her adım kendi hatasını
  denetliyor. grep'in 1'i ("satır kalmadı": dosyada yalnız bu anahtar vardı)
  başarı sayılıyor, 2'si (okuma hatası) kurulumu durduruyor. Eski kod `|| true`
  ile yutuyordu. Yeni kod grep'i HER koşuda çalıştırdığı için yutulan bir
  okuma hatası dağıtım satırlarını sessizce silerdi.
- `ssh_dizini_hazirla <dizin> <kullanıcı> <grup>`: `.ssh` bağsa DURUR; değilse
  eskisi gibi `install -d`.
- K-131'in tek satır ve CR denetimleri aynen kaldı: 1 döner, çağıran "tek
  satır" iletisiyle durur.

Bilinçli davranış farkları:

- Eskiden anahtar dosyada yoksa satır `>>` ile ekleniyordu. Son satırı satır
  sonu taşımayan bir dosyada yönetici satırı önceki satıra YAPIŞIYOR, ikisi
  de bozuluyordu (senaryo eski kodda kırmızıydı). Şimdi her satır kendi
  satırında.
- Yeni dosya 0600 doğuyor. Eskiden umask'la 0644 doğup çağıranın `chmod`'unu
  bekliyordu.

### Kanıt

KIRMIZI: yeni senaryolar eski `install.sh`'a karşı, Debian 13'te, root ve
uid 1000 ile koşturuldu:

```
  ✗ önceden konmuş ak.yeni bağı İZLENMİYOR, kurban aynı kalıyor
  ✗ authorized_keys bağsa kurulum DURUYOR, kurbana dokunulmuyor
  ✗ authorized_keys düzenli dosya değilse (FIFO) DURUYOR, takılmıyor
  ✓ yalnız yönetici satırı varken de DEĞİŞİYOR (grep'in 1'i hata değil)
  ✗ authorized_keys yokken 0600 doğuyor
  ✗ son satırı satır sonu taşımayan dosyada satırlar YAPIŞMIYOR
```

`.ssh`'nin kırmızısı yukarıdaki ayrı ölçüm: o adım fonksiyon değildi, senaryo
ona doğrudan bağlanamazdı. Kalıcı karşılığı bir kontrol grubu: "KONTROL:
korumasız install -d bağlı .ssh'nin HEDEFİNİ değiştirir".

YEŞİL: `check-install-sh.sh` root'ta ve uid 1000'de tamamen yeşil;
`go test ./internal/bootstrap/` geçiyor. Okuma hatası senaryosu root'ta
kurulamıyor (root 000 izinli dosyayı da okur). CI bu betiği root'suz
koşturuyor; orada her seferinde ölçülüyor.

Mutasyon: yeni `scripts/mutate-install.sh`. `check-install-sh.sh`'ı şimdiye
kadar hiçbir mutasyon betiği koşturmuyordu. 8 mutant var: altısı bu kaydın
korumaları, ikisi K-131'in tek satır ve CR denetimleri. uid 1000'de 8'in 8'i
yakalandı. Her mutantın düşürdüğü senaryo tek tek okundu ve her biri
kendi senaryosuyla yakalanıyor. Root'ta okuma hatası mutantı "ölçülmedi"
diye basılıyor.

### Kalan pencere ve sonraki iş

Denetim ile kullanım arasında dizinin sahibi adları değiştirebilir:

- `.ssh` `[ -L ]` ile `install -d` arasında bağa çevrilirse yükseltme geri
  gelir.
- authorized_keys `[ -L ]` ile `grep` arasında bağa çevrilirse root bağın
  hedefini OKUR. İçerik yeni authorized_keys'e girer ve hemen ardından
  `chown -R` onu kadran-client'a verir: root'un okuyabildiği bir dosya sızar.
- Geçici ad `mktemp` ile yazma arasında değiştirilirse durum `goc_yerinde_sed`'in
  kabul edilen penceresiyle aynı.

K-136'nın gerekçesiyle KABUL: pencere dar, saldırgan önce zorlanmış komutu
aşmalı ve bu kod yalnız yönetici `bootstrap` koşturduğunda çalışıyor.

Pencereyi kapatan iş: `.ssh` ve authorized_keys işlemlerini kadran-client
olarak yapmak (`setpriv --reuid kadran-client`; `install.sh` doğrulamada
zaten kullanıyor). O kullanıcının koyduğu bir bağ kendi yetkisinden fazlasını
açamaz. `kadran key`'in uzak betiği (`keys.go`, `remoteKeys`) de aynı dizinde
root olarak yol üzerinden çalışıyor: `mktemp` kullanıyor, ama `[ -f ]`, `cat`
ve `chown --reference` bağı izler. ÖLÇÜLMEDİ; ayrı iş.

**Güncelleme (K-139):** `install.sh`'taki üç pencere kapandı; `.ssh` ve
authorized_keys artık kadran-client olarak yazılıyor. `goc_yerinde_sed`'in
penceresi KABUL kalıyor. `remoteKeys` K-140'ta kapandı.

## K-138 — Yükseltme, kurulu seçimli birimleri güncellemiyordu

**Tarih:** 4 Ekim 2026
**Durum:** DÜZELTİLDİ (PR #5, `96e0c73`); v0.5.0 ile yayınlandı (ayrı bir
v0.4.2 çıkmadı).

### Nasıl bulundu

v0.4.1 Hetzner'a `bootstrap` ile kuruldu (K-126, "Canlı ölçüm"). Daemon
çapayı yazdı, ama ilk uzak yedek koşusu onu yüklemedi. Sunucudaki
`/usr/local/lib/kadran/offsite/kadran-offsite.sh`, 3 Ekim 19:29'daki göçün
kurduğu v0.4.0 betiğiydi: sha256 `352b55a4…`, v0.4.1'inki `ec643c46…`.
v0.4.1 betiği elle kurulunca çapa yüklendi.

### Sebep

`install.sh` seçimli birimlere hiç dokunmuyor: uzak yedek, hacim yedeği ve
bildirim. Onları ya kullanıcı elle kuruyor (`deploy/offsite/README.md`) ya
da v0.4.0 göçü (`goc_secimli`). Normal yükseltme betikleri ve birim
dosyalarını eski sürümde bırakıyor. Bu şimdiye kadar görünmedi, çünkü
v0.4.0'dan sonra bu betiklerden yalnız biri değişti, o da K-126 C ile.

Etkisi: yükseltilen her sunucuda çapalar sunucuda kalıyor, R2'ye gitmiyor.
`audit verify -anchors` "hiçbir çapa denetlenmedi" deyip 1 ile çıkıyor; sessiz
değil, ama sebebi göstermiyor. v0.4.1'in yayın notu "sonraki koşu yükler"
diyordu. Not düzeltildi ve elle kopyalama adımı eklendi.

### Düzeltme

`secimli_guncelle` (`goc.sh`), göç olmayan her kurulumda (`install.sh`'ta
`goc_bitir`'in `else` dalı) koşuyor:

- Kurulu sayılan: zamanlayıcı dosyası `/etc/systemd/system`'de olan seçimli
  birim. Göçün kurulu tespitiyle aynı ölçüt (`goc_kurulu_secimliler`).
- Betik, belge ve birim dosyaları paketten yeniden kuruluyor. Kurma işi
  göçünkiyle aynı fonksiyon: `secimli_dosyalari_kur`, `goc_secimli`'den
  çıkarıldı. İki yol ayrı kopyalar tutsaydı biri yine geride kalırdı.
- Zamanlayıcı açılmıyor, kapatılmıyor; yalnız `daemon-reload`.
- Maskelenmiş birim (`/dev/null`'a bağ) atlanıyor: üstüne gerçek birimi
  yazmak maskeyi sessizce kaldırırdı.
- Operatörün ayarları drop-in'de durduğu için korunuyor. Birim dosyasının
  kendisini düzenleyen, değişikliğini kaybeder; göçte de böyleydi.

Çalışan bir oneshot'ın betiğini değiştirmek güvenli: `install` yeni bir
inode yazıyor, çalışan bash eskisini okumaya devam ediyor. Debian 13'te
ölçüldü: inode değişti; kurulum sırasında koşan betik kendi (eski) son
satırını bastı.

**Sınama:** `check-goc-sh.sh` 6 yeni senaryo, 57/57: kurulu iki birimin
bütün dosyaları pakettekiyle aynı; kurulu olmayan kurulmuyor; systemctl'e
yalnız `daemon-reload` gidiyor; hiç birim yokken hiçbir şey kurulmuyor ve
systemctl çağrılmıyor; maskelenmiş birim bağ olarak kalıyor; `install.sh`
çağrıyı tek yerde, `else` dalında ve doğrulamadan önce yapıyor.
`mutate-goc.sh` 6 yeni mutant, 31/31 yakalandı: çağrının silinmesi (v0.4.1'in
canlı hatası), kurulu denetiminin kalkması, maskenin ezilmesi,
`daemon-reload`'un düşmesi, güncellemenin zamanlayıcıyı açması, betiğin
kurulmaması.

**GCP provası (4 Ekim):** v0.4.1 kurulu test sunucusu bu dalın CLI'ıyla
yükseltildi (betikler CLI'a gömülü; `-repo` yalnız birim ve belgeleri
veriyor, ilk deneme bu yüzden eski betikle koştu ve hiçbir şey
değiştirmedi). 17/17; üç seçimli birim için "güncellendi" satırı; uzak yedek
betiği `352b55a4…` → `ec643c46…` (paketteki); üç zamanlayıcı yine `disabled`;
`kadran-offsite.service.d/olcum.conf` drop-in'i yerinde ve etkin. Ardından
uzak yedek bir kez koşturuldu: 3 çapa yüklendi, başarısız 0.

## K-139 — authorized_keys ve .ssh kadran-client olarak yazılıyor

**Tarih:** 5 Ekim 2026
**Durum:** DÜZELTİLDİ, v0.5.1 ile yayınlandı (PR #7, `ca7bc5b`). GCP'de ölçüldü (5 Ekim,
aşağıda "GCP provası") ve Hetzner'da CANLIDA (5 Ekim 14:23 UTC, aşağıda
"Canlı (Hetzner)").

### Neden

K-137 kurulumun kadran-client'ın `.ssh`'ında bağ izlemesini durdurdu ama
yazmayı root yapmaya devam etti. K-137'nin "Kalan pencere" bölümü üç yolu
kayda geçirdi: denetim ile kullanım arasında dizinin sahibi bir adı bağa
çevirirse root bağın HEDEFİNDE çalışıyordu. `.ssh` için bu, yükseltmenin geri
gelmesiydi; authorized_keys için root'un bağın hedefini okuyup içeriği
o kullanıcının dosyasına koymasıydı. Gövdedeki `chmod 0600 "$auth_file"` de
bağı izliyordu.

Pencereyi daraltmak yerine kapatan iş K-137'de yazılıydı: işi o kullanıcının
kimliğiyle yapmak. Bağın hedefi onun erişemediği bir dosyaysa işlem düşer.

### Düzeltme (`internal/bootstrap/install.sh`)

- `istemci_olarak <kullanıcı> <grup> <komut|fonksiyon> …`: root'ta
  `setpriv --reuid … --regid … --clear-groups` (doğrulama adımlarının
  kullandığı biçim), `env -i PATH=…` ve `cd /`. Fonksiyon `declare -f` ile
  yeni bir bash'e taşınıyor; `die` gitmiyor, fonksiyon çıkış koduyla
  konuşuyor. Root'suzken yalnız kendi kimliğini kabul ediyor: bu sınama
  düzeneği için. Başka bir kullanıcı istenirse 1 dönüyor.
- `ak_yaz_istemci`: `mktemp` + `grep -vF` + satır + `mv -fT`. Kullanıcı
  olarak koşuyor. Dosya o kullanıcının ve 0600 doğuyor; K-137'deki
  `chown/chmod --reference` kalktı.
- `yonetici_satiri_yaz`: root yalnız anahtar dosyasını okuyor (`$STAGE` 0700,
  kullanıcıya kapalı), K-131'in tek satır ve CR denetimlerini ve K-137'nin bağ
  denetimini yapıyor. Yazma `ak_yaz_istemci` ile. Çıkış kodları ayrı
  iletilere çevriliyor; 1 yalnız "tek satır" için kalıyor.
- `ssh_dizini_hazirla`: bağ denetimi root'ta, `install -d -m 0700` kullanıcı
  olarak.
- Gövdedeki `chown -R kadran-client:kadran-client .ssh` ve `chmod 0600` kalktı.
  Kurulum adımı o ev dizininde root olarak artık hiçbir şey değiştirmiyor.
  İki yol hâlâ root olarak yazıyor (aşağıda, kapsam dışı): aynı `bootstrap`
  koşusunda v0.3.x ve öncesinden göçte `goc_ak`, ve `kadran key add/remove`
  (sonra K-140'ta kapandı).

### Davranış farkı

Root'a ait bir authorized_keys'i ya da `.ssh`'yi kullanıcı düzeltemez. Kurulum
durur, dosyaya dokunmaz ve `chown kadran-client: <yol>` önerir. Eskiden root
`chown -R` ile sessizce düzeltiyordu. Kadran'ın kurduğu bir sunucuda bu dosyalar
kullanıcının. Elle root olarak düzenlenmiş bir dosya bu durumu üretir. İki
canlı sunucudaki sahiplik henüz ÖLÇÜLMEDİ; yükseltmeden önce salt okuma
bakılacak.

### Kanıt

`scripts/check-install-sh.sh` yeni bölümü (yalnız root: gerçek bir kullanıcı
ve setpriv). Pencere deterministik kurulamadığı için yazıcı denetimsiz
çağrılıyor; denetimin kaçırdığı durumun aynısı. Bağın hedefi root'un 0600
dosyası:

```
== kadran-client olarak yazma (K-139) ==
  ✓ ssh_dizini_hazirla: .ssh istemcinin, 0700
  ✓ yonetici_satiri_yaz: yeni authorized_keys istemcinin, 0600
  ✓ yükseltme: dağıtım satırı istemci olarak okunup KORUNUYOR
  ✓ pencerede konan bağ: istemci root'un dosyasını OKUYAMIYOR, sır sızmıyor
  ✓ KONTROL: aynı yazıcı root olarak koşunca bağın hedefini okuyup istemcinin dizinine yazar
  ✓ pencerede bağa dönen .ssh: istemci olarak install -d root'un dizinini DEĞİŞTİRMİYOR
  ✓ root'a ait authorized_keys: kurulum DURUYOR, dosyaya dokunulmuyor
  ✓ root'a ait .ssh: kurulum DURUYOR, dizine dokunulmuyor
```

KIRMIZI: eski kodun fonksiyon adları değiştiği için yeni senaryolar ona
doğrudan bağlanamıyor. Eski davranış "yazan root" olduğu için aynı ağaçta
`setpriv` öneki kaldırılarak ölçüldü (Debian 13 konteyneri, root): yeni
senaryoların yedisi ✗, KONTROL ✓. `.ssh` için root'un `install -d`'sinin bağı
izlediğini K-137'nin kontrol grubu zaten gösteriyor.

`.ssh` senaryosunun da kendi kontrol grubu var: K-137'nin "KONTROL: korumasız
install -d bağlı .ssh'nin HEDEFİNİ değiştirir".

Mutasyon (`scripts/mutate-install.sh`, 12 mutant): dördü yeni.
- `istemci_olarak`'ın root'suz kapısı: yalnız root'suz koşuda ölçülüyor.
- Üç root mutantı: setpriv atlanıyor, yazıcı root olarak çağrılıyor, `.ssh`
  root olarak kuruluyor. Root'ta ya da `KADRAN_TEST_REAL_SUDO=1` ile
  ölçülüyor.

| Kip | Sonuç |
|---|---|
| root | 10 yakalandı; 2 "ölçülmedi" (okuma hatası, root'suz kapı) |
| uid 1000, sudo yok | 9 yakalandı; 3 root mutantı "ölçülmedi" |
| uid 1001 + parolasız sudo + `KADRAN_TEST_REAL_SUDO=1` (CI taklidi) | 12/12 yakalandı |

CI: `check-install-sh.sh` bir kez de `sudo env KADRAN_TEST_REQUIRE_ROOT=1` ile
koşuyor; root bölümü orada atlanamaz. Mutasyon adımı zaten
`KADRAN_TEST_REAL_SUDO=1` taşıyor; `mutate-install.sh` her ölçümde root
koşusunu da yapıyor ve sudo yoksa duruyor. `go test ./internal/bootstrap/`
geçiyor; metin testi artık çağrıların `kadran-client kadran-client` ile
yapıldığını da arıyor.

### Ön kontrol ve GCP provası (5 Ekim, kullanıcı onayıyla)

Salt okuma, iki sunucu: `/var/lib/kadran-client`, `.ssh` ve authorized_keys
hepsi `kadran-client:kadran-client`, `.ssh` 700, dosya 600; `setpriv` var
(Hetzner util-linux 2.39.3, GCP 2.41.5); `fs.protected_hardlinks=1`. Yeni kod
ikisinde de "root'a ait" diye durmaz.

GCP (v0.5.0 → `d9a48b9` derlemesi, `bootstrap -sudo`, K-139 + K-140 birlikte):

- Kurulum 19/19 ✓, 0 ✗, uyarı yok. Ters vekil `1b77b9f9bffd` (v0.5.0 ile aynı),
  yeniden başlamadı; kurulum boyunca saniyelik yoklama 31/31 200.
- authorized_keys yeniden yazıldı (mtime kurulum anı): `kadran-client` 600,
  `.ssh` 700, sıralı içerik özeti önce/sonra aynı (`87ff4634e71a2f10`).
- `kadran status kadran-client@…` yeni sürümle bağlandı; sshd günlüğünde
  "bad ownership" ya da "authentication refused" yok.
- K-140: geçici bir anahtar `key add -deploy hello -sudo` ile eklendi (dosya
  `kadran-client` 600 kaldı), `key list` iki satır gösterdi, o anahtarla SSH
  kimlik doğrulaması geçti; `key remove` sonrası aynı anahtar "Permission denied",
  dosya özeti yine `87ff4634e71a2f10`, yönetici girişi ve uygulama 200.
- Geçişin gerçek sunucuda olduğu: aynı uzak betik `sudo` ile, root'a ait 0600
  geçici bir dosyada koşturuldu. Kullanıcı `kadran-client` iken "okunamıyor",
  çıkış 7. KONTROL olarak kullanıcı `root` iken (geçiş yok) dosyanın içeriği
  basıldı, çıkış 0. Geçici dosyalar silindi.

### Canlı (Hetzner, 5 Ekim, kullanıcı onayıyla)

v0.5.0 → v0.5.1 yayın dosyalarından (`indir` + `sha256sum -c`, etiket ağacı),
`bootstrap root@…`:

- 31 sn, 19/19 ✓, 0 ✗; ters vekil değişmedi, yeniden başlamadı. Üç adreste
  (`kadran.erkanrzgc.dev`, `hello.localhost`, `pf.localhost`) kurulum boyunca
  yoklama 111/111 200.
- authorized_keys kurulum anında yeniden yazıldı: `kadran-client` 600, `.ssh`'de
  geçici dosya kalmadı, sıralı içerik özeti önce/sonra aynı (`e6f6eb5977f0ef8a`);
  `kadran key list` (v0.5.1 aracı, K-140 yolu) yönetici + `portfolio` dağıtım
  satırını gösteriyor.
- Önce/sonra dökümünde (sürüm, servisler, kasa anahtarı, `env_seal`, değer
  sayıları, veritabanı dosyaları, `--allow-repo` drop-in'i, üç zamanlayıcı)
  fark yalnız sürüm satırı ve WAL aktarımının değiştirdiği veritabanı boyutları.
  `kasa açık` aynı alıcıyla, `muhurlenen_deger=0`. sshd günlüğünde sahiplik
  hatası 0, başarısız birim 0.

### Ölçülmeyenler ve kapsam dışı

- `env -i` ve `cd /` hijyen. Kaldırılsalar hiçbir senaryo kızarmaz; mutant
  yok.
- Pencerede bir FIFO konursa `grep` kullanıcı olarak takılır ve kurulum
  bekler. Bu yetki değil, kesinti; saldırgan önce zorlanmış komutu aşmış
  olmalı. KABUL.
- `goc.sh`'ın `goc_yerinde_sed`'i (ve `geri.sh`'taki tersi) aynı sınıftan,
  K-136'nın gerekçesiyle KABUL kalıyor. Yalnız v0.3.x ve öncesinden yükseltmede
  bir kez koşuyor. Göç sınaması sahte kökte ve root'suz; kullanıcı değiştirmeyi
  taşımıyor.
- `kadran key`'in uzak betiği (`keys.go`, `remoteKeys`) aynı dizinde hâlâ root
  olarak yol üzerinden çalışıyor (K-137'nin son paragrafı). Ayrı iş: K-140'ta
  kapandı.

## K-140 — `kadran key` authorized_keys'e kadran-client olarak dokunuyor

**Tarih:** 5 Ekim 2026
**Durum:** DÜZELTİLDİ, v0.5.1 ile yayınlandı (K-139 ile aynı PR #7). GCP'de
ölçüldü (5 Ekim, K-139'un "GCP provası"); Hetzner'da CANLIDA (K-139'un "Canlı
(Hetzner)").

### Neden

K-137'nin son paragrafı ve K-139'un kapsam dışı notu: `kadran key`'in uzak betiği
(`keys.go`, `remoteKeys`) kadran-client'ın `.ssh`'ında root olarak, yol üzerinden
çalışıyordu. Burada bağ denetimi HİÇ yoktu; pencere bile gerekmiyordu. `[ -f ]`,
`cat` ve `chown --reference` bağı izliyordu: authorized_keys root'un bir dosyasına
bağ olursa `list` o dosyayı yöneticiye basıyor, `add` onu yeni authorized_keys'e
kopyalıyordu. `kadran key` her dağıtım anahtarı işleminde koşuyor; `bootstrap`'tan
sık.

### Düzeltme (`internal/bootstrap/keys.go`)

- Betik root olarak başlıyor (SSH ya da `-sudo`) ve kendini dosyanın sahibi olarak
  yeniden koşturuyor: `setpriv --reuid/--regid --clear-groups`, `env -i`, `cd /`,
  `bash -c "$BASH_EXECUTION_STRING"`. Geçiş yalnız root'ken ve hedef root değilken
  yapılıyor; çocuk süreçte koşul yanlış, döngü yok.
- Kullanıcı ilk argüman. Go tarafında `keysOwner` (üretimde `clientUser`); testler
  kendi uid'ini veriyor. `TestClientPathsMatchInstallScript` install.sh'ın hesabı
  bu adla kurduğunu da arıyor.
- Root'ken kullanıcı yoksa (hiç kurulmamış sunucu) geçişten önce 3 ve "önce kadran
  bootstrap" iletisi; yoksa `setpriv`'in kendi hatası görünürdü. GCP provasından
  SONRA eklendi (danışman incelemesi); yalnız gerçek-sudo testinde ölçüldü.
- Okunamayan dosyada yeni çıkış kodu 7 ve `chown` öneren ileti. Root'a ait bir
  authorized_keys'i `kadran key` artık reddediyor (K-139'un davranış farkıyla aynı).
- `replace()`: `chown --reference` kalktı (dosya o kullanıcının doğuyor), `mv -fT`.
- `remove`: `grep -vF … || true` okuma hatasını da yutuyordu; artık yalnız 1
  ("satır kalmadı") kabul. Mutant yok: `-r` denetiminden sonra okuma hatası
  deterministik kurulamıyor.

### Kanıt

`TestKeyOpsRunAsClientUnderRealSudo` (`keys_linux_test.go`): gerçek sudo, gerçek bir
kullanıcı (`useradd`), sahte ssh `sudo -n --` önekini DÜŞÜRMÜYOR. Yalnız
`KADRAN_TEST_REAL_SUDO` ile koşuyor; CI'ın Linux test işi ve mutasyon adımı bunu
veriyor.

KIRMIZI: önce yalnız kullanıcı argümanı ve `-r` denetimi eklendi, geçiş YOK (Debian 13
konteyneri, uid 1001 + parolasız sudo):

```
--- PASS: TestKeyLifecycleWithRealBash
…
keys_linux_test.go:299: bağlı authorized_keys listelendi (root olarak okundu): [{Role: … body:}]
--- FAIL: TestKeyOpsRunAsClientUnderRealSudo
```

YEŞİL (geçiş eklendikten sonra): yaşam döngüsü (ekle, listele, sil), dosya o
kullanıcının ve 0600. Bağda: `list` "okunamıyor" diyerek reddediliyor ve sırrı
taşımıyor, `add` reddediliyor, bağ yerinde, root'un dosyası aynı, sır kullanıcının
dizinine düşmüyor. Öteki anahtar testleri root'suz ve root'ta (geçişsiz yol) yeşil.

Mutasyon (`scripts/mutate-keys.sh`, 17 mutant; üçü yeni: geçiş yok, kullanıcı
yokken ileti yok, `-r` yok): CI taklidinde (uid 1001 + parolasız sudo +
`KADRAN_TEST_REAL_SUDO=1`) 17/17 yakalandı. Değişken yokken üç yeni mutant
"ölçülmedi" diye basılıyor.
`golangci-lint` v2.12.2 değişen paketlerde 0 sorun.

### Kapsam dışı

- `goc_yerinde_sed` (göç) K-136'nın gerekçesiyle KABUL kalıyor (K-139).
- `env -i` ve `cd /` burada da hijyen; mutant yok.

## K-141 — CLI İngilizce

**Tarih:** 5 Ekim 2026
**Durum:** 1. aşama PR #8 (CI 10/10, mutasyon 27/27), 2. aşama PR #9 (`fa4f77a`),
3. aşama PR #10 (`1f1c028`) birleşti; 4. aşama K-142 ile (masaüstü, dal
`masaustu-temel`); 5. aşama K-150 ile (journal, alarm, Telegram; kullanıcı
14 Ekim'de "hepsini yap" dedi).

### Neden

Depo herkese açık, README İngilizce; ama CLI'ın bütün çıktısı Türkçeydi. README'nin "Known
gaps" listesindeki en görünür eksik buydu. Kullanıcı istedi (5 Ekim).

### Karar

- **Yalnız İngilizce.** Dil seçimi (`KADRAN_LANG`) yok: istenmedi, test matrisini ikiye
  katlardı.
- Kullanıcıya görünen metin çevrilir. Kod yorumları, `docs/decisions.md`, testlerin tanı
  mesajları ve test adları Türkçe kalır: çevredeki kodla aynı dil.
- Önce **metin-sözleşmesi taraması**: üretim kodunda bir mesajın içeriğine bakıp karar
  veren yer var mı? `cmd/kadran`, `internal/client`, `internal/bootstrap` (Go), masaüstü:
  YOK. Metne bakanlar yalnız testler ve `scripts/e2e-cli-runner.sh`; metinle aynı değişiklikte
  güncellendi. Dosya biçimleri DOKUNULMADI: çapanın `.capa` uzantısı ve `kadran-capa 1`
  başlığı uzak yedek betiğiyle sözleşme.
- Aşamalar (her biri ayrı PR, CI yeşil):
  1. CLI'ın kendi ürettiği metin: `cmd/kadran`, `internal/client`, `bootstrap`'ın Go
     tarafı, CLI'a gömülü uzak betikler (`remoteKeys`, yükleme), CLI'ın kullandığı
     `internal/anchor`, `internal/domaincheck`, `internal/connproto`.
  2. `install.sh`/`goc.sh`/`geri.sh` çıktısı ve `deploy/*` betikleri + README'leri
     (sunucu paketiyle gider).
  3. Sunucunun gRPC ile CLI'a dönen hata metinleri (`internal/api`, store, deploy). Eski
     sunucu Türkçe hata vermeye devam eder; CHANGELOG bunu söylüyor.
  4. Masaüstü arayüzü.
  5. Journal, alarm ve Telegram metinleri: K-108/K-114 sözleşmesine bağlı, operatöre
     yönelik. Çevrilip çevrilmeyeceği kullanıcıya sorulacak.

### 1. aşama

~450 dize (25 dosya ve 3 iç paket). Bilinçli iki değişiklik:

- Zincir durumu etiketleri `VALID` / `BROKEN` / `UNVERIFIABLE` / `UNKNOWN`. Kırık zincir
  `INVALID` değil `BROKEN`: `VALID`, `INVALID`'in alt dizesi olurdu ve `grep VALID` iki
  durumu ayırt edemezdi (E2E betiği tam bunu yapıyor).
- Süre birimleri `d h m s` (eskiden `g sa dk sn`).

Alt komut listesi testi (`TestUsageListsEverySubcommand`) hata mesajındaki listeyi " veya "
ile bölüyordu; " or " oldu. `mutate-keys.sh`'ın iki iğnesi uzak betiğin mesajına bakıyordu,
metinle birlikte güncellendi.

### Kanıt

- `go test ./...` yeşil (Debian 13 konteyneri).
- Koruma: `cmd/kadran/english_test.go` (`TestCLIMessagesAreEnglish`) altı paketin üretim
  kodundaki dize sabitlerinde Türkçe harf arıyor (`go/parser`). KIRMIZI ölçüldü: kopya
  ağaçta `internal/client`'a `"anahtar bulunamadı"` eklenince düşüyor. Kontrol grubu:
  denetlenen dosya sayısı 20'nin altına inerse (yollar kaymışsa) düşüyor. Türkçe harfsiz
  Türkçe ("kapsam", "uygulama") yakalanmaz; o yüzden ayrıca sözcük listesiyle taranıp
  okundu.

**Çevirinin sessizce öldürdüğü denetimler.** "Çıktıda X GEÇMESİN" biçimindeki bir test
(`!Contains` değil `Contains` → hata), X Türkçe kalıp çıktı İngilizce olunca HER ZAMAN
geçer ve hiçbir şey ölçmez. Bu ancak mutasyonla görüldü: `mutate-domaincheck`'in "ssh
takma adı çözülmüyor" mutantı yakalanmadı, çünkü test stderr'de `bilinmiyor` olmamasını
istiyordu. Aynı türden ikinci ölü denetim `sudo_test.go`'da (`bulunamadı`) bulundu. İkisi
de İngilizce metne çevrildi; 1. aşama paketlerinin testlerinde Türkçe dizeyle yapılan
bütün `Contains`/`HasPrefix` denetimleri tarandı. Kalanlar sahte sunucu metni, test verisi
ya da henüz çevrilmeyen kurulum betiği çıktısı (2. aşama).

Mutasyon iğneleri: `mutate-keys` (3), `mutate-bootstrapssh` (1), `mutate-domaincheck` (3),
`mutate-anchor` (1) eski Türkçe metni arıyordu; ilk koşuda "UYGULANAMADI" diye düştüler
(tek eşleşme kapısı, K-127, tam bunun için var) ve metinle aynı değişiklikte düzeltildi.

Mutasyon, CI taklidi (uid 1001 + parolasız sudo + `KADRAN_TEST_REAL_SUDO=1`, Debian 13
konteyneri, `zstd`/`age`/`sqlite3` kurulu): 1. aşama dosyalarına dokunan dokuz betiğin
(`anchor`, `appshow`, `authz`, `bootstrapssh`, `client`, `domaincheck`, `goc`, `keys`,
`install`) hepsinde "Bütün mutasyonlar yakalandı". `go test ./...` 26/26 paket yeşil;
`GOOS=windows go vet` CLI paketlerinde temiz.

### 2. aşama: sunucu betikleri

`install.sh`, `goc.sh`, `geri.sh`, `kasa-coz.sh`, `deploy/offsite/kadran-offsite.sh`,
`kadran-volume-backup.sh` çıktısı ve `deploy/offsite/README.md` İngilizce (~230 satır).
`kadran-notify.sh` 5. aşamada: Telegram metni ve günlük sözleşmesi.

Sözleşme taraması: alarm göndericisi yalnız `msg=ALARM` anahtarına bakıyor; bu betiklerin
çıktısını hiçbir kod okumuyor. Bilinçli kararlar:

- `OFFSITE_PRUNE=evet|hayir` DEĞİŞMEDİ: kullanıcının `offsite.conf` dosyasındaki değer.
  Belge ve hata iletisi anlamını söylüyor.
- sshd drop-in'inin içindeki yorumlar Türkçe kaldı: sunucudaki dosyanın içeriği, ekran
  çıktısı değil. (Kurulum drop-in'i her koşuda yeniden yazıp sshd'yi koşulsuz yeniden
  yüklüyor; çevirmek bir şey bozmazdı, yalnız kapsam dışı.)
- Uzak yedek özet satırı `summary: uploaded=… skipped=… failed=…` oldu. Günlüğü bununla
  arayan bir şey varsa güncellenmeli (CHANGELOG).
- Kullanıcı hesaplarının açıklama alanı (`--comment`, `usermod -c`) İngilizce. Yalnız yeni
  kurulumda ve göçte yazılıyor; kurulu sunucularda eski açıklama kalır, işlevi yok.

Metne bağlı yapılar metinle birlikte güncellendi: `freshserver_test.go` `install.sh`'ın
bölüm başlıklarını (`step "Services"`) yapı işareti olarak arıyordu; `check-goc-sh.sh` hem
bölüm başlığını hem kendi kontrol mutantının `sed` iğnesini; `mutate-goc.sh`'ın beş iğnesi
ve `mutate-anchor.sh`'ın uzak yedek etiketine bakan iğnesi. `check-goc-sh`'ın "kalıntılar
kaldırıldı GEÇMESİN" denetimi metin değişince sessizce boşa düşecekti; İngilizce metne
çevrildi.

Koruma genişledi: `TestServerScriptsAreEnglish` bu altı betiğin yorum olmayan satırlarında
Türkçe harf arıyor. KIRMIZI ölçüldü (`geri.sh`'a Türkçe bir `say` eklenince düşüyor);
kontrol grubu: 500'den az kod satırı denetlenirse düşüyor. Özel harfsiz Türkçe için
sözcük ve ek listesiyle ayrıca tarandı; üç kalıntı (`listelenemedi`, `okuyabiliyor`,
`sistem uygun`) bu taramayla bulundu.

Kanıt (Debian 13 konteyneri, CI taklidi): `check-offsite` (root), `check-install-sh`
(root + uid 1001), `check-goc-sh`, `go test ./...` yeşil; `mutate-install`, `mutate-goc`,
`mutate-kasa`, `mutate-anchor` "Bütün mutasyonlar yakalandı".

### 3. aşama: sunucunun CLI'a dönen metni

`internal/api`'nin `appError`'ı store hatalarını gRPC koduna eşliyor ama `err.Error()`'ı
olduğu gibi geçiriyor (eşleşmeyen hata `codes.Internal`). Store, deploy ve executor
hatalarının metni bu yolla CLI'ın ekranına düşüyor. Bu yüzden kapsam paketle değil, metnin
GİTTİĞİ yerle çizildi:

- **Çevrildi:** hata değerleri (`fmt.Errorf`, `errors.New`, `status.Error*`); CLI'a dönen
  yanıt metni: denetim ve zincir ayrıntısı, uyumluluk uyarısı, `app update` uyarıları,
  budamanın korunan etiketleri (`active`, `rollback target`) ve dağıtım gerekçeleri.
  Bunlara ek olarak sunucu ikililerinin `-h` metni ve `kadrand -restore` çıktısı.
  Toplam 65 üretim dosyası ve 22 paket. Her çeviri kendi satırında kaldı; ayrıcalıklı yüzey
  2581/2600, değişmedi.
- **5. aşamaya bırakıldı:**
  - slog iletileri, alan anahtarları ve değerleri. E2E `yetki reddedildi`, `rol=deploy`
    ve `anahtar=SHA256:` bekliyor.
  - `store.Alarm`'ın `Detail` alanı.
  - `sdnotify.Status`.
  - Döngü adları. `gözetmen` watchdog günlüğünde ve e2e-watchdog beklentisinde geçiyor.
- **Değiştirilemeyen veri:**
  - Alarm şiddeti `uyari`/`kritik` depoda saklanan değer. CLI bu değeri proto enum'undan
    İngilizce etikete çeviriyor; metne bakmıyor.
  - Uygulanmış göçlerdeki SQL tetikleyici `RAISE` iletileri değişmedi; CLI'a Türkçe
    düşebilirler. CHANGELOG bunu söylüyor.
- **Denetim kaydı ekle-yalnız.** Eski kayıtlar yeniden yazılmaz; ayrıntı değerleri
  (`kaldırıldı`, `ayrıldı`) Türkçe kalır. Yeni kayıtlar `removed`/`detached` yazar.

Sözleşme taraması: sunucu kodunda kendi hata metnine bakıp karar veren yer YOK; ayrım
sentinel hatalarla yapılıyor. CLI sunucu metnini yalnız basıyor. Masaüstü sunucu metnine
bakmıyor. Metne bakanlar yalnız testler, `e2e-cli-runner.sh` ve mutasyon iğneleri.

Koruma, `TestServerErrorsAreEnglish` (`cmd/kadran/english_test.go`):

- 25 sunucu paketinin üretim kodundaki her dize sabitinde Türkçe harf arıyor.
- Journal'a ya da alarma giden dizeleri sözdizimiyle ayırıyor: bir `slog.X` ya da
  `sdnotify.Status` çağrısının içindeki dize ya da `store.Alarm{Detail: …}` alanı. Bunu
  `ast.Inspect` üzerinde bir ata yığınıyla buluyor.
- Bu kalıba uymayan üç journal dizesi adıyla listede (`journalOnlyLiterals`).

KIRMIZI üç yoldan ölçüldü:

- Bir hata değerine Türkçe metin eklenince düşüyor.
- Ayırıcı kapatılınca 58 dize düşüyor. Bu, ayırıcının gerçekten bir şey ayırdığını gösteriyor.
- Listeden her girdi tek tek çıkarılınca kendi dizesi düşüyor.

Kontrol grubu: 80 dosya / 2000 dizeden azı denetlenirse düşüyor; ölçülen 85 / 2106.

Türkçe harfsiz Türkçe korumaya görünmez ("konteynerler listelenemedi", "protokol",
"aktif"). Bunlar iki ayrı taramayla bulundu: İngilizce işlev sözcüğü taşımayan dize
sabitleri tersine tarandı, tek sözcüklük dizeler de tek tek okundu.

Metne bağlı yapılar metinle aynı değişiklikte güncellendi:

- İlk koşuda 16 olumlu test iddiası düştü; konteyner koşusunda budamanın iki testi daha.
- Mutasyon iğneleri: dokuz betikteki 15 iğne eski metne bakıyordu (`alarm`, `appdelete`,
  `authz` 2, `env` 2, `heal` 3, `kasa` 2, `prune` 2, `restore`, `volumes`). Çeviriden önce
  ve sonra her iğnenin kaynakta TEK eşleştiği statik olarak sayıldı (K-127 kapısı).
- `e2e-cli-runner.sh`'ın kapsam ve rol denetimleri yeni metne çevrildi. Bunlara iki
  "kapsam içi … reddi yok" denetimi de dahil: metin değişince sessizce boşa düşecekti.

**1. aşamadan kalma iki ölü denetim.** `e2e-cli-runner.sh`'ın iki "GEÇMESİN" denetimi
1. aşamadan beri hiçbir şey ölçmüyordu: `KURULUM BOZUK` ve `GEÇERSİZ` CLI'ın artık
basmadığı etiketlerdi. Yerlerine `BROKEN INSTALL` ve `BROKEN` geldi. `BROKEN` çıktıda
yalnız kırık zincirin etiketinde ve stderr'deki `CHAIN BROKEN`'da geçiyor; eşleşme
büyük/küçük harfe duyarlı.

Kanıt: Debian 13 konteyneri, CI taklidi (uid 1001, parolasız sudo,
`KADRAN_TEST_REAL_SUDO=1`).

- `go test ./...` yeşil.
- `e2e-cli-runner` gerçek kadrand'a karşı geçti; yeni yetki metinleri ve onarılan iki
  denetim dahil.
- `check-exec-surface` 2581/2600.
- 27 mutasyon betiğinin hepsinde "Bütün mutasyonlar yakalandı"; UYGULANAMADI ya da KIRMIZI
  OLMADI yok.

### 4. aşama: masaüstü

Masaüstü yeniden yazıldı (K-142). Arayüzün metni `src/renderer/i18n/en.json`
(varsayılan) ve `tr.json`'da. Kullanıcıya ulaşan ana süreç hataları (sidecar
istemcisi, profiller, IPC doğrulaması) İngilizce; konsol tanılamaları Türkçe kaldı.

Korumalar:

- `test/i18n.test.ts`: iki dosyanın anahtarları ve yer tutucuları aynı, İngilizcede
  Türkçe harf yok, koddaki her `t("…")` anahtarı var, iki dilde aynı değer yalnız
  dilden bağımsız anahtarlarda.
- `test/no-raw-text.test.ts`: JSX'te çeviri dışı görünür metin yok (TypeScript AST).
- `test/errors-english.test.ts`: `new …Error(…)` iletileri İngilizce.

Hepsi KIRMIZI ölçüldü; mutasyon betiği iki dil mutantını yakalıyor.

Bu aşamanın kararı K-141'in "yalnız İngilizce" kuralını masaüstü için değiştirdi;
gerekçe K-142'de.

## K-142 — Masaüstü: cam tasarım, React, izinler, dil seçimi

**Tarih:** 7 Ekim 2026
**Durum:** 1. PARÇA KOD BİTTİ (dal `masaustu-temel`). Tasarım: `docs/specs/2026-10-07-masaustu-temel-design.md`.

### Neden

Kullanıcı masaüstünü baştan istedi: pencere cam gibi (arkadaki masaüstü görünür),
ayarları kendisi yapabilecek, CLI'ın yaptığı her şeyi yapabilecek. İş dört parçaya
bölündü; bu kayıt 1. parçayı (temel + cam tasarım) kapsar.

### Karar

- **Electron kalıyor.** Liquid glass'ın kenar kırılması webde yalnız Chromium'da var
  (SVG yer değiştirme süzgeci + backdrop-filter). Tauri/Wails sistemin web motorunu
  kullanır; macOS ve Linux'ta kırılma olmaz. Bedel: paket büyük. Ölçüldü:
  `desktop/dist/Kadran-win32-x64` 376 MB; bu açılmış klasör, kurulum paketi ya da
  sıkıştırma henüz yok.
- **React + Vite + Motion,** mevcut kabuğun içinde. Güvenlik duruşu (sandbox,
  contextIsolation, CSP, dar köprü) ve sidecar istemcisi korundu.
- **Pencere modları:**
  - Windows 11: Clear (transparent) / Acrylic / Mica (backgroundMaterial) / Solid.
  - macOS: Vibrancy.
  - Linux: Clear ve Solid.
  - Clear ↔ diğerleri pencereyi yeniden kurar; saydamlık sonradan açılıp kapanamıyor.
- **İzinler kapandı.** Bugüne kadar Electron her izni veriyordu. Artık yalnız KONTROL
  işleyicisinde `local-fonts` açık. Ölçüldü: Chromium yazı tipi listesini bu adla ve
  kontrol kanalından soruyor; reddedilince boş liste dönüyor. Pano izni yok; kopyalama
  ana süreçte (`copyText`).
- **Dil seçimi (K-141'in "dil seçimi yok" kararı masaüstü için değişti).** Kullanıcı
  istedi; varsayılan İngilizce, Türkçe Settings'te. Test matrisi büyümüyor: `en` ve `tr`
  anahtar eşitliği ve İngilizcede Türkçe harf yokluğu birim testinde. CLI ve sunucu
  İngilizce kalır; sunucudan gelen hata Türkçe arayüzde de İngilizce görünür.
- **Coolify'ın düzeninden** üst çubuk, Overview şeridi, Live refresh, altı çizili bölüm
  başlıkları ve sonuç çubuğu alındı. Kod, logo ve marka rengi alınmadı (Apache-2.0;
  kullanıcı izin aldığını söyledi).

### Ölçülen bir hata

Eski arayüz "son denetim kayıtları" diye `after_seq = 0, limit = 50` istiyordu. Sunucu
`after_seq`'i hariç tutup artan sırada döndüğü için ekranda EN ESKİ 50 kayıt vardı;
zincir 50'yi geçince yeni kayıtlar hiç görünmüyordu. Yeni arayüz önce `latest_seq`'i
okuyor. Hem birim testi hem uçtan uca yolculuk `latest_seq = 1284` → 1284…1275 ölçüyor.
Mutant `afterSeq: 0` iki yerde de yakalanıyor.

### Uygulama sırasında ölçülen hatalar

İncelemelerin bulduğu ve denetleyicinin düzelttiği hatalar. Her biri birim testiyle
düzeltildi. Sürüm maddesi dışındakilerin `scripts/mutate-desktop.sh`'te mutantı var;
sürüm damgası denetimi elle KIRMIZI ölçüldü (`-X` yolu bozulunca `dist.mjs` durdu),
`versionLabel` yalnız birim testli.

- Bozuk `latest_seq` (null, "abc", "-1"…) ve zincir başını içermeyen en yeni sayfa
  "zincirde kayıt yok" gösteriyordu. `parseLatestSeq` (yalnız tam ondalık dize, güvenli
  tamsayı) ve `newestPageIntact` eklendi; ikisi de hata olarak gösterilir.
- Yükleme hatası "kayıt yok" diye görünüyordu. `failed` durumu ve `auditPlaceholderKey`
  (Status önizlemesi ile Audit ekranı ortak) eklendi.
- Bağlantı kopunca üst çubuk "Healthy", ekran "Connected" kalıyordu. `stale` bayrağı
  eklendi. İlke: bayat veri iyi haber taşımaz (healthy/unknown → attention); kötü haber
  (tampering, broken install, executor unreachable) kalır (`healthOf`, `statusMetaKeys`).
- Aynı sunucuya üst üste binen status/verify isteklerinde geç gelen eski cevap yenisini
  eziyordu; eski VALID yeni INVALID'i gizleyebilirdi. Hedef başına single-flight eklendi
  (`lib/single-flight.ts`). Takılan istek kilitlemez: sidecar istemcisi her isteği 35 sn
  ile sınırlar.
- Profil listesi okunmadan bağlanınca kayıtlı sunucular silinebiliyordu; eşzamanlı
  yazmalar birbirini eziyordu. `lib/profile-store.ts` (diskten okumadan yazmaz, okuma
  hatasında yazmaz, sıralı) ve `lib/serial.ts` eklendi.
- Paketteki sidecar sürümsüz ("dev") derleniyordu ve arayüz CI etiketinin başına bir "v"
  daha ekleyip "vv0.5.1" yazacaktı. `dist.mjs` artık `build-linux.sh` ile aynı `-X`
  damgasını veriyor, derlemeden sonra sidecar'a sürüm soruyor ve "dev"de duruyor;
  `versionLabel` eklendi.
- Türkçe harf denetimi "Ayarlar" gibi harfsiz Türkçeyi kaçırıyordu (mutasyon betiği
  yakaladı). İki dilde aynı değer artık yalnız 9 dilden bağımsız anahtarda
  (`SAME_IN_BOTH`) kabul ediliyor.

### Kanıt

Hepsi bu kayıt yazılırken koşuldu (Windows 11, Node 24, Electron 43.7.8):

- `npm run typecheck` temiz. `npm test`: 147 test, 147 geçti, 0 kalan.
- `npm run test:built`: 4 test, 4 geçti.
- `npm run e2e`: `duman testi GEÇTİ: yolculuk tamam (sahte sidecar)`. Yolculuk Electron'u
  duman kipinde sahte sidecar'a karşı açar: yazı tipi listesi boş değil; zincir
  rozetleri; önizleme 1284…1275; denetim sayfası 1284…1235, "Load older" sonrası 1185;
  sonuç çubuğu dolu; bozuk `latest_seq` hata gösteriyor; bağlantı kopunca ekran bayat
  ve üst çubuk "Attention required"; ikon animasyonları CSP ihlali üretmiyor; Türkçe
  arayüzde İngilizce sunucu hatası tam metinle görünüyor.
- `bash scripts/mutate-desktop.sh`: 26 mutantın 26'sı "yakalandı", sonda "Bütün
  mutasyonlar yakalandı".
- `go test ./cmd/kadran -run TestSidecarFixtures -count=1`: ok.
- Paket (`desktop/dist/Kadran-win32-x64`, 376 MB, açılmış klasör): `Kadran.exe`,
  `resources/kadran.exe` (sidecar), `resources/THIRD_PARTY_NOTICES.txt` ve
  `resources/app.asar`. `app.asar` yalnız `package.json` ve `out/` taşıyor;
  `node_modules` girdisi 0.
- CI'ya eklenenler: "Masaüstü (ubuntu)" ve "Masaüstü (windows)" işleri; mutasyon işine
  Node kuruldu ve betik tabanı 28'e çıktı. CI sonuçları ilk push'u bekliyor, henüz
  ölçülmedi.

### Kapsam dışı

2–4. parçalar; logo (grafik tasarımcı); kurulum sihirbazı, imza, otomatik güncelleme;
macOS ve Linux'ta görsel doğrulama.

## K-143 — Ham Caddy admin yerine tipli proxy broker (2026-10-11)

Dosya servis modüllerini çıkarmak tek başına dosya okuma sınırı değildi:
`static_response` dosya placeholder'ı ile sentetik dosyanın içeriği okunabiliyordu.
Daemon'un ham admin yetkisi kaldırıldı. Ayrı kullanıcıdaki `kadran-proxy` yalnız
boyut sınırlı, bilinmeyen alanları reddeden rota DTO'larından sabit Caddy ayarını
üretir. Domain, Docker IPv4 adresi ve port doğrulanır; keyfi JSON kabul edilmez.
Unix soket izinleri, systemd kısıtları, bootstrap ve paketleme birlikte değişti.
Yükseltme açık eski bağlantıları da kapatır; kısa bakım kesintisi mümkündür.
Bu sınır IP'nin gerçek container sahipliğini kanıtlamaz. Kanıt: Unix/numerik UID
erişim testleri, Caddy dosya okuma regresyonu ve altı broker mutasyonunun yakalanması.

> ⚠ Düzeltme (K-148): o altı mutant `mutate-proxyadmin.sh`'ındı ve admin
> istemcisini bozuyordu, aracının politikasını DEĞİL. Aracı politikası
> (`FixedConfig`, `SafeRoutes`, JSON sınırları) `scripts/mutate-proxyguard.sh`
> ile ölçüldü: 21/21.

## K-144 — Uygulama yaşam döngüsünü birlikte sırala (2026-10-11)

API deploy/rollback/update/delete/prune ile sağlık gözetmeninin heal işlemi aynı
iptal edilebilir uygulama kuyruğunu paylaşır. Kilit rollout/drain sonuna kadar
tutulur; farklı uygulamalar birbirini beklemez. Reconciler yüklemeleri de sıralar.
Kendi rotası atlanan dağıtım başarı değildir. Başarısız/atlanan rota için mevcut
doğrulanmış aynı-domain rota korunur; domain değiştirilmişse eski adın sahipliği
kanıtlanmaz. Proxy onarımı yalnız domain kümesini değil upstream'i de karşılaştırır.
Probe gövdeden en fazla 4096 bayt okur; sınıra hatasız ulaşan gövde (4 KB'tan büyük
HTML ana sayfası dahil) sağlıklıdır, kalanı okunmadan bağlantı kapanır. Okuma
hatası, takılma veya sınırın altında kesilen gövde başarısızdır (ilk sürümde
"büyük gövde başarısız" yazıyordu; bu varsayılan `/` yolunda her büyük ana
sayfayı sağlıksız yapıyordu, düzeltildi). ActiveDeployment veritabanı hatası silmeyi yetkilendirmez.
Gerçek SQLite/API/rollout, kuyruk iptali ve gövde sınır testleri Windows/Linux
`go test -race -count=1 ./...` içinde geçti.

## K-145 — Dar masaüstü yönetim köprüsü ve cam kaynak görünümü (2026-10-11)

On bir yönetim yöntemi mevcut gRPC API'sine bağlandı. Serbest kabuk/RPC eklenmedi.
Deploy eşleşen Accepted/Succeeded olayı ve tamamlanan akış gerektirir. Logs UTF-8
snapshot'ı 512 KiB ile sınırlı; JSON şekilleri ve yöntem girdileri kontrol edilir.
SSH bağlantı kurulumu işlem zaman bütçesine dahildir. UTF-8 chunk decoder,
başarısız doğrulamada eski yeşilin temizlenmesi ve beş dakikalık geçerlilik eklendi.
Silme/rollback tam uygulama adı ve ana süreçte varsayılanı iptal olan TR/EN onayı
gerektirir. Dokunulmayan ENV yer tutucusu sırrı ezmez.

Kaynak navigasyonu, uygulama sekmeleri, log/alarm/yedek/audit ayrıntıları gerçek
Clear pencere saydamlığıyla sunulur. 760×520 taşma ve koyu/açık TR/EN yolculuğu
gerçek Electron'da sentetik sidecar ile ölçüldü. 168 masaüstü testi, dört derlenmiş
çıktı testi ve 26 mutasyon geçti. Kullanıcının torus PNG'si değiştirilmeden
README ve uygulamaya eklendi; ICO yalnız aynı görselin boyutlandırılmış sürümleri.

> ⚠ Güncelleme (K-148): yerel onay artık yalnız silme/geri almada değil, durum
> değiştiren BÜTÜN kanallarda (oluşturma, değiştirme, dağıtım, yedek dahil)
> ana süreçte isteniyor. Masaüstü test ve mutant sayıları K-148'de.
Canlı sunucu yolculuğu, macOS/Linux görsel kontrolü, imza ve otomatik güncelleme
bu kanıtın kapsamı dışında kalır.

## K-146 — Sınırlı özel GitHub arşivi ve açık yetkili kod bütçesi (2026-10-11)

Executor opt-in root/0600 credential dosyasından allowlist repo token'ını okur.
Sabit GitHub API → doğrulanan tek codeload yönlendirmesiyle tam SHA arşivi alır;
Bearer token Docker URL'sine, daemon'a veya audit'e girmez. 128 MiB sıkıştırılmış,
512 MiB açılmış, 100000 girdi ve iki dakika sınırı vardır. Traversal, link, özel
dosya, yinelenen/multiple-root girdiler reddedilir; geçici dosya temizlenir.
Unix Docker HTTP testinde gerçek arşiv akışı sentetik token ile sınandı.
Gerçek özel repo/token kullanılmadı; branch çözümü hâlâ istemcidedir. Özel erişim
network systemd drop-in gerektirir, varsayılan executor AF_UNIX sınırı korunur.

Yetkili import graph aynı 11 pakette kaldı; ölçülen kod 2581 → 2876 satıra çıktı.
2600 sınırı gizlice aşılmadı: arşiv doğrulaması nedeniyle açıkça 2900'e yükseltildi.
Bu büyüme güvenlik maliyetidir; yeni token kaynakları veya genel HTTP fetch API'si
eklemek ayrı tasarım ve bütçe değerlendirmesi gerektirir.

## K-147 — Kullanılan bağımlılık bulgularını kapat (2026-10-11)

Go 1.26.5 ile tarama ana modülde 17, Caddy modülünde 26 erişilebilir bulgu
gösterdi. İki modül ve CI Go 1.26.9'a taşındı; Caddy 2.11.7'ye yükseltildi,
ilgili transitif yamalar ve go.sum güncellendi. CEL'i eski Caddy'de tek başına
yükseltmek API uyumsuzluğu üretti; uyumlu Caddy patch sürümüyle birlikte yükseltildi.
Son `govulncheck ./...` iki modülde de 0 erişilebilir ve 0 import edilen paket
bulgusu gösteriyor. Her birinde modül grafiğinde kullanım dışı OpenPGP
`GO-2026-5932` notu kalıyor; sıfır modül bulgusu iddiası yok.
Caddy yarış testleri ve 151 modülün lisans toplama kontrolü geçti.

## K-148 — Son incelemenin düzeltmeleri; Windows'ta mutasyon ölçümü (2026-10-13)

K-142–K-147'nin iki son incelemesi (A: masaüstü, B: sunucu) kritik ve önemli
bulgular çıkardı. Hepsi `masaustu-temel` dalında düzeltildi. CI bu dalda henüz
HİÇ koşmadı; aşağıdaki kanıt Windows'ta yereldir.

**Sunucu.**
- Sağlık yoklaması en fazla 4 KiB okur; sınıra hatasız ulaşan büyük gövde
  sağlıklıdır. Önceki hâl büyük HTML ana sayfalarını sağlıksız sayıyordu.
- Özel Git arşivinde pax genel başlığı (`g`) atlanır.
- Alan adı kuralının tek tanımı `proxydrv.ValidDomain`; API ve vekil aynı
  işlevi kullanır. Uzlaştırma geçersiz alan adlı uygulamayı bütün rota
  kümesini düşürmek yerine atlar (`Skipped`, sebebiyle). ⚠ Böyle eski bir
  kayıt varsa uygulama sonraki uzlaştırmada canlı rotasını kaybeder.
- Aracının JSON derinlik sınırı 64. Sidecar'da geri alma/silme süresi 4 dk.
- Göçte aracının kullanıcısı, tmpfiles'ı, birimleri ve soketi kadrand yeniden
  başlamadan ÖNCE kurulur; yarım göç kapandı (`scripts/check-install-order.sh`).
- Aracı her /16 bloğun ağ adresini, ağ geçidini (host) ve yayın adresini
  upstream olarak reddeder.
- Özel Git rehberindeki drop-in link-local'i ve bulut meta veri adresini
  kapatır. GCP'de çözümleyici 169.254.169.254 olabilir; rehber önce ölçmeyi
  söylüyor.

**Masaüstü.**
- Durum değiştiren her kanalda sıra: doğrula → kapı → ana süreçte yerel onay
  (varsayılan Vazgeç) → sidecar. Aynı anda tek onay kutusu açılır.
- IPC süresi, sidecar'ın aynı yöntem için kullandığı süreden 1 dk uzun. Test
  değerleri Go kaynağından okur. Önce masaüstü vazgeçseydi kapı serbest kalır
  ve sunucuda süren geri alma ikinci kez başlatılabilirdi.
- Sidecar hatasının gerçek sebebi arıtılıp her kanalda gösterilir.
- Güncelleme yalnız değişen alanları gönderir. Skaler alanda null reddedilir:
  sunucu "verilmedi" sayıyordu, kutu "yok" gösteriyordu.
- Sidecar'ın `{cancelled:true}` yanıtı iptal sayılmaz; iptali yalnız yerel kutu
  üretir.
- Kutudaki değerler önce kaçışlanır, sonra ortadan kesilir; `user@host`'un
  host'u görünür kalır. Oluşturma kutusu kopya sayısını, sınırları ve build
  argümanlarının yalnız adlarını gösterir. Sayılar doğrulayıcının kabul ettiği
  iki biçimden (JSON sayısı, onluk metin) kanonik değere çevrilir.
- Profil dosyası geçici dosya + rename ile atomik yazılır.

**Mutasyon düzeneği (Windows).** `mutate-heal/appdelete/supervisor.sh` mutantı
`newline='\n'` olmadan yazıyordu. Windows'ta TextIOWrapper satır sonu
çevirisini metnin `replace` yöntemiyle yapıyor; bu, TEK eşleşme kapısını
tetikledi ("722 KEZ ESLESTI") ve dosyayı boşaltılmış bıraktı. Ayrıca koşu
sürerken aynı ağaçta `git status` mutantlı dosyayı okuyor; Python yazmak
için açınca Windows kilidi sahte "UYGULANAMADI" üretiyor. Sonuçlar her betik
tek başına, başka iş yokken koşularak alındı.

| Kontrol (Windows, `masaustu-temel`) | Sonuç |
|---|---|
| `go build`, `go vet`, `go test -count=1 ./...`; `build/caddy` | Geçti |
| `gofmt -l`, `check-exec-surface.sh`, `check-install-order.sh` | Temiz / geçti |
| Masaüstü `npm test` (gerçek sidecar zorunlu), iki `tsc` yapılandırması | 276/276, atlanan 0; temiz |
| Masaüstü `npm run build`, `test:built`, `npm run e2e` (Electron, sahte sidecar) | Geçti; 4/4; duman yolculuğu tamam |
| `mutate-desktop.sh` | 63/63 tam koşu + 3 yeni mutant tek tek yakalandı |
| heal, appdelete, appshow, prune, supervisor | 6/6, 6/6, 8/8, 10/10, 9/9 |
| proxywatch, proxyguard (yeni), watchdog | 16/16, 21/21, 27/27 |
| alarm, env, scaledown, volumes | 20/20, 17/17, 12/12, 26/26 |
| install (göç sırası) | 7/7 |
| goc, proxyadmin, install tam küme | İğneler uygulandı ve derlendi (ölçüm stub'lı kuru deneme) |

**Windows'ta ölçülemeyenler, CI'da (PR #11, Linux) ölçüldü:**
- Mutasyon işi: 29 betiğin 29'u yeşil. Windows'ta ölçülemeyen
  `mutate-proxyadmin.sh`, goc ve install tam küme (K-139'un root mutantları
  dahil, `KADRAN_TEST_REAL_SUDO=1`), bootstrapssh (dd, flock, umask, özet) ve
  kasa (`kasacoz_test.go`, gerçek sqlite3 ve age) da geçti. `mutate-desktop.sh`
  66/66.
- `go test -race -count=1 ./...` ubuntu, ubuntu arm64 ve Windows'ta geçti;
  gerçek kadrand ile uçtan uca ve güvenlik değişmezleri işleri yeşil.
- Masaüstü (windows): tip denetimi, gerçek sidecar'lı testler, build, Electron
  duman yolculuğu ve imzasız paket geçti.
- İlk koşunun üç kırmızısı kod hatası değildi: ikon manifestindeki SVG hash'i
  Windows'taki CRLF çalışma kopyasından hesaplanmıştı (`.gitattributes eol=lf`),
  bir testte kontrolsüz tür dönüşümü vardı (errcheck), CI Electron 43'ün ikilisi
  inmeden `chrome-sandbox` ayarlıyordu (Electron 43'te postinstall yok).

**Bilinen sınır.** Tek onay kutusu bayrağı kutu sonuçlanınca kalkar. macOS'ta
pencere kapanınca uygulama açık kalıyor (`window-all-closed`); kutunun sözü
orada hiç sonuçlanmazsa bütün yönetim kanalları yeniden başlatmaya kadar
"another confirmation is open" der. Windows/Linux'ta pencere kapanınca uygulama
kapanıyor. macOS bu dalda doğrulanmadı.

**Ürün kararları (13 Eki, kullanıcı).**
- Aracının upstream havuzu `172.16.0.0/12` olarak kalıyor. Bulut VPC aralıkları
  ve /16'dan küçük özel Docker alt ağlarının ağ geçidi açık; risk `SECURITY.md`'de
  belgeli. "Yalnız root'un yapılandırdığı alt ağlar" kısıtı, `daemon.json`'da
  adres havuzunu sabitleme yükümlülüğüyle (bkz. yukarıda "192.168.0.0/16 KASTEN
  açılmadı") birlikte ayrı bir iş olarak yapılacak.
- Özel Git drop-in'inde RFC1918/CGNAT açık kalıyor: kendi barındırılan bir Git
  sunucusu özel ağda olabilir. Kapalı olanlar link-local ve bulut meta veri
  adresi.

## K-149 — Kökteki NOTICE dosyası kaldırıldı (2026-10-14)

Kullanıcı kararı. Apache-2.0'ın 4(d) maddesi yalnız NOTICE dosyası taşıyan bir
işin türevlerini bağlar; projenin kendi kodu için NOTICE zorunlu değil. Dosyada
iki şey vardı: proje telif satırı ve masaüstünün gömdüğü bileşenlerin listesi.
Yükümlülükler başka yerlerde zaten karşılanıyor:

- Go modüllerinin (ör. gRPC) kendi NOTICE metinleri `tools/thirdparty` ile
  `THIRD_PARTY_LICENSES.txt`'e kopyalanıyor (K-132); paketler bunu taşımaya
  devam ediyor.
- Masaüstünün ikon, font ve çalışma zamanı paketlerinin lisans metinleri
  uygulamanın `THIRD_PARTY_NOTICES.txt`'inde. Telif satırı oraya doğrudan
  yazılıyor (`desktop/scripts/notices.mjs`).
- Bileşen listesi README'nin License bölümüne taşındı. CONTRIBUTING, başka bir
  Apache-2.0 projesinden kod alınırsa onun NOTICE metninin oraya eklenmesini
  istiyor.

`package-release.sh` ve CI'ın paket içerik denetimi NOTICE'u artık beklemiyor.
v0.6.0 ve öncesinin yayın dosyaları NOTICE'u taşımaya devam ediyor.

Not (2026-10-14, kullanıcı kararı): README'deki bileşen listesi gereksiz bulundu
ve kaldırıldı; License bölümü lisansı ve iki üçüncü taraf dosyasını anıyor. Lisans
metinleri paketlerde ve uygulamada olduğu için yükümlülük değişmiyor. CONTRIBUTING:
Apache-2.0 kodu NOTICE ile gelirse kökte yeniden bir NOTICE açılır.

## K-150 — Journal ve alarm metni İngilizce, Docker adres havuzu sabit, CI belgede mutasyonu atlar (2026-10-14)

**Durum:** PR #13 (`f73f27a`) birleşti; v0.7.0 ile yayında.

Kullanıcı 14 Ekim'de açık işlerden "hepsini yap" dedi. Bu kayıt üçünü kapatıyor:
K-141'in 5. aşaması, CI'daki mutasyon süresi ve K-070'in adres havuzu yükümlülüğü.
Masaüstü onay/iptal akışının elle denemesi kullanıcıyla yapılacak.

### 1. Journal, alarm ve Telegram metni (K-141, 5. aşama)

**Kapsam envanterle çıkarıldı, tahminle değil.** `TestServerErrorsAreEnglish`'in
`isJournalOnly` mantığı (slog çağrısı, `sdnotify.Status`, `store.Alarm{Detail}`) ayrı bir
AST taramasında çalıştırıldı: 16 dosyada 169 dize sabiti. Çeviri satır kapsamlıydı:
her dize yalnız envanterdeki satırında ve tam bir kez eşleşerek değişti (161 dize; kalan
8'i `ALARM`, ayırıcılar ve bayrak adı gibi değişmeyenler). Envanterin göremediği yerler
elle yapıldı: `LogSink`'in ve istek önleyicisinin `[]any` içinde kurduğu alan adları,
döngü adları (`registerLoop`), eski istisna listesindeki üç dize.

**Sözleşme taraması.** Eski metne bakan her yer bulundu ve aynı değişiklikte güncellendi:

- ALARM satırı ↔ `kadran-notify.sh`: alanlar `state`/`severity`/`target`/`detail`,
  geçişler `opened`/`escalated`/`closed`. Depodaki ciddiyet `kritik`/`uyari` kalıyor
  (uygulanmış göçlere bağlı, K-141); journal'a `logSeverity` ile `critical`/`warning`
  yazılıyor. Gönderici eski anahtarları da okuyor: yükseltmeden hemen önce yazılmış ama
  henüz gönderilmemiş satırlar kaybolmasın. `check-notify-format.sh`'a eski biçim için
  dört örnek eklendi.
- `check-notify-format.sh` ↔ `logsink_test.go`: örnekler bayt düzeyinde; ikisi birlikte.
- E2E: `e2e-cli-runner.sh` (`msg="authorization denied"`, `role=deploy`, `key=SHA256:`),
  `e2e-watchdog.sh` (`watched_loops=supervisor,proxy-watch,disk,backup`,
  `ping_interval=`, `watchdog enabled`).
- Mutasyon iğneleri: `mutate-notifycontract.sh` (3), `mutate-supervisor.sh` (1),
  `mutate-watchdog.sh` (1).
- Testler: `authz_test.go`, `credentials_test.go` artık tam `msg="api.sock caller rejected"`
  arıyor. İki ileti bilerek `permission denied` / `connection refused` DEĞİL: ikisi de
  işletim sistemi hata metni (EACCES, ECONNREFUSED). K-070'teki ağ çitinin imzası
  `permission denied`; journal'da yetki reddiyle karışırdı ve eski Türkçe metin gibi
  tekil bir arama dizesi kalmazdı.

Negatif iddia taraması (bkz. "Çeviri negatif testleri öldürür"): eski metni `!Contains`
ya da `! grep` ile arayan test yok. Eski metni taşıyan test satırları ya tanı mesajı
(`t.Fatalf("iyileştirme başarısız: %v")`) ya da keyfi test verisi (liveness testlerinde
döngü adı).

**Değişmeyenler (bilerek).**
- Gönderici betiğin kip adları (`izle`, `hata`, `dene`, `sohbet-bul`): birim
  dosyalarıyla sözleşme.
- Göndericinin durum dosyasındaki değerler (`saglam`, `coktu`, `dongu`, `calismiyor`) ve
  Worker'ın KV'sindeki `durum` (`var`/`yok`/`hic`): canlıda saklanan durum; değişseydi
  yükseltmeden sonraki ilk tur bunları "bilinmeyen" okurdu.
- Worker'ın ortam değişkeni adları (`ESIK_DAKIKA`…): `wrangler.jsonc` ile sözleşme.
- Saklanmış alarmların Türkçe ayrıntısı.
- Kod yorumları (K-141 kuralı).

**Koruma.** `TestServerErrorsAreEnglish`'in journal istisnası (`isJournalOnly`,
`journalOnlyLiterals`) kaldırıldı; artık istisna listesi yok. `cmd/kadran-proxy` ve
`internal/proxyguard` paket listesine, `kadran-notify.sh` betik listesine girdi. KIRMIZI
ölçüldü: `backup.go`'daki `"backup taken"` geçici olarak `"yedek alındı"` yapılınca test
`backup.go:129: Türkçe metin` ile düştü; geri alındı. Koruma yalnız Türkçe harfe bakıyor;
`hata`, `sebep` gibi ASCII sözcükleri envanterin yeniden taranması yakaladı (kalan yok).

**Ölçüm.** `go vet ./...`, `go test -count=1 ./...` (hepsi yeşil), `golangci-lint` değişen
paketlerde 0 bulgu, `check-notify-format.sh` 11 ALARM örneği dahil yeşil, Worker
`node --test` 20/20, ayrıcalıklı yüzey 2882/2900 (değişmedi: her çeviri kendi satırında).
Değişen dosyalara dokunan sekiz mutasyon betiği tek tek, başka iş yokken koşuldu: watchdog, authz, alarm, notifycontract, supervisor, proxywatch, backup, domaincheck. Sekizi de "bütün mutasyonlar yakalandı"; UYGULANAMADI ve derlenmeyen mutant 0. Güncellenen beş iğne kendi mutantını uyguladı (iğne eski metne baksaydı UYGULANAMADI düşerdi). `logSeverity` için yeni bir mutant (`critical` yerine depodaki `kritik`) `mutate-notifycontract.sh`'a eklendi ve yakalandı (6/6).

**Canlıya etkisi.** Sunucular bir sonraki sürümle yükseltilince journal İngilizce olur.
`journalctl -u kadrand | grep` ile eski Türkçe metni arayan bir operatör aramasını
güncellemeli (CHANGELOG). Cloudflare'daki Worker yeniden `wrangler deploy` edilene kadar
eski metinle yazar.

### 2. CI: belge değişikliğinde mutasyon atlanır

Mutasyon işi ~45-55 dk sürüyor ve NOTICE/README gibi yalnız belge değişikliklerinde de
koşuyordu (PR #12: 54 dk). Yeni `changes` işi değişen dosyalara bakar; mutasyon işi
`needs: changes` ve `if: needs.changes.outputs.code == 'true'` taşır.

- **Varsayılan koşmak.** İzin listesi dar: `*.md` ve `docs/`. Başka her dosya (ci.yml,
  betikler, deploy/, desktop/, go.mod) işi koşturur.
- **Belirsizlik atlama sebebi değil.** Fark alınamazsa (yeni dal, sıfır SHA, eksik commit,
  elle tetikleme) iş koşar.
- Taban: PR'da `pull_request.base.sha`, push'ta `event.before`; `fetch-depth: 0`.
- Belgeyi okuyan test (`privategit_guide_test.go`) test işinde zaten koşuyor; belge
  değişikliği onu kırarsa test işi düşer.
- Atlanan iş GitHub'da "skipped" görünür; main dalı korumalı değil, gerekli kontrol yok.

Ölçüm: betik gerçek commit çiftleriyle sınandı: yalnız belge (c06f6c6→aa1726b) `false`,
kod içeren (989eb73→c06f6c6) `true`, sıfır SHA `true`, PR yalnız belge `false`, elle
tetikleme `true`, bilinmeyen taban `true`. `actionlint` (1.7.7) temiz.

### 3. Docker adres havuzu (K-070'in yükümlülüğü)

K-070 "dockerd'nin adres havuzu `daemon.json` ile sabitlenmeli; yapılmadı" diyordu. Docker'ın
varsayılan havuzu 172.17–172.31'i (~15 ağ) tüketince 192.168.0.0/16'ya geçer. kadrand
yalnız 172.16.0.0/12'ye yoklama yapabiliyor (`IPAddressAllow`), aracı yalnız oradan upstream
kabul ediyor (K-143): o ağdaki uygulama dağıtılamıyordu, hata sağlık kapısında ve aracıda
dolaylı çıkıyordu.

İki seçenek kullanıcıya sunuldu; kullanıcı ikisini birden seçti (A+B):

- **A — bootstrap `daemon.json` yazar.** `install.sh`'taki `docker_havuzu_sabitle` dosya
  YOKSA `{"default-address-pools":[{"base":"172.16.0.0/12","size":16}]}` yazar (0644,
  geçici dosya + `mv`). VARSA dokunmaz: JSON'u kabukta birleştirmek operatörün ayarını
  bozabilirdi; anahtar yoksa kurulum sonunda uyarır. Kırık bağ da var olan dosya sayılır
  (hedefine yazılmaz). `default-address-pools` yeniden yüklenebilen ayarlardan değil (Docker
  belgesindeki reload listesinde yok); dockerd ancak yeniden başlarken okur. Hiç konteyner
  yoksa (taze sunucu) kurulum dockerd'yi yeniden başlatıp yanıt vermesini bekliyor; varsa
  çalışan uygulamaları durdurmamak için operatöre bırakıyor ve uyarıyor. `/16` boyutu
  aracının ağ geçidi kuralıyla (x.y.0.1) aynı varsayım; `/24` seçilmedi.
- **B — executor alt ağı denetler.** `dockerdrv.NetworkEnsure` ağı oluşturduktan (ya da 409
  ile var bulduktan) sonra `GET /networks/{ad}` ile IPAM alt ağlarını okur. Her IPv4 alt ağ
  172.16.0.0/12 içinde ve en az bir IPv4 alt ağ olmalı; değilse hata
  (`pin dockerd's default-address-pools`). Bu çağrının oluşturduğu ağ silinir; önceden var
  olan ağa dokunulmaz (üzerinde konteyner olabilir). `/24` gibi küçük alt ağlar KABUL:
  operatörün kendi havuzu çalışmaya devam etsin (ağ geçidi kuralının /16 varsayımı
  SECURITY.md'de, K-148). Açık IPAM ile alt ağı executor seçmedi: Docker'ın host rotası
  çakışma denetimi açık alt ağda çalışmıyor (ör. AWS varsayılan VPC'si 172.31.0.0/16).

**Ayrıcalıklı yüzey 2900 → 2925.** Ölçüm 2882 → 2916 (+34). Küçültme seçenekleri ve neden
seçilmedikleri `check-exec-surface.sh`'ta yazılı (denetimi kadrand'ye taşımak yüzeyi iki
tarafa yayardı; yalnız A, operatörün kendi daemon.json'u olan sunucuda sessiz bozulmayı
geri bırakırdı).

**Ölçüm.**
- `go test ./internal/dockerdrv/`: havuz dışı alt ağ reddi + silme, var olan ağın
  korunması, 13 durumlu kural tablosu (havuzun iki ucu, hemen dışı, havuzdan geniş, IPv6,
  karışık, bozuk). `TestNetworkEnsurePropagatesRealErrors` yalnız oluşturmayı düşürecek
  biçimde sıkılaştırıldı: alt ağ sorgusu da düşseydi 409 kuralı bozulduğunda yanlış sebeple
  yeşil kalırdı.
- `mutate-netpool.sh` (yeni): 8/8 yakalandı (denetim yok, silme yok, var olanı silme,
  havuzdan geniş, havuz /11, IPv4 yok, bozuk alt ağ atlanıyor, 409 dışı hata yutuluyor).
- `check-install-sh.sh`'a 8 denetim (yazım bayt bayt, ikinci koşu, operatörün havuzu,
  havuzsuz dosya, kırık bağ, kontrol grubu). Windows'ta bağ testleri platform yüzünden
  kırmızı (mevcut bölümler gibi); WSL Ubuntu 24.04'te hepsi yeşil.
- `mutate-install.sh`'a 4 mutant; WSL'de (root'suz) koşuldu, 4/4 yakalandı.
- **Ölçülmedi:** taze sunucuda dockerd'nin yeniden başlatılması ve gerçek bir Docker'ın
  dosyayı okuyup yeni ağı 172.16/12'den vermesi. Canlı sunucularda dosya henüz yok;
  bir sonraki sürümle bootstrap yazacak, dockerd'nin yeniden başlatılması her sunucu için
  ayrı onay.

## K-151 — DNS yönlendirme: firma tanıma, yetkili sorgu, kayıt firması (2026-10-15)

**Durum:** PR #14 (`3d01847`) birleşti; v0.8.0 ile yayında.

### Bağlam

Kullanıcı alan adını Vercel'den, Cloudflare'den, Namecheap'ten ya da bir Türk firmasından
almış olabilir ve Kadran'dan şunu istedi: DNS'in hangi firmada olduğunu, tam olarak hangi
kaydı ekleyeceğini ve o firmada bunu nerede yapacağını söylesin, sonra kaydın gerçekten
sunucuyu gösterdiğini doğrulasın. K-128'in önkontrolü yalnız "kayıt başka yeri gösteriyor"
diyordu ve dört eksiği vardı: DNS firmasını söylemiyordu; Cloudflare'in proxy'li kaydını
"başka yer" diye raporluyordu; kayıt firmada doğru ama yerel önbellek eskiyse kullanıcıyı
`-skip-dns-check`e itiyordu; sunucunun adresiyle birlikte başka adres de dönen karışık
kümeyi geçiriyordu.

### Karar

- **Yönlendir + doğrula, API yok.** Hiçbir firmanın API anahtarı istenmez; Kadran DNS'e
  yazmaz. Kullanıcı kararı.
- **~50 firma tablosu** (`internal/domaincheck/providers.go`, 52 satır): NS adından
  tanınır; her satırda panel yolu, varsa CLI komutu, firmaya özel uyarı ve resmi yardım
  sayfası. Tüm NS'ler aynı firmaya ait olmalı, yoksa genel tarif. Rehber
  `docs/guides/domains.md`; `TestDomainsGuideListsEveryProvider` rehberde eksik firmayı yakalar.
- **Yetkili cevap önceliği.** Bölgenin NS'lerine doğrudan sorulur ve yalnız yetkili (AA)
  cevap sayılır. Yetkili cevap doğru ama yerel çözümleyici eskiyse komut DURMAZ, uyarır
  ve `-wait 10m` önerir. NS'ler birbirinden ayrışırsa yerel çözümleyicinin cevabı yargılanır: yanlışsa yine Stop, değilse uyarıyla geçer.

  > ⚠ Düzeltme (2026-10-23): uyarı artık komut önermiyor. Önerilen `kadran domain check
  > -wait 10m` alan adı ve hedef taşımıyordu (olduğu gibi kopyalanınca kullanım hatası), ama
  > ikisiyle de işe yaramazdı: `-wait` yalnız Stop'ta bekler, bu uyarı Warn olduğu için hemen
  > döner (sahte zamanlayıcıyla ölçüldü: 0 bekleme). `-wait`'i önbelleği de bekleyecek şekilde
  > genişletmek ayrı bir karar; `-domain` önkontrolünde ve yönlendirme adlarında dağıtım zaten
  > sürmüş olur.
- **Karışık küme durur.** Sunucu + başka adres artık Stop; silinecek kayıtlar adıyla söylenir
  (`Delete these records for …`, joker ipucuyla).
- **CNAME.** Ad bir CNAME ise silinecek tek kayıt o CNAME'dir (hedefin adresleri kullanıcının
  bölgesinde satır değil) ve yerine A eklenir. Hedef aranamazsa Stop değil uyarı.
- **Cloudflare, NS'e göre.** NS Cloudflare ise proxy'li kayıt (turuncu bulut); NS başkasıysa
  "Cloudflare'de barınan sayfa" (park sayfası); bölge bilinmiyorsa tarafsız metin.
- **10 sn bütçe.** Bölge yürüyüşü ve NS sorguları toplam ~10 sn; bütçe biterse "DNS host"
  satırı hiç basılmaz ("kayıtlı olmayabilir" demez). CNAME hedef aramaları yerel çözümleyiciyle,
  bütçenin dışında.
- **`-wait`.** Her 15 sn bakar, yalnız sebep değişince satır basar; DNS denetimi durmayı
  bırakınca (OK ya da yalnız uyarı) bekleme biter ve port/HTTP/sertifika koşar. Süre dolarsa
  son rapor basılır, çıkış 1. Negatif `-wait` kullanım hatası; Ctrl-C "interrupted while
  waiting for DNS" basıp 1 ile çıkar.
- **RDAP yalnız `domain check`.** Kayıt firması IANA önyükleme dosyasından bulunan kayıt
  otoritesinin RDAP'ından alınır, üçüncü taraf yönlendirici (rdap.org) YOK. Satır en sonda
  basılır; yavaş ya da kapalı bir kayıt otoritesi sonucu asla değiştirmez; RDAP'ı olmayan
  uzantıda ve `.localhost`ta satır/istek yok. `app create/update` RDAP sorgusu yapmaz.
- **CNAME'li ad bölge sayılmaz.** `LookupNS` CNAME'i izleyip hedefin NS'lerini döndürüyor
  (`www.github.com` → github.com'un NS'leri, canlıda ölçüldü). Bölge yürüyüşü bir ada NS
  bulduğunda o ad CNAME ise onu bölge saymaz ve üste çıkar; yoksa `www CNAME @` kurulumunda
  rehber `@` kaydını değiştirtirdi. CNAME sorgusu hata verirse ad CNAME sayılmaz (eski davranış).
- **Cloudflare son eki `cloudflare.com`.** Müşteri NS'leri `*.ns.cloudflare.com`, Cloudflare'in
  kendi bölgeleri `ns3…ns7.cloudflare.com`; ikisi de etiket sınırında `cloudflare.com` ile eşleşir.
- **Basılan kabuk komutu doğrulanır.** Bölge ve ad yalnız `[a-z0-9.-]` (ad `@` de olabilir),
  değer geçerli IP değilse komut satırı basılmaz; ad çift tırnakla (`"@"`) yazılır: tek tırnak
  cmd.exe'de tırnağıyla geçiyordu, çıplak `@` PowerShell'de sözdizimi hatası; `-` ile başlayan
  etiketler ve IPv6 bölge kimlikleri reddedilir, Stop sonrası `-wait 10m` öneri satırı da yalnız düz adlarla basılır.
- **NS sınırı.** En çok 13 NS sorulur; genel olmayan (yerel ağ, loopback) NS adresine sorgu
  gitmez. Düşman bir bölge kullanıcının makinesinden paket yağdıramaz.
- **"Kayıtlı olmayabilir" notu** yalnız adın hiç A/AAAA kaydı yokken basılır (ör.
  `home.duckdns.org` gibi özel genel-son-ek adları çözülüyorken bu notu alıyordu).

### Ölçülenler (15 Ekim 2026)

- Tablodaki NS son ekleri herkese açık DNS'te çözüldü.
- erkanrzgc.dev (Vercel'den alındı) için RDAP `Name.com, Inc.` döndürdü: RDAP akredite kayıt
  firmasını verir, alışverişin yapıldığı dükkanı değil. Metin bu yüzden "aldığın yer" demez.
- `.tr` IANA RDAP önyükleme dosyasında yok; orada kayıt firması satırı çıkmaz.

### Ölçülenler (19 Ekim 2026, canlı, salt-okur)

Dalın ikilisiyle gerçek DNS'e karşı `kadran domain check <ad> kadran-client@<sunucu>`; sunucuya
yazılmadı. Hepsi 10 sn bütçenin çok altında (1,1–2,5 sn).

- `erkanrzgc.dev`: `✗ DNS` — A kaydı Vercel'in iki adresini gösteriyor, yetkili NS'lerin
  cevabı. `DNS host  Vercel (ns1.vercel-dns.com, ns2.vercel-dns.com)`, silinecek A/ALIAS satırı
  ve joker ipucu, `A @ <sunucu>`, `vercel dns add erkanrzgc.dev "@" A <sunucu>`, Vercel proje
  notu; `registrar Name.com, Inc.` ve "the DNS is at Vercel". Çıkış 1.
- `kadran.erkanrzgc.dev`: `✓ DNS` (sunucu), 80/443 açık, HTTP 308, Let's Encrypt sertifikası,
  kayıt firması satırı. Çıkış 0.
- `cloudflare.com`: ilk ölçümde NS'ler (`ns3…ns7.cloudflare.com`) TANINMADI ve "park sayfası"
  metni çıktı; son ek `cloudflare.com` yapıldıktan sonra `DNS host  Cloudflare (…)`, "proxied
  (orange cloud)" ve "DNS only (grey cloud)" tarifi.
- `www.github.com` (CNAME → github.com): düzeltmeden önce yürüyüş `www.github.com`'u bölge
  sayardı (incelemede ölçüldü); sonra kayıt adı `www`, bölge github.com. github.com'un NS'leri
  iki firmada (NS1 + Route 53) olduğundan firma tanınmadı ve NS adları basıldı. Sonuç yetkili
  cevaba dayanmadı (gerekçede "DNS host's own nameservers" yok), yerel kurallar uygulandı ve
  CNAME yerine yerel çözümleyicinin gördüğü A satırı gösterildi. Sebebi ölçülmedi (NS'ler
  arası uyuşmazlık olası); iki firmalı bölgeler için bilinen sınır.
- Mutasyon: `scripts/mutate-domaincheck.sh` 51/51 yakalandı (son düzeltmelerden sonra).

### Durum

PR #14 (`3d01847`) birleşti; v0.8.0 ile yayında. Rehber: `docs/guides/domains.md`.

## K-152 — www ve yönlendirme adları: bir uygulama, birden çok ad (2026-10-20)

**Durum:** PR #15 (`30b690f`) birleşti; v0.8.0 ile yayında. Özellik: `docs/specs/2026-10-20-www-yonlendirme-design.md`.

### Bağlam

Bir uygulama `example.com`'da yayındayken `www.example.com`'a gelen ziyaretçi Caddy'nin "rota
yok" cevabını alıyordu. Kullanıcının istediği (15 Ekim): www adresi `https://example.com`'a
yönlensin, www otomatik gelsin ve `-no-www` ile kapansın, başka adlar `-redirect` ile eklensin,
yönlendirme ters vekilin rotasında yapılsın ve hedef her zaman uygulamanın kendi domaini olsun.

### Karar

Aşağıdakiler benim kararım (spec'te **(karar)** işaretli):

- **Kapsam dışı: masaüstü.** Yalnız CLI ve API; masaüstü yeni alanları gösterebilir ama bu iş
  onu değiştirmez.
- **`app list` tablosu değişmez.** `app show` ve create/update sonucu "Redirects" satırı basar;
  `-json` yeni alanları taşır.
- **Eski sunucuya yeni CLI.** Cevapta alan yoksa CLI "this server does not support redirects
  (www, -redirect); upgrade kadrand" uyarır ve yönlendirme var demez.
- **www bir bayraktır, ad değildir.** Saklanan `www = true/false`; ad rota kurulurken türetilir.
  Sebep: `app update -domain` trafiği dağıtımsız taşır, saklanmış `www.eski.com` eski domaine
  yönlendirmeye devam ederdi.
- **Simetrik eş.** Domain eTLD+1 ise `www.<domain>`; `www.<eTLD+1>` ise `<eTLD+1>`; başka her
  alt ad için eş YOK (bayrak açık olsa da rota üretilmez, CLI www satırı basmaz, DNS denetimi
  yapmaz).
- **En çok 8 açık ad** uygulama başına.
- **Varsayılanlar.** Yeni CLI `app create`'te bayrağı açık gönderir (`-no-www` yoksa); sunucuda
  alan yoksa (eski CLI, mevcut uygulamalar, göç) değer KAPALI. Proto alanları `optional`.
- **Türetme `internal/appnames`'te.** Kadrand (rota ve çakışma) ile CLI (gösterim ve DNS)
  aynı işlevi kullanır; `proxydrv`'e konmaz çünkü aracı publicsuffix'e muhtaç olmamalı.
- **Çakışma bütün yapılandırmayı düşürmez.** Bir yönlendirme adı bir domain rotasıyla ya da
  başka bir yönlendirmeyle çakışırsa YALNIZ o yönlendirme atlanır ve `Result.SkippedRedirects`'e
  (ad → sebep) yazılır; domain rotaları öncelikli. `Skipped`'e yazılmaz: `moveTraffic` orayı
  "trafik taşınmadı" diye okur ve sağlam bir domain taşınmasını hata gösterirdi.
- **Başarısız dağıtım www'yi düşürmez.** Yeni sürümü rotalanamayan uygulamanın canlı rotası
  taşınırken (`carrySkippedRoutes`) canlı yönlendirmeleri de taşınır.
- **Özel Caddy modülü gerekmiyor** (aşağıdaki ölçüm); test kalıcı gerileme testi olarak kalır.

### Ölçülen (20 Ekim 2026)

`build/caddy/redirect_test.go`, Caddy v2.11.7: `static_response` değiştiricisi istek
yer tutucularını yeniden açmıyor. İstek yolu ya da sorgusu `{file.<yol>}`, `%7B…%7D`,
`{env.PATH}` ya da `{http.request.uri}` taşısa da Location'a dosya içeriği girmiyor; kontrol
grubu (şablonun kendisinde `{file.…}`) sızdırıyor, yani test sızıntıyı görebiliyor. Yol ve
sorgu korunuyor, `%0d%0a` kodlu kalıyor, `//evil.example/x` aynı host'ta kalıyor. Sonuç: özel
Caddy modülü GEREKMİYOR.

### Hükümler

- **S1: ele geçirilmiş kadrand yine de 308 üretebilir.** Aracı hedefin kümedeki bir domain
  olduğunu doğrular, bu hatalara karşı korur ve hedefleri yönlendirilen küme içinde tutar.
  Ele geçirilmiş bir kadrand'a karşı KORUMAZ: o önce seçtiği bir ana bilgisayar için (herhangi
  bir konteyner upstream'iyle) rota ekleyip sonra ona yönlendirebilir; aracı meşru domaini
  saldırganınkinden ayıramaz. Kabul edildi, sınırlı: ele geçirilmiş bir kontrol düzlemi gerekir,
  yalnız bu sunucuyu zaten gösteren adları etkiler, anahtar/dosya/exec açığı yoktur. Belgelendi:
  spec'in güvenlik satırı ve `SECURITY.md` ("Explicitly out of scope"). Yanılma maliyeti:
  `--allow-repo` verilmişse ele geçirilmiş kadrand'ın daha önce sahip olmadığı bir sunucu-dışı
  yönlendirmesi olur.
- **D1: sürüm düşürme.** Yönlendirme canlıyken kadrand bu sürümün altına düşürülürse eski çözücü
  aracının cevabını reddeder ve onarım/atlanmış-uygulama uzlaştırması temiz bir uzlaştırmaya
  kadar takılabilir. Çözüm: sürüm düşürmeden önce yönlendirmeleri kaldır (`-no-www` /
  `-redirect-rm`). CHANGELOG "Rolling back to v0.7.x"te belgelendi. Yanılma maliyeti:
  olağandışı bir sürüm düşürmeden sonra takılmış ters vekil.
- **E1: e2e curl denetimi canlı doğrulamaya taşındı.** e2e düzeneğinde Caddy/aracı yok;
  `www → 308`, yol/sorgu ve `-domain` sonrası hedef C projesinin canlı doğrulamasında ölçülür.
  Yerine `build/caddy/redirect_readback_test.go` altın rotayı gerçek Caddy'ye yükleyip admin
  API'sinden (yalnız loopback) geri okur ve anlamca karşılaştırır: `SafeRoutes`'un DeepEqual'ı
  bu varsayıma dayanıyor. Yanılma maliyeti: kadrand→aracı→Caddy kopukluğu ancak canlıda görünür.
  Canlıda ölçüldü: aşağıdaki "Canlı" bölümü.
- **Rotalanmayan uygulamada kaldırma hemen uygulanır (son inceleme).** `carrySkippedRoutes`
  canlı yönlendirmeyi yalnız ad hâlâ istenen adlar arasındaysa taşır; hedef koşulu yapısal
  (yalnız taşınan domaine gidenler). `-no-www` / `-redirect-rm` "removed" derken 308 artık
  canlıda kalmıyor; eklenen ad uygulama rotalanınca uygulanır ve cevap ikisini ayrı söyler.

### Canlı (Hetzner, 22 Ekim, v0.8.0, kullanıcı onayıyla)

Portfolyo `kadran.erkanrzgc.dev`'den `www.erkanrzgc.dev`'e taşındı; kök ve eski ad yönlendirme
oldu. Önce Vercel DNS'te `A @` ve `A www` sunucuya eklendi; ns1/ns2.vercel-dns.com 4 sn içinde
yalnız sunucunun adresini döndürdü. Sonra `kadran app update -domain www.erkanrzgc.dev -www
-redirect kadran.erkanrzgc.dev portfolio` (16:45:16–19 UTC, çıkış 0).

- **E1, yönlendirme.** `https://erkanrzgc.dev/privacy?x=1&y=a%20b` → `308`, `Location:
  https://www.erkanrzgc.dev/privacy?x=1&y=a%20b`, `Server: Caddy`; `kadran.erkanrzgc.dev` aynı.
  Yol ve sorgu (kodlanmış `%20` dahil) olduğu gibi korunuyor. Düz HTTP'de iki adım:
  `http://<ad>/p?q=1` önce AYNI adın https'ine 308 (Caddy'nin kendi :80 sunucusu), sonra
  yukarıdaki 308. `https://www.erkanrzgc.dev/…` uygulamanın 200'ü.
- **Ad başına sertifika.** Rota güncellemesinden hemen sonra (16:45:18) Caddy www ve kök için
  AYRI sertifika istedi; ikisi de ilk denemede geldi (www 4,7 sn, kök 5,3 sn; Let's Encrypt YE1,
  her birinin SAN'ında yalnız kendi adı). `kadran.erkanrzgc.dev` 3 Ekim'den kalan kendi
  sertifikasıyla (YE2) sürdü.
- **Kesinti yok.** Geçiş boyunca ~0,3 sn'de bir yoklandı (`--resolve` ile doğrudan sunucuya ve
  gerçek DNS ile). Sunucuda kök ve www, rota ve sertifika gelene kadar TLS hatası verdi
  (beklenen); 16:45:25'ten sonra 308/200. Gerçek DNS ile www hep 200; kök önce Vercel'in 307'si,
  16:45:28'de Kadran'ın 308'i, 16:46:49'da yine Vercel'in 307'si (çözümleyici iki cevap
  arasında). İki taraf da çalıştığı için ziyaretçi kesinti görmedi.
- **CLI bulgusu.** `app update` kök için "does not point at the server yet" yazdı; o anda yetkili
  NS'ler sunucuyu döndürüyordu, yalnız bu makinenin önbelleği eskiydi (`kadran domain check`
  aynı anda doğru söylüyordu). Düzeltme PR #16: Warn'da `domain check`'in gerekçesi basılır.
- **Sunucu.** Dört serviste çalışan ikili = diskteki, `NRestarts=0`; K-143 yetki sınırı yerinde;
  günlükte yalnız Caddy'nin bilinen satırları (yerel kök sertifikasını sistem deposuna kuramadı,
  sudo yok; :80'de HTTP/2 ve HTTP/3 atlandı).

### Açık

- **DNS'i olmayan adın ACME denemeleri ölçülmedi.** Her adın kendi sertifikasını ayrı aldığı
  22 Ekim'de canlıda görüldü (yukarıda), ama orada bütün adların DNS'i doğruydu. DNS'i olmayan
  bir www'nin başarısız ACME denemelerinin yalnız o adı etkilediği, kök domainin sertifikasının
  ayrı kaldığı hâlâ ÖLÇÜLMEDİ.

### Durum

PR #15 (`30b690f`) birleşti; v0.8.0 (22 Ekim) ile yayında, Hetzner'de canlı (yukarıda). Rehber:
`docs/guides/domains.md`.

## K-153 — Yeniden başlatma ölçümü; harf korumasının kaçırdığı Türkçe artıklar (2026-10-23)

**Durum:** PR #18 (`497b080`) birleşti; henüz yayınlanmadı.

### Yeniden başlatma (iki sunucu, kullanıcı onayıyla, ayrı ayrı)

İki sunucu da yeni çekirdeği bekliyordu ve mevcut birim setiyle (K-136 adları, K-143 soketleri)
HİÇ açılmamıştı: Hetzner'in son açılışı 30 Eylül, GCP'ninki 3 Ekim. İçeriden `systemctl reboot`;
öncesi ve sonrası aynı salt-okur betiklerle, kesinti dışarıdan sürekli yoklamayla ölçüldü.

| | GCP (e2-micro) | Hetzner (cx23) |
|---|---|---|
| çekirdek | 6.12.111 → 6.12.113 | 6.8.0-142 → 6.8.0-147 |
| açılış (systemd-analyze) | 44,2 sn | 19,9 sn |
| dışarıdan kesinti | 85 sn (sslip, `-k`'sız) | ~35 sn (www, gerçek DNS ve `--resolve`) |
| kadrand hazır → rota geri | 10 sn | 10 sn |

İkisinde de: journal'da `ordering cycle` 0; başarısız birim yok; hacim kökü `nosuid,nodev` ile
bağlı (K-039'un sessizce düştüğü yer); çalışan ikili = diskteki, `NRestarts=0`; K-143 sınırı
yerinde (admin soketine `kadran` 000, `kadran-proxy` 200); `--allow-repo` drop-in'i duruyor;
yalnız etkin sürümlerin konteynerleri kalktı (eskiler `Exited`). Hetzner'de Caddy rotaları
önce/sonra birebir aynı (5 ad).

Konteynerlerin ilkesi `no`; dönüşü kadrand yapıyor ve sıra iki sunucuda aynıydı: açılış
uzlaştırması "active release has no running replica" ile atlar → `proxy_unreconciled` KRİTİK
alarmı açılır → gözetmen 3 × 2 sn sonra konteyneri başlatır (`recreated=false`) → vekil
izleyicisi rotayı yükler → alarm kapanır (GCP 10 sn, Hetzner 20 sn sonra). Yani her yeniden
başlatma kısa bir kritik alarm üretir; Hetzner'in göndericisi (`OnBootSec=2min`) bunu Telegram'a
iletebilir. Bilerek değiştirilmedi: o 10–20 saniye boyunca trafik gerçekten akmıyor.

### Bulgu: alarm ayrıntısında Türkçe

Açılış alarmının ayrıntısı İngilizce cümlenin ortasında `rotalanamayan uygulama var:`
taşıyordu (`cmd/kadrand/main.go`, `reconcileAtStartup`'ın dönüş değeri). K-150 "ASCII
sözcükleri envanterin yeniden taranması yakaladı (kalan yok)" diyordu; yanlıştı. Envanter
dizeleri `slog` çağrısında, `sdnotify.Status`'ta ve `store.Alarm{Detail}` içinde arıyordu. Bu
dize bir fonksiyondan DÖNÜYOR ve ayrıntıya başka bir dosyada (`recordProxyAlarm`) ekleniyor.
Koruma (`TestServerErrorsAreEnglish`) yalnız Türkçe harfe baktığı için tamamen ASCII olan dizeyi
de göremedi.

Aynı sınıftan ikinci artık, ASCII Türkçe sözcük listesiyle yapılan taramada çıktı: yedek
denetim kaydının parametre anahtarları `dosya`/`bayt` (`internal/api/backup.go`). Öbür
kayıtların anahtarları İngilizce (`source`, `branch`, `domain`).

### Karar

- Alarm ayrıntısı: `some apps could not be routed: …` (açılış günlüğündeki satırla aynı ifade).
- Denetim anahtarları: `file`, `bytes`. **Sözleşme taraması:** bu anahtarları okuyan kod, betik,
  masaüstü ya da belge yok. Saklanmış eski kayıtlar olduğu gibi kalır; zincir saklanan değerin
  özetini (`ComputeHash` içinde `ParamsJSON`) doğruladığı için doğrulama etkilenmez.
  Parametreleri gösteren tek yer masaüstünün denetim ayrıntısı ve orada ham JSON basılıyor:
  eski kayıtlarda `dosya`/`bayt`, yenilerde `file`/`bytes`.
- **Koruma:** `english_test.go`'ya `turkishWords` (büyük/küçük harf duyarsız, sözcük sınırlı:
  `uygulama`, `rotalanamayan`, `dosya`, `bayt`, `yok`, `hata`, `sebep`, …). Liste bilerek dar:
  gömülü betiklerin değişken adları (`kullanici`, `hedef`) ve dosya adları (`kasa-coz.sh`)
  eşleşmesin. Betik testine girmedi: göndericinin kip adı `hata` sözleşme (K-150).
- **KIRMIZI ölçüldü:** düzeltmeden önce test tam bu üç dizede düştü (`main.go:430`,
  `backup.go:44`, `backup.go:45`); CLI ve sunucu paketlerindeki başka hiçbir dize sabitinde
  eşleşme yok, yani liste yanlış alarm üretmiyor. Düzeltmeden sonra yeşil.

### Ölçüm

`gofmt -l` boş, `go vet`, `go test -count=1 ./...` yeşil, `golangci-lint` 0 bulgu.

### Açık

- Liste bir sözlük değil; listede olmayan bir ASCII Türkçe sözcük yine geçebilir. Yakaladığı
  şey bu iki artığın sınıfı: dönüş değeriyle ya da anahtar adıyla taşınan kısa metin.

## K-154 — Caddy geri okuması katı: modellenmemiş alan ve harf varyantı (2026-10-24)

**Durum:** PR #19 (`4970ceb`) birleşti; henüz yayınlanmadı.

### Bağlam

Aracı (`kadran-proxy`, K-143) her yüklemeden ve her vekil denetiminden sonra canlıyı doğruluyor:
`GET /config/` → `proxydrv.Config` → `SafeRoutes`, yani FixedConfig'in kurabileceğiyle
`reflect.DeepEqual`. Çözme düz `json.Unmarshal`'dı: Go yapılarında karşılığı olmayan alan
karşılaştırmaya hiç girmeden atılıyordu. www yönlendirme işinin (K-152) güvenlik incelemesi bunu
gördü ve bir görev olarak ayrıldı.

İstismar ham admin soketine yazmayı gerektiriyor (root ya da aracının kendisi); bu derinlemesine
savunma, açık bir yetki yükseltme değil.

### Eski kodda ölçüldü

FixedConfig çıktısına (bir domain rotası, bir yönlendirme) her yapı düzeyine bir alan eklendi ve
Caddy'nin kodladığı biçimde geri okundu. **15/15 "güvenli" sayıldı:** kökte `storage`, `admin`'de
`config`, `logging`'de `sink`, log'da dosyaya yazan `writer`, `apps`'te `tls`, `http`'de
`grace_period`, sunucuda `automatic_https`, rotada `group`, eşleşmede `path`, `encode`'da
`minimum_length`, `reverse_proxy`'de `transport` ve dosya okuyan `handle_response`, upstream'de
`max_requests`, `static_response`'ta `abort` ve `close`.

İlk düzeltmeden (yalnız `DisallowUnknownFields`) sonra otomatik güvenlik incelemesi ikinci bir
yol buldu: Go'nun çözücüsü anahtarları büyük/küçük harf duyarsız eşliyor. `"Upstreams"` bilinmeyen
alan sayılmıyor, `upstreams` alanına düşüyor ve sıralı kodlamada sonra gelen `upstreams` onu
eziyor; `"Admin"`, `"Dial"` de aynı. Ölçüldü: üçü de katı çözümden geçti.

### Karar

`proxydrv.decodeLive` (`Current` onu çağırıyor):

- `DisallowUnknownFields`: ret sebebi alanı ADLANDIRIR (`json: unknown field "transport"`);
  vekil alarmının ayrıntısında operatör neyin eklendiğini görür.
- Sondaki veri reddi (`trailing data after the live config`).
- **Ağaç karşılaştırması:** çözülen yapı yeniden kodlanıyor ve cevapla genel JSON ağacı olarak
  `DeepEqual`. Yalnız kadran'ın yazdığı biçim geçer: harf varyantı, açıkça yazılmış boş değer,
  modellenmemiş alan.

**Neden meşru geri okumayı bozmuyor.** Caddy v2.11.7 `GET /config/`'u sakladığı ağaçtan
`json.Encoder` ile üretiyor (`admin.go`, `unsyncedConfigAccess`), varsayılan doldurmuyor;
FixedConfig `omitempty` ile yazıyor. Ölçüldü: iki sunucunun canlı `/config/` cevabı (salt-okur,
`kadran-proxy` kimliğiyle; Hetzner 3 rota/2 yönlendirme, GCP 1 rota) ve açılış dosyası
`deploy/caddy/config.json` yeni çözümden ve `SafeRoutes`'tan geçti. Canlı cevaplar depoya
girmedi (sslip adı sunucu IP'sini taşıyor); açılış dosyası ve FixedConfig çıktısı testte.

**Yinelenen anahtar denetimi eklenmedi.** Caddy cevabı bir haritadan kodluyor, aynı anahtar iki
kez gelemez; aracının istek tarafındaki `uniqueJSON` olduğu yerde kaldı.

**Kurcalanırsa.** Aracının `GET`'i 502 döner; kadrand'ın vekil izleyicisi uyarı yazar ve 3
ardışık turdan sonra KRİTİK `proxy_unreconciled` alarmı açar (Telegram). Önceden sessizdi.

### Testler ve mutasyon

`internal/proxydrv/livedecode_test.go`: 16 alan ekleme (harf varyantı `Upstreams` dahil), 2
yeniden adlandırma (`Admin`, `Dial`), sondaki belge; kontrol grubu yönlendirmeli FixedConfig
geri okuması ve açılış dosyası; Linux'ta sahte admin üzerinden `Current`.

`mutate-proxyadmin.sh`'e dört mutant. Ara bulgu: `DisallowUnknownFields` ve açık sondaki-veri
denetimi ağaç karşılaştırmasıyla örtüşüyor; ilk denemede ikisinin mutantı YAŞADI. İkisi de
tutuldu, çünkü sebebi adıyla söylüyorlar; testler artık sebebi de doğruluyor ve Windows'ta üç
mutant yakalandı. "`Current` katı yolu atlıyor" mutantını yalnız Linux testi görür (CI).

### Ölçüm

`gofmt -l` boş; `go vet ./...` ve `golangci-lint run ./...` (Windows) ile `GOOS=linux` için
`proxydrv` ve `proxyguard` paketleri 0 bulgu; `go test -count=1 ./...` (Windows) yeşil;
`check-exec-surface.sh` geçti. Linux'taki `Current` testi ve tam mutasyon betiği CI'da koşar.

## K-155 — İki aşamalı giriş: TOTP ve kısa ömürlü oturum jetonu (2026-10-28)

**Durum:** PR #20 ile main'de (`21a80cb`), v0.9.0'da yayımlandı. GCP'de canlı ölçüldü (28
Ekim); Hetzner v0.9.0'a yükseltildi (TOTP kapalı); masaüstü sidecar'ı ölçülmedi.
**Tasarım:** `docs/specs/2026-10-24-totp-design.md`. **Plan:** `docs/plans/2026-10-24-totp.md`.

### Neden

Ele geçirilmiş bir yönetici SSH anahtarı tek başına her şeyi yapıyordu: ortam değişkenlerinin
değerlerini okumak, uygulama silmek, geri almak. Şartname §1.3 TOTP ve imzalı kısa ömürlü jeton
istiyor; K-076'nın beklettiği kapı da bu. Kadran'da giriş ekranı yok, her çağrı ayrı bir SSH
bağlantısı. Bu yüzden "giriş" bir kodla alınan 8 saatlik bir jeton.

### Ne yapıldı

- `internal/totp`: RFC 6238 (HMAC-SHA1, 30 sn, 6 hane, ±1 adım; Ek B vektörleriyle sınandı),
  kurtarma kodları (10 × 10 base32, SHA-256), jeton `v1.<yük>.<HMAC-SHA256>` (önce imza, sonra
  JSON), kilit süreleri.
- Göç `0011_totp`: `totp` (tek satır), `totp_recovery`, `totp_failures`.
- Beş RPC (`Login`, `BeginTotpEnrollment`, `ConfirmTotpEnrollment`, `DisableTotp`,
  `GetTotpStatus`) ve `PingResponse.totp_required`. Protokol 3 kaldı.
- Zorlama K-131'in yetki önleyicisinde (`SessionGate`): rol `admin` ve TOTP açıksa `Ping` ile
  `Login` dışındaki her çağrı `kadran-session` metadata'sında geçerli jeton ister. Durum her
  çağrıda veritabanından okunuyor; okunamazsa çağrı düşer (kapı açık kalmaz).
- İstemci: hedef başına jeton dosyası (`os.UserConfigDir()/kadran/sessions`, `0700`/`0600`,
  geçici dosya + rename), tekli ve akış önleyicileri, `login`, `logout`, `totp
  status|enable|disable|reset`. Masaüstü sidecar'ı aynı dosyayı okuyor.
- Kökün kaçış yolu: `kadran totp reset [-sudo] root@sunucu` → sunucuda `setpriv` ile `kadran`
  olarak `kadrand -totp-reset`; denetim kaydı `totp.reset` (`origin=local`). Daemon durmuyor.

### Kararlar (tasarımdan sapmalar ve geliştirmede verilenler)

1. **Saat ipucu çağırana gösterilmiyor** (otomatik güvenlik incelemesi). "Saatini kontrol et"
   yalnız ±4 adım içindeki kodlara denseydi, saldırgana tahmin ettiği kodun birkaç dakika sonra
   geçerli olacağını söylerdi. Her yanlış kod aynı mesajı alıyor (`code rejected: check that the
   code is current and your phone's clock is correct`); `clock` ile `wrong_code` ayrımı yalnız
   denetim kaydında. Tasarımdaki `TestLoginOutsideWindowMentionsClock` bu yüzden
   `TestLoginOutsideWindowSameMessageAuditsClock` oldu.
2. **Deneme, kod denenmeden ÖNCE sayılıyor** (güvenlik incelemesi: kilit TOCTOU).
   `ReserveLoginAttempt` okuma ve saymayı tek `BEGIN IMMEDIATE` işleminde yapıyor; kilitliyse
   `ErrLoginLocked` döner ve sayaç büyümez. "Bak → dene → yaz" üç adım olsaydı paralel SSH
   bağlantıları 5'ten fazla kod denerdi. Ölçüldü: 20 paralel denemenin tam 5'i başladı.
3. **İmza anahtarı HER onayda dönüyor; önceki anahtar yalnız tanınmak için tutuluyor**
   (`prev_token_key`). Önceki anahtarla imzalı jeton hiçbir zaman kabul edilmez; yalnız
   "invalid" yerine "session expired" alır (Review Focus 3). İlk sürümde anahtar yeniden
   kurulumda KORUNUYORDU ve bedeli "anahtarı okuyabilen aynı satırdaki sırrı da okur" diye
   yazılmıştı. Tüm-dal incelemesi bu bedelin yanlış olduğunu gösterdi: sır yeniden kurulumda
   değişiyor, anahtar değişmiyordu. Eski bir veritabanı kopyasını (yerel yedek ya da uzak yedek
   artı age kimliği) okuyan biri bir yönetici anahtarıyla YENİ kuşak için jeton basabilirdi, çünkü
   kuşak tahmin edilebilir bir sayaç. Sızıntı şüphesiyle yeniden kurmak tam da bunun önemli olduğu
   an. Göç `0011` yayımlanmamıştı, sütun oraya eklendi. Kuşak denetimi artık yedek savunma: tek
   başına kaldırılması hiçbir şey açmıyor (ölçüldü, mutantı betikten çıktı).
4. **Yeniden kurulum oturumun yanında GÜNCEL kod istiyor** (güvenlik incelemesi; tasarım
   yalnız jeton diyordu). Yalnız jetonla, çalınmış bir jeton sırrı değiştirip sahibini dışarıda
   bırakabilirdi. Kapatmayla aynı yol (`stepUp`): boş kod tahmin değil, sayılmaz
   (`InvalidArgument`); yanlış kod kilide sayılır. Onay kodu da aynı kilide sayılıyor.
   Tüm-dal incelemesinden sonra kurtarma kodu da geçiyor (`-recovery`): telefonu kaybolan ama
   kurtarma kodları duran kullanıcı yeni telefonu kökü beklemeden kurabilsin. Çalınmış bir jeton
   yine yetmez, kurtarma kodları ayrı bir sır. Giriş ve adım yükseltme aynı doğrulamadan
   geçiyor (`verifyProof`).
5. **Her doğru kod sayacı ve kilit alarmını siliyor** (giriş, onay, kapatma, yeniden kurulum).
   Önce yalnız giriş siliyordu; başarılı onaylar ve kapatmalar kilide doğru birikirdi.
6. **Kurulum ve onay parmak izi istiyor.** Parmak izsiz bir çağıran TOTP'yi açıp sonra giriş
   yapamaz, kendini kilitlerdi.
7. **Parmak izsiz yönetici** (sunucudaki yerel soket) TOTP açıkken ayrı bir mesaj alıyor:
   `admin commands need an SSH key identity, so run kadran from your workstation over SSH`.
   Tasarımın kararı (parmak izsiz yönetici çağrısı yok) aynen; ama ona "kadran login" demek bir
   döngüydü, çünkü jeton alamıyor. CLI yerel hedefe login ipucu vermiyor.
8. **Uyum mesajı** tasarımdakinden farklı: `TOTP is on for this server: sign in with "kadran
   login" (upgrade kadran if it has no login command)`.
9. **İstemci:** CLI jetonu yalnız Ping `totp_required` derse ekliyor. Sidecar her çağrıda
   dosyayı yeniden okuyor (önbellekteki bağlantı dahil, Ping'e bakmadan): masaüstü açıkken
   CLI'da yapılan login ya da logout bir sonraki çağrıda geçerli. Bozuk bir oturum dosyası
   komutu DURDURMUYOR, uyarıyor: login de bağlanmaktan geçiyor ve dosyayı yeniden yazacak tek
   komut o.
10. **`IsSessionError` sunucunun durumunu `errors.As` ile buluyor.** Komutlar hatayı sarıyor
    (`alarms: %w`); `status.FromError` sarılmış hatada mesajı tüm metin yapıyor ve önek
    eşleşmesi sessizce düşüyordu. Önce testle kırmızı gösterildi.
11. `logout` "signed out" demiyor: sunucuda jeton listesi yok, kopyalanmış bir jeton süresi
    dolana kadar geçerli. Hepsini düşürmek yeniden kurulum ya da sıfırlama.
12. Sıfırlama: TOTP kapalı ve bekleyen kurulum yoksa hiçbir şey yazılmıyor (zincire boş bir
    "sıfırlandı" düşmez). Uzak betik önce `kadran` kullanıcısını arıyor (yoksa 3, "run kadran
    bootstrap first"), sonra temiz ortamla `setpriv`. `runKeys`'in çıkış eşlemesi
    `remoteFailure`'a taşındı, anahtar işlemleri ve sıfırlama paylaşıyor; mesajlar aynı.
13. Metadata anahtarının tek kaynağı `totp.SessionMetadataKey`.

### Ölçüm

- **Testler:** dalda 99 yeni test (`internal/totp` 15, `internal/store` 11, `internal/api` 36,
  `internal/client` 11, `cmd/kadran` 18, `cmd/kadrand` 3, `internal/bootstrap` 5). `gofmt -l`
  boş, `go vet ./...` ve `go test -count=1 ./...` yeşil, `golangci-lint` üretilmiş `*_grpc.pb.go`
  dışında 0 bulgu, `check-exec-surface.sh` değişmez, `go.mod`/`go.sum` değişmedi.
- **Linux:** WSL Ubuntu'da Go yok; `cmd/kadran`, `internal/client`, `internal/bootstrap` ve
  `cmd/kadrand`'ın test ikilileri Windows'ta `GOOS=linux` ile derlenip orada koşturuldu: PASS.
  Linux'a özel `TestManagementTimeoutIncludesInitialConnection` (cli'sız sidecar) ve
  `TestSessionFileMode`'un `0600`/`0700` denetimi dahil. Uzak sıfırlama betiği gerçek bash'te
  ayrıştı ve `kadran` kullanıcısı olmayan makinede setpriv'e varmadan 3 ile çıktı (Windows git
  bash ve WSL).
- **Mutasyon:** `scripts/mutate-totp.sh`, 25 mutant, 25 yakalandı. Planın 10 mutantından
  kuşak denetimi çıktı (karar 3), kalan 9'a ek 16: Verify son adımı yok sayıyor; eşzamanlı ikinci
  giriş (koşullu kabul yok sayılıyor); boşluklu kod; anahtar dönmüyor; önceki anahtarın jetonu
  "geçersiz" alıyor; akış çağrısında oturum denetimi yok; dağıtım rolü jeton istiyor; parmak
  izsiz yöneticiye login döngüsü; giriş ve adım yükseltme denemeyi önce saymıyor; onay kodu
  kilide sayılmıyor; başarılı giriş sayacı silmiyor; kurtarma alarmı sabit kimlikli; kapatma ve
  sıfırlama alarmları kapatmıyor; yeniden kurulum güncel kod istemiyor; sarılmış oturum hatası
  tanınmıyor. Betik CI'ın mutasyon işinde glob ile kendiliğinden koşuyor (üç kapı yerinde).
- **Mutasyonun bulduğu:** `TestSuccessfulLoginClearsLockAlarm` boşa geçiyordu. Karar 5'ten sonra
  onay da aynı alarmı kapatıyor ve "kapatılanlar" listesi daha kurulumda doluyordu; giriş hiç
  silmese de test yeşildi. Liste girişten önce boşaltılıyor ve sayaç da denetleniyor; mutant
  artık ölüyor.
- **CI'ın bulduğu:** `mutate-authz.sh`'in iki kablolama iğnesi bayatlamıştı. Önleyiciler artık
  `service` alıyor (`AuthzUnaryInterceptor(service)`), iğneler ise argümansız hâli arıyordu.
  Yerelde yalnız `mutate-totp.sh` koşmuştu; CI'daki tek eşleşme kapısı ("MUTASYON
  UYGULANAMADI") yakaladı, ölçüm sessizce boşa düşmedi. İğneler güncellendi, betik yerelde 31/31.
- **Review Focus**, her test kendi mutantına karşı TEK BAŞINA koşuldu:

  | Odak | Test | Mutant | Sonuç |
  |---|---|---|---|
  | 1 saat kayması | `TestLoginOutsideWindowSameMessageAuditsClock` | pencere ±2 | kırmızı |
  | 2 aynı kod iki kez | `TestAcceptTOTPStepIsOneShot` | `AcceptTOTPStep` hep doğru | kırmızı |
  | 2 aynı kod iki kez | `TestVerifyReplay` | Verify son adımı yok sayıyor | kırmızı |
  | 2 aynı kod iki kez | `TestStaleReadCannotReuseAcceptedCode` | koşullu kabul yok sayılıyor | kırmızı |
  | 3 eski jeton | `TestOldGenerationTokenIsRejected` | önceki anahtar tanınmıyor | kırmızı |
  | 3 eski jeton | `TestReenrollRotatesTokenKey` | anahtar dönmüyor | kırmızı |
  | 4 CI anahtarı | `TestDeployRoleIsExemptFromSession` | dağıtım rolü jeton istiyor | kırmızı |
  | 5 yarım kurulum | `TestPendingEnrollmentExpires` | süre denetimi yok | kırmızı |

  Tekrar iki katmanla kapalı. API testi `TestLoginRejectsReplayedCode` tek katmanlı
  mutantların İKİSİNDE de yeşil kalıyor, çünkü öbür katman tutuyor. Bu derinlemesine savunma
  ölçüldü; her katmanı kendi testi koruyor. Sunucudaki koşullu kabul dalını ilk sürümde hiçbir
  test korumuyordu (inceleme ölçtü). `TestStaleReadCannotReuseAcceptedCode` sırayı elle kuruyor:
  durum kabulden önce okunur, sonra aynı kod gelir. Zamanlamaya bağlı değil.
  `TestConcurrentSameCodeOneWins` aynı mutantı Windows'ta da yakaladı, ama kanıt olarak
  deterministik olana dayanılıyor.

### Tüm-dal incelemesi (2026-10-28)

Taze bir inceleyici (opus) dalın tamamını okudu. Kritik bulgu yok. Altı bulgu tek turda
düzeltildi, her biri önce kırmızı bir testle:

1. **Telefon kayıp, kurtarma kodları duruyor: yeni telefon ancak kökle kurulabiliyordu.** Rehber
   "yeniden kur" diyor, yeniden kurulum ise eski telefonun kodunu istiyordu. Adım yükseltme artık
   kurtarma kodu da kabul ediyor (`BeginTotpEnrollmentRequest.recovery_code`,
   `DisableTotpRequest.recovery_code`, CLI'da `-recovery`). Testler:
   `TestStepUpAcceptsRecoveryCode`, `TestReenrollWithRecoveryFlag`, `TestDisableWithRecoveryFlag`.
2. **Kurtarma alarmı anahtar başına yalnız BİR kez bildiriyordu ve hiç kapanmıyordu.** Alarm
   yöneticisi yalnız yeni kimliği bildiriyor (`ON CONFLICT DO NOTHING`). Sahte alarm her
   `Raise`'i kaydettiği için testler bunu göremiyordu. Kimlik artık kullanım başına (kalan kod
   sayısıyla). Kurtarma alarmlarını yeniden kurulum, kapatma ve sıfırlama kapatıyor; kilit
   alarmlarını kapatma ve sıfırlama. Testler GERÇEK `alarm.Manager` ile:
   `TestRecoveryAlarmNotifiesEveryUse`, `TestDisableClosesTotpAlarms`,
   `TestReenrollClosesRecoveryAlarms`, `TestTOTPResetClosesTotpAlarms`.
3. **Anahtarın korunması kararının bedeli yanlıştı** (karar 3). Test: `TestReenrollRotatesTokenKey`
   (eski anahtar ve yeni kuşakla basılmış jeton reddediliyor).
4. **Akış çağrılarındaki oturum denetimini hiçbir test korumuyordu** (ölçüldü). Test:
   `TestAdminStreamNeedsSession`.
5. **"Aynı kod aynı anda iki kez" sunucu düzeyinde sabitlenmemişti** (ölçüldü). Testler:
   `TestStaleReadCannotReuseAcceptedCode`, `TestConcurrentSameCodeOneWins`.
6. **Boşluklu kod** (`123 456`, uygulamaların gösterdiği biçim) reddedilip kilide sayılıyordu
   ve "saatini kontrol et" diyordu. İnceleme bunu Minor saydı; etkisine göre (yanlış yere
   yönlendiren mesaj ve kilit) düzeltmeye alındı. `Verify` ve `InWindow` boşlukları atıyor.
   Testler: `TestSpacesInCodeAreIgnored`, `TestSpacedCodeIsAccepted`.

Ertelenen küçükler (Minor): onay, işleyicinin okuması ile güncelleme arasında başka bir `Begin`
gelirse görülmemiş bir bekleyen sırrı etkinleştirebilir (dar pencere, yeniden kurulum adım
yükseltme istiyor); onaydan sonra denetim yazılamazsa kurtarma kodları kaybolur; Ping'in
`totp_required`'ı boşsa jeton gönderilmiyor; "-1 left" alarm metni; boş sıfırlamadan sonra da
"turn it back on" satırı; yeniden kurulum oturum olup olmadığını bilmeden kod soruyor.

### Canlıda (GCP, 28 Ekim, kullanıcı onayıyla, her adım ayrı)

- **Yükseltme:** v0.9.0 yayın dosyalarından (geri indirilip `sha256sum -c`; sunucu tar'ı boş
  dizine açılıp hem `-repo` hem `-binaries` oldu), `bootstrap -sudo`, 238 sn. Kurulum sonrası
  denetimin tamamı ✓; ters vekil yeniden başlamadı (md5 `197423ba26e6` aynı). Site yarım
  saniyede bir yoklandı: 123/123 `200`. Göç `0011_totp` uygulandı (3 tablo), öncesinde
  `kadran.db.pre-0011_totp` alındı; `authorized_keys` özeti önce/sonra aynı; iki zincir geçerli.
- **Eski sunucu:** yükseltmeden ÖNCE v0.9.0 CLI ile v0.8.0'a `totp status`: "this server does
  not support TOTP; upgrade it with kadran bootstrap", çıkış 1. Bu mesaj yalnız `Unimplemented`
  gelince basılıyor; kayıtsız yöntemin önleyiciye uğramadığı varsayımı böylece ölçüldü.
- **Açma:** kullanıcının kendi terminalinde ve telefonundaki doğrulayıcıyla (sır ve kurtarma
  kodları transkripte girmesin diye). Telefonun kodu kabul edildi, saat sorunu çıkmadı.
  Denetimde 5 `totp.enroll`, 3 başarısız ve 1 başarılı `totp.confirm`; 3 hata kilide varmadı,
  doğru kod sayacı sildi.
- **Zorlama:** kayıtlı oturumla `status` ve `totp status` çalışıyor. Oturumsuz (boş yapılandırma
  dizini) `status` ve `app list` `Unauthenticated` alıyor, altında "run: kadran login …".
- **Giriş:** `logout` sunucuya kayıt düşmüyor (karar 11). `login` → `auth.login SUCCESS`, oturum
  dosyası yeniden yazıldı. Bir deneme mobil ağda SSH zaman aşımıyla düştü; kod sunucuya
  varmadı, sayılmadı.
- **Kilit:** boş yapılandırma diziniyle 5 farklı yanlış kod; beşi de aynı mesajı aldı (karar
  1). 6. deneme `ResourceExhausted` "too many failed codes for this key: try again in 1m0s";
  sayaç 5'te kaldı (kilitliyken deneme sayılmıyor), süre 1 dk. `login_lockout` uyarısı açıldı;
  `totp status` kilitli anahtarı ve bitişini gösteriyor. Kilitliyken AÇIK oturum çalışmaya
  devam etti: kilit yalnız yeni girişi durduruyor. Kilit bitince doğru kodla giriş alarmı
  kapattı, kilit listesi boşaldı.
- **Kurtarma kodu:** `login -recovery` → `auth.login SUCCESS`, 9 kod kaldı, `login_recovery`
  uyarısı ("9 left").
- **Sıfırlama:** `kadran totp reset -sudo panely-kurulum@…` → "TOTP disabled; every session is
  invalid". `totp status` off, oturumsuz çağrılar yeniden açık, kurtarma alarmı kapandı,
  `totp.reset`'in aktörü `root`. `kadrand` aynı PID'de, `NRestarts=0`; veritabanı dosyaları (WAL
  dahil) `kadran:kadran 600`, kökün yeni dosyası 0; iki zincir geçerli.
- **Atlanan:** "aynı jeton başka anahtarla". Sunucuda tek yönetici satırı var ve `key add`
  yalnız dağıtım anahtarı ekliyor; ikinci bir yönetici anahtarı `authorized_keys`'i
  değiştirmeyi gerektirirdi. Bağ testlerde ölçülü (parmak izi uyuşmazlığı).
- **Kullanıcı deneyimi bulgusu:** kurulum zordu. Doğrulayıcı uygulama boşlukla gruplanmış sırrı
  kabul etmedi; `code:` istemi neyin yazılacağını söylemiyor (kullanıcı önce sırrı yazdı); QR
  yok. Bir ekran görüntüsünde sır göründü, kurulum onaylanmadan yeniden başlatıldı (yeni sır).
  İyileştirme v0.9.1'e.
- GCP'de TOTP şimdi KAPALI.

### Canlıda (Hetzner, 28 Ekim, yalnız yükseltme, kullanıcı onayıyla)

- Aynı yayın dosyalarından `bootstrap root@…`, 202 sn. Kurulum sonrası denetimin tamamı ✓; ters
  vekil yeniden başlamadı (aynı PID, 23 Ekim'den beri), üç konteyner "Up 4 days". Göç `0011`
  uygulandı; `authorized_keys` özeti önce/sonra aynı (yönetici + portfolio dağıtım satırı);
  `--allow-repo` drop-in'i duruyor ve çalışan `kadran-exec`'in argümanında; üç zamanlayıcı
  etkin; başarısız birim 0; uyarı günlüğü boş; alarm yok; iki zincir geçerli; TOTP kapalı.
- **Kesinti ölçülemedi.** Yoklama bu kez mobil bağlantıdan yapıldı ve paket yüklenirken bağlantı
  doydu: 37 örneğin 14'ü `000` (curl yanıt alamadı). İlki kurulum BAŞLAMADAN (yükleme öncesi)
  geldi. Sunucu tarafında kesinti izi yok: Caddy aynı süreç, pencerede error/warn 0, aracının
  10 sn'lik geri okumaları kesintisiz yanıtlandı, yalnız iki "config is unchanged". Hemen
  sonra GCP'den Hetzner'e 20/20 `200`, aynı anda bu makineden 19/20. Yani `000`'lar yerel ağın;
  ama bu bir çıkarım, kesintisizlik bu yükseltmede ÖLÇÜLMEDİ. Yoklamayı bağımsız bir noktadan
  (örn. diğer sunucudan) yapmak gerekirdi.

### Canlıda ölçülmeyen

- Masaüstünün gerçek sidecar'ı ile CLI'da alınan oturumu kullanması.
- Hetzner'de TOTP (kapalı; ancak kullanıcı isterse açılır).

### Açık

- Yıkıcı işlemde ayrıca taze kod (step-up) yok: 8 saatlik oturum yıkıcı çağrıları da kapsıyor.
  K-076'nın gevşetilmesi ayrı karar.
- Masaüstünde kod penceresi yok; giriş CLI'dan.
- Sırrın veritabanında düz durması (kasa açamaz). Yerel yedek `0600 kadran`, uzak yedek age
  ile şifreli.
- Kilit mesajındaki süre Go biçiminde (`2m0s`).
- Açılmış bir akış (günlük takibi, dağıtım) jetonun süresi dolunca kesilmiyor; denetim akışın
  başında.

## K-156 — TOTP kurulumu: QR, tek parça anahtar, yerel kod denetimi (2026-10-28)

**Durum:** PR #22 ile main'de (`03935bf`), v0.9.1'de yayımlandı (2026-10-29). Yalnız `kadran`
istemcisi değişti. İki sunucu da v0.9.1'e yükseltildi; iki noktadan yoklandı, kesinti yok.
29 Ekim'de iki sunucuda da TOTP v0.9.1 istemcisiyle açıldı; kurulum ikisinde de ilk denemede.

### Neden

K-155'in GCP ölçümünde kurulum zordu. Doğrulayıcı uygulama boşlukla gruplanmış anahtarı kabul
etmedi. `code:` istemi neyin yazılacağını söylemiyordu; kullanıcı anahtarı yazdı. QR yoktu,
anahtar elle girildi. Her yanlış onay kilit sayacına eklendi ve komuttan çıkmak yeni bir sır,
telefonda yeni bir kayıt demekti: denetimde 5 `totp.enroll`, 3 başarısız `totp.confirm`. Bir ekran
görüntüsünde sır göründü.

### Ne yapıldı

- `totp enable` önce QR'ı (otpauth bağlantısı), altında tek parça anahtarı ve bağlantıyı basıyor;
  talimat iki adımlı ("not the key"). İstem `6-digit code from the app`; aynısı `login`, yeniden
  kurulum (`current …`) ve kapatmada.
- `promptCode`: boşluklar sunucudaki gibi atılıyor (`123 456`). 6 ASCII rakam olmayan giriş
  sunucuya GÖNDERİLMİYOR, yani kilit sayacına eklenmiyor; neye benzediği söyleniyor (kurulum
  anahtarı, kurtarma kodu, diğer) ve en çok 3 kez soruluyor. Kurulumda yeniden sormak aynı sırla
  devam etmek demek. `-recovery` yollarına uygulanmıyor; kurtarma kodunu sunucu denetliyor.
- QR: `rsc.io/qr` v0.2.0, seviye L, 4 modül sessiz bölge, yarım blok karakterleri. KOYU modüller
  blok, açıklar ve sessiz bölge boşluk: koyu zeminli terminalde kod ters renkli (koyu zeminde
  açık kareler), etrafında beyaz kutu yok; açık zeminli terminalde normal renkli. Renk kaçış kodu
  yok, çünkü her Windows konsolu işlemiyor. Ters kodu okumayan uygulama için anahtar ve bağlantı
  altında.
- QR'a giden bağlantıdan Key URI varsayılanına EŞİT parametreler (`algorithm=SHA1`, `digits=6`,
  `period=30`) atılıyor (`qrLink`); başka bir değer, tekrarlanan ya da bozuk parametre olduğu gibi
  kalıyor. Ekrana yazılan bağlantı sunucununki, tam.
- Bağımlılık yalnız istemcide: `kadrand`, `kadran-exec`, `kadran-proxy`, `kadran-vault` ve
  `kadran-connect`'in `go list -deps`'inde yok (`GOOS=linux`, ölçüldü). `tools/thirdparty`
  lisansını "Used by: kadran" ile topluyor.

### Neden bu kütüphane

`rsc.io/qr` tek modül, bağımlılıksız, saf Go; lisansı BSD-3-Clause ("The Go Authors").
`github.com/mdp/qrterminal` onun üstüne kurulu ve bir modül daha ekliyor; `skip2/go-qrcode` ayrı
bir yazarın ayrı bir kod tabanı. Kodlamayı (Reed-Solomon, maskeleme) kendimiz yazmak daha büyük
bir risk olurdu. Terminale çizim ise bizim (`cmd/kadran/qr.go`).

### Çizim nasıl seçildi

İlk sürüm (PR'daki ilk commit) normal renkliydi: açık modüller ve sessiz bölge blok, yani koyu
terminalde büyük beyaz bir kare. Telefonla okundu ama kullanıcı beyaz kutuyu beğenmedi. Aynı
sahte bağlantıyla çizilen seçenekler Google Authenticator'la (Windows Terminal, koyu zemin)
denendi:

| Seçenek | Modül (24 karakterlik ana bilgisayar adı) | Sonuç |
|---|---|---|
| Normal renk, M (ilk commit) | 49 | okundu; beyaz kutu beğenilmedi |
| Normal renk, M, 2 modül sessiz bölge | 49 | sonucu bildirilmedi |
| Ters, M | 49 | daha çok beğenildi, "daha küçük olsun"; okunduğu ayrıca bildirilmedi |
| Ters, L | 41 | sonucu bildirilmedi |
| Ters, L, kısa bağlantı | 37 | okundu, **seçildi** |
| Ters, L, kısa, çeyrek blok | 19 sütun × 19 satır | çizildi, taranmadı; kullanıcı yarım blokta kaldı |

37 modül bu veri için alt sınır: 32 karakterlik sır ve ad L seviyesinde sürüm 5'e (37) sığıyor,
sürüm 4'e (33) değil. Çeyrek blok (2×2 modül bir karakterde) genişliği yarıya indiriyor ama
karakter hücresi iki kat uzun olduğu için yükseklik aynı kalıyor.
İki boyutta da küçültmenin yolu tarama sırasında terminali küçültmek (Ctrl + -).

### Ölçüm

- 10 yeni test (`qr_test.go` 3, `totp_test.go` 7), 3 test yeni metne güncellendi. Çizim, kodun
  modüllerine geri okunarak sınanıyor: renk yönü, sessiz bölge, tek sayıdaki son satırın boş alt
  yarısı, seviye L. 64 karakterlik ana bilgisayar adıyla bile 80 sütuna sığıyor. `qrLink` yalnız
  varsayılana eşit parametreyi atıyor (8 hane, 60 sn, SHA256, tekrarlanan ve bozuk parametre
  korunuyor); `enable` çıktısındaki QR kısa bağlantının, yazılan bağlantı tam.
- `mutate-totp.sh`'a 13 mutant (istemci, QR çizimi, QR bağlantısı); betik bu commit'in koduyla,
  tek başına 38/38. O koşuda bir mutant önce derlenmedi (mutant `v`'yi kullanılmaz bırakıyordu;
  derleme kapısı yakaladı); düzeltilip betik baştan koşuldu. İlk commit'in yerel koşusunda bir
  geri yükleme Windows dosya kilidiyle düşmüştü ("Permission denied"), yani bir mutant öncekinin
  üstüne uygulanmış olabilirdi. O mutant (anahtar gruplanıyor) temiz dosyada tek başına yeniden
  ölçüldü: `TestEnableShowsQRAndWholeKey` kırmızı. CI Linux'ta koşuyor.
- `gofmt`, `go vet ./...`, `golangci-lint` (0 bulgu), `go test ./...` ve Linux derlemesi yeşil.
- **Telefonla tarandı:** sahte bir bağlantının ters, L, kısa bağlantılı çizimi Windows
  Terminal'de (koyu zemin) Google Authenticator'la okundu ("Kadran-K"). Okunan, `qrBlock`'un
  bu commit'teki çizim kuralıyla aynı kuralla geçici bir testte çizildi.

### Canlıda (iki sunucu v0.9.1'e, 28/29 Ekim gecesi, kullanıcı onayıyla)

- Yayından geri indirilip `SHA256SUMS`'u doğrulanan sunucu paketi açıldı. Caddy ikilisi ve
  `deploy/` v0.9.0'dakiyle birebir aynı; değişen yalnız Kadran programları (sürüm numarası).
- Önce GCP: `bootstrap -sudo`, 23:58:55–00:00:21 UTC, 86 sn, çıkış 0. Sonra Hetzner:
  `bootstrap root@…`, 00:01:55–00:02:34 UTC, 39 sn, çıkış 0. Kurulum sonrası denetimin tamamı ✓.
- **Kesinti ölçüldü, iki noktadan.** K-155'teki Hetzner yoklaması mobil ağda boğulmuştu; bu kez
  hem bu makineden hem DİĞER sunucudan, 0,5 sn arayla, `--resolve` ile doğrudan sunucuya
  yoklandı. Yoklama her iki kurulumda da başlangıçtan ~10 sn önce başladı, bitişten ~20 sn sonra
  durdu. GCP 106 + 123, Hetzner 84 + 73 örnek: hepsi `200`.
- İki sunucuda da: dört servisin çalışan ikilisi paketteki md5'le aynı (`/proc/<pid>/exe`);
  ters vekil yeniden başlamadı (aynı PID, 23 Ekim'den beri); alarm yok; iki zincir geçerli;
  `authorized_keys` özeti önce/sonra aynı; başarısız birim 0; ordering cycle 0; uyarı günlüğü
  boş; TOTP kapalı. Hetzner'de `--allow-repo` drop-in'i duruyor ve çalışan `kadran-exec`'in
  argümanında; kök ve `kadran.*` adları `308` ile www'ye gidiyor.

### Gerçek sunucuda kurulum (29 Ekim, kullanıcı onayıyla)

- Kullanıcı `totp enable`'ı kendi terminalinde, yayından indirilip `SHA256SUMS`'u doğrulanan
  v0.9.1 istemcisiyle koştu; sır ve kurtarma kodları bu oturuma girmedi. Önce salt okunur
  denetlendi: iki sunucu v0.9.1, TOTP kapalı, alarm yok.
- GCP: denetimde bir `totp.enroll` (17:45:41 UTC) ve hemen ardından başarılı `totp.confirm`
  (17:47:15). QR'ı telefon sorunsuz okudu (kullanıcının bildirimi). K-155'te aynı iş 5 enroll ve
  3 başarısız confirm sürmüştü.
- Hetzner: bir `totp.enroll` (17:50:01) ve hemen ardından başarılı `totp.confirm` (17:50:15).
- Denetimde iki sunucuda da arada başarısız onay yok. Yerelde reddedilen giriş sunucuya gitmediği
  için denetime düşmez; yani bu, kullanıcının hiç yanlış yazmadığını değil, kilit sayacına hiçbir
  şey eklenmediğini gösteriyor.
- Sonra ikisinde de: `totp status` açık, 10 kurtarma kodu; alarm yok; iki zincir geçerli.
- **Giriş (GCP):** kayıtlı oturum `logout` ile silindi, sonra `login`. Dört ayrı çalıştırma (dört
  SSH bağlantısı): 18:09:49, 18:09:59 ve 18:10:09 UTC'de `auth.login` FAILED, sunucu günlüğünde
  `code rejected: check that the code is current and your phone's clock is correct`; 18:10:19'da
  SUCCESS, oturum 8 saat. Sebep: kullanıcı telefondaki eski deneme kayıtlarının kodlarını yazdı.
  Kilit 5'te, sayaç 3'te kaldı ve başarılı giriş sıfırladı; alarm yok.

### Açık

- Ters (koyu zeminde açık) QR yalnız Google Authenticator'la ölçüldü. Ters kodu okumayan
  uygulamalar var; onlar için anahtar ve bağlantı altında. Açık zeminli terminalde QR normal
  renkli çıkmalı; ölçülmedi.
- `login`'in yerel kod denetimi (6 rakam olmayan girişin sunucuya gitmemesi) gerçek sunucuda
  denenmedi.
- ~~**Aynı adlı iki kayıt.**~~ K-157'de etikete kurulum tarihi eklendi.

## K-157 — TOTP kaydının adında kurulum günü (2026-10-29)

**Durum:** PR #23 ile main'de (`bc1875a`), v0.9.2'de yayımlandı (2026-10-29). İki sunucu da
v0.9.2'ye yükseltildi; iki noktadan yoklandı, kesinti yok. Yalnız `kadrand` değişti (`go list
-deps`: `internal/api`'ye yalnız o bağlı). main'de zorunlu kontrol olmadığı için `gh pr merge
--auto` CI'ı beklemeden birleştirdi; CI sonra PR'da (13/13) ve main'de yeşil bitti.

### Neden

K-156'nın canlı denemesinde (29 Ekim) kullanıcı `login`'de üç kez telefondaki eski deneme
kayıtlarının kodunu yazdı. Bunların adı farklıydı; asıl tuzak aynı adlı kayıt: QR etiketi
`Kadran:<sunucu adı>`, yani TOTP sıfırlanıp aynı sunucuda yeniden kurulunca telefonda aynı adlı
ikinci bir kayıt oluşuyor. Eskisi bir daha hiç geçmiyor ama yenisinden ayırt edilemiyor (GCP'de 28
Ekim kaydı). Kadran telefondaki kaydı silemez.

### Ne yapıldı

- Etiket `Kadran:<sunucu adı> <gün>`, örneğin `Kadran:instance-20260920-201551 2026-10-29`
  (`enrollmentLabel`, `internal/api/totp.go`). Gün UTC ve kurulumun başladığı an: sunucunun saat
  dilimi etiketi değiştirmesin. Ayırıcı boşluk: parantez QR'a 6 bayt daha ekliyor.
- Etiketi sunucu üretiyor; istemci ve protokol değişmedi. Telefonda zaten olan kayıtların adı
  değişmez, gün yalnız yeni kurulumlarda. Aynı gün iki kurulum yine aynı adı alır.
- Rehber (`docs/guides/totp.md`) kaydın adını ve yeniden kurulumdan sonra eski kaydın
  silinmesini söylüyor.

### QR boyutu (gerçek kodlayıcıyla ölçüldü, kısa bağlantı, seviye L)

| Sunucu adı | Önce | Günle |
|---|---|---|
| `instance-20260920-201551` (24 karakter) | 37 modül | 41 modül |
| `panely-test` (11 karakter) | 37 | 37 |
| 64 karakter | 45 | 45 |

K-156'da "37 modül alt sınır" denen ad GCP'ninkiydi; gün onu 41'e çıkarıyor (2 metin satırı, 4
sütun). En kötü durum (64 karakterlik ad, gün, kısaltılmamış bağlantı) 49 modül, sessiz bölgeyle
57 sütun; `TestQRBlockFitsTerminal` bu bağlantıyla 80 sütunu sınıyor.

### Ölçüm

- `TestEnrollmentLabelHasDate`: önce kırmızı (`etiket "/Kadran:<ad>", beklenen "/Kadran:<ad>
  2026-10-29"`), sonra yeşil. Saat `+03`'te 30 Ekim 01:30, yani UTC'de 29 Ekim: yerel gün
  yazılsaydı test kırmızı olurdu.
- `mutate-totp.sh`'a 2 mutant (gün yok; gün yerel saatten): betik tek başına 40/40. Koşudan sonra
  korunan dosyalarda fark kalmadı.
- `gofmt`, `go vet ./...`, `golangci-lint` (0 bulgu), `go test ./...` ve Linux derlemesi yeşil.

### Canlıda (iki sunucu v0.9.2'ye, 29/30 Ekim gecesi, kullanıcı onayıyla)

- Paket iki ayrı LF klonda derlendi, iki `SHA256SUMS` aynı; taslak yayından geri indirilen 10
  dosya doğrulandı. Sunucu paketinde caddy ikilisi ve `deploy/` v0.9.1'dekiyle aynı. Kod yalnız
  `kadrand`'da değişti ama sürüm numarası her ikiliye gömülü: `kadran-exec` ve `kadran-proxy`'nin
  md5'i de değişiyor, onlar da yeniden başlıyor. Ters vekil başlamıyor.
- Önce GCP: `bootstrap -sudo`, 20:37:04–20:38:19 UTC, 75 sn, çıkış 0. Sonra Hetzner:
  `bootstrap root@…`, 21:22:59–21:23:36 UTC, 37 sn, çıkış 0. Kurulum sonrası denetimin tamamı ✓.
- Kesinti iki noktadan ölçüldü (bu makine ve diğer sunucu, 0,5 sn arayla, kurulumdan ~10 sn önce
  başlayıp ~20 sn sonra durdu): GCP 96 + 114, Hetzner 70 + 72 örnek, hepsi `200`.
- İki sunucuda da: üç servisin çalışan ikilisi paketteki md5'le aynı; alarm yok; iki zincir
  geçerli; `authorized_keys` özeti önce/sonra aynı; başarısız birim 0; uyarı günlüğü boş. TOTP
  açık kaldı, 10 kurtarma kodu duruyor; yükseltmeden önce açılmış oturum sonra da geçti. Hetzner'de
  `--allow-repo` drop-in'i ve çalışan `kadran-exec`'in argümanı aynı.

### Canlıda bulunan: ters vekili `needrestart` yeniden başlatıyor (K-157'den bağımsız)

Hetzner'in yükseltme öncesi ölçümünde `kadran-caddy` ve `kadran-proxy` 29 Ekim 06:51:31 UTC'den
beri çalışıyordu; v0.9.1 kurulumu 00:02'deydi. Günlük:

- 06:51:29'da `unattended-upgrade` `libbrotli1`'i yükseltti. 06:51:30'da proxy, sonra caddy
  durdu; 06:51:31'de ikisi de başladı. Proxy `Requires=kadran-caddy.service` taşıyor, caddy'yle
  birlikte düşüyor. Sunucuda `needrestart` kurulu ve ayarı varsayılan. Günlükte adı geçmiyor ama
  durdurma apt'den 1 sn sonra; durduran büyük olasılıkla o.
- Neden caddy: `install.sh` caddy ikilisini içerik aynıyken de `install` ediyor (yeni dosya).
  Kurulum caddy'yi yeniden başlatmıyor (md5 aynı, K-112), çalışan süreç silinmiş dosyadan
  çalışmaya devam ediyor: `/proc/<pid>/exe` → `kadran-caddy (deleted)`. `needrestart` silinmiş
  ikiliden çalışan servisi eski sayıp yeniden başlatır.
- Kanıt (aynı caddy süreci, 23 Ekim'den beri): 28 Ekim 17:37'de, v0.9.0 kurulumundan önce, `exe`
  silinmemiş; 17:42'deki kurulumdan sonra ve v0.9.1 kurulumunun önce/sonrasında `(deleted)`.
  06:51'de başlayan yeni süreç silinmemiş dosyada; v0.9.2 kurulumundan hemen sonra yine
  `(deleted)`. 25 Ekim 06:01'deki `zlib1g` yükseltmesinde caddy başlamadı: 23–28 Ekim arasında
  systemd yeniden yüklenmesi ve `kadrand` yeniden başlaması yok, kurulum koşmamıştı.
- Etki: kurulumun "reverse proxy unchanged — not restarted, traffic not interrupted" sözü
  ertelenmiş oluyor: caddy sonraki paket yükseltmesinin saatinde ~1 sn duruyor (günlükten; trafik
  o an yoklanmıyordu).
- GCP'de de `needrestart` ve `unattended-upgrades` kurulu; caddy 23 Ekim'den beri aynı süreç, en
  az 28 Ekim'den beri `(deleted)`, ama yeniden başlamadı. Debian'ın ayarı farklı olabilir;
  ölçülmedi.

### Açık

- ~~K-158 adayı: `install.sh` caddy ikilisini yalnız içeriği değiştiyse yazsın.~~ K-158'de
  düzeltildi.

## K-158 — Kurulum aynı ikiliyi yeniden yazmıyor (2026-10-30)

**Durum:** PR #24 ile main'de (`45ff87e`), v0.9.3'te. Hetzner'de canlıda görüldü: K-159, "Canlıda".

### Neden

K-157'nin canlı yükseltmesinde bulundu (kanıt K-157'de, "Canlıda bulunan"): `install.sh`
ikilileri içerik aynıyken de `install` ediyordu. Yeniden başlatılmayan ters vekil (K-112) silinmiş
dosyada kalıyor, Ubuntu'nun `needrestart`'ı onu ilk paket yükseltmesinde yeniden başlatıyordu
(Hetzner, 29 Ekim 06:51 UTC); proxy de `Requires=` ile birlikte. Kurulumun "traffic not
interrupted" sözü sonraki paket yükseltmesine erteleniyordu.

### Ne yapıldı

- `ikili_kur <kaynak> <hedef>` (`install.sh`): hedef düz bir dosyaysa ve içeriği aynıysa
  (`cmp -s`) yeniden yazılmıyor; sahibi ve izni yerinde `root:root 0755`'e çekiliyor. Dosya
  değişmediği için çalışan süreç silinmiş dosyada kalmıyor. Aksi hâlde eskisi gibi
  `install -m 0755 -o root -g root`. Bağ izlenmiyor: `install` bağı düz bir dosyayla değiştiriyor
  (ölçüldü, aşağıda).
- "Binaries" adımındaki yedi dosyanın hepsi bununla kuruluyor, yalnız caddy değil: aynı sürümle
  yeniden kurulumda `kadrand`, `kadran-exec` ve `kadran-proxy` da md5 aynı olduğu için yeniden
  başlamıyor ve aynı duruma düşerdi.
- İçerik değişmişse davranış aynı: yeni dosya, servis md5 farkıyla yeniden başlıyor (K-112).
- İki sunucudaki caddy şu an zaten `(deleted)`; düzeltme bunu iyileştirmez. Caddy bir kez daha
  başlayınca (needrestart ya da sunucunun yeniden açılışı) geçer. Etkisi sonraki sürümle.

### Ölçüm

- `check-install-sh.sh`'a root bölümü (CI'da sudo ile zorunlu): aynı içerik, izin 0700 ve sahip
  65534 iken (dosyanın aynı kaldığını ikinci bir sabit bağ ve `-ef` gösteriyor; sonra
  `root:root 0755`); farklı içerik; hedef yok; hedef bağ (bağın hedefi kaynakla AYNI içerikte,
  sahibi ve izni değişmiyor); kontrol grubu: düz `install` aynı içerikte de dosyayı yeniliyor.
- Önce kırmızı: fonksiyon yokken betik "çıkarılamadı" dedi. Sonra `ikili_kur` eski davranışla
  (düz `install`) yazıldı: yalnız "aynı içerik" kırmızı; bağ senaryosu ve kontrol yeşil, yani eski
  kod da bağı izlemiyordu. Düzeltmeyle hepsi yeşil (WSL Ubuntu 24.04, root,
  `KADRAN_TEST_REQUIRE_ROOT=1`).
- `mutate-install.sh`'a 4 root mutantı (hep yaz; izin düzeltilmiyor; sahip düzeltilmiyor; bağ
  izleniyor): dördü de yakalandı, mevcut mutantların hepsi de. Koşudan sonra `install.sh`'ın md5'i
  aynı.
- Root'suz: K-158 bölümü atlandığını yazıyor ve betik yeşil; `KADRAN_TEST_REQUIRE_ROOT=1` ile
  root'suz kırmızı. `bash -n`, `check-install-order.sh`, `go test ./internal/bootstrap/...
  ./cmd/kadran/...` yeşil.

## K-159 — Sürümden kurulum: gömülü özetle doğrulanan sunucu paketi (2026-10-30)

**Durum:** PR #25 ile main'de (`6b94dc5`), v0.9.3'te yayımlandı (2026-10-30). İki sunucu v0.9.3'e
sürüm yolundan yükseltildi. Boş sunucuda kabul testi ve macOS kaldı. Tasarım: `docs/specs/2026-10-30-filo-design.md` (1. parça); plan:
`docs/plans/2026-10-30-filo-1-surumden-kurulum.md`.

### Neden

Kullanıcı kararı (30 Ekim): Kadran açık kaynak ürün olacak, öncelikler çoklu sunucu ve kurulum
kolaylığı. Sunucu kurmak bugün Go, `buf`, üç eklenti ve bir klon istiyor; ilk engel bu.

Asıl soru tedarik zinciri: paket indirip root olarak kuruyoruz. Aynı yayındaki `SHA256SUMS`
yalnız bozulmayı yakalar. Yayını değiştirebilen onu da değiştirir.

### Ne yapıldı

- **Özet istemcinin içinde.** `package-release.sh` önce sunucu paketlerini derliyor, özetlerini
  `-X` ile istemcilere gömüyor (`version.ServerSHA256Amd64/Arm64`). Paketler deterministik olduğu
  için döngü yok. İstemciye güvenen kuracağı sunucuya da güvenmiş olur; ek anahtar yok.
- **`bootstrap` sürümden kuruyor.** Kendi sürümünün paketini indirir, özet tutmazsa reddeder.
  Sunucuya bu denetimden önce yalnız `uname` ve yetki denetimi gider, dosya gitmez. Paket açılırken
  ikinci savunma: yalnız dizin ve düz dosya, yalnız izinli kökler, paketin dışına çıkan ad yok,
  boyut sınırlı.
- **Yerel kurulum aynen duruyor.** `-binaries`, `-repo`, `KADRAN_BINARY_DIR` ve `dev` derlemesi
  eskisi gibi. Sürümü damgalı ama özeti olmayan istemci indirmez, `-binaries` önerir.
- **`get-kadran.sh` ve `get-kadran.ps1`.** Yönetici hakkı istemeden istemciyi kurar. Aynı dizinde
  geçici ad + yeniden adlandırma: başarısızlıkta eski ikili sağlam.
- **`irm | iex` kullanıcının oturumunda koşuyor.** Bu yüzden `exit` yalnız dosya olarak koşunca
  (oturumu kapatırdı), bütün kod tek betik bloğunda (ayar ve işlev sızmaz, yarım inen betik
  ayrıştırılamaz). Kullanıcı `Path`'i kayıt defterinden okunup yazılıyor: `[Environment]` API'si
  `%VAR%` girdilerini genişletip `REG_SZ` yazar ve onları kalıcı bozar.

### Ölçüm

- **İki temiz LF klon:** `SHA256SUMS` aynı. Windows istemcisinin `version` çıktısındaki iki özet,
  paketlerin `sha256sum`'ıyla aynı. Gerçek pakette 36 girdi: 31 düz dosya, 5 dizin, tekrar yok,
  kökler izinli.
- **Plan yanılmıştı:** öz denetim `go version -m` okuyacaktı ama `-trimpath` varken `-ldflags`
  derleme bilgisine yazılmıyor (ölçüldü: 0 eşleşme, ikilide özetlerin her biri 1 kez). Denetim
  artık ikilinin içinde arıyor; damgalı ikili geçti, gerçek v0.9.2 ikilisi geçmedi.
- **Mutasyon:** `mutate-release.sh` 9/9 yakaladı. Aynı betik önceki testlerle 4 mutantı kaçırdı
  (ölçüldü): yalnız ilk 12 hane, özetten önce açma, `..`, mutlak ad ve ters bölü. Son ikisini izinli
  kök denetimi gizliyordu. Testler güçlendirildi. Ters bölü Windows'ta kaçış olurdu: `path.Clean` onu
  ayırıcı saymıyor, `filepath.Join` sayıyor.
- **Kurulum betikleri:** `check-get-kadran.sh` 18, `.ps1` 17 denetim, ikincisi pwsh 7.6 ve Windows
  PowerShell 5.1'de. `mutate-get-kadran.sh` 10/10, `.ps1` 12/12 yakaladı; ikisi de CI'da koşuyor.
- **Gerçek yayın:** iki betik de gerçek v0.9.2'yi kurdu, `kadran version` `v0.9.2` dedi (`sh` WSL
  Ubuntu'da son sürüm ve açık sürümle; `.ps1` iki kabukta).
- **Gerçek yayın bir tuzak gösterdi:** yayınlar Git Bash'te derlendiği için `SHA256SUMS` `*ad`
  biçiminde; iki betik de bunu okuyor ve test ediyor.
- **Ölçüm düzeneğimin iki hatası:** `if ( set -e; … )` koşul içinde `set -e`'yi etkisiz kılar ve
  betik yokken dört denetim yeşil çıktı. `File.Replace`'e `$null` boş metin olarak gidiyordu ve
  "in use" iletisi bunu örtüyordu; ileti artık yalnız G/Ç ve erişim hatasında çıkıyor.
- **Bağımsız dal incelemesi üç şey buldu**, hepsi kırmızı görülüp düzeltildi:
  - "Yerinde değiştirme" denetimi onu ölçmüyordu: sahte yayınla koştuğu için betik özet aşamasında
    düşüyordu ve yerinde yazan mutant 17 denetimden sağ çıktı. Denetim artık çalışan gerçek bir ELF'in
    yerine kuruyor; mutant `ETXTBSY` ile düşüyor. Elle koşulan mutantlarım bunu kaçırmıştı.
  - Paketin tar listesi ile bootstrap'ın okuduğu dosyalar birbirinden habersizdi. CI artık gerçek
    paketi `FetchRelease` ve `buildArchive`'den geçiriyor; `kadran-exec.service`'i silinmiş pakette
    düşüyor, gerçek pakette (iki mimari) geçiyor.
  - Öz denetim yer değiştirmiş özetleri görmüyordu (o yayında her bootstrap reddedilirdi).
    `package-release.sh` artık bu makinede çalışan istemciye sorup satırları karşılaştırıyor:
    yer değiştirilmiş klonda çıkış 1, iki temiz klonda 0 ve `SHA256SUMS` aynı.
- **Kurulumdan sonraki ilk komut:** dizin PATH'te yoksa `kadran bootstrap` "command not found" verir.
  Betik artık yapıştırılacak `export` satırını basıyor.
- **CI denetimin kendisini yakaladı:** `ubuntu-latest` artık Ubuntu 26.04 ve yerinde yazan mutant orada
  sağ çıktı (24.04'te yakalanıyordu). Denetim kopyalanan `sleep`in çalıştığını hiç sormuyordu. Muhtemel
  sebep 26.04'ün Rust coreutils'i: adı değişince hemen çıkan bir `sleep`. Bu 26.04'te ölçülmedi, yerelde
  taklitle aynı sonuç alındı. Denetim artık `bash` kopyalıyor ve sürecin kurulum boyunca yaşadığını çıkış
  kodundan (143) kanıtlıyor; yalnız ETXTBSY'ye bakan ilk düzeltmem kapanan süreçte de geçti. Düzeltmeyle
  CI 14/14 yeşil, mutant 26.04'te yakalanıyor.

### Canlıda (Hetzner, `v0.9.3-rc1`, 30 Ekim, kullanıcı onayıyla)

Etiketten önce, gerçek sunucuda: `89531f6`'dan iki LF klon (`SHA256SUMS` aynı), paket localhost'taki
yansıdan (`KADRAN_RELEASE_BASE`).

- **Bir baytı değişik paket:** çıkış 1, "nothing was installed". Dosyaların tarih ve sahipleri, `/tmp`,
  `/var/tmp`, `/root` ve servis PID'leri önce ve sonra aynı.
- **Kurulum:** `Server files: release v0.9.3-rc1 (verified)`, 34 sn, çıkış 0, denetimin tamamı ✓.
  Yoklama bu makineden 81/81 ve GCP'den 69/69, hepsi 200.
- **K-158:** "reverse proxy unchanged"; `kadran-caddy` aynı PID (`918125`, 29 Ekim'den beri), md5 aynı.
  Silinmiş dosyadan çalışması sürüyor: K-158 bunu önlüyor, iyileştirmiyor.
- **Sonrası:** çalışan ikililer paketle aynı, `NRestarts=0`, alarm yok, iki zincir geçerli, üç
  uygulama ve `--allow-repo` duruyor, `authorized_keys` özeti aynı. TOTP oturumu yeniden başlatmayı
  geçti, kurtarma kodları 10.

### Canlıda (v0.9.3, 30 Ekim, kullanıcı onayıyla)

Yayımlanmış istemciyle, `-repo` ve `-binaries` olmadan; paket GitHub'dan indi ve gömülü özetle
doğrulandı. Sonrasında iki sunucuda da çalışan ikililer paketle aynı, `NRestarts=0`, alarm yok, iki
zincir geçerli, uygulamalar duruyor, TOTP oturumu yeniden başlatmayı geçti, kurtarma kodları 10.
`kadran-caddy` iki sunucuda da aynı PID (K-158), silinmiş dosyadan çalışması sürüyor.

- **Tek satırlıklar:** `curl | sh` (WSL Ubuntu) ve `irm | iex` (PowerShell 7) gerçek yayından geçici
  dizine kurdu; özetler `SHA256SUMS` ile aynı, PATH değişmedi. 5.1 ve macOS'ta bu deneme yapılmadı.
- **Hetzner (`root`, `v0.9.3-rc1`'den):** 23 sn, çıkış 0. Yoklama bu makineden 71/71, GCP'den 58/58,
  hepsi 200.
- **GCP (`-sudo`, v0.9.2'den):** 229 sn, çıkış 0. Yükleme ev hattından koparken devam etti
  (`Connection dropped (upload, attempt 1/6)`, `Resuming the upload: 20.8 MiB/33.5 MiB`).
- **GCP yoklaması, tam olarak:** bu makineden 123 tane 200, 4 tane `000`. Dördü de servisler yeniden
  başlamadan önce (19:06:25, 19:06:35, 19:09:10, 19:09:11 UTC). Son ikisinde Hetzner'dan gelen
  yoklama 200 alıyordu ve aynı anda iki SSH bağlantım da koptu, yani kopan ev hattıydı. Hetzner'daki
  yoklama bu kopmayla 19:09:12'de bitti (222/222, 200). Bu yüzden yeniden başlatma aralığı
  (19:09:42-45) yalnız bu makineden ölçüldü: 19:09:31-19:10:07 arası 34/34, 200. Bağımsız ikinci
  nokta bu aralığı görmedi.

Ölçülmeyen: boş sunucu.

### Açık

- **İlk bağlantı:** `BatchMode=yes` yüzünden bilinmeyen sunucu anahtarı kurulumu durdurur. README
  önce `ssh` ile bağlanmayı söylüyor; Kadran'ın kendi `known_hosts`'u filonun 2. parçası.
- **Eski istemci yeni sunucuyu sessizce düşürebilir:** bootstrap her zaman istemcinin sürümünü kurar
  ve bugün sürüm denetimi yok (bu daldan önce de böyleydi; okundu, sunucuda koşulmadı). Filo
  parçalarından önce karar gerekiyor.
- İstemcinin kendisi imzasız: tek satır GitHub'a ve TLS'e güveniyor. İmza sonraki iş (tasarımda).
- Boş sunucuda kabul testi kiralama ister, kullanıcıya sorulacak.
- **Ertelenen küçükler (incelemeden):** `get-kadran.ps1` çalışan exe'nin yerine kurunca
  `kadran.exe~RF*.TMP` bırakıyor (eski ikili, ~13 MB); `-Command` altında başarısız `.ps1` çıkış 0
  veriyor; `finally`'deki `Remove-Item` Stop altında koşuyor, antivirüs kilidi başarıyı 1'e çevirebilir
  (okundu, ölçülmedi); `bootstrap` yardımı `default "bin"` diyor, varsayılan artık yayın;
  `KADRAN_RELEASE_BASE` doğrulanmıyor, `file://` ham hata veriyor; takılan indirmenin boşta zaman
  aşımı yok, `-timeout`u tüketiyor (okundu, ölçülmedi); başarılı kurulumdan sonra geçici dizinin
  silinmesini test etmiyor (gerçekte doğru ölçüldü).
- `kadran-server` paketi sunucuya yine iş istasyonundan gidiyor; ev hattından yavaş yükleme
  (K-119) değişmedi.

## K-160 — Süreci hafifletme: PR'da seçilen mutasyon, tamamı gecelik (2026-10-30)

**Durum:** PR #26 → `d0f73b7`, main'de; CI 14/14 yeşil (Linux mutasyonu bütün betiklerle 1 sa 16 dk).
Dar seçim gerçek bir PR'da, gecelik koşu da ilk gecesinde henüz görülmedi. **7 Kasım:** alt modülün
`go.mod`/`go.sum`'ı artık ortak değil, mutasyon işi beş parçada (K-164).

### Neden

Kullanıcı: "hep mutasyon CI hem release yükseltiyoz". Ölçülen: mutasyon işi her push'ta 1 sa 10 dk;
3 günde dört sürüm (v0.9.0-v0.9.3); PR #25'in son push'unda değişen tek betiğin mutasyonu saniyelerle
ölçülüyordu (`mutate-get-kadran.sh` önceki koşuda 7 sn).

### Karar

- **PR ve main push'u:** yalnız değişikliğin seçtiği betikler koşar. `scripts/mutation-select.sh`
  kapsamı her betiğin metninde andığı dosya ve paketlerden çıkarıyor; liste elle tutulmuyor. Metinde
  yol geçmeyen betik `# kapsam:` satırı taşır (`mutate-desktop.sh`). Kapsamı boş betik lint'te düşer.
- **Belirsizlikte hepsi:** fark alınamazsa, `.github/`, `proto/`, `buf.*`, herhangi bir `go.mod`/`go.sum`
  ya da seçicinin kendisi değişince.
- **Gecelik ve elle tetikleme:** tamamı. Gecelik koşu kod değişmese de koşar, çünkü `ubuntu-latest`
  değişimi bir denetimi sessizce boşa düşürebiliyor (K-159).
- **Sürüm öncesi:** etiketlenecek commit'te tam koşu yeşil olmalı. O commit'te gecelik koştuysa yeniden
  koşmaz; yoksa `gh workflow run ci.yml --ref main`.
- Kapılar (K-096, K-127, taban) yine BÜTÜN betiklere bakıyor; koşan yalnız seçilenler. `concurrency`
  grubunda olay adı var: main'e push süren gecelik koşuyu iptal etmesin.
- **Çalışma kuralları (kod değil):** sürüm kullanıcının fark edeceği bir şey birikince çıkar; sunucu
  yalnız sunucu kodu değişince yükseltilir; bir sürüm için tek onay, yayımlama ve canlı adımlar ayrı.

### Bedeli

Bir değişiklik, betiğin anmadığı bir paketteki korumayı bozarsa PR yeşil geçer ve bu ancak gecelik
görülür. Sürüm öncesi tam koşu yayına kaçmasını önler. Kabul edildi (kullanıcı onayı, 30 Ekim).

### Ölçüm

- `check-mutation-select.sh` önce kırmızı (seçici yokken), sonra yeşil. İlk koşuda iki kırmızı testin
  kendisindendi: `grep -q` erken çıkınca `pipefail` seçiciyi düşmüş sayıyordu.
- `mutate-mutation-select.sh` 10/10. Sağ kalan bir mutant, `.go` dosyasından paket çıkaran kuralın
  gereksiz olduğunu gösterdi: betikler paketi zaten `go test ./…` ile anıyor. Kural silindi.
- Seçilen betik sayısı (36 içinden): `scripts/get-kadran.sh` 1, `scripts/get-kadran.ps1` 1,
  `internal/api/totp.go` 10, `internal/bootstrap/install.sh` 7, `README.md` 0, `go.mod` 36, boş liste 36.

### Açık

- CI'da ilk koşu bu PR: `ci.yml` değiştiği için hepsi koşar. Seçimin küçük bir PR'da işlediği sonraki
  PR'da görülecek; gecelik koşu da ilk kez sonraki gece.
- Gecelik kırmızıyı yalnız GitHub'ın e-postası duyuruyor. GitHub 60 gün etkinlik olmayan depoda
  zamanlanmış koşuyu kapatır.
- "Sürüm öncesi tam koşu" kodla zorlanmıyor; sürüm yordamına yazılı kural.

## K-161 — Masaüstü görünümü: Coolify'ın aynısı, üstünde gerçek cam (2026-10-31)

**Durum:** PR #27 → `ad23157`, main'de (2 Kasım); CI 14/14 yeşil (Linux mutasyonu 1 sa 17 dk). Kullanıcı gerçek pencerede onayladı ("cam güzel olmuş"); v0.10.0'da yayımlandı (2026-11-05; etiketli `76d6f4d`'de tam CI 14/14, iki LF klonda `SHA256SUMS` aynı). Masaüstü sürüm dosyalarında yok, kaynaktan derleniyor (kullanıcı kararı, 2 Kasım); sunucu değişmediği için yükseltme yok (K-160). **6 Kasım:** üç tema ve tam pencere cam K-163 ile değişti (iki tema, cam yalnız çerçevede).

### Neden

Kullanıcı masaüstünü açtırınca "rezil" buldu: 30 Ekim'de onaylanan görsel dil koda hiç girmemişti, arayüz kodunun son commit'i 13 Ekim'di. Önce taslağı birebir uyguladım (`ddfad66`). Kullanıcı bunu geri çevirdi ve yönü netleştirdi: bütün pencere modları kalkacak, görünüm Coolify'ın tıpatıp aynısı olacak (reposundan), mor kenar çubuğu olmayacak, cam gerçek olacak yani arkada masaüstü görünecek ("attığım resimlerin arka planı mavi diye maviyi referans alma"), macOS'a göre değil Windows'a göre olacak. Seçili satır için "hap" dedi.

### Karar

- **Kaynak:** `coollabsio/coolify` `DESIGN.md` Part 1 ("Portable design language"), commit `751ecb9`: 224 px kenar çubuğu, 48 px üst çubuk, kart + kuyu, 32 px denetim, 2 px alt kenarlı düğme, 40/48 px tablo, Geist + Geist Mono. Apache-2.0: uyarlama, atıf `THIRD_PARTY_NOTICES`'ta. Coolify'ın logosu ve adı kullanılmadı.
- **Sapmalar, kullanıcının isteğiyle:** kenar çubuğunda mor ve dolgu yok, ince çizgi var. Seçili satır simge kutusu değil parlak, köşeli cam (8 px; kullanıcının referansı), bu yüzden simge kutuları kalktı. Mor her temada yalnız ana düğmede. Üst çubukta sekmeler var (30 Ekim kararı, Coolify'da yok). Kenar çubuğunda kullanıcı adı, kısayol ipucu ve daraltma yok: Windows'ta gereksiz bulundu, Mac sürümünde yeniden düşünülecek. Sürüm altta yazar.
- **Üç tema:** koyu ve açık Coolify'ın renkleri (zemin `#0a0a0a` / `#fafafa`), cam gerçek masaüstünü gösterir ve varsayılandır. Eski pencere modları, ton, vurgu rengi ve cam kaydırıcıları geri gelmedi. Cam, Windows 11'de Windows camı, macOS'ta Vibrancy ister; ikisi de yoksa seçenek sunulmaz ve koyu çizilir. `nativeTheme` temayı izler, sistem temasını değil. Tema yeni IPC kanalı açmadan mevcut kayıt çağrısıyla pencereye uygulanır.
- **Cam odak gidince de cam kalır:** Electron'un `backgroundMaterial: "acrylic"` ayarı odak gidince griye düşer. Kullanıcı griyi de siyahı da istemedi. Windows'un `SetWindowCompositionAttribute` çağrısı (`ACCENT_ENABLE_ACRYLICBLURBEHIND`) düşmüyor, gerçek pencerede ölçüldü. Saydam pencere (`transparent: true`) reddedildi: kenardan boyutlanmıyor, köşesi yuvarlak değil. Acrylic malzemeli pencereyle birleştirmek simsiyah çizdi. Normal pencere ve şeffaf arka plan hepsini koruyor.
- **`koffi` (MIT):** Electron'un ana süreci bu çağrıyı kendisi yapamadığı için eklendi; `mica-electron` sürekli çalışan zamanlayıcı ve kendi yerel modülünü istediği için seçilmedi. Yalnız Windows 11'de, yalnız ana süreçte yüklenir; pakete yalnız JS dosyaları ve bu mimarinin kütüphanesi girer. React'te yapılamaz: sayfa masaüstü piksellerini göremez.
- **Risk:** çağrı belgelenmemiş. Windows kaldırırsa köprü yüklenmez ya da çağrı reddedilir ve Electron'un Acrylic'ine dönülür; o durumda odak gidince zemin griye düşmesin diye `#0a0a0a` olur. Sürükleme takılması bildirimleri var, burada kullanıcı denemesine bırakıldı.
- **Ayar dosyası sürüm 2:** eski dosyadan yalnız dil taşınır. Eski yazı tipi seçimi atılır, yoksa görünümü bozardı. Yazı tipi seçimi Ayarlar'da duruyor. `theme` alanı sürümü yükseltmez: alan yoksa cam kabul edilir ve kayıtlı yazı tipleri korunur.
- **Pano yok:** kullanıcı Coolify'ın görünümünü beğenmişti, ekranını istememişti; bu yanlış anlaşılmayla eklenen Pano kaldırıldı. Sunucular kartının aynısı ve Denetim'in ilk beş satırıydı. Açılış ekranı Sunucular.
- **Veri** mevcut çağrılardan (`status`, `apps.list`, `alarms.list`, `audit.list`) gelir; sunucu değişmedi. Sahte veri yok: bölge sunucudan gelmediği için kartta yok; yükseltmeler sunucuda kayıt bırakmıyor.
- **Üst çubuk düz (2 Kasım):** Windows 11 başlığı gibi zeminsiz, 48 px, pencere düğmeleri köşede; logo şeridi de 48 px, aynı hizada. Filo ekranında yol yok: sayfa adı zaten sayfanın başlığında ve kenar çubuğunda seçili. Sunucu açıkken yol `Sunucular / sunucu ⌄` ve sağlık hapı. "Filo" sekmesi kalktı; sunucu sekmeleri ancak iki sunucu açıkken çıkar, tek sunucuda yol yeter.
- **Yüzen cam üst çubuk denendi, geri alındı:** içerik altından kayan, kenarı büken Liquid Glass çubuk (`backdrop-filter: url()`, renk başına ayrı kırılma) yazıldı. Kullanıcı gerçek pencerede "çok kötü" buldu: arkası koyu ve boşken cam görünmüyor, kara şerit gibi duruyordu; "Filo" yolda ve sekmede iki kez yazıyordu, tek sekme anlamsızdı. Kod commit edilmedi. `rdev/liquid-glass-react` (Haziran 2025'ten beri değişmiyor, 180 KB, kare düşmesi şikâyeti) ve React Bits `GlassSurface` ("MIT + Commons Clause", depo Apache-2.0) zaten alınmamıştı. Not: Chromium masaüstü piksellerini göremez, böyle bir çubuk yalnız uygulama içeriğini büker.
- **Seçili satır geçişi:** parlak zemin ayrı katmanda opaklık ve hafif ölçekle gelir (gradyan geçiş yapamaz). Fare seçili satırın üstündeyken hover kuralı onu eziyordu: cam kayboluyor, fare çekilince birden geliyordu; artık hover seçili satıra dokunmuyor.
- **Cam daha açık, kartlar glassmorphism (2 Kasım):** kullanıcı "paket indirelim" dedi. Masaüstünü yalnız Windows bulanıklaştırabildiği için Electron paketleri (`mica-electron`, Mayıs 2022'den beri güncellenmeyen `electron-acrylic-window`, Electron'un kendi `backgroundMaterial` ayarı) aynı çağrıyı yapıyor. CSS kütüphaneleri ise yalnız sayfanın içini bulanıklaştırıyor; paket değiştirmek görünümü değiştirmezdi. Değişen ayarlar:
  - Sayfanın tülü .34'ten .2'ye indi. Yedek Acrylic'te .34 kaldı, çünkü o daha açık çiziyor.
  - Kartlar ve sunucu kartları köşeden süzülen ışık ve parlak üst kenar aldı. Hover yalnız zemin rengini değiştiriyor; kısaltılmış `background` gradyanı silerdi.
  - Ölçülen: arkası neredeyse beyazken zemin rgb(45–63), beyaz yazı 10,9–12,5:1. Koyuluğun çoğu Windows camının kendisinden geliyor, tülün payı küçük.
- **Sürüm altta kısa:** `v0.9.3-6-g65d8db7-dirty` gibi ara derlemede kenar çubuğu yalnız etiketi yazar, tamamı ipucunda ve Ayarlar'da. Geliştirme penceresinde "dev" görünmesinin sebebi damgasız `bin/kadran.exe` idi; paketlenen sidecar her zaman damgalı (`dist.mjs` sorup doğruluyor).
- **İşlevi olmayanlar** yerinde, soluk, "Yakında" ipucuyla: Ara, Anahtarlar, Bildirimler, Hepsini yükselt, TOTP ve oturum, Yükseltme, Budama. TOTP gereken kartta gerçek yol yazar: `kadran login`.
- **Yoklama:** filo ekranında 15 sn, sunucu sekmesinde 60 sn, pencere gizliyken yok. Hata karta yazılır, bildirim olmaz.

### Ölçülen

- Tarayıcıda çizilen sayfa masaüstünü gösteremez; tasarım gerçek Acrylic pencerede ve kullanıcının duvar kâğıdı üstünde denendi.
- **En kötü zemin:** pencerenin arkası bembeyazken (ton .34) zemin rgb(100,100,101) ölçüldü. Beyaz metin 5,9:1, `--fg-dim` 4,5:1, `--fg-faint` 3,4:1. Soluk etiket 4,5'in altında, kabul edildi: yalnız ikincil metinde.
- **Temalar gerçek pencerede (Windows 11, yapı 26300):** koyu zemin rgb(10,10,10), açık zemin rgb(250,250,250). Windows camında odak gidince masaüstü renkleri kaldı, griye düşmedi; Electron Acrylic'inde aynı noktalar tek renge düşüyor (rgb(59,59,60)). Arkası bembeyazken zemin rgb(46-62), beyaz yazı en az 10,7:1. Açık pencerede koyu → cam → açık → cam → koyu → açık geçişlerinin hepsi çalıştı. En düşük karşıtlık koyuda 5,8:1, açıkta 5,8:1. macOS, Linux ve Windows 10'da denenmedi.
- Geist 83 KB; `motion` ve hareketli simgeler kalkınca arayüz JS'i 457 KB'tan 350 KB'a indi.

### İncelemenin bulduğu ve kapatılanlar (`ddfad66` üstüne)

- Okunamayan ya da yüklenen sunucu toplu listede "alarm yok" / "uygulama yok" diyordu: `coverage` artık adını söylüyor.
- Root ile çalışan bozuk kurulum kartta yeşildi.
- Açık sunucuya dönünce eski değer "Sağlıklı" kalıyordu: yeniden okunuyor.
- Sunucu ekleme hatası kutunun arkasında kalıyordu: kutunun içinde. TOTP isteyen sunucu kaydediliyor, kart giriş ister.
- Bozuk `since_unix`, `constructor` adlı eylem ve `__proto__` sağlayıcı beyaz ekran veriyordu: düzeltildi; ayrıca `ErrorBoundary` boş pencere bırakmaz.
- Adında "totp" geçen ulaşılamaz sunucu giriş istiyor sanılıyordu.
- Duman yolculuğu `el.click()` ile görünmeyen düğmeye de basabiliyordu: artık görünürlük ve üstte olma denetleniyor; dar pencerede ikinci menü tek bileşen.

İkinci inceleme (`8d431cc` üstüne) şunları buldu, kapatıldı:

- Durum ekranı root kurulumda ve kırık zincirde bile "doğrulanmış, hazır" diyordu: cümle kaldırıldı, durum başlıkta ölçülen haliyle yazıyor.
- Sunucu listesi gelince pano bir an "işlem yok" diyordu: cevap gelene dek yükleniyor der.
- Hata ekranında pencere düğmesi yoktu, çerçevesiz pencere kapatılamıyordu: düğmeler ve "yeniden dene" eklendi.
- Sığmayan sekmeye fareyle ulaşılamıyordu: tekerlek çalışır, açık sekme görünür kalır.
- Açık sunucuya dönünce eski "Sağlıklı" yeniden okuma bitene dek görünüyordu: her açılışta baştan bağlanılır, sunucu düştüyse sekme kapanır.

Bilinen eksik: sürükleme bölgesinin tıklamayı yutması testle yakalanamıyor (`el.click()` onu aşar), elle denenmeli. Yerel yönetici mesajı ("run kadran from your workstation") kartta "Sunucuya ulaşılamıyor" görünür, asıl metin ipucundadır.

### Ölçülmedi

macOS ve Linux'ta gerçek pencere; Windows 10; Windows'un "saydamlık efektleri" kapalıyken `prefers-reduced-transparency` (ayarı değiştirmek sistem ayarı, yalnız kural var); gerçek sunucuyla yeni arayüz.

## K-162 — Ortak sunucu listesi: `servers.json`, `kadran server`, `-s <ad>` (2026-11-05)

**Durum:** PR #28 → `281aa3e`, main'de (6 Kasım); CI 13/13 yeşil (Windows kurulum betiği
mutasyonu ilgisiz olduğu için atlandı); v0.11.0'da yayımlandı (7 Kasım). Sunucu değişmedi. Tasarım:
`docs/specs/2026-11-05-filo-2-sunucu-listesi-design.md`; plan:
`docs/plans/2026-11-05-filo-2-sunucu-listesi.md`. Filo tasarımının 2. parçası.

**Ertelenen küçükler:** PR #29 → `e89a99a`, main'de (6 Kasım). CI 13/13 yeşil; Windows
kurulum betiği mutasyonu atlandı, mutasyon 30 dk 22 sn. İlk koşuda Güvenlik değişmezleri
kırmızıydı. Sebep #29 değildi, Caddy'deki GO-2026-6865'ti (K-163, PR #31). Dala main
alındıktan sonra yeşile döndü. v0.11.0'da yayımlandı (7 Kasım).

### Neden

Liste iki yerde ve ikisi de yarımdı: CLI'da liste yoktu (her komuta hedef elle, yükseltmede root
ya da sudo hedefi her seferinde hatırlanıyordu), masaüstü kendi listesini Electron'un veri
dizininde tutuyordu. 4. parça ("+ Sunucu ekle") ve 5. parça ("Hepsini yükselt") tek listeye dayanıyor.

### Karar

- Tek dosya `os.UserConfigDir()/kadran/servers.json` (oturumların yanı), 0700/0600, `{"version": 1,
  "servers": [...]}`. Biçimi yalnız `internal/servers` bilir. Daha yeni sürümün dosyası okunur ama
  yazılmaz; bozuk dosya hatadır ve ezilmez. Okunan her hedef yazmadaki denetimden geçer
  (`-oProxyCommand=…` ssh'a ulaşmaz).
- Ad 1–64 karakter, denetim ya da görünmez biçim karakteri (`\p{Cf}`) yok, `-` ile başlamaz;
  benzersizlik büyük/küçük harfe bakmaz, arama tam eşleşme.
- CLI: `kadran server add|list|rm|rename` (ağa çıkmaz) ve her komutta `-s <ad>`. Çözüm `run()`'da bir
  kez: `-s ad` çıkarılır, kayıtlı hedef sona eklenir. `bootstrap`, `key`, `totp reset` yönetici
  hedefini ve `-sudo`'yu alır. Konumsal argüman ad olarak aranmaz (`~/.ssh/config` takma adıyla
  karışmasın).
- Masaüstü dosyayı yan süreçle (`servers.*`) okur ve yazar; her değişiklik tek kayıt gönderir,
  pencere odağa gelince yeniden okunur. Eski `profiles.json` bir kez içe aktarılır, silinmez.
- Kapsam dışı: anahtar dosyası yolu (4. parça üretiyor), Kadran'ın kendi `known_hosts`'u, sunucuya
  yeni çağrı. Protokol 3.

### Ölçüm

- Testin bulduğu hata: `deploy -s gcp` gibi uygulama adı unutulmuş bir komutta kayıtlı hedef adın
  yerine kayıyor, hedef boş kalıyor ve bağlantı **yerel sokete** gidiyordu (deploy, rollback, logs,
  prune, app show, app delete; altısı da ölçüldü). Çözüm: `-s` verildiyse `connect` yalnız kayıtlı
  hedefi kabul ediyor, değilse hiçbir şey gönderilmeden duruyor. `-s` ile birlikte hedef yazılmasını
  ise her komutun kendi argüman sayısı denetimi reddediyor; 18 komutun hepsi tek tek sınanıyor.
- Windows'ta eşzamanlı yazma: 8 yazıcıyla okuma `ERROR_SHARING_VIOLATION`, rename erişim hatası
  verdi. Okuma ve rename Windows'ta 10 kez, 20 ms × deneme aralıkla (toplam ~1,1 sn) yeniden
  deneniyor; ilk bütçe (~0,55 sn) yüklü makinede 8 yazıcıyla bir kez tükendi. Testler: iki yazıcıda
  (CLI + masaüstü) hiç hata yok; sekiz yazıcıda yalnız "dosya kullanımda" hatası olabilir, dosya hiç
  bozulmaz; 30/30. POSIX'te yeniden deneme yok.
- Bağımsız inceleme (Opus) iki "önemli" bulgu verdi, ikisi de kapatıldı:
  - Göç sessizce sunucu düşürüyordu: boşluklu hedef (`ParseTarget` kırpıyor, eski masaüstü
    bağlanıyordu), eski `panely-client@` kullanıcısı, "-   -y" gibi bir ad; 100'ü aşan eski
    liste göçü hiç bitirmiyordu. Şimdi hedef kırpılır, ad sabit noktaya dek temizlenir, alınamayan
    her profil sebebiyle döner ve arayüz adlarıyla söyler; 100'ü aşan liste kırpılır, fazlası söylenir.
  - Kök yolunda (`bootstrap`, `key`, `totp reset`) ikinci kilit yoktu: `-s` ile başka bir hedef
    yalnız argüman sayısı denetimine takılıyordu, test de yoktu. Şimdi bu üç yol da `connect` gibi
    kayıtlı yönetici hedefinden başkasını reddediyor. Kilit yokken test kırmızıydı: bootstrap
    başka bir makineye ssh denedi.
- `mutate-servers.sh` 17/17 yakalandı (ad önek ya da harf duyarsız eşleşmesi, `-s` + hedef, kayan
  hedef, dört kilit, yönetici yerine istemci hedefi, düşen `-sudo`, göçte sessiz kayıp ve boşluklu
  hedef, okunan kaydın denetimi, yeni sürüm dosyası); dosya izni mutantı Windows'ta atlanıyor,
  Linux'ta (CI) ölçülüyor.
- `mutate-desktop.sh` 82/82 (göçün üç mutantı dahil: liste olmayan eski dosya, yan süreç hatası,
  100'ü aşan liste).
- Uçtan uca (sahte yan süreç): eski 11 profil açılışta ortak listeye taşındı; dosyaya "CLI gibi"
  eklenen sunucu pencere odağa gelince kart oldu, silinince kayboldu.

### İncelemenin ertelenen küçükleri (6 Kasım, düzeltme PR'ı)

PR #28'de ertelenen sekiz küçük bulgu kapatıldı:

- **Yan süreç kilidi:** `servers.*` çağrıları sıraya kondu. İstekler eşzamanlı işleniyor; kilit
  yokken 20 eşzamanlı eklemenin bir kısmı kayboldu, 10 koşunun 10'unda. Kilitle 10/10 yeşil.
  Başka bir sürece (CLI) karşı kilit yok, orada son yazan kazanır.
- **`domain check -s ad`:** alan adı unutulursa kayıtlı hedef alan adının yerine geçiyor, komut
  `connect`'ten geçmediği için o sunucu HTTP'den yoklanıyordu. Artık ikinci kilit burada da var:
  hiçbir DNS, TCP ya da HTTP denemesi yapılmıyor. Hedefi `connect` dışında kullanan öbür komutlar
  (`logout`) ağa çıkmıyor.
- **Görünmez karakter:** adda `\p{Cf}` (sıfır genişlikli boşluk, sağdan sola işaretleri, yumuşak
  tire) reddediliyor; ekranda aynı görünen iki ayrı kayıt olmasın. Sağlayıcıda da öyle. Göçte bu
  karakterler atılıyor, profil düşmüyor. Bedel: emoji birleştiricisi (ZWJ) de Cf; birleşik emoji
  adda kullanılamaz.
- **Geçersiz kayıt hatası** "fix or remove the file" diyor (liste bu hâldeyken `server rm` de
  okuyamıyor).
- **Kopyalanan ipuçları:** ad üç kabukta (bash, PowerShell, cmd) çift tırnak içinde düz okunan
  karakterler taşıyorsa tırnaklanıyor (`"a (2)"`). Tırnak içinde de yorumlanan bir karakter
  (`$`, `` ` ``, `"`, `\`, `!`, `%`) varsa ad çalıştırılacak bir komuta hiç yazılmıyor (oturum
  ipucu o zaman kayıtlı hedefi söylüyor). Yöneticisiz kayıt ipucu `&&` yerine iki satır
  (PowerShell 5.1'de `&&` yok) ve sağlayıcıyı koruyor.
- **`-s` notu** yalnız argüman sayısı hatasında (`argCountError`); bilinmeyen alt komut ya da
  geçersiz bayrakta çıkmıyor.
- **Masaüstü:** CLI'da silinmiş sunucu masaüstünde kaldırılınca kart odak beklemeden gidiyor
  (`not_found` listeyi yeniden okutuyor). Düzenlenen kayıt silinmişse liste tazeleniyor, hata yine
  pencerede söyleniyor.
- **Küçükler:** komut yardımı (`-h`) `-s`'yi söylüyor; kurulum sonrası "To verify" `-s` ile
  kurulduysa `kadran status -s <ad>` diyor; dosya en çok sınırın bir bayt fazlası okunuyor;
  sağlayıcı `servers.Add`'de kırpılıyor (CLI ve masaüstü aynı yoldan).
- Ölçüm: `mutate-servers.sh` 27/27 (yeni on mutant: görünmez karakter, sağlayıcı kırpma,
  `domain check` kilidi, tırnaklama ikisi, oturum ipucu, `-s` notunun iki yönü, `-h` satırı, yan
  süreç kilidi); izin mutantı yine Windows'ta atlanıyor. İki yeni masaüstü mutantı (kaldırmada ve
  düzenlemede `not_found`) elle uygulandı, ikisi de yakalandı; betiğin tamamı CI'da koşar.

### Ölçülmedi

Gerçek sunucuyla (sunucu tarafı değişmedi); macOS ve Linux'ta masaüstü; Linux'ta izin testi yerelde
(CI'da koşar); iki gerçek süreç (CLI + masaüstü) aynı anda yazarken.

## K-163 — Cam yalnız çerçevede: iki tema, içerik opak panelde (2026-11-06)

**Durum:** PR #30 → `dd97795`, main'de (6 Kasım). Kullanıcı gerçek pencerede onayladı. CI 13/13 yeşil, Windows kurulum betiğinin mutasyonu atlandı; masaüstü mutasyonu 10 dk 35 sn sürdü.

İlk CI koşusunda iki kırmızı vardı:
- **Masaüstü (windows):** Windows CI'da pencere 1280 px açılmıyor, dar düzene düşüyor. Duman testi logoyu içerik paneline göre ölçtüğü için 50 px fark buldu: ikinci menü 42 px, boşluk 8 px. Test artık en üstteki panele göre ölçüyor, 760 px'te de ölçüyor (`719501b`).
- **Güvenlik değişmezleri:** bu PR'dan değildi. Caddy'nin dolaylı bağımlılığı `klauspost/compress` v1.20.1'de GO-2026-6865 açığı vardı; o gün main de kırmızıydı. PR #31 ile v1.20.2'ye çıkıldı (`8db8716`).

v0.11.0'da yayımlandı (7 Kasım; etiket `06fb86c`, tam CI 14/14 yeşil, iki temiz kopyada `SHA256SUMS` aynı); masaüstü yine sürüm dosyalarında yok, kaynaktan derleniyor. K-163 sunucuya dokunmuyor. #31 ise `kadran-caddy` ikilisini değiştiriyor; sunuculara v0.11.0'a yükseltilince gider (canlı adım, ayrı onay).

**Canlı (7 Kasım, saatler TR):** iki sunucu da v0.11.0'da. İkisi de boş bir dizinden yayın istemcisiyle kuruldu: paket GitHub'dan indi, gömülü özetle doğrulandı, kurulum sonu denetimlerinin hepsi geçti. Kesinti iki ayrı noktadan 0,5 sn arayla yoklanarak ölçüldü.
- **Hetzner** (12:55, `bootstrap root@`, 47 sn): Caddy 12:56:17'de yeniden başladı, kadrand rotaları 12:56:19'da geri yazdı. Kesinti ~2 sn: GCP'den atılan 4 istek, bu bilgisayardan 1 istek yanıtsız kaldı. Konteynerler yeniden başlamadı; `authorized_keys` özetleri ve `allow-repo` drop-in'i aynı kaldı.
- **GCP** (13:18, `bootstrap -sudo`, 42 sn): Caddy 13:18:44'te yeniden başladı, rotalar 13:18:45,7'de geri geldi. Kesinti ~2 sn: Hetzner'den atılan 2 istek yanıtsız kaldı. Caddy 23 Ekim'den beri diskten silinmiş eski ikiliyle (`(deleted)`) çalışıyordu; artık yenisiyle çalışıyor.

**Bulgu:** 5 Kasım 09:27'de Hetzner'de unattended-upgrades bind9 paketlerini güncelledi. Hemen ardından Caddy ve aracı yeniden başladı; kadrand rotaları 6 sn sonra geri yazdı (`reverse proxy had lost its routes — reloaded`). Sebep çıkarım, tetikleyiciyi kaydeden satır yok: v0.9.2 kurulumunun bıraktığı silinmiş Caddy ikilisi. K-158 bu tek seferlik artığı öngörmüştü; v0.9.3 aynı içeriği artık yeniden yazmıyor. 7 Kasım'daki apt koşusunda tekrarlamadı.

**Yeniden başlatma (7 Kasım 15:08, ayrı onayla):** GCP'de 4 Kasım'dan beri `/var/run/reboot-required` vardı. Sunucu yeni çekirdekle (6.12.115) açıldı, işaret kalktı. Konteynerler 15:09:49'da, rotalar 15:09:50'de geri geldi; başarısız birim yok. Kesinti ~75 sn: bu bilgisayardan atılan 48 istekten 21'i yanıtsız kaldı. 23 Ekim'deki açılışla aynı süre. Aynı gün iki sunucudaki `kadran.db.pre-0011_totp` kopyaları da silindi.

### Neden

K-161'in cam teması bütün pencereyi camlaştırıyordu. Kullanıcıya "arabadaki cam film gibi, dark glass" göründü. Wails denemesinde (6 Kasım, depo dışında, aynı React arayüzü) beş cam çeşidi canlı denendi. Kullanıcı önce bulanıksız saydamı beğendi, sonra 2 numarayı seçti: düz bulanıklık, ton yok. Ardından bir macOS posta uygulamasının görselini attı: buzlu kenar çubuğu, camın içinde yüzen opak beyaz paneller. Kararı: "sadece sidebar cam olacak", "her temada".

Kararmanın tek sebebi ton değildi: hiç bulanıklık olmayan 1 numarada da arka plan kararıyordu. Kaynak, cam temasının koyu yarı saydam yüzeyleriydi.

**Wails'te seçilen düz bulanıklık Electron'da çalışmadı.** İlk uygulama Wails'te seçilen değerleri (durum 3, ton 0) aldı. Kullanıcı gerçek pencerede "bu ne" dedi: kenar çubuğu açıkta düz gri, koyuda düz siyahtı. Görüntüsünden ölçülen renk açıkta 150, koyuda 17'ydi; ikisi de "örtü + siyah zemin" hesabına tutuyor (zemin yaklaşık rgb(9–10)). K-161'in testi bunu söylüyordu: "ton sıfır saydamlıkta pencere simsiyah çizilir". Wails sonucuna güvenip o uyarı kaldırılmıştı.

Electron'da bir deneme penceresi açıldı ve çeşitleri kullanıcı canlı baktı. Ekrandan yakalayarak ölçüm iki kez bozuldu: kullanıcı makinedeydi ve en üstteki başka bir pencere bölgeyi kapattı. Sonuçlar:

- Masaüstünü gösteren tek yol, normal pencerede Akrilik (4) ve sıfırdan büyük ton.
- Düz bulanıklık (3), ton 0 ya da 0x01, düz gri kaldı.
- Akrilik ve 0x01 beyaz ton neredeyse düz beyaz çıktı.
- Çerçeveyi içeriğe uzatmak (`DwmExtendFrameIntoClientArea`, Wails'in yaptığı) düz bulanıklığı açmadı. Üstelik Akriliği de bozdu.
- Kullanıcı Akrilik çeşitlerinden açıkta A3'ü, koyuda K1'i seçti.

### Karar

- **İki tema:** açık (varsayılan) ve koyu; ayrı "Cam" teması kalktı. Kayıtlı `"glass"` bilinmeyen değer gibi açığa döner, dil ve yazı tipi korunur. Dosya sürümü değişmedi (2).
- **Cam her temada çerçevede:** kenar çubuğu, üst çubuk ve paneller arası (8 px). İçerik opak panelde: `.stage`, sunucu açıkken ikinci menü de ayrı panel. Panel 10 px köşe, 1 px kenar, hafif gölge. Kenar çubuğunun çizgisi kalktı. Boşluk panelin dışında; üst çubuk tam genişlik, kapat düğmesi köşede kalır.
  - Açık: Windows camının tonu `0xa0f7f4f4` (buzlu beyaz), CSS örtüsü yok, panel `#ffffff`.
  - Koyu: ton `0x30181816`, örtü `rgb(22 22 24 / 20%)`, panel `#141414`.
- **Windows camı:** Akrilik (`ACCENT_ENABLE_ACRYLICBLURBEHIND`, 4), bayrak 2, ton temaya göre; tonun saydamlığı sıfır olamaz. Odak gidince düşmez (K-161'in ölçtüğü aynı çağrı).
- **Pencere:** malzeme sistemin, temadan bağımsız: Windows 11'de iki temada da pencere saydam açılır. Tema değişince malzeme yeniden kurulmaz. Değişebilen iki şey var:
  - Windows camının tonu (çağrı yeni tonla tekrarlanır);
  - malzemesiz sistemde opak zeminin rengi.

  Yazı tipi ya da dil kaydında hiçbir şey yeniden kurulmaz; bu karar saf `lookChange` işlevinde.
- **Cam yoksa çerçeve opak** (koyu `#0a0a0a`, açık `#ededf0`). Üç durum:
  - malzemesi olmayan sistem (Linux, Windows 10);
  - "saydamlık efektleri" kapalı;
  - Windows camı yüklenemezse devreye giren yedek Electron Acrylic'i, odak gidince (griye düşüyor).
- **Çökme ekranı** da opak panelde; yazı camın üstünde kalmaz.
- **Gerçek pencerede ince ayar (kullanıcı, 6 Kasım):**
  - Üst şerit 48 px'ten 32 px'e indi (Windows 11 başlığı kadar).
  - KADRAN şeritten çıktı, panelin üst kenarının 16 px altından başlıyor.
  - Kenar çubuğu 224 px'ten 200 px'e indi (Coolify'ın 224'ü kısa menü yazılarına genişti).
- **Tema geçişi:** cam ile arayüz aynı anda, ekran tek seferde döner.
  - Ayar 250 ms beklenip kaydediliyordu: o arada açık arayüzün arkasında koyu cam kalıyordu (ya da tersi). Tema artık beklemeden kaydedilir; yazı tipi ve dil yine kısa bekler.
  - Menü satırı ve düğmeler renk değişimini 120 ms'de yapıyor, paneller anında; ekran parça parça dönüyordu. Geçiş anında bütün animasyonlar bir kareliğine kapatılır (`theme-switching`, `lib/theme-switch.ts`).
- **Tema geçişi, ikinci tur (kullanıcı: "panel milisaniye ile geç"):** cam paneli geçiyordu.
  - Sebep: renkler ancak arayüzün tamamı (191 yazı tipli liste dahil) yeniden çizilince değişiyordu.
  - Sıra artık şöyle: renkler tıklandığı an sayfaya verilir (`switchTheme` doğrudan `update` içinde), kayıt hemen gider, arayüzün yeniden çizimi `startTransition` ile en sona kalır.
  - Ana süreç de camı dosyayı diske yazmadan önce değiştirir.
- **Hareket (kullanıcı: "seçtikten sonra seçili animasyonu kötü"):**
  - K-161'deki büyüyerek solma (0,96 → 1, 180 ms) kalktı; geçişte eski ve yeni seçim bir an birlikte görünüyordu.
  - Önce hareketsiz seçim denendi; kullanıcı onu ve beş hareketsiz stili de beğenmedi. Kenar denemesi penceresinde 7'yi seçti:
    - Seçili satırın camı tek bir gösterge, yeni satıra kayar (220 ms).
    - Üstüne gelme vurgusu fareyi satırdan satıra kayarak izler (160 ms).
    - İkisi de satırların arkasında, menünün kabında (`NavSlider`; ana kenar çubuğu ve sunucu sayfasının ikinci menüsü).
    - İlk yerleşimde, pencere boyutu değişince ve "hareketi azalt" açıkken kayma yok.
  - Düğmeler yer değiştirmez: üstüne gelince 1 px kalkma ve basınca 2 px inme kalktı, yerine yalnız renk ve parlaklık değişir.
  - Duman yolculuğunun ölçtükleri:
    - cam, seçili satırın tam üstünde: kenar çubuğunda, satır değişince ve ikinci menüde;
    - dar pencerede taşma yok. Gösterge bir sonraki karede yeniden ölçüldüğü için test pencere küçülünce iki kare bekliyor; beklemeden ölçünce eski 188 px boyu görüyordu.
- **macOS referansı:** K-161'de "macOS'a göre değil" denmişti; bu kez görseli kullanıcı kendisi seçti. Birebir değil: macOS renkleri canlandırıyor, burada Akrilik var.
- **Wails için ölçüt:** kabuklar arasında görünüm farkı var. Wails düz bulanıklığı (seçilen ilk görünüm) gösterebiliyor, Electron yalnız Akriliği. Görünümün geri kalanı arayüzün CSS'inde, Wails'e geçilirse aynen taşınır.

### Ölçülen

- Wails denemesinde iki tema, CSS üzerine yazmayla; kullanıcı "güzel olmuş" dedi (düz bulanıklık).
- Electron deneme penceresinde kullanıcının gözüyle: düz bulanıklık gri, Akrilik masaüstünü gösteriyor; seçilen A3/K1.
- Duman yolculuğu (malzeme kapalı):
  - kayıtlı eski cam teması açığa döndü (varsayılan);
  - açıkta çerçeve rgb(237,237,240), panel rgb(255,255,255);
  - koyuda çerçeve rgb(10,10,10), panel rgb(20,20,20);
  - sunucu ekranında iki panel; dar pencerede (760×520) panel düzeni bozulmadı.
- Masaüstü mutasyonu 106/106 yakalandı (ilk commit'te 95/95). Sonradan eklenenler: kaydın beklemesi, geçişte animasyonların kapanmaması ya da geri açılmaması, düğmenin yine inmesi, KADRAN hizası, camın ilk açılışta kayması, satırın kendi zeminini alması, göstergenin kenarlık ve kaydırma hesabı. İlk commit'tekiler:
  - tema başına ton, sıfır saydamlık, düz bulanıklığa dönüş;
  - tema değişince tonun yeniden verilmesi; yazı tipi kaydında hiçbir şeyin yeniden kurulmaması;
  - opak çerçeve ve opak panel; kapat düğmesinin köşede kalması;
  - varsayılan açık tema; eski cam kaydının açığa dönmesi.

### Ölçülmedi

Açık ve koyu Akriliğin parlak ve koyu masaüstünde yazı karşıtlığı: kullanıcı kendi masaüstünde gözle seçti, sayı yok. Ayrıca:

- macOS, Linux ve Windows 10;
- saydamlık efektleri kapalıyken;
- Windows camı yüklenip çağrı sonradan reddedilirse: Electron Acrylic'ine dönülür ama `data-material` "accent" kalır, odak gidince çerçeve opaklaşmaz. Bu durum K-161'den beri var.

## K-164 — Mutasyon işi beş parçada; Caddy alt modülü bütün betikleri koşturmuyor (2026-11-07)

**Durum:** PR #32 → `b9e6e00`, main'de (7 Kasım). İlk CI koşusunda bir parça runner kapanmasıyla düştü
(aşağıda, "CI'da ilk koşu"); düzeltildi, ikinci koşu 18/18 yeşil. Tam koşu 15 dk 53 sn (önce 1 sa 12–17 dk).
Süre tablosu ikinci koşunun ölçümüyle yenilendi; 12 Kasım'da üçüncü ölçümle yeniden (aşağıda).

### Neden

Kullanıcı: bekleme çok uzun. Tam mutasyon koşusu (gecelik, sürüm öncesi, seçici "hepsi" deyince) tek işte
1 sa 12–17 dk sürüyordu. PR #31 yalnız `build/caddy`'nin `go.mod`/`go.sum`'ını değiştirdi (GO-2026-6865,
dolaylı bağımlılık) ve yine bütün betikleri koşturdu (1 sa 12 dk).

PR #31'in koşusunun (run 42258002478) günlüğü bir kez okundu. Betik başına süre (sn, ubuntu-latest): toplam
4257 (71 dk). En uzunlar: `mutate-proxywatch.sh` 1258, `mutate-bootstrapssh.sh` 600, `mutate-desktop.sh`
454, `mutate-domaincheck.sh` 398, `mutate-totp.sh` 252, `mutate-watchdog.sh` 231. Kalan 30 betik 5–93 sn.

**Proxywatch'un 21 dakikasının 20'si bekleme.** İki mutantı ("her zaman birebir sayılıyor", "hiç
yüklemiyor") testi sonsuz döngüye sokuyor; `go test` 10 dk'lık varsayılan zaman aşımında düşüyordu
(17:40:17→17:50:20, 17:50:33→18:00:34). Betik düzeyinde parçalama tek başına 22 dk'nın altına inemezdi.

### Karar

- **`mutate-proxywatch.sh`'a `-timeout 120s`**, taban ve mutant koşusunda aynı. `mutate-authz.sh` (120 sn),
  `mutate-bootstrapssh.sh` ve `mutate-domaincheck.sh` (90 sn) zaten böyleydi; proxywatch eksik kalan tekti.
  Anlam değişmiyor: zaman aşımı testi düşürür, mutant yine "yakalandı" sayılır, yalnız 8 dk erken. Taban da
  aynı sınırla koşuyor: taban 120 sn'yi geçerse TABAN KIRMIZI olur, her mutantı sahte "yakalandı" göstermez.
- **En çok beş parça.** `changes` işi seçimi `scripts/mutation-shard.sh` ile böler: en uzun süren önce, o an
  en hafif parçaya (LPT); eşitlikte ad sırası, aynı seçim aynı parçaları verir. Süre tablosu yukarıdaki
  ölçüm (proxywatch 300, tahmin). Tabloda olmayan betik 60 sn sayılır ve yine bir parçaya girer: tablonun
  eskimesi yalnız dengeyi bozar. Betik sayısı beşten azsa o kadar parça; tek betiklik PR'da tek iş.
  - Neden beş: ölçülen sürelerle LPT, proxywatch 300 iken: 3 parça 18,7 dk, 4 parça 14 dk, 5 parça 11,2 dk,
    6 parça 10 dk (bootstrapssh tek başına). Kurulum ~1 dk. Beş parça, aynı anda koşan diğer işlerle
    20 işin altında kalıyor; 20, GitHub Free'nin eşzamanlı iş sınırı varsayımı, ölçülmedi.
  - Proxywatch düzelmeseydi parça sayısı fark etmezdi: 4, 5 ve 6 parçada en ağır parça 21 dk.
- **Birleşim CI'da parçalayıcıdan bağımsız denetleniyor** (`changes` işi, `sort -u` ve karşılaştırma):
  parçaların birleşimi seçimin kendisi olmalı. Liste tekrarsız olduğu için eşitlik her betiğin TAM BİR
  parçada olduğunu da söyler. Ayrıca boş satır yok, en çok beş parça. Matris önce değişkene alınıyor:
  `echo "…$(jq …)"` içinde düşen jq adımı düşürmüyordu.
- **Her parça eski koruyucuların hepsini taşıyor:** glob sayısı (`-lt 28`), üç kapı (K-096, K-127, taban),
  `KADRAN_TEST_REAL_SUDO`, `KADRAN_TEST_REQUIRE_KASA_TOOLS`, python, node, `npm ci`, sqlite3, age, sonda
  `git diff --exit-code`. Kurulum hiçbir parçada koşullu değil. Betik listesi boş parça düşer.
  `fail-fast: false`: kırmızı bir parça ötekileri iptal edip sonuçlarını gizlemiyor.
- **Yalnız kök `go.mod`/`go.sum` ortak.** Kök modülün testleri `build/caddy`'yi derlemiyor: `go.work` yok,
  kök `go.mod`'da yerel `replace` yok. Hiçbir mutasyon betiği `build/caddy` kodunu mutasyona uğratmıyor ya
  da testlerini koşmuyor (`mutate-redirects.sh` yalnız yorumda anıyor; `mutate-units.sh` yalnız
  `kadran-caddy.service` birimini). Alt modül değişince betikler kapsamlarından seçilir: PR #31'in farkı
  artık yalnız `mutate-redirects.sh`'ı seçiyor. Caddy değişikliğini koruyanlar yerinde: her PR'da
  `build/caddy`'de `go test -race` ve `govulncheck`, iki mimaride derleme, gecelik tam koşu.
  - Varsayım kodla korunuyor: `go.work` ya da kök `go.mod`'da yerel `replace` belirirse
    `check-mutation-select.sh` düşer; o zaman alt modülün `go.mod`'u yeniden ORTAK'a girmeli.
- Parçalayıcı ORTAK'a girmedi: değişince yalnız `mutate-mutation-shard.sh` seçilir. Bozuk parçalayıcıyı her
  koşuda birleşim denetimi, lint'te `check-mutation-shard.sh` (bütün betikler, beş parça) yakalar.

### Bedeli

Kurulum (Go, buf, npm, apt) beş kez yapılıyor: koşucu dakikası artıyor, duvar saati düşüyor. Depo açık
kaynak, dakika ücretsiz. Süre tablosu elle güncelleniyor; eskirse denge bozulur, doğruluk bozulmaz.

### Ölçüm (yerelde, Windows)

- `check-mutation-shard.sh` önce kırmızı (parçalayıcı yokken), sonra yeşil. Bütün betiklerle en ağır parça
  673 sn (sınır 896 sn, LPT'nin 4/3 sınırı).
- `mutate-mutation-shard.sh` 9/9. İlk koşuda "parça sayısı betik sayısına inmiyor" sağ kaldı: denetim
  satırları `$(…)` ile sayıyordu, `$(…)` sondaki boş satırları siliyor, sondaki boş parçalar görünmüyordu.
  Satırlar artık borudan sayılıyor.
- `check-mutation-select.sh` önce kırmızı (PR #31'in farkı hepsini seçiyordu), sonra yeşil.
- `mutate-mutation-select.sh` 11/11. "Alt modülün go.mod'u ortak sayılmıyor" mutantı artık doğru davranış;
  yerine "kök go.mod ortak sayılmıyor" ve "alt modülün go.mod'u yine ortak" geldi. İlk koşuda TABAN KIRMIZI:
  yeni mutant için yazdığım yorum `build/caddy` yolunu anıyordu, seçici yorumdaki yolu da kapsam sayıyor ve
  `mutate-mutation-select.sh`'ı da seçti. Yorum yolsuz yazıldı.
- `actionlint` 1.7.7 temiz. `shard` adımı yerelde üç seçimle (hepsi, boş, tek betik) doğru matris verdi.
  Bozuk parçalayıcı taklitleri (son parça düşer, bir betik iki parçada, ortada boş parça, her satır iki kez)
  dördü de birleşim denetiminde düştü. Birleşimi bozmadan bir parçayı ikiye bölen taklidi yalnız "5
  parçadan fazla" denetimi yakaladı; kontrol grubu (6 parçaya izin, ilk parça tek betik) yeşil kaldı.
  Parçadaki boş liste koruması `""` ve `" "` ile düştü, tek betikle geçti.
- `go.work` ya da kök `go.mod`'a `replace example.com/x => ./build/caddy` eklenince
  `check-mutation-select.sh` ikisinde de düştü; dosyalar geri alındı.

### CI'da ilk koşu (run 42359170910, 7 Kasım)

- Mutasyon dışı 13 iş yeşil; matris beş parça açtı, adlar `Mutasyon 1/5` … `5/5`. Parça 4/5 yeşil, 10 dk 52 sn.
- **Parça 3/5 runner kapanmasıyla düştü** (çıkış 143, "The runner has received a shutdown signal").
  Ölüm anı `mutate-mutation-shard.sh`'ın "geçersiz parça sayısı kabul ediliyor" mutantıydı:
  - Doğrulama kaldırılınca `-v n=x` awk'ta dize olarak kıyaslanıyor, `p <= n` hiç yanlış olmuyor.
  - Döngü her turda `yuk[p]` öğesi yaratıp belleği bitiriyor.
  - Yerelde yeniden üretildi: gawk da busybox awk da dönmüyor, `timeout 3` ile 124. İlk yerel 9/9'da bu
    mutant da "yakalandı" görünmüştü; sebebi ölçülmedi (tahmin: bellek tükenip awk düştü).
- Düzeltme iki katlı:
  - Parçalayıcı awk'ta `n = int(n)`: doğrulama atlanırsa döngü hiç dönmüyor.
  - Denetim her parçalayıcı çağrısını `timeout 10` ile koşuyor. "Geçersiz parça sayısı" testinde zaman
    aşımı (124) ret değil kırmızı sayılıyor: takılan parçalayıcı yeşil geçmesin.
  - Yerelde: eski mutant "takıldı" ile kırmızı, yeni mutant "kabul edildi" ile kırmızı;
    `mutate-mutation-shard.sh` yine 9/9, 3 dk 35 sn.
- Ders (`go test -timeout` ile aynı): mutant sonsuz döngüye girebilir. Ölçen çağrının süresi sınırlı olmalı,
  yoksa mutant işi değil runner'ı öldürür.

### CI'da ikinci koşu (run 42360594478, 7 Kasım)

- 18/18 yeşil. Koşu 09:38:34 → 09:54:27, **15 dk 53 sn**.
- Parça süreleri (iş, kurulum dahil): 1/5 11:46, 2/5 15:42, 3/5 12:11, 4/5 12:02, 5/5 14:03.
- Proxywatch 331 sn (önce 1258). "Her zaman birebir" ve "hiç yüklemiyor" mutantları zaman aşımıyla
  yaklaşık 2 dk'da yakalandı; taban sınırın altında kaldı.
- `mutate-mutation-shard.sh` 7 sn, takılmadı.
- **Tablo yanıldı:** ilk tablo (tek iş) masaüstünü 454 sanıyordu, beş parçada 618 çıktı. `mutate-servers.sh`
  73 → 130, `mutate-totp.sh` 252 → 322 sn. Masaüstü parçası betiklerde 907 sn ile en uzunuydu. Eski
  tabloyla bölünüp gerçek sürelerle hesaplanınca da 907 çıkıyor: ölçümle tutarlı.
- Tablo bu koşunun ölçümüyle yenilendi (37 betik, `mutate-mutation-shard.sh` dahil). Toplam 3781 sn.
  LPT en ağır parça: 4 parça 947 sn, 5 parça 757 sn (~12,6 dk), 6 parça 632 sn. Beş korundu.

### CI'da üçüncü ölçüm (run 43205047420, 12 Kasım)

v0.12.0 öncesi tam koşu (elle tetiklendi, bütün betikler). Süreler günlükten: betiğin `▶` satırından
bir sonrakine, son betikte adımın son satırına.

- 18/18 yeşil. Koşu 10:58:31 → 11:12:47, **14 dk 16 sn** (7 Kasım'da 15 dk 53 sn).
- Parça süreleri (iş, kurulum dahil): 1/5 11:18, 2/5 14:02, 3/5 11:13, 4/5 12:55, 5/5 12:49. Betiklerde
  641 / 805 / 643 / 743 / 739 sn. Eski tablonun bölüşü bu sürelerle hesaplanınca aynı beş sayı çıkıyor:
  ölçümle tutarlı.
- En uzun parça 2/5: `mutate-bootstrapssh.sh` 629 sn ve yanına beş küçük betik (805 sn). Tablo o
  parçayı 767 sanıyordu (bootstrapssh 607).
- 38 betik ölçüldü; yeni `mutate-resources.sh` (K-166) 47 sn, tabloda yoktu (60 sayılıyordu).
- Değişenler (≥ 15 sn): masaüstü 618 → 483, domaincheck 438 → 392, totp 322 → 278, proxywatch 331 → 310,
  release 111 → 81, redirects 91 → 67, bootstrapssh 607 → 629. Masaüstü betiği K-165'te Wails'e göre
  yeniden yazıldı, K-166'da 19 mutant eklendi; kısalmanın sebebi ayrıca ölçülmedi.
- Tablo bu koşunun ölçümüyle yenilendi. Toplam 3571 sn. LPT en ağır parça: 4 parça 894 sn, 5 parça
  715 sn, 6 parça 629 sn (bootstrapssh tek başına). Beş korundu: altıncı koşucu ~1,5 dk kazandırır.

### Açık

- Yeni tablonun getirdiği süre (beklenen: betiklerde ~715 sn + ~1 dk kurulum) bir sonraki tam koşuda
  görülecek.
- Alt sınır artık `mutate-bootstrapssh.sh` (629 sn): parça eklemek onun altına inemez; kısaltmak için
  betiğin kendisi bölünmeli. Denenmedi.

### Sekiz parça (28 Aralık)

- v0.24.0'ın tam koşusunda (run 52191953360) bir parça 35 dk 27 sn sürdü, en kısası 12 dk 46 sn. Sebep `mutate-desktop.sh`: 193 mutantla
  tek başına 1556 sn (arayüz 751, Go 805). Tablo onu hâlâ 517 sanıyordu.
- Betik ikiye bölündü: `mutate-desktop.sh` arayüzü, `mutate-desktop-go.sh` aynı dosyadaki Go mutantlarını ölçer. Mutant listesi tek yerde kaldı.
- Parça sayısı sekiz, tablo o koşunun süreleriyle yenilendi (toplam 5951 sn). Beklenen en ağır parça 850 sn; ölçüm sonraki tam koşuda.
- **28 Aralık: masaüstü betikleri ikişer yarı.** Sekiz parçada en uzun iş 22 dk sürdü, mutasyon dışındaki en uzun iş 9,6 dk (run 52343718616).
  Bekleten tek betikti: arayüz 1256 sn, Go 1026 sn. `mutate-desktop.sh` ile `mutate-desktop-go.sh` tek sıradaki, `-even` betikleri çift
  sıradaki mutantları ölçer; liste tek yerde kaldı. Kuru koşuda yarıların birleşimi 170 + 135 mutantın tamamı, ortağı yok. Süre tablosu
  aynı koşudan yenilendi; dört masaüstü süresi ilk CI ölçümüne kadar tahmin.

## K-165 — Masaüstü Wails'e taşınıyor (2026-11-07)

**Karar (kullanıcı, 7 Kasım):** "tamam wails ile devam edelim", "aynı uygulama yeterli, doğrudan başla". Masaüstü kabuğu Electron'dan Wails v2'ye (v2.17.0) geçiyor. Ekranlar ve görünüm aynı kalıyor, yalnız kabuk değişiyor.

**Ölçütler (6 Kasım denemesi, filo tasarımındaki bütçe):**
- Odak gidince cam kalıyor ✓.
- Paket 13,1 MB ✓ (bütçe ≤ 20).
- Boşta özel bellek 261–268 MB ✗ (bütçe ≤ 250).

Kullanıcı bellek ölçütü tutmadan Wails'i seçti. Bütçe değiştirilmedi. Taşıma bitince üç ölçüt yeniden ölçülüp bildirilecek; bütçeyi değiştirmek kullanıcının kararı.

**Nasıl:**
- Yan süreç yok. `kadran sidecar`'ın dağıtıcısı bir `internal` paketine taşınıyor. CLI'ın stdio kipi aynı kalıyor, masaüstü aynı dağıtıcıyı süreç içinde çağırıyor. Arayüzün gördüğü JSON değişmiyor.
- Masaüstünün Go kodu kendi modülünde (`desktop/go.mod`, kök modüle `replace`). Sunucu ikilileri Wails bağımlılığı almıyor.
  - Mantık paketleri Wails'i içe aktarmıyor; Linux'ta ve mutasyon işinde test ediliyor. Yalnız `main` paketi Wails'e bağlı.
- Güven sınırı Go'ya geçiyor:
  - doğrulama: hedef, uygulama adı, ref, log satır sayısı, kopyalanan metin, uygulama yükü;
  - akış: işlem kapısı, aynı anda tek yerel onay kutusu, onay metni (tr/en), zaman aşımları;
  - hata metninin arıtılması.
- Renderer'ı bozuk yanıttan koruyan denetim (`management-results`) TypeScript'te kalıyor, renderer'a taşınıyor.
- Bağlanan Go yapısının dışa açık yöntemleri beyaz liste: eski köprünün listesiyle birebir aynı, yansımayla test ediliyor.
- Kullanıcı verisi aynı dizinde: `%APPDATA%\kadran-desktop\appearance.json`.

**Wails'in getirdiği farklar ve önlemler:**
- **Onay kutusu:** Wails'in `MessageDialog`'u Windows'ta düz `MessageBox`: düğmeler Evet/Hayır, ad verilemiyor. Yerine `TaskDialogIndirect` kullanılıyor; "Vazgeç" / "Kalıcı olarak sil" gibi düğmeler ve varsayılan Vazgeç korunuyor.
- **İzinler:** Wails WebView2'de bütün izin isteklerini kendiliğinden onaylıyor (`SetGlobalPermission(Allow)`); Electron'da yalnız yazı tipi listesi açıktı.
  - Önlem: belgeye `Permissions-Policy` başlığı, varlık sunucusu ara katmanından. Kamera, mikrofon, konum ve benzerleri kapalı; `local-fonts` açık.
- **Gezinme ve yeni pencere:** Wails bunlara kanca vermiyor; Electron hepsini engelliyordu.
  - Kalan risk: ele geçmiş bir renderer pencereyi başka bir sayfaya götürebilir ya da açılır pencere açabilir.
  - Sınır: Wails bağlama çağrılarını yalnız uygulamanın kökeninden kabul ediyor (kaynak doğrulaması). Uzak sayfa Go yöntemlerine ulaşamıyor. CSP aynı kalıyor.
- **`window.runtime`:** ele geçmiş bir renderer pencereyi küçültüp kapatabilir ve varsayılan tarayıcıda bir http(s) adresi açabilir (`BrowserOpenURL`). Electron'da yalnız https bağlantısı, kullanıcı tıklayınca açılıyordu. Kabul edildi.
- **Eski göçler taşınmıyor:** `panely-desktop` profilleri (K-136) ve `profiles.json` → `servers.json` aktarımı (K-162).
  - Masaüstü hiçbir sürümde dağıtılmadı. Tek kurulumda aktarım 6 Kasım'da koştu (`servers-imported` işareti var), ama aktaracak profil bulmadı (aşağıda, 8 Kasım).
  - Bu benim kararım.

**Duman testi:** Electron'daki yolculuk (`smoke.ts`) korunuyor (`desktop/test/smoke/journey.ts`, koşucu `desktop/scripts/smoke.ts`).
- İlk plan WebView2'nin hata ayıklama portuydu (CDP). Olmadı: go-webview2 ortam değişkeni ve kayıt defteri üzerinden tarayıcı argümanı verilmesini kasıtlı olarak engelliyor (`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`'ı boşaltıyor). Dağıtılan ikili için bu iyi: dışarıdan hata ayıklama portu açtırılamıyor.
- Yerine: duman ikilisi stdin'den `{"id","code"}` alıyor, kodu `ExecJS` ile sayfada çalıştırıyor, sonucu Wails olayıyla geri alıp stdout'a `SMOKE {…}` satırı yazıyor. Ekran görüntüsü `PrintWindow` ile. Konsol, yakalanmayan hata ve CSP ihlallerini sayfa betiklerinden önce yüklenen bir toplayıcı biriktiriyor.
- Sahte sunucu `test/fixtures/fake-sidecar.mjs` olarak kaldı; duman ikilisi onu alt süreç olarak başlatıp JSON-RPC konuşuyor. Bunların hepsi `smoke` etiketiyle derlenen ikilide; dağıtılan ikili içermiyor.
- Electron'dan iki fark: pencere camı denetimi yok (duman ikilisi malzemesiz açılır); "yerel tema" `prefers-color-scheme` ile değil kökün `color-scheme`'iyle ölçülüyor (Wails WebView2'nin renk düzenini ayarlamıyor; arayüz yerel denetimleri zaten `color-scheme` ile temaya bağlıyor).
- 7 Kasım, bu bilgisayarda (kullanıcı onayıyla): kısa test ve tam yolculuk ilk denemede geçti; ekran görüntüleri Electron'dakiyle aynı arayüzü gösteriyor.

**Paket:** `desktop/dist/Kadran.exe` tek dosya, 18,6 MB (bütçe ≤ 20; kaynak haritaları gömülmüyor, ~1,4 MB). Simge ve manifest (ortak denetimler 6, DPI) `desktop/rsrc_windows_amd64.syso`'da; onu üreten kod `desktop/internal/winres` (bağımlılık eklemeden, `debug/pe` ile sınanıyor). Yanında `THIRD_PARTY_NOTICES.txt`: Go, 21 Go modülü, arayüz paketleri, Geist, Coolify.

**Ölçütler, taşımadan sonra (7 Kasım, bu bilgisayar):**
- Paket 18,6 MB ✓ (bütçe ≤ 20).
- Boşta özel bellek, 5 sahte sunucu, 60/75/90. saniye: 280,0 / 278,7 / 279,0 MB ✓ (bütçe ≤ 300; 7 Kasım'da ≤ 250'ye göre ✗ idi).
  - Kadran'ın kendi süreci 59 MB, kalanı 7 WebView2 süreci. Sahte sunucunun Node süreci gerçek uygulamada yok, toplama girmedi.
  - Duman ikilisiyle ölçüldü: cam kapalı, dağıtıcı yerine sahte sunucu istemcisi. Deneme 261–268 MB'tı (gRPC istemcisi yoktu); Electron aynı veriyle ~303 MB.
  - **Bütçe 300 MB (kullanıcı, 8 Kasım):** "279 kabul gibi ya 300'ü geçmesin".
- Mutasyon: `mutate-desktop.sh` 101/101 yakalandı (41 arayüz, 60 Go).

**Gerçek pencerede deneme (8 Kasım, bu bilgisayar):**
- **Cam bozuktu, düzeltildi.** Kullanıcı açık temada çerçevede cam görmedi. Koyu temada odaklanınca camın üstüne koyu bir örtü geliyordu.
  - Sebep: çerçevesiz pencerede Wails'in çerçeve süsü (`framelessWithDecorations`). Wails her `WM_ACTIVATE`'te `DwmExtendFrameIntoClientArea(1,1,1,1)` çağırıyor; Akrilik düz tona dönüyor. K-163'te Electron'da ölçülen bozulmanın aynısı.
  - Odak hiç almamış pencerede cam vardı; odak alınca gidiyordu. Pencereye `WM_ACTIVATE` göndermek de bozuyordu.
  - Düzeltme: cam varken `DisableFramelessWindowDecorations` (`windowOptions`, `desktop/main_windows.go`). Kullanıcı yeni derlemede iki temada, odakta ve odak dışında baktı: "duruyor cam".
  - Wails'e göre süs gölge ve yuvarlak köşe veriyor; cam ayrıca DWM'den yuvarlak köşe istiyor. Süs kapalıyken gölge ve köşe ölçülmedi.
  - Test: `main_windows_test.go`, eski kodda kırmızı. Windows'a özgü olduğu için Linux'taki mutasyon işine girmiyor; Windows CI'daki `go test ./...` koşuyor.
- **Konsol penceresi yok.** Gerçek uygulama, iki gerçek sunucuyla açıldı; iki `ssh.exe` çalıştı ve yeni görünür pencere yalnız Kadran'ınki oldu.
  - Ölçüm kontrolle doğrulandı: aynı betik, kısa süre açık kalan bir `ping` için Terminal ile `PseudoConsoleWindow` penceresini yakaladı.
- **Onay kutusu:** yerleşim artık ayrı bir işlevde (`layout`, `accepted`) ve testli. Varsayılan düğme Vazgeç, Esc açık, yalnız eylem düğmesi onay sayılıyor.
  - Üç mutant yakalandı: varsayılan düğme eylem, Esc bayrağı yok, Vazgeç dışındaki her dönüş onay.
  - Gerçek pencerede (Hetzner, `kadran login` sonrası): uyarı simgeli kutu, "Create a backup now?", düğmeler Cancel ve Create backup, Cancel varsayılan. Kullanıcı Cancel, Esc ve Enter'la kapattı. Sunucunun yedek listesinde yeni kayıt yok; en yenisi saatlik zamanlayıcının, saniyesine kadar aynı düzende.
- **Sürükleme:** kullanıcı başlık çubuğundan sürükledi ("tamam yaptım").
- **Sunucu listesi boştu.** `%APPDATA%\kadran\servers.json` hiç yoktu. 6 Kasım'daki aktarım `profiles.json` bulamamış, yalnız `servers-imported` işaretini yazmış. 8 Kasım'da iki sunucu CLI ile eklendi (`kadran server add`).

**Durum:** plan `docs/plans/2026-11-07-wails-tasima.md`. PR #34 → `6ce585a`, main'de (11 Kasım, squash); CI 18/18 yeşil. v0.12.0'da yayımlandı (12 Kasım; etiket `51508df`, tam CI 18/18 yeşil, iki temiz kopyada `SHA256SUMS` aynı); masaüstü yine sürüm dosyalarında yok, kaynaktan derleniyor.

**Açık düzeltmesi (11 Kasım, #34'te):** ilk CI koşusunda govulncheck kırmızıydı; sebep bu PR değil, o hafta yayımlanan açıklardı (main de gece kırmızı verdi). Go stdlib `net/http` GO-2026-6859 (go1.26.10'da; düzeltme 1.26.11) ve `golang.org/x/net` v0.60.0'da GO-2026-6860 ile GO-2026-6866 (düzeltme v0.62.0). Üç modül (kök, `desktop`, `build/caddy`) ve CI Go 1.26.11'e, x/net v0.62.0'a çıktı (`e07867c`); yerelde üç modülde govulncheck temiz. `kadran-caddy` de değişti; v0.12.0'da yayımlandı, sunuculara yükseltilince gider (canlı adım, ayrı onay).

## K-166 — Canlı kaynak kullanımı (2026-11-08)

**İstek (kullanıcı, 8 Kasım):** "ne ne kadar kaynak kullanıyor, bunun detayını görüp diğer soruların cevaplarını bulabilirim", "canlı gösterim olsun", "kaç tane process var, bir de ağ falan da olsa iyi olmaz mı", "iki sunucuyu da yükseltiriz sıkıntı yok", "evet satır bütçesini büyüt". Sorular atlandı ("direkt başla"); aşağıdaki ayrıntılar benim kararım, aksi yazılmadıkça.

**Ölçülen başlangıç (8 Kasım, iki sunucu, salt okunur):**
- Bellek hiç ölçülmüyordu. `kadran-exec.service`'te `ProcSubset=pid` var; `/proc/meminfo` görünmüyor, `readMemInfo` 0 dönüyor, CLI satırı 0 diye gizliyor. Yürütücünün ad alanında `head /proc/meminfo` "cannot open" dedi.
- İki sunucuda cgroup v2, Docker'ın sürücüsü systemd, kapsamlar `system.slice/docker-<id>.scope`. Kökte `cpu.stat`, `memory.stat`, `io.stat` ve üç baskı dosyası var; `/proc/pressure` var. Kum havuzu dışındaki `kadran` kullanıcısı `/proc/stat`'ı ve cgroup dosyalarını okuyabiliyor.
- Okuma çağrıları denetim zincirine yazılmıyor (`LoggingInterceptor`, yalnız hata ayıklama günlüğü). Sık yoklama zinciri büyütmez.
- Yürütücü yüzeyi 2920 / 2925 satır.

**Karar:**
- **Host sayaçlarını kadrand okur, yürütücü değil.** kadrand yetkisiz; `kadrand.service`'ten yalnız `ProcSubset=pid` kalkar, `ProtectProc=invisible` kalır (başka kullanıcıların süreçleri yine görünmez). kadrand böylece herhangi bir yerel kullanıcının okuyabildiğini okur: `/proc/stat`, `meminfo`, `loadavg`, `net/dev`, `diskstats`, `pressure/*`, `uptime`; disk alanı ve inode `statfs` ile durum dizininden. Yürütücüdeki bellek okuma kodu kalkar (ayrıcalıklı yüzey küçülür); `GetSystemInfo`'nun bellek alanlarını kadrand doldurur, `kadran status` da RAM'i gösterir.
- **Uygulama başına sayaçları yürütücü okur.** kadrand konteyner kimliğini tasarım gereği bilmiyor (`exec.proto`, yasak alan `container_id`) ve bu kural esnetilmiyor. Yürütücü Kadran'ın etiketlediği çalışan konteynerler için Docker'ın tek seferlik istatistiğini okur (`GET /containers/{id}/stats?stream=false&one-shot=true`) ve yalnız sayıları `ContainerRef` ile döner. Docker kaynağı ağı da veriyor (kullanıcı istedi); cgroup dosyaları vermiyordu.
- **Bütçe büyür (kullanıcı kararı, 8 Kasım).** Ölçüm önce yapılacak, sınır ölçülen değere çekilecek ve `check-exec-surface.sh`'ye gerekçesiyle yazılacak. Küçültme seçeneği: cgroup dosyalarını kadrand okusun — konteyner kimliğini kadrand'ye vermeyi gerektiriyor, reddedildi; uygulama başına `CgroupParent` dilimi — systemd `-` ile iç içe geçiriyor (`my` uygulaması `my-api`'yi de sayardı) ve `cgroup_parent` yasak alan, reddedildi.
- **Sunucu durumsuz.** Yanıt kümülatif sayaçlar ve ölçüm anı (Unix ms). Hızları (CPU %, ağ/s, disk/s) istemci iki yoklama arasındaki farktan hesaplar; birden fazla istemci birbirini bozmaz. Sayaç geri giderse (konteyner yeniden başladı, dağıtım, host yeniden başladı) o aralığın hızı "bilinmiyor" olur, sıçrama gösterilmez.
- **Ölçülemeyen değer 0 değildir.** Host alanları `optional`: okunamayan dosya alanı boş bırakır, arayüz "—" gösterir. Eski sunucuda RPC yok (`Unimplemented`): masaüstü "sunucuyu yükseltin" der.
- **Yeni RPC yalnız yöneticiye açık** (izin listesi varsayılan ret, K-131); masaüstü yönetici anahtarıyla bağlanıyor. Dağıtım anahtarı okuyamaz.
- **Ne gösteriliyor:** CPU % (bekleme ve "çalınan" pay ayrı; bulut sunucusunda paylaşılan çekirdek), yük (1/5/15), RAM ve swap, disk alanı ve inode, disk okuma/yazma hızı, ağ giriş/çıkış hızı, baskı (PSI, son 10 sn), görev sayısı (iş parçacığı dahil; Docker'ın PIDS sütunu da böyle sayar), açık kalma süresi. Uygulama başına: CPU (hostun yüzdesi), RAM, ağ giriş/çıkış, disk okuma/yazma, görev sayısı, çalışan konteyner sayısı.
- **Nerede:** filo kartında CPU, RAM ve disk ölçerleri (5 sn); sunucunun durum sayfasında canlı panel ve uygulama tablosu (2 sn). Pencere gizliyken ya da başka ekrandayken yoklama yok. Filo kartı uygulamaları istemez (`include_apps=false`), yürütücüye gitmez.

**Durum:** plan `docs/plans/2026-11-08-canli-kaynak.md`. PR #35 → `ccb3dfc`, main'de (12 Kasım, squash; #34 birleşince tabanı `main`'e çekildi); CI 18/18 yeşil. v0.12.0'da yayımlandı (12 Kasım); sunucu tarafı (kadrand, kadran-exec, `kadrand.service`) sunucular yükseltilince canlıya gider (canlı adım, ayrı onay).

**Uygulama (11 Kasım):**
- Arayüz: kartta üç ölçer (yalnız bağlı sunucuda; disk ölçeri varken alt yazıda disk yüzdesi yazılmaz); durum sayfasında özetin üstünde canlı bölüm (dört karo + ayrıntılar) ve uygulama tablosu. Eski bellek karosu kalktı: üretimde hep 0'dı, artık panel gösteriyor. Grafik sabit 60 örneklik pencerede sağdan dolar; ipucu kutusu sağ yarıda sola açılır (yoksa karonun dışına taşıyordu).
- Sahte sunucunun kaynak yanıtı elle yazılmadı: `resources.json` gerçek `protoToJSON` çıktısı (`cmd/kadran/sidecar_fixtures_test.go`); 64 bit alanlar metin, ölçülen sıfır `"0"` yazılıyor. Sahte sayaçlar her çağrıda artar, ölçüm anı 2 sn ilerler: hızlar gerçek aralıktan bağımsız (CPU %35, uygulamalar %15 ve %7,5).
- Duman testi yeni denetimler: kart ölçerleri (35/57/45), Türkçede "%35", panel özetin üstünde, tablo sırası, CPU çizgisi sağ kenarda biter, ipucu karodan taşmaz, eski sunucu "Upgrade" der ve bildirim çıkarmaz, 760×520'de taşma yok. Executor'a ulaşılamayan sunucuda uygulamalar "ölçülemedi" der, "uygulama yok" demez (sahte sunucu gerçek kadrand gibi `apps_measured: false` döner); iki dal elle yer değiştirilince duman testi bu denetimde düştü.
- Mutasyon: masaüstüne 19 (`mutate-desktop.sh`), sunucuya 32 (yeni `mutate-resources.sh`), hepsi yakalandı. İlk koşuda bir mutant sağ kaldı: `MemAvailable`'ı olmayan meminfo "ölçüldü" sayılıyordu (durum sayfası belleği dolu gösterirdi); testi eklendi. CPU fikstüründe guest sütunu 0'dı, guest'i toplama katan hata görünmezdi; 40 yapıldı. Konteyner yeniden başlayınca (replika sayısı aynı) uygulama CPU'sunun eksi çıkmadığını sınayan test yoktu; eklendi.

**Canlı (12 Kasım, saatler TR, kullanıcı onayıyla):** iki sunucu da v0.12.0'da. İkisi de boş bir dizinden yayın istemcisiyle kuruldu: paket GitHub'dan indi, gömülü özetle doğrulandı, kurulum sonu denetimlerinin hepsi geçti. `kadrand.service`'te `ProcSubset` yok, yürütücüde `ProcSubset=pid` duruyor; dört birimde yeniden başlama sayacı 0, başarısız birim yok. Kesinti iki ayrı noktadan 0,5 sn arayla yoklanarak ölçüldü.
- **Hetzner** (14:30, `bootstrap root@`, 35 sn): Caddy 14:30:58'de durdu, 14:30:59'da başladı; kadrand rotaları 14:31:00,9'da geri yazdı. Kesinti ~2 sn: GCP'den atılan 5 istek yanıtsız kaldı, bu bilgisayardan 0. Konteynerler yeniden başlamadı; `authorized_keys` özetleri ve `allow-repo` drop-in'i aynı kaldı.
- **GCP** (15:00, `bootstrap -sudo`, 49 sn): Caddy 15:01:25'te yeniden başladı, rotalar 15:01:27,2'de geri geldi (`hello`; 7 Kasım'da da yalnız o vardı). Kesinti ~2 sn: Hetzner'den atılan 3 istek yanıtsız kaldı, bu bilgisayardan 0.
- **Ölçüm gerçek sunucuda:** TOTP girişinden sonra `kadran status` iki sunucuda da bellek satırını gösteriyor (Hetzner 3,1 / 3,7 GiB, GCP 510 / 965 MiB boş / toplam). `kadran sidecar` üzerinden iki `resources` çağrısı (uygulamalarla): iki sunucuda da hostun 24 isteğe bağlı alanının hepsi dolu, `apps_measured` doğru; uygulamalar konteyner sayısı, bellek, sınır ve görev sayısıyla geldi (Hetzner 3, GCP 2 uygulama). Masaüstü panelinin gerçek sunucuda gözle denetimi yapılmadı.

**Bulgu:** GCP'de 9 Kasım 09:26'dan beri `/var/run/reboot-required` var (`linux-image-6.12.116`; çalışan 6.12.115). Dokunulmadı; yeniden başlatma ayrı karar.

## K-167 — GitHub bağlantısı: cihaz akışıyla özel depolar (2026-11-12)

**İstek (kullanıcı, 12 Kasım):** "cihaz akışıyla devam edelim", sorulara "direkt başla".
Önceki konuşmada (8 Kasım) önerilen yol: Kadran'a GitHub girişi yok, depolara erişim için
GitHub'ın cihaz akışı.

**Ölçülen başlangıç:**
- Özel depo desteği K-146'dan beri var, ama üç elle adım istiyor (token, root dosyası, ağı açan
  drop-in) ve canlıda hiç kullanılmadı (`docs/guides/private-git.md` sonu).
- Yürütücü ayrıcalıklı kodu 2982 / 2990 satır; birim `AF_UNIX`.
- kadrand `IPAddressDeny=any`; GitHub'a çıkamaz.
- GitHub belgesi: GitHub App cihaz akışı ve cihaz akışı jetonunun yenilenmesi istemci sırrı
  istemez. Erişim jetonu 8 saat, yenileme jetonu 6 ay, yenileme tek kullanımlık. Kullanıcı
  jetonu yalnız uygulamanın izni, kullanıcının erişimi ve kurulumun depolarının kesişimine
  erişir. OAuth App'in `repo` kapsamının salt okunur sürümü yok.

**Karar:** tasarım `docs/specs/2026-11-12-github-cihaz-akisi-design.md`. Özet:
- GitHub App, yalnız Contents okuma. Uygulamayı kullanıcının hesabında uygulama içi tarayıcıdan
  ben oluşturuyorum, kaydetmeden önce onayıyla **(kullanıcı)**.
- Jetonlar 8 saatlik, sunucu yeniler **(kullanıcı)**.
- Akış, jeton deposu, yenileme ve arşiv indirme ayrı, yetkisiz `kadran-git` biriminde. İki soket:
  `admin.sock` yalnız kadrand'ye, `fetch.sock` yalnız yürütücüye açık. Jeton kadrand'ye ve iş
  istasyonuna hiç girmez; yürütücü internete çıkmaz, ağ ve jeton kodu yürütücüden çıkar
  (K-124'ün C seçeneği).
- Özel depoların izin listesi github.com'daki kurulum seçimi. `--allow-repo` verilmişse yine
  uygulanır. "All repositories" reddedilmez, uyarılır. Bu, bugünkü kapalı kuralı (kimlik bilgisi
  varken root'un yazdığı liste şart) gevşetir; kullanıcı açıkça onayladı (12 Kasım).
- Tar yoluna yalnız kurulum listesinde `private: true` olan depolar girer. Karar tarball'ın
  durum koduna göre verilmez. Herkese açık uygulamalar bugünkü yolda kalır.
- Jeton dosyası yolu (`--git-credentials`) kalkar; yükseltme yürütücüyü başlayamaz bırakmaz.
- Özel depoda dal adı sunucuda çözülür (`ResolveGitHubBranch`); CI yine `-commit` verir.
- Protokol 3 kalır; dört yeni çağrı yalnız yöneticiye açık.

**Durum:** tasarım kullanıcı onaylı (12 Kasım, "evet onaylıyorum"). PR #38 → `28f73fb`, main'de
(18 Kasım, squash); CI 18/18 yeşil. v0.13.0'da yayımlandı (18 Kasım; etiket `5b1b074`, tam CI
18/18 yeşil, iki temiz kopyada `SHA256SUMS` aynı); canlı adımlar (Görev 14) her biri ayrı onay.
Uygulama kaydedildi (12 Kasım, kullanıcı onayıyla, Chrome'da onun oturumuyla): "Kadran" adı
@kadran hesabına ayrılmış çıktı, ad **Kadran Deploy**; App ID `5733313`, Client ID
`Iv23lizBm3zlCdYH3NQ5`, kısa ad `kadran-deploy`. Yalnız Contents ve Metadata okuma, webhook
kapalı, cihaz akışı açık, 8 saatlik jeton etkin, "Any account". Özel anahtar ve istemci sırrı
üretilmedi.

**Ölçüm (12 Kasım, plan Görev 1, kullanıcı onayıyla, iki sunucuda salt okunur):**
- İlk tur geçersizdi. `systemd-run -p IPAddressDeny=localhost ...` "Failed to parse IP address
  prefix: localhost" verdi; kısıtlı denemeler ağ yüzünden değil bu yüzden düşüyordu. Sembolik adları
  birim dosyası kabul ediyor, `systemd-run` etmiyor. İkinci tur sayısal aralıklarla
  (`127.0.0.0/8 ::1/128 169.254.0.0/16 fe80::/10 224.0.0.0/4 ff00::/8`, izin `127.0.0.53/32`) ve her
  denemenin kısıtsız kontrolüyle yapıldı.
- Hetzner: `resolv.conf` → stub (127.0.0.53), `nsswitch` `files dns`.
- GCP: `resolv.conf` → `/run/systemd/resolve/resolv.conf`, `nameserver 169.254.169.254`.
  `nsswitch` `files myhostname resolve [!UNAVAIL=return] dns`. glibc programları `resolve` üzerinden
  çözer. Sunucu ikilileri `CGO_ENABLED=0` (Go'nun saf çözücüsü, `resolv.conf`'u okur) olduğu için
  kısıtlı birimde `getent -s dns` GCP'de çıkış 2 verdi, Hetzner'de çözdü.
- Kısıtlı birime `BindReadOnlyPaths=/run/systemd/resolve/stub-resolv.conf:/etc/resolv.conf` verilince
  iki sunucuda da çözüyor.
- Kısıtlı birimden, iki sunucuda:
  - HTTPS `api.github.com/zen` 200;
  - `169.254.169.254` zaman aşımı (kısıtsız kontrol 200);
  - `https://1.1.1.1` 301 (dış dünya açık);
  - `127.0.0.1:2019` zaman aşımı.
- **Karar:** `kadran-git.service` stub'ı bağlar. Kurulum `systemd-resolved` yoksa açık mesajla durur.
- **Yan bulgu:** `kadran-offsite` aynı link-local engelini taşıyor ve rclone (Go) kullanıyor. GCP'de
  uzak yedek yapılandırılırsa DNS'e takılabilir. GCP'de son koşu zamanı boş; ayrı iş olarak
  denetlenecek.

**Uygulama (12-16 Kasım, dal `github-device-flow`):** özet; ayrıntı `.superpowers/sdd/2026-11-12-github-cihaz-akisi/progress.md` (Karar 1-34).

- **Ne yapıldı** (commit sırasıyla):
  - proto ve yüzey testi: `27ed800`, `5650c7d`;
  - `internal/github` (HTTP istemcisi, jeton deposu ve yenileme, cihaz akışı): `a6b68db`, `0d97ead`, `9765efb`;
  - `kadran-git` süreci ve iki soketi: `720c356`, `7302402`, `a7ac29f` (birim sertleştirme);
  - yürütücü arşiv çekici ve `--git-credentials` kaldırma: `03fc416`, `d803e56`;
  - kadrand dört çağrı: `f971f24`, `745ba11`, `b979728`;
  - `kadran github` CLI: `27c09c2`, `3659998`; masaüstü ekranı: `0d9326d`;
  - mutasyon betiği `mutate-github.sh`, 22 mutant, 145 sn, hepsi yakalandı: `1794c5d`;
  - belgeler: rehber (İngilizce, baştan yazıldı), README, CHANGELOG, SECURITY, bayat K-146 metinleri: `a297acb`, `f6ea360`;
  - main (K-168) dala birleştirildi: `cc68816`;
  - son inceleme ve gerçek GitHub denemesinin düzeltmeleri: `715a362` (sunucu, CLI, kurulum, belgeler), `c684bac` (masaüstü), belge notları: bu commit.
- **Kararların özeti:**
  - Karar kurulumun depo listesine göre verilir, tarball durum koduna göre değil (K1-2, K19); özel depoda
    karardan SONRAKİ her hata derlemeyi düşürür, karardan ÖNCEKİ hata ya da 5 sn aşımı herkese açık yola düşer;
  - yenileme jetonu diske yazılmadan kullanılmaz, yazma hatası bağlantıyı koparır (K14, K17);
  - `kadran-git` ağı: özel aralıklar da kapalı, yalnız `127.0.0.53` açık, `/etc/resolv.conf` stub'a bağlı (K26);
  - `--allow-repo` isteğe bağlı kesişim olarak kaldı; "All repositories" reddedilmez, uyarılır;
  - denetim kaydına `context_source=github-app|public` eklendi (K27); yürütücüye ayar `ExecStart`'a yazılmadı;
  - arşiv sınırları sunucuda kalır: toplam boyut sınırı ve parça başına boşta zaman aşımı 60 sn (K28).
- **Yerel ölçüm (Görev 13, 16-17 Kasım, WSL Ubuntu 24.04, yalnız `kadran-git`, canlı değil):**
  - birimler: soketler etkin, servis ilk bağlantıya kadar kapalı; `/run/kadran-git` root 755, `admin.sock` kadran-git:kadran 660, `fetch.sock` root 600; `kadran` bağlanınca servis başlıyor, `nobody` dosya izninden reddediliyor; yeniden başlatma ve dağıtım yeniden açılışında döngü yok;
  - ağ, kontrol gruplu: `api.github.com` ve dış dünya açık; WSL'in 10/8 aralığındaki DNS'i ve `127.0.0.54:53` kısıtsızken açık, birimde kapalı; `127.0.0.53` ikisinde de açık (istisna);
  - gerçek GitHub, tek özel deneme deposu ("Only select repositories", uygulama bağlantıdan SONRA kuruldu): cihaz akışı PENDING -> CONNECTED; durum dosyası 0600, dağıtım kapanıp açılınca bağlantı sürüyor; kurulum, kurulduktan 4 sn sonra durum çağrısıyla görüldü; kapsanan özel depo ARCHIVE 1,6-1,7 sn (918 KB, 174 girdi, `.git` yok); herkese açık ve olmayan depo NOT_COVERED (~2 ms); kapsanan depoda olmayan commit: ARCHIVE kararından sonra NotFound; geçici dosya artığı yok; hiçbir günlükte `ghu_`/`ghr_` yok;
  - bulunan hata: olmayan dal için GitHub `422` dönüyor, `kadran-git` bunu `Unavailable` yapıyor, kadrand da "servis çalışmıyor" diyordu. `715a362` ile 422 yalnız dal çözümünde NotFound, genel hata kodu `Unknown`; aynı denemede "repository or branch not found" görüldü.
- **Yüzey bütçesi:** ayrıcalıklı kod 2990 -> 2981 (ağ ve jeton kodu yürütücüden çıktı; ölçüm 2982 -> 2981).
- **`systemd-analyze security --offline` (Ubuntu 24.04, WSL):** `kadran-git` **1.3** (OK); `kadran-proxy` 0.8; `verify` temiz.
- **Yükseltme ön koşulları** (`install.sh`, ikilileri değiştirmeden önce; son inceleme düzeltmesi, `check-install-sh.sh` ile sınanır):
  - `systemd-resolved` ve 127.0.0.53 saplaması yalnız özel depolar için gerekir. Yoksa ve `kadran-git` hiç kurulmamışsa kurulum uyarır, aracıyı atlar (kullanıcı, birim, soket yok) ve uyarıyı özette yineler; herkese açık depolar çalışır. `kadran-git` birimleri zaten varsa durur ve iki yolu söyler (resolved'ı başlat ya da birimleri kaldır). Spec'teki "yalnız engelli çözücüde dur" koşulundan sapma: birim saplamayı `-`'sız bağlıyor, resolved'sız hiç başlamaz;
  - `kadran-exec` drop-in'inde `--git-credentials` yok;
  - `kadran-exec` drop-in'inde K-146'nın ağ satırları yok (`AF_INET`/`AF_INET6` adlı `RestrictAddressFamilies=`, `IPAddressDeny=`, `IPAddressAllow=`): yürütücü artık ağa çıkmıyor. Canlıdaki yalnız `ExecStart` + `--allow-repo` drop-in'i geçer.
- **Canlı adımların planı (Görev 14, her adım ayrı onay; yapılanlar aşağıda "Canlı"da):**
  - yükseltmeden ÖNCE iki sunucuda `systemd-resolved` çalışıyor mu ve `/run/systemd/resolve/stub-resolv.conf` içinde `nameserver 127.0.0.53` var mı, doğrula;
  - `kadran-exec` drop-in'inde kalmış `--git-credentials` ya da K-146 ağ satırları varsa kaldır;
  - özel deneme deposunu, denendiği sunucudaki `--allow-repo` drop-in'ine ekle: `--allow-repo` artık özel derlemeleri de sınırlıyor, listede yoksa derleme reddedilir;
  - uygulamayı "Only select repositories" ile kur ("All repositories" değil);
  - Hetzner: yükseltme, herkese açık uygulamaların değişmeden yeniden dağıtımı, `kadran github connect` (kodu kullanıcı girer), küçük özel depoyu dal adıyla dağıtma; sonra GCP;
  - ölçülecek: jetonun hiçbir günlükte ve iki denetim zincirinde olmadığı, yeniden başlatmadan sonra bağlantının sürdüğü, 8 saat sonra yenilemenin çalıştığı;
  - ölçülmedi: kapsam dışı bir depoda `ghu_` jetonunun 403 mü 404 mü aldığı (karar bu yüzden ona bağlı değil); App sayfası "özel anahtar üret" dese de kurulum sayfasının anahtarsız açılması gerçek kurulumda doğrulanacak;
  - ayrı iş: `kadran-offsite` aynı link-local engelini taşıyor, GCP'de DNS'e takılabilir (K-168 ile stub bağı eklendi, main'de);
  - mutasyon süre tablosu (`SURELER`): `mutate-github.sh` (333 sn), `mutate-install.sh` (72 sn) ve masaüstü (517 sn) yerel ölçüm; CI'dan yeni tablo alınınca `check-mutation-shard.sh`'taki "en uzun beş" listesi de yeniden çıkarılmalı (`mutate-github.sh` 278 sn'nin altına inerse liste yeniden `totp` olur).

**Canlı (18-19 Kasım, saatler TR, kullanıcı onayıyla, her adım ayrı onay):** iki sunucu da v0.13.0'da,
ikisi de GitHub'a bağlı ve özel depodan dağıtıyor. Yükseltmeler boş bir dizinden yayın istemcisiyle
yapıldı: paket GitHub'dan indi, gömülü özetle doğrulandı, kurulum sonu denetimlerinin hepsi geçti.
Kesinti iki ayrı noktadan 0,5 sn arayla yoklanarak ölçüldü.
- **Ön denetim:** iki sunucuda `systemd-resolved` çalışıyor, stub `127.0.0.53`; `kadran-exec`
  drop-in'lerinde `--git-credentials` ve K-146 ağ satırı yok; hostta git kimlik dosyası yok.
- **Hetzner yükseltme** (18 Kasım 16:52, `bootstrap root@`, 32 sn): ters vekil değişmedi, yeniden
  başlamadı; kadrand yeniden başladı, rotalar aynı anda geri yazıldı. Kesinti yok: bu bilgisayardan
  264, GCP'den 358 istek, hiçbiri başarısız değil. `kadran-git` soketleri etkin, servis ilk
  bağlantıya kadar kapalı; soket izinleri Görev 13'teki gibi.
- **Herkese açık uygulamalar yeniden dağıtıldı** (18:31-18:32): `portfolio` r14, `web` r5,
  `pfprobe` r9; commit ve imajlar aynı, denetim kaydında `context_source=public`. Kesinti yok.
- **Hetzner yeniden başlatma** (20:43, çekirdek 6.8.0-147 → 149): kesinti ~42 sn.
- **Özel depo, Hetzner** (21:21-21:28): deneme için ayrı özel depo açıldı,
  `erkanrzgc/kadran-ozel-deneme` (nginx-unprivileged, port 8080). Kullanıcının çalıştığı bir projeyi
  deneme hedefi yapmak yanlıştı; ilk seçilen oydu, değiştirildi. Uygulama "Only select repositories"
  ile yalnız bu depoya kuruldu; kurulum sayfası özel anahtarsız açıldı. Depo `--allow-repo`
  drop-in'ine eklendi (eski hali yedeklendi), `kadran-exec` yeniden başladı. `kadran github connect`
  kodu kullanıcı girdi. `ozel-deneme` (iç ağ, 128Mi) r1: "resolved through the GitHub app",
  `image.build` kaydında `context_source=github-app`, açık uygulamalar `public` kaldı.
- **GCP** (21:53-22:16): yükseltme (`bootstrap -sudo`, 2 dk 3 sn) kesintisiz. 3 Ekim'den kalan uzak
  yedek deneme kurulumu (yapılandırma, ölçüm drop-in'i, 81 eski şifreli kopya) silindi; yeniden
  başlatma (çekirdek 6.12.115 → 117) ~85 sn kesinti. Sonra drop-in, bağlantı (22:15) ve
  `ozel-deneme` r1, Hetzner'deki gibi `github-app`.
- **Jeton izi yok** (her dağıtımdan sonra, iki sunucuda): `ghu_`/`ghr_`/`ghs_` deseni yürütücü
  zincirinde, daemon zincirinde, bu açılışın journal'ında, imaj geçmişinde ve `docker inspect`'te 0;
  `/tmp`'de arşiv artığı 0; `/var/lib/kadran-git` kadran-git 700. Durum dizininin içine bakılmadı.
- **8 saatlik yenileme** (19 Kasım): erişim jetonunun bitiminden sonra, bağlantıdan 16-17 saat
  sonra. Jeton ilk kullanımda yenilendi (bitimine 5 dk'dan az kaldıysa, `internal/github/token.go`).
  Kanıt, dizinin içine bakmadan: durum dosyası geçici adla yazılıp yeniden adlandırıldığı için
  `/var/lib/kadran-git`'in kendi değişiklik saati son kaydı gösterir. Hetzner'de bu saat 14:23:49,
  `deploy` komutunun başladığı an. GCP'de 14:16:22, girişten sonraki ilk `github status` çağrısı
  (depo sayısı GitHub'dan okunuyor). Ardından iki sunucuda `deploy ozel-deneme` r2: "resolved through
  the GitHub app", `context_source=github-app`, sayfa doğru, jeton taraması yine 0. `kadran-git`
  bağlantıdan beri yeniden başlamadı (NRestarts 0), günlüğünde yalnız "ready" satırı var: yenileme
  uyarısı yok.
- **Bulgular:**
  - Açılışta kadrand konteynerlerden önce kalkıyor: iki sunucuda da `proxy_unreconciled` alarmı açılıp
    rotalar yeniden yüklenince ~10 sn içinde kendiliğinden kapandı. Gürültü; ayrı iş.
  - Masaüstü TOTP oturumu olmayan sunucuyu ~30 sn'de bir yokluyor (GCP'de 5 saatte 3528 reddedilen
    istek). `Unauthenticated` gelince durup "giriş yap" demeli; ayrı iş.
  - Bağlantı beklerken `kadran github status` cihaz kodunu yazdırıyor (tasarım gereği, kullanıcı
    görmeli). Ekran paylaşılırken ya da çıktı kaydedilirken dikkat; bir kez kayda düştü, 15 dk sonra
    geçersiz oldu.
  - `install.sh` ön denetimi drop-in'de `--git-credentials` metnini yorum satırlarında da arıyor;
    açıklamaya bu kelime yazılırsa yükseltme durur.
- **Ölçülmedi:**
  - Canlıda yeniden başlatmadan sonra bağlantının sürmesi: iki yeniden başlatma da bağlantıdan önceydi.
    Görev 13'te WSL'de dağıtım kapanıp açılınca sürmüştü.
  - Kapsam dışı depoda `ghu_` jetonunun 403 mü 404 mü aldığı (karar buna bağlı değil).
- **Sunucularda kalanlar:** `ozel-deneme` uygulaması ve drop-in'deki `erkanrzgc/kadran-ozel-deneme`
  satırı iki sunucuda duruyor; kullanıcı isterse kaldırılır.

## K-168 — Uzak yedek GCP'de DNS'e takılır mı: bugünkü rclone ile hayır; stub bağı eklendi (2026-11-12)

**İstek (kullanıcı, 12 Kasım):** K-167'nin yan bulgusunu denetle (`github-device-flow` dalındaki
"Ölçüm"): GCP'de `kadran-offsite` yapılandırılmış mı, rclone saf Go mu. Etkileniyorsa
`kadran-git` için ölçülen stub bağını öner, bağlı ve bağsız kontrol gruplu ölç.

**Ölçüm (12 Kasım, kullanıcı onayıyla, iki sunucuda salt okunur):** geçici birimler `--collect`
ile koşup kayboldu; `rclone.conf`'tan yalnız `[bölüm]` ve `type` satırları okundu.
- **GCP'de uzak yedek gerçek bir hedefe kurulu değil.**
  - Zamanlayıcı `disabled`.
  - `OFFSITE_REMOTE=kadran-offsite:/srv/olcum-uzak`, `rclone.conf`'ta `type = local`, drop-in
    `olcum.conf` (`ReadWritePaths=/srv/olcum-uzak`). Hepsi 3 Ekim provasının artığı.
  - Günlükte üç başarılı koşu var: 3 Ekim 08:01 ve 13:19, 4 Ekim 00:21 UTC. Hedef yerel olduğu için
    ağ yolu hiç yürünmedi.
- **"Son koşu zamanı boş", "hiç koşmadı" demek değil.** `ExecMainExitTimestamp` açılışta
  sıfırlanıyor; GCP 7 Kasım 12:09 UTC'de yeniden başlatıldı. Günlük 20 Eylül'den beri duruyor.
- **Hetzner:** zamanlayıcı açık, hedef R2 (`type = s3`, `provider = Cloudflare`). Son altı gece
  `uploaded=50 skipped=4 failed=0`.
- **rclone iki sunucuda da saf Go değil.**
  - Dağıtımın paketi (`dpkg -S` → `rclone`): `v1.60.1-DEV`, `go/linking: dynamic`, `go/tags: none`;
    `ldd` → `libc.so.6`.
  - Go'nun seçimi `GODEBUG=netdns=2` ile okundu (yazdırır, seçimi değiştirmez).
  - GCP'de nsswitch `files myhostname resolve [!UNAVAIL=return] dns`, seçim
    `hostLookupOrder = cgo`. Go `resolve` kaynağını tanımadığı için glibc'ye bırakıyor. Beklenen
    yol (ayrıca gözlenmedi): glibc resolved'a AF_UNIX'ten soruyor, 169.254.169.254'e resolved kendi
    sürecinden gidiyor; birimin IP süzgeci buna dokunmuyor.
  - Hetzner'de nsswitch `files dns`, seçim `files,dns`: Go'nun kendi çözücüsü 127.0.0.53'e soruyor.
    K-107'deki hata metninin Go'nunki olması bu yüzden; ikilinin saf Go olduğunu göstermiyordu.

Komut: `rclone lsf --http-url https://downloads.rclone.org/ :http:`, `RCLONE_CONFIG=/dev/null`.
Geçici birim birimin kum havuzunun bir alt kümesiyle koştu: `User=kadran`, `ProtectSystem=strict`,
`ProtectHome`, `PrivateTmp`, `PrivateDevices`, `NoNewPrivileges`, `MemoryDenyWriteExecute`,
`SystemCallFilter=@system-service`, `RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX`. Kalanlar
(`ProtectProc`, `RestrictNamespaces`, `ProtectHostname`, boş yetki kümesi…) verilmedi; onlarla
ölçülmedi. Süzgeç birimin kendi
`systemctl show -p IPAddressDeny -p IPAddressAllow` değeri (`systemd-run` sembolik adları
ayrıştırmıyor, K-167). Bağ: `BindReadOnlyPaths=/run/systemd/resolve/stub-resolv.conf:/etc/resolv.conf`.

| vaka | GCP | Hetzner |
|---|---|---|
| A kısıtsız (kontrol) | çıkış 0, 181 kayıt, cgo | 0, 181, files,dns |
| B bugünkü süzgeç | 0, 181, cgo | 0, 181, files,dns |
| C süzgeç + bağ | 0, 181, cgo | 0, 181, files,dns |
| D süzgeç, Go çözücüsü zorla (`netdns=go`) | **5, 0** | 0, 181 |
| E süzgeç + bağ, Go çözücüsü zorla | 0, 181 | 0, 181 |

D'nin GCP hatası:
`lookup downloads.rclone.org on 169.254.169.254:53: write udp 10.128.0.2:…->169.254.169.254:53: write: operation not permitted`.

Yan etki, sayısal IP ile (DNS yok, bash `/dev/tcp`, 5 sn), iki sunucuda:

| hedef | kısıtsız | süzgeç + bağ |
|---|---|---|
| 169.254.169.254:80 | 0 (açık) | 124 (zaman aşımı) |
| 127.0.0.1:22 | 0 (açık) | 124 (zaman aşımı) |

Bağ süzgeçten hiçbir şey açmıyor. curl iki sunucuda c-ares'siz (`curl -V`), glibc'nin çözücüsünü
kullanıyor. Bu yüzden `kadran-notify` GCP'de de resolved üzerinden çözer; bu bir çıkarım, notify'ın
kendisiyle ölçülmedi.

**Sonuç:**
- **Bugünkü kurulumla GCP etkilenmiyor (B).** Dağıtımın rclone'u cgo'lu; GCP'nin nsswitch'i onu
  resolved'a yönlendiriyor.
- **Risk gizli (D).** Go'nun kendi çözücüsünü kullanan bir rclone GCP'de her koşuda DNS'te düşer.
  rclone'un yayın betiği (`bin/cross-compile.go`) `-cgo` verilmezse `CGO_ENABLED=0` kuruyor;
  Makefile'ın yayın hedefleri `-cgo` geçirmiyor. Bu kaynaktan okundu; rclone.org'un Linux ikilisi
  indirilip ölçülmedi. Düşüş sessiz olmaz: birim `failed` kalır; bildirim kuruluysa `OnFailure`
  haber verir (GCP'de bildirimin kurulu olup olmadığına bakılmadı).
  - README rclone'un nereden kurulacağını söylemiyor.
  - Debian'ın 1.60'ı R2'de `no_head` istiyor (K-106). Yeni sürüm için rclone.org'a gitmek akla
    yatkın.
- **Düzeltme ölçüldü (E).** Hetzner'de bir şey bozmuyor (C, E) ve süzgeci genişletmiyor.

**İlk öneri:** bugün etkilenen yol olmadığı için bağ, `kadran-git`'in genel ön koşulu (K-167)
main'e girince eklenecekti.

**Karar (kullanıcı, 12 Kasım: "apply"): bağ şimdi ekleniyor.**
- **Birim:** `BindReadOnlyPaths=-/run/systemd/resolve/stub-resolv.conf:/etc/resolv.conf` ve
  `After=systemd-resolved.service` (zamanlayıcı `Persistent=true`; kaçırılan koşu açılışta hemen
  başlar). `Wants=` yok. Birimin DNS yorumu düzeltildi: "rclone Go'nun kendi çözücüsünü kullanıyor"
  yalnız nsswitch `files dns` olan sunucuda doğru.
- **`-` öneki, K-167'deki `kadran-git` biçiminden farklı.** Depoda kural var
  (`TestUnitsDoNotHardRequireForeignPaths`): Kadran'ın yaratmadığı bir yol `-` ile isteğe bağlı
  olmalı. Uzak yedek seçimli bir birim ve resolved'sız bir sunucuda bugün çalışıyor olabilir.
  WSL'de (systemd 255) geçici birimle ölçüldü:

  | bağ | çıkış | birimin gördüğü |
  |---|---|---|
  | `-/yok/stub-resolv.conf:/etc/resolv.conf` | 0 | host'un çözücüsü (bağ atlandı) |
  | `/yok/stub-resolv.conf:/etc/resolv.conf` (öneksiz) | 226 (NAMESPACE) | birim başlamadı |
  | `-/run/systemd/resolve/stub-resolv.conf:/etc/resolv.conf` | 0 | `nameserver 127.0.0.53` |

  İki sunucuda kaynak var; davranış yukarıdaki C ve E vakalarıyla aynı.
- **Kurulum ön koşulu** (`offsite_cozucu_kotu`, `install.sh`'ın ön koşul bölümünde, hiçbir şey
  değişmeden önce): uzak yedek kuruluysa (`kadran-offsite.timer` ya da göç öncesi
  `panely-offsite.timer` var ve maskeli değil) ve resolved çalışıp stub 127.0.0.53 demiyorsa, birim
  host'un `resolv.conf`'unu görür. Orada loopback ya da link-local bir çözücü varsa (127.0.0.53
  dışında) kurulum durur ve iki çıkış söyler: resolved'ı aç ya da zamanlayıcıyı maskele.
  - Bu, her rclone ile zaten bozuk olan durum (beklenen, ölçülmedi): resolved yokken nss-resolve
    UNAVAIL döner ve glibc de `resolv.conf`'taki adrese gider.
  - Olağan bir çözücüyle çalışan resolved'sız kurulum durdurulmaz.
  - Seçimli birimler kurulumun sonunda güncellendiği için denetim oraya konmadı; orada durmak yarım
    kurulum bırakırdı.
  - 12 Kasım'da okunan değerlere göre iki sunucuda da denetim geçer: resolved active, stub
    127.0.0.53, uzak yedek zamanlayıcısı ikisinde de kurulu.
- **README:** kurulum bölümüne DNS notu.

**Sınama:**
- `TestOffsiteUploaderSeesTheStubResolver`: bağın tam satırı ve `After=`.
- `check-install-sh.sh`: 14 vaka; GCP ve Hetzner'in okunan dosyalarıyla, maskeli zamanlayıcı
  kontrol grubuyla. Ayrıca çağrının ön koşul bölümünde ve `die` ile durduğu denetleniyor.
- Mutasyon:
  - `mutate-units.sh` 4/4 yakalandı: bağ yok, öneksiz, GCP'nin `resolv.conf`'u, `After=` yok.
  - `mutate-install.sh` 9/9 yakalandı (WSL, root'suz). İlk koşuda var olan bir mutantın arama
    metni benim satırımla iki kez eşleşti (`-eq 1 ] || return 1`). Satır `= 1` yapıldı; tek
    eşleşme kuralı (K-127) bunu yakaladı.
- `systemd-analyze verify` (WSL): yeni birimde yönerge hatası yok, yalnız betik WSL'de yok.
  Kontrol: bağ yolu göreli yapılınca "path is not absolute, ignoring".

**Durum:** PR #37 → `3dda3f7`, main'de (17 Kasım). v0.13.0'da yayımlandı (18 Kasım). Canlıya sunucu yükseltmesiyle gider
(`secimli_guncelle` kurulu uzak yedek birimini yeniler); ayrı onay.

**Artık:** GCP'deki 3 Ekim prova artıkları (`olcum.conf` drop-in'i, `/srv/olcum-uzak`, yerel
`rclone.conf`) duruyor; dokunulmadı. 18 Kasım: kullanıcı onayıyla silindi, ayrıntı K-167 "Canlı"da.

## K-169 — Kadran Konsolu: masaüstünde CLI'ın komut diliyle alt panel (2026-11-18)

**İstek (kullanıcı, 18 Kasım):** masaüstüne terminal. Sunucuya ya da konteynere gerçek kabuk reddedildi
(`kadran-client` anahtarı `restrict`, kabuk açamaz). Kullanıcının itirazı: "Kadran açmazsa kabuğu havalı
olmuyor." Uzlaşma: terminal gibi görünen, içinde Kadran'ın kendi komut dilinin çalıştığı bir konsol.

**Karar:** tasarım `docs/specs/2026-11-18-kadran-konsolu-design.md` (`6a89b05`). Özet:
- Alt panel, Ctrl+` ile açılır **(kullanıcı)**. Komutlar CLI'ın aynısı, `kadran` öneki olmadan **(kullanıcı)**.
- CLI'ın komut kodu `internal/cli` paketine taşınır; masaüstü aynı kodu çalıştırır **(kullanıcı: yaklaşım 1)**.
- Komutlar altı sınıfta. Sınıfı olmayan komut konsolda çalışmaz:
  - okuma doğrudan çalışır;
  - değiştirme yerel onay kutusundan geçer;
  - tehlikeli komutta önce ad yazılır, sonra yerel kutu gelir;
  - root komutları için "konsolda yönetici komutları" ayarı açık olmalı, ardından ad yazılır, yerel kutu gelir ve yerel kayıt tutulur;
  - yasak sınıfındakiler reddedilir.
- Konsoldan çıkanlar **(kullanıcı, 19 Kasım)**:
  - `bootstrap`: masaüstü derlemesinde sunucu paketi özetleri yok;
  - `server add|rm|rename`;
  - `sidecar`;
  - `audit verify -anchors`.
- `totp enable` konsolda kalır. Sır, QR ve kurtarma kodları ayrı bir gizli çıktı kartında görünür; tampona,
  geçmişe ve kayda girmez **(kullanıcı, 19 Kasım)**.
- Root komutlarında ad yazmak dikkat adımıdır, güvenlik kapısı değil: kapı yerel onay kutusudur. Arayüze
  güvenilmez (K-165) **(kullanıcı onayladı, 19 Kasım)**.
- **K-165 istisnası:** köprüye satır çalıştıran yöntemler eklenir. Sınıflandırma ve onay Go'dadır; kapının
  arkasındaki her komut zaten tipli ve sunucuda sınırlı.
- Sunucu, protokol ve ayrıcalıklı yüzey değişmez.

**Bağımsız okuyucu denetimi (19 Kasım):** 7 soru çıktı; ikisi kullanıcıya soruldu, gerisi spec'te "benim
kararım" olarak işaretli. Spec'teki iki kod iddiası düzeltildi:
- "28 dosya, ~11 bin satır": test dışı 5.265 satırdı;
- "süreç geneline yalnız `main.go` dokunuyor": ortam değişkenleri ve kancasız `ssh` çağrıları da vardı.

**Durum:** PR #39 → `12141d5`, main'de (21 Kasım; CI 17/17 yeşil, üçüncü koşuda). Canlıda iki sunucuda denendi (aşağıda "Canlı"); deneme altı bulgu çıkardı, düzeltmesi ayrı PR. Sunucu, protokol (3) ve ayrıcalıklı yüzey değişmedi. Canlı düzeltmeleri PR #41 → `94391a4` (24 Kasım); R6 PR #42 → `c238d9a` (25 Kasım). #42'nin ilk koşusunda Güvenlik değişmezleri kırmızıydı; sebep #42 değil, Caddy'nin dolaylı bağımlılığı `go.opentelemetry.io/otel` v1.46.0'daki GO-2026-6974'tü (o gün main de kırmızıydı). PR #43 ile v1.47.0'a çıkıldı (`ef26999`). v0.14.0'da yayımlandı (25 Kasım; etiket `0bbdd30`, tam CI 18/18 yeşil, iki temiz kopyada `SHA256SUMS` aynı); masaüstü yine sürüm dosyalarında yok, kaynaktan derleniyor. Sunucuya yalnız `kadran-caddy` gider (sunucu yükseltmesi, canlı adım, ayrı onay). Caddy sıra düzeltmesi PR #44 → `e16e458` (28 Kasım), açılış iyileştirmesi ve konsol küçükleri PR #45 → `570c912` (8 Aralık, CI 18/18 yeşil); ikisi v0.15.0'da yayımlandı, sunucuda yalnız `kadrand` değişti. PR #46 → `c4a3940`, güvenlik yükseltmesi PR #48 → `d3ee276`, alarm uyandırması PR #47 → `b0cc7d4` (20 Aralık, CI yeşil); üçü v0.15.1'de yayımlandı (20 Aralık 02:44 TR; etiket `673fa51`, tam CI 18/18 yeşil, iki temiz derlemede `SHA256SUMS` aynı), sunucuda `kadran-caddy` de değişiyor. İki sunucu 22 Aralık'ta v0.15.1'e yükseltildi. Logo PR #49 → `b2a08fb`, paralel açılış PR #51 → `d50cbe1`, vite 8.3.8 (GHSA-p4f5-76q4-ffq7, yalnız masaüstünün derleme aracı) PR #52 → `0b9153e` (23 Aralık, CI yeşil); üçü v0.16.0'da yayımlandı (23 Aralık 23:03 TR; etiket `f6193bf`, tam CI 18/18 yeşil, iki temiz derlemede `SHA256SUMS` aynı). İki sunucu 23 Aralık'ta v0.16.0'a yükseltildi.

**Uygulama (20 Kasım):**

*Commit'ler (dal `kadran-konsolu`, taban `main` `6a89b05`):*
- `8114a2a`, `f09037b`: plan ve başlıkları.
- `aae5ee1`, `ec4dbaa`: CLI `internal/cli`'a taşındı; altın çıktılar (23 vaka, bayt bayt aynı).
- `f7983e3`: `cli.Env` kancaları (`Sensitive`, `Dial`, `Command`, ortam okumaları).
- `9ccc3e6`: komut sınıfları ve `Inspect`.
- `3b7c7b4`, `f02d744`: satır ayrıştırma, `Normalize`, `Redact`, geçmiş, yönetici ayarı ve kaydı; sunucu ipucu.
- `98641e6`: bağlantı önbelleği (`Conns`).
- `4cdbe21`, `14f95d8`: çalıştırıcı (kapı, onay, akış birleştirici); kutuda satırın tamamı.
- `120dcff`, `451ed43`: köprü yöntemleri ve güvenlik testleri.
- `6eeeeec`, `e68492c`: panel, kart, kısayollar; odak düzeltmesi.
- Bu görev (`update console smoke and docs`): duman testi, mutasyon betiği, belgeler.
- `update console final fixes`: son incelemenin düzeltmeleri (aşağıda, *Son inceleme düzeltmeleri*).

*Alınan kararlar (R1-R17, kısa):*
- R1: kanca çağrısı `env.Command(ctx, "ssh", args...)`; imza kaynağı Görev 2.
- R2: Cc/Cf denetimi `guard`'dan dışa açıldı, kopya yok.
- R3: `client.DialWithDialer` (testler ve duman ikilisi için); bufconn'lu gerçek gRPC bağlantısı gerekti.
- R4: `Command.Flags` elle yazılmaz, her yaprağın `FlagSet` kurucusundan türer.
- R5: model seçimi (güvenlik çekirdeği daha güçlü modelle).
- R6: `mutate-anchor.sh` ve `mutate-keys.sh` Windows'ta başlangıç durumunda da düşüyor; ölçümleri CI'a bırakıldı.
- R7: `deploy -h` gibi yardım bayrağı okuma sayılır; tek başına `-h` konsolun `help`'ine gider.
- R8: `kadran login -s <ad>` ipucu satırı konsolda olduğu gibi çalışır (dize sabiti, iki CLI testi biçimi sabitliyor).
- R9: `-env` değeri tam `***` olan (geçmişten geri çağrılmış) satır çalışmaz.
- R10: onay kutusu komut satırını hiç kesmez; kaçışlı satır 1024 UTF-16 birimini aşarsa kutu açılmaz, "CLI'da çalıştır" denir. Bedeli: 1024 üstü meşru satır konsolda çalışmaz.
- R11: `ErrAdminOff` bir `Run` dönüşü değil, akış reddi (stderr + `done` çıkış 1).
- R12: kutu ve CLI aynı `servers.json`'u okur (`servers.Store{}`).
- R13: Runner bilerek sunucusuz kipe sahip (`help`, `use`, `server list` sunucusuz çalışır).
- R14: `totp enable` kurtarma kodlarını en sonda basıp hemen bittiği için, komut 0 ile bitince gizli kart "Kaydettim" ya da panel kapanana kadar açık kalır; sıfır dışı çıkışta hemen kapanır. Spec güncellendi.
- R15: JetBrains Mono eklenmedi, paketli `--font-mono` (Geist Mono) kullanılıyor. Spec güncellendi.
- R16: konsol kutuları her komutta tek `BuildConsole` biçimini kullanır. Spec §5, GUI karşılığı olan komutlarda `confirm.Build` biçimini istiyordu; bayraklardan Spec/Update'i yeniden kurmak CLI'ın bayrak → istek çevirisini ikinci kez yazmak olurdu. Bedeli: aynı işlemin kutusu GUI'de ve konsolda farklı görünür. Spec güncellendi.
- R17: gizli kart onu üreten çalışmaya bağlıdır; kartı yalnız o çalışmanın sıfır dışı bitişi kapatır, sonraki bir komutun hatası kapatmaz. Kaydedilmemiş kart açıkken yeni satır çalışmaz; istem "Önce gizli kartı kapatın (Kaydettim)." der. Ctrl+` ve panelin kapanması çalışır (panel kapanınca kart da kapanır). Bedeli: kart kapanana kadar konsol bekler. Spec güncellendi.

*Duman testi (Görev 9):*
- Sahte kadrand `desktop/console_smoke.go`'da (`//go:build windows && smoke`), bufconn üstünde gerçek gRPC sunucusu. Dağıtılan ikilide karşılığı `console_release.go` (gerçek `DialWith`, gerçek `Host.Confirm`); smoke dosyası pakete girmez.
- Konsolun kutusu sahte Host'ta kaydedilir (`boxes` komutu). Duman bayrağı (Fixture) `fake@test`'te GUI kutularını atlar ama konsolu atlamaz; `deploy` senaryosu tam bir kutunun istendiğini kayıttan kanıtlar.
- Konsolun CLI'ı kayıtlı sunucuları yapılandırma dizininden okur: duman koşucusu `APPDATA`'yı geçici dizine çevirir, kullanıcının gerçek `servers.json`'una ve TOTP oturumlarına dokunulmaz.
- Senaryolar: `app list`; `deploy` (kutu sahte Host'ta, üç satır akar, son satır yeşil); `logs -f` ve Ctrl+C (done gelir, istem açılır); `key list` ayar kapalıyken reddedilir (kutu yok); `totp enable` (sunucu adı yazılır, sır yalnız kartta ve sayfanın görünen metninde kart dışında yok, komut 0 ile bitince kart ve kurtarma kodları duruyor, "Kaydettim"den sonra sır ve kodlar DOM'da hiç yok); 6.000 satırlık akış sonrası arabellek 5.000'i aşmıyor; 760x520'de taşma yok.
- Köprü yüzeyi listesi (`EXPECTED_BRIDGE`) konsol yöntemlerini içermiyordu; Görev 7'den beri duman testi bunun yüzünden düşerdi, düzeltildi.
- **Bulgu ve düzeltme:** 760x520'de gizli kart pencerenin üstüne taşıyordu (kartın üstü -99 px). Panelin üstünde kalan yere göre `max-height` verildi, kartın gövdesi kayıyor. Duman testi kartın pencerenin içinde olduğunu ve iki köşenin kartın kendisi olduğunu (hiçbir ata kırpmıyor) iki boyutta ve iki temada denetliyor.
- Temalar: koyu ve açık (cam teması K-163'te kaldırıldı); ekran görüntüleri her ikisinde.

*Son inceleme düzeltmeleri (20 Kasım, `update console final fixes`):*
- Gizli kart R17'ye göre çalışmasına bağlandı (`consoleSession.ts`: `cardRun`, `canRun`). Kart açıkken istem kilitli ve nedenini söylüyor; duman testi bunu ve "Kaydettim"den sonra istemin açıldığını denetliyor.
- `-build-arg` değerleri `-env` gibi arıtılıyor: kutuda ve geçmişte, Go'nun flag paketinin kabul ettiği dört yazımda, tekrarlı. R9 geçmişten gelen `***` değerini iki bayrakta da reddediyor; ret metni iki bayrağı da adlandırıyor.
- Tek kutu artık GUI ile konsol arasında da zorlanıyor. Her yerel kutu `host.Confirm`'deki beklemeyen kapıdan (`confirm.OneBox`) geçer; biri açıkken gelen ikinci istek kutu göstermeden `ErrBoxOpen` alır, köprü ve konsol bunu ret sayar. Eski iki kapı (`dialogOpen`, `confirmMu`) da duruyor.
- Konsol kutusunda sarılan alanın devam satırları dört boşlukla başlar (girinti dahil en çok 96 UTF-16 birimi); etki satırının etiketi var ("Effect:" / "Etki:"). `Server: staging` içeren bir değer 0. sütuna düşemez.
- `cli.Run` paniklese de root komutu yönetici kaydına çıkış 1 ile düşer (`launch`'ta `defer`; panik yine `guarded`'da yakalanır).
- Gerçek zincir testi (`desktop/internal/console/chain_test.go`): `Normalize` → `Inspect` → gerçek `cli.Run`, sahte Dial (bufconn) ve Command kancası, geçici yapılandırma dizininde `servers.json`. Yazılan `-s`, `deploy -h` ve onaylanan `deploy`'da CLI'ın bağlandığı hedef ve sunucuya giden istek kutuda gösterilenle aynı.
- Paket bütçesi 22 MB (aşağıda, Ölçümler).

*Mutasyon:* yeni `scripts/mutate-console.sh`, 12 mutant, hepsi yakalandı (Windows'ta 95 sn). Aşağıdaki iki listede 11 madde var ama 12 mutant: birleştirici maddesi iki mutanttır (sabit büyütüldü, kesme kaldırıldı). Son düzeltme dalgası 13. mutantı ekledi: `Redact` `-build-arg`'ı atlıyor (`maskedFlags`'tan çıkarılıyor). 13/13 yakalandı (Windows'ta 109 sn, duman mutantı dahil). `-env=` mutantının arama metni `Redact`'in yeni biçimine göre değişti.
- Sekiz mutant: bir yaprağın sınıfı okuma; `Redact`'te `=`'li biçim atlanıyor; yazılı ad `EqualFold`; `ErrAdminOff` denetimi yok; `Sensitive` Stdout'a bağlı; farklı `-s` kabul; `StrictHostKeyChecking` eklenmiyor; birleştirici sınırı kalktı (iki biçim: sabit büyütüldü, kesme kaldırıldı).
- Üç mutant: kutu satırı yine `safe()`'ten geçiyor; 1024 sınırı yok; duman bayrağı konsol kutusunu atlıyor (yalnız duman testi yakalar, Windows'ta koşar; başka yerde atlandığı yazılır).
- İlk koşuda iki mutant sorun çıkardı: sabit büyütme (testler sabiti kendisine göre ölçüyordu; `TestEventLimitIsThirtyTwoKiB` 32 KiB'ı sabitledi) ve `-s` mutantı derlenmedi (kullanılmayan değişken; mutant düzeltildi).
- Betik süre tablosuna ve `check-mutation-shard.sh` denetimine girdi (95 sn, yerel ölçüm; CI ölçümü yerini alır).

*Ölçümler (bu bilgisayar, duman ikilisi, cam kapalı, 5 sahte sunucu, Kadran süreci ve 7 WebView2 süreci, sahte sunucunun Node'u dışarıda; 60/75/90. saniye):*
- **Konsol açık, 5.000 satır dolu** (`logs -tail 6000` ile dolduruldu, panel 5.000 satırda kaldı): özel bellek 283,3 / 284,1 / 284,7 MB (bütçe ≤ 300 ✓). Kadran'ın kendi süreci 67 MB. Özel çalışma kümesi 143-144 MB.
- Aynı sunucu ekranı, konsol hiç açılmadan: 256,6 / 254,7 / 255,4 MB (özel çalışma kümesi 118 MB). Yani konsol ve 5.000 satır yaklaşık +29 MB ekliyor.
- Sunucu listesi ekranı (7 Kasım ölçümünün durumu): 261,1 / 259,7 / 260,9 MB. 7 Kasım'da aynı durum 280,0 / 278,7 / 279,0 idi; sayılar makine durumuna bağlı kayıyor, karşılaştırma aynı gün aynı düzenekle yapılan satırlar arasında anlamlı.
- Ölçüm betiği depoda değil; yöntem: Kadran sürecinden inen tüm alt süreçlerin `PrivateMemorySize64` toplamı (Node hariç), ayrıca `Win32_PerfFormattedData_PerfProc_Process.WorkingSetPrivate`.
- **Paket bütçesi 22 MB: kullanıcı 20 Kasım'da yükseltti ("22 MB olsun"; `desktop/scripts/dist.ts` `MAX_BYTES = 22_000_000`).** Görev 9 ölçümünde `desktop/dist/Kadran.exe` 20.012.544 bayttı: eski ≤ 20.000.000 bütçesini 12.544 bayt aşıyordu, yeni bütçenin içinde. Son düzeltme dalgasından sonra 20.019.200 bayt (commit öncesi çalışma ağacından `npm run dist`). Önceki ölçüm 18,6 MB (18 Kasım derlemesi 18.747.392 bayt); artışın sebebi Görev 1-8 (CLI'ın tamamı artık masaüstü ikilisinde); smoke dosyaları pakete girmiyor.

*Doğrulama:* `npm run e2e` geçti; `mutate-console.sh` 12/12; `check-mutation-shard.sh` yeşil; masaüstünde `go test -race ./...`, `npm test`, `npm run typecheck`, `go build -tags desktop,production .` temiz.
Son düzeltme dalgasında yeniden: kökte ve masaüstünde `go build`, `go vet`, `golangci-lint` (0), `go test -race`; `cli-golden.sh check` (23 koşu); `npm test` (235), `typecheck`, `build`, `e2e`; `mutate-console.sh` 13/13; `check-mutation-shard.sh` yeşil; `npm run dist` 22 MB bütçesinin içinde.

*Son incelemeye açık kalan küçükler (ertelenenler):*
- Görev 1: `cmd/kadran` yolunu anan üç yorum (`fixtures-shape.test.ts`, `types.ts`, README) son düzeltme dalgasında `internal/cli`'a çevrildi (kapandı); `cli-golden.sh` yorumları ASCII.
- Görev 2: `run.go` yorumları ASCII; `printEnrollment`'ta `c.sensitive()` 8 kez; `TestGetenvHook` dönen değeri sınamıyor; `env_test` QR bloğunu donduruyor.
- Görev 3: `tree()` ~75 satırlık veri tablosu; `isNoTarget` her çağrıda ağacı kuruyor; `help -s x` davranışı doğrulanmadı; `dispatchedLeaves` elle tutuluyor; bayraksız yapraklar `-x`'i reddediyor (kapalı yönde).
- Görev 4: `Redact`, `ParseLine`'ın tersi değil (tırnaklı `a|b` gibi sözcükler geçmişten geri çağrılınca reddedilir); `Normalize`'ın `--`'u bilmemesi KAPANDI: Görev 6 `--` içeren satırı reddediyor (`gate.go`, `ErrDashDash`); `history.read()` her okuma hatasını boş sayıyor (geçici G/Ç hatasından sonra `Append` geçmişi ezebilir); `console-admin.log` zaten varsa 0600'e çekilmiyor; `redact_test`'in sızıntı denetimi zayıf (asıl korumayı tam dize iddiası yapıyor).
- Görev 5: ping hatası iptal edilmiş bağlamdan gelse de sağlam bağlantı düşüyor; anahtar ham hedef (`user@h` ile `user@h:22` iki bağlantı); `desktop/go.mod`'da grpc ve protobuf hâlâ `// indirect` (smoke dosyası artık doğrudan kullanıyor; `go mod tidy` ayrı karar); ilk ping hatası yutuluyor; yeniden bağlanma testi eski sahibin kapandığını doğrulamıyor.
- Görev 6: root kutusunda `-sudo` gösterimi kullanıcının `-sudo=false`'ından farklı olabilir; `done` sonrası geç yazma; Shutdown zaman aşımında root komutu yönetici kaydına düşmüyor (`cli.Run` paniği son düzeltme dalgasında kapandı); Shutdown zaman aşımında `Conns` çalışan komutun altında kapanıyor; `SetAdmin` kutusu açıkken iptal edilen çalışma yine kutu gösterebilir; `=`'sız `-env` değeri flag hata mesajıyla arıtılmadan akışa düşüyor; `Emit` birleştirici kilidi tutulurken çağrılıyor; geçmiş anahtarı ham sunucu adı; gerçek `cli.Run` ile entegrasyon testi son düzeltme dalgasında eklendi (kapandı); sarılan satırın devamının `Server:` gibi okunması kapandı (dört boşluklu girinti, etiketli etki satırı); Windows kutusunun ~11 satırla görünümü gerçek pencerede bakılmadı.
- Görev 7: iki ayrı tek-kutu kapısının açığı kapandı (ortak kapı `host.Confirm`'de, `confirm.OneBox`); test `Emit`'i engelleyen gönderim yapıyor; `bridge.ts` `subscribeConsole` çalışma zamanı yoksa sessiz; `Input/Cancel/Complete/SetAdmin` nil yolları testsiz; `listApps` testsiz; `bridge.ts` olay tipleri `runner.go`'dan elle kopya; Tab, erişilemeyen sunucuda `Conns.mu`'yu ~5 sn tutuyor.
- Görev 8: `begin()`'in yeni sırrı kaydedilmemiş eski kartın altına eklemesi kapandı (R17: kart açıkken yeni satır çalışmaz); yazılan satır `-env` değeriyle ekrandaki tamponda (geçmiş arıtılmış); istem cevabı `type=text` (TOTP kodu yazılırken ekranda); `isRootLine` Go sınıflandırıcısının kopyası (yalnız renk); `App.tsx` girinti, "varsayılana dön" konsol yüksekliğini de sıfırlıyor, `useConsole` bağlantısı ve odak için bileşen testi yok; `done` exit 0 sonrası odak "Kaydettim"den istem kutusuna kayabilir.
- Görev 9: 760x520'de kart gövdesi kayıyor (QR ve kurtarma kodları aşağıda, kullanıcı kaydırmalı) ve yatay kaydırma çubuğu görünüyor; duman mutantı yalnız Windows'ta koşar, Linux CI'da atlanır; Windows kutusunun gerçek pencerede görünümü hâlâ duman dışında.

**PR ve CI (21 Kasım):**
- İlk koşu: Masaüstü (windows) düştü. golangci-lint `smoke` etiketiyle de koşuyor; duman dosyasındaki sahte TOTP sırrını G101 saydı. Yerelde lint etiketsiz koşulduğu için görülmemişti. `//nolint:gosec` satırı (`718f72f`).
- İkinci koşu: dört mutasyon parçası düştü. Sekiz mutant "uygulanamadı" çıktı: Görev 2-9'daki kod değişiklikleri betiklerin iğnelerini kaydırmıştı (keys, domaincheck, desktop, totp, servers). R18'in bedeli tam bu; yerelde seri koşu yapılsaydı önceden görülürdü. İğneler yeni koda yöneltildi, hepsi yakalanıyor. Windows duman testinde kasıtlı `verifyfail` adımının 9 sn'lik bildirimi konsol düğmesini örtüyordu; yolculuk bildirimi doğrulayıp kapatıyor (`7bb2db9`).
- Üçüncü koşu 17/17 yeşil (Windows kurulum mutasyonu atlandı, betik değişmedi). Squash: `12141d5` `update kadran console`. `kadran-konsolu` dalı yerelde ve uzakta silindi.

**Canlı (21 Kasım, saatler TR, masaüstü main'den derlendi: v0.13.0-4-g12141d5, 20.019.200 bayt):**
- Oturum açma terminalden yapıldı (`kadran login -s hetzner`, sonra `-s gcp`): konsol, oturumu düşen sunucuda açılmıyor (Bulgu 1).
- Hetzner (16:27-18:03):
  - `app list`: 4 uygulama.
  - `deploy ozel-deneme`: kutu doğru (sunucu, tam satır, etki; varsayılan düğme Vazgeç); Run → derleme konsola aktı, r3 canlı.
  - `logs -f ozel-deneme` + Ctrl+C: akış durdu, istem açıldı.
  - `rollback ozel-deneme`: ad istendi, kutu, Run → r3 → r2. Yazılan ad ekrana yansımadı.
  - `domain check` (portfolio alan adı): DNS, 80, 443, HTTP 308, sertifika tamam; çalışırken ayrı konsol penceresi açılmadı.
  - Yönetici ayarı Ayarlar'dan açıldı (kutu onaylı). `key list`: istem kırmızı `hetzner #`, ad, kutu, Run → 2 anahtar. `console-admin.log`'a bir satır (sunucu, komut, exit 0, 2,2 sn).
- GCP (18:02-18:29): `app list` (3 uygulama), `deploy ozel-deneme` (r3 canlı), `logs -f` + Ctrl+C, `rollback ozel-deneme` (r3 → r2), `key list` (sudo yolu, 1 anahtar; kayıtta ikinci satır, 3,4 sn).
- Hiçbir değiştiren ya da tehlikeli komut kutusuz çalışmadı. GCP'deki rollback'te kutu görünmedi; Kadran öne gelince kutu da geldi ve kullanıcı Run'a bastı (kullanıcı doğruladı).

**Canlıda bulunanlar (düzeltme ayrı PR):**
1. Konsol yalnız bağlantısı kurulmuş sunucunun sayfasında, alt çubuktan açılıyor. Sunucular ve Uygulamalar listesinde Ctrl+` bir şey yapmıyor; oturumu düşen sunucuda panel yok, bu yüzden `login` konsoldan yapılamıyor. Spec'in Review Focus 3'ü (CLI ipucunu konsola yapıştırmak) canlıda bu yüzden çalışmıyor.
2. Komut bitince renk, bitiş satırı yerine çıktının son satırına uygulanıyor (`app list`'in son uygulaması, `logs`'un son satırı yeşil).
3. Üst çubuktaki sunucu rozeti "Healthy" ile "Attention required" arasında gidip geliyor; aynı anda Alarmlar sayfası "No active alarm conditions" diyor. Bilinen açılış alarmı (`proxy_unreconciled`) ya da rozetin kaynağıyla ilgili olabilir, incelenecek.
4. Onay kutusunda etki satırı Windows tarafından yeniden kaydırılıyor, kutu dağınık görünüyor (TaskDialog genişlik vermiyor).
5. Kadran öndeki pencere değilken onay kutusu öne gelmiyor; kullanıcı kutuyu bulamıyor, komut "running"de bekliyor. Güvenlik açığı değil (kutu yine şart), kullanılabilirlik hatası.
6. Bellek: 18:30'da Kadran + 12 WebView2 alt süreci 411,9 MB özel bellek (Kadran'ın kendisi 65,4 MB). Bütçe (≤ 300 MB) duman ikilisiyle, cam kapalı, 5 sahte sunucu, açılıştan 60-90 sn sonra ölçülüyor; bu ölçüm gerçek uygulamada, cam açık, iki gerçek sunucu, ~2 saat açık ve çok komut sonrası. Koşullar aynı değil: önce bütçenin koşulunda yeniden ölçülecek, sonra uzun süre açık kalmada büyüme (sızıntı) aranacak.

**Bellek büyümesi (Görev 5, 21 Kasım):**
- Yöntem: `node desktop/scripts/measure-memory.mjs <idle|console-load|navigate-load>`. Duman ikilisi (cam kapalı, 5 sahte sunucu), Kadran + tüm WebView2 alt süreçlerinin `PrivateMemorySize64` toplamı (MB). Pay ayrımı `--type=gpu-process` ve `--type=renderer` komut satırı bayraklarıyla; "diğer" (yardımcı süreçler) sabit ~60-65 MB. Her mod iki kez, tek tek koşuldu; ortalamalar kullanıldı (R4).
  - `idle`: konsol açık, 5.000 satır, 60/75/90. sn.
  - `console-load`: konsol açık; açılıştan 60 sn sonra başlangıç okuması; 200 `app list` (14 sn) + 300 sn `logs -f` (sahte akış, 120 ms'de bir satır) + Ctrl+C; 60 sn boşta; bitiş okuması.
  - `navigate-load`: konsol hiç açılmadı; aynı başlangıç; 200 gezinme tıklaması + 300 sn sürekli gezinme (sunucu alt menüsü, sol menü, Ayarlar, sunucu kartına dönüş; tıklamalar arası ~60-160 ms); 60 sn boşta; bitiş okuması.
- `idle` (bütçe ≤ 300 MB): koşu 1: 282,1 / 283,8 / 283,8; koşu 2: 286,7 / 281,9 / 283,4. Ortalama 283,6, en yüksek 286,7: bütçe içinde. Açılış payı: GPU ~97, sayfa 55-60, Kadran 65,7.
- `console-load` (toplam; GPU; sayfa):
  - Koşu 1: başlangıç 257,1 (92,7; 40,9) → yük sonu en yüksek 401,7 → bitiş 382,3 (104,5; 145,2). Büyüme +125,2 (GPU +11,8; sayfa +104,3; Kadran +10,5).
  - Koşu 2: başlangıç 254,1 (94,5; 38,8) → en yüksek 409,5 → bitiş 390,0 (106,5; 155,5). Büyüme +135,9 (GPU +12,0; sayfa +116,7; Kadran +8,6).
  - Ortalama: başlangıç 255,6, bitiş 386,2, büyüme +130,6 (GPU +11,9; sayfa +110,5). Sayfa payı 60 sn boştayken geri verilmedi.
- `navigate-load`:
  - Koşu 1: başlangıç 256,4 (93,7; 39,3) → en yüksek 718,2 (yük sonu 716,9) → bitiş 460,6 (197,2; 135,2). Büyüme +204,2 (GPU +103,5; sayfa +95,9; Kadran +6,1).
  - Koşu 2: başlangıç 263,8 (95,9; 40,6) → en yüksek 810,3 (yük sonu 773,7) → bitiş 415,5 (168,6; 114,9). Büyüme +151,7 (GPU +72,7; sayfa +74,3; Kadran +4,6).
  - Ortalama: başlangıç 260,1, bitiş 438,1, büyüme +178,0 (GPU +88,1; sayfa +85,1). Bitişte hâlâ yüksek ama en yüksekten (718-810) belirgin düştü.
- Karar kuralı: `console-load` büyümesi (130,6) `navigate-load` büyümesinden (178,0) 47,4 MB DAHA AZ; 30 MB'tan fazla olması gerekirdi. Sonuç: R4 eşiği sağlanmadı (konsol −47,4 MB); ancak yükler eşit yoğunlukta değil (gezinme ~10 tıklama/sn, konsol ~8 satır/sn) ve konsol tek başına 60 sn boştan sonra ~+130 MB tutuyor (canlıdaki 2 saatlik toplam büyümeyle aynı büyüklük); konsolu kaynak olarak dışlamak kanıtlanmadı. Genel arayüz / WebView2 de büyütüyor (özellikle GPU). Kod değişikliği yok.
- AÇIK İŞ: konsolla en az 30 dk, gerçekçi hızda bir ölçüm; ayrıca tutulan sayfa belleğinin hiç bırakılıp bırakılmadığının bakılması.
- Bırakılmayan bellek (sonucu zayıflatır): yükten sonra 60 sn boşta gezinme tepeden düştü (toplam 718-810 → 415-460, sayfa 290-307 → 115-135); konsol neredeyse hiç düşmedi (402-410 → 382-390, sayfa 145-155 değişmedi). Gezinmenin bitiş okuması (t≈441 sn) tepeden belirgin düşmüş ama düşüşün bitip bitmediği bilinmiyor (sonrasında okuma yok); bu yüzden büyüme karşılaştırması bir geçici durumu (gezinme) bir platoyla (konsol) karıştırıyor olabilir. Konsolun sayfa payı artıyordu: konsol-1'de sayfa 99 → 115 → 87 → 109 → 145 (300 sn'de hâlâ yükseliyor). Açıklama YOK: boştaki 5.000 satırlık tampon sayfayı 55-60 MB'ta tuttuğundan satır sayısı bunu açıklamıyor; 5 dakikanın ötesi denenmedi.
- Diğer gözlemler: canlıdaki büyüme GPU ağırlıklı (113 → 209); GPU payı yalnız gezinmeyle büyüdü (+73...+104), konsol yükünde GPU +12. Gezinme yükü insan hızının çok üstünde, mutlak sayılar canlıdaki 2 saatin ölçeği değil. İki koşu arası fark büyük (gezinmede 204 / 152); N=2.
- Ölçüm tuzağı: ilk `navigate-load` koşu 2'sinde örnekleyici 25 süreç saydı (toplam 1.229 MB): öksüz WebView2 süreçleri, adı yeniden verilmiş köke bağlı görünüyordu (PID yeniden kullanımı). Koşu atıldı; örnekleyici çocuğun ebeveyninden sonra doğmuş olmasını şart koştu ve koşu yenilendi (yeni koşuda 7 süreç).

**Canlı düzeltmeleri (22 Kasım, dal konsol-canli):**
- Bulgu 1 (konsol yalnız bağlı sunucu sayfasında; oturumu düşen sunucuda `login` yapılamıyor): `8f5c059`. R20: panel her ekranın altında; konsolun seçili sunucusu GUI'nin bağlı sunucusundan ayrı tutulur; bağlantı kurulamayan sunucu da `use` ile seçilebilir, böylece `login` konsoldan yapılır. Duman senaryosu `console login without session`. Canlı (22 Kas, Hetzner): konsolda `logout` → GUI son okumayı alamadı; `login` → kod istemi gizli girdiyle, "signed in until …", GUI kendiliğinden yeniden bağlandı (canlı ölçüm döndü); yankı satırında yalnız `login` görünür.
- Bulgu 2 (renk son çıktı satırına düşüyor): `559f90f` ve `940591e`. R19: bitiş işareti komutun yankı satırında; çıktı satırları hiçbir zaman boyanmaz. İşaret çizimde `exit` alanından üretilir. `940591e`: Ctrl+L sonrası bayat yankı satırı bitiş işaretini çıktı satırına düşürüyordu; tampon temizlenince yankı bağı da sıfırlanır.
- Bulgu 3 (rozet Healthy/Attention arasında gidip geliyor): `ec649e2`. Rozetin nedeni artık görünür. Kök neden DÜZELTİLMEDİ (R6 aşağıda).
- Bulgu 4 ve 5 (onay kutusu genişliği; arka plandayken öne gelmemesi): `61c3b03`. Kutu genişliği 320 birimde sabit; canlıda (%150 ölçek) 96 birimlik boşluksuz satır Windows tarafından sonu "…" ile kısaltıldı (~55 geniş harf sığdı) → boşluksuz koşular artık kutuda en çok 32 UTF-16 birimlik parçalara bölünüyor (`maxWordUnits`). Canlı yeniden deneme (22 Kas, %150, Hetzner, Cancel): 96 W'lik `-domain=` dört satıra bölündü, "…" yok; 24 tane U+FDFD + `evil.example.com` de tam göründü (kutu yazı tipi bu glifi dar çiziyor). Sınır UTF-16 birimi sayar, çizilen genişliği değil; %100 canlıda denenmedi (kutu ve harf birlikte ölçeklendiği için aynı sonuç beklenir, ölçülmedi). Bulgu 5: Kadran öndeki pencere değilse pencere öne gelir ya da görev çubuğunda yanıp söner. Canlı (22 Kas, GCP `rollback`, Cancel): kutu Kadran'ın önünde açıldı, odak kutuda (eski bulgu düzeldi). Komuttan hemen sonra Alt+Tab ile başka uygulamaya geçilince kutu o uygulamanın arkasında kaldı ve görev çubuğunda yanıp sönme görülmedi; kutunun Alt+Tab'dan önce mi sonra mı açıldığı ayırt edilemedi → DOĞRULANMADI, açık iş. Kök neden: yalnız sahip pencere öne alınıyordu, kutunun kendi penceresi hiç alınmıyordu; başka süreç öndeyken oluşan kutu etkinleşmeden onun arkasında kalıyordu. Düzeltme: TaskDialog geri çağırması (`pfCallback`) `TDN_CREATED`'de kutuyu z-sırasının en üstüne BİR kez çıkarır (TOPMOST, hemen NOTOPMOST; kalıcı sabitlenmez), `SetForeground` ister, ön plan yine kutu değilse sahibi (yoksa kutuyu) görev çubuğunda yanıp söndürür; düğmelere ve varsayılana dokunmaz, her bildirimde S_OK döner. Canlı yeniden deneme bekliyor. Kutu yine tek ve varsayılanı Vazgeç; güvenlik kararı Go'da kalır, düzeltme kutuyu atlatan yol açmaz. Düzeltmeyle yeniden deneme (23 Kas, `335698e`, GCP `rollback`, Cancel): Alt+Tab'dan sonra kutu yine Notepad'in arkasında, yanıp sönme görülmedi; kutunun Alt+Tab'dan önce açılıp açılmadığı yine ayırt edilemedi → hâlâ DOĞRULANMADI (zamanlamayı kaydeden bir deneme gerekiyor). Zamanlamalı deneme (24 Kas, main `94391a4`, geçici test kodu, commit edilmedi): ısınma kutusuyla yeni işlemin ilk-pencere hakkı tüketildi, kullanıcı girişi başka uygulamaya verildi, sonra `Confirm` çağrıldı; z-sırası GetTopWindow/GW_HWNDNEXT ile ölçüldü. DÜZELTMEYLE: TDN_CREATED anında öndeki Notepad, kutu onun ARKASINDA; SetTopmost→ClearTopmost sonrası kutu ÖNDE (1, 6, 21. sn), SetForegroundWindow=false (ön plan kilidi) → Flash çağrıldı. DÜZELTMESİZ (kontrol): öndeki uygulama ChatGPT, kutu 1, 6, 21. sn boyunca ARKADA kaldı. → GEÇTİ: kutu başka uygulama öndeyken de öne geliyor, odak alamıyor ama görev çubuğunda yanıp sönüyor. Sahipli (Kadran penceresine bağlı) yol bu denemede yok (owner=0).
- Bulgu 6 (bellek): `caa904c` ve `b0bf1cf`. Ölçüldü, sonuç ve AÇIK İŞ yukarıdaki "Bellek büyümesi" bloğunda; burada tekrarlanmıyor.
- R6 (Bulgu 3 kök nedeni, canlı denemede ayrılır): rozetin nedeni, Status ekranındaki son doğrulama yaşı ve o anda görünen connect_failed/verify_failed bildirimi okunur. Yaş eskiyse karar kullanıcıya kalır: süresi dolma ile "attention" (bugünkü) mi, periyodik yeniden doğrulama mı. Yaş tazeyse ve durum başarısızsa yoklama zaman aşımı/geri çekilme incelenir. Kanıt olmadan davranış değişmez; bedeli: titreme bu PR'da kalabilir, ayrı küçük düzeltmeyle kapanır.
- R6 sonucu (24 Kas, dal `rozet-oturum`): iki ayrı şey çıktı. (a) Gidip gelme: zincir doğrulaması yalnız bağlanırken ve elle çalışıyor; 30 sn'lik sayaç son doğrulama 5 dk'yı geçince rozeti Attention'a düşürüyor (neden: "stale"), yeniden bağlanma düzeltiyor. Karar (kullanıcı bana bıraktı): süresi dolunca Attention KALIR, periyodik yeniden doğrulama YOK — gerekçe: sunucuya ek yük ve karmaşıklık yok; bedeli: boşta duran sağlıklı sunucu son doğrulamadan 5 dk sonra Verify'a basılana dek Attention gösterir. İtiraz gelirse periyodik doğrulama o zaman açılır. (b) Çıkıştan sonra Healthy kalması HATA: TOTP açıkken status da oturum ister (yalnız Ping ve Login muaf, internal/api/session.go), ama rozetin bayatlığı yalnız Durum ekranının yenilemesinden geliyordu (canlı yenileme varsayılan kapalı). Filo yoklaması (useFleet) etkin sunucunun status'unu 15/60 sn'de okuyup düştüğünü görüyor ama rozete iletmiyordu. Düzeltme: lib/fleet-follow.ts + hooks/useFleetFollow.ts — etkin sunucunun filo kartı düşünce ya da düzelince status BİR kez yenilenir (tek uçuşlu); bayatlığın tek kaynağı yine useServer. Gecikme en çok filo aralığı (sunucu sayfasında 60 sn). Testler: test/fleet-follow.test.ts (6), smoke `fake@flaky3` (Durum ekranı dışında, yenileme yokken rozet Attention'a düşer), mutate-desktop.sh'e üç mutant.

**Canlı (v0.14.0 yükseltmesi, 25 Kasım, onaylı):** iki sunucu da boş dizinden v0.14.0 istemcisiyle `bootstrap` edildi; paket yayından indirildi ve özeti istemcideki gömülü özetle eşleşti. Kod olarak değişen tek sunucu ikilisi `kadran-caddy` (GO-2026-6974), bu yüzden ters vekil yeniden başladı. Kesinti iki noktadan 0,5 sn arayla yoklanarak ölçüldü; hatalar yalnız bağlantı reddi (000), 5xx yok.
- Hetzner (`bootstrap root@`): 99 sn, çıkış 0, 28 ✓, 0 uyarı. Caddy 23:29:42.43 UTC durdu, `kadrand` rotaları (pfprobe, portfolio, web; öncekiyle aynı) 23:29:45.62'de yükledi → ~3 sn. Yoklama: PC 2, GCP 8 başarısız istek, hepsi bu aralıkta.
- GCP (`bootstrap -s gcp`, sudo): 55 sn, çıkış 0, 28 ✓, 0 uyarı. Caddy 23:42:21.17 durdu ve 0,25 sn'de kalktı, ama rotalar (`hello`; öncekiyle aynı) ancak 23:42:28.97'de yüklendi → ~7,5 sn. Yoklama: PC 2, Hetzner 12 başarısız istek, hepsi bu aralıkta. Fark Caddy'de değil, `kadrand`'ın yeniden başlayıp rotaları yüklemesinde (e2-micro); açık iş: rotaları boş Caddy'ye daha erken yüklemek ya da Caddy'yi `kadrand`'la aynı anda yeniden başlatmak (ölçülmedi).
- Kök neden (aynı gün, systemd günlüğünden): Caddy değişince `ters_vekil_baslat` `kadrand`'ı durdurup Caddy'yi rotasız açıyordu, ama bu işlev "Reverse proxy" adımında koşuyordu; `kadrand` ise "Services" adımında kalkıyordu. Arada GCP'de SSH yapılandırması (~1,1 sn), git aracının yeniden başlaması (~1,8 sn), executor'ın yeniden başlaması (~1,5 sn) ve `kadrand`'ın açılışı (~2,9 sn) vardı → 7,8 sn; Hetzner'de aynı adımlar 3,2 sn. Düzeltme (dal `caddy-restart-order`): taze kurulum ve yükseltmede hazırlık (K-050 modül denetimi, birimler) yerinde kaldı, `ters_vekil_baslat` executor'dan sonra, `kadrand`'dan hemen önceye taşındı. Güvenlik sırası değişmedi (önce `kadrand` durur, sonra ham yönetim soketi yeniden açılır). Göç yolu (K-136) zaten bu sıradaydı. `scripts/check-install-order.sh` sırayı ve aradaki satırların boşluğunu denetliyor; `mutate-install.sh`'e üç mutant (eski erken sıra, araya executor, `kadrand`'dan sonra), üçü de yakalandı. Beklenen kesinti yalnız Caddy + aracı + `kadrand` açılışı (GCP ~3 sn); canlıda ölçülmedi, bir sonraki sürümün sunucu yükseltmesinde ölçülecek. Taşınan işlev aracı/Caddy kullanıcılarını, tmpfiles dizinlerini ve aracı soketini de kuruyor; taze kurulumda bunlar artık executor ve git aracı başladıktan sonra oluşuyor. Denetlendi: `kadran-exec.service` ve `kadran-git*` birimlerinde bu kullanıcılara ya da `/run/kadran-caddy`, `/run/kadran-proxy` yollarına bağ yok (git aracının `InaccessiblePaths=-/var/lib/kadran-caddy`'si `-` önekli), executor ve git aracı kodu da onları anmıyor; `kadrand` (`InaccessiblePaths=/run/kadran-caddy`, `Requires=kadran-proxy.socket`) yine onlardan sonra başlıyor. CI'da taze sunucuya uçtan uca kurulum yok; taze kurulum canlıda ayrıca denenmedi. `kadran-caddy`'nin `kadran` grubunda olmadığı denetimi `vekil_grup_denetimi` işlevine alındı ve iki yerden koşuyor: hazırlıkta (yükseltmede hiçbir şey değişmeden düşer; taze kurulumda kullanıcı henüz yok, `id` boş döner) ve başlatmada useradd'dan sonra, Caddy yeniden başlamadan önce (göçte kullanıcı hazırlıktan SONRA `goc_vekil` ile yeniden adlandırılıyor; yalnız hazırlıkta kalsaydı göçte denetim boşa düşerdi — otomatik güvenlik incelemesi yakaladı). Sıra denetimi ve iki mutant (biri her yerden sökülmüş), ikisi de yakalandı. Ayrı, önceden var olan not: kurulum sonrası 11. denetim `setpriv --clear-groups` ile koştuğu için ek grup üyeliğini göremez; bu dalda dokunulmadı.
- İki sunucuda da konteynerler, iki `authorized_keys` özeti ve `allow-repo` drop-in'i önce/sonra aynı; başarısız birim 0. GCP'de `/var/run/reboot-required` yükseltmeden önce de vardı; dokunulmadı.
- GCP yeniden başlatması (28 Kasım, onaylı): 23 Kasım'da kurulan çekirdek (6.12.117 → 6.12.118) için `sudo systemctl reboot`, 14:05:13 UTC. İlk başarısız istek 14:05:19,6, son 14:06:36,6 → kesinti ~77 sn (bu aralıkta PC 23, Hetzner 85 başarısız istek, hepsi 000). Sonraki 8 dakikada PC'de 9 dağınık 3 sn zaman aşımı daha var, Hetzner'de hiç yok → PC'nin hattı, sunucu değil. Açılış: sistem 14:05:49, Caddy 14:06:14, Docker 14:06:24,7, `kadrand` 14:06:26,2. `kadrand` açılışta `proxy_unreconciled` alarmı açtı: `hello`'nun etkin sürümünün (r7) konteyneri durmuştu, çünkü konteynerlerin yeniden başlatma politikası bilerek `no` (`internal/dockerdrv/container.go`; kararı sağlık denetçisi verir). Denetçi (2 sn aralık, eşik 3) konteyneri 14:06:34'te başlattı, alarm 14:06:36,8'de kapandı, trafik 14:06:37'de döndü. Yani kesintinin ~12 sn'si Docker kalktıktan sonra denetçinin eşiğini beklemek; açık iş: `kadrand` açılışta etkin sürümün durmuş konteynerlerini eşiği beklemeden başlatsın (ölçülmedi). Düzeltme (dal `startup-heal`): gözetmen `Run`'da ilk uykudan ÖNCE bir açılış turu (`StartupCycle`) koşuyor, eşik 1; normal turlar eşik 3'te kaldı. Eski "önce bekle" gerekçesi ("konteynerler açılışta zaten kalkıyor") politika `no` iken doğru değildi. Çalışan ama henüz hazır olmayan konteyner (kadrand bir dağıtım ortasında yeniden başladıysa) yeniden kurulmuyor: `StartReplica` çalışana dokunmuyor, kısa kapı bekliyor; bedeli bir denetim kaydı. Başarısız açılış iyileştirmesi geri çekilmeyi ilerletiyor. READY'den önce koşmuyor (gözetmen goroutine'inde), yani açılış süresi ve yükseltmedeki rota boşluğu değişmedi. Testler: dört yeni (açılışta hemen, sağlıklıya dokunmuyor, başarısızlık geri çekiliyor, Run ilk uykudan önce koşuyor); `mutate-supervisor.sh`'e üç mutant, üçü de yakalandı. Uygulamalar sırayla iyileşiyor: GCP'de `hello` başlatmadan hazıra ~3 sn sürdü, ama kısa kapının üst sınırı 15 sn; hiç hazır olmayan bir uygulama sıradakileri 15 sn'ye kadar bekletebilir (paralel yapılmadı, inceleme bulgusu). Kadrand tek başına yeniden başladığında tek bir başarısız yoklama da hemen iyileştirme demek; bedeli fazladan bir uzlaştırma ve iki denetim kaydı, çalışan konteynere dokunulmuyor. `proxy_unreconciled` alarmı açılışta yine açılıp iyileştirmenin uzlaştırmasından sonra izleyicinin ilk turunda kapanıyor; dokunulmadı.
- Konsol küçükleri (aynı dal): onay kutusunun geri çağırması bildirim kodunu `uint32(msg)` ile karşılaştırıyor (UINT; x64'te yazmacın üst yarısı tanımsız, eskiden tam `uintptr` karşılaştırılıyordu, canlıda görülmedi). `HWND_TOPMOST`/`HWND_NOTOPMOST` adlı sabitler oldu ve testte -1/-2 olarak denetleniyor. İki yeni test, `mutate-console.sh`'e iki Windows mutantı.
- Hetzner v0.15.0 yükseltmesi (8 Aralık 02:07 TR, otonom gece işi, kullanıcı onaylı): 30 sn, çıkış 0, 28 ✓; `kadran-caddy` değişmediği için ters vekil yeniden başlamadı. Kurulum kadrand'ı iki kez başlattı (yeniden başlatma, 0,2 sn sonra sonrası denetimlerinden biri durdurup açtı; önceden de böyle). İlk sürecin açılış turu durdurulurken `Check` bağlam iptaliyle düştü ve eşik 1 olduğu için "app unhealthy" yazıldı (denetim kaydı da iptalle yazılamadı). Düzeltme (dal `startup-cancel`): `visit` iptal edilmiş bağlamda ölçümü saymıyor; test ve bir mutant, yakalandı. PR #46 → `c4a3940` (CI yeşil); yayınlanmadı (yalnız günlük gürültüsü). Yoklama (PC 1250 + GCP 938 istek, 10 dk): 0 hata.
- GCP v0.15.0 yükseltmesi (8 Aralık 02:18 TR): `bootstrap -s gcp`, 77 sn, çıkış 0, 28 ✓; ters vekil yeniden başlamadı. Yoklama (PC 554 + Hetzner 633 istek): 0 hata. Anahtarlar, `allow-repo`, konteynerler önceyle aynı.
- GCP reboot, açılış iyileştirmesiyle (8 Aralık 02:28:38 TR): kesinti 02:28:45,3 → 02:30:33,7, ~108 sn (PC 31, Hetzner 97 başarısız istek, hepsi 000). Uzun olan donanım tarafı: sistem bu kez 70 sn'de açıldı (28 Kasım'da 36 sn). Yazılım tarafı kısaldı: Docker 23:30:24,7 UTC, `kadrand` 27,1; açılış turu `hello`'yu 27,13'te sağlıksız saydı (eşik beklemeden), konteyner 30,5'te başladı (açılıştan hemen sonra e2-micro'da 3,4 sn), "repair applied" 32,9, trafik 33,7. Docker → trafik 9,0 sn (28 Kasım'da 12,4), `kadrand` → trafik 6,6 sn (10,8) → ~4 sn kazanç, beklenen 8 değil: konteyner başlatması ve kısa kapı açılışta yavaş. Uygulamalar sırayla: ozel-deneme 33,8'de, portfolio 36,6'da başladı. `proxy_unreconciled` alarmı yine açıldı ve 37,2'de kapandı (rota 32,9'da yazılmıştı; alarm izleyicinin turunu bekliyor). Sonra: beş birim active, konteynerler/anahtarlar/`allow-repo` aynı, başarısız birim 0. Sonra: `reboot-required` yok, beş birim active, `kadran-git.service` inactive (soket etkinleştirmeli, iki soketi active), konteynerler, iki `authorized_keys` özeti ve `allow-repo` drop-in'i önceyle aynı, başarısız birim 0.
- Alarm uyandırması (12 Aralık, dal `proxy-wake`, Claude + Codex ilk ortak işi): reboot ölçümünde `proxy_unreconciled` alarmı rota yazıldıktan ~4 sn sonra kapanıyordu, çünkü yalnız izleyicinin 10 sn'lik turu kapatabiliyor. Gözetmen başarılı her `Heal`'dan sonra `OnHealed` çağırıyor; kadrand bunu tek kapasiteli kanala bloklamadan yazıyor ve izleyici, açılış uzlaştırması sorun bildirdiyse (`startupPending`) turu beklemeden denetliyor. Kapanma kuralı değişmedi (`Exact` ve atlanan yok); alarm kapanınca bekleyiş bitiyor, sonraki uyandırmalar yok sayılıyor, böylece olağan arızalarda üç-tur eşiği hızlanmıyor. Kanal izleyici `recordProxyAlarm`'dan sonra başladığı için uyandırma alarm açılmadan tüketilemez. Kodu Codex yazdı, Claude inceledi; Codex'in yeni testlerinde `-race` altında yarış çıktı (sahteler kilitsizdi), Codex düzeltti. Beş yeni mutant (mutate-proxywatch.sh 4, mutate-supervisor.sh 1), hepsi yakalandı. Canlıda ölçülmedi. Paralel açılış iyileştirmesi ertelendi: Codex'in bulduğu ve kodda doğrulanan risk, bir uygulamanın `Heal` sonundaki `Reconcile`'ı çalışan ama henüz hazır olmayan komşusunu da rotaya alıyor (`upstreamsFor` hazır olmayı değil adresi denetliyor; bugün izleyici turunda da var, paralellik sıklaştırırdı).
- Açık düzeltmesi (19 Aralık, dal `fix/go-1.26.12-vulns`): main 11 Aralık'tan beri gece CI'da kırmızıydı (aynı commit `107dc18`, 10 Aralık'ta yeşil); sebep kod değil, 8 ve 9 Aralık'ta yayımlanan açıklar. "Güvenlik değişmezleri" ve "Masaüstü (ubuntu)" işlerinde `govulncheck@latest` çıkış 3: Go stdlib `net/http` GO-2026-7037, GO-2026-7049, GO-2026-7051, GO-2026-7052 ve `mime/multipart` GO-2026-7039 (go1.26.11'de; düzeltme 1.26.12), `golang.org/x/net` v0.62.0'da GO-2026-7051 ile GO-2026-7052 (düzeltme v0.64.0). Üç modül ve CI Go 1.26.12'ye çıktı; x/net kökte ve masaüstünde v0.64.0, Caddy modülünde v0.65.0 (x/crypto, x/sys, x/text, x/term, x/sync da sürüklendi). Yerelde üç modül derleniyor, kök testler geçiyor; govulncheck yerelde koşmadı (vuln.go.dev bu ortamdan kapalı), sonuç PR'ın CI'ında. `kadran-caddy` de değişiyor; sunuculara yükseltme ayrı onay. İlk PR koşusunda kök tarama temizlendi, ama `build/caddy` taraması (main'de kök tarama önce düştüğü için hiç koşmuyordu) `go-jose/v3` v3.0.5'te GO-2026-6810…6813 buldu; v3'te düzeltme yok. Yol: `caddypki` → `smallstep/certificates` v0.30.2 → `go.step.sm/crypto/jose` → go-jose/v3. `smallstep/certificates` v0.31.0'a çıkınca (crypto v0.95.0, go-jose/v4 v4.1.9) v3 modül grafiğinden tamamen çıktı; Caddy v2.11.7'de kaldı. Bedeli: Caddy derlemesinde grpc v1.86.0, google api v0.318.0 dahil birçok dolaylı modül sürüklendi; Caddy modülünün testleri geçiyor.
- Hetzner v0.15.1 yükseltmesi (22 Aralık 17:28 TR, kullanıcı onaylı): boş dizinden v0.15.1 istemcisiyle `bootstrap root@`, 44 sn, çıkış 0, 28 ✓. `kadran-caddy` değiştiği için ters vekil yeniden başladı; PR #44'ün sırası ilk kez canlıda ölçüldü. Caddy'nin durdurulması 14:29:14,11 UTC, `kadrand`'ın rotaları (pfprobe, portfolio, web; öncekiyle aynı) yüklemesi 14,66 → ~0,55 sn (v0.14.0'da eski sırayla ~3 sn). Yoklama (0,25 sn ara, `www`): GCP 300 istekte 1 hata, tam bu aralıkta (14,27); PC 281 istekte 1 hata, yükseltmeden ~1 dk sonra 3 sn zaman aşımı, aynı anda GCP'de hata yok → PC'nin hattı. Kurulum `kadrand`'ı yine iki kez başlattı (executor yeniden başlayınca, sonra Caddy için durdurulup). Konteynerler, iki `authorized_keys` özeti, `allow-repo` aynı; başarısız birim 0, yeni süreçlerde WARN/ERROR yok. Alarm uyandırması (PR #47) sınanmadı: açılış uzlaştırması hemen başarılı oldu, alarm açılmadı. `/var/run/reboot-required` var (çekirdek 6.8.0-149 → 6.8.0-155, libc6, dbus); dokunulmadı.
- GCP v0.15.1 yükseltmesi (22 Aralık 17:36 TR, kullanıcı onaylı): `bootstrap -s gcp`, 67 sn, çıkış 0, 28 ✓. Caddy'nin durdurulması 14:36:55,25 UTC, rotanın (`hello`) yüklenmesi 55,99 → ~0,74 sn (v0.14.0'da eski sırayla ~7,5 sn). Yoklama (0,25 sn ara): Hetzner 289 istekte 1 hata, bu aralıkta (55,60); PC 192 istekte 0. Konteynerler, anahtar özetleri, `allow-repo` aynı; başarısız birim 0. `/var/run/reboot-required` burada da var; dokunulmadı.
- Hetzner yeniden başlatması (22 Aralık 17:39:28 TR, kullanıcı onaylı; çekirdek 6.8.0-149 → 6.8.0-155): `www` GCP'den 17:39:28,1–17:39:58,9, PC'den 17:39:29,5–17:40:00,9 arası kapalı → ~31 sn. Docker 14:39:51,2 UTC, `kadrand` 51,7; açılış iyileştirmesi uygulamaları sırayla başlattı: ozel-deneme 54,3, pfprobe 56,9, portfolio 59,5, web 40:02,2 (uygulama başına ~2,5 sn). `portfolio` üçüncü sıradaydı, kesintinin ~5 sn'si öndeki iki uygulamayı beklemek; paralel açılış iyileştirmesinin (ertelendi) canlıdaki ilk ölçüsü. Alarm 51,7'de açıldı, 40:01,9'da kapandı: son uygulamanın `Heal`'ı bitmeden ~0,3 sn önce, yani kapatan izleyicinin 10 sn'lik turu; uyandırmanın (PR #47) kazancı bu denemede GÖRÜLMEDİ. Konteynerler, anahtarlar, `allow-repo` aynı, `reboot-required` yok, Kadran birimleri active.
- Aynı açılışta `cloud-init-hotplugd.service` başarısız (`Failed to detect <MAC> in updated metadata`): Kadran'ın birimi değil; cloud-init 12 Aralık'ta 26.2'ye kendiliğinden yükseltilmişti, bu onunla ilk açılış. `cloud-init status` hatasız, ağ ve siteler çalışıyor. Dokunulmadı.
- GCP yeniden başlatması (22 Aralık 17:48:39 TR, kullanıcı onaylı; çekirdek 6.12.118 → 6.12.122): ilk başarısız istek 17:48:44,2, son 17:50:08,8 (Hetzner'den) → ~85 sn; PC'den 17:48:46,5–17:50:06,4. Açılışın ilk günlüğü 14:49:24,4 UTC, Docker 14:50:00,6, `kadrand` 04,66, `hello` onarımı 08,92 → `kadrand` → trafik ~4,3 sn (8 Aralık'ta 6,6). Alarm uyandırması (PR #47) burada ÇALIŞTI: alarm 04,66'da açıldı, 08,93'te kapandı, `hello` onarımından 9 ms sonra; izleyicinin 10 sn'lik turu ~14,7'de gelecekti (8 Aralık'ta kapanma rotadan 4,3 sn sonraydı). Hetzner'de görülmemesinin nedeni: orada rotası olan son uygulama sıranın sonundaydı ve olağan tur ondan 0,3 sn önce geldi. Konteynerler, anahtar özetleri, `allow-repo` aynı; `reboot-required` yok, başarısız birim 0, sistem `running`.
- Açılışta paralel iyileştirme (22 Aralık, PR #51 → `d50cbe1`). Hetzner yeniden başlatmasında uygulamalar sırayla, uygulama başına ~2,5 sn arayla kalktı; `portfolio` öncekiler yüzünden ~5 sn fazladan bekledi. İki parça:
  1. **Başlayan uygulama rotaya erken girmiyor.** Her yükleme bütün uygulamalardan üretiliyor ve `Routable` yalnız "çalışıyor, adresi var" demek; bir komşunun iyileştirmesi ya da vekil izleyicisi, cevap vermeyen uygulamayı rotaya alabiliyordu (testte üretildi). Artık iyileştirilen her uygulama, konteyneri başlatılmadan önce işaretleniyor (`Reconciler.markStarting`) ve iyileştirme kapısı bitene kadar ATLANAN sayılıyor; canlı rotası silinmiyor, taşınıyor. İşarete konteyner listesinden SONRA bakılıyor: önce bakınca, listeleme sırasında başlayan uygulama yine rotaya giriyordu (testte üretildi).
  2. **`StartupCycle` aynı anda en çok 4 uygulamayı ziyaret ediyor** (`startupParallel`). Normal tur sıralı kaldı. Tur, bütün ziyaretler bitmeden bitmiyor.

  İnceleme (Codex, bütün dal): ilk hâl işareti yalnız hiçbir replikası çalışmayan uygulamaya koyuyordu; listelenirken çalışan, hemen sonra çöküp yeniden başlatılan replika bu yüzden erken rotalanıyordu (testte üretildi). İşaret artık koşulsuz; çalışan replikanın canlı rotası taşındığı için silinmiyor. İptal edilen açılış turu sıradaki uygulamalara başlamıyor. İkinci bakışta (Codex'in limiti dolunca ayrı bir inceleme ajanı) çıkan gerileme: taşınan canlı rota ölen replikanın adresini de iyileştirme bitene kadar tutuyordu; artık taşınan rotadan çalışmayan replikalar çıkarılıyor (`stillRunning`), hiçbiri eşleşmezse rota olduğu gibi kalıyor.

  Kalan sınırlar: iyileştirme başarısız olursa (kapı geçilmezse ya da replikalardan biri başlatılamazsa) işaret kalkıyor, yani çalışan ama cevap vermeyen konteyner sonraki yüklemede yine rotalanabiliyor. Bu bilerek: sonradan kendi kendine açılan uygulamayı rotaya vekil izleyicisi alıyor, kalıcı işaret onu gizlerdi. Vekil tam bir iyileştirme sürerken rotasız yeniden başlarsa, o uygulamanın çalışan replikası da iyileştirme bitene kadar rotasız kalır (taşınacak canlı rota yok). 4 değeri ve kazanılan süre gerçek sunucuda ölçülmedi; küçük sunucuda dört konteynerin birden açılması 15 sn'lik iyileştirme kapısını zorlayabilir. Sonraki onaylı yeniden başlatmada ölçülecek.
- Hetzner v0.16.0 yükseltmesi (23 Aralık 23:03 TR, kullanıcı onaylı): boş dizinden `bootstrap root@`, 47 sn, çıkış 0, 28 ✓; ters vekil yeniden başlamadı (aynı süreç). Yoklama (0,25 sn ara, `www`): PC 170, GCP 163 istek, 0 hata. Konteynerler, anahtar özetleri, `allow-repo` aynı; başarısız birim yalnız önceden bilinen `cloud-init-hotplugd`; `kadrand` günlüğünde WARN/ERROR yok.
- GCP v0.16.0 yükseltmesi (23 Aralık 23:06 TR, kullanıcı onaylı): `bootstrap -s gcp`, 72 sn, çıkış 0, 28 ✓; ters vekil yeniden başlamadı. Yoklama: Hetzner 181 istek, 0 hata; PC 124 istekte 1 zaman aşımı, yeniden başlatmalardan ~21 sn sonra, Hetzner'de karşılığı yok → PC'nin hattı. Bir WARN: kurulum `kadran-proxy`'yi yeniden başlatırken ilk `kadrand` rotayı yükleyemedi (EOF, 20:07:20,779 UTC); son başlayan `kadrand` 21,037'de uzlaştırdı, Caddy "config is unchanged" dedi. Konteynerler, anahtarlar, `allow-repo` aynı; başarısız birim 0. İki sunucuda çalışan `kadrand`, paketteki dosyayla aynı özette.
- Paralel açılışın kazancı hâlâ ÖLÇÜLMEDİ: yükseltme konteynerleri durdurmuyor, ölçüm bir sunucu yeniden başlatması ister.

## K-170 — CLI sürecinden uygulamaya ortam değişkeni aktarma (2026-12-20)

`app create` ve `app update`, `-env KEY` için değeri `cmd/kadran`ın verdiği
`os.LookupEnv` ile okur. Değer komut satırına girmez. Tanımsız ad bağlantıdan
önce hata verir, boş değer aynen gönderilir. `-env KEY=VALUE` ile aynı adı
tekrarlamak hatadır. `-build-arg` hâlâ `KEY=VALUE` ister.

Konsolda (K-169) okuma masaüstü sürecinin ortamına erişirdi. `Inspect` ve
konsol çalıştırıcısı bu kancayı almaz, `-env KEY` reddedilir. Go'nun `flag`
paketi hatada ham argümanı yazdığı için `-env` doğrulaması ayrıştırmadan sonra
yapılır. Protokol değişmedi. Çalışan konteyner değeri düz ortam değişkeni
olarak alır ve değer ana makinede `docker inspect` ile görülebilir.

Kodu Codex yazdı, Claude inceledi. `app update ad -env ANAHTAR` sırasını da kabul
eden özel ayrıştırma incelemede çıkarıldı: seçenekler her komutta addan önce gelir.

**Durum:** PR #50 → `e85b956`, main'de (22 Aralık, CI yeşil). v0.16.0'da yayımlandı, canlı sunucuda
denenmedi. Yalnız istemci değişti, sunucu yükseltmesi gerekmez.
Dört yeni mutant (`mutate-env.sh`), hepsi yakalandı. Canlı sunucuda denenmedi.

## K-171 — Uygulama başına Postgres (2026-12-24)

Tasarım: `docs/specs/2026-12-23-uygulama-postgres-design.md` (kullanıcı onayı 24 Aralık). Dört PR; yedek ve
geri yükleme olmadan yayınlanmaz.

**Durum:** dördü de main'de: koruma PR #53 → `09636c0`, kurulum PR #54 → `931ba2d`, yedek PR #55 → `af9cbcb`, geri
yükleme ve sürüm geçişi PR #56 → `a343556` (24-25 Aralık, her birinde CI yeşil). v0.17.0'da yayımlandı
(25 Aralık 14:59 TR; etiket `3786624`, tam CI 18/18 yeşil, iki temiz derlemede `SHA256SUMS` aynı). Geri yükleme ve sürüm
geçişi CI'da gerçek Docker'da ilk koşuda geçti; yeni imaj açılmayınca eskiye dönme yalnız sahte sunucuyla denendi. Canlı
sunucuda denenmedi.

**PR 1, koruma (dal `app-postgres`).** Veritabanı, uygulamanın kendi `app_id`'si altında ayrılmış `db`
sürüm adıyla çalışacak (tek seferlik işler `dbjob`). Dağıtım, budama ve silme "etkin sürüm değil" dedikleri
her konteyneri durduruyor ya da kaldırıyor; testte düzeltmeden önce `app delete` veritabanı varken
uygulamanın kaydını sildi.

- Süzgeç üç çağıranda değil, tek kapıda: `execclient.ListReplicas` ayrılmış adları döndürmüyor. Yeni bir
  çağıran unutamaz. Veritabanı `ListDatabase` ile görülür.
- `app delete`, `db` ya da `dbjob` konteyneri varken `FailedPrecondition` döner; liste okunamıyorsa da
  hiçbir şey kaldırmaz.
- `pgdump` ve `pgdata-<16 onaltılık hane>` disk adları `app create` ve `app update` girdisinde reddedilir.
  Kural `validateVolumes` içinde değil: güncelleme birleşik tanımı da ondan geçiriyor, adı daha önce almış
  uygulama hiç güncellenemezdi. Böyle bir uygulama diskini kullanmayı ve ayırmayı sürdürür.
- Yürütücü, proto ve şema değişmedi.
- Bağımsız inceleme (24 Aralık): ciddi bulgu yok. PR 2'ye kalanlar: veritabanı işlemlerinin hepsi
  `acquireApp` almalı; `app delete` konteynerin yanında kalıcı kayda da bakmalı (eski konteyner silinip
  yenisi başlamadan çökülürse konteyner görünmez); kaynak kullanımı süzgeçten geçmiyor, veritabanı
  uygulamanın toplamına sayılacak; elle acil geri dönüş betiği (`internal/bootstrap/geri.sh`) veritabanı
  konteynerini de kaldırıyor, diskteki veri kalıyor.

**PR 2, kurulum (dal `app-postgres-kurulum`).**

- Yürütücü sınırı 2981 → 2991 (kullanıcı kararı, 24 Aralık). Ölçülen artış +10: `ContainerCreate`, yalnız `db`
  sürümüne ağda sabit `db` adını veriyor. Ad istekten gelmiyor, proto değişmedi, `r1` ve `dbjob` almıyor.
- İmaj `deploy/postgres/`. Kurulum geçici dizinde yapılıp tek `rename` ile yerine konuyor. Denetim
  (`scripts/check-postgres-image.sh`, CI'da) kurulumu farklı anlarda `SIGKILL` ile kesiyor; her seferinde kalktı.
  Kontrol: `rename` kaldırılınca 0,3, 1 ve 2. saniyede kesilenlerin üçü de bozuk kaldı.
- Durdurma sinyali `SIGINT` olmalı. Bağlı bir istemci varken 1 sn'de düzgün kapandı; `SIGTERM` ile 30 sn'lik
  sürenin sonunda zorla öldürüldü (çıkış 137).
- Sıralama Postgres'in kendi `C.UTF-8`'i: işletim sisteminin kitaplığına bağlı değil, taban imaj değişince
  dizinler (index) bozulmasın diye.
- Dolu disk: yazan komut hata aldı, sunucu ayakta kaldı, eski veri okundu. İşlem günlüğünün (WAL) diski
  doldurması ölçülmedi. `/dev/shm` 64 MB: 50 MB'lık paralel sorgu çalıştı; daha büyüğü denenmedi.
- Kayıt: `app_databases` tablosu (göç 0012), uygulama başına en çok bir satır. Konteynerden önce yazılır.
  `DATABASE_URL` ile `ready` tek işlemde yazılır, silmede birlikte kalkar. Kadran'ın yazdığı adres, mühürlü metin
  birebir karşılaştırılarak tanınır; kullanıcı değiştirdiyse dokunulmaz.
- `app delete` artık konteynerin yanında kayda da bakıyor; depo da kayıt varken silmeyi reddediyor.
- Kurulum akışı `internal/dbsetup`: ön denetim → imaj → kayıt → ağ → konteyner → giriş denemesi → `DATABASE_URL` +
  `ready`. Taklit yürütücüyle kurulum ve silme, her yürütücü çağrısında (etkiden önce ve sonra) kesilip yeniden
  çalıştırıldı: hepsinde tek disk ve ilk parolayla bitti. Gerçek kadrand, yürütücü
  ve Docker ile uçtan uca denetim (`scripts/e2e-database.sh`, CI, 25 Aralık) geçti: durdurulan ve silinen konteyner veriyle kalktı,
  kadrand kapalıyken duran veritabanı kadrand açılınca kalktı, silme veriyi diskte bıraktı.
- Giriş denemesinin konteyneri `pgdump` diskini salt okunur bağlar. Bağsız olsaydı taban imajın `VOLUME` satırı
  her denemede adsız bir disk bırakırdı: yürütücü konteyneri `v=false` ile kaldırıyor.
- En küçük kota varsayılanla aynı (256 MB, 0,5 çekirdek): daha azı denenmedi.
- `kadran db create|status|delete`. Dağıtım anahtarı üç çağrıyı da yapamaz. Tam commit `main.sourceCommit` ile yalnız
  `kadrand`'a damgalanır; yanlış ada yazılan damganın ikiliye girmediği kontrol olarak ölçüldü.
- Gözetim: `ready` veritabanlarına her turda, uygulamalardan önce bakılır. Yoklama parola sormasını bekler, oturum
  açmaz; gerçek imajda 20 yoklama günlüğe satır yazmadı, dolu bağlantı sınırı (53300) da yaşıyor sayıldı.
- Duran veritabanı kilit altında başlatılır. Başlatmanın başarısı düzelme sayılmaz: bir dakika ayakta kalmadan sayaç
  sıfırlanmaz, üç başlatmadan sonra hâlâ duruyorsa `database_down` alarmı açılır. Yanıt vermeyen ama çalışan veritabanı
  yeniden başlatılmaz, bir dakika sonra alarm açılır.
- Kaybolan konteyner `existing` türüyle kurulur: disk boşsa yeni veritabanı açmaz, hata verir (gerçek imajda ölçüldü).
- Açılışta uygulamalar veritabanlarını en çok 20 sn bekler. Bedeli: yanıt vermeyen tek bir veritabanı, durmuş bütün
  uygulamaların başlamasını o kadar geciktirir. Gerçek sunucu açılışı ölçülmedi.
- Bağımsız güvenlik incelemesi (25 Aralık): kritik ya da yüksek bulgu yok. Düzeltilenler: veri dizini silinmiş bir konteyner
  yeniden başlayınca artık boş veritabanı kurmaz (konteyner bir kez çalıştığını kendi katmanında tutar); 15 dakikadır
  "açılıyorum" diyen veritabanı alarm verir; Postgres'in kapanma süresi 60 → 50 sn (yürütücünün Docker sınırı 60 sn);
  kurulumda dizin yerine konmadan önce dosyalar diske yazılır (elektrik kesintisi denenmedi).
- İmaj etiketi `kadran/<app_id>:<commit>` olduğu için uygulama, veritabanının commit'iyle dağıtılamaz; o commit'ten sürümü olan
  uygulamaya veritabanı kurulamaz. Depo adına bakan ilk denetim Kadran'ın çatallarını kaçırıyordu.
- Yedek: `dbjob` konteyneri `pg_dump -Fc` alır, dosyanın tamamını geri okur, ancak sonra asıl adına geçirir ve 7 yedek
  bırakır. Kanıt stdout'taki, işe özel değerle başlayan satırlardır. kadrand diski okuyamadığı için liste
  `app_database_backups` tablosunda durur (göç 0013) ve her işten sonra diskte kalanlarla değiştirilir.
- Yedek uygulama kilidini almaz; aynı veritabanında ikinci iş beklemez, reddedilir. `db delete`'in son yedeği kilidi tutar.
- Zamanlayıcı "son 22:30 UTC'den beri yedek var mı" diye sorar: sunucu o an kapalıysa yedek açılınca alınır. Düşen deneme
  bir saat sonra yinelenir. Düşen ya da 26 saati aşan yedek `database_backup` alarmı açar.
- Disk arşivi yalnız `<uygulama>/pgdata-<16 hane>` dizinini atlar; benzer adlı kullanıcı diskleri ve iç dizinler
  arşivde kalır (`scripts/check-offsite.sh`). `db delete`'ten kalan veri dizini de arşive girmez.
- Yedeğin bağımsız incelemesi (25 Aralık): kritik bulgu yok. Düzeltilenler: saati ileri gidip düzelen sunucuda gelecekteki
  yedek adı zamanlayıcıyı ve alarmı susturuyordu; başarısız döküm yarım dosyasını dolu diskte bırakıyordu; kilitli bir tablo
  işi iki saat tutabiliyordu (sınır artık 5 dakika, süresi denenmedi); kapanan kadrand süren yedeği bekliyordu.
- Yedeğin bilinen sınırları: başarısız işin son satırları sunucu günlüğüne yazılır, tablo adı içerebilir (parola yazılmaz;
  konteyner kaldırıldığı için sebebin başka izi yok). İş her seferinde başarılı olup kadrand sonucu kaydedemezse saatlik
  denemeler eski yedekleri iterek budar; alarm ilk denemede açılır. Silinip yeniden kurulan veritabanı aynı yedi yeri
  kullanır. Süren uzun bir döküm sıradaki veritabanlarını bekletir.
- Geri yükleme (`db restore`) üç ayrı iştir: yedek çalışan verinin yanına `app_new` adıyla yüklenir, bugünkü halin yedeği
  alınır (seçilen yedek o sırada budanmaz), sonra `app → app_old` ve `app_new → app` tek işlemde yapılır. İlk sürüm yüklemeyi
  ve ad değiştirmeyi tek işte yapıyordu; bağımsız inceleme, istemci koptuktan sonra yaşayan işin "veri değişmedi" dendikten
  sonra adları değiştirebileceğini buldu. Artık uzun iş çalışan veriye hiç yazmıyor, kısa iş de başladıktan sonra kesilmiyor.
  Yedek yükleme başardıktan sonra alınır: yüklenemeyen bir yedeği yeniden denemek eski yedekleri tüketmez.
- Yükleme uygulama rolüyle yapılır; yedekteki kod süper kullanıcı olarak çalışmaz. Bedeli: şemasız ad kullanan `CHECK`
  işlevleri ya da `FORCE ROW LEVEL SECURITY` altındaki tablodan okuyan maddeleşmiş görünümler (materialized view) gibi bazı geçerli veritabanları geri
  yüklenemeyebilir (kaynak okunarak çıkarıldı, ölçülmedi). README bunu ve bir kez denemeyi söylüyor.
- "Önce yeni bağlantı kabul etme" yolu seçilmedi: tam orada ölen bir iş uygulamayı kendi verisinden kilitlerdi. Değişip
  değişmediğine yeni veritabanının OID'sinden bakılır; yanıt hiç gelmezse kullanıcıya sonucun belirsiz olduğu söylenir.
- Yükleme sürerken diskte 512 MB'tan az yer kalırsa ya da sonunda bugünkü verinin yedeğine yer kalmazsa iş durur: dolan disk
  çalışan veritabanını da düşürürdü. Kabul edilen: uygulama `app_new` içinde bir kilit tutarsa kendi geri yüklemesini en çok
  dört saat bekletir; `app_old` bir sonraki denemede, deneme başarısız olsa da silinebilir.
- İkinci yedek başladıktan sonra uygulamanın yazdıkları yalnız `app_old`'da kalır. `ALTER DATABASE … SET` ayarları yedekte yok.
- `db upgrade` veritabanını kadrand'ın commit'indeki imaja geçirir: önce yedek, sonra yeni konteyner ve giriş denemesi; giriş
  olmazsa eski imaja döner. Yedekten önce eski imajla giriş denenir; imaj silinmişse yeniden derlenir. Kayıt ancak giriş kanıtlanınca değişir. Commit aynıysa imajı yeniden derler, kaybolan konteyneri kurar.
- `DATABASE_URL` silinmişse `db create` onu geri ekler; kullanıcının yazdığı değere dokunmaz.

## K-172 — Uygulama başına Redis (2026-12-25)

Tasarım: `docs/specs/2026-12-25-uygulama-redis-design.md` (kullanıcı onayı 25 Aralık; denemenin ölçümleri orada). Kalıcı veri,
Valkey, dört PR; yedek ve geri yükleme olmadan yayınlanmaz.

**Durum:** dördü de main'de: ortak çekirdek PR #57 → `78fa3fb`, kurulum PR #58 → `d17bdd9`, yedek PR #59 → `e8e33ac`, geri
yükleme ve sürüm geçişi PR #60 → `7053873` (26 Aralık, her birinde CI yeşil). v0.18.0 yayında (26 Aralık 07:25 TR, etiket
`0337b4a`; iki temiz derleme ve `latest` SHA256SUMS aynı). Geri yükleme CI'da gerçek kadrand ile ilk koşuda geçti. İki sunucu da
v0.18.0, ama `redis` ve `db` komutları canlıda hiç kullanılmadı.

Canlı yükseltme (26 Aralık, v0.16.0'dan, kullanıcı onaylı; siteler 0,25 sn arayla iki yerden yoklandı):

- Hetzner 07:25 TR: 42 sn, çıkış 0, 28 ✓. PC 155, GCP 150 istek, 0 hata.
- GCP 07:28 TR: 54 sn, çıkış 0, 28 ✓. PC 122, Hetzner 166 istek, 0 hata.
- İkisinde de ters vekil aynı süreç, konteynerler, anahtar özetleri ve `allow-repo` aynı; günlükte uyarı yok. Sunucular yeniden
  başlatılmadı.
- Sürüm öncesi tam CI'ın ilk denemesinde Windows duman testi düştü: pano okuyan PowerShell geç açıldı, kod ekranı kapandı (testte
  yarış). Aynı commit'te yeniden koşuda 18/18; test düzeltmesi PR #61.

**PR 1, ortak çekirdek (dal `app-redis`).** Redis bu PR'da kurulamaz.

- Postgres'e özgü değerler `dbsetup.engine` yapısında; yeni paket yok. Kayıt tablosu ve `Restore` hâlâ yalnız Postgres için.
  Giriş betiğinin değişkenleri ve türleri ortak: iki imaj aynı sözleşmeyi konuşacak.
- Kanıt: çağrıların, kullanıcı metinlerinin ve alarmların dökümü (`testdata/postgres.txt`) taşımadan ÖNCEKİ kodda üretildi,
  yeni kod aynısını veriyor. v0.17.0 ile kurulan veritabanları eski imajlarının giriş betiğiyle çalıştığı için bu sözleşme donuk.
- Düzeltilen varsayım: kurulum, uygulamada herhangi bir ayrılmış konteyner görünce "kaydı yok" diye reddediyordu. Her servis artık
  yalnız kendi konteynerlerine bakıyor; yoksa Redis'li uygulamaya Postgres kurulamazdı.
- Gece yedekleri tek döngüde sırayla. Gözetmende her servisin izleyicisi ayrı: sayaç, durum ve alarm paylaşılmıyor.
- Açılışta uygulamanın kilidi doluysa veritabanı beklenir (toplam 20 sn sınırı içinde); eskiden 2 sn sonra vazgeçiliyordu. Aynı
  uygulamanın iki servisi aynı kilidi beklediği için ikincisi açılışta atlanırdı (testte 1 yerine 0 başlatma). Postgres için
  tek davranış değişikliği budur.
- Bağımsız inceleme: ciddi bulgu yok; açılış kilidi ve test boşlukları oradan çıktı.
- PR 2'ye kalan: `app delete` kayıtsız bir Redis konteyneri görünce `kadran db delete` öneriyor; doğru komutu göstermeli
  (PR 2'de düzeldi).

**PR 2, kurulum ve gözetim (dal `app-redis-setup`).** `kadran redis create|status|delete`; yedek PR 3'te.

- Ayrı üç RPC var, `*Database` isteklerine "hangi servis" alanı eklenmedi: v0.17.0 sunucusu bilmediği alanı yok sayar ve
  `redis delete` uygulamanın Postgres'ini silerdi. Eski sunucu yeni RPC'ye `Unimplemented` der, CLI yükseltmeyi söyler.
- Redis parolalarını diskinde tutmuyor. Gözetmenin yeniden kurduğu konteynere de verilirler; Postgres'inki değişmedi (döküm
  aynı).
- İmajın adı `kadran/<uygulama>:redis-<commit>`: aynı commit'li uygulama sürümüyle ve Postgres imajıyla çakışmaz.
- Hazır bir Redis yalnız `-skip-backup` ile silinir. Bu sürüm onu yedekleyemiyor; sessizce yedeksiz silmek yerine reddeder.
- Yürütücü sınırı 2991 → 3000 (kullanıcı kararı, 26 Aralık). Ölçülen artış +9: imaj adı ve ağdaki `redis` adı.
- Yoklama parolasız `PING` yollar, sağlıklı yanıt `NOAUTH`tur. Parola sormayan sunucu bozuk sayılır.
- İmaj denetiminde ölçülenler (Docker Desktop, 128 MB, 0,5 çekirdek; `scripts/check-redis-image.sh`):
  - Veri yüklenirken parolasız istek yine `NOAUTH`, parolalı istek `LOADING` alıyor. Yoklama yüklemeyi göremez; o sırada
    uygulama kısa süre `LOADING` hatası görebilir.
  - Sınır dolunca ayrı ayrı yazmalar `OOM` hatası alıyor, sunucu ayakta kalıyor ve günlüğünü küçültebiliyor. Bellek sınırına
    komut başlarken bakıldığı için tek bir büyük Lua betiği onu aştı ve çekirdek sunucuyu öldürdü; gözetmen yeniden başlatır.
  - Docker, dışarı port açılmış bir konteynere başka ağlardan da izin veriyor. Kadran port açmadığı için etkilenmez.
  - BullMQ 5.34.0 uygulamanın kısıtlı kullanıcısıyla kuyruk, işçi ve olay dinleyicisi olarak çalıştı.
- Bağımsız inceleme (kod ve güvenlik ayrı): ciddi ya da orta bulgu yok. `RESTORE` uygulamaya açıktı (`@admin` grubunda değil);
  `restore-asking` ile birlikte kapatıldı.
- PR 3'e kalan: uzak yedek betiği yalnız `pgdata-*`'ı dışlıyor, `redisdata-*` de dışlanmalı; canlı günlüğün arşivi bozuk
  olabilir.
- Ölçülmedi: `vm.overcommit_memory=0` (yerelde 1; betik CI'da değeri yazar), gerçek sunucu.

**PR 3, yedek ve arşiv (dal `app-redis-backup`).** `kadran redis backup|backups`, gece yedeği, silmeden önce son yedek.

- Kopyayı sunucu çıkarır (`valkey-cli --rdb`, yönetici hesabıyla); iş tamamını `valkey-check-rdb` ile okur, özetini yazar, sonra
  asıl adına geçirir. Budama ve bildirme Postgres betiğinden kopyalandı: paylaşmak çalışan imajı değiştirirdi.
- Gece yedekleri Postgres'inkilerle tek döngüde, sırayla. Elle alınan yedek yalnız kendi servisinin alarmını kapatır; API
  bunu Postgres'e sabitlemişti.
- `redis delete` artık `-skip-backup` istemiyor: önce son yedeği alır, son yedek alınamazsa hiçbir şey silinmez.
- Disk arşivi: uzak yedek betiği `redisdata-<16 hane>`'yi de dışlıyor, `redisdump` arşivleniyor.
- `repl-diskless-sync-delay 0`: sunucu, başka kopya isteyen olur mu diye her yedekte 5 sn beklemesin.
- Ölçülen (Docker Desktop, 128 MB, 0,5 çekirdek): yedek boş bir sunucuya yüklenince 20.001 anahtarın özeti aynı; yazmalar sürerken
  alınan yedekte birlikte artan iki sayaç eşit (3.250, sunucu sonra 6.994'e ulaştı); bellek doluyken beş yedek alındı ve sunucu
  ölmedi.
- `redis restore` yok (PR 4); yedek listesi olmayan komutu önermiyor.
- Bağımsız inceleme ciddi bulgu çıkarmadı. İmaj denetiminde boşa geçebilen dört kontrol (veri karşılaştırması, yanlış parola, dolu
  disk, dolu bellek) sebebi de doğrulayacak hale getirildi; öldürülen iş denetimi artık işin gerçekten öldüğünü sayıyor.
- Mutasyon: `mutate-redis.sh` 28/28, `mutate-database.sh` 97/97.

**PR 4, geri yükleme ve yükseltme (dal `app-redis-restore`).** `kadran redis restore|upgrade`.

- Yedek ikinci bir diske yüklenir, bugünkü hal yedeklenir, sunucu o diske geçer. Postgres'teki gibi çalışan verinin içine
  yüklemek olmuyor: Redis'te yan yana iki veri kümesi arasında tek adımda geçiş yok.
- **Kayıt konteynerden önce değişir.** Sıra: konteyneri kaldır, kaydı çevir, konteyneri kur, giriş dene; dönüşte de aynı. Postgres
  yükseltmesindeki sıra (önce konteyner, sonra kayıt) burada veri kaybettirirdi: arada ölen kadrand'dan sonra uygulama yeni diske
  yazar, sonraki kurulum kayıttaki eski diske sessizce dönerdi.
- **İki disk dönüşümlü** (adın son hanesinin son biti). Rastgele ad, yarıda kalan her denemede sahipsiz bir disk bırakırdı;
  Kadran'ın disk silen bir çağrısı yok. Eski veri, sağlam bir yedeğin sonraki yüklemesine kadar durur; o yükleme yarıda kalsa da gider.
- **Eş disk ancak bugünkü sunucuya giriş yapılabiliyorsa boşaltılır.** Yarıda kalmış bir geçişten sonra kayıt hiç denenmemiş diski,
  eş disk sağlam veriyi gösterebilir. İnceleme buldu: yeniden deneme o veriyi siliyordu. Dönüş de başarısızsa hata eski diskin ve
  yedeğin adını verir.
- **Sayım.** Tasarımdaki "anahtar sayısı yedektekiyle aynı" kuralı sağlam yedekleri de reddederdi: süresi dolan anahtarlar yüklenmez.
  Yüklenen + yüklerken süresi dolan = yedekte okunan (sabit imajda: 1.001 + 50 = 1.051). AOF'a çevrildikten sonra yeniden açılıp
  sayılır; o sırada süre dolumu kapalı.
- Giriş denemesi "yükleniyor" yanıtını saymaz, beş dakikada kadrand keser. Ölçüldü: verisini 62 saniyeden uzun okuyan sunucuya
  giriş başarılı.
- Yükleme bellekte ikinci bir kopya açar: boş bellek Redis'in sınırından azsa başlamaz.
- Gerçek Docker'da denendi: üç kez ortasında öldürülen yükleme yeniden denenince tamamlandı; yanlış özet, yarım ve bozuk dosya
  reddedildi; bellek sınırına kadar dolu yedek aynı sınırla yüklendi; geri yüklenen sunucu `SIGKILL` sonrası yazdığını korudu.
- Yer yetmeyince Valkey günlüğe çevirmeyi durmadan yeniden deniyor: 12 MB'lık yedek 18 MB'lık diskte 45 saniyede bitmedi (iş sınırı
  dört saat). Artık ilk başarısız çevirmede, 2 saniyede duruyor.
- Uçtan uca testte `redis upgrade` aynı commit'le koşuyor: yedek, değiştirme ve geri dönme yalnız sahte yürütücüyle sınandı.
- Yükleme işi diski boşaltmaya başladığını kendisi bildirir (`emptied`); kadrand başarısız yüklemenin diskini yalnız o zaman temizler.
  Yoksa reddedilen bir yedeğin ardından gelen temizlik, eş diskteki önceki veriyi silerdi.

## K-173 — Masaüstü kurulum dosyası (2026-12-26)

Tasarım: [2026-12-26-masaustu-kurulum-design.md](specs/2026-12-26-masaustu-kurulum-design.md). Kurulum dosyası biçimini kullanıcı
seçti; çıplak `.exe` + tek satır kurulum önerilmişti.

- **`Kadran-Setup.exe`, NSIS 3.13.** Yalnız bu kullanıcıya kurar, yönetici izni istemez. İmza yok: SignPath'in ücretsiz programı
  imzalanacak biçimde önceki bir yayın istiyor.
- **Dizin `Programs\KadranDesktop`.** CLI `Programs\kadran`'da ve Windows büyük/küçük harf ayırmıyor.
- **Çıkış 0 kurulduğunu kanıtlamıyordu.** Denemede `Kadran.exe` kilitliyken sessiz kurulum dosyayı atlayıp 0 verdi. Betik artık
  dosyayı yazmak için açmayı dener; açamazsa hiçbir şeye dokunmadan 2 verir. `check-installer.ts` bunu gerçekten çalışan bir süreçle sınar.
- **Yeni ikili yanına açılır, eskisi adı değiştirilip bekletilir**, sonra yer değişir. İlk biçim eskisini önce siliyordu; inceleme,
  ardından gelen ad değişikliği düşerse uygulamanın kaybolacağını buldu. Yazılamayan `.new` ve `.old` ile sınandı; dolu disk ve
  eskisini geri koyma adımı sınanmadı.
- **Sessiz kaldırma çalışan uygulamada da 0 döner** ama hiçbir şey silmez: NSIS kaldırıcısı kopyasından koşar.
- **Sürüm bilgisi `.syso`'da ve yalnız paketlenen ikilide.** `go build -overlay` `.syso`'yu değiştirmiyor (ölçüldü: derleme 0 verdi,
  işaret ikilide yoktu). `dist.ts` dosyayı derleme süresince değiştirip geri koyar.
- **Yayın betiği masaüstünü Windows'ta derler**, başka yerde `KADRAN_DESKTOP=skip` denmedikçe durur.
- Mutasyon: `desktop/scripts/mutate-installer.ts` 10/10. Eski ikilinin ad değişikliği hatası tek başına ölçülemiyor: sonraki adım da
  aynı durumda düşüyor.
- Ölçülmedi: SmartScreen uyarısı, Windows 10, WebView2'si olmayan makine.
- **Canlı (26 Aralık):** v0.19.0 yayında; kurulum dosyası iki ayrı temiz derlemede bayt bayt aynı çıktı. Hetzner 63 saniyede,
  GCP 76 saniyede yükseldi. Yükseltme sırasında dışarıdan atılan 253 ve 281 isteğin hiçbiri düşmedi.

## K-174 — Masaüstünün yumuşak görünümü (2026-12-26)

Tasarım: [2026-12-26-masaustu-yumusak-gorunum-design.md](specs/2026-12-26-masaustu-yumusak-gorunum-design.md). Kodu Codex yazdı,
Claude inceledi; ikinci turu Claude yazdı, Codex inceledi.

- **Cam kaldı** (kullanıcı kararı): kenar çubuğu ve sağdaki paneli saran çerçeve. Düğmeler yer değiştirmez.
- **İlk tur çizgileri kaldırdı, sonuç düz kaldı.** Kullanıcı "çok düz" dedi. İkinci tur derinlik ekledi: üstten ince ışık ve
  yumuşak gölge. Açık temada beyaz kart beyaz panelde ayrılmıyordu; panel `#f7f8fa` oldu.
- **Çalışmayan menü öğeleri kaldırıldı** (Ara, Anahtarlar, Bildirimler; sunucuda TOTP, yükseltme, budama).
- **Giriş düğmesi `login` yazar, çalıştırmaz.** Konsoldaki yarım satır korunur. İnceleme buldu: geçmişte gezinirken görünen satır
  `login` ise alttaki taslak siliniyordu; artık taslak da denetlenir.
- **Odak halkası her zeminde aynı renk olamıyor.** Mavi halkanın mor düğmedeki karşıtlığı en çok 1,33:1 (Codex ölçtü); orada beyaz.
  Sağlayıcı harfleri rozette en az 4,5:1, test ölçer.
- **Pencere testinin arada düşme nedeni:** "Healthy" iki yoklama arasında (100 ms) görünüp kaybolabiliyordu. v0.19.0'ın CI'ı bu
  yüzden bir kez düştü. Test artık sayfadaki değişikliği izler, yoklamaz.
- **Canlı (27 Aralık):** v0.20.0 yayında; iki ayrı temiz derleme bayt bayt aynı, kurulum denetimi geçti. Sunucu kodu değişmediği için
  Hetzner ve GCP v0.19.0'da kaldı.

## K-175 — Masaüstünde Databases sayfası (2026-12-27)

Tasarım: [2026-12-26-masaustu-databases-design.md](specs/2026-12-26-masaustu-databases-design.md). Kodu Codex yazdı, Claude inceledi.
Sağlayıcı listesini Claude genişletti.

- **Düğmeler komutu konsola yazar, çalıştırmaz** (kullanıcı kararı). Satır yalnız doğrulanmış uygulama adından ve yedek adından kurulur.
- **"Yok" yalnız `NOT_FOUND`'dur.** `UNIMPLEMENTED` sunucunun o türü bilmediğini söyler ve o tür için tek istek atılır. Başka her hata
  okunamadı diye gösterilir.
- **Sunucu başına aynı anda en çok dört istek; yoklama yok.** Sayfa açılınca, Refresh'te ve hazırlanan komut bitince okunur.
- **Hazırlanan satır hatırlanır.** Dokunulmamışsa yeni düğme onun yerine yazar; kullanıcının yazdığı satır ve geçmişin altındaki
  taslak korunur. Hazırlanan satır başka sunucuya taşınmaz.
- **Konsol geçmişi sunucunun ssh hedefine bağlı.** İkinci inceleme iki yol buldu: hazırlanmış `db delete`, sunucu adları yer değiştirince
  adın yeni sahibinde çalışabiliyordu; sunucu değişince eskisinin geçmişi, yenisi okunana kadar seçilebiliyordu. Satır artık yalnız adı
  ve hedefi tutan sunucuda çalışır.
- **Duman testi köprünün izin listesinin güncellenmediğini buldu;** birim testleri geçiyordu.
- **Sağlayıcı listesi 27 giriş, "Other…" serbest ad alır.** Renkler markalara yakındır, resmi renk oldukları doğrulanmadı. Harfler en az 4,5:1.
- Mutasyon: `mutate-desktop.sh` 156, `mutate-servers.sh` 34, hepsi yakalandı. Sağlayıcı listesi ve konsol
  düzeltmesi bu koşudan sonra geldi; düzeltmenin dört mutantı ayrıca koşuldu, yakalandı.
- Ölçülmedi: gerçek sunucuda sayfa. Canlıda henüz hiç veritabanı yok.
- **Canlı (27 Aralık):** v0.21.0 yayında; iki ayrı temiz derleme bayt bayt aynı. Kurulum denetimi yalnız CI'da koştu: Kadran kurulu bir
  makinede bilerek başlamıyor. Sunucular v0.19.0'da kaldı.

## K-176 — Masaüstünde Vercel sayfası (2026-12-27)

Tasarım: [2026-12-27-masaustu-vercel-design.md](specs/2026-12-27-masaustu-vercel-design.md). Kodu Codex yazdı, Claude inceledi ve
limit dolunca belgelerle son mutantları tamamladı.

- **Siteler Vercel'de kalır, Kadran'dan yönetilir** (kullanıcı kararı). Kurulu `vercel` aracı çalıştırılır; Kadran jeton okumaz, saklamaz.
- **Tek tuhaf proje sayfayı düşürmez.** İlk sürümde adında nokta olan ya da hiç yayınlanmamış bir proje bütün listeyi hataya
  çeviriyordu. Artık anlaşılamayan proje atlanır ve listenin eksik olduğu yazılır.
- **Geri alma otomatik yayını kapatır.** Vercel'in belgesi söylüyor, ilk sürümümüz söylemiyordu. Onay penceresi ve kart artık söyler;
  "Go live with latest" bir yayını canlıya alıp geri açar.
- **İşlemin hedefini Go seçer.** Onaydan önce liste yeniden okunur; canlı yayın değişmişse işlem başlamaz. Sayfadan çıkmak yalnız
  okumayı iptal eder, işlemi değil.
- **Sonucu bilinmeyen işlem "olmadı" sayılmaz.** Zaman aşımı, kopan bağlantı ve tanınmayan hata "bilinmiyor, yenile" der.
- Gerçek hesapta yalnız okuma denendi: üç proje 1,6 sn, bir projenin yayınları 3,4 sn. İşlem seçenekleri aracın kendi yardım
  metniyle karşılaştırıldı.
- Ölçülmedi: gerçek sitede Redeploy, Roll back ve Go live with latest; Vercel'in ücretli planı.
- **Canlı (27 Aralık):** v0.22.0 yayında, CI 18/18, iki ayrı temiz derleme bayt bayt aynı. Kullanıcının PC'sinde v0.21.0'ın üstüne
  kuruldu ve açıldı. Yalnız masaüstü değişti; iki sunucu v0.19.0'da kaldı.
- **Menüden karta (27 Aralık, kullanıcı kararı):** Vercel yan menüden kalktı, Servers'ta sunucuların yanında kart oldu. Kayıtlı
  sunucu yokken de görünür; yoksa sayfaya giden yol kalmazdı.
- **Canlı (27 Aralık):** v0.22.1 yayında, CI 18/18, iki ayrı temiz derleme bayt bayt aynı. Hetzner 31, GCP 45 saniyede v0.19.0'dan
  yükseldi; her biri iki yerden yoklandı, 349 ve 267 isteğin hiçbiri düşmedi. Anahtarlar, izinli depolar ve konteynerler aynı kaldı.

## K-178 — Masaüstünde Railway ve platform listesi (2026-12-27)

Tasarım: [2026-12-27-masaustu-railway-design.md](specs/2026-12-27-masaustu-railway-design.md). Kodu Claude yazdı, Codex inceledi.

- **Servisler Railway'de kalır, Kadran'dan yönetilir** (kullanıcı kararı). Kurulu `railway` aracı çalıştırılır; jeton okunmaz, ortam
  değişkenleri hiç istenmez.
- **Proje, ortam ve servis her çağrıda verilir.** Eksik olanı araç klasöre bağlı projeden tamamlar ve başka bir uygulamaya dokunabilirdi.
- **"Deploy latest" kaynağın son halini derler** (`--from-source`); onsuz araç eski derlemeyi yeniden yayınlar. Araçta geri alma komutu
  yok, düğmesi de yok.
- **Platformlar "Add a server" listesinde de var** (kullanıcı isteği: kart görünüp listede görünmemesi çelişkiydi). Sunuculardan ayrı
  grupta durur; seçilince SSH alanlarının yerine kurulum ve giriş komutu gelir. Kadran bu komutları çalıştırmaz, kopyalatır.
- Vercel ve Railway aynı kartı, aynı işlem takibini ve aynı komut satırını kullanır.
- Gerçek hesapta yalnız okuma denendi: iki proje 2,5 sn, bir servisin yayınları 1,7 sn, günlüğü 1,9–2,6 sn.
- **Codex'in bulduğu iki açık:** onay kutusu açıkken gelen yeni yayına Restart uygulanabiliyordu ve adı değişen ortam eski adıyla
  onaylanıyordu. Servis artık onaydan önce ve sonra, proje ve ortam adıyla birlikte yeniden okunur.
- **Sayfa kapalıyken biten işlemin sonucu saklanır** ve sayfa açılınca bir kez gösterilir; Vercel'de de.
- Mutasyon: `mutate-desktop.sh` 193, hepsi yakalandı. İkisi ilk koşuda ölçülemedi ya da yakalanmadı, düzeltilip ayrıca koşuldu.
- Ölçülmedi: gerçek serviste Deploy latest ve Restart; oturumu kapalı aracın yanıtı.
- **Canlı (27 Aralık):** v0.23.0 yayında, CI 18/18, iki ayrı temiz derleme bayt bayt aynı. Kullanıcının PC'sinde v0.22.1'in üstüne kuruldu ve
  açıldı. Kadran açıkken sessiz kurulum hiçbir dosyayı değiştirmeden durdu; pencere kapanınca geçti. Sunucular v0.22.1'de kaldı.

## K-177 — Oturum seçenekleri: yalnız SSH, 7 gün, 8 saat (2026-12-27)

Tasarım: [2026-12-27-oturum-secenekleri-design.md](specs/2026-12-27-oturum-secenekleri-design.md). Kodu Claude yazdı, Codex inceledi.

- **Süre sunucuda durur ve jetona sunucu yazar.** İstemci kendi süresini uzatamaz. Yükseltme hiçbir sunucunun davranışını değiştirmez.
- **7 günde geri alınamaz işlemler taze kod ister**, her seferinde. Liste tek yerde (`internal/api/freshcode.go`); listede olmayan
  yöntem kod İSTER sayılır ve test eksik kalanı bulur. Elle yedek de listede: yalnız en yeni
  yedekler saklanıyor, art arda alınanlar eskileri siler.
- **Uygulama ayarı değiştirmek kod istemez.** Çalınmış 7 günlük oturum ayarı değiştirebilir, yayın yapabilir ve ortam değişkenlerinin
  değerlerini okuyabilir; silemez, geri yükleyemez. Rehberde ve kartta yazılı.
- **7 günlük jeton `v2`.** Eski sürüme dönen sunucu onu reddeder; yoksa taze kod denetimi olmadan 7 gün geçerdi.
- **Seçenek yalnız kodun doğrulandığı kuruluma yazılır** (imza anahtarı ve kuşak aynıysa) ve kuşağı artırır: eski jetonlar düşer.
- **İstemci hangi işlemin kod istediğini bilmez.** Sunucu işlemi başlatmadan "fresh code needed" der; kod sorulur, çağrı BİR kez
  yinelenir (yanlış kod kilide sayılır). Akışlarda ret ilk okumada gelir, akış kodla yeniden açılır. Kod yazmak komutun süresinden
  yemez. Soran bağlantıda değil bağlamda taşınır: masaüstü konsolu bağlantıyı komutlar arasında paylaşıyor.
- **7 gün seçmek TOTP'yi yarım açmaz:** seçeneği bilmeyen sunucu kurulumdan önce bulunur.
- **Masaüstü düğmeleri kodu kendileri sormaz**, aynı komutu konsola yazar. Konsol satırına yanlışlıkla yazılan kod geçmişe girmez.
- Kurtarma kodu, sonra reddedilen bir işlemde de yanar; istemden önce söylenir.
- **Kod yazılırken ekranda görünür** (Codex gizlensin dedi, uygulanmadı): tek kullanımlık ve hemen harcanıyor; görmeden yazılan yanlış
  kod ise kilide sayılırdı.
- **Codex'in bulduğu açıklar:** `backup create 123456` gibi satırdaki kod geçmişe düşüyordu; destek sorusu zaman aşımına uğrarsa TOTP
  yarım açılabiliyordu; vazgeçilen çağrı kod gelince yine yapılabiliyordu; istem Ctrl+C ile bitmiyordu. Hepsi kapandı.
- **Canlı (28 Aralık):** v0.24.0 yayında, CI 18/18, iki ayrı temiz derleme bayt bayt aynı. Hetzner 37, GCP 66 saniyede v0.22.1'den yükseldi;
  anahtarlar, izinli depolar ve konteynerler aynı, `caddy` yeniden başlamadı. Hetzner'ın sitesi iki yerden 345 istekte hep yanıt verdi. GCP'nin sitesi
  Hetzner'dan 148 istekte hep yanıt verdi; PC'den 101 isteğin 5'i 3 saniyede yanıt almadı. Aynı saniyelerde öteki uçtan yanıt geldiği
  için PC ile GCP arasındaki yol sayıldı, kanıtlanmadı. PC'de v0.23.0'ın üstüne kuruldu ve açıldı.
- Ölçülmedi: gerçek sunucuda `session policy`; seçimi kullanıcı yapacak.

## K-179 — Masaüstü: girişsiz görünen, dolu sayfalar (2026-12-28)

Tasarım: [2026-12-28-masaustu-uygulamalar-design.md](specs/2026-12-28-masaustu-uygulamalar-design.md). Kodun ilk parçasını Codex,
kalanını Claude yazdı; Codex üç tur inceledi. İlk tur: kritik yok, 4 yüksek, 11 orta, 6 düşük. Sonraki iki tur düzeltmelerin kendi
hatalarını buldu (4 yüksek, 4 orta, 3 düşük); hepsi düzeltildi.

- **Oturum dolunca sayfa boşalmaz** (kullanıcı isteği). Sunucuda hiçbir şey açılmadı: PC son okuduğu listeyi DPAPI ile şifreli saklar ve
  yaşını yazar. Alanlar tek tek kopyalanır; ortam değişkeni, günlük, jeton ve alarm metni dosyaya girmez. 30 gün sonra silinir.
- **"Site açık mı" PC'den ölçülür.** Alan adı sunucudan geldiği için güvenilmez: özel ve yerel adreslere bağlanılmaz, denetim bağlanılan
  adreste yapılır, yönlendirme izlenmez.
  - Düğme ekranda yazan alan adıyla çağırır; sunucudaki ad bu arada değiştiyse Kadran açmaz, "listeyi yenile" der.
- **"Alarm yok" ve "her şey yolunda" yalnız okunduysa yazılır.** Durum, uygulamalar ve alarmlar ayrı ayrı okunur: biri düşünce ötekilerin
  sonucu atılmaz, okunamayan liste boş liste sayılmaz.
  - Yenilerken eski uyarılar ekranda kalır. Vercel ya da Railway aracı daha aranırken de "her şey yolunda" yazılmaz.
- **Onay kutusu listeyi yenilemekle kapanmaz, dayandığı bilgi değişince kapanır.** Yayında depo ve dal, geri almada canlı sürüm. İlk
  hâlinde biten her işlem o sırada açık olan kutuyu kapatıyordu (yük altında düşen duman testi buldu); ilk düzeltme ise eski bilgiye
  verilmiş onayı geçerli bırakıyordu (Codex buldu).
- **Sertifika günü ve DNS yeri aynı ölçümden gelir.** Araya vekil giren alan adı "başka yere bakıyor" çıkar; bu hata sayılmaz.
- **Bütün sayfalar aynı envanteri okur.** Önce her sayfa kendi okuyordu ve aynı siteyi farklı gösterebiliyordu.
- **Yeni sürüm yalnız düğmeyle sorulur.** Kadran github.com'a kendiliğinden bağlanmaz. Son sürüm adresinin yönlendirmesi okunur, etiketi
  dar bir kalıba uymazsa yok sayılır; indirme ve kurma tarayıcıda, kullanıcıda kalır.
- **Bildirim bildirim alanındaki simgeyle gösterilir**, Wails'in toast'ıyla değil: o, çalışan ikilinin yolunu COM sunucusu olarak kayıt
  defterine yazıyor ve metni kaçışsız XML'e koyuyor. Yoklama Go'da, dakikada bir; pencere küçükken de sürer.
  - Sunucunun ilk okuması başlangıç noktasıdır, açık alarmlar bildirilmez. Düşen okuma bilineni silmez. Tur başına tek bildirim.
  - Alarm kimliği ve başlangıç zamanıyla tanınır: kapanıp yeniden açılan alarm yeniden bildirilir.
  - Parmak izi ve bilinmeyen tür bildirime yazılmaz: kilit ekranında görünebilir.
  - Ölçüldü (Windows 11, ekran kilitli): Windows üç denemede de "gösterildi" iletisini verdi, ~8 ms. Gözle bakılmadı.
- **Her düğmenin testi var** (kullanıcı isteği). Duman testi kaynaktaki bütün düğmeleri sayar; basılmayan, adsız ya da simgesiz düğme
  testi düşürür. İlk sayımda 36 düğme adsızdı ve 24'üne hiç basılmıyordu.
- **Logolar simple-icons'tan (CC0).** Orada olmayan on bir sağlayıcı kendi renginde nötr simge taşır; logo uydurulmadı.
- **CI:** masaüstünün mutasyonları iki betiğe, iş sekiz parçaya bölündü (K-164). v0.24.0 koşusunda en uzun parça 35 dakikaydı.
- **Süresi dolan bildirim yenisini de kapatıyordu.** Zamanlayıcı ekranda hangi bildirim varsa onu siliyordu; hemen önce gelen hata hiç
  görülmeyebiliyordu. Artık her bildirim yalnız kendini kapatır. Üçüncü CI koşusu bu yüzden düşmüş olabilir: belirtiye uyuyor, ama düşüş bu
  bilgisayarda yeniden üretilemedi.
- **CI dört koşuda yeşile döndü.** İlk üçünü düşürenler: 1024 piksellik CI ekranında açılamayan geniş pencere, duman testinin kendi
  sunucusunda kilitlenen boru ve yukarıdaki bildirim. Son koşuda 21 iş, bütün mutasyonlarla birlikte geçti; en uzun parça 16 dakika.
- **Canlı (28 Aralık):** v0.25.0 yayında, sürüm koşusu 21/21, iki ayrı temiz derleme bayt bayt aynı. Sunucuda değişen bir şey yok,
  yükseltilmediler.
- Ölçülmedi: gerçek sunucuda yeni sayfalar, Windows 10, bir insanın gördüğü bildirim, gerçek sitelerde Vercel ve Railway işlemleri.

## K-180 — Canlı trafik ve ziyaretçi adresleri (2026-12-28)

Kullanıcı isteği: sunucuya gelen trafik canlı görünsün, **ziyaretçilerin IP adresleri de**. Tasarım:
[`2026-12-28-canli-trafik-design.md`](specs/2026-12-28-canli-trafik-design.md). Codex iki turda inceledi.

- **Sayaçlar Kadran'ın Caddy derlemesinde, bellekte.** Diske yazılmaz, yeni servis, port ve yetki yok; executor değişmedi. Okuma yolu:
  masaüstü → SSH → kadrand → aracı (`kadran-proxy`, yalnız sabit sorgu) → Caddy.
- **IP kişisel veridir.** Yalnız sayfa onları gösterirken ve sonrasında en çok 30 saniye toplanır; son istekten en çok bir dakika sonra
  silinir. Uygulama başına 16 adres. Veritabanına, yedeğe, günlüğe ve PC'ye yazılmaz. Masaüstünde pencere gizlenince, okuma düşünce ve
  konsoldan çıkış yapılınca ekrandan ve bellekten silinir; yoldaki yanıt onları geri getiremez. Görünümü sıfırlamak "gizle" seçimini açmaz.
- **Adres bağlantıdan okunur.** `X-Forwarded-For` uydurulabilir. Cloudflare arkasındaki sitede Cloudflare'in adresi görünür, sayfa bunu yazar.
- **Ters vekilin günlüğünde istek ayrıntısı yoktur.** Kendi günlük biçimimiz (`build/caddy/privatelog`) ziyaretçinin adresini, sorgu
  metnini ve başlıkları yazmaz. 172.16/12 kalır: ulaşılamayan konteyneri o söyler ve internetten gelen bir ziyaretçinin adresi olamaz.
  v0.25.0 ve öncesinde uygulamaya ulaşılamayan istek sunucunun günlüğüne bu üçüyle yazılıyordu; onu yalnız sunucunun yöneticileri okur.
- **Ölçülmeyen şey sayı olarak gösterilmez.** Süresi ölçülen yanıt yoksa süre yazılmaz; 4xx sayısı kısaltılmış kod listesinden değil
  sayaçtan gelir; bir dakikadan uzun yanıtta p95 "bir dakikadan uzun" der. Reddedilen CONNECT uzun bağlantı sayılmaz.
- **Okuma hatası `Internal` döner**, `Unavailable` değil: sidecar `Unavailable` görünce ortak SSH bağlantısını kapatıyor ve o sırada süren
  bir dağıtımı düşürürdü.
- **Yeni Caddy ikilisi, çalışan hiçbir şeye dokunulmadan denetlenir.** Önce yerine konup sonra bakılıyordu; düşen bir kurulum diskte yanlış
  ikili bırakır, Caddy'nin ilk yeniden başlaması bütün siteleri kapatırdı. Eski adlı kurulumun göçü de bu denetimden sonra başlar.
- **Gerçek yükseltme denendi** (v0.25.0 → bu sürüm; WSL'de ayrı bir Ubuntu 24.04, systemd ve Docker'la, canlı bir HTTPS uygulaması
  varken): kurulum 8,4 saniye, saniyede on istekte site 0,3 saniye kapalı, 28 denetim geçti. Yanlış Caddy ile kurulum durdu; çalışan süreç,
  diskteki ikili ve kadrand eski hâlinde kaldı.
  - Aynı kurulumda: 20 istek 20 sayıldı, 12'si doğru adresle; düşük uygulamada 502 sayıldı ve günlükte sorgu, çerez, adres, yol yoktu.
    kadrand ve aracı durmuşken site açık kaldı.
  - Aynı sürümün boş bir sunucuya ilk kurulumu: 10,3 saniye, 28 denetim.
  - WSL çekirdeğinde `io.weight` yok; o sınır yalnız denemede çıkarıldı. Sertifika kendinden imzalıydı.
- **Bedeli** (aynı Caddy'de sayaçlı ve sayaçsız rotaya sırayla 60.000'er istek): ortancada 2,3 µs, p95'te 1,8 µs. 150.000 farklı yoldan
  sonra bellek 1,1 MB arttı.
- **Canlı (28 Aralık):** v0.26.0 yayında, sürüm koşusu 21/21, iki ayrı temiz derleme bayt bayt aynı. İki sunucu da v0.25.0 atlanarak
  v0.24.0'dan yükseltildi, ikisinde de 28 denetim geçti ve beş servis çalışıyor. Yükseltme sırasında site iki ayrı yerden yoklandı:
  Hetzner 42 saniye sürdü, 341 istekten 1'i yanıtsız kaldı; GCP (e2-micro) 88 saniye sürdü, 267 istekten 2'si yanıtsız kaldı.
  Yeniden başlatma yapılmadı.
- Hetzner'de Traffic sayfası canlı istek sayılarını gösterdi (28 Aralık, kullanıcının ekran görüntüsü). Ziyaretçi adresi henüz görülmedi.
- Ölçülmedi: e2-micro'da ek süre, ziyaretçi adresleri, Cloudflare arkasında bir site.

## K-181 — Yayındaki uygulamayı silmek (2026-12-28)

Canlı sürümü olan uygulama hiçbir yoldan silinemiyordu; denemelik bir uygulama da sunucuda kalıyordu.

- **`kadran app delete -live <app>`.** Düz silme eskisi gibi reddeder ve bu komutu söyler. Eski sunucu yeni alanı tanımaz ve yine reddeder.
- **Her seferinde yeni kod.** Oturum seçeneği ne olursa olsun (K-177); TOTP kapalıysa silinmez. Çalınmış bir oturum uygulamayı silemez.
- **Kod, uygulamanın sırası alındıktan sonra denetlenir** ve oturum aynı TOTP okumasıyla yeniden doğrulanır: beklerken değişen bir
  ayar eski oturumu geçerli bırakmaz.
- **Koruduğu şey uygulamanın kendisidir.** Yönetici oturumu alan adını (`app update -domain ""`) bugün de kodsuz boşaltabilir; site kapanır
  ama uygulama, sürümleri ve kayıtları kalır. O yola kod istemek ayrı bir karardır.
- **Alan adı boş kayıtta da vekile gidilir.** `app update -domain ""` kaydı önce yazar; vekile ulaşamadıysa eski rota duruyordur ve silinen
  konteynerin adresine bakardı (Codex buldu).
- **Önce rota kalkar, sonra canlı sürüm kapanır** (`TakeOffline`, uzlaştırıcının kilidi altında). İlk sürümde tersiydi: yarıda kalan
  bir silme, site hâlâ açıkken kodsuz bitirilebiliyordu (Codex buldu).
- **Masaüstünde düğme komutu konsola yazar.** Kod zaten orada sorulur; ayrı bir onay penceresi iki kez onaylatırdı.
- Aynı gerçek kurulumda denendi: düz silme, TOTP kapalıyken `-live` ve yanlış kod siteyi açık bıraktı; doğru kodla rota, iki konteyner ve
  kayıtlar kalktı, denetim zinciri sağlam.

## K-182 — Otomatik dağıtım (2026-12-28)

- `app auto-deploy on <app>` için github.com deposu, kadran-git ve yeniden bağlantı gerektirmeyen bir GitHub bağlantısı gerekir.
  Sunucu uygulama kilidini alınca önce `heads/<dal>` ucunu, ardından GitHub depo kimliğini okur. İkisini tek UPDATE ile kaydeder.
  Kimlik pozitif olmalıdır. Eski kadran-git bu çağrıyı desteklemiyorsa izleme açılamaz.
- Açma isteği yöneticinin daha önce gördüğü dala bağlı değildir. Bu arada başka bir yönetici dalı değiştirirse
  komut çıktısı ve panel gerçekten izlenen dalı gösterir. İzleme açıldıktan sonra uygulamanın dalı izlenen daldan
  farklıysa yoklama durur. Sunucu, sahip veya depo adı değişince izleme kapanır ve depo kimliği sıfırlanır.
  `app auto-deploy off <app>` bağlantı gerektirmez ve kimliği sıfırlar.
- Döngü her uygun uygulamanın kilidini en çok beş saniye bekler. Süre dolarsa sorgu, kayıt veya ek bekleme olmadan
  sıradaki uygulamaya geçer. Kilit altında ayarı yeniden okur ve izleme etkinse dal ucunu bir kez sorgular.
  Silme işlemi rota veya konteynerlere dokunmadan önce izlemeyi kapatır. Aynı adla yeniden kurulan uygulamada
  yeni kayıt esas alınır. Sorgu hatalarındaki bekleme uygulamanın örneğine ve ayar kuşağına bağlıdır.
- Elle dağıtım ve geri alma görülen ucu ve kuşağı korur. Uç değiştiğinde o SHA için herhangi bir sürüm kaydı varsa
  döngü ucu kaydeder ve dağıtımı atlar. Bu kural başarısız derlemeleri ve geri alınmış sürümleri de kapsar.
  Kilidi beklerken elle dağıtılan yeni uç için eski commit yayımlanmaz.
- Yalnız yeni bir dağıtım başlayacaksa döngü uç sorgusundan sonra, ucu kaydetmeden önce depo kimliğini okur.
  Kimlik okunamazsa denetim başarısız olur. Kayıtlı kimlik sıfırsa veya kimlik değişmişse aynı uyarı
  `check_error` alanına ve otomatik dağıtım alarmına yazılır. Her iki durumda da uç kaydedilmez ve dağıtım başlamaz.
  Derleyici kaynak kodunu SHA ile aldığı için yürütücünün izin listesi değişmedi.
- Otomatik dağıtımdan önce uç ve `running` tek SQL yazısıyla kaydedilir. Yalnız `Deploy` çağrısına 45 dakika tanınır.
  Süre dolduğunda sonuç `timed_out` olur ve döngü sıradaki uygulamaya geçer. Üst bağlam iptal edilirse sonuç
  `interrupted` olur ve tur durur. İki durumda da `success`, `drain_failed` ve `proxy_pending` korunur.
  SQLite dosyasını kapatıp açan testte sürüm kimliği korundu, sonuç `interrupted` oldu ve aynı uç için derleyici çağrılmadı.
- GitHub hız sınırında bekleme süresi gRPC `RetryInfo` ile taşınır. Döngü en çok bir saat, süre yoksa beş dakika bekler.
- Gerçek kurulumda denendi (28 Aralık, atılacak bir Debian makinesi, tek uygulama; dal ucunu ve hataları veren bir GitHub taklidi,
  kaynak kodu gerçek GitHub'dan):
  - Yeni commit 25 sn sonra görüldü, 66. saniyede yayındaydı; o sırada siteye giden 949 isteğin hepsi yanıt aldı.
  - Bozuk derlemede, derleme sırasında kadrand yeniden başlatılınca ve `kill -9` ile öldürülünce eski sürüm yayında kaldı, aynı commit
    bir daha denenmedi.
  - Hız sınırında bekleme bitene dek yeni istek gitmedi. Başka depoyu gösteren ad dağıtılmadı ve alarm açtı; kapatıp açınca sürdü.
  - Elle dağıtım kilidi tutarken 80 saniyede hiç sorgu gitmedi; bu arada gelip geri alınan commit hiç dağıtılmadı.
  - Süre sınırı 75 saniyeye indirilmiş derlemeyle ölçüldü: hiç bitmeyen kaynak indirmesi `timed_out` ve alarmla kapandı, hemen ardından
    elle dağıtım 43 saniyede bitti.
  - Docker 29.1.3 iptal edilen derlemenin git sürecini öldürmüyor: takılan indirme, sunucu bağlantıyı bırakana dek 171 saniye yaşadı.
    Bağlantı hâlâ asılıyken başlatılan yeni dağıtım 46 saniyede yayına girdi, yani kuyruğu tutmuyor. Bilinen kusur olarak kaldı.
    Süren `RUN` adımı ise istemci kopunca 2 saniye içinde öldü.
  - `kill -9` ile yarım kalan sürüm listede "building" kalır (otomatik ve elle dağıtımda ölçüldü). Yayını ve sonraki dağıtımı etkilemez.
- Masaüstünde Applications satırındaki işaret filo yoklamasından, ayrıntı ve geçmiş aynı `AppGet` yanıtından gelir.
  Eski sunucuda alan yoksa durum bilinmiyor olarak gösterilir. Düğmeler seçili sunucunun konsoluna komutu yazar.
  Kullanıcı çalıştırınca mevcut onay ve kod denetimleri uygulanır.
- **Canlı (28 Aralık):** v0.27.0 yayında, sürüm koşusu 21/21, iki ayrı temiz derleme bayt bayt aynı. Hetzner 38, GCP 49 saniyede
  v0.26.0'dan yükseldi; ikisinde 28 denetim yeşil, yeniden başlatma yok. İki yerden yoklama: GCP'de 263 istekte kayıp yok; Hetzner'de 332
  istekten biri zaman aşımına uğradı (PC'den, kurulum bittikten 35 sn sonra; öbür yoklama o sırada yanıt aldı).
- Ölçülmedi: canlı bir uygulamada otomatik dağıtım; şimdiye kadar yalnız deneme makinesinde koştu.

## K-183 — Dolu Overview, yeni simgeler ve düz seçim ışığı (2026-12-28)

Kullanıcı arayüzü boş ve sert buldu; ServerOS'un renklerini, dolu simgelerini ve seçim animasyonunu beğendi. ServerOS AGPL-3.0:
yalnız görünüşü ölçüldü (renk, boşluk, süre), kodu alınmadı.

- **Koyu tema hafif mor-lacivert.** Bütün griler aynı tona çekildi; cam kenar çubuğu ve cam çerçeve kaldı (koyuluk %20).
  Ölçülen karşıtlık: soluk yazı 8,2, odak halkası 8,2, düğmedeki beyaz yazı en az 4,9, grafik renkleri en az 4,6.
- **Simgeler Phosphor 2.1.1 (MIT).** Elle çizilen simgeler bırakıldı. `scripts/vendor-icons.mjs` sabit sürümü sha256 kilidiyle indirir ve
  tek dosya üretir; çalışma zamanı bağımlılığı yok, lisans metni bildirim dosyasında. 36 çizimin yolu paketteki ile GitHub'daki
  ana dalda birebir aynıydı. Yer ve konu dolu, eylem kalın çizgi. `>_` işareti Kadran'ın kendi çizimi olarak kaldı.
- **Seçim kaymıyor.** Kabarık ve kayan gösterge (K-163) kalktı: seçili satırın zemini, yazısı ve simgesi 150 ms'de birlikte aydınlanır.
  Sekme, ayar bölümü ve arama satırı aynı ışığı kullanır. Ölçüm yapan bileşen ve hesabı silindi.
- **Overview gerçek veriyle dolu.** Altı karo, dikkat isteyenler, canlı trafik, siteler tablosu (sorunlu olan önce, en çok sekiz satır),
  sunucular ve platformlar, son dağıtımlar, son işlemler, sertifikalar, yedekler.
- **Okunamayan değer sıfır ya da "sorun yok" sayılmaz.** İlk sürüm giriş isteyen sunucuya "0 uygulama", girişsiz platforma "Connected",
  hiç okunamayan listeye "All working" yazıyordu; düşen okumanın eski trafiğini de canlı gösteriyordu (Codex buldu). Şimdi "—" ya da
  nedeni yazar. Sunucu yalnız en çok istek alan 50 uygulamayı bildirir: listede olmayan site 51. sıradaysa "—" kalır, 0 yazılmaz.
- **Dağıtım karosu uygulama sayar, dağıtım değil.** Her uygulamanın yalnız son dağıtımı bilinir; bütün geçmişi okumak uygulama başına ayrı
  bir istektir ve açılış sayfasında küçük sunucuyu yorar. Tam liste Deployments sayfasında.
- **Kart çift çerçeveli.** Başlık ve alt satır dışta, içerik kendi yüzeyinde. Overview, Servers ve sunucu menüsüyle başladı;
  Vercel, Railway, Databases, Backups ve sunucunun Applications kartları aynı yapıya geçti. Açılan geçmiş ve günlük ikinci bir iç yüzeydir.
- **Sunucu menüsü** sayıları, yükü (CPU, bellek, disk) ve künyeyi gösterir; GitHub satırında GitHub'ın kendi logosu var. Oturum yoksa
  ölçerlerin yerinde giriş düğmesi durur.
- Kırmızı durum etiketi kendi zemininde 4,48, satırın üstüne gelince 4,03 karşıtlıktaydı; yazı rengine yaklaştırıldı, en az 4,86.
- Dağıtım karosu da aynı kurala uyar: bir yer okunamadıysa ve bu hafta bilinen dağıtım yoksa "0" değil "—" yazar; "Needs attention"
  o durumda "her şey yolunda" yerine kaç yerin okunamadığını söyler.
- Konsolda biten komuttan sonra uygulama sayfası dalı yeniden okur, açık form korunur. Okuma düşerse Deploy kapalı kalır, yanında Retry
  durur: eski dalla dağıtım penceresi açılmaz.
- Dar pencerede sunucu menüsünün ölçerleri gizlidir ve artık sorulmaz. Durum sayfası açıkken menü kendi okumasını sürdürür (5 saniyede
  bir, uygulamasız); aynı sayıyı iki yer okur, bilerek bırakıldı.
- **"Add server" yerine "Connect machine", içinde iki yol.** Yeni sunucuda adres yazılır, kurulum satırı ondan üretilir (`root` ise
  `kadran bootstrap`, başka hesapsa `-sudo`) ve kopyalanır; bitince Connect aynı makineye `kadran-client` ile bağlanır. Kadran kurulumu
  kendisi çalıştırmaz ve "bekleniyor" demez: sunucuda onu haber verecek bir şey yok. Seçenek, boşluk ya da kabuk karakteri taşıyan
  yazıdan komut üretilmez. Kurulu sunucu için eski tek alan ikinci sekmede durur.
- Duman testinin bir koşusu CPU ölçerini beklerken düştü, aynı kod sonraki koşuda geçti. Neden kanıtlanmadı; üstü örtülen pencerede
  yoklamalar durduğu için zaman aşımı iletisi artık pencerenin gizli olup olmadığını söyler.

## K-184 — Yüzen konsol: komut blokları ve öneriler (2026-12-28)

Kullanıcı `>_` düğmesini beğendi, açılan paneli beğenmedi. Davranış ve gizli değer kuralları K-169'daki gibi kaldı; değişen görünüş ve üç
yeni düğme.

- **Panel sayfanın üstünde yüzer, sayfayı itmez.** Sayfanın sonuna panelin yüksekliği kadar boşluk eklenir: altta kalan satırlar
  kaydırılıp görülür. Bildirim panelin üstüne çıkar.
- **Cam, K-163'ün bilinçli istisnası.** İçerik opak kalır; yalnız konsol kartı arkasını bulanık gösterir. Koyuluğu en az %80, saydamlık
  istemeyen sistemde opak. Açılırken saydamlık değişmez, yalnız konum: denendi, solarken bulanıklık düşüp yazılar üst üste biniyordu.
- **Her komut bir blok:** sunucunun logosu ve adı, arıtılmış komut, süre, sonuç (Done / Exit n / Stopped), kopyala, katla. Blok ayrı bir
  kayıt değildir, tamponun yankı satırlarından türetilir; gizli kart yine ayrı durur. Son komut açık, altı satırdan uzun eskiler kapalı
  gelir; kullanıcının seçimi kalır.
- **Durdurulan komut hata sayılmaz.** Kullanıcının durdurduğu blok kırmızı değil "Stopped" yazar; sıfırla bittiyse "Done".
- **Yazarken öneri yerelden gelir.** Go'ya sunucu adı boş gider: uygulama adı için ssh açan yol (`appNames`) böyle hiç çalışmaz. Her
  tuşta ssh açmak hem yavaş olurdu hem düşen girişlerle fail2ban'i tetikleyebilirdi. Uygulama adlarını yalnız Tab ister. Komut bir kod
  beklerken öneri sorulmaz: yazılan metin köprüye yalnız yanıt olarak gider.
- **Kopya sınırı 1.024'ten 65.536 karaktere çıktı** (`guard.MaxCopy`). Daha uzun çıktının sonu, satır başından kopyalanır.
- Varsayılan yükseklik 240'tan 340'a çıktı; kayıtta tam 240 duran değer hiç seçilmemiş sayılır. En küçük pencerede (520 px) panel 308'e
  iner ki gizli kart üstüne sığsın.

**İnceleme (Codex, 28 Aralık), düzeltilenler:**
- `-env` ve `-build-arg` değerleri blok başlığında açık yazılıyordu (geçmişte zaten gizliydi). İlk düzeltme düzenli ifadeydi ve tırnaklı
  bayrağı (`"-env"`) kaçırdı (ikinci inceleme). Şimdi arayüz satırı Go gibi böler (`consoleRedact.ts`); iki taraf aynı örnek dosyasını
  koşar (`internal/console/testdata/redact.json`). Araya `-s` girince (`-env -s=sunucu TOKEN=…`) değer geçmişte de açık kalıyordu:
  Normalize `-s`'yi sonradan söküyor (üçüncü inceleme; v0.27.0'da da vardı). Satır artık `-s`'li ve `-s`'siz iki kez okunur. Go'nun reddedeceği denetim karakterli satırın o karakterden sonrası hiç gösterilmez.
- Gizlenecek bir değer yazılmışsa satır ne yazarken ne Tab'la öneri için gönderilir; bu satırda tamamlama çalışmaz.
- Go yanıtı reddedince (görünmez karakter gibi) konsol komutu unutuyordu: yeniden yazılan kod yeni komut sanılır, geçmişe düşerdi. Artık
  böyle bir yanıt gönderilmeden reddedilir, istem açık kalır; Go'nun reddettiği yanıtta da komut sürüyor sayılır.
- Bitmiş komutun gecikmiş çıktısı yeni komutun bloğuna, dolayısıyla onun kopyasına giriyordu. Kendi bloğuna giriyor. Bloğun başlığı
  5.000 satır sınırıyla düşmüşse gecikmiş çıktı atılır (bilinen sınır).
- Başlığı 5.000 satır sınırıyla düşen blok katlanınca açacak düğmesi kalmıyordu; hep açık.
- Satırın ortasında istenen Tab adayı satırın sonuna giriyordu; geç gelen yanıt değişmiş satıra ya da taşınmış imlece uygulanabiliyordu.
- Gizli kart açıkken gelen bildirim kartın üstüne düşüyordu; kart açıkken bildirim konsolun içinde durur (duman testi ölçer).
- Pencere arka plana geçince sağlayıcı listesi ve veritabanı menüsü kapanıyordu (duman testi tam o anda düştü; olay taklit edilip
  doğrulandı). Artık yalnız odak gerçekten çıkınca kapanır.
- Bugün seçilen 240 px kayıtta "hiç seçilmemiş" sayılıyordu; Save 241 yazar.

## K-185 — Integrations: bildirim kanalları, Gmail ve durum dosyası (2026-12-28)

**İstek (kullanıcı):** dış hizmetler tek sayfada olsun; e-posta yerine Gmail; Vercel ve Railway bu sayfada durmasın. Tasarım
`docs/specs/2026-12-28-integrations-design.md`, kullanıcı aynı gün onayladı. Bu kayıt göndericiyi, CLI komutlarını, durum
alanını ve masaüstü sayfasını anlatıyor.

**Kararlar:**
- **Anahtarlar yönetici SSH'ıyla yazılacak**, kadrand onları görmeyecek (K-108'in kararı sürüyor) **(kullanıcı)**.
- **Her kanalın kendi imleci, servis imleci ve servis durumu var.** Kanal kendi alt kabuğunda koşar: Gmail'in parolası iptal edilince
  Telegram alarmı bir kez alır, Gmail düzelince kaçırdığını alır. Telegram'ın dosyaları eski yerinde; yükseltme bekleyen alarmı yutmaz.
- **Nabız (K-109) en az bir kanal çalışıyorsa atılır.** Bütün kanallar şart olsaydı bozuk bir Gmail parolası "sunucu öldü" derdi.
- **Bozuk yapılandırma yalnız kendi kanalını durdurur.** Eskiden bozuk Telegram anahtarı bütün koşuyu durduruyordu. Koşu yine başarısız
  biter ve sebebi journal'a yazar.
- **Gönderici her sunucuya kurulur**, zamanlayıcısı kapalı. Eskiden yalnız elle kurulmuş sunucuda vardı (GCP'de yoktu); kanalı bağlayan
  komut onu orada bulamazdı. K-138'in kuralı sürüyor: kurulum zamanlayıcıyı ne açar ne kapatır.
- **Önce deneme mesajı, sonra dosya.** `kadran notify` yeni değerleri geçici dosyaya yazar, göndericiyi birimin kısıtlarıyla koşturur;
  mesaj gitmezse eski dosya yerinde kalır. Dosyada yalnız o kanalın satırları değişir, `HEARTBEAT_*` ve öbür kanal korunur.
- **Eski gönderici reddedilir** (`kanallar` sorusuna yanıt vermiyor): v0.27'ninki Gmail'i tanımadan Telegram'a deneme atıp "oldu" derdi.
- **Gmail'in değerleri dar biçimle denetlenir** (16 küçük harf, düz e-posta adresi): curl'ün yapılandırmasına tırnak içinde giriyorlar,
  tırnak ya da satır sonu yeni bir curl seçeneği eklerdi. Hiçbiri argümana yazılmaz.

**Ölçülenler (28 Aralık):**

| Soru | Sonuç |
|---|---|
| Gmail'e hangi kapıdan çıkılıyor | Hetzner'de 25 ve 465 zaman aşımı, 587 açık; GCP'de 465 ve 587 açık. İkisinde 587'de TLS 1.3 |
| `RuntimeDirectory` ile durum dosyası (systemd 255) | Olmadı: `DynamicUser` ile `/run/private` (0700) altında, başka kullanıcı "Permission denied" aldı |
| `StandardOutput=file:/run/…` | Dosyayı systemd açıyor (root, 0644); başka kullanıcı okuyor, betik adıyla açıp yazamıyor. Koşular arasında kesilmiyor, bu yüzden satır hep 512 bayt |
| Gerçek birim, bütün kısıtlarıyla, sahte anahtarlar | Telegram 401, Gmail "Login denied" (curl 67); durum `telegram:auth gmail:auth`; journal'da parola ve anahtar 0 kez |
| `kadran notify`, gerçek CLI + ssh + systemd 255 (WSL) | Gerçek Google ve Telegram uydurma anahtarı reddetti, dosya oluşmadı. Sahte `curl` ile iki kanal bağlandı, denendi, tek tek kapandı: dosya 0600 root, zamanlayıcı ilk kanalla açıldı, sonuncuyla kapandı, journal'da gizli değer 0 |
| `systemd-run -p "IPAddressDeny=localhost link-local multicast"` | Reddetti ("Failed to parse IP address prefix"): birim dosyasında geçerli olan satır komutta geçmiyor. Her ad ayrı `-p` ile veriliyor; bunu ancak bu koşu gösterdi |

**İnceleme (Codex, 28 Aralık), düzeltilenler:**
- Anahtarlar yollanmadan önce hedefte root olunduğu ayrı bir bağlantıyla sınanır. `ssh://kadran-client@…` ya da ssh yapılandırmasındaki
  bir takma ad yetkisiz hesaba girip anahtarı kadrand'ın soketine taşıyabilirdi. `ssh://` biçimindeki hesap adı da artık denetleniyor.
- Aynı anda iki değişiklik birbirini bekler (`flock`, dizinin kendisi üzerinde). Önceden kapatılan kanalın anahtarı geri gelebiliyordu.
- Bozuk `HEARTBEAT_*` bütün kanalları susturuyordu; artık yalnız nabzı durdurur, koşu yine başarısız biter.
- Teslim zamanı yazılamayınca gitmiş alarm yineleniyordu.
- Yarım kalmış Gmail satırları `notify off gmail` ile silinemiyordu.
- README "yerel ağ kapalı" diyordu; kapalı olan localhost, link-local ve multicast. Özel ağlar açık.

Bırakılanlar: kaybolan imleç "ilk koşu" sayılır (K-108'den beri; geçmişi topluca yollamamak için). Eski Panely göçü göndericiyi yalnız
önceden kuruluysa taşır; sonraki `kadran bootstrap` her sunucuya kurar.

**Bildirim durumu (29 Aralık, parça 3a).** CLI ve masaüstü sunucu durumunu zaten `GetSystemInfo` ile alıyor.
`notify` aynı yanıtta gelir. kadrand, executor'a sormadan önce yalnız `/run/kadran-notify.status` dosyasını okur.
Böylece executor'a ulaşılamasa da durum gelir. Ek RPC, yeni yetki ve anahtar okuma gerekmez.

- Alan yoksa sunucu eskidir. `kadran status -json` çıktısında yol `system.notify`, masaüstünün `status` yanıtında `notify` olur.
- `MISSING` dosya yok demektir. Bağlı kanal olmayabilir ya da gönderici çalışmıyor olabilir.
- `FRESH` son beş dakika içindeki geçerli koşudur. Yalnız bu durumda kanallar verilir. `ok` koşu başarılı demektir,
  o turda mesaj gitmiş olması gerekmez. `last_sent_unix` son başarılı teslimdir, sıfırsa kayıt yoktur.
- `STALE` beş dakikadan eski koşudur. `checked_unix` hem güncel hem eski kayıtta koşu başlangıcıdır.
  Gönderici bu zamanı teslimden önce alır. İki zaman da sunucu saatinden en fazla 30 saniye ileride olabilir.
- `UNREADABLE` okunamayan veya biçimi bozuk kayıttır. `v1` için yalnız boşlukla doldurulmuş, LF dahil 512 baytlık
  tek satır kabul edilir. Bozuk ya da eski satırdan çalışan kanal çıkarılmaz.

**Gerçek birimlerle ölçüldü (29 Aralık, WSL, systemd 255).** `kadran-notify.service` satırı yazdı (root, 0644, 512 bayt); `kadrand.service` kendi
kısıtlarıyla, `kadran` kullanıcısıyla okudu; `kadran status` ssh üzerinden gösterdi. Dosya yokken "no channel is connected…", biri bozuk
ayarlı iki kanalda "configuration error" ve "working", 400 saniyelik, bozuk, yalnız root'un okuduğu ve simgesel bağ olan dosyada
"status unknown" çıktı.

**Integrations sayfası (parça 3b).** Kart hizmetin, satır sunucunun: GitHub, Telegram, Gmail. Çalışmayan hizmetin kartı yok; Vercel ve
Railway Servers sayfasında kalıyor.

- **Bildirim düğmeleri komutu konsola yazar**, Enter'a kullanıcı basar (K-175'in deseni). Komutlar yönetici sınıfında: ayar kapalıysa
  konsol reddeder ve nedenini söyler. Anahtar arayüzün yazı kutusundan `kadran notify`ın istemine gider; bu bilgisayarda
  geçmişe, çıktıya ve diske yazılmaz.
- **Gizli istemde yazılan nokta görünür.** CLI istemi " (hidden): " ile bitirir, konsol bunu `secret` alanıyla arayüze söyler.
  Öncesinde konsoldaki bot anahtarı ve uygulama parolası yazılırken açık görünüyordu.
- **Bilinmeyen durum bağlı ya da kapalı sayılmaz.** Eski, okunamayan ya da tanınmayan kayıtta satır "bilinmiyor" der ve bütün düğmeler durur.
- **Alan yoksa** sunucu yükseltilmeli yazar; tanımadığı komutun düğmesi çıkmaz.
- Yenile düğmesi GitHub'ı ve sunucuların `status` yanıtını birlikte okur. Gönderici dakikada bir koştuğu için bağlanan kanal
  yaklaşık bir dakikada görünür; sayfa bunu yazar.

**İnceleme (Codex, 29 Aralık), düzeltilenler:** `kadran notify … -s <ad>` kaydın yönetici hedefi yerine `kadran-client`a gidiyordu, yani sayfanın
düğmeleri çalışmazdı (root denetimi anahtarı göndermeden durduruyordu). Yönetici hedefi artık komut ağacındaki sınıftan seçiliyor, tek tek
yazılmıyor. Kanalsız "güncel" kayıt "bağlı değil" yerine "bilinmiyor" oldu; saçma bir teslim zamanı sayfayı düşüremiyor; elle yazılan
`github disconnect` kartı yeniler.

**Canlı (2026-12-29, v0.29.0):** Hetzner 37 sn, GCP 65 sn, ikisi de 28 ✓. Caddy yeniden başlamadı; her yükseltmede iki yerden
yoklanan sitelerde toplam 599 istekte 0 hata. Hetzner'de `notify.conf`un özeti ve etkin zamanlayıcı değişmedi, yeni gönderici ilk
koşusunda durum dosyasını yazdı ve `kadran status` "Telegram working" dedi. GCP'de zamanlayıcı kapalı kaldı; `kadran notify test telegram
-s gcp` "not connected" dedi.

**Ölçülmedi:** gerçek bir uygulama parolasıyla Gmail teslimi (kullanıcının hesabı gerekiyor) ve yükseltmeden sonra telefona düşen bir
Telegram mesajı: kaydedilen koşularda gönderilecek alarm yoktu.

**Testler:** `scripts/check-notify-channels.sh` (sahte curl ve journal, gerçek kod), `scripts/mutate-notifychannels.sh`,
`internal/notifystatus`, `GetSystemInfo` ve CLI durum testleri; masaüstünde `test/integrations.test.ts` ve pencere yolculuğu
(`test/smoke/integrations-journey.ts`: her düğme, gizli yanıt alanı). Mutantlar `mutate-notifystatus.sh`, `mutate-console.sh` ve
`mutate-desktop.sh` içinde.

## K-186 — Nötr renkler, yeni sayfa düzeni ve Reicon simgeleri (2026-12-28)

Kullanıcı K-183'ün mor-lacivert tonunu beğenmedi ("eski rengine geri çevirelim"), ServerOS'un yerleşimini, düğmelerini ve seçim ışığını
istedi: "onların tasarımı, bizim rengimiz, cam menü kalsın".

**İzin.** ServerOS deposu AGPL-3.0. Kurucusu Dylan 28 Aralık 2026'da kullanıcıya e-postayla, telif hakkı kendisinde olan panel arayüz
kodunu Apache-2.0 ile kullanma, değiştirme ve dağıtma izni verdi; ikinci e-postada adını anmanın gerekmediğini yazdı. İzin yalnız onun
yazdığı satırları kapsar: başka katkıcıların dokunduğu dosyalar (`DashBreadcrumb`, `DashTab`, `DashTh`, `MachineShow`), sunucu kodu, ad,
logo ve görseller alınmadı. `Gauge.tsx` onun `GaugeDial` bileşeninden uyarlandı; ölçüler (kart, sekme, düğme, tablo) onun
bileşenlerinden, yazılan kod Kadran'ındır.

**Kararlar:**
- **Koyu tema yeniden nötr gri** (K-174'ün değerleri). Mor yalnız ana düğmede kalır. Grafik renkleri değişmedi. Açık temada
  sayfa zemini #fbfcfd, kartın dış yüzeyi #F1F3F6 oldu: iki kat beyaz üstünde ayırt edilmiyordu.
- **Seçilebilen her şey tek kurala bağlı:** menü, sekme, ayar bölümü, arama sonucu ve uygulama satırı zemini, yazıyı ve simgeyi birlikte
  150 ms'de değiştirir (`--fade`). Önceden 110, 130 ve 150 ms karışıktı. Hiçbir şey kaymaz ve büyümez (kullanıcı, 6 Kasım).
- **Yazı tipi aynı kaldı:** ikisi de Geist. Harf aralığı -0,01em oldu, eş aralıklı yazıda sıfır: sütunlar bozulmasın.
- **Her sayfanın üstünde yapışkan şerit** (`PageHead`): solda simge ve yol, sağda sayfanın düğmeleri. Büyük başlıklar kalktı.
- **Sunucunun ikinci sol menüsü kalktı** (`ServerSubnav`). Bölümler üstte simgeli sekme (`PageTabs`); açılış sayfasının sağında yük, bölümlere
  geçiş ve künye (`ServerSide`). Uygulama açılınca aynı yerde uygulamanın kendi sekmeleri durur, sunucuya yoldan dönülür.
- **Her bölüm aynı çift çerçeveli kart** (`Panel`): dış köşe 14 px, iç yüzey 10 px, aradaki boşluk 5 px. Denetimler 8 px. Ayarlar da bu kartta.
- **CPU, bellek ve disk yuvarlak kadran** (`Gauge`). Kadranın yüzü iki temada da koyudur, sayının karşıtlığı değişmesin.
- **Tablo başlıkları simgeli**, sütunlar ince çizgiyle ayrılır. 820 px'in altında başlık simgeleri gizlenir: 760 px'te uygulama tablosu
  kutusundan 9 px taşıyordu (duman testi yakaladı).
- **İki simge seti.** Sayfaların içi Reicon 1.2.7 (MIT, `@iconify-json/reicon`). Cam çerçeve (menü, arama, sekmeler) Phosphor'da kaldı:
  kullanıcı "camdakiler kalsın" dedi. Sayfanın üst şeridi de menüdeki simgeyi taşır, aynı sayfa iki simgeyle görünmesin.
  `scripts/vendor-icons.mjs` ikisini de SHA-256 ile doğrular; iki lisans metni de pakete girer.
- **Sayfa kendi konum kabı** (`.stage { position: relative }`). Gizli erişilebilirlik metinleri sayfanın dışına taşıp pencereyi 18 px
  kaydırılabilir yapıyordu; duman testi konsolun düğmesini bildirimin altında bulunca görüldü.
- **Uygulama sayfasında sunucunun kötü sağlığı söylenir.** Kimlik satırı orada yok; ilk hâlinde kurcalama şüphesi de görünmüyordu (Codex).
  Dar pencerede Servers ve Databases'in özeti de gizlenmez, ikinci satıra iner.
- **Düğme basınca küçülmez.** ServerOS'ta küçülüyor; kullanıcının 6 Kasım kararı geçerli.

**Ek (29 Aralık, kullanıcı):**
- **Seçili sekme yalnız yumuşak dolgu.** Kenarlığı ve alt çizgisi kalktı, kenar çubuğuyla aynı ışığı taşır (`--flat-on`). Dolgu iki temada da
  hafifledi (koyu %10 → %8, açık %8 → %6).
- **Sürüm logonun altında**, kenar çubuğunun dibinde onun yerine **Help** var: rehberler, klavye kısayolları, sorun bildirme. Arayüz adres değil
  konu adı yollar, adresler masaüstünün sabit listesinden gelir (`internal/bridge/help.go`). Rehberlerin dili satırında yazar.

## K-187 — CLI için paketler: Homebrew, ghcr.io, winget (2026-12-29)

Kullanıcı depo sayfasında Packages ve Deployments bölümlerinin boş olduğunu, Mac için kurulum yolu bulunmadığını söyledi. CLI'nın darwin
ikilileri v0.27.0 yayınında zaten var; eksik olan bilinen bir kurulum yoluydu.

- **Hiçbir paket yeniden derlemez.** Üçü de yayındaki dosyaları kullanır ve `SHA256SUMS` ile doğrular: paketteki ikili yayındakiyle aynı
  bayttır. Özeti olmayan, iki özetli ya da tutmayan dosya reddedilir (`scripts/check-packages.sh`, sahte bir yayınla, ağsız).
- **Homebrew formülü bu depoda** (`Formula/kadran.rb`), ayrı bir tap deposu yok. Formülü `scripts/homebrew-formula.sh` yazar; her
  yayından sonra yeniden üretilip main'e konur. Özetler dışında elle değiştirilirse denetim kırmızı olur; yanlış özeti brew kurarken reddeder.
- **İmaj yalnız CLI'dır** (`packaging/cli-image`): Alpine, OpenSSH istemcisi, ikili ve lisanslar. Sunucu parçaları konmadı: onlar
  systemd birimleriyle ayrıcalık ayırır, tek konteynere girince docker.sock ve geniş yetki isterdi.
- **İmaj root ile koşmaz** (uid 1000). Denemesi ağsız, bütün yetenekleri düşürülmüş ve salt okunur koşar.
- **`packages.yml` yayın çıkınca koşar**, elle de eski bir etiketle koşabilir. `packages: write` yalnız o işte; etiket kabuğa ortamdan
  girer ve biçimi sınanır. `latest` yalnız en yeni yayında ilerler; koşular sıraya girer (`queue: max`),
  en yeni sürüm okunamazsa iş kırmızı olur. `packages` ortamını kullandığı için Deployments bölümü de dolar.
- **winget tanımları üretilir, gönderilmez.** Microsoft'un deposuna PR ve sözleşme kullanıcının hesabıyla olur.

Ölçülen: v0.27.0'ın gerçek dosyalarıyla iki mimaride imaj derlendi ve `kadran v0.27.0` yazdı, yaklaşık 40 MB. `winget validate` iki
tanımı da kabul etti; sonradan yalnız en düşük Windows sürümü değişti. `brew install`, `brew test` ve
`brew audit` Linux'ta (Homebrew 4.6.20, konteyner) geçti. Ölçülmeyen: Mac'te kurulum.

**Canlı (2026-12-29, v0.28.0):** iş yayınla birlikte koştu ve `0.28.0` ile `latest`i koydu. Paket ilk gönderimde herkese açık geldi,
girişsiz çekiliyor. Çekilen amd64 imajı ağsız ve salt okunur koşup `kadran v0.28.0` yazdı. `brew tap` + `brew install` + `brew test`
GitHub'daki formülle Linux konteynerinde geçti.

## K-188 — Güvenlik sayfası: yetkisiz okuyucu, yönetici SSH'ı (2026-12-29)

Kullanıcı başarısız girişleri, engellenen adresleri, fail2ban'ı ve bekleyen güncellemeleri tek sayfada görmek ve yönetmek istedi. Tasarım ve
seçenekler: [`docs/specs/2026-12-29-guvenlik-sayfasi-design.md`](specs/2026-12-29-guvenlik-sayfasi-design.md).

- **Okuyan ile değiştiren ayrı.** `kadran-guard` (root değil, `DynamicUser`, yetki kümesi boş, ağsız) 15 dakikada bir yalnız sayıları
  `/run/kadran-guard.status` dosyasına yazar; kadrand okur. Değiştiren her komut `kadran security …` olarak kullanıcının yönetici SSH'ıyla gider.
  Sunucuda yeni ayrıcalıklı program yok: kadrand ele geçse bile güvenlik duvarına ya da paketlere dokunamaz.
- **Okuyucu iki okuma grubu alır:** `systemd-journal` (SSH günlüğü) ve `adm` (fail2ban günlüğü). İkisi olmadan ölçüm boş çıkıyordu.
- **Adresler dosyada yok.** IP kişisel veridir (K-180): yalnız `kadran security bans` ile, istenince görünür.
- **Reddedilen giriş, bağlantı başına bir kez sayılır.** Yalnız "Failed" satırlarını saymak, parolası kapalı sunucuda yanlış sonuç veriyordu:
  Hetzner'de 24 saatte 0 "Failed", ama 1018 "closed by authenticating user" satırı vardı. Yeni sayım aynı sunucuda 1610 bağlantı buldu.
  Bağlantıyı sshd'nin süreç numarası tanır: satırdaki kullanıcı adını saldırgan seçtiği için adres ondan okunmaz (sonraki bir 24 saatte
  süreç ile 1684, süreç + adres + port ile 1684). Günlük 24 saati kapsamıyorsa sayı yazılmaz.
- **"Engelliyor" kanıt ister.** fail2ban çalışıyor, sshd hapsi açık ve başarısız yasak satırı yoksa. `nftables` paketi yokken fail2ban
  "1 yasaklı" diyor ama hiçbir şeyi engellemiyordu (deneme makinesinde ölçüldü); sayfa bunu "hiçbir şeyi engellemiyor" diye gösterir.
  Son yasak denemesi belirler, başka hapsin hatası sayılmaz. fail2ban günlüğü haftada bir döner: başlangıç satırı silinmiş olsa da hapsin
  kendi satırları çalıştığını kanıtlar; günlüklerden (4 hafta) eski olup hâlâ süren bir yasak o durumda sayılamaz.
- **Kurulum da kanıtla biter.** `kadran security fail2ban` belge aralığından bir adresi yasaklar, nft kümesinde görür ve kaldırır; görmezse
  kuruldu demez. Var olan sshd ayarının üstüne yazmaz.
- **Güncelleme** önce listeyi gösterir, paket kaldıran planı reddeder, sunucuyu yeniden başlatmaz. Docker listedeyse uygulamaların kısa süre
  kapanacağını söyler.
- **Bilinmeyen sayı sıfır değildir.** Alan sözleşmede `optional`: okunamayan ölçüm hiç gitmez, sayfa "bilinmiyor" yazar ve toplamın eksik
  olduğunu söyler. 40 dakikadan eski kayıt okunmamış sayılır; 3 günden eski paket listesiyle "bekleyen yok" denmez.
- **Yazılan adres geçmişe düşmez:** `security unban` satırı konsol geçmişine adresi gizlenerek yazılır.
- **Port için "açık" değil "dinliyor" yazılır:** sağlayıcının duvarı sunucudan görünmez. Port kapatma v0.31'e bırakıldı.
- Komut bitince okuyucu bir kez daha koşar ve sayfa, süren bir okuma varsa onun ardından, yeniden okur.

**İnceleme (Codex, 29 Aralık), düzeltilenler:** `unban` ile yazılan adres konsol geçmişinde kalıyordu; kullanıcı adındaki "ssh2:" denemeyi
sayımdan düşürebiliyordu; kısa günlük "0 giriş", eski paket listesi "güncel" gösteriyordu; tek bir okunamayan sunucu varken toplam yeşil sıfırdı.

**Ölçülen (deneme makinesi, Ubuntu 24.04, systemd 255):** okuyucu tam kum havuzunda 0,8–2,5 sn, `systemd-analyze security` puanı 1.1;
fail2ban'ın çalışan, bozuk ve durmuş hâlini doğru ayırdı. Dört komut gerçek fail2ban ve nftables ile koştu. `updates -install` bekleyen 21 paketi
11 saniyede kurdu, sonra listede 0 kaldı ve çalışan konteyner ayakta kaldı. SSH istemcisi öldürülünce `systemd-run --pipe` ile başlayan iş sürdü.

**Okuyucunun sınırları.** Bir sshd süreç numarası on dakika susup yeniden görünürse yeni bağlantı sayılır; daha kısa sürede yeniden dağıtılan numara iki
bağlantıyı birleştirebilir. Günlüğün en eski kaydı 24 saati kapsıyorsa sayı verilir; aradan silinmiş kayıt fark edilmez. nft yoksa ve bu fail2ban süreci henüz
yasak denemediyse durum "bilinmiyor"dur. Kısıtlı birimdeki okuma, aynı makinedeki root koşusuyla karşılaştırıldı: SSH sayısı, süren yasak ve sıkıştırılmış eski
günlükteki yasak aynı çıktı (pencere 1 saate indirilerek; makinenin günlüğü 24 saatten gençti). 24 saatlik SSH günlüğünü okumak
Hetzner'de 0,4, GCP'de (e2-micro) 5,8 saniye sürdü; zamanlayıcı bu yüzden 5 değil 15 dakika.

**Debian 13 süzgeci (konteyner, fail2ban 1.1.0-8):** `sshd-session` satırları tanınıyor. Varsayılan kip "Invalid user" ve "Failed password"
satırlarını sayıyor, "Connection closed by authenticating/invalid user" satırlarını saymıyor; `mode = aggressive` onları da sayıyor. Kip
değiştirilmedi: aggressive, girişten önce kapanan her bağlantıyı da sayar ve kullanıcının kendi adresini engelleyebilir. Bu yüzden
reddedilen giriş sayısı yüksekken engel sayısı düşük kalabilir.

**Canlı (2026-12-29, v0.30.0):** Hetzner 43 sn, GCP 45 sn, ikisi de 28 ✓; her yükseltmede iki yerden yoklanan sitelerde toplam 597 istekte
0 hata. Okuyucu ilk koşusunda iki sunucuda da kaydı yazdı. Hetzner: 24 saatte 1729 reddedilen giriş, fail2ban çalışıyor, 1 adres engelli
(`fail2ban-client status sshd` de 1 dedi), 19 yasak, 76 güncelleme (4'ü güvenlik), yeniden başlatma bekliyor. GCP: 1133 reddedilen giriş,
fail2ban kurulu değil, 5 güncelleme.
Bir koşunun işlemci süresi Hetzner'de 10,6–13,5, GCP'de 5,4–6,2 saniye; Hetzner'de `apt-get -s upgrade` tek başına 3,7 saniye. GCP'de
bellek tepesi ilk koşuda 301 MB, ikincide 137 MB (sayfa önbelleği dahil). 15 dakikada bir için pahalı; hafifletilecek.

**Nedeni bulundu (2026-12-29, v0.31):** aynı işler Hetzner'de kabuktan 0,6 saniye sürüyor. Fark `SIGPIPE`: systemd onu servislerde yok
saydığı için günlüğün en eski satırını isteyen `journalctl | head -n 1` ilk satırdan sonra durmuyor, 1,9 GB'ın tamamını okuyordu. Birime
`IgnoreSIGPIPE=no` eklendi; deneme makinesinde (132 MB günlük) koşu 1600 ms'den 154 ms'ye indi. v0.31.0 kurulduktan sonraki ilk koşu
(2026-12-30): Hetzner'de 10,6 saniyeden 0,72'ye, GCP'de 5,0 saniyeden 0,37'ye indi; GCP'de bellek tepesi 161 MB'tan 39 MB'a.

**Canlı (2026-12-30, v0.31.0):** Hetzner 39 sn, GCP 47 sn, ikisi de 28 ✓. İki yerden yoklanan sitelerde toplam 613 istekte 3 hata; ters vekil değiştiği için
bu kez yeniden başladı. Konteynerler, SSH anahtarları ve bildirim ayarı aynı kaldı, alarm yok. Docker yeniden başlatılmadı, `/24` ağ aralığı (K-205) bekliyor.

**Ölçülmeyen:** `kadran security fail2ban`ın systemd'li gerçek bir Debian 13'te koşması.

**Testler:** `scripts/check-guard-status.sh` (sahte journal ve araçlar, gerçek kod), `internal/guardstatus`, `internal/bootstrap` (`TestSecurity…`),
masaüstünde `test/security.test.ts` ve pencere yolculuğu (`test/smoke/security-journey.ts`: her düğme, eksik ölçüm, komut sonrası yenileme).
Mutantlar `mutate-guard.sh` ve `mutate-security.sh` içinde.

## K-189 — Port kapatma ve yeni SSH bağlantısıyla onay (2026-12-29)

[Tasarım](specs/2026-12-29-port-kapatma-design.md). Yönetici SSH üzerinden
`security ports|close|open` çalıştırır. Kadrand ve executor yeni yetki almaz.
`inet kadran_ports` yalnız seçili protokol ve portu engeller. Gelen TCP için SYN,
UDP için yeni bağlantı, yönlendirmede DNAT öncesi hedef port kullanılır.
`open` yalnız bu tablodaki engeli kaldırır.

İlk bağlantı 90 saniyelik öğe ve tek kullanımlık kimlik bırakır. İkinci SSH süreci
bağlantı paylaşımını kapatır ve korunan portları tekrar bulur. Önce liste aynı dizinde
yeniden adlandırılarak yazılır, sonra tek nft işleminde ekle, sil, ekle yapılır.
Çekirdek reddederse liste geri alınır. İki adım arasında ölürse engel süreyle kalkar,
`ports` "out of sync" der ve kayıt sonraki başarılı `boot` işleminde uygulanır.

**Sınır** — 90 saniyelik onay penceresinde dinleyici değişebilir veya yeni bir `hold`
bekleyen kaydın yerini alabilir, uygulama sonrası keşif ve eşleşmeyen kayıt için ayrı işlem yapılmaz.

Yalnız loopback dinleyen portlar listelenmez, sshd ise yine korunur. `sshd -T`
anahtarları küçük harfe çevrilir. Standart SSH soketlerine ek olarak systemd'nin
listelediği soketler taranır. Tetiklenen hizmetin (`Accept=yes` için şablonun)
metninde `sshd` geçen TCP soketleri korunur. Liste okunamazsa kapatma reddedilir.

`list`, `hold` ve `keep` bilinen VPN süreçlerinin portlarını ve sahibi görünmeyen
UDP dinleyicilerini korur. `boot` birimine süreç adlarını görmek için CAP_SYS_PTRACE
verilmez. Bu yüzden VPN kuralı orada uygulanmaz ve yalnız `sshd -p` ile açılmış
bir port gözden kaçabilir.

`kadran-ports.timer` açılışta hemen ve 15 dakikada bir `boot` çalıştırmak üzere
kurulur. Eksik tablo ve kayıtlı engeller geri gelir. 22, 80, 443 ve bulunan SSH
portları atlanır, canlı engelleri aynı işlemde ekle ve sil ile kaldırılır.
Kayıtları kalıcı silmenin yolu `open` komutudur. İlk kurulum zamanlayıcıyı açar,
yükseltme kapalı zamanlayıcıyı açmaz. İki birimden biri maskeliyse ikisi de korunur.

`hold`, `keep`, `open` ve `boot` sonunda nft tekrar okunur. Hem kayıtlı hem canlı
süresiz çiftlerden en çok 64'ü adres olmadan `/run/kadran-ports-status/kadran-ports.status`
dosyasına atomik yazılır (root, 0644). Ayrı `RuntimeDirectory` sayesinde yeniden
adlandırma için tüm `/run` dizinine yazma izni gerekmez.

**ÖLÇÜLDÜ** — Yalnız tasarımdaki deneme makinesi sonuçları (nftables 1.0.9).
Süre dolunca IPv4 ve IPv6 erişimi döndü. 40 geçişte 722 denemenin hiçbiri geçmedi.
Süresi dolmuş öğeyi doğrudan silmek işlemi düşürdü, ekle/sil/ekle düşürmedi.
Conntrack sonradan devreye girince TCP'de yeni durum eşleşmesi bağlantıyı kopardı,
SYN eşleşmesi koparmadı. Yalnız giriş zincirinde Docker IPv4 yayını açık kaldı.
Yönlendirme zinciriyle IPv4 ve IPv6 yayını kapandı, makine ve konteynerden uzaktaki
aynı porta çıkış sürdü. `fib daddr type local` her çekirdekte bulunmadı.

Komutlar aynı makinede gerçek SSH, nft ve Docker ile koştu: Docker'ın yayınladığı port
IPv4 ve IPv6'da 530 ms'de kapandı ve `open` ile geri açıldı. 22, 80, 443 ve makinenin
kendi SSH portu (2222) reddedildi. Yalnız ilk adımı yapılan kapatma "waiting for
confirmation" göründü. Tablo elle silinince liste "out of sync" dedi, birim kısıtlarıyla
yeniden yükledi.

Claude aynı deneme makinesinde ikinci bağlantı hiç gelmediğinde UDP engelinin
90. saniyede kalktığını, kalıcı listenin oluşmadığını ve geç onayın reddedildiğini ölçtü.

Aynı makinede gerçek komutlarla (`kadran security ports|close|open`, dışarıyı ayrı bir ağ ad alanı oynuyor): kapatılan Docker portu
IPv4 ve IPv6'dan yanıt vermeyi kesti, komut 0,8 saniye sürdü. nft tablosu silinince port açıldı ve zamanlayıcı (denemede 4 saniyeye
indirildi) engeli geri kurdu. Elle 22 numaralı porta konan engeli sonraki `boot` kaldırdı ve atladığını yazdı. Durum dosyası kısıtlı
birimden 0644 yazıldı, yetkisiz kullanıcı okudu, kilit dizini ona kapalı kaldı. Hiç port kapatılmamışken başlayan zamanlayıcı,
kayıt sonradan oluşunca da tetiklendi.

**Ölçülmedi** — Özel SSH soketleri ve VPN tespiti (yalnız sahte araçlarla), sudo ile giriş, gerçek yeniden başlatma, gerçek sunucu
çekirdeğinde Docker yönlendirmesi ve yükseltmede Caddy'nin sürekliliği.

**Sayfada:** kadrand bu kaydı okur (`ReadClosed`; 40 dakikadan eski, tanınmayan ya da eksik kayıt "bilinmiyor" sayılır) ve
`SecurityStatus.closed_ports` ile gönderir. Security sayfası SSH ve web dışındaki portları düğmeyle gösterir; düğme `security close|open`
satırını konsola yazar, Enter'a kullanıcı basar. Dinleyicisi görünmeyen kapalı port da listede kalır, yoksa açma düğmesi kaybolurdu.

## K-190 — Bildirim kanalı: Discord ve Slack (2026-12-29)

K-185'in kalıbı: anahtarı yalnız root okur, komut yönetici SSH'ıyla gider, önce deneme mesajı, başarısızsa hiçbir şey kaydedilmez.

- **Webhook adresi hem sır hem ağ hedefidir.** Yalnız `discord.com`/`discordapp.com` `/api/webhooks/<rakam>/<anahtar>` ve
  `hooks.slack.com/services/T…/B…/…` kabul edilir; port, sorgu, kullanıcı bilgisi yok, yönlendirme izlenmez. Biçim iki yerde denetlenir:
  CLI'da ve gönderen betikte (dosya elle de yazılabiliyor).
- **Adres hiçbir çıktıya düşmez.** curl'e standart girdiden gider; curl'ün hata metni ve yanıt gövdesi atılır, yalnız HTTP kodu alınır. Komuta
  yapıştırılan adres, konsol geçmişine yazılmadan ve bayraklar ayrıştırılmadan reddedilir.
- **Mesajı `python3` kodlar.** Alarm metni dışarıdan gelir; JSON kaçışını kabukta yazmak yerine standart kütüphane kullanıldı. Python 3 yoksa
  deneme mesajı düşer ve komut nedenini yazar. Discord'da `allowed_mentions` boş, Slack'te `&<>` kaçışlı ve `link_names` kapalı: metindeki
  `@everyone` ya da `<!channel>` kimseyi uyarmaz. Sınır Discord'da 2000 UTF-16 birimi, Slack'te kaçıştan sonra 3000 karakter.
- **Kanallar aynı anda koşar.** Dört kanalda sıralı gönderim, yavaş bir kanalın zaman aşımını (20 sn) öbürlerine ekliyordu. Her kanalın geçici
  dizini, imleci ve sonucu ayrı.
- 429 ve 5xx imleci ilerletmez: olay sonraki koşuda yeniden denenir, öbür kanala ikinci kez gitmez.

**Ölçülen (deneme makinesi, Ubuntu 24.04; curl sahte, geri kalanı gerçek kod):** `scripts/check-notify-channels.sh` geçti,
`mutate-notifychannels.sh` içindeki 36 mutantın hepsi yakalandı. Aynı makinede gerçek komut, gerçek SSH ve sertleştirilmiş gerçek birim:
uydurma adresle Slack 404 döndü, hiçbir şey kaydedilmedi; Python 3 yokken komut nedenini yazdı; sahte curl ile iki kanal bağlandı,
zamanlayıcı açıldı, kapatınca durdu; günlükte adres yok. **Ölçülmeyen:** gerçek bir Discord ya da Slack kanalına düşen mesaj (deneme
makinesinin ağından Discord'a hiç bağlanılamadı).

## K-191 — Sakin görünüm ve uygulamanın kendi ikonu (2026-12-29)

Kullanıcı sayfa içi yazıyı "rezalet", düğme, ikon ve durum etiketlerini "balon gibi, şişmiş hamur gibi", trafik grafiğini "vasat" buldu;
ölçü olarak cam kenar çubuğunu gösterdi. K-186'nın kabaran düğmesi, çift çerçeveli kartı ve dolu sayfa simgeleri kalktı.

- **Yazı neden kötüydü:** kenar çubuğu ve sayfa aynı yazı tipiyle farklı çiziliyordu. Kenar çubuğu kendi katmanında olduğu için gri tonlu,
  sayfa ClearType ile renkli saçaklı ve daha kalındı. Pencere görüntüsünde kenar çubuğunun yazı kenarlarında renkli piksel yok, sayfa
  başlığında %92'ydi. `#root { will-change: transform }` sayfayı da kendi katmanına aldı: aynı pencerede sayfa başlığında renkli
  kenar kalmadı.
- **Yazı:** harf aralığı sıfır, kalın 600 → 500. Kimlik ve sayılar arayüz yazısıyla, eş genişlikli rakamlarla; kod yazısı yalnız konsol,
  günlük ve komut alanında.
- **Yüzey:** kart tek yüzey (10 px), bölümler ince çizgiyle ayrılır; geçiş rengi ve kabartma gölgesi yok. Durum kutusuz: renkli nokta ve yazı.
- **Simgeler:** sayfa içi Phosphor'un ince çizimi, cam çerçeve aynı setin dolu çizimi olarak kaldı. Reicon çıktı; tek paket, tek SHA-256.
- **Uygulama kendi ikonuyla görünür.** Sağlayıcı karesi yerine sitenin `<link rel=icon>` ya da `/favicon.ico` dosyası; ikonu olmayan
  sitede adın harfi. Uydurma ikon yok. Okuyan masaüstüdür, sunucu değil: yalnız https, port 443, genel adres, en çok 3 yönlendirme,
  sayfa 512 KB, ikon 256 KB, 8 saniye. Adresi arayüz seçemez: köprü yalnız Kadran'ın kendi okuduğu uygulama listesindeki adrese gider.
  İçerik türü baytlardan belirlenir; ikon `<img>` içinde `data:` olarak durur, SVG'deki betik orada koşmaz. Sonuç oturum boyunca
  bellekte kalır, başarısız okuma 5 dakika yinelenmez.
- **Trafik grafiği sütun oldu:** dakikanın 2 saniyelik (Traffic sayfasında 1 saniyelik) sütunları, hata üstte kırmızı, imleçle sayı.
- **Dış servis logoları gerçek:** Gmail, Slack, Discord, Telegram ve Cloudflare SVG Logos setinden (CC0-1.0, sabit sürüm ve SHA-256).
- **Sunucu sayfasının sağ sütunu sekmeleri yinelemez;** yerine güvenlik özeti ve künye var.

**Ölçülen:** eski ve yeni biçim dosyaları 14 sayfa + sunucu sayfasında, koyu/açık/girişsiz ve iki genişlikte 23.775 öğede karşılaştırıldı.
İkon okuma beş gerçek sitede (kullanıcının üç sitesi, github.com, n8n.io) ikonu getirdi.

## K-192 — Uygulama kataloğu (2026-12-29)

`kadran app install -domain ad.example.com <uygulama>` hazır bir uygulamayı veritabanı ve Redis'iyle kurar; masaüstünde **App store** sayfası
aynı listeyi gösterir ve komutu konsola yazar. Tasarım: `docs/specs/2026-12-29-uygulama-katalogu-design.md`.

- **Yürütücü değişmedi.** Konteyner açarken imaj adı alan bir alan yok ve eklenmedi. Tarif, resmî imajı özetiyle (`FROM imaj@sha256:…`)
  sabitleyen küçük bir Dockerfile'dır ve bu deponun `catalog` dalında durur; sunucu onu herhangi bir uygulama gibi derler.
- **Kaynak JSON'dur** (`internal/catalog/apps/`), dal ondan üretilir (`internal/catalog/gen`). Her tarif kendi klasörünü en son değiştiren
  commit'e sabitlenir: başka bir tarifin değişmesi kurulu uygulamayı etkilemez.
- **Hiçbir tarif root çalışmaz** (test `user > 0` ister); docker.sock, host dizini ve host portu isteyen uygulama listeye alınmaz.
- **Listeye girmenin ölçütü denemedir:** yürütücünün kısıtlarıyla (bütün yetkiler düşük, `no-new-privileges`, bellek ve pid sınırı) derlenir,
  açılır, konteyner silinip aynı diskle yeniden kurulunca yine açılır.
- **Üretilen parola iki kez yazılır:** kurulumdan önce ve sonra. Yarıda kalan kurulum aynı komutla sürer.
- **Logolar gerçektir** (Dashboard Icons, Apache-2.0, sabit commit; orada olmayanlar projenin kendi deposundan). Logosu olmayan proje baş
  harfiyle görünür; uydurma simge ve kişisel hesap fotoğrafı konmaz. Kaynak ve özet `desktop/scripts/app-logos.json`'da.
- Mağaza sunucuya sormaz ve kurmaz: liste uygulamanın içindedir, düğme `app install` satırını konsola yazar, Enter'a kullanıcı basar.

- **İlk sayfa hata veriyorsa uygulama listeye girmez.** Deneme önce yalnız sağlık yolunu yokluyordu; alan adıyla açılınca hata veren uygulamalar
  da geçmişti. Kök adresi boş olanlar `open` ile gerçek sayfasını söyler ve kurulum o adresi yazar.
- **Kurulum derleme önbelleği bırakmıyor** (önce 0 B, iki kurulumdan sonra 0 B); ayrı bir temizlik gerekmedi.

**Ölçülen (2026-12-29):** 332 uygulama deneme makinesinde (WSL, 32 çekirdek, 23 GB; her uygulamaya 4 çekirdek) açıldı ve aynı diskle yeniden
kuruldu. Aynı makinedeki gerçek Kadran'a `kadran app install` ile yedisi kuruldu: it-tools, Uptime Kuma, Miniflux, Umami, WordPress, PocketBase
(15 sn), RabbitMQ (28 sn). **Ölçülmeyen:** kalanların gerçek Kadran'la kurulumu ve uzak bir sunucu.

## K-193 — Uygulamanın önünde Kadran parolası (2026-12-29)

Kendi girişi olmayan uygulama (Adminer, Prometheus…) internete parolasız açılmasın. `app create -protect`, `app update -protect` ve
`-no-protect`; katalogdaki girişsiz uygulamalarda kendiliğinden açık. Hesabını ilk gelenin açtığı ve parolası herkesçe bilinen uygulamalar da
parola arkasında kurulur: kullanıcı ilk ayarını bitirip `-no-protect` yazana kadar kimse ondan önce giremez.

- **Parola sunucuya gitmez.** İstemci rastgele 26 karakter üretir, SHA-256'sını yollar. Düz SHA-256 yeterli, çünkü parolayı insan seçmez.
- **Kapı ters vekildedir** (`build/caddy/gate`). Basic ile bir kez sorar, sonra `__Host-` önekli, yalnız HTTPS çerezi verir: uygulamanın kendi
  `Authorization` başlığı ve WebSocket bağlantısı çalışmaya devam eder. Parola ve çerez uygulamaya iletilmez, yanıtlar ortak önbelleğe yazılmaz.
- **Bozuk özet yüklenmez**; kapı sessizce açık kalmaz. Eski sunucu alanı düşürürse komut "parola kondu" demez, uygulama da açılmaz.
- **Codex'in incelemesi sonrası:** yarım kalan kurulum sunucu yükseltilince parolasız sürmüyor; aynı ayarın yinelenmesi vekili yeniden
  uzlaştırıyor (kayıt yazılıp vekil düştüyse rota onarılıyor); ikinci bir `Authorization` başlığı reddediliyor; alan adı olmayan uygulamaya
  parola konmuyor; hata metninde özet yok; denetimde `protection=on|off` okunuyor.
- **Kabul edilen iki artık:** `-no-protect`'ten sonra tarayıcı eski çerezi 30 güne kadar gönderir ve uygulama onu görebilir; o parola artık hiçbir
  şeyi açmaz, çünkü her `-protect` yeni parola üretir. Parola konmadan önce bir CDN'in sakladığı kopyalar orada kalır; komut bunu söyler.

**Ölçülen:** gerçek Caddy içinde parolasız istek 401, parolalı istek uygulamaya ulaşıyor. **Ölçülmeyen:** gerçek sunucuda canlı bir uygulama.

## K-194 — Yan servisler, uzun açılış, önce durdur (2026-12-29)

MySQL, MongoDB, arama sunucusu gibi ek bir konteyner isteyen uygulamalar tek tanımla kurulur (`app create -parts dosya.json`). Tasarım:
`docs/specs/2026-12-29-yan-servisler-design.md`.

- **Parça uygulamanın tanımının içindedir:** aynı depo, aynı commit, aynı dağıtım, aynı silme. Yeni RPC yok, Compose dosyası yok.
- **Yürütücüde tek yeni kural kimliktir:** `part-<ad>` ağda `<ad>` takma adını ve kendi imaj etiketini alır; `db` ve `redis` Kadran'a ayrılmıştır.
  Parça, uygulamayla aynı kısıtlarla çalışır (kök olmayan kullanıcı, sıfır yetki, host portu yok); ayrıcalıklı kod 2991 satır (sınır 3000).
- **Değişmeyen parçaya dokunulmaz.** İmaj ya da ayar değiştiyse eskisi durur, yenisi başlar ve portu cevap verene kadar beklenir; açılmazsa
  eskisi geri başlatılır ve trafik hiç taşınmaz. Geri alma parçalara dokunmaz: eski sürüm yeni veri dosyasını okuyamayabilir.
- **Gözetim:** duran parça yeniden başlatılır, `start_seconds` içinde cevap vermezse alarm (`part_down`) açılır. Süresi dolan parça uygulamanın
  iyileştirilmesini durdurmaz.
- **Çökme uyarısı (`app_crashing`):** duran uygulama zaten yeniden başlatıldığı için sürekli çöken uygulamayı kimse fark etmiyordu. Bir saatte üç
  başarılı onarım alarm açar; bir saat çökmezse, yeni sürüm gelirse ya da kadrand yeniden başlarsa kapanır. Deneme makinesinde konteyner üç kez
  öldürüldü: her seferinde 6 saniyede geri geldi, üçüncüde alarm açıldı.
- **Parçanın ortam değişkenleri mühürlü saklanır**; denetim kaydına, `app show`a ve MCP'ye yalnız adları gider. Derleme argümanları parçaya verilmez.
- **`-start-seconds`** (30–900) açılışı 90 saniyeyi aşan uygulamalar, **`-stop-first`** aynı diske iki sürüm birden yazamayanlar içindir:
  kısa kesinti olur, yenisi açılmazsa eskisi geri gelir.

- **Açılamayan parçanın hatası Docker'ın nedenini taşır** (yer kalmadı, ağ açılamadı), uygulamanın kendi konteynerinde olduğu gibi. Ortam değerleri
  kadrand'ye mühürlü gelir, hataya giremez.
- **Mağazanın son turu (29 Aralık, deneme makinesi, x86-64).** 332 tarifin hepsi gerçek `kadran app install` ile kuruldu ve HTTPS adresinden
  parolasıyla açıldı; sertifikalar makinenin kendi ürettikleriydi. Bulunan ortak sebepler: imajın VOLUME ilan ettiği dizine yapılan `chown` atılıyor (Kanboard), uygulama vekilin başlıklarını
  kabul etmiyor (Home Assistant 400, Weblate sonsuz yönlendirme), açılırken de 200 dönen sağlık adresi (n8n, Authentik), sorgusu bozulan sağlık adresi (OpenBao,
  Vault; `deploy.HTTPProber` düzeltildi). arm64'te kurulum denenmedi.
- **Gerçek kurulum turunun bulduğu tarif hataları (29 Aralık).** Kadran noktalı değişken adı almıyor (K-082), Elasticsearch ve OpenSearch tarifleri
  `discovery.type` istiyordu: her tarif artık sunucunun kendi doğrulayıcısından geçiriliyor (`internal/api/storeapps_test.go`). Continuwuity 32 çekirdekte
  1036 iş parçacığı açıp 512 sınırına takılıyordu; disk kuyruğu başına sınırı 8'e indi, aynı makinede 268.
- **Açılamayan uygulamanın ve parçanın son 40 satırı** (en çok 16 KB) dağıtım akışının sonunda gösterilir (`deploy.GateError`): uygulama yayında
  olmadığı için `kadran logs` onu veremiyordu. Yalnız dağıtımı isteyene gider; hata metnine ve denetim kaydına girmez.
- **Parçanın günlüğü** `kadran logs -part <ad>` ile okunur; uygulama yayında olmasa da, çünkü çoğu zaman tam da parçası açılmadığı için yayında
  değildir. Parçaları bilmeyen eski sunucu alanı atlayıp uygulamanın günlüğünü yollardı; istemci önce sunucudaki parça adlarına bakar.

**Ölçülen (2026-12-29, deneme makinesi, gerçek Kadran):** WordPress + MariaDB `kadran app install` ile 85 saniyede kuruldu, parolasız 401,
parolayla WordPress'in kurulum sayfası; `logs -part mysql` MariaDB'nin çıktısını verdi. **Ölçülmeyen:** uzak bir sunucuda çalışan parça.

## K-195 — Yapay zekâ yardımcısı için salt okur MCP (2026-12-29)

`kadran mcp [hedef]` stdio üzerinde Model Context Protocol konuşur; Claude Code, Codex gibi araçlar sunucuyu okur.

- **Yalnız okur:** durum, uygulamalar, günlük, alarm, trafik, yedek listesi, mağaza. Değiştiren araç yok; sonraki sürümün ayrı kararı.
- **Verilmeyenler:** ortam değişkenlerinin ve derleme argümanlarının değerleri (adları kalır), parolanın özeti, sürümlerin hata ayrıntısı, sağlık
  yolunun `?` sonrası, yedeklerin klasörü, Kadran'ın ziyaretçi listesi.
- **Günlük olduğu gibi gider:** uygulamanın yazdığı parola ve adres içindeyse yardımcıya ulaşır. Ayıklamaya çalışılmaz, araç açıklaması söyler.
- **Günlük güvenilmeyen metindir:** uygulama ve ziyaretçi yazar. Araç açıklaması bunu söyler, denetim karakterleri ve görünmez yön işaretleri
  atılır, 500 satır ve 64 KB sınırı var. Bu, yardımcının kandırılamayacağı anlamına gelmez; zararı, değiştiren araç olmaması sınırlar.
- **Yeni kütüphane yok:** protokolün araç kısmı küçük (`internal/mcp`); resmî SDK'nın getirdiği bağımlılıklara değmedi.
- Sunucu tarafında yeni bir şey yok: aynı RPC'ler, aynı oturum, aynı denetim kaydı. Oturum gerekiyorsa `kadran login` ayrı bir terminalde açılır.

**Ölçülen:** protokol, sınırlar ve sızıntı testleri sahte sunucuyla; deneme makinesindeki gerçek Kadran'a karşı sekiz aracın hepsi cevap
verdi, cevaplarda ortam değeri yoktu. **Ölçülmeyen:** gerçek bir yardımcıyla (Claude Code, Codex) uçtan uca.

## K-198 — Eksik DNS kaydını Kadran ekler: Cloudflare (2026-12-29)

`kadran cloudflare connect` bir API anahtarı sorar. Bundan sonra uygulamaya Cloudflare'deki bir ad verildiğinde ve o adın kaydı yoksa Kadran kaydı
ekler; `www` gibi yönlendirme adları da içindedir. Tasarım: `docs/specs/2026-12-29-cloudflare-design.md`.

- **Anahtar kullanıcının bilgisayarındadır, sunucuya hiç gitmez.** `kadrand`ın ağı yok; sunucu ele geçse alan adları etkilenmez. Windows'ta DPAPI ile
  mühürlenir, ötekilerde 0600 dosyadır (`internal/localsecret`). Hata iletisine, `-json` çıktısına ve MCP'ye girmez; yönlendirme izlenmez.
- **Var olan kayda dokunulmaz.** Adda A, AAAA ya da CNAME varsa Kadran durur ve onu gösterir. Pakette kayıt değiştiren ya da silen işlev yoktur.
- **Yalnız önkontrolün durduğu yerde çalışır** (K-128): ad sunucuları Cloudflare'in, sunucunun genel adresi biliniyor, `-skip-dns-check` yok.
  `domain check` yalnız okur.
- **Denetim bağlanmadan önce, ekleme sunucunun denetimlerinden sonra.** Eski sunucu, yer yetersizliği ya da başka adla yarım kalmış kurulum komutu
  geri çevirirse geride kayıt kalmaz. Kayıt listesi birden çok sayfaysa eklenmez.
- **Kayıt "DNS only" eklenir:** turuncu bulut Caddy'nin sertifikasını ve ziyaretçi adresini gizler.
- **Eklendikten sonra yetkili ad sunucusunun cevabına bakılır** (K-151); bu bilgisayarın önbelleğindeki eski "kayıt yok" beklenmez.
- **Vazgeçilen:** anahtarı sunucuda tutmak (sızarsa bütün alan adları gider), Wrangler'ın oturumunu kullanmak (DNS yazma yetkisi vermiyor).

**Ölçülen:** sahte Cloudflare ve sahte DNS'le ekleme, var olan kayıt, joker, yetkisiz anahtar, eski önbellek; masaüstü kartı pencere testinde.
Gerçek Cloudflare'e karşı yalnız ret yolu: bozuk biçimli anahtar 400 (kod 6003), bilinmeyen anahtar 403 (kod 9109) aldı ve kaydedilmedi.
**Ölçülmeyen:** gerçek bir hesapla kayıt ekleme. "Edit zone DNS" şablonunun alan adlarını listelemeye yettiği certbot'un belgesinden alındı.

## K-199 — Alan adı olmayana hazır HTTPS adresi (2026-12-29)

`-domain auto` uygulamaya sunucunun IP'sinden bir ad verir: `blog.192-0-2-10.sslip.io`. sslip.io ve nip.io içindeki IP'yi cevap olarak veren
herkese açık DNS hizmetleridir; kayıt açmak gerekmez, sertifikayı Caddy her zamanki gibi alır.

- **Deneme adresidir, kalıcı değildir; Kadran bunu söyler.** İki hizmet Public Suffix List'te yok (29 Aralık 2026'da bakıldı), bu yüzden Let's
  Encrypt sınırı bütün kullanıcılarına ortaktır. sslip.io'nun sınırı haftada 250.000'e çıkarılmış, daha fazlası reddedilmiş; 7 Mayıs 2026'da
  dolmuş (nip.io sayfası ve cunnie/sslip.io 110 numaralı konu). Dolunca sertifika alınamaz.
- **İki hizmet sırayla denenir:** sunucuyu gösterdiği doğrulanan ilki seçilir. İkisi de doğrulanamazsa ilk denetlenemeyen seçilir ve bu söylenir.
- **Yalnız genel IPv4.** Özel adreste, Tailscale'de ve yerel sokette durur: Let's Encrypt oraya ulaşamaz.
- **Kendi alan adına geçiş uygulamanın ayarını da taşır.** 106 tarif kendi adresini ortam değişkeninde tutuyor (`{{url}}`, `{{host}}`).
  `app update -domain` ve masaüstü formu yalnız trafiği taşıyordu; uygulama bağlantılarını ve girişini eski ada göre kuruyordu. Artık o değişkenler
  de yeni adı alır (`internal/catalog/address`), kullanıcının aynı komutta verdiği değer korunur, sonraki dağıtım gerektiği söylenir. Sunucu
  yalnız değişken adlarını döndürdüğü için kurulumda elle verilmiş bir adres de yenisiyle değişir.
- **Mağaza uygulamasında `kadran deploy` çalışan sürümü yeniden kurar**, dalın ucunu değil. Yoksa ayar değişikliği için yapılan dağıtım uygulamayı
  habersiz ve yedeksiz yükseltirdi. `-branch` ya da `-commit` verilirse eski yol geçerli. Çalışan sürüm okunamazsa dağıtım durur, tarife dönmez;
  masaüstü bu uygulamalarda dal sormaz.
- **Vazgeçilen:** Kadran'ın kendi alan adından ad dağıtması. Bir hizmet işletmek, kötüye kullanımla uğraşmak ve bütün kullanıcıları tek alan adına
  bağlamak demek.

**Ölçülen:** sslip.io gerçek DNS'te çözüldü ve seçildi; ad seçimi ve durma halleri testlerde. Deneme makinesindeki gerçek Kadran'da Miniflux'un
adresi bir sslip.io adına taşındı: `BASE_URL` yeni ada geçti, `kadran deploy` aynı commit'i 20 saniyede yeniden kurdu. **Ölçülmeyen:** bu adla gerçek
sertifika (deneme makinesinin genel IP'si yok; sunucu adımı onay ister).

## K-200 — Kendi Docker imajını yayınlama (2026-12-29)

`kadran app create -image ghcr.io/ben/uygulama:1.2 uygulama` herkese açık bir imajı depo ve Dockerfile yazmadan yayınlar; masaüstü formunda "Docker
imajı" seçimi vardır. Tasarım: `docs/specs/2026-12-29-kendi-imajin-design.md`.

- **Yürütücü değişmedi.** İmaj adı alan bir çağrı `--allow-repo` listesini boşa düşürürdü. `kadran-git` iki satırlık Dockerfile'ı (`FROM ad@özet` ve
  istenmişse `USER numara`) denetlenmiş alanlardan kendisi yazar; yürütücü onu özel depolar gibi `github.com/kadran.image/<uygulama>` kaynağı olarak
  alır. GitHub adında nokta olamaz, gerçek bir hesapla karışmaz. Bu sahip adıyla depo uygulaması açılamaz.
- **Her imaj sürümünün kendi kimliği var:** o Dockerfile'ın SHA-256'sının ilk 40 hanesi. Sabit bir commit kullanılsaydı ikinci sürüm birincinin
  etiketini ezer, geri alma yanlış imajı açardı. kadrand dönen kimliği kendisi de hesaplar, uymazsa sürüm açmaz.
- **Etiketi istemci çözer** (`internal/registry`): sunucunun ağa açılan yeni bir parçası yok. İçerik özetiyle doğrulanır; Docker Hub'da özet Hub'dan,
  içerik kotasız aynadan (`mirror.gcr.io`) gelir.
- **Çalışmayacak imaj sunucuya varmadan durur:** root ile başlıyorsa (`-user 1000` ile devam edilir, 0 kabul edilmez), kullanıcısı adla yazılmış ve
  kalıcı disk istenmişse, sunucunun işlemcisini desteklemiyorsa, portunu söylemiyorsa. Kalıcı saydığı dizin diske bağlanmamışsa uyarılır.
- **Kullanıcı, port ve diskler sunucunun işlemcisine ait imajdan okunur:** amd64 ile arm64 sürümünün ayarı farklı olabilir.
- **`kadran deploy` etiketi yeniden çözer** ve denetimleri yineler. `-digest sha256:…` CI içindir: tanımı okumaz, kayıt defterine gitmez.
- **Kapsam dışı:** özel kayıt defteri (parolası yürütücüye alan eklemeyi gerektirir), otomatik dağıtım, yan servis.

**Ölçülen:** 9 gerçek imaj altı kayıt defterinden okundu (Docker Hub, ghcr.io, gcr.io, mcr.microsoft.com, registry.gitlab.com, lscr.io). Deneme
makinesindeki gerçek Kadran'da nginx 1.27 kuruldu, 1.28'e geçildi, geri alınca 1.27.5 çalıştı, `-digest` ile yeniden 1.28 açıldı; root imaj, adlı
kullanıcı + disk, olmayan imaj ve commit istekleri durdu; `-user 1000` ile kurulan imaj bütün yetkileri düşürülmüş çalıştı. Masaüstü akışı pencere
testinde. **Ölçülmeyen:** arm64 sunucu, `--allow-repo` listeli sunucuda imaj, eski sunucuya karşı gerçek deneme (sahte sunucuyla sınandı).

## K-205 — Uygulama ağları için 4096 yer (2026-12-29)

Bootstrap'ın yazdığı Docker adres havuzu (K-150) `172.16.0.0/12` içinden ağ başına `/16` veriyordu: 16 ağ. Her uygulamanın kendi ağı olduğu için
sunucu yaklaşık 15 uygulamada doluyordu. Mağazanın bütün uygulamalarını gerçek Kadran'a kuran turda ortaya çıktı: kurulum, derleme bittikten sonra
Docker'ın `all predefined address pools have been fully subnetted` iletisiyle düşüyordu.

- **Ağ başına `/24`, 4096 ağ.** K-150 `/24`'ü aracının ağ geçidi kuralı `/16` varsaydığı için seçmemişti; kural genişledi.
- **Aracı artık sonu `.0`, `.1` ve `.255` olan her adresi reddeder** (`isDockerNetworkInfrastructure`). Eski kuralın üst kümesidir, `/16` ağları da
  kapsar. Bedeli: `/16` bir ağda 250'den çok konteyner olsaydı bazıları rota alamazdı.
- **Kadran'ın kendi yazdığı eski dosya bayt bayt aynıysa genişletilir**, başka `daemon.json`'a ve bağa dokunulmaz. dockerd bunu yeniden başlayınca
  okur; konteyner olan sunucuda yeniden başlatma operatöre bırakılır ve söylenir (K-150 ile aynı).
- **Yer kalmadığında dağıtım çareyi yazar** (`internal/execclient`).
- **Bilinen sınır:** silinen uygulamanın boş ağı Docker'da kalır. Silmek yürütücüye yeni bir çağrı ister ve yürütücünün satır sınırı dolu; aynı adla
  kurulan uygulama eski ağını kullanır.

## K-196 — Uygulamaya hazır servis ekleme (2026-12-29)

`kadran service list` gömülü tarifleri sunucuya bağlanmadan gösterir. `kadran service add blog mysql` servisi uygulamanın özel ağına ekler.
Bağlantı değişkenleri zaten varsa durur. Uygulama yayındaysa çalışan commit'i yeniden dağıtır. `-no-deploy` ile veya henüz yayına çıkmamış
uygulamada yalnız tanımı kaydeder. Hazır imajla kurulan uygulama parça alamaz.

- **Parçanın kendi kaynağı olabilir.** Ayrı uygulamalar birbirinin ağına ulaşamaz. Bu yüzden K-194'ün parçasını kullanıyoruz.
  Yürütücü servis deposunu da izin listesinden geçirir. Servisin etiketi kendi commit'ini taşır. Tanımı ve commit'i aynı kaldıkça
  yeniden derleme farklı bir imaj kimliği üretse bile çalışan konteyner korunur.
- **Tek güncelleme.** İstemci önce `GetApp` yanıtında `kadran-services: 1` başlığını arar. Eski sunucu parçayı atlayıp yalnız ortamı
  yazabilirdi. Parça ve bağlantı değişkenleri tek işlemde değişir. Yalnız yeni değerler mühürlenir. Yarım kalan ekleme aynı ayarlarla
  sürer. Servis komutları açılmayan konteynerin parolasını gösterebilecek ham çıktıyı atlar, hata nedenini bildirir.
- **Kaldırma iki adımlıdır.** `service remove` parçayı ve bağlantı değişkenlerini tanımdan çıkarır. Sonraki başarılı dağıtım konteyneri
  kaldırana kadar diski başka parçaya vermez. Geri alma servise dokunmaz. Veri diskte kalır.
- **Disk geçmişi.** kadrand hacim dizinlerini okuyamaz. Göç 0020 mevcut tanımlardaki hacim adlarını alır, dağıtım bağlamadan önce adları
  kaydeder. Uygulama silinse de geçmiş kalır. Boş bir disk için de `-reuse-data` gerekebilir. Göçten önce tanımdan çıkarılan veya elle
  oluşturulan dizinler görülemez. `-reuse-data` gereken eski parolayı gizli sorar. `kadran-reuse-data` başlığı yalnız servis adını taşır.
- **Vazgeçilen** seçenekler her servis için ayrı yürütücü çağrısı ve uygulama ağlarını birleştirmekti. İlki ayrıcalıklı kodu büyütür,
  ikincisi uygulamalar arasındaki ayrımı kaldırır.

**Ölçülen** 37 tarif sunucu doğrulamasından ve Dockerfile üretim testinden geçti. Sahte yürütücüyle iki farklı uygulama commit'inde
servis bir kez başladı. Başarısız dağıtımda ve geri almada çalışmayı sürdürdü, sonraki başarılı dağıtımda kaldırıldı. Ayrıcalıklı kod
2997 satır kaldı. Deneme makinesinde (WSL) çalışan Miniflux'a MariaDB eklendi (29 sn), uygulama ona adıyla ulaştı; kaldırılınca konteyner
silindi, disk kaldı; aynı parolayla geri eklenince yazılan veri yerindeydi. **Ölçülmeyen** öbür servislerin bu yoldan eklenmesi ve özel depolu uygulama.

## K-197 — Uygulama diski yedeği, geri yükleme ve mağaza güncellemesi (2026-12-29)

`kadran app backup` uygulamanın ve yan servislerinin disklerini aynı duruşta yedekler. `app backups` listeyi, `app restore` seçilen
yedeği getirir. Tasarım `docs/specs/2026-12-29-uygulama-yedegi-design.md` dosyasında.

- **Tutarlılık için kısa da olsa kesinti var.** Çalışan SQLite veya MariaDB dosyalarını sırayla kopyalamak tutarlı bir görüntü vermez.
  Dağıtım ve gözetmenle aynı kilit alınır. Disklerde kullanılan alanın toplamı (geri yüklemede iki katı) ve 512 MiB pay sığmadan uygulama
  durdurulmaz. Arşiv en hızlı gzip düzeyiyle yazılır: küçük arşiv yerine kısa kesinti.
  İstemci kopsa da parçalar ve uygulama yeniden başlatılır. Uyuyan uygulama ise yedekten ve geri yüklemeden sonra yine durur; geri yüklemede
  yalnız yeni verinin sağlık denetimi için açılır.
- **Bir kez hazırlanan diskin sahibine salt okunur iş dokunmaz.** Eksik dizin oluşturulur ve sahiplenir, var olan dizin olduğu gibi kalır.
- **Yürütücüye dosya okuma yetkisi eklenmedi.** Her iş canlı uygulamanın veya parçanın yerel imajından türetilir, aynı kullanıcıyla
  çalışır. Hazır imajda da canlı sürümün etiketi kullanılır. Her sahibin işi kendi etiketini alır
  (`part-kadran-backup`, `-1`, `-2`…), Postgres imajını ezmez; imajların hepsi yer ölçülürken, uygulama çalışırken hazırlanır.
  Yedek diski için 16 bağlama yerinden biri ayrılır. İşin başarı satırı o işe özel rastgele değeri taşır.
- **Bağlar olduğu gibi saklanır, yuva ve borular atlanır.** MySQL diskinde mutlak, npm klasöründe `../` bağ durur. Bunları reddeden ilk sürüm o
  uygulamaları hiç yedekleyemiyordu. Açarken `os.Root` bağ üzerinden disk dışına yazdırmaz. Bozuk UTF-8 taşıyan dosya adı da saklanır.
- **Yarım arşiv yayımlanmaz.** İş dosyayı eşitledikten sonra adını değiştirir. Kesilen işin `.partial` artığını sonraki yedek siler. Aynı saniyedeki ikinci kayıt ilk boş saniyeyi alır.
  Geri yükleme önce mevcut veriyi yedekler. İş özeti doğrular, yolları denetleyerek ayrı dizine açar. Sağlık denetimi başarısız
  olursa eski dosyalar ve veritabanları geri getirilir.
- **Son 7 elle, 7 gece ve 2 geri yükleme öncesi yedek** ayrı sayılır. Postgres ve Redis dökümlerinin adları da kayda girer.
  Yeni veritabanı imajları bu kayıtların kullandığı dökümleri budamaz. Eski imajlarda bu koruma için veritabanı imajı güncellenmelidir.
  Gece yedeği isteğe bağlıdır. Uygulama adına göre 03.00–05.00 UTC arasına dağıtılır. Son gece denemesi yedek bırakmadıysa ya da son
  yedek 26 saati geçtiyse `app_backup` alarmı açılır. Süre, ayar yeni açıldıysa o andan sayılır: yoksa alarm ilk geceyi beklemeden çalardı.
- **Mağaza güncellemesi ayrı komut.** `app upgrade` canlı commit ile istemcideki tarifi karşılaştırır. Fark varsa yedek alır,
  eksik ortam adlarını ve diskleri ekler, sağlık adresini tarifinkine çeker ve tarifin commit'ini açıkça dağıtır. Dağıtım başarısızsa eski ayarlara, sürüme ve yedeğe dönmeyi dener.
  Ayrı RPC çağrıları arasında istemci kapanırsa kurtarma otomatik tamamlanamaz.
- **Vazgeçilenler** kesintisiz ve artımlı yedek ile dosya seçerek geri yükleme. Kopyalar aynı sunucuda kalır.

**Ölçülen:** Windows testlerinde yarım yazma, bozuk özet, dizin dışına çıkma, aynı saniye, saklama sayıları, eksik yedek alarmı
ve hata sonrası yeniden başlatma sınandı. Sağlıksız yükleme ve başarısız güncellemede geri dönüş sahte servislerle sınandı.
Ayrıcalıklı kod 2997 satır. Deneme makinesinde (WSL, 32 çekirdek) gerçek WordPress + MySQL ile denendi: diskler 307 MB, arşivler 52 MB.
Yedekten sonra değiştirilen dosya eski hâline döndü, eklenen dosya silindi. Uygulama iki yedekte 9,5 ve 7,9 sn, geri yüklemede 15,1 sn
yanıt vermedi. İstemci geri yüklemenin ortasında kesildiğinde uygulama yeniden açıldı, yarım klasör kalmadı.
**Ölçülmeyen:** canlı Postgres ve Redis ile birlikte geri yükleme, küçük sunucudaki süreler ve çok sayıda uygulamanın gece penceresine sığması.

## K-201 — Dağıtım öncesi ve sonrası komut (2026-12-29)

`kadran app update -pre-deploy 'npm run migrate' -post-deploy 'npm run warm' <uygulama>` iki kabuk komutu kaydeder; boş metin siler.
Tasarım `docs/specs/2026-12-29-uygulama-isleri-design.md` dosyasında.

- **Komut uygulamanın kendi imajıyla, ayrı bir konteynerde çalışır.** Aynı ortam, sınırlar ve ağ; kullanıcı da aynıdır, imaj `ONBUILD USER` ile
  değiştirmediyse. Komut, uygulama yazarının uygulamaya zaten verebildiği yetkiyi aşmaz. Yürütücü değişmedi: iş, uygulamanın
  yerel imajından türeyen `deploy/apprun` imajıdır (busybox + `run.sh`). K-197'nin yedek imajıyla birleştirilmedi: o, Go derleyicisiyle
  derlenen bir arşivci taşıyor ve her dağıtımda onu hazırlamak küçük sunucuda boşuna yük olurdu.
- **Öncesi düşerse yeni sürüm hiç başlamaz.** Yan servislerin yeni hâli ise başlamış olur: göç komutu ilk dağıtımda da veritabanına ulaşmalı.
  **Sonrası düşerse sürüm yayında kalır**; dağıtım bunu söyler ve çıkış kodu 0 olmaz. İkisinin nedeni de sürüm satırına yazılır (`app show`).
  Otomatik dağıtım ikisini ayrı sonuç olarak gösterir ve alarm açar. Geri alma komut çalıştırmaz.
- **Başarı satırı taklit edilemez.** Yürütücü çıkış kodunu bildirmiyor; sonuç, işe özel rastgele değerle başlayan satırdır. Komut aynı kullanıcıyla
  koştuğu için `/proc/1/environ`'ı okuyabilir; değer bu yüzden ortamdan boruya alınır ve betik onsuz yeniden başlar.
- **Diskler bağlanmaz.** Eski sürüm aynı diske yazıyor olabilir. SQLite kullanan uygulama göçünü açılışta yapmalı; diskli uygulamada CLI bunu söyler.
- **Komut metni denetim zincirine yazılmaz** (yalnız "set"/"removed"), MCP'de ve konsol geçmişinde gizlenir: kabuk komutu sır taşıyabilir.
- Mağaza uygulamasında reddedilir. Tek satır, en çok 4096 bayt, en çok 10 dakika. `kadran-` ile başlayan yan servis adları artık ayrılmış.

**Ölçülen:** betik gerçek Docker'da (WSL) Alpine ve kabuğu olmayan (`scratch`) imajla koştu: çıkış kodu geldi, satır sonu yazılmayan çıktı sonucu bozmadı.
Ayrıcalıklı kod 2997 satır kaldı.

## K-202 — Dal önizlemeleri (2026-12-29)

`kadran app update -previews 'feature/*' <uygulama>`: desene uyan en yeni üç dal kendi adresinde çalışır. Tasarım:
`docs/specs/2026-12-29-onizleme-design.md`.

- **Depodaki dallar yoklanır, PR okunmaz**: yeni GitHub izni gerekmez, çatalların kodu kendiliğinden çalışmaz.
- **Hata hiçbir şeyi silmez.** Boş, 100'den uzun ya da okunamayan liste atlanır; depo kimliği değişmişse önizleme dağıtılmaz.
- **Asıl uygulamanın ortamı, diskleri, veritabanları, derleme argümanları ve dağıtım komutları önizlemeye geçmez.** `-preview-env` değeri geldiği anda üç
  yer için ayrı ayrı mühürlenir; `app show` eksik adları yazar.
- **Parola asıl uygulamadan okunur, kopyası tutulmaz.** Korunan uygulamanın denenmemiş sürümü herkese açılmaz; değişen parola süren derlemeyi
  ve GitHub'ı beklemez. Port, sağlık yolu ya da sınır değişince önizleme silinip yeni ayarla kurulur.
  Sağlık yolunun sorgusu (`?token=…`) önizlemeye verilmez: denenmemiş kod asıl uygulamanın sırrını görmesin.
- **Yarım kalan deneme yinelenir, biten yinelenmez.** Kadran dağıtım ortasında yeniden başlarsa aynı commit bir daha denenir. Derlenmeyen, açılmayan
  ya da kullanıcının geri aldığı sürüm denenmez.
- **Asıl uygulama beklemez.** Döngü yalnız önizlemenin kilidini tutar. Asıl uygulamanın ayarı değişirken derlenen önizleme en çok 5 sn
  beklenir; kalanı döngü bitirir ve komut bunu söyler.
- **Bozuk dal alarm üretmez**; sürümünde ve asıl uygulamanın `app show` çıktısında görünür. Masaüstünde Overview'un sayılarına girmez,
  servis ve veritabanı eklenecek uygulamalar arasında gösterilmez.

**Ölçülen (WSL, Docker 29.1.3):** GitHub bağlı değilken `-previews` hiçbir şey açmadan `kadran github status`'a yönlendirdi; imajdan kurulan
uygulamada, joker DNS kaydı ya da genel IPv4 yokken reddedildi; `-previews off` kapalıyken de hatasız geçti. Dal sorgusu gerçek GitHub'da altı dalı
kimlikleri ve tarihleriyle döndürdü.

**Ölçülen (aynı makine, GitHub'a bağlı, özel depo, parolalı uygulama):** açılan dalın konteyneri 12 sn sonra çalışıyordu; ikinci commit 29 sn'de yayına
çıktı (yoklama yaklaşık dakikada bir, süre ona göre değişir). Önizlemenin ortamında yalnız `-preview-env` ile verilen değer vardı, asıl uygulamanın değeri
yoktu. Parolasız istek 401 aldı; asıl uygulamanın parolası yenilenince eski parola önizlemede de hemen geçersiz oldu.
Dal silinince önizlemenin kaydı ve konteynerleri 10 sn'de kalktı. **İmajları ve ağı sunucuda kaldı**: silinen her uygulamada olduğu gibi (K-089),
çünkü imaj silmek yeni ayrıcalıklı çağrı ister. Ağ aynı yere gelen sonraki önizlemede yeniden kullanılır; imajlar disk doldukça elle temizlenir.

**Ölçülmeyen:** joker alan adına gerçek Let's Encrypt sertifikası (denemede sertifika elle kondu).

## K-203 — Uygulama dosyalarına bakma (2026-12-29)

`kadran app files <uygulama> [/klasör]` listeler, `-get /yol [-o dosya]` indirir. Yalnız okur; `-part` yan servisin içine bakar.

- **Aynı iş imajı, diskler salt okunur.** Diskler uygulamadaki yerlerine bağlanır, işin kullanıcısının (imaj değiştirmediyse uygulamanın
  kullanıcısı) okuyabildiği görülür. Aynı commit'in daha yeni ve başarısız bir derlemesi imaj etiketini taşıdıysa uygulamanın dosyaları gösterilmez;
  yan servislerin imaj kimliği kaydedilmediği için onlarda bu ayrım yapılamaz.
  Uygulamanın ortam değişkenleri işe verilmez; `/proc`, `/sys` ve `/dev` okunmaz. Aygıt, boru ve yuva da okunmaz. Denetimle okuma arasında uygulama bağı
  değiştirebilir; okunan yine işin kendi konteyneridir.
- **Uygulamanın sırasında çalışır**: dağıtım sürerken bekler.
- **İşin imajı aynı sürüm için yeniden kullanılır.** Docker önbellekteki imaj için de depoyu GitHub'dan okuyordu: her bakış 5 sn sürüyordu. Kadran
  hangi imajdan türediğini bellekte tutar; sürüm değişince ya da imaj budanınca yeniden derler.
- **Liste en çok 1000 ad**, gösterilmeyenlerin sayısı yazılır. Adlar base64 ile taşınır; denetim ve yön karakterleri ekranda kaçırılır.
- **Dosya en çok 5 MB.** Konteyner günlüğünden base64 olarak geçer, günlük 3 × 10 MiB'ta dönüyor. SHA-256, gönderilen baytlardan hesaplanır,
  sunucuda ve istemcide doğrulanır; uymayan dosya diske yazılmaz. Var olan yerel dosyanın üstüne yazılmaz.
- **Denetim zincirine yol da yazılır**: dosyalar parola içerebilir. Masaüstü onay ister, MCP'de yoktur, `-get` masaüstü konsolunda çalışmaz.

**Ölçülen:** 5 MiB'lık dosya 0,7 sn'de, 1005 dosyalı klasör 0,9 sn'de (WSL, imaj hazırken) geldi; özet tuttu. Boşluklu, satır sonlu, `-` ile
başlayan adlar doğru okundu; okunamayan dosya, boru, 5 MiB'tan 1 bayt büyük dosya ve `/proc/1/environ` reddedildi.

## K-206 — Ağı silinmiş konteyner yeniden kurulur (2026-12-29)

Durmuş bir uygulamanın ağı silinirse (`docker network prune` durmuş konteynerin ağını da siler) uygulama bir daha açılmıyordu. Konteyner ağa adıyla
değil kimliğiyle bağlıdır; Kadran aynı adla yeni ağ açsa da başlatma her seferinde 404 veriyordu.

- **Kadran bu iletiyi görünce konteyneri silip aynı imajdan ve disklerden yeniden kurar**: uygulama kopyaları, yan servisler, Postgres ve Redis.
  Ağı duran konteynere dokunulmaz. Silinen konteynerin eski günlüğü gider.
- **Docker'ın iletisi okunur** (`internal/execclient/network.go`), yürütücüye satır eklenmedi. Yalnız 64 haneli ağ kimliği geçen ileti sayılır;
  Docker metni değiştirirse onarım çalışmaz, başka bir konteyner silinmez.

**Ölçülen (Docker 29.1.3, WSL):** daha önce çalışmış konteynerin ağı silinince başlatma `failed to set up container networking: network <kimlik> not
found` ile 404 verdi; aynı adla yeni ağ açıldıktan sonra da aynı cevap geldi.

## K-204 — Kullanılmayan uygulamayı uyutma (2026-12-29)

Küçük sunucuda seyrek kullanılan bir uygulama, istek yokken de bellek tutar. `kadran app update -sleep-after 30m blog` ile yarım saat
istek gelmeyince uygulama ve yan servisleri durur. İlk istek onları uyandırır. Tasarım için `docs/specs/2026-12-29-uyuyan-uygulama-design.md`.

- **Varsayılan kapalı.** Alan adı gerekir. Süre 5 dakika ile 7 gün arasındadır. `0` uyandırır ve uyutmayı kapatır. İç ağdan gelen istekleri
  ve zamanlanmış işleri Caddy göremediği için komut bunlara bağımlı uygulamalarda uyku kullanılmamasını hatırlatır.
- **Caddy sayar, kadrand karar verir.** Yeni soket ve yürütücü çağrısı gerekmedi. Sayaç yalnız son isteğin zamanını ve süren istek sayısını
  bildirir. 4xx yanıtı süreyi uzatmaz; parola kapısından dönen istek sürerken de sayılmaz. Açık bağlantı, eksik ya da 30 saniyeden eski ölçüm uyutmayı engeller. Sayaç sıfırsa süre baştan sayılır.
- **Uyku kaydı kalıcıdır.** Göç 0025 süreyi ve uyku başlangıcını tutar. Uygulama kilidi altında etkinlik yeniden okunur. Uyku rotası
  doğrulanmadan konteynerler durmaz; rota değiştikten sonra etkinliğe bir kez daha bakılır, istek varsa uykudan vazgeçilir. Postgres ve Redis çalışır. Gözetmen uyuyan uygulamayı ve yan servislerini atlar.
- **Vazgeçilen seçenekler.** Caddy'nin doğrudan kadrand'a seslenmesi internetteki isteğe denetim düzlemine giden bir yol açardı.
  İsteği bekletmek de yapılandırma değişince onu yeni hedefe aktaramazdı. Bunun yerine aracı, varsa parola kapısından sonra 503 ve üç
  saniyede bir yenilenen sabit bir sayfa verir. Tarayıcı dışındaki istemci isteği kendisi yinelemelidir.
- **Uyandırma.** Önce yan servisler, sonra uygulama başlar. Hazır kapısı düşse de uyku kaydı silinir ve olağan onarım ile alarm yolu açılır.
  Dağıtım ve geri alma, yeni sürüm etkinleşirken aynı işlemde uyku kaydını siler.

**Ölçülen:** Yerel gerçek Caddy testinde parolasız istek 401 aldı ve sayılmadı. Parolalı istek 503, `Retry-After: 5` ve `no-store` aldı.
Sahte saatle 5 dakikalık eşikte 299. saniyede uygulama çalışıyordu, 300. saniyede uyudu. Ayrıcalıklı yüzey 2997 satır kaldı.

**Ölçülen (WSL, Docker 29.1.3, 5 dakikalık eşik):** Uygulama son istekten 5 dk 28 sn sonra durdu; Postgres ve Redis çalışmaya devam etti, alarm
açılmadı. İlk istek 503 ve bekleme sayfası aldı, uygulama 4,7 sn sonra yanıt verdi. Yanına MySQL eklenince makinenin kullandığı bellek uyurken
1464 MB'tan 1021 MB'a indi, uyanma 7,8 sn sürdü. Parolalı uygulamada yarım dakikada bir gelen parolasız istekler (401) uyumayı geciktirmedi,
uyuyanı da uyandırmadı. Uyurken makine yeniden başlayınca uygulama uyur kaldı, ilk istek onu uyandırdı.
Parolalı WordPress + MySQL'de girişli ziyaretçi 20 saniyede bir gelirken uygulama 6,5 dakika uyumadı, yalnız parolasız istek gelirken 297 sn'de uyudu. Uyurken
alınan yedek (23 sn) ve geri yükleme (30 sn) sonrası uyur kaldı, girişli ilk istekten 9,1 sn sonra uyandı. **Ölçülmeyen:** daha küçük gerçek sunucudaki uyanma süresi.

## K-207 — Parolalar ve kasa anahtarı Vynk'te (2026-12-30)

Kasa anahtarının güvenli kopyası kullanıcının işiydi: `sudo cat` ile ekrana dökülüp elle kopyalanıyordu. Mağazadan kurulan uygulamanın parolası da
masaüstü konsoluna düz yazı olarak basılıyordu. İkisi artık bu bilgisayardaki parola yöneticisi Vynk'e gidebiliyor. Tasarım için
`docs/specs/2026-12-30-vynk-design.md`.

- **Yeni şifreleme yok.** Sunucudaki kasa (K-123) olduğu gibi kalır; Vynk anahtarın bir KOPYASINI tutar. Sunucu ona bağımlı değildir, ayrıcalıklı
  yüzeye satır eklenmedi.
- **Tek yol `vynk` komutu.** Kadran Vynk'in kasa dosyasını ve köprü anahtarını okumaz, ana parolasını istemez. Değer araca standart girdiden gider,
  ondan standart çıktıdan gelir; argümana ve hata metnine girmez. Her kayıt ve her değer okuma Vynk'te onay ister.
- **Kart ve kayıt ayrı.** Arayüz kartın metnini gösterir, kaydı görmez: "Vynk'e kaydet" yalnız çalışmanın kimliğini yollar. Yazılan kayıt listeden
  çıkar; hatadan sonraki deneme onu ikinci kez açmaz. Kart kapanınca değer bellekten silinir.
- **Kasa anahtarı gösterilmez.** Sunucudan belleğe okunur, Vynk'e yazılır. Bu bilgisayarda yalnız tarih ve AÇIK anahtar kalır: aynı anahtar ikinci
  kez `-again` ister, yeniden kurulan sunucununki istemez.
- **"Vynk'ten al" değeri onaydan sonra okur.** Kadran'ın onay kutusu adlarla kurulur. Vynk reddederse sunucuya hiçbir istek gitmez. Elle yazılmış
  bir adla çakışan seçim gönderilmez.
- **Vynk sunucu tarifi değildir.** Mağazada kartı vardır ama `app install vynk` yoktur: kasa sunucuya konmaz. `vynk up`'ın arkada bıraktığı süreç,
  öteki araçların aksine Kadran'la birlikte ölmez (`toolrun.Start`).
- **Mağazadan kurulum yalnız masaüstünde, 64 bit Windows'ta** (`desktop/internal/vynkapp`). Sürüm, adres, boyut ve SHA-256 Kadran'ın içinde sabittir;
  arayüz adres veremez. K-179'daki "Kadran indirmez" kararı Kadran'ın kendi kurulum dosyası içindi, burada özet zaten kurulu olan Kadran'dan gelir.
  Yeni Vynk için dört alan birlikte değişir ve yeni Kadran yayınlanır: Vynk kendiliğinden güncellenmez.
- **Program ile kasa ayrı:** program `%LOCALAPPDATA%\Programs\Vynk\<sürüm>`, kasa `%LOCALAPPDATA%\Vynk\data`. Kaldırma yalnız sürüm adlı dizinleri siler.
  Güncelleme yeni sürümü yanına koyup çalıştığını görmeden eskisini durdurmaz; yenisi açılmazsa eskisi geri gelir.
- **Kullanıcının kendi Vynk'i varsa ikincisi kurulmaz:** ikinci kopya ikinci kasa demektir. Kadran o kopyayı açar ve durdurur, güncellemez, kaldırmaz.
- **Sınır:** Kadran'ın kurduğu Vynk yalnız Kadran'dan açılır. Dizinindeki `Vynk.bat` doğrudan çalıştırılırsa kendi klasöründe boş, ayrı bir kasa açar.

**Ölçülen (Windows, Vynk 1.0.0 `3ba192d`, uydurma kasalı ayrı kopya):** Aç 0,3 sn sürdü, başlatan süreç bitince Vynk yaşamaya devam etti. Kaydet, al,
ikisinin reddi ve kilitliyken ikisi beklenen sonucu verdi; onaylanmayan istek 60,1 sn'de "süre doldu" oldu. İçinde `"%TEMP%"^&|ğ\n` geçen parola
bozulmadan kaydedildi, benzer bir değer bozulmadan okundu. Kaydedilen parola ve anahtar köprü listesinde görünmedi. `kadran vault save`
WSL'deki geçici bir sshd'den, uydurma anahtarla denendi: Vynk'e giden anahtar sunucudakiyle aynıydı ve `age` ile mühürlenmiş bir değeri açtı; anahtar ne
komutun çıktısında ne de iki programın dosyalarında düz yazı olarak bulundu. **Ölçülmeyen:** kurulu bir Kadran sunucusundan `vault save`, `-sudo` ile.

**Ölçülen (Vynk 1.1.0'ın GitHub paketi, geçici dizin, uydurma kasa):** indirme, denetim ve kurulum 4 sn, çalışırken güncelleme 4,6 sn sürdü. Kasa güncellemeden
sonra açıldı, kaldırmadan sonra `vault.db` bayt bayt aynıydı, yeniden kurulunca içindeki kayıt yerindeydi. **Ölçülmeyen:** iki gerçek Vynk sürümü arasında
güncelleme; eski sürüm aynı programın adı değiştirilmiş kopyasıydı.

## K-208 — Agents sayfası: yardımcının izinleri ve değiştiren araçlar (2026-12-30)

K-195 yalnız okuyordu ve masaüstünde görünmüyordu. Artık yardımcı, kullanıcının sunucu başına verdiği izinle dağıtabilir, geri alabilir ve yedek alabilir;
bağlama komutu, izinler ve yaptıkları Agents sayfasında. Sunucuda yeni bir şey yok: aynı RPC'ler, aynı oturum, aynı denetim kaydı.

- **Başlangıç yalnız okuma.** Dağıtma ve geri alma ayrıca seçilen uygulamalarda geçer. Silme, yedekten geri yükleme ve gizli değer okuma için araç
  da izin de yoktur. Yardımcı commit ya da dal seçemez; uygulamanın kendi dalı dağıtılır.
- **İzin bu bilgisayarda**, `kadran/agents` altında, sunucu adresinin özetiyle adlandırılmış dosyada (`internal/agents`). `kadran mcp` her çağrıda yeniden
  okur: kapatılan izin açık oturumda da hemen geçer. Bozuk, başka sunucuya ait ya da daha yeni sürümün yazdığı dosyada okuma dahil hiçbir şeye izin yok.
- **İzin genişletmek yerel onay ister**, daraltmak istemez: ele geçmiş bir arayüz yardımcıya sessizce yetki veremez.
- **Başladığı kaydedilemeyen iş yapılmaz.** Okuma, kayıt yazılamasa da sürer. Kayıttaki yardımcı adı istemcinin kendi söylediğidir, kanıt değildir;
  sunucunun denetim kaydı işi kullanıcının anahtarıyla yazar.
- **Aynı sunucu, aynı izin.** Adres önce tek biçime getirilir (`HOST`, `host:22`, `host.`): yoksa başka yazılan adres kapatılmış izni değil dosyasız
  sunucununkini, yani okumayı alırdı. SSH takma adı ile gerçek adresi ayrı sunucu sayılır.
- **Değişiklikler ayrı dosyada kaydedilir** ve listenin yarısı onlara ayrılır: çok okuyan yardımcı yaptığı dağıtımı listeden düşüremez.
- **Uzun iş arkada sürer.** İstemciler aracı bir dakika kadar bekler; 45 saniyede bitmeyen dağıtımın sonucu `last_change` ile sorulur. Aynı anda tek
  değişiklik olur, istemci kapanınca süren iş iptal edilir. Derleme çıktısı yardımcıya gitmez: sır taşıyabilir.
- **Sınır, kum havuzu değildir.** İzinler yalnız MCP yolunu tutar. Bu bilgisayarda komut çalıştırabilen yardımcı `kadran deploy`ı kendisi çağırabilir ya
  da izin dosyasını değiştirebilir. K-195'in "zararı, değiştiren araç olmaması sınırlar" cümlesi yazma izni verilen sunucuda geçmez: günlükteki
  bir metin yardımcıyı izinli bir işe kandırabilir. Sayfa ilkini açıkça yazar.
- **Eski komut izinlere bakmaz.** v0.32'den eski `kadran` yalnız okur ama okuma kapatılsa da okur; sayfa komutun sürümünü sorup söyler.
- **Bağlama komutunda `--` tırnaklı.** PowerShell, npm'in kurduğu `.ps1` başlatıcılarına çıplak `--`yi vermez; Gemini ve OpenCode o zaman `-s`yi kendi
  bayrağı sanıp reddediyordu. Claude Code'un varsayılanı tek klasör olduğu için `--scope user` yazılır.
- **Hangi programlar.** ChatGPT masaüstü uygulaması ve Codex MCP ayarını paylaşır (OpenAI belgesi), `codex mcp add` ikisini de bağlar; tarayıcıdaki ChatGPT
  yalnız internetteki MCP sunucularına bağlanır. Google, Gemini CLI'yi 18 Haziran 2026'da kişisel hesaplara kapattı (Google Developers Blog; burada da öyle oldu), bu yüzden önce Antigravity'nin
  `agy` komutu yazılır. Ollama'nın kendi MCP ayarı yok; `ollama launch opencode` OpenCode'u onun modeliyle ve kendi ayarlarıyla açar.

**Ölçülen:** Beş yardımcı WSL'deki deneme makinesinde gerçek Kadran'a bağlandı: Codex 0.179.0, Claude Code 2.1.332, Antigravity 1.6.1 (Gemini), OpenCode 2.5.1 ile
Ollama'daki yerel `gemma4:e4b` ve LM Studio 0.4.31 ile yerel `qwen3-8b`. İzin dosyası yokken Codex okudu, dağıtımı geri çevrildi. Tek uygulamaya izin verilince beşi de onu dağıttı, izinsiz
uygulama hepsinde reddedildi; Codex ve Claude Code ayrıca yedek aldı ve geri aldı. İşler sonucuyla kayda geçti; dağıtım sürerken öldürülen OpenCode'un işi "started" kaldı.
Antigravity etkileşimsiz kipte okumayı kendiliğinden çalıştırdı, dağıtımı kullanıcının kuralını isteyip reddetti; kural verilince çalıştırdı. Sayfanın yazdığı izin dosyasını Windows'taki `kadran mcp` okudu.
Kabuğu açık bırakılan yerel model bir ara `kadran app list`i kendisi çalıştırdı: yukarıdaki sınırın gerçek örneği. Bağlama komutları geçici ayar klasörlerinde denendi:
Codex, Gemini CLI 0.60.0 ve OpenCode PowerShell 7, Windows PowerShell 5.1 ve Git Bash'te, Codex ve Gemini cmd'de de; Claude Code PowerShell 7 ve cmd'de; `agy` Git Bash'te, gerçek ayara geçici kayıtla.
LM Studio `mcp.json`a geçici yazılan kaydı okudu ve her araçtan önce kendi penceresinde sordu.
**Ölçülmeyen:** ChatGPT uygulamasının kendisi; 45 saniyeden uzun dağıtımı gerçek bir yardımcının `last_change` ile izlemesi;
yerel onay kutusunun ekrandaki görünümü.

## K-209 — Dockerfile'sız kurulum (2026-12-30)

Dockerfile'ı olmayan github.com deposu da yayınlanır: `kadran-git` projenin türünü tanır ve Dockerfile'ı şablondan yazar. Tasarım ve seçenekler:
`docs/specs/2026-12-30-dockerfilesiz-design.md`. Yürütücü değişmedi.

- **Yol.** kadrand derlemeden hemen önce `kadran-git`e `StageBuild` der. O arşivi indirir, yalnız kökteki birkaç küçük dosyayı okur, depodan hiçbir şey
  çalıştırmaz. Dönen `.kadran/<özet>/Dockerfile` yolu yürütücünün her zamanki isteğine yazılır; arşivi `kadran-git` o dosya eklenmiş hâliyle verir.
  Elle, otomatik ve önizleme dağıtımları aynı yerden geçer.
- **kadrand cevaba güvenmez.** Tür listeden, yol kalıptan değilse ya da komutta denetim karakteri varsa derleme başlamaz. `kadran-git` neden
  hazırlayamadığını metinle değil kodla söyler (K-167).
- **Türler:** Go, Python, Node.js, tek sayfa site, düz site. Depodaki Dockerfile kazanır, seçilen tür ikisini de yener. PHP ve Ruby depoları baştan
  reddedilir: Laravel deposu `package.json` yüzünden site sanılıp derlemenin sonunda düşüyordu (ölçüldü).
- **`PORT` imaja yazılır.** Tasarım onu konteynere vermeyi söylüyordu; olmadı, çünkü ortam değerleri kasa anahtarıyla mühürlü ve kadrand düz değer
  ekleyemez. Uygulamanın portu kurulduktan sonra değişmediği için eski sürüme dönüş yine bozulmaz. Kullanıcının `PORT`u imajdakini ezer.
- **Komut `bash` ile açılır.** Debian'ın `sh`'ı yerini uygulamaya bırakmıyor, kapanış sinyali uygulamaya ulaşmıyordu: durdurma 10,3 sn sürüp zorla
  bitiyordu, `bash` ile 0,3 sn. npm ve pnpm `start` betiğini kendi kabuğunda açtığı için ona da `bash` söylenir.
- **Komut sır olabilir.** Denetim kaydına yalnız "set" yazılır, `kadran mcp` göstermez, dağıtım çıktısı kullanıcının komutunu yazmaz (CI anahtarı onu
  herkese açık bir günlüğe taşıyabilir): Docker'ın kendi `Step … : CMD …` satırı da yazıyordu (ölçüldü), kadrand o satırı değiştirerek geçirir. `app show` yöneticiye gösterir; imajın içinde de durur.
- **Aynı commit'i derleyen iki uygulama** birbirinin Dockerfile'ını arşivde görür, çünkü yürütücü yol söylemeden arşiv ister. Şablonlar `.kadran`ı
  depodaki kod çalışmadan siler.
- **Eski sunucu** alanı sessizce atar; CLI ve masaüstü cevaba bakar ve kaydedilmediyse söyler.
- **Masaüstü** uygulama kurulmadan önce sorar (`InspectBuild`, yalnız yönetici). Commit'i istemci çözer, çözemezse dalı sunucu GitHub uygulamasıyla.
- **Bedeller.** Kadran imaj silmediği için (K-089) her derleme diskte kalır; Go derleme aşamasının etiketsiz imajları deneme makinesinde 1,91 GB göründü
  (katmanlar paylaşıldığı için gerçek pay daha az, ölçülmedi). Herkese açık depo da `kadran-git`ten geçer. Arşiv 128 MiB, açılmışı 512 MiB, 100.000 dosyadır; sembolik bağ taşıyan depo kurulmaz. Bağımlılıklar her
  kaynak değişiminde değil, kendi dosyaları değişince yeniden iner.

**Ölçülen** (WSL deneme makinesi, Docker 29.1.3, klasik derleyici, konteyner uid 1000 ve bütün yetkiler düşük). Taban imajların bir bölümü önceden inmişti, üçer
derleme birlikte koştu; süre oluşturma ve yayına alma dahildir:

| Depo | Tür | Süre | İmaj |
|---|---|---|---|
| `heroku/node-js-getting-started` | Node.js | 37 sn | 468 MB |
| `heroku/go-getting-started` | Go | 73 sn | 149 MB |
| `render-examples/flask-hello-world` | Python | 22 sn | 187 MB |
| `effector/vite-react-template` | tek sayfa site | 50 sn | 161 MB |
| `mdn/beginner-html-site-styled` | düz site | 14 sn | 161 MB |

`heroku/python-getting-started` (Django) kendi `ALLOWED_HOSTS` ayarı yüzünden sağlık kapısında 400 ile durdu ve trafik taşınmadı; `DYNO=1` verilince yayına çıktı. Tek
sayfa sitede derin adres açıldı; düz sitede olmayan sayfa ve `.gitignore` 404 döndü. Aynı commit iki ayrı komutla aynı anda derlendi, ikisi de kendi komutuyla
açıldı. Eski sürüme dönüş çalıştı; Dockerfile'lı depo kendi dosyasıyla kuruldu, tanınmayan depo derleme başlamadan reddedildi.
**Ölçülmeyen:** komutu gizlenmiş derleme çıktısı gerçek Docker'la, `pnpm`in sinyali iletmesi, PHP reddi gerçek depoyla, arm64, 1 GB'lık sunucuda Node derlemesi, özel depo ve otomatik dağıtımla canlı deneme, GitHub'ın jetonsuz indirme sınırı.

## K-210 — Ziyaretçi başına istek sınırı (2026-12-30)

`kadran app update -rate-limit 120 blog`: bir ziyaretçi dakikada en çok 120 istek gönderir, fazlası 429 alır ve uygulamaya ulaşmaz. Varsayılan kapalı, 0 kaldırır;
aralık 30–100.000. Dağıtım beklemeden geçerli olur; masaüstünde uygulama sayfasındadır.

- **Kendi küçük modülümüz** (`build/caddy/limit`), `caddy-ratelimit` eklentisi değil: o rotaya serbest anahtar şablonu ve ayrı depolama getirir. Aracı (kadran-proxy)
  ise yalnız sayı taşıyan tipli bir alan kabul etmeli; kadrand rotaya başka bir şey yazamaz.
- **Kayan pencere.** Önceki dakikanın sayısı, son 60 saniyeye düşen payı kadar sayılır: dakika sınırında iki katı geçmez. Durdurulan istek sayılmaz,
  yani beklemeden deneyen kilitli kalmaz. `Retry-After` gerçekten yeten süredir.
- **Ziyaretçi, bağlantının adresidir**; IPv6'da /64. `X-Forwarded-For` okunmaz: onu ziyaretçi yazabilir. Cloudflare arkasında herkes onun adresiyle geldiği
  için `CF-Connecting-IP`, yalnız bağlantı Cloudflare'in yayımladığı aralıklardan geliyorsa okunur. Başka bir CDN'in arkasında ziyaretçiler birlikte sayılır.
- **Parola kapısından önce durur** ve uyuyan uygulamada da kalır: parola denemeleri de sayılır. Alt sınırın 30 olması, 3 saniyede bir yenilenen uyanma
  sayfasının sınıra takılmaması içindir.
- **Bellekte ve sınırlı:** uygulama başına dakikada 10.000 adres. Dolunca yeni adresler sayılmadan geçer; bu kadar çok adresten gelen yükü adres başına sınır zaten
  durduramaz. Yapılandırma yeniden yüklenince sayılar kalır, Caddy yeniden başlayınca sıfırlanır.
- **Önizleme** asıl uygulamanın sınırını kullanır (parola gibi, K-202).
- **Bu, DDoS koruması değildir**: istek yine sunucuya gelir ve TLS'i açılır.

**Ölçülen:** gerçek Caddy'de Kadran'ın ürettiği rotayla 10 yanlış parola ve 20 doğru istek geçti, sonraki 429 aldı ve uygulamaya ulaşmadı; araya giren yapılandırma yüklemesi sayacı
sıfırlamadı. 18 mutant yakalandı.
**Ölçülmeyen:** gerçek sunucuda ve gerçek Cloudflare arkasında deneme, yük altında gecikme.

## K-211 — Kadran'ın veritabanı ve eski sürümler masaüstünden (2026-12-30)

`kadran backup restore <yedek> root@sunucu`; masaüstünde sunucunun yedek satırındaki **Restore** ve uygulama sayfasındaki **Old versions** aynı komutları konsola yazar.

- **Sunucuda yeni yetkili kod yok.** Geri yükleme kadrand kapalıyken koşmak zorunda, durdurup başlatmak root ister. Komut `key` ve `vault save` gibi kullanıcının kendi root
  SSH'ı ya da parolasız sudo'suyla gider; yedeği root değil, kadran kullanıcısı olarak kadrand'nin eski `--restore` seçeneği yerine koyar. Masaüstünde yönetici ayarı
  açık olmalı ve sunucunun adı yazılmalı.
- **Kadran kapalı kalmaz.** Bozuk yedekte veritabanı değişmez ve kadrand yeniden açılır. Yedek yerine konup kadrand açılmazsa önceki durum geri konur. SSH'ın kopması betiği kesmez.
- **Yeni sürümün numarası sunucuda duran konteynerleri atlar** (`SkipReleases`). Ölçülünce çıktı: geri yüklenen kayıt r1'de kalıyor, sunucuda r2 duruyordu; sonraki
  dağıtım r2 adını alıp "ad kullanımda" diye düşüyordu. Artık konteynerleri var olan boşaltma adımı (`drainStale`) toplar.
- **Güvenlik kopyası 0600.** SQLite dosyayı umask'e göre 0644 açıyordu; dizin 0700 olduğu için başkası okuyamıyordu.
- **Bedel:** yedekten sonra kurulan uygulama listeden düşer ve adresi kapanır, konteyneri çalışır kalır. Komut bunu yazar. Denetim zinciri de o ana döner (`-anchors-since`).

**Ölçülen (deneme makinesi, sunucudaki betik gerçek Kadran'la):** değişen ayar geri geldi, kadrand açık kaldı, iki denetim zinciri geçerliydi; olmayan ve bozuk yedekte
hiçbir şey değişmedi; yedekten sonra kurulan uygulamanın rotası kalktı, ötekilerinki kaldı. Açılmayan yedekten dönüş gerçek bash ve sahte systemctl ile sınandı. 13 mutant yakalandı.
**Ölçülmeyen:** komutun SSH üzerinden gerçek sunucuda koşması; numara atlamanın gerçek Docker'la denenmesi.

## K-212 — Kurulum sihirbazı: komut, kısayol, klasör (2026-12-30)

`Kadran-Setup.exe` uygulamanın yanında `kadran` komutunu ve masaüstü kısayolunu da kurabilir, uygulamanın klasörünü sorar. Agents sayfası (K-208) komutu istiyordu ama
pencereden kuran birinde komut yoktu.

- **Komut hep `%LOCALAPPDATA%\Programs\kadran`'da**, `get-kadran.ps1` ile aynı yer: iki ayrı kopya olmaz. Yayında kurulumun taşıdığı dosya, yayımlanan
  `kadran-<sürüm>-windows-amd64.exe`'nin aynısıdır (`KADRAN_CLI`).
- **Path'i NSIS değil komutun kendisi yazar** (`kadran path add|remove`): NSIS'in metinleri 1024 karakterle sınırlı, uzun bir Path'i keserek geri yazardı. Değer
  değişkenleri açılmadan okunur, türü (REG_SZ / REG_EXPAND_SZ) korunur. Masaüstü konsolunda bu komut kapalıdır.
- **Kurulum yalnız kendi koyduğunu kaldırır.** Önceden kurulmuş komut güncellenir ama kaldırılmaz; kayıt bunu ayrı tutar (`Cli` = 2).
- **Sessiz kurulum ekleri sorulmadan kurmaz** (winget böyle kurar) ve bunu bir seçim olarak yazmaz; önceki seçim varsa ona uyar.
- **Çalışan komut da güncellenir:** Windows çalışan bir `.exe`'yi sildirmez ama adını değiştirtir. Eskisi `.old` olarak bekler, sonraki kurulum siler.
- **Kurulumun açtığı uygulama Path'in eski hâlini taşır**; Agents sayfası komutu bu yüzden kendi dizininde de arar.
- **Boyut.** Kadran.exe 22,17 MB'a çıkıp 22 MB sınırını (K-169) aşmıştı. Sınır yükseltilmedi: betik ve stil ikiliye gzip'li gömülür (`desktop/internal/packed`), 21,56 MB oldu.
  Kurulum dosyası komutla birlikte 11,8 MB.

**Ölçülen:** kurulum dosyası gerçek NSIS ile derlendi; klasör, kısayol ve kayıt yerleri değiştirilmiş kopyası kuruldu, güncellendi, kaldırıldı: ekler seçilince geldi, seçilmeyince ve kaldırınca gitti,
önceden kurulu komut kaldırılmadı, çalışan komut güncellendi. Kurulum betiğinde 17, komutta ve gömülü dosyalarda 6 mutant yakalandı. Pencere testi beş koşunun üçünde geçti; ikisi bilgisayar
kullanılırken zaman aşımına düştü, tek başına iki koşu üst üste geçti.
**Ölçülmeyen:** değiştirilmemiş kurulum dosyası (bu bilgisayarda Kadran kurulu; CI ölçer), yeni terminalin Path'i görmesi, uzun gerçek Path.

## K-213 — Silinen uygulamadan kalanlar (2026-12-30)

`kadran leftovers list|remove`; masaüstünde silme sonucundaki **Delete its data too** ve sunucu sayfasındaki **Clean up and remove**. `app delete` eskisi gibi veriyi bırakır.

- **Yürütücüye yeni yetki yok.** İmaj, ağ ve disk silmek root ister. İş, K-211'deki gibi kullanıcının kendi root SSH'ı ya da parolasız sudo'suyla gider. İmaj temizliği için
  düşünülen `ImageRemove` çağrısına bu yüzden gerek kalmadı (`docs/specs/2026-12-30-imaj-temizligi-design.md`).
- **Artık = kaydı da konteyneri de olmayan uygulama.** Kayıtlar kadrand'nin yeni `--list-apps` seçeneğinden okunur. Okunamazsa (eski sürüm, bozuk veritabanı, yanıtsız Docker)
  hiçbir şey silinmez: boş liste "hiç uygulama yok" sayılsaydı bütün veriler giderdi. Konteyneri duran ama kaydı olmayan uygulama (K-211) artık değildir.
- **Adaylar kayıttan önce toplanır, kayıt her uygulamadan önce yeniden okunur**: arada kurulan uygulama silinmez.
- **`force` yok:** başka bir konteynerin kullandığı imaj kalır ve komut hata verir.
- **Bedel:** duran uygulamanın eski sürümlerinin imajları ve Docker'ın derleme önbelleği temizlenmez.

## K-214 — Kadran'ı sunucudan kaldırma (2026-12-30)

`kadran uninstall -keep-data|-delete-data root@sunucu`. Kurulumun tersi, aynı root yolundan.

- **Veri seçimi zorunlu**, varsayılanı yok: geri alınamayan taraf yanlışlıkla seçilmesin.
- **`-keep-data`** veritabanını, kasa anahtarını, diskleri, arşivleri, uygulama imajlarını ve `kadran` kullanıcısını bırakır; dosyaların sahibi sonraki kurulumda da aynı olur.
  İlk sürüm imajları siliyordu: yeniden kurulumda veritabanı konteyneri 60 saniyede de açılmadı, çünkü onarıcı onu imajından kurar.
- **`-delete-data`** imajların kendi açtığı adsız Docker disklerini de siler (`docker rm -v`).
- **Docker yanıt vermiyorsa hiçbir şey değişmez**: servisler gidip konteynerler kalsaydı onları yönetecek bir şey olmazdı.
- **Sonunda kalan sayılır.** Adımlar tek tek düşebilir; betik kalan birim, dizin, kullanıcı, konteyner, ağ ve imajı adıyla yazıp hata verir. Yalnız hiçbiri kalmadıysa "kaldırıldı" denir.
- **Kullanıcının olanlara dokunulmaz:** Docker, sshd'nin öbür ayarları, elle değiştirilmiş `daemon.json`. `security fail2ban` ile açılan SSH kuralı da kalır ve komut bunu söyler:
  sessizce silmek sunucunun korumasını düşürürdü. Port engelleri Kadran'ın servisiyle yaşar, onlar gider: onay metni bunu söyler, komut açılan portları tek tek yazar.
  Liste iş başlamadan yazılır ve `/etc/kadran` en son silinir; bağlantı kopsa ya da komut yeniden koşsa da kaybolmaz. Bağlı kalan diskin üstünden veri silinmez.
- **Kurulumla eşleşme testte:** `install.sh`'ın ve birimlerin yazdığı her yol ile açtığı her kullanıcı kaldırma betiğinde aranır.

**Ölçülen (WSL'deki gerçek kurulum, systemd ve Docker'la; K-213 de aynı yerde):** eski sürüm kadrand'de `leftovers` reddetti. Silinen uygulamanın 62,5 MB verisi, 3 imajı ve ağı gitti,
duran uygulamaların konteynerleri yeniden başlamadı. `-keep-data` 6 sn sürdü; bootstrap'tan sonra kasa anahtarı aynıydı, uygulama ve Postgres'i dağıtım yapılmadan birkaç saniyede açıldı,
tabloya önceden yazılan satır okundu. `-delete-data` 5 sn sürdü; Kadran'dan dosya, birim, kullanıcı, konteyner, ağ ve imaj kalmadı, adsız disk de silindi. İkinci koşu "kurulu değil" dedi.
fail2ban kuralının kaldığı bu denemede görüldü. Betiklerde ve komutta 27 mutant yakalandı.
**Ölçülmeyen:** `-sudo` ile kaldırma, uzak yedek açıkken kaldırma, gerçek bir VPS.

## K-215 — GitLab'dan dağıtım (2026-12-31)

`kadran gitlab connect|status|disconnect` ve Integrations sayfasında GitLab kartı. gitlab.com depoları GitHub'dakiler gibi kurulur; tasarım
`docs/specs/2026-12-30-gitlab-design.md`.

- **Kodla giriş değil, ince ayarlı anahtar** (kullanıcı onayı, 31 Aralık). GitLab'ın cihaz akışı `read_api` ister ve hesabın bütün projelerini açar. Eski tür anahtar
  (`api`, `read_api`) da aynı sebeple reddedilir. Bedeli: kullanıcı anahtarı yapıştırır ve en geç 365 günde bir yeniler.
- **Anahtar root SSH'ıyla, standart girdiden** gider; onu `kadran-git` kendi kullanıcısıyla yazar (0600). kadrand ve yürütücü görmez, argümana ve günlüğe girmez.
- **Hesap adı gösterilmez:** üç proje izniyle GitLab onu okutmuyor. Bitiş günü yalnız GitLab söylerse gösterilir; söylemezse komut "günü not et" der.
- **Herkese açık proje bağlantısız kurulur** ve Docker'ın git'iyle iner. Görünürlüğü GitLab bildirir; kodu yalnız üyelere açık olan proje özel sayılır.
- **Aynı ad iki sitede iki ayrı depodur.** Site her istekte taşınır. Sitesiz `--allow-repo` girdisi GitHub'dır; GitLab deposu `gitlab.com/ad/depo` yazılır, yoksa orada
  aynı adı alan bir yabancının deposu listeden geçerdi. Siteyi bilmeyen eski sunucunun yanıtı istemcide elenir.
- **İstek sınırı site başına bekletir:** GitLab'ın sınırı GitHub uygulamalarını durdurmaz.
- **Yeni ayrıcalık yok.** Yürütücü 2998 / 3000 satır; kararı yine `kadran-git` verir.
- **Kapsam dışı:** kendi sunucundaki GitLab ve alt gruptaki projeler; ikincisi açık hata verir.

**Ölçülen (gitlab.com, anahtarsız, 31 Aralık):** arşiv, dal ucu, dal listesi ve olmayan dal beklenen kodları döndü; adı değişen proje 301, geçersiz anahtar 401.
**Ölçülen (WSL'deki gerçek kurulum, systemd ve Docker'la, bağlantısız):** herkese açık bir proje dalın ucunda olmayan bir commit'ten Docker'ın git'iyle derlenip yayına çıktı (21 sn); Dockerfile'sız
statik site arşivden derlendi ve yanıt verdi; otomatik dağıtım açılınca dalın ucu okundu. Uydurma anahtarı GitLab reddetti, sunucuda dosya kalmadı ve günlüğe yazılmadı. Olmayan proje ve alt grup
açık hata verdi. İki dallı bir projede desene uyan dal için önizleme kendiliğinden açıldı; o dalın kendi Dockerfile'ı bozuk olduğundan derlenmedi ve sebep `app show`da göründü.
**Ölçülmeyen:** gerçek bir ince ayarlı anahtar ve onun kapsamadığı özel proje; bunlar bir GitLab hesabı ister.

## K-216 — Yarım kalan yedek, yedek sayılmaz (2026-12-31)

GCP'de `kadran.db.pre-0016_autodeploy` 0 bayttı. `VACUUM INTO` doğrudan hedef ada yazıyordu; süreç o sırada ölünce hedef adıyla boş dosya kalıyor, sonraki açılış "kopya var" deyip göçü
yedeksiz yapıyordu. O göç başarılı oldu, veri kaybı yok; kaybolan yalnız geri dönüş yolu. Sürecin o gün neden öldüğü bilinmiyor.

- **Kopya geçici ada yazılır, diske indirilir, sonra adını alır** (`internal/store/vacuum.go`). Göç öncesi yedek, günlük yedek ve geri yüklemeden önceki kopya aynı yolu kullanır.
- **Boş hedef yeniden alınır.** Dolu kopyaya eskisi gibi dokunulmaz.

**Ölçülen:** yeni test eski kodda düşüyor; üç yeni mutant yakalandı. **Ölçülmeyen:** gerçek bir elektrik kesintisi.

## K-217 — v0.32 yayın öncesi inceleme ve Hetzner denemesi (2026-12-31)

Codex dalı okuyup 13 bulgu yazdı; her biri kodda denetlendi. Onu gerçekti ve düzeltildi:

- **Kaldırma, konteynerlerin gittiğini görmeden veriye dokunmuyor.** Docker yarıda çökerse eskiden veri siliniyor ve sonda "removed" yazılıyordu. Okunamayan liste artık "boş" sayılmıyor;
  kalan güvenlik duvarı tablosu da söyleniyor. Docker çalışıyor ama komutu silinmişse hiçbir şey değişmeden durur.
- **Kaldırma yalnız Kadran'ın kurduğu birimleri siler**, `kadran*` deseniyle değil. `TestUninstallCoversTheInstaller` listeyi `deploy/systemd` ile karşılaştırır.
- **Artık temizliği veriyi kayıt okumasının hemen ardından siler**, yavaş Docker işlerinden önce. Aradaki kısa pencere kapanmadı: kilit, kadrand'ye yeni bir yüzey isterdi.
- **İki geri yükleme aynı anda koşamaz** (`flock`). Boş güvenlik kopyası yeniden alınır; aynı saniyedeki yedekler sırayla alınır, birbirinin geçici dosyasını silmez.
- **Python'da yerel paket kurulmadan önce `.kadran` silinir:** kurulum betiği aynı commit'in öbür uygulamasının başlatma komutunu okuyabiliyordu.
- **Sunucu dalı her zaman `heads/` ile sorar:** GitLab'da adı `heads/x` olan dal `x` sanılıyordu.

Reddedilenler: eski aracının yeni yürütücüyle konuşması (kurulum aracıyı önce yeniler); önceden var olan `kadran-*` kullanıcısı (ad Kadran'ındır, kurulum onu zaten devralır);
`Procfile` komutunun çıktıda görünmesi (depodaki Dockerfile'ın satırları gibi deponun kendi içeriği);
aynı commit'in öbür Dockerfile'ının derleme arşivinde bulunması (o komutla zaten aynı deponun aynı commit'i koşuyor). Önizleme, uygulamanın başlatma komutunu devralır: dalın kodu onu
görür. Önizleme yalnız deponun kendi dallarından açılır; arayüz ve kılavuz komuta sır yazılmamasını söyler.

**Ölçülen (atılabilir WSL makinesi, systemd ve Docker):** `uninstall -delete-data` 36 sn'de bitti, beş uygulamadan ve Kadran'dan dosya, konteyner, imaj kalmadı; elle konmuş çalışan
`kadran-mine.service` yerinde ve çalışır kaldı.

**Ölçülen (Hetzner, v0.31.0, geçici uygulama):** veritabanı 29 sn'de, Redis 13 sn'de hazır; ikisinin yedeği alındı; `*.pr032…sslip.io` altında dal önizlemesi ayardan 86 sn sonra canlı, HTTPS 200.
Bunun için `erkanrzgc/kadran` yürütücünün `--allow-repo` listesine sahibin onayıyla eklendi. Uyku görülmedi: adres sertifikayla herkese açık olunca botlar en geç 4 dakikada bir istek attı,
5 dakikalık süre dolmadı. **Ölçülmeyen:** canlı sunucuda veritabanı geri yükleme.

**Yayın (31 Aralık 05:17 TR):** v0.32.0, etiket `2f5b04b0`; iki temiz derlemede ve yayından geri indirilen dosyalarda `SHA256SUMS` aynı. Yükseltme önce atılabilir makinede v0.31.0'dan denendi.
GCP 74 sn, 80 istekte 0 hata; Hetzner 65 sn, `www` için 74 istekte 1 hata (Caddy yenilendi). İkisinde 28 ✓, zincirler geçerli, konteynerler yeniden başlamadı.
Uyku canlıda sonradan görüldü: geçici uygulama iki kez, önizlemesi bir kez uyudu ve ziyaretçiyle uyandı; bir uyanmada 503 bekleme yanıtı yaklaşık 5 sn sürdü.

## K-218 — Trafik ve kaynak geçmişi (2026-12-31)

`kadrand` 30 saniyede bir her uygulamanın saniyelik sayacını okur, saate toplar; beş dakikada bir işlemci, bellek, disk ve ağ sayacını yazar (göç 0028, `internal/history`). Saklama 30 gün.

- **Saniye bir kez sayılır:** son sayılan saniye sayılarla aynı işlemde saklanır; yeniden başlatma son dakikayı ikinci kez eklemez.
- **Ölçülmeyen sıfır değildir:** ölçülemeyen alan NULL, `covered` o saatin ölçülen saniyesidir. Ağ sayacı küçülürse (yeniden başlatma) o aralık boşluktur.
- **Ziyaretçi adresi ve sayfa yolu yazılmaz.** `GetHistory` yalnız yöneticiye açıktır.

## K-219 — Yavaş uygulama alarmı (2026-12-31)

p95 > 10 sn ve en az 5 yanıt olan dakika "yavaş"tır; art arda 3 yavaş dakika açar, 5 normal dakika kapatır. Eşik "büyük"tür: p95 dilim içinde tahmin edilir ve 5–10 sn dilimindeki tek yanıt tam 10 verebilir.
**Alarm uygulamayı söyler, sayfayı değil:** sayfa başına süre için Caddy modülü değişmeliydi, o da yükseltmede siteleri kısa süre durdururdu.

## K-220 — Bakım ve hata sayfası (2026-12-31)

Sayfa Kadran'ın kalıbıdır, kullanıcı yalnız başlık (80) ve ileti (400 karakter) yazar (göç 0029). **Ham HTML alınmaz:** Caddy sabit yanıtın gövdesindeki `{file…}` ve `{env…}` yer tutucularını açar,
ham HTML sunucudaki dosyayı okutabilirdi. Sayfayı `kadran-proxy` kurar; süslü ayraç `&#123;` olur. Gerçek Caddy ile `{env.X}`, `{file./etc/passwd}` ve `\{` denendi, hiçbiri açılmadı.

- Bakımda 503 + `Retry-After: 120`. Bakımdaki uygulama uyutulmaz; uyuyan uygulama ziyaretle uyanmaz. Bakım yanıtı trafik sayacına girmez.
- Hata sayfası yalnız uygulamaya ulaşılamayınca çıkar (502/503/504); uygulamanın kendi yanıtına dokunulmaz, bu yüzden ayrı 404 sayfası yok.

## K-221 — Tek adımda kaldırma (2026-12-31)

`DeleteApp` iki alan aldı: `services` (veritabanı, Redis ve yan servisler de gider) ve `skip_backup`. **Kod ilk sorulur**; kod yanlışsa hiçbir şey değişmez. Veri kalacaksa önce son yedek alınır, alınamazsa hiçbir şey kaldırılmaz.
Dosyaları silmek root ister: `kadran leftovers remove <ad>` ardından kullanıcının kendi SSH'ıyla koşar, `kadrand` yeni yetki almadı. Masaüstü bu ikinci komutu hazırlar; ikinci onayı kullanıcı verir.

## K-222 — Bütün sunucular için tek MCP bağlantısı (2026-12-31)

Hedefsiz `kadran mcp` kayıtlı bütün sunucuları açar; `list_servers` adları ve izinleri verir. Değiştiren araçlar `server` ister. Yalnız kayıtlı ad kabul edilir, adres değil.
**İzni hiç kaydedilmemiş sunucu bu kipte kapalıdır**; tek hedefli eski komutta bugünkü "yalnız okuma" kalır. Bağlantı ilk araç çağrısında kurulur, birinin hatası diğerini kapatmaz.

## K-223 — Ayarlar: bildirim seçimi, taşıma, mağaza güncellemeleri (2026-12-31)

- **Seçim yalnız bu bilgisayarın bildirimini etkiler.** Alarm sayfası ve sunucudan giden Telegram/e-posta değişmez; ekran bunu söyler. Kritik alarm sessiz saatte de çıkar; ötekiler bitişi bekler ve hâlâ açıksa gösterilir.
- **Dosyada** sunucu adı, hedefi ve görünüm vardır; oturum, anahtar, kod ve ajan izni yoktur. İçe aktarma önce ne ekleneceğini gösterir, var olan adı ezmez, geçersiz hedefi reddeder.
- **Mağaza listesi** kurulu uygulamanın commit'ini tarifteki commit ile karşılaştırır. Sürüm numarasını bilmez, bu yüzden büyük atlamayı işaretleyemez.

## K-224 — Yardım: çözümler, denetim, hata özeti (2026-12-31)

14 çözüm kartı hata metniyle aranır. **Check** yalnız var olan salt okunur çağrıları kullanır; ölçülemeyen satır "bilinmiyor" yazar. Hata özeti serbest metni süzmek yerine **izinli alanlardan** kurulur; üstüne bir de ad, adres, e-posta
ve anahtar temizliği geçer. Metin kopyalanmadan önce gösterilir. Openship'ten yalnız fikir alındı, kod alınmadı.

## K-225 — Mağaza imajlarının haftalık denemesi (2026-12-31)

`internal/catalog/refresh`, tariflerin imajlarını kimliksiz sorar. Yeni özet bulunca **eski sürümü kurar, veri koyar, aynı diskle yeni sürüme geçer, konteyneri silip bir kez daha kurar**; her açılışta sağlık ve veri denetlenir.
Sınırlar yürütücününkiyle aynıdır (yetkisiz, `no-new-privileges`, süreç ve bellek sınırı). `store.yml` günlük ve haftalık koşar.

- **HEAD ile sorulur:** Docker Hub indirme sayacına yazmaz; manifest yalnız değişen imaj için okunur.
- **Yabancı imaj koşturan iş yalnız okur;** yazma izni olan iş hiçbir imaj koşturmaz. Dal ve istek açar, `main`'e ve `catalog`'a yazmaz, birleştirmez. İstek metnine konteyner günlüğü girmez. Denemenin sonuç dosyasından yalnız geçti/kaldı alınır, yazılacak imaj ilk işin listesindendir; Go önbelleği işler arasında paylaşılmaz.
- **Deneme root olarak yabancı konteynerin yazdığı diske dokunur:** işaret dosyası bağlantı izlemeden yazılır ve okunur.
- **Sınanmayan:** giriş yapılmaz, uygulama kullanılmaz. Büyük sürüm atlaması işaretlenir ki notları insan okusun; sürümünü yazmayan imajda "bilinmiyor" yazar.
- Depo ayarı işlerin istek açmasına izin vermiyor; açılana kadar iş dalı ve bağlantıyı bırakır.

**Ölçülen (yerel, 31 Aralık):** 369 tarif, 359 imaj 25 sn'de soruldu; biri (HedgeDoc) kayıt deposundan silinmiş, kurulumu bugün bozuk; yeni imajı denemeden geçti, tarifi sahibin onayını bekliyor. 69 tarifin yeni imajı 44 sn'de bulundu.
Gerçek Docker'da ntfy 30 sn, HedgeDoc 48 sn, n8n 179 sn, ClickHouse 353 sn'de geçti; Postgres ve Redis isteyen Docmost da geçti. Açılmayan yeni sürüm ve bulunmayan özet reddedildi, geride konteyner, ağ ve denenen imaj kalmadı (Kadran'ın Postgres ve Redis imajları sonraki deneme için kalır).
**Ölçülmeyen:** işlerin GitHub'daki zamanlanmış koşusu.

**Mutasyon (v0.32.1'in tamamı):** `scripts/mutate-history.sh`, 26 mutant, hepsi yakalandı. İlk koşuda üçü sağ kaldı: sayfa metnindeki HTML etiketi, kalkan uygulamanın açık yavaşlık alarmı ve tek sunucuda adsız değişiklik;
kod üçünde de doğruydu, eksik olan testlerdi ve eklendi.

**Yükseltme provası (atılabilir WSL makinesi, 31 Aralık):** Postgres ve Redis'li bir uygulama varken v0.32.0'dan geçiş 28 ✓, uygulama konteynerleri yeniden başlamadı; Caddy'nin kapısı 38 yoklamanın hepsinde yanıt verdi (site yanıtı o sırada ölçülmedi:
deneme adının sertifikası yoktu). Yeni sürümde iç sertifikalı bir adla 11 dakikada 652 istek, hepsi 200; geçmişe 690 ölçülen saniyede 642 istek ve işlemci, bellek, ağ hızı yazıldı. Bakım sayfası gerçek Caddy'den 503 + `Retry-After: 120` döndü;
`{env.HOME}`, `{file./etc/passwd}` ve `<b>` metin olarak kaldı. Kaldırma yanlış kodla hiçbir şeye dokunmadı; doğru kodla önce Postgres ve Redis yedeğini aldı, sonra kaldırdı; `leftovers remove` hepsini sildi.
Mağaza aracı bugünkü 16 imajda aynı özeti, işlemciyi ve komutu okudu; Joomla ile TimescaleDB'nin sürümü etikette değil ortam değişkenindeydi, araç artık oradan da okuyor.

**Yayın (31 Aralık 18:25 TR):** v0.32.1, etiket `ceb20c07`; iki temiz derlemede ve taslaktan geri indirilen 11 dosyada `SHA256SUMS` aynı, `Packages` yeşil. Birleştirme (PR #78) 21/21 yeşil; `main` koşusunda "Mutasyon (kurulum dosyası)"
adımı bir kez taban ölçümünde düştü, yalnız o iş yeniden koşunca geçti. Nedeni bilinmiyor: `mutate-installer.ts` denetimin çıktısını yazmıyor.
**Canlı:** GCP 18:28, Hetzner 18:36 TR; ikisi de çıkış 0, 28 ✓, vekil ve `portfolio` konteyneri yeniden başlamadı, uyarı ve alarm yok. Hetzner yükseltilirken `www.erkanrzgc.dev`'in 87 yoklaması da 200. GCP'de alan adı yok, orada trafik ölçülemez.
Geçmiş iki sunucuda da yazılıyor: GCP'de işlemci %0,8–1,1 ve ağ hızı 10 dakikada göründü; Hetzner'de `portfolio`nun ilk 181 saniyesinde 73 istek. Budanan `pre-0016` kopyası önce `/root/kadran-eski-kopyalar/`a alındı.
Bu bilgisayarda sessiz kurulum çıkış 0; `kadran mcp` iki sunucuyu da listeledi, kayıtsız izinle ikisi de kapalı.
**Ölçülmeyen (canlı):** iki adımlı giriş kodu istediği için `status`, `audit verify`, `leftovers list` ve masaüstündeki geçmiş ekranı.
