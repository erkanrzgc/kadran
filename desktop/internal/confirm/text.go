// Package confirm, durum değiştiren işlemlerden önce gösterilen yerel onay
// kutusunun içeriği. Metin DOĞRULANMIŞ değerlerden kurulur: arayüzün ne
// yazdığı değil, sunucuya gidecek olan gösterilir. Ortam değişkeni ve
// derleme argümanı DEĞERLERİ hiçbir koşulda kutuya girmez; yalnız adları.
package confirm

import "regexp"

// Language, kutunun dili (görünüm ayarındaki dil).
type Language string

const (
	English Language = "en"
	Turkish Language = "tr"
)

var en = map[string]string{
	"title":                         "Kadran",
	"cancel":                        "Cancel",
	"action.create":                 "Create application",
	"action.update":                 "Apply changes",
	"action.deploy":                 "Deploy",
	"action.delete":                 "Delete permanently",
	"action.rollback":               "Roll back",
	"action.backup":                 "Create backup",
	"action.github-disconnect":      "Disconnect",
	"title.github-disconnect":       "Disconnect GitHub",
	"message.github-disconnect":     "Disconnect GitHub from {target}? Private builds stop until you connect again.",
	"line.github_disconnect_effect": "The token is deleted on the server. The grant on GitHub stays until you revoke it there.",
	"message.create":                "Create application {app}?",
	"message.update":                "Change application {app}?",
	"message.deploy":                "Deploy {app}?",
	"message.delete":                "Delete application {app}?",
	"message.rollback":              "Roll back {app}?",
	"message.backup":                "Create a backup now?",
	"line.server":                   "Server: {target}",
	"line.ref":                      "Ref: {ref}",
	"line.ref_default":              "Ref: server default",
	"line.source":                   "Source: {host}/{owner}/{repo}",
	"line.branch":                   "Branch: {branch}",
	"line.domain":                   "Domain: {domain}",
	"line.no_domain":                "Domain: none",
	"line.port":                     "Container port: {port}",
	"line.replicas":                 "Replicas: {count}",
	"line.health":                   "Health path: {path}",
	"line.health_none":              "Health path: none",
	"line.dockerfile":               "Dockerfile: {path}",
	"line.limits":                   "Limits: memory {memory}, CPU {cpu} millicores, I/O weight {io}",
	"line.build_args":               "Build arguments set (values are not shown): {keys}",
	"line.volume":                   "Volume: {name} at {path} ({mode})",
	"mode.ro":                       "read-only",
	"mode.rw":                       "read-write",
	"line.env_set":                  "Environment variables set (values are not shown): {keys}",
	"line.env_remove":               "Environment variables removed: {keys}",
	"line.volume_detach":            "Volumes detached (their data stays on disk): {names}",
	"line.more":                     "and {count} more",
	"line.deploy_effect":            "Builds this ref and moves traffic once it is healthy.",
	"line.rollback_effect":          "Moves traffic back to the previous release.",
	"line.delete_effect":            "This cannot be undone. The definition, release history and containers are removed; named volume data stays on disk.",
	"line.backup_effect":            "The oldest backups may be deleted to stay within the retention limit.",
	// Konsol kutusu (BuildConsole) ve komut yoluna göre etki metinleri.
	"console.message.command":  "Run this command on {server}?",
	"console.message.setting":  "Change this console setting?",
	"console.action.command":   "Run",
	"console.action.setting":   "Continue",
	"console.line.admin":       "Admin target: {admin}",
	"console.line.command":     "Command: {line}",
	"console.line.effect":      "Effect: {effect}",
	"console.too_long":         "This line is too long to confirm here; run it in the CLI.",
	"effect.app create":        "Saves a new app definition on the server. Nothing is built until you deploy it.",
	"effect.app auto-deploy":   "Turns automatic deploys on or off. When on, anyone who can push to this branch can run code on the server.",
	"effect.app update":        "Changes the app definition on the server. Some changes take effect on the next deploy.",
	"effect.deploy":            "Builds the given commit, or the commit the branch resolves to after connecting, and moves traffic once it is healthy.",
	"effect.backup create":     "Takes a database backup now. The oldest backups may be deleted to stay within the retention limit.",
	"effect.db create":         "Builds a Postgres image on the server, starts it for this app and adds DATABASE_URL. The app gets it on its next deploy.",
	"effect.db delete":         "Removes the app's database container and the passwords to it. A final backup is taken first; if it fails nothing is removed. The data files stay on disk.",
	"effect.db restore":        "Replaces the app's data with the chosen backup. The current data is backed up first; if that fails nothing changes. Connections drop for a moment.",
	"effect.db upgrade":        "Moves the app's database to the Postgres image of this server's version. If that is a different one, a backup is taken first and the database restarts.",
	"effect.db backup":         "Backs up the app's database now. The app keeps running; the oldest backup beyond seven is removed.",
	"effect.redis create":      "Builds a Redis image on the server, starts it for this app and adds REDIS_URL. The app gets it on its next deploy.",
	"effect.redis backup":      "Backs up the app's Redis server now. The app keeps running; the oldest backup beyond seven is removed.",
	"effect.redis restore":     "Replaces the app's Redis data with the chosen backup. The current data is backed up first; if that fails nothing changes. Redis restarts and connections drop.",
	"effect.redis upgrade":     "Moves the app's Redis server to the image of this server's version. If that is a different one, a backup is taken first and Redis restarts.",
	"effect.redis delete":      "Removes the app's Redis container and the passwords to it. A final backup is taken first; if it fails nothing is removed. The data files stay on disk.",
	"effect.prune -dry-run":    "Lists the containers of old releases that would be removed. Removes nothing.",
	"effect.github connect":    "Signs in to GitHub with a device code and saves the token on the server for private builds.",
	"effect.app delete":        "This cannot be undone. The definition, release history and containers are removed; named volume data stays on disk.",
	"effect.app delete -live":  "The site goes offline at once and this cannot be undone. The app, its history and containers are removed; named volume data stays on disk.",
	"effect.rollback":          "Moves traffic back to the previous release.",
	"effect.prune":             "Removes the containers of old releases. This cannot be undone.",
	"effect.github disconnect": "The token is deleted on the server. Private builds stop until you connect again.",
	"effect.session policy":    "Changes how often this server asks for a sign-in code. ssh turns two-step sign-in off; other computers have to sign in again.",
	"effect.totp enable":       "Turns on two-step sign-in. The new secret and recovery codes are shown once, in a separate card.",
	"effect.totp disable":      "Turns off two-step sign-in on this server.",
	"effect.key list":          "Reads the server's authorized keys as the admin user, over your own SSH key. Changes nothing.",
	"effect.key add":           "Adds a deploy-only key to the server's authorized keys as the admin user.",
	"effect.notify telegram":   "Saves a Telegram bot token on the server and turns alerts on. A test message is sent first.",
	"effect.notify gmail":      "Saves a Gmail address and app password on the server and turns alerts on. A test e-mail is sent first.",
	"effect.notify test":       "Sends a test message through the connected channel.",
	"effect.notify off":        "Deletes this channel's keys from the server. Its alerts stop.",
	"effect.key remove":        "Removes a key from the server's authorized keys as the admin user.",
	"effect.totp reset":        "Turns off two-step sign-in as the admin user, without a code. For a lost authenticator.",
	"effect.console admin":     "Admin commands (key, notify, totp reset) can then run from the console as the admin user over your SSH key, each after typing the server name and confirming here.",
}

