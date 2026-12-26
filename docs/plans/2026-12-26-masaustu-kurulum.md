# Masaüstü kurulum dosyası

**Amaç:** `Kadran-Setup.exe` yayın dosyaları arasında; kullanıcı indirir, kurar, kullanır.

**Tasarım:** [2026-12-26-masaustu-kurulum-design.md](../specs/2026-12-26-masaustu-kurulum-design.md) (K-173).

## Değişmeyecekler

- Sunucu, protokol, CLI ve CLI'ın kurulum betikleri. Yeni Go ya da npm bağımlılığı yok.
- Depodaki `rsrc_windows_amd64.syso` (sürümsüz) ve `TestSysoIsCurrent`.

## Kararlar

| Konu | Karar | Neden |
|---|---|---|
| Sürüm kaynağı | `dist.ts` sürümlü `.syso`'yu derleme süresince yerine yazar, `finally` ile geri koyar; `-buildvcs=false` | `go build -overlay` `.syso`'yu değiştirmiyor (ölçüldü). Geçici değişiklik ikiliye `vcs.modified=true` yazmasın; commit zaten damgalı |
| Sayısal sürüm | `vX.Y.Z…` → `X.Y.Z.0`, başka her şey `0.0.0.0`; metin alanı tam sürüm | Windows alanı dört sayı ister |
| Güncelleme | Yeni ikili `Kadran.exe.new` olarak açılır, eskisi `.old` olur, ad değişir | Disk dolarsa eski sürüm sağlam kalır; açık uygulamada silme düşer |
| Açık uygulama | Dosyayı yazma için açma denemesi; sessiz kipte çıkış 2 | Wails'in kilit adına bağlanmaz |
| NSIS | Tam 3.13 yoksa `dist.ts` durur | Kurulum dosyası NSIS sürümüne göre değişir |
| Yayın betiği | Masaüstünü Windows'ta derler; başka yerde `KADRAN_DESKTOP=skip` denmedikçe durur | Eksik kurulum dosyalı bir yayın sessizce çıkmasın |

## Gözden kaçabilecekler (her biri denetimde)

1. Uygulama açıkken kurma ya da kaldırma: hiçbir şey değişmez, çıkış 0 değil.
2. Kurulum dizinine kullanıcının koyduğu dosya: kaldırma ona dokunmaz.
3. CLI `Programs\kadran`'da: masaüstü kurulumu ve kaldırması oraya dokunmaz.
4. Kaldırırken `Kadran.exe` elle silinmiş: kaldırma yine biter.
5. Etiketsiz sürüm (`ci-abc`, `0b1c41f`): derleme düşmez, sayılar sıfır.

## Adımlar

- [x] **1. `winres`: sürüm bilgisi.** `Build(ico, manifest []byte, info *VersionInfo)`, `ParseVersion(string) [4]uint16`, komut
  `internal/winres/stamp`. Test: tür 16 kaynağı, alanlar, belirlenimcilik, nil iken bugünkü baytlar.
- [x] **2. `installer/kadran.nsi`, `scripts/dist.ts`, `scripts/check-installer.ts`.** Önce denetim. `dist.ts` sürümü
  `KADRAN_VERSION`'dan alır, yoksa `git describe`. NSIS lisansı bildirim dosyasına girer. Kurulum gerçek ekranda bakılır.
- [x] **3. `package-release.sh` ve CI.** İki temiz klonda aynı SHA256SUMS.
- [x] **4. README, rehber, CHANGELOG, K-173.**
- [x] **5. Mutasyon, bağımsız inceleme, PR.**
