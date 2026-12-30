package bridge

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/erkanrzgc/kadran/internal/cloudflare"
)

func TestCloudflareStates(t *testing.T) {
	original := cloudflareClient
	t.Cleanup(func() { cloudflareClient = original })
	status, body := http.StatusOK, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	b := &Bridge{}

	cloudflareClient = func() (*cloudflare.Client, error) { return nil, nil }
	if s, err := b.Cloudflare(); err != nil || s.State != "off" || s.Domains == nil {
		t.Errorf("bağlı değilken %+v, hata %v", s, err)
	}
	cloudflareClient = func() (*cloudflare.Client, error) { return nil, errors.New("bozuk dosya") }
	if _, err := b.Cloudflare(); err == nil {
		t.Error("okunamayan anahtar 'bağlı değil' sayıldı")
	}
	cloudflareClient = func() (*cloudflare.Client, error) { return cloudflare.New("test-token-0123456789", srv.URL) }
	for _, tc := range []struct {
		status int
		body   string
		want   string
		names  []string
	}{
		{200, `{"success":true,"result":[{"id":"0123456789abcdef0123456789abcdef","name":"example.com","status":"active"}]}`, "ok", []string{"example.com"}},
		{403, `{"success":false,"errors":[]}`, "refused", nil},
		{500, `{"success":false,"errors":[]}`, "unreachable", nil},
	} {
		status, body = tc.status, tc.body
		s, err := b.Cloudflare()
		if err != nil || s.State != tc.want || !slices.Equal(s.Domains, tc.names) || s.Domains == nil {
			t.Errorf("HTTP %d: %+v, hata %v", tc.status, s, err)
		}
	}
}
