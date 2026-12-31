# GitLab'dan dağıtım (v0.32, K-215, onaylandı: 31 Aralık 2026)

## Kullanıcı ne görecek

1. **Integrations → GitLab → Connect.** Kart komutu konsola yazar; komut anahtar sayfasının adresini ve seçilecekleri söyler: Kadran'ın okuyacağı projeler ve üç okuma izni
   (Project, Branch, Repository: Read).
2. Kullanıcı anahtarı konsoldaki gizli soruya yapıştırır (`kadran gitlab connect root@sunucu`). Kadran anahtarı dener. Hesap adını
   göstermez: bu üç izinle GitLab onu okutmuyor (31 Aralık ölçümü).
3. Bundan sonra `gitlab.com/ben/uygulama` deposu GitHub deposu gibi kurulur: dal seçimi, dağıtım, geri alma, otomatik dağıtım, dal önizlemeleri, Dockerfile'sız kurulum.
4. `kadran gitlab status` bağlantıyı, `disconnect` anahtarın sunucudan silinmesini sağlar. Süresi biten anahtar durum sayfasında "yeniden bağlan" der.

Herkese açık GitLab depoları hiç bağlanmadan kurulur. Bugün onlar da reddediliyor.

## Bağlanma yolu: üç seçenek

| | Kullanıcı ne yapar | Kadran neyi okuyabilir | Sonuç |
|---|---|---|---|
| **A. İnce ayarlı anahtar (öneri)** | GitLab'da bir kez anahtar üretir, yapıştırır | Yalnız seçtiği projeler, yalnız okuma | Ücretsiz planda var; GitLab 19.2'den beri kararlı; en çok 365 gün geçerli |
| B. Kodla giriş (GitHub'daki gibi) | Kodu GitLab'da onaylar | `read_api`: hesabın **bütün** projeleri, issue'ları, grupları | Yapıştırma yok, ama yetki çok geniş. Projeyle sınırlısı GitLab'da henüz kapalı bir deneme |
| C. Proje dağıtım anahtarı (deploy token) | Her proje için ayrı anahtar | Tek proje | GitLab API'sinde çalışmıyor; sunucuya ayrıca bir git istemcisi gerekir |

Öneri A: GitHub'da verdiğimiz sözün aynısı ("yalnız seçtiğin depolar, yalnız okuma"). Bedeli yılda en az bir kez yenilemek ve bir anahtar yapıştırmak.

## Nasıl çalışır

- **Anahtar `kadran-git`'te durur**, GitHub jetonunun yanında ama ayrı dosyada (0600). Kullanıcının root SSH'ıyla yazılır (Telegram ayarı gibi); kadrand ve root yürütücü görmez.
  Kullanıcının bilgisayarında kaydedilmez, komut satırına, günlüğe, denetime yazılmaz.
- **Özel depo** arşiv olarak `kadran-git` üzerinden iner, yürütücünün bugünkü denetimlerinden geçer. **Herkese açık depo** bugünkü GitHub yolundan (Docker'ın git'i) gelir.
  Ayrım GitLab'ın bildirdiği görünürlükle yapılır; okunamayan depo açık hata verir, sessizce başka yola düşmez.
- **Adres sabittir:** yalnız `gitlab.com`. İstekten adres alınmaz.
- **`--allow-repo` girdileri GitHub sayılır.** GitLab deposu `gitlab.com/ad/depo` diye yazılmalı. Yoksa GitLab'da aynı adı alan bir yabancının deposu listeden geçerdi.
- **Root yürütücü:** bugün 2998 / 3000 satır. İstek alanına `host` eklenir, "yalnız github.com" koşulu kalkar; `--allow-repo` ayrımı birkaç satır ister. Sınır aşılmayacak,
  sığmazsa kod sadeleştirilecek. Yeni yetki yok.

## Kapsam dışı (ilk sürüm)

- Kendi sunucundaki GitLab (self-hosted). Adres sabit olmaktan çıkar; `kadran-git`'in özel ağlara kapalı oluşu da ayrıca karar ister.
- Alt gruptaki projeler (`grup/altgrup/proje`). Depo adı bugün her yerde iki parça; açık bir hata verilecek.
- GitLab'a durum yazma, webhook. Otomatik dağıtım GitHub'daki gibi dalı yoklar.

## Ölçülen (30 Aralık, gitlab.com, herkese açık proje, anahtarsız)

- Arşiv `GET /projects/:id/repository/archive.tar.gz?sha=` 200 döndü, yönlendirme yok; içinde yalnız dosya ve dizin var, commit numarası GitHub arşivindeki gibi başlıkta yazıyor.
- Dal ucu ve dal listesi tek istekle okunuyor; olmayan ya da gizli proje 404.
- Belgeden: arşiv indirme gitlab.com'da dakikada 5 ile sınırlı. Aynı commit'i tutmak gerekebilir; planda ölçülecek.

**Ölçülmedi:** ince ayarlı anahtarın kendisi. Bir GitLab hesabı ve deneme projesi ister; kodlamanın ilk adımı bu ölçüm. Anahtar üç izinle yetmezse gereken izin buraya yazılır.

Kaynaklar: [ince ayarlı anahtarlar](https://docs.gitlab.com/auth/tokens/fine_grained_access_tokens/), [REST izinleri](https://docs.gitlab.com/auth/tokens/fine_grained_access_tokens_rest/),
[OAuth kapsamları](https://docs.gitlab.com/integration/oauth_provider/), [dağıtım anahtarları](https://docs.gitlab.com/user/project/deploy_tokens/), [arşiv](https://docs.gitlab.com/api/repositories/).
