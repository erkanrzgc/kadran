package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"google.golang.org/protobuf/proto"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// ── Bakım ve hata sayfaları (K-220) ───────────────────────────────────

const pagesUnsupported = "this server does not know maintenance and error pages and nothing was saved — upgrade the server"

// pageFlags, verilen seçeneklerin değerleri; verilmeyen nil kalır.
type pageFlags struct {
	on                                 *bool
	title, text, errorTitle, errorText *string
}

func bindPages(fs *flag.FlagSet) *pageFlags {
	o := &pageFlags{}
	fs.BoolFunc("maintenance", "show visitors a maintenance page instead of the app, which keeps running (-maintenance=false to open the site again)", func(raw string) error {
		on := raw == "true"
		if !on && raw != "false" {
			return errors.New("use -maintenance or -maintenance=false")
		}
		o.on = &on
		return nil
	})
	text := func(name, usage string, to **string) {
		fs.Func(name, usage, func(raw string) error { *to = &raw; return nil })
	}
	text("maintenance-title", "title of the maintenance page; an empty value uses Kadran's own words", &o.title)
	text("maintenance-text", "text under that title", &o.text)
	text("error-title", "title of the page visitors see when the app does not answer; an empty value removes the page", &o.errorTitle)
	text("error-text", "text under that title", &o.errorText)
	return o
}

func (o *pageFlags) given() bool {
	return o.on != nil || o.title != nil || o.text != nil || o.errorTitle != nil || o.errorText != nil
}

// update, ayarı bugünkünün üstüne kurar: sunucu bütün alanları birlikte değiştirir.
func (o *pageFlags) update(ctx context.Context, rpc kadranv1.KadranServiceClient, appID string) (*kadranv1.SitePages, error) {
	if !o.given() {
		return nil, nil
	}
	resp, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: appID})
	if err != nil {
		return nil, err
	}
	now := resp.GetApp().GetSpec().GetPages()
	if now == nil {
		return nil, errors.New(pagesUnsupported)
	}
	next := proto.CloneOf(now)
	if o.on != nil {
		next.Maintenance = *o.on
	}
	for _, field := range []struct{ from, to *string }{
		{o.title, &next.MaintenanceTitle}, {o.text, &next.MaintenanceText},
		{o.errorTitle, &next.ErrorTitle}, {o.errorText, &next.ErrorText},
	} {
		if field.from != nil {
			*field.to = *field.from
		}
	}
	// Başlıksız sayfa yok: boş başlık metni de kaldırır.
	if next.MaintenanceTitle == "" && o.text == nil {
		next.MaintenanceText = ""
	}
	if next.ErrorTitle == "" && o.errorText == nil {
		next.ErrorText = ""
	}
	return next, nil
}

// pagesApplied, sunucunun sayfaları gerçekten kaydettiğini denetler.
func pagesApplied(asked *kadranv1.SitePages, stored *kadranv1.AppSpec) error {
	if asked != nil && !proto.Equal(asked, stored.GetPages()) {
		return errors.New(pagesUnsupported)
	}
	return nil
}

// printPages, yalnız açık ya da ayarlı olanı yazar.
func (c *cli) printPages(p *kadranv1.SitePages) {
	if p.GetMaintenance() {
		fmt.Fprintln(c.stdout, "  Maintenance: ON — visitors see the maintenance page, not the app")
	}
	if p.GetErrorTitle() != "" {
		fmt.Fprintf(c.stdout, "  Error page: %q when the app does not answer\n", p.GetErrorTitle())
	}
}
