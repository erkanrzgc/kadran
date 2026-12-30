# Dockerfile'sız kurulum (v0.32) uygulama planı

> **Uygulayan için:** `superpowers:executing-plans` ile görev görev; adımlar kutucukla izlenir.

**Amaç:** Dockerfile'ı olmayan depo da yayınlanır.

**Mimari:** `internal/autobuild` türü tanır ve Dockerfile'ı yazar (ağ yok, saf kod). `kadran-git` arşivi indirir, bu paketi çağırır ve arşive
dosyayı ekler. kadrand derlemeden hemen önce `StageBuild` ister ve dönen yolu yürütücüye verir. Yürütücü değişmez (2998/3000).

**Tasarım:** [../specs/2026-12-30-dockerfilesiz-design.md](../specs/2026-12-30-dockerfilesiz-design.md) (30 Ara onaylandı)

## Genel kurallar

- Yeni bağımlılık yok. BuildKit isteyen satır yazılmaz. İmaj sayısal, root olmayan kullanıcıyla başlar.
- Tabanlar `mirror.gcr.io/library`. Go sürümü `go.mod`'dan okunur.
- Depodan gelen metin Dockerfile'a ancak denetlenip ya da JSON dizisi olarak kaçırılıp girer; satır sonu ve NUL reddedilir.
- Test önce. Yorum ve belge Türkçe; CLI ve arayüz İngilizce, arayüzde Türkçe çeviri de var. Commit: `update <birkaç İngilizce kelime>`.

## Gözden kaçabilecekler

1. Depoda sembolik bağ var → yürütücü bu arşivi reddeder; hazırlık baştan "Dockerfile ekleyin" der (Görev 2).
2. Depoda `.kadran/` zaten var → o kayıtlar atlanır; yoksa yinelenen yol derlemeyi düşürür (Görev 2).
3. Düz sitede `.kadran/…/Dockerfile`, `.env` gibi noktalı dosyalar internetten okunur → sunucu ayarı `.well-known` dışındakileri vermez (Görev 1).
4. Aynı commit'i iki uygulama ayrı türle dağıtır → iki dosya ayrı özetle durur, birbirini ezmez (Görev 2).
5. Kullanıcı `PORT` yazmış → onunki kalır (Görev 3).

## Görev 1: `internal/autobuild`

**Üretir:** `type Files map[string][]byte`; `Wanted(path string) bool` (kökteki işaret dosyaları, `cmd/*/main.go`, `public/index.html`);
`type Plan struct{ Kind, Start, Dockerfile string }`; `Detect(files Files, kind, start string) (Plan, error)`; `ErrUnknown`; `Kinds() []string`
(`go`, `python`, `node`, `spa`, `static`); `(Plan) Path() string` = `.kadran/<özetin ilk 16 hanesi>/Dockerfile`.

- [ ] Tanıma tablosu testi: tasarımdaki sıra, Python + `package.json`, elle seçilen tür, tanınmayan depo bakılan dosyaları sayar.
- [ ] Şablon testleri: `USER 1000`, `RUN --mount` ve `# syntax` yok, bağımlılık dosyaları önce kopyalanır, `-start` yalnız JSON dizisinde geçer.
- [ ] Bozuk `package.json`, sınırı aşan dosya, `go.mod`'da sürüm yok → açık hata.

## Görev 2: `kadran-git`

**Dosyalar:** `proto/kadran/v1/git.proto` (`StageBuild`: owner, repo, commit_sha, kind, start → kind, start, dockerfile_path), `cmd/kadran-git/builds.go`,
`handlers.go`, `internal/github` (`PublicTarball`: jetonsuz, yalnız codeload yönlendirmesi).

- [ ] Kapsanan depo jetonla, kapsanmayan ve bağlantısız depo jetonsuz iner. Jeton kapsanmayan depoya gitmez.
- [ ] Hazırlık arşivi sınırlı okur (128 MiB / 512 MiB / 100.000 kayıt), yalnız `Wanted` dosyaları belleğe alır, sembolik bağı adıyla reddeder.
- [ ] Hazırlanmış commit'te `FetchArchive` ARCHIVE kararı verir ve dosyayı ekler; hazırlanmamışta bugünkü davranış bayt bayt aynıdır.
- [ ] En çok 32 kayıt, bellekte. Eklenen arşivi yürütücünün `rewritePrivateArchive`'ı kabul eder (gerçek işlevle test).
- [ ] Şema yüzeyi testleri (`internal/protocheck`) ve `policy_test.go` yeşil.

## Görev 3: Sunucu

**Dosyalar:** `api.proto` (`AppSpec.build` = `optional AppBuild { bool auto; string kind; string start }`, sıradaki numara 30; `UpdateAppRequest.build` 28),
göç `0026_app_build.sql`, `internal/store`, `internal/api/autobuild.go`, `deploy.go`, `internal/gitclient`, `internal/preview` (`child` ve `settings`).

- [ ] `build.auto` ile `dockerfile_path` ya da `image` birlikte reddedilir; yalnız `github.com`.
- [ ] `deployLocked` sürüm kaydından SONRA hazırlatır: tanınmayan depo sürümü "failed" yapar, nedeni `releases.detail`'dedir. Elle, otomatik ve önizleme dağıtımı test edilir.
- [ ] Çıktının ilk satırı: `Detected Node.js · start: npm start`.
- [ ] `createReplica` yalnız `build.auto` iken `PORT` ekler. Env değerleri mühürlü: düz `PORT` değerinin yürütücüden geçtiği önce ölçülür.
- [ ] Sunucu alanı her zaman döndürür: yokluğu eski sunucu demektir. Denetim kaydına tür yazılır, başlatma komutu `set`/`removed` diye geçer.

## Görev 4: İstemciler

- [ ] CLI: `app create -auto-build [-build-type T] [-start "…"]`, `app update` aynıları ve `-no-auto-build`; eski sunucuda kaydedilmiş gibi davranmaz. `app show`, `cli-golden`.
- [ ] Masaüstü: depo seçilince tür görünür ve değiştirilebilir, başlatma komutu düzenlenebilir. Görünüm v0.31'e uyar; görüntü kullanıcıya gösterilir.
- [ ] `kadran mcp` başlatma komutunu `pre_deploy` gibi gizler.

## Görev 5: Deneme ve kapanış

- [ ] WSL `kadran-dene`: Heroku'nun Node, Python, Go örnekleri, bir Vite sitesi, bir düz site; derin adres, noktalı dosya, geri alma, port değişikliği.
- [ ] `scripts/mutate-autobuild.sh` (tek başına koşar), K-209, README, CHANGELOG, `docs/`.
