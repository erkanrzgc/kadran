package notify

import (
	"fmt"
	"strings"

	"github.com/erkanrzgc/kadran/desktop/internal/redact"
)

type found struct {
	server string
	alarm  Alarm
}

// maxLines, bildirimde yazılan en çok alarm; Windows metni 255 birimde keser.
const maxLines = 3

// maxName, sunucudan gelen bir adın bildirimdeki en uzun hâli.
const maxName = 40

type words struct {
	one, many, more, unknown string
	kinds                    map[string]string
}

// Türlerin kaynağı internal/alarm; burada olmayan tür "unknown" ile yazılır.
var (
	english = words{
		one: "New alarm on %s", many: "%d new alarms", more: "and %d more", unknown: "New alarm",
		kinds: map[string]string{
			"auto_deploy_failed": "Auto-deploy needs attention",
			"heal_exhausted":     "Kadran could not keep it running",
			"app_crashing":       "It keeps crashing",
			"app_slow":           "It answers slowly",
			"backup_failed":      "The server backup failed",
			"proxy_unreconciled": "The traffic settings could not be applied",
			"disk_low":           "The disk is almost full",
			"database_down":      "Postgres is not running",
			"database_backup":    "The Postgres backup is missing",
			"redis_down":         "Redis is not running",
			"redis_backup":       "The Redis backup is missing",
			"app_backup":         "The app backup is missing or overdue",
			"part_down":          "A side service is not running",
			"login_lockout":      "Too many wrong sign-in codes",
			"login_recovery":     "A recovery code was used",
		},
	}
	turkish = words{
		one: "Yeni alarm: %s", many: "%d yeni alarm", more: "ve %d tane daha", unknown: "Yeni alarm",
		kinds: map[string]string{
			"auto_deploy_failed": "Otomatik dağıtımı kontrol edin",
			"heal_exhausted":     "Kadran uygulamayı ayakta tutamadı",
			"app_crashing":       "Uygulama sürekli çöküyor",
			"app_slow":           "Uygulama yavaş yanıt veriyor",
			"backup_failed":      "Sunucu yedeği alınamadı",
			"proxy_unreconciled": "Trafik ayarları uygulanamadı",
			"disk_low":           "Disk dolmak üzere",
			"database_down":      "Postgres çalışmıyor",
			"database_backup":    "Postgres yedeği eksik",
			"redis_down":         "Redis çalışmıyor",
			"redis_backup":       "Redis yedeği eksik",
			"app_backup":         "Uygulama yedeği eksik veya gecikti",
			"part_down":          "Yan servis çalışmıyor",
			"login_lockout":      "Çok fazla yanlış giriş kodu",
			"login_recovery":     "Kurtarma kodu kullanıldı",
		},
	}
)

// appKinds, hedefi uygulama adı olan türler. Ötekilerin hedefi (parmak izi,
// iç adlar) kilit ekranında da görünebilen bildirime yazılmaz.
var appKinds = map[string]bool{"auto_deploy_failed": true, "heal_exhausted": true, "app_crashing": true, "app_slow": true, "database_down": true, "database_backup": true, "redis_down": true, "redis_backup": true, "app_backup": true, "part_down": true}

func dictionary(language string) words {
	if language == "tr" {
		return turkish
	}
	return english
}

// Sample, Settings'teki deneme bildirimi.
func Sample(language string) (title, body string) {
	if language == "tr" {
		return "Kadran bildirimleri çalışıyor", "Yeni bir alarm açılınca böyle görünür."
	}
	return "Kadran notifications work", "This is how a new alarm looks."
}

func message(language string, fresh []found) (title, body string) {
	w := dictionary(language)
	if len(fresh) == 1 {
		return fmt.Sprintf(w.one, name(fresh[0].server)), w.line(fresh[0].alarm)
	}
	lines := make([]string, 0, maxLines+1)
	for i, f := range fresh {
		if i == maxLines {
			lines = append(lines, fmt.Sprintf(w.more, len(fresh)-maxLines))
			break
		}
		lines = append(lines, name(f.server)+": "+w.line(f.alarm))
	}
	return fmt.Sprintf(w.many, len(fresh)), strings.Join(lines, "\n")
}

func (w words) line(a Alarm) string {
	text, known := w.kinds[a.Kind]
	if !known {
		return w.unknown
	}
	if appKinds[a.Kind] {
		return name(a.Target) + ": " + text
	}
	return text
}

// name, sunucudan ya da listeden gelen adı tek satıra ve sınırlı boya indirir.
func name(raw string) string {
	runes := []rune(strings.Join(strings.Fields(redact.Text(raw, "")), " "))
	if len(runes) > maxName {
		return string(runes[:maxName-1]) + "…"
	}
	return string(runes)
}
