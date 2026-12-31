package deploy

import (
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

// Kullanıcı metin yazmadıysa gösterilen bakım sayfası.
const (
	defaultMaintenanceTitle = "Down for maintenance"
	defaultMaintenanceText  = "Please try again in a few minutes."
)

// maintenancePage, bakım kapalıysa nil.
func maintenancePage(p store.SitePages) *proxydrv.SitePage {
	if !p.Maintenance {
		return nil
	}
	if p.MaintenanceTitle == "" {
		return &proxydrv.SitePage{Title: defaultMaintenanceTitle, Text: defaultMaintenanceText}
	}
	return &proxydrv.SitePage{Title: p.MaintenanceTitle, Text: p.MaintenanceText}
}

// errorPage, uyuyan uygulamada nil: orada uyanma sayfası var.
func errorPage(d store.Deployment) *proxydrv.SitePage {
	if d.Pages.ErrorTitle == "" || d.AsleepSince != 0 {
		return nil
	}
	return &proxydrv.SitePage{Title: d.Pages.ErrorTitle, Text: d.Pages.ErrorText}
}
