package confirm

import (
	"fmt"
	"time"
)

type SiteAction int

const (
	RedeploySite SiteAction = iota
	RollbackSite
	PromoteSite
)

func Vercel(language Language, operation SiteAction, name, address, id string, created int64, commit string) Box {
	action, warning := "Redeploy", "This changes the live site."
	switch operation {
	case RedeploySite:
	case RollbackSite:
		action = "Roll back"
		warning = "New pushes to the production branch won’t go live until you promote a deployment."
	case PromoteSite:
		action = "Go live with latest"
		warning = "This replaces the live deployment and makes new pushes go live again."
	}
	if language == Turkish {
		action, warning = "Yeniden yayınla", "Bu işlem canlı siteyi değiştirir."
		switch operation {
		case RedeploySite:
		case RollbackSite:
			action = "Geri al"
			warning = "Bir yayını canlıya alana kadar üretim dalına gönderdiğiniz yeni değişiklikler canlıya geçmez."
		case PromoteSite:
			action = "Son yayını canlıya al"
			warning = "Bu işlem canlıdaki yayını değiştirir ve yeni değişiklikler tekrar otomatik olarak canlıya geçer."
		}
	}
	if address == "" {
		address = "—"
	}
	if commit == "" {
		commit = "—"
	}
	return Box{Title: "Vercel", Message: action + " · " + safe(name) + "? " + warning,
		Detail: fmt.Sprintf("%s\n%s · %s\n%s", safe(address), time.UnixMilli(created).Local().Format("2006-01-02 15:04"), safe(commit), safe(id)),
		Cancel: text(language, "cancel", nil), Action: action}
}
