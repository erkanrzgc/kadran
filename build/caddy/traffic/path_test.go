package traffic

import (
	"net/http"
	"strings"
	"testing"
)

func TestCleanPath(t *testing.T) {
	for path, want := range map[string]string{
		"/":                                                   "/",
		"/blog/how-to-self-host":                              "/blog/how-to-self-host",
		"/docs/v2/k8s/e2e/i18n":                               "/docs/v2/k8s/e2e/i18n",
		"/nextjs15/es2024/":                                   "/nextjs15/es2024/",
		"/JavaScript/iPhoneMax":                               "/JavaScript/iPhoneMax",
		"/ürünler/çanta":                                      "/ürünler/çanta",
		"/blog/top-10-tips-2026":                              "/blog/top-10-tips-2026",
		"/v0.25.0/notes":                                      "/v0.25.0/notes",
		"/2026-12-28/news":                                    "/{id}/news",
		"/visitor/203.0.113.7":                                "/visitor/{id}",
		"/visitor/ip-203-0-113-7.example":                     "/visitor/{id}",
		"/visitor/2001:db8::1":                                "/visitor/{id}",
		"/visitor/fe80::abcd":                                 "/visitor/{id}",
		"/reset/12345678-1234-4123-8123-123456789012":         "/reset/{id}",
		"/reset/abcdef12-3456-4abc-8def-abcdefabcdef":         "/reset/{id}",
		"/call/+90-555-123-4567":                              "/call/{id}",
		"/ticket/order-123456":                                "/ticket/{id}",
		"/orders/1042":                                        "/orders/{id}",
		"/orders/1042/items/7":                                "/orders/{id}/items/{id}",
		"/u/ada@example.org":                                  "/u/{id}",
		"/invite/X7K2P9":                                      "/invite/{id}",
		"/s/0f8fad5b-d9cb-469f-a165-70867728950e":             "/s/{id}",
		"/reset/abcdefghijklmnopqrstuvwx":                     "/reset/{id}",
		"/verify/eyJhbGciOiJI.eyJzdWIiOiIxMjM0.SflKxwRJSMeKK": "/verify/{id}",
		"":                              Other,
		"*":                             Other,
		"/a\nSet-Cookie: x":             Other,
		"/a\x1b[31m":                    Other,
		"/a\u202eb":                     Other,
		"/\xff\xfe":                     Other,
		"/" + strings.Repeat("ab-", 30): Other,
	} {
		if got := cleanPath(path); got != want {
			t.Errorf("%q → %q, beklenen %q", path, got, want)
		}
	}
}

func TestOnlyPageViewsAreListed(t *testing.T) {
	const browser = "text/html,application/xhtml+xml"
	for name, c := range map[string]struct {
		method, accept, kind string
		status               int
		want                 string
	}{
		"sayfa":                {"GET", browser, "text/html; charset=utf-8", 200, "/about"},
		"önbellekteki sayfa":   {"GET", browser, "", 304, "/about"},
		"önbellekteki resim":   {"GET", "image/avif", "", 304, ""},
		"betik":                {"GET", "*/*", "text/javascript", 200, ""},
		"API":                  {"GET", "application/json", "application/json", 200, ""},
		"form":                 {"POST", browser, "text/html", 200, ""},
		"bulunamayan (tarama)": {"GET", browser, "text/html", 404, ""},
		"hata sayfası":         {"GET", browser, "text/html", 500, ""},
	} {
		r := &http.Request{Method: c.method, Header: http.Header{"Accept": {c.accept}}}
		if got := pageOf(r, "/about", c.status, c.kind); got != c.want {
			t.Errorf("%s: %q, beklenen %q", name, got, c.want)
		}
	}
}
