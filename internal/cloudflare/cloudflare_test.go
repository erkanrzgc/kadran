package cloudflare

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	testToken = "test-token-0123456789-abcdef"
	zoneID    = "0123456789abcdef0123456789abcdef"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(testToken, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestZonesReadsEveryPage(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			t.Errorf("yetki başlığı yanlış")
		}
		n := 50
		if r.URL.Query().Get("page") == "2" {
			n = 1
		}
		zones := make([]Zone, n)
		for i := range zones {
			zones[i] = Zone{ID: zoneID, Name: fmt.Sprintf("p%s-%d.com", r.URL.Query().Get("page"), i)}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": zones})
	})
	zones, err := c.Zones(t.Context())
	if err != nil || len(zones) != 51 {
		t.Fatalf("%d bölge, hata %v", len(zones), err)
	}
}

func TestZoneForPicksTheNarrowest(t *testing.T) {
	zones := []Zone{{ID: "1", Name: "example.com"}, {ID: "2", Name: "b.example.com"}, {ID: "3", Name: "ple.com"}}
	for name, want := range map[string]string{
		"example.com": "1", "a.example.com": "1", "a.b.example.com": "2", "b.example.com": "2", "notexample.com": "", "example.org": "",
	} {
		if z, ok := ZoneFor(zones, name); z.ID != want || ok != (want != "") {
			t.Errorf("%s → %q, beklenen %q", name, z.ID, want)
		}
	}
}

func TestRecordsKeepsOnlyTheExactName(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name.exact") != "a.example.com" || r.URL.Path != "/zones/"+zoneID+"/dns_records" {
			t.Errorf("istek %s", r.URL)
		}
		fmt.Fprint(w, `{"success":true,"result":[{"type":"A","name":"*.example.com","content":"192.0.2.1"},{"type":"TXT","name":"A.example.com","content":"x"}]}`)
	})
	got, err := c.Records(t.Context(), Zone{ID: zoneID}, "a.example.com")
	if err != nil || len(got) != 1 || got[0].Type != "TXT" {
		t.Fatalf("%+v, hata %v", got, err)
	}
}

func TestAddNeverTurnsTheProxyOn(t *testing.T) {
	var body map[string]any
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("yöntem %s", r.Method)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		fmt.Fprint(w, `{"success":true,"result":{}}`)
	})
	if err := c.Add(t.Context(), Zone{ID: zoneID}, "A", "a.example.com", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if body["proxied"] != false || body["type"] != "A" || body["name"] != "a.example.com" || body["content"] != "192.0.2.1" {
		t.Errorf("gövde %v", body)
	}
	if err := c.Add(t.Context(), Zone{ID: zoneID}, "CNAME", "a.example.com", "x"); err == nil {
		t.Error("CNAME kabul edildi")
	}
	if err := c.Add(t.Context(), Zone{ID: "../user"}, "A", "a.example.com", "192.0.2.1"); err == nil {
		t.Error("bozuk bölge kimliği kabul edildi")
	}
}

func TestErrorsNeverCarryTheToken(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		body    string
		isToken bool
		want    string
	}{
		"yetkisiz":      {403, `{"success":false,"errors":[{"code":10000,"message":"Authentication\u001b[31m error"}]}`, true, "Authentication [31m error"},
		"bozuk anahtar": {400, `{"success":false,"errors":[{"code":6003,"message":"Invalid request headers"}]}`, true, "Invalid request headers"},
		"reddedildi":    {400, `{"success":false,"errors":[{"code":81053,"message":"record already exists"}]}`, false, "record already exists"},
		"başarısız":     {200, `{"success":false}`, false, "refused"},
		"html":          {502, `<html>`, false, "could not be read"},
	} {
		c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		})
		_, err := c.Zones(t.Context())
		if err == nil || errors.Is(err, ErrToken) != tc.isToken || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), testToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRedirectIsRefused(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer other.Close()
	c := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) })
	if _, err := c.Zones(t.Context()); err == nil || leaked {
		t.Errorf("yönlendirme izlendi: hata %v, ulaştı %v", err, leaked)
	}
}

func TestNewRejectsWhatIsNotAToken(t *testing.T) {
	for _, bad := range []string{"", "kisa", "bosluk var 0123456789012345", "satir\n0123456789012345678901"} {
		if _, err := New(bad, ""); err == nil {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}

func TestRefusePartialRecordList(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"total_pages":2}}`)
	})
	if _, err := c.Records(t.Context(), Zone{ID: zoneID}, "a.example.com"); err == nil {
		t.Fatal("eksik liste kabul edildi")
	}
}