var tr = map[string]string{
	"title":                         "Kadran",
	"cancel":                        "Vazgeç",
	"action.create":                 "Uygulamayı oluştur",
	"action.update":                 "Değişiklikleri uygula",
	"action.deploy":                 "Dağıt",
	"action.delete":                 "Kalıcı olarak sil",
	"action.rollback":               "Geri al",
	"action.backup":                 "Yedek oluştur",
	"action.github-disconnect":      "Bağlantıyı kes",
	"title.github-disconnect":       "GitHub bağlantısını kes",
	"message.github-disconnect":     "{target} sunucusunda GitHub bağlantısı kesilsin mi? Yeniden bağlanana kadar özel depo derlemeleri durur.",
	"line.github_disconnect_effect": "Jeton sunucuda silinir. GitHub üzerindeki izin, orada kaldırana dek durur.",
	"message.create":                "{app} uygulaması oluşturulsun mu?",
	"message.update":                "{app} uygulaması değiştirilsin mi?",
	"message.deploy":                "{app} dağıtılsın mı?",
	"message.delete":                "{app} uygulaması silinsin mi?",
	"message.rollback":              "{app} geri alınsın mı?",
	"message.backup":                "Şimdi yedek oluşturulsun mu?",
	"line.server":                   "Sunucu: {target}",
	"line.ref":                      "Sürüm referansı: {ref}",
	"line.ref_default":              "Sürüm referansı: sunucu varsayılanı",
	"line.source":                   "Kaynak: {host}/{owner}/{repo}",
	"line.branch":                   "Dal: {branch}",
	"line.domain":                   "Alan adı: {domain}",
	"line.no_domain":                "Alan adı: yok",
	"line.port":                     "Konteyner portu: {port}",
	"line.replicas":                 "Kopya sayısı: {count}",
	"line.health":                   "Sağlık yolu: {path}",
	"line.health_none":              "Sağlık yolu: yok",
	"line.dockerfile":               "Dockerfile: {path}",
	"line.limits":                   "Sınırlar: bellek {memory}, CPU {cpu} milicore, G/Ç ağırlığı {io}",
	"line.build_args":               "Ayarlanan derleme argümanları (değerler gösterilmez): {keys}",
	"line.volume":                   "Hacim: {name}, {path} yolunda ({mode})",
	"mode.ro":                       "salt okunur",
	"mode.rw":                       "okuma-yazma",
	"line.env_set":                  "Ayarlanan ortam değişkenleri (değerler gösterilmez): {keys}",
	"line.env_remove":               "Kaldırılan ortam değişkenleri: {keys}",
	"line.volume_detach":            "Ayrılan hacimler (verileri diskte kalır): {names}",
	"line.more":                     "ve {count} tane daha",
	"line.deploy_effect":            "Bu referansı derler ve sağlıklı olunca trafiği taşır.",
	"line.rollback_effect":          "Trafiği önceki sürüme geri taşır.",
	"line.delete_effect":            "Bu işlem geri alınamaz. Tanım, sürüm geçmişi ve konteynerler kaldırılır; adlandırılmış hacim verisi diskte kalır.",
	"line.backup_effect":            "Saklama sınırı içinde kalmak için en eski yedekler silinebilir.",
	"console.message.command":       "Bu komut {server} sunucusunda çalıştırılsın mı?",
	"console.message.setting":       "Bu konsol ayarı değiştirilsin mi?",
	"console.action.command":        "Çalıştır",
	"console.action.setting":        "Devam et",
	"console.line.admin":            "Yönetici hedefi: {admin}",
	"console.line.command":          "Komut: {line}",
	"console.line.effect":           "Etki: {effect}",
	"console.too_long":              "Bu satır burada onaylanamayacak kadar uzun; CLI'da çalıştırın.",
	"effect.app create":             "Sunucuya yeni bir uygulama tanımı kaydeder. Dağıtana kadar hiçbir şey derlenmez.",
	"effect.app auto-deploy":        "Otomatik dağıtımı açar veya kapatır. Açıkken dala kod gönderebilen herkes sunucuda kod çalıştırabilir.",
	"effect.app update":             "Sunucudaki uygulama tanımını değiştirir. Bazı değişiklikler sonraki dağıtımda geçerli olur.",
	"effect.deploy":                 "Verilen commit'i ya da dalın bağlandıktan sonra çözüleceği commit'i derler ve sağlıklı olunca trafiği taşır.",
	"effect.backup create":          "Şimdi bir veritabanı yedeği alır. Saklama sınırı içinde kalmak için en eski yedekler silinebilir.",
	"effect.db create":              "Sunucuda bir Postgres imajı derler, bu uygulama için başlatır ve DATABASE_URL ekler. Uygulama onu sonraki dağıtımda alır.",
	"effect.db delete":              "Uygulamanın veritabanı konteynerini ve parolalarını kaldırır. Önce son bir yedek alınır; alınamazsa hiçbir şey kaldırılmaz. Veri dosyaları diskte kalır.",
	"effect.db restore":             "Uygulamanın verisinin yerine seçilen yedeği koyar. Önce bugünkü veri yedeklenir; yedeklenemezse hiçbir şey değişmez. Bağlantılar kısa süre kopar.",
	"effect.db upgrade":             "Uygulamanın veritabanını bu sunucunun sürümündeki Postgres imajına geçirir. İmaj farklıysa önce yedek alınır, veritabanı yeniden başlar.",
	"effect.db backup":              "Uygulamanın veritabanını şimdi yedekler. Uygulama çalışmaya devam eder; yediden fazlası olursa en eski yedek silinir.",
	"effect.redis create":           "Sunucuda bir Redis imajı derler, bu uygulama için başlatır ve REDIS_URL ekler. Uygulama onu sonraki dağıtımda alır.",
	"effect.redis backup":           "Uygulamanın Redis'ini şimdi yedekler. Uygulama çalışmaya devam eder; yediden fazlası olursa en eski yedek silinir.",
	"effect.redis restore":          "Uygulamanın Redis verisinin yerine seçilen yedeği koyar. Önce bugünkü veri yedeklenir; yedeklenemezse hiçbir şey değişmez. Redis yeniden başlar, bağlantılar kopar.",
	"effect.redis upgrade":          "Uygulamanın Redis'ini bu sunucunun sürümündeki imaja geçirir. İmaj farklıysa önce yedek alınır, Redis yeniden başlar.",
	"effect.redis delete":           "Uygulamanın Redis konteynerini ve parolalarını kaldırır. Önce son bir yedek alınır; alınamazsa hiçbir şey kaldırılmaz. Veri dosyaları diskte kalır.",
	"effect.prune -dry-run":         "Eski sürümlerin kaldırılacak konteynerlerini listeler. Hiçbir şey kaldırmaz.",
	"effect.github connect":         "Cihaz koduyla GitHub'a girer ve özel depo derlemeleri için jetonu sunucuya kaydeder.",
	"effect.app delete":             "Bu işlem geri alınamaz. Tanım, sürüm geçmişi ve konteynerler kaldırılır; adlandırılmış hacim verisi diskte kalır.",
	"effect.app delete -live":       "Site hemen kapanır ve bu geri alınamaz. Uygulama, geçmişi ve konteynerleri kaldırılır; adlandırılmış hacim verisi diskte kalır.",
	"effect.rollback":               "Trafiği önceki sürüme geri taşır.",
	"effect.prune":                  "Eski sürümlerin konteynerlerini kaldırır. Bu işlem geri alınamaz.",
	"effect.github disconnect":      "Jeton sunucuda silinir. Yeniden bağlanana kadar özel depo derlemeleri durur.",
	"effect.session policy":         "Bu sunucunun ne sıklıkla giriş kodu isteyeceğini değiştirir. ssh iki adımlı girişi kapatır; öteki bilgisayarlar yeniden girer.",
	"effect.totp enable":            "İki adımlı girişi açar. Yeni sır ve kurtarma kodları bir kez, ayrı bir kartta gösterilir.",
	"effect.totp disable":           "Bu sunucuda iki adımlı girişi kapatır.",
	"effect.key list":               "Sunucunun yetkili anahtarlarını kendi SSH anahtarınızla, yönetici kullanıcı olarak okur. Hiçbir şeyi değiştirmez.",
	"effect.key add":                "Sunucunun yetkili anahtarlarına, yönetici kullanıcı olarak, yalnız dağıtım yapabilen bir anahtar ekler.",
	"effect.notify telegram":        "Telegram bot anahtarını sunucuya kaydeder ve bildirimleri açar. Önce deneme mesajı gider.",
	"effect.notify gmail":           "Gmail adresini ve uygulama parolasını sunucuya kaydeder, bildirimleri açar. Önce deneme e-postası gider.",
	"effect.notify test":            "Bağlı kanaldan bir deneme mesajı gönderir.",
	"effect.notify off":             "Bu kanalın anahtarlarını sunucudan siler. Bildirimleri durur.",
	"effect.key remove":             "Sunucunun yetkili anahtarlarından, yönetici kullanıcı olarak, bir anahtarı kaldırır.",
	"effect.totp reset":             "İki adımlı girişi kod sormadan, yönetici kullanıcı olarak kapatır. Doğrulayıcı kaybolduğunda kullanılır.",
	"effect.console admin":          "Yönetici komutları (key, notify, totp reset) konsolda SSH anahtarınızla yönetici kullanıcı olarak çalışabilir; her biri sunucu adını yazıp burada onaylamayı ister.",
}

var catalog = map[Language]map[string]string{English: en, Turkish: tr}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

// text, anahtarın metnini doldurur. Tek geçişte: eklenen değerin içindeki
// {…} yeniden işlenmez. Bilinmeyen dil İngilizceye düşer.
func text(language Language, key string, params map[string]string) string {
	table, ok := catalog[language]
	if !ok {
		table = en
	}
	return placeholder.ReplaceAllStringFunc(table[key], func(whole string) string {
		name := whole[1 : len(whole)-1]
		if v, ok := params[name]; ok {
			return v
		}
		return whole
	})
}
