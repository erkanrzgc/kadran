# Uygulama başına Postgres, PR 1: veritabanı konteynerini koruma

**Amaç:** Dağıtım, budama, onarım ve silme, uygulamanın ağındaki veritabanı konteynerine dokunamaz.

**Mimari:** Ayrılmış adlar tek pakette (`internal/appdb`). Süzgeç, konteyner durduran ve kaldıran her
yolun listeyi aldığı `execclient.ListReplicas`'ta: bugünkü ve gelecekteki her çağıran güvenli tarafta başlar. Veritabanı
konteynerleri ayrı bir çağrıyla (`ListDatabase`) görülür.

**Tasarım:** [docs/specs/2026-12-23-uygulama-postgres-design.md](../specs/2026-12-23-uygulama-postgres-design.md), bölüm 3 ve 4 (K-171).
Sonraki PR'ların (kurulum, yedek, geri yükleme) planı kendi sırasında yazılır.

## Genel kurallar

- Yürütücüde, proto'da ve veritabanı şemasında değişiklik yok; satır sınırı 2981 aynı kalır.
- Ayrılmış sürüm adları: `db`, `dbjob`. Ayrılmış disk adları: `pgdump` ve `^pgdata-[0-9a-f]{16}$`.
- Yorum ve belge Türkçe, kullanıcıya görünen metin İngilizce. Önce test. Commit konusu `update …`.
- Yazan Claude, inceleyen ayrı (Codex'in limiti 27 Aralık'a kadar dolu: `go-reviewer`).

## İnceleme odağı

1. Zaten `pgdump` adlı diski olan uygulama: başka alanı güncellenebilmeli, disk ayrılabilmeli.
2. `db-data`, `pgdata`, `pgdata-yedek`, `pgdata-<15 hane>`: sıradan adlar, serbest kalmalı.
3. Uygulamanın adı `db` ise: korunan şey sürüm adıdır, uygulama etkilenmemeli.
4. Veritabanı listesi okunamıyorsa `app delete` hiçbir şeyi kaldırmamalı.
5. Durmuş veritabanı konteyneri de korunmalı.

## Görev 1: ayrılmış adlar ve liste süzgeci

Dosyalar: `internal/appdb/names.go` (+ test), `internal/execclient/container.go` (+ `container_test.go`).

Arayüz: `appdb.ReservedRelease(id string) bool`, `appdb.ReservedVolume(name string) bool`,
`appdb.ReleaseID = "db"`, `appdb.JobReleaseID = "dbjob"`, `appdb.DumpVolume = "pgdump"`,
`(*execclient.Client).ListDatabase(ctx, appID) ([]Replica, error)`.

- [ ] Testler: ad tablosu (odak 2); `store.ReleaseID(n)` hiçbir zaman ayrılmış değil; `ListReplicas`
      `db`/`dbjob` döndürmüyor (durmuş olan dahil, odak 5), `ListDatabase` yalnız onları döndürüyor;
      `db` adlı uygulamanın `r1`'i listede (odak 3). Kırmızıyı gör, yaz, yeşili gör, commit.

## Görev 2: `app delete` veritabanı varken reddeder

Dosyalar: `internal/api/server.go` (arayüz), `internal/api/appdelete.go`, `internal/api/appdelete_test.go`.

- [ ] Testler: `db` konteyneri varken `FailedPrecondition`, durdurma ve kaldırma çağrısı 0, kayıt yerinde;
      liste hatasında aynı şekilde hiçbir şey kaldırılmıyor (odak 4). Denetim, canlılık denetiminden
      sonra ve ilk kaldırmadan önce. Kırmızı → yeşil → commit.

## Görev 3: ayrılmış disk adları yeni girdide reddedilir

Dosyalar: `internal/api/volumevalidate.go`, `apps.go`, `appupdate.go`, `appvolumes_test.go`.

- [ ] `validateNewVolumeNames(vols []*kadranv1.AppVolume) error` yalnız **istekteki** diskleri denetler.
      `validateVolumes` içine konmaz: güncelleme birleşik tanımı da ondan geçiriyor (odak 1).
- [ ] Testler: `CreateApp` ve `UpdateApp` ikisi de reddediyor; mevcut `pgdump`'lı uygulama başka alanda
      güncelleniyor ve disk ayrılabiliyor. Kırmızı → yeşil → commit.

## Görev 4: mutantlar, karar kaydı, inceleme

- [ ] `mutate-appdelete.sh`: liste süzgeci kalktı, `dbjob` ayrılmış sayılmıyor, veri dizini deseni sonda
      açık, silme denetimi kalktı, liste hatası yutuldu; `mutate-volumes.sh`: create ve update denetimi
      ayrı ayrı kalktı, yasak var olan diske uygulandı.
- [ ] K-171 açılır. CHANGELOG'a satır girmez: kullanıcının göreceği özellik henüz yok; disk adı yasağı
      özellikle birlikte duyurulur.
- [ ] Bütün testler, `-race` (değişen paketler), lint, linux vet; bağımsız inceleme; PR.
