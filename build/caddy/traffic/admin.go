package traffic

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/caddyserver/caddy/v2"
)

// admin, sayaçları Caddy'nin yönetim soketinden okutur. O sokete yalnız
// kadran-proxy bağlanabilir.
type admin struct{}

// CaddyModule, modülün kaydı.
func (admin) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "admin.api.kadran_traffic", New: func() caddy.Module { return admin{} }}
}

// Routes, trafik özeti ile yalnız son istek zamanını ve açık istek sayısını veren etkinlik yolunu ekler.
func (admin) Routes() []caddy.AdminRoute {
	return []caddy.AdminRoute{
		{Pattern: "/kadran/traffic", Handler: caddy.AdminHandlerFunc(serveReport)},
		{Pattern: "/kadran/activity", Handler: caddy.AdminHandlerFunc(serveActivity)},
	}
}

func serveReport(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet {
		return caddy.APIError{HTTPStatus: http.StatusMethodNotAllowed, Err: errors.New("method not allowed")}
	}
	key, withIPs, err := question(r.URL.RawQuery)
	if err != nil {
		return caddy.APIError{HTTPStatus: http.StatusBadRequest, Err: err}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	return json.NewEncoder(w).Encode(Read(key, withIPs, time.Now()))
}

// question, sorguyu okur; tanınmayan ya da yinelenen alan reddedilir.
func question(raw string) (key string, withIPs bool, err error) {
	invalid := errors.New("invalid traffic query")
	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", false, invalid
	}
	for name, values := range query {
		switch {
		case len(values) != 1:
			return "", false, invalid
		case name == "key" && validKey.MatchString(values[0]):
			key = values[0]
		case name == "ips" && values[0] == "1":
			withIPs = true
		default:
			return "", false, invalid
		}
	}
	return key, withIPs, nil
}

// Read, tek uygulamanın ya da (anahtar boşsa) hepsinin son dakikası. Tanınmayan
// anahtar boş özet verir: uygulama daha hiç yayınlanmamış olabilir.
func Read(key string, withIPs bool, now time.Time) *Report {
	report := &Report{At: now.UnixMilli()}
	scopes.Range(func(k, v any) bool {
		name, _ := k.(string)
		if scope, ok := v.(*Scope); ok && (key == "" || name == key) {
			report.add(name, scope, now, withIPs)
		}
		return true
	})
	report.finish()
	return report
}

var _ caddy.AdminRouter = admin{}

type activity struct {
	Last   int64 `json:"last"`
	Active int64 `json:"active"`
}

func serveActivity(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery {
		return caddy.APIError{HTTPStatus: 400, Err: errors.New("invalid activity request")}
	}
	apps := map[string]activity{}
	scopes.Range(func(k, v any) bool {
		if s, ok := v.(*Scope); ok {
			s.mu.Lock()
			apps[k.(string)] = activity{s.last, s.active}
			s.mu.Unlock()
		}
		return true
	})
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{"at": time.Now().UnixMilli(), "apps": apps})
}
