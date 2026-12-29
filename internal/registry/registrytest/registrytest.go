// Package registrytest, testler için tek imaj sunan bir kayıt defteridir.
package registrytest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/registry"
)

// Digest, içeriğin kayıt defterindeki özeti.
func Digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// New, yalnız ben/web:1 imajını veren (amd64) bir istemci ile o imajın özetini
// döner. config, imajın ayarıdır: {"User":"1000",…}.
func New(t *testing.T, config string) (*registry.Client, string) {
	t.Helper()
	conf := `{"architecture":"amd64","config":` + config + `}`
	manifest := fmt.Sprintf(`{"config":{"digest":%q}}`, Digest(conf))
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/ben/web/manifests/1":
			w.Header().Set("Docker-Content-Digest", Digest(manifest))
		case strings.HasSuffix(r.URL.Path, Digest(manifest)):
			_, _ = fmt.Fprint(w, manifest)
		case strings.HasSuffix(r.URL.Path, Digest(conf)):
			_, _ = fmt.Fprint(w, conf)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return registry.NewAt(srv.URL, srv.Client()), Digest(manifest)
}
