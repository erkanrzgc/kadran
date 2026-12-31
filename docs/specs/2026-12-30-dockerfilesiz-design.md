# Dockerfile'sız kurulum (v0.32, onaylandı 30 Aralık; sonuç K-209)

**İstek:** Dockerfile'ı olmayan depoyu da yayınlamak. Kullanıcı depoyu ve alan adını yazar; Kadran projenin türünü tanır, Dockerfile'ı kendisi
hazırlar. Depoya hiçbir şey yazılmaz.

## Kısıtlar

- Ayrıcalıklı kod 2998/3000 satır: yürütücü değişmez.
- Yürütücü Docker'ın klasik derleyicisini kullanır (K-042). BuildKit isteyen hiçbir şey çalışmaz: önbellekli `RUN --mount`, `# syntax`, Railpack.
- Konteyner bütün yetkileri düşürülmüş, `no-new-privileges` ile çalışır. İmaj root olmayan sayısal kullanıcıyla başlamalıdır.
- Özel deponun kaynağını yalnız `kadran-git` görür.
- `--allow-repo` listesi gerçek depo adını görmeye devam etmelidir.

## Seçenekler

| | Artı | Eksi |
|---|---|---|
| A. Railpack ya da Nixpacks | Çok dil tanır | Railpack BuildKit ister, yürütücüde yer yok; Nixpacks bakım kipinde |
| B. Buildpacks (`pack`) | Olgun | docker.sock ister: güvenlik modelini bozar |
| C. İstemci Dockerfile'ı hazırlayıp gönderir | Sunucu az değişir | Otomatik dağıtım ve önizlemede istemci yok; özel depoyu okuyamaz |
| **D. `kadran-git` tanır ve şablondan yazar (öneri)** | Yürütücü değişmez; özel depo, otomatik dağıtım ve önizleme aynı yoldan geçer | Dört türü kendimiz sürdürürüz |

Tanıma sırası Railpack'in belgelerinden örnek alınır, kodu alınmaz.

## Kullanıcı ne görür

- **Masaüstü:** depo seçilince form "Dockerfile yok, Node.js olarak kurulacak" der; altında başlatma komutu görünür ve değiştirilebilir.
  Dockerfile varsa bugünkü gibi devam eder.
- **CLI:** `kadran app create -auto-build …`, isteğe bağlı `-start "npm run serve"`. Dağıtım çıktısının ilk satırı neyin tanındığını yazar.
- **Tanınmazsa** derleme başlamaz; hangi dosyalara bakıldığı ve Dockerfile eklenebileceği söylenir.

## Neleri tanır

Sıra yukarıdan aşağı; ilk eşleşen kazanır. Yalnız depo kökü.

| Tür | İşaret | Nasıl |
|---|---|---|
| Dockerfile | `Dockerfile` | Her zaman o kullanılır |
| Go | `go.mod` | Sürüm `go.mod`'dan; kökteki ya da `cmd/` altındaki tek `main` |
| Python | `requirements.txt`, `pyproject.toml` | Başlatma: `-start`, `Procfile` içindeki `web:`, Django, FastAPI, Flask, `main.py`/`app.py` |
| Node.js | `package.json` | npm, pnpm, yarn kilit dosyasından; `build` varsa koşar, `start` ile açılır |
| Tek sayfa site | `package.json`, `start` yok, Vite/CRA/Astro var | Derlenir, çıktı klasörü sunulur; bilinmeyen adres `index.html`'e gider |
| Düz site | `index.html` ya da `public/index.html` | Olduğu gibi sunulur |

`package.json` ve `requirements.txt` birlikteyse Python kazanır, `package.json` çoğunlukla arayüz araçları içindir. Yanlışsa kullanıcı türü formdan seçer.

## Nasıl çalışır

1. Uygulama tanımına `build` alanı eklenir: boş (bugünkü hâl) ya da otomatik; yanında tür ve başlatma komutu. Eski sunucu alanı döndürmezse
   istemci "sunucuyu yükseltin" der.
2. Derlemeden hemen önce kadrand, `kadran-git`'ten hazırlamasını ister (`StageBuild`: depo, commit, tür, başlatma komutu). Çağrı tek yerdedir,
   `deployLocked`: elle, otomatik ve önizleme dağıtımlarının hepsi oradan geçer. Yan servisler ve Kadran'ın kendi imajları kendi Dockerfile'larını kullanır.
3. `kadran-git` arşivi indirir, yalnız gereken küçük dosyaları okur, Dockerfile'ı şablondan yazar. Dönen: tanınan tür ve
   `.kadran/<özet>/Dockerfile` yolu. Depodan gelen hiçbir şey çalıştırılmaz.
4. kadrand her zamanki derleme isteğini gerçek depo, commit ve bu yolla gönderir. Yürütücü arşivi `kadran-git`'ten ister, `kadran-git`
   arşive o dosyayı ekleyip verir.
5. `PORT` imaja yazılır (kullanıcı ortam değişkeni olarak verdiyse onunki geçerli). Konteynere vermek mümkün değil, değerler kasa anahtarıyla mühürlü;
   uygulamanın portu sonradan değişmediği için geri dönüş bozulmaz.

Taban imajlar Docker Hub kotasına takılmamak için `mirror.gcr.io/library` üzerinden, sabit sürüm listesinden seçilir.

## Bilinen bedeller

- Herkese açık depo da bu kipte `kadran-git`'ten geçer. O kapalıysa Dockerfile'lı açık depolar kurulur, bunlar kurulmaz.
- Kaynak arşivi sınırları geçerli: sıkıştırılmış 128 MiB, açılmış 512 MiB, 100.000 dosya.
- Önbellek yok: her dağıtım bağımlılıkları baştan kurar. Yalnız bağımlılık dosyaları önce kopyalanır, değişmedilerse Docker katmanı yeniden kullanır.
- Derleme sırasında gereken değişkenler (`VITE_…`) `-build-arg` ile verilir ve imajda görünür; sır yazılmaz.
- Aynı commit başka ayarla yeniden dağıtılırsa imajın adı aynı kalır, eskisinin yerine geçer. Bugün `-build-arg` için de böyledir.

## Kapsam dışı

PHP, Ruby, Java, Rust; tek depoda çok proje; sistem paketi seçme; Bun ve Deno. Hepsi Dockerfile ile bugün de kurulur.

## Ölçülen

Deneme makinesinde (Docker 29.1.3) klasik derleyici, `--cap-drop ALL`, `no-new-privileges`, kullanıcı 1000, 512 MB. Süreler dört derleme birlikte
koşarken ve taban imajlar da inerken, kabadır:

| Depo | Sonuç | Derleme + açılış | İmaj |
|---|---|---|---|
| `heroku/node-js-getting-started` | 200 | 78 sn | 101 MB |
| `heroku/python-getting-started` (Django, `Procfile`) | Açıldı; ana sayfa 400 (uygulamanın `ALLOWED_HOSTS` ayarı) | 42 sn | 55 MB |
| `heroku/go-getting-started` | 200 | 93 sn | 56 MB |
| Vite sitesi, derin adres | 200 | 16 sn (Node imajı inmişti) | 42 MB |
| Düz site | 200 | 6 sn | 24 MB |

- Go deposu `go >= 1.27` istiyordu, sabit 1.26 ile düştü: sürüm `go.mod`'dan okunmalı.
- `codeload.github.com` herkese açık arşivi jetonsuz verdi.

**Ölçülmeyen:** bu yolun kendisi (tanıma, arşive dosya ekleme), 1 GB'lık sunucuda Node derlemesinin belleğe sığması, arm64, GitHub'ın jetonsuz indirme sınırı.
