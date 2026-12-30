package confirm

import (
	"strings"

	"github.com/erkanrzgc/kadran/internal/agents"
)

// Agents, yardımcıya daha çok izin verilirken gösterilir; izinlerin yeni hâlinin
// tamamını yazar.
func Agents(language Language, target string, p agents.Permissions) Box {
	t := func(en, tr string) string {
		if language == Turkish {
			return tr
		}
		return en
	}
	var allowed []string
	for _, a := range []struct {
		on   bool
		name string
	}{
		{p.Read, t("read", "okuma")}, {p.Deploy, t("deploy", "yeniden dağıtma")},
		{p.Rollback, t("roll back", "geri alma")}, {p.Backup, t("back up", "yedek alma")},
	} {
		if a.on {
			allowed = append(allowed, a.name)
		}
	}
	lines := []string{text(language, "line.server", params{"target": safe(target)}), t("Allowed: ", "İzinli: ") + strings.Join(allowed, ", ")}
	if p.Deploy || p.Rollback {
		apps := t("none", "yok")
		if len(p.Apps) > 0 {
			apps = safe(strings.Join(p.Apps, ", "))
		}
		lines = append(lines, t("Apps it can change: ", "Değiştirebildiği uygulamalar: ")+apps)
	}
	lines = append(lines, t("Agents connected to this server can do this without asking here again.", "Bu sunucuya bağlı agent'lar bunu burada yeniden sormadan yapabilir."))
	return Box{Title: "Agents", Message: t("Give agents more access?", "Agent'lara daha çok izin verilsin mi?"), Detail: strings.Join(lines, "\n"),
		Cancel: text(language, "cancel", nil), Action: t("Allow", "İzin ver")}
}
