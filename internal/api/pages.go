package api

import (
	"errors"
	"fmt"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/store"
)

func pagesFromProto(p *kadranv1.SitePages) store.SitePages {
	return store.SitePages{
		Maintenance: p.GetMaintenance(), MaintenanceTitle: p.GetMaintenanceTitle(), MaintenanceText: p.GetMaintenanceText(),
		ErrorTitle: p.GetErrorTitle(), ErrorText: p.GetErrorText(),
	}
}

func pagesToProto(p store.SitePages) *kadranv1.SitePages {
	return &kadranv1.SitePages{
		Maintenance: p.Maintenance, MaintenanceTitle: p.MaintenanceTitle, MaintenanceText: p.MaintenanceText,
		ErrorTitle: p.ErrorTitle, ErrorText: p.ErrorText,
	}
}

// validatePages, vekilin kuralını önceden uygular: orada reddedilen tek sayfa
// bütün rota kümesini reddettirirdi.
func validatePages(spec *kadranv1.AppSpec) error {
	p := spec.GetPages()
	check := func(what, title, text string) error {
		if title == "" && text == "" {
			return nil
		}
		if !(proxydrv.SitePage{Title: title, Text: text}).Valid() {
			return fmt.Errorf("%s page: give a title of at most %d characters and a text of at most %d, each on one line",
				what, proxydrv.MaxPageTitle, proxydrv.MaxPageText)
		}
		return nil
	}
	if err := errors.Join(
		check("maintenance", p.GetMaintenanceTitle(), p.GetMaintenanceText()),
		check("error", p.GetErrorTitle(), p.GetErrorText()),
	); err != nil {
		return err
	}
	if p.GetMaintenance() && spec.GetDomain() == "" {
		return errors.New("maintenance: the app has no domain, so no visitor could see the page")
	}
	return nil
}

func pagesDetail(p store.SitePages) string {
	if p.Maintenance {
		return "visitors now see the maintenance page; the app keeps running"
	}
	if p.ErrorTitle != "" {
		return "traffic reaches the app; visitors see your page when it does not answer"
	}
	return "traffic reaches the app"
}
