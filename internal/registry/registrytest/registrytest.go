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
	return serve(t, config, "")
}

// Multi, iki işlemcide farklı ayar taşıyan bir imaj sunar.
func Multi(t *testing.T, amd, arm string) (*registry.Client, string) {
	return serve(t, amd, arm)
}

func serve(t *testing.T, amd, arm string) (*registry.Client, string) {
	blobs := map[string]string{}
	save := func(s string) string { d := Digest(s); blobs[d] = s; return d }
	platform := func(arch, cfg string) string {
		d := save(fmt.Sprintf(`{"architecture":%q,"config":%s}`, arch, cfg))
		return save(fmt.Sprintf(`{"config":{"digest":%q}}`, d))
	}
	digest := platform("amd64", amd)
	if arm != "" {
		digest = save(fmt.Sprintf(`{"manifests":[{"digest":%q,"platform":{"os":"linux","architecture":"amd64"}},{"digest":%q,"platform":{"os":"linux","architecture":"arm64"}}]}`, digest, platform("arm64", arm)))
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/ben/web/manifests/1" {
			w.Header().Set("Docker-Content-Digest", digest)
		} else if body, ok := blobs[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]; ok {
			_, _ = fmt.Fprint(w, body)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return registry.NewAt(srv.URL, srv.Client()), digest
}
