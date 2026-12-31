package proxydrv

import (
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SitePage, ziyaretçiye gösterilen bir sayfanın iki metni (K-220). Ham HTML
// değildir: sayfayı Kadran kurar.
type SitePage struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
}

// Metinlerin en uzun hâli (karakter).
const (
	MaxPageTitle = 80
	MaxPageText  = 400
)

const (
	maintenanceRetry = "120"
	errorRetry       = "30"
)

// Valid: tek satır, görünen karakterler ve boş olmayan başlık.
func (p SitePage) Valid() bool {
	plain := func(s string, limit int) bool {
		return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit &&
			!strings.ContainsFunc(s, func(c rune) bool { return !unicode.IsPrint(c) })
	}
	return strings.TrimSpace(p.Title) != "" && plain(p.Title, MaxPageTitle) && plain(p.Text, MaxPageText)
}

// Kalıpta süslü ayraç YOK: Caddy sabit gövdedeki {file.…} ve {env.…} yer
// tutucularını açar. Kullanıcının ayraçları pageText'te karakter koduna döner;
// gövdede hiç ayraç kalmadığını TestSitePagesRoundTrip ölçer.
const (
	pageHead = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<meta name="robots" content="noindex"><meta name="color-scheme" content="light dark"><title>`
	pageMiddle = `</title></head><body style="margin:0;min-height:100vh;display:grid;place-content:center;text-align:center;` +
		`padding:24px;box-sizing:border-box;font:16px/1.6 system-ui,sans-serif"><h1 style="margin:0;font-size:24px;font-weight:600">`
	pageText = `</h1><p style="margin:8px 0 0;max-width:36em;opacity:.7">`
	pageEnd  = `</p></body></html>`
)

var braces = strings.NewReplacer("{", "&#123;", "}", "&#125;")

func escapePage(s string) string { return braces.Replace(html.EscapeString(s)) }

func (p SitePage) handler(retry string) Handler {
	title := escapePage(p.Title)
	return Handler{Handler: "static_response", StatusCode: 503,
		Headers: map[string][]string{"Retry-After": {retry}, "Cache-Control": {"no-store"}, "Content-Type": {"text/html; charset=utf-8"}},
		Body:    pageHead + title + pageMiddle + title + pageText + escapePage(p.Text) + pageEnd}
}

// pageOf, sayfanın metinlerini gövdeden geri okur. Kalıba uymayan gövdeyi
// SafeRoutes sonundaki karşılaştırma reddeder.
func pageOf(h Handler) (*SitePage, bool) {
	body, found := strings.CutPrefix(h.Body, pageHead)
	if h.Handler != "static_response" || !found {
		return nil, false
	}
	title, rest, _ := strings.Cut(body, pageMiddle)
	_, text, _ := strings.Cut(rest, pageText)
	return &SitePage{Title: html.UnescapeString(title), Text: html.UnescapeString(strings.TrimSuffix(text, pageEnd))}, true
}

// maintenanceRoute, bakımdaki rotayı tanır: isteğe bağlı parola ve sayfa.
func maintenanceRoute(r Route) (ProxyRoute, bool) {
	h, gate := r.Handle, ""
	if len(h) == 2 && h[0].Handler == gateHandler {
		gate, h = h[0].SHA256, h[1:]
	}
	if len(r.Match) != 1 || len(r.Match[0].Host) != 1 || len(h) != 1 {
		return ProxyRoute{}, false
	}
	page, ok := pageOf(h[0])
	return ProxyRoute{Domain: r.Match[0].Host[0], Gate: gate, Maintenance: page}, ok
}

// takeErrors, hata sayfalarını rotalarına yazar; biri tanınmazsa false döner.
func takeErrors(srv *HTTPServer, routes []ProxyRoute) bool {
	if srv.Errors == nil {
		return true
	}
	for _, r := range srv.Errors.Routes {
		if len(r.Match) != 1 || len(r.Match[0].Host) != 1 || len(r.Handle) != 1 {
			return false
		}
		page, ok := pageOf(r.Handle[0])
		i := slices.IndexFunc(routes, func(p ProxyRoute) bool { return p.Domain == r.Match[0].Host[0] })
		if !ok || i < 0 {
			return false
		}
		routes[i].Error = page
	}
	return true
}
