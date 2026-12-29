package proxydrv

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSleepingRouteIsLocalAndFixed(t *testing.T) {
	a := ProxyRoute{Domain: "a.example", Traffic: strings.Repeat("a", 32), Gate: GateHash("test"), Asleep: true}
	b := ProxyRoute{Domain: "b.example", Upstreams: []ProxyUpstream{{IP: "172.17.0.2", Port: 80}}}
	only, err := FixedConfig(RouteSet{Routes: []ProxyRoute{b}})
	if err != nil {
		t.Fatal(err)
	}
	set := RouteSet{Routes: []ProxyRoute{a, b}}
	cfg, err := FixedConfig(set)
	if err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers[serverName].Routes
	if !reflect.DeepEqual(routes[1], only.Apps.HTTP.Servers[serverName].Routes[0]) {
		t.Fatal("diğer rota değişti")
	}
	h := routes[0].Handle
	if len(h) != 3 || h[0].Handler != gateHandler || !h[1].Wake || h[2].StatusCode != 503 || h[2].Headers["Retry-After"][0] != "5" || h[2].Headers["Cache-Control"][0] != "no-store" || strings.Contains(h[2].Body, a.Domain) {
		t.Fatal(h)
	}
	if got, err := SafeRoutes(cfg); err != nil || !reflect.DeepEqual(got, set) {
		t.Fatal(got, err)
	}
	h[2].Body = "{env.PATH}"
	if _, err := SafeRoutes(cfg); err == nil {
		t.Fatal("serbest gövde")
	}
	set.Routes[0].Upstreams = b.Upstreams
	if _, err := FixedConfig(set); err == nil {
		t.Fatal("uyuyan rotada hedef")
	}
}

func TestSleepRouteMatchesTheSharedFile(t *testing.T) {
	set := korunanKume()
	set.Routes[0].Upstreams = nil
	set.Routes[0].Asleep = true
	cfg, err := FixedConfig(set)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(cfg.Apps.HTTP.Servers[serverName].Routes[0], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/sleep-route.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != string(raw) {
		t.Fatalf("testdata/sleep-route.json güncel değil:\n%s", raw)
	}
}

func TestActivityOnlyCounters(t *testing.T) {
	for _, tc := range []struct {
		row   string
		valid bool
	}{
		{`{"last":100,"active":0}`, true},
		{`{"last":100}`, false},
		{`{"active":0}`, false},
		{`{"last":0,"active":-1}`, false},
		{`{"last":100,"active":1,"ip":"secret"}`, false},
	} {
		for _, admin := range []bool{false, true} {
			path := "/v1/activity"
			if admin {
				path = "/kadran/activity"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.RequestURI() != path {
					t.Error(r.Method, r.URL)
				}
				_, _ = io.WriteString(w, `{"at":100000,"apps":{"`+anahtarA+`":`+tc.row+`}}`)
			}))
			c := &Client{http: &http.Client{Transport: &rewriteTransport{base: http.DefaultTransport, url: srv.URL}}, admin: admin}
			a, err := c.Activity(t.Context())
			srv.Close()
			if (err == nil) != tc.valid || err == nil && a.Apps[anahtarA].Last != 100 {
				t.Fatal(tc, a, err)
			}
		}
	}
}
