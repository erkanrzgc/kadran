# Uygulama kataloğu (K-192) — tasarım

Durum: kullanıcı kapsamı 29 Aralık 2026'da onayladı. Hedef sürüm v0.31.

## Amaç

Kullanıcı n8n, Vaultwarden ya da Grafana gibi bir uygulamayı listeden seçer; Kadran onu veritabanı,
kalıcı disk, üretilmiş parolalar ve HTTPS adresiyle kurar. Listede yalnız gerçekten kurulup açıldığı
görülen uygulama durur. Her uygulamanın kendi logosu görünür.

## Sınırlar (değişmiyor)

- Yürütücüde imaj adı alanı yok; imaj yalnız sabitlenmiş bir commit'ten derlenir.
- Konteyner yeteneksiz (`CapDrop ALL`), `no-new-privileges`, 512 süreç sınırıyla çalışır; sunucu portu açılmaz.
- `docker.sock`, ek yetenek ya da sunucu dizini isteyen uygulama listeye girmez.

## Yaklaşımlar

| Yol | Artı | Eksi |
|---|---|---|
| A. Yürütücüye imaj adı alanı | Dosya gerekmez | Beyaz listeyi anlamsız kılar; ayrıcalıklı yüzey büyür |
| B. Tek Dockerfile + `IMAGE` derleme argümanı | Tarif yalnız veri | İmaj etiketi commit'ten gelir: sürüm yükseltmesi aynı etiketi ezer, geri alma yeni imajı açar |
| **C. Uygulama başına küçük Dockerfile (seçildi)** | Commit imajı tam belirler; geri alma doğru; yürütücüye satır eklenmez | Dockerfile'lar bir dalda durur |

## Parçalar

**Tarif** — `internal/catalog/apps/<id>.json`, ikililere gömülü. Ad, açıklama (en/tr), kategori, site, imaj
etiketi ve özeti, mimariler, port, sağlık yolu, sayısal kullanıcı, bellek, diskler, ortam değişkenleri,
üretilecek parolalar, gereken servisler, tarifin derleneceği commit.

**Üretilen ağaç** — `catalog` dalı (geçmişi `main`'den ayrı). `<id>/Dockerfile` ve gerekiyorsa
`<id>/start.sh`. İkisi de tariften üretilir, elle düzenlenmez. Her tarif, klasörünü son değiştiren commit'e
sabitlenir: başka bir uygulamanın değişmesi güncelleme gibi görünmez. Dal ayrı olduğu için commit,
veritabanı imajının derlendiği `main` commit'iyle çakışmaz (ikisi de `kadran/<app_id>:<commit>` adını alır).

**start.sh** — yalnız veritabanı adresini kendi adıyla isteyen uygulamalarda. `DATABASE_URL`'yi parçalar,
uygulamanın beklediği değişkenlere yazar ve asıl girişi çalıştırır. Bunu kadrand yapamaz: ortam değerleri
mühürlü, yalnız yürütücü açar. İmajın içinde olduğu için parola değişse de doğru kalır ve eski sunucularda çalışır.

**Kurulum** — `kadran app install <id>` var olan çağrıları sırayla yapar: sığma denetimi → `CreateApp` →
gerekiyorsa `db create` / `redis create` → `Deploy(commit)`. Yarıda kalırsa aynı komut kaldığı yerden sürer.
Üretilen yönetici parolası bir kez yazılır; sonradan okunamaz (değerler mühürlü).

**Kimlik** — uygulamanın hangi tariften geldiği kaynağından okunur: depo `erkanrzgc/kadran`, dal `catalog`,
Dockerfile `<id>/Dockerfile`. Yeni alan yok.

**Güncelleme** — tarifteki commit etkin sürümünkinden farklıysa güncelleme vardır. Diski olan uygulamada
eski ve yeni sürüm bugün kısa süre aynı diske birlikte yazıyor; SQLite kullanan ya da dosya kilidi alan
uygulamada bu bozulma ya da açılmama demek. Bu yüzden katalog uygulaması **önce durdur, sonra başlat** ile
güncellenir; kapıdan geçemezse eskisi yeniden başlatılır. Bedeli kısa bir kesinti.

**Uygulama yedeği** — güncellemeden önce disk kopyalanır. Kopyayı uygulamanın kendi kullanıcısıyla çalışan
tek seferlik bir iş konteyneri alır (veritabanı işleriyle aynı yol); yürütücüye satır eklenmez.

**Yan servisler** — MySQL, MongoDB ya da ikinci bir parça isteyen uygulamalar için uygulamanın kendi ağında
sabit adla duran ek konteyner. Ayrı parça; yürütücüde takma ad kuralını genelleştirir.

## Sıra

1. Tarif biçimi, üretici, deneme düzeneği; ilk grup.
2. `internal/catalog` + `kadran app install` + `kadran app catalog`.
3. Masaüstü sayfası: arama, kategori, gerçek logo, sığma bilgisi, kurulum penceresi.
4. Önce durdur güncellemesi, disk yedeği.
5. Yan servisler; MySQL/MongoDB isteyenler ve çok parçalılar.
6. Kalan tarifler gruplar hâlinde.

## Kabul ölçütü (tarif başına)

Deneme makinesinde yürütücünün kısıtlarıyla: imaj derlenir, sağlık yolu art arda üç kez cevap verir, ana sayfa
açılır, konteyner silinip aynı diskle yeniden kurulunca yine açılır. Geçmeyen listeye girmez.

## Kullanıcıya kalan

- Dışarıya port isteyenler (oyun sunucuları, TeamSpeak): yayınlama bugün bilerek yok.
- Yan servisler ayrıcalıklı satır sınırını aşarsa sınırın büyütülmesi.
