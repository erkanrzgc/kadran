# Var olan uygulamaya hazır servis ekleme (K-196)

## Neden

Rakiplerin kataloğundaki veritabanı ve mesaj kuyruklarının çoğu Kadran'da tek başına işe yaramaz: her uygulamanın kendi ağı var, başka bir
uygulama ona ulaşamaz. İhtiyaç duyulan şey "uygulamama MySQL ekle"dir. Yan servisler (K-194) bunu taşıyacak altyapıyı kurdu; eksik olan,
parçanın uygulamanın deposunda Dockerfile istemesi ve kurulu uygulamaya sonradan eklenememesi.

Hedef: `kadran service add blog mysql` tek komutla MariaDB'yi kurar, adresini uygulamanın ortam değişkenine yazar ve uygulamayı yeniler.
Hedef değil: servisi dışarıya açmak, iki uygulamanın aynı servisi paylaşması, sürüm seçtirmek, küme kurmak.

## Yaklaşımlar

1. **Parçaya kendi kaynağını vermek (seçilen).** Parça isteğe bağlı bir depo ve commit taşır; imajı katalog dalından derlenir. Gözetim,
   kaynak sınırı, mühürlü ortam ve silme K-194'ten hazır gelir.
2. Postgres ve Redis gibi her servise özel kod: her biri yeni RPC, imaj ve yürütücü satırı ister; yürütücüde 3 satır pay var. Elendi.
3. Servisi ayrı uygulama yapıp ağları birleştirmek: uygulamalar arası ayrımı bozar. Elendi.

## Kullanıcının gördüğü

```
kadran service list [kelime]                    hazır servisler, sunucuya bağlanmaz
kadran service add [-memory 512Mi] [-no-deploy] <app> <servis> [hedef]
kadran service remove [-no-deploy] <app> <servis> [hedef]
```

`add`: sığma denetimi (bellek, disk, işlemci) → parola üretimi → `UpdateApp` → dağıtım. Bağlantı değişkenleri uygulamada zaten varsa DURUR ve
adlarını söyler; ezmez. Uygulama canlı değilse yalnız kaydeder. Parola ekrana yazılmaz: uygulama onu değişkenden okur.
`remove`: parça ve eklediği değişkenler gider, **verisi diskte kalır** ve yolu söylenir. Sınıfı `ClassDanger`.

Masaüstü: Databases sayfasında servisler gerçek logolarıyla kart olur; "Add to an app" uygulamayı seçtirir ve komutu konsola yazar.

## Şema

- `AppPart.source` (7, isteğe bağlı): `AppPartSource {git_owner, git_repo, commit_sha}`. Host uygulamanınkiyle aynı kurala bağlıdır (yalnız
  github.com). Boşsa parça bugünkü gibi uygulamanın deposundan ve commit'inden derlenir.
- `UpdateAppRequest.add_part` (16, `AppPart`), `remove_part` (17, `string`), `unset_env` (18, `repeated string`). Listenin tamamını değiştiren
  bir alan YOK: istemci mühürlü ortam değerlerini geri gönderemez, eski parçaların parolası silinirdi.
- `App.parts[].source` cevapta döner; ortam değerleri dönmez.

## Sunucu

- Doğrulama tek yerde: ad, 8 sınırı, `db`/`redis` ayrımı, tam 40 haneli commit, hacim ve port kuralları. `add_part` var olan adı REDDEDER.
- `--allow-repo` listesi parçanın deposu için de sorulur (derleme isteği zaten yürütücüde denetleniyor; ret nedeni kullanıcıya ulaşmalı).
- İmaj etiketi parçanın kendi commit'ini taşır. "Değişmedi" kararı etiketle verildiği için uygulamanın her dağıtımında servis YENİDEN BAŞLAMAZ;
  bu, tasarımın en önemli kuralı ve testi şart.
- `add_part` + `env` + `unset_env` tek işlemde yazılır; biri geçersizse hiçbiri yazılmaz.
- `remove_part`: konteyner bir sonraki başarılı dağıtımda durur ve silinir; dağıtım başarısızsa eskisi çalışmaya devam eder. Hacme dokunulmaz.
- Silinmiş bir servisi yeniden eklemek eski diski bulur: parola uymaz. `add`, diskte o adla veri varsa DURUR ve ne yapılacağını söyler
  (`service add -reuse-data` parolayı kullanıcıdan ister; ekranda görünmez).

## Katalog

`internal/catalog/services/<id>.json`: `name, title, about{en,tr}, image, pin, port, user, memory, download, volumes, env, secrets, connect,
entrypoint, cmd, dockerfile`. `connect`, uygulamaya yazılacak değişkenlerdir (`"MYSQL_URL": "mysql://app:{{MYSQL_PASSWORD}}@mysql:3306/app"`).
Dockerfile'ı aynı üretici `services/<id>/Dockerfile` olarak `catalog` dalına yazar; pin kuralı uygulamalarla aynı. `gen check` ikisini de denetler.
Tarif ancak deneme makinesinde kurulup yeniden başlatıldığında verisini koruyorsa listeye girer.

## Testler

Sunucu: her doğrulama kuralı, kısmi yazma olmaması, izinli depo listesi, değişmeyen servisin yeniden başlamaması, kaldırma sırası, geri alma.
CLI: çakışan değişken, sığmayan sunucu, eski sunucu (alanları tanımıyorsa durur), yarım kalan ekleme aynı komutla sürer, parola hiçbir çıktıda yok.
Gerçek Kadran'da bir uygulamaya MySQL ekle, sil, veriyle yeniden ekle.
