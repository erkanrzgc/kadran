package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/imageref"
)

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// fakeRegistry, jeton isteyen bir kayıt defteri: iki işlemcili bir imaj.
type fakeRegistry struct {
	blobs    map[string]string
	index    string
	noTokens bool
	seen     []string
}

func newFake(t *testing.T, config string) (*fakeRegistry, *Client) {
	t.Helper()
	single := func(arch string) (string, string) {
		c := strings.Replace(config, "ARCH", arch, 1)
		return c, fmt.Sprintf(`{"config":{"digest":%q}}`, digestOf(c))
	}
	amdConf, amd := single("amd64")
	armConf, arm := single("arm64")
	f := &fakeRegistry{blobs: map[string]string{}}
	f.index = fmt.Sprintf(`{"manifests":[{"digest":%q,"platform":{"os":"linux","architecture":"arm64"}},{"digest":%q,"platform":{"os":"unknown","architecture":"unknown"}},{"digest":%q,"platform":{"os":"linux","architecture":"amd64"}}]}`,
		digestOf(arm), digestOf("kanıt"), digestOf(amd))
	for _, b := range []string{amdConf, amd, armConf, arm, f.index} {
		f.blobs[digestOf(b)] = b
	}
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	return f, NewAt(srv.URL, srv.Client())
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.seen = append(f.seen, r.Method+" "+r.URL.Path)
	if r.URL.Path == "/token" {
		if f.noTokens || r.URL.Query().Get("scope") != "repository:ben/web:pull" || r.URL.Query().Get("service") != "kayit" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"token":"jeton"}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer jeton" {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="https://%s/token",service="kayit"`, r.Host))
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if name == "1.2" {
		w.Header().Set("Docker-Content-Digest", digestOf(f.index))
		return
	}
	body, ok := f.blobs[name]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	fmt.Fprint(w, body)
}

func ref(t *testing.T, s string) imageref.Ref {
	t.Helper()
	r, err := imageref.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const config = `{"architecture":"ARCH","config":{"User":"node","ExposedPorts":{"3000/tcp":{},"53/udp":{},"80":{}},"Volumes":{"/data":{}}}}`

func TestInspectReadsWhatMattersBeforeInstalling(t *testing.T) {
	f, c := newFake(t, config)
	img, err := c.Inspect(t.Context(), ref(t, "ghcr.io/ben/web:1.2"), "x86_64")
	if err != nil {
		t.Fatal(err)
	}
	if img.Digest != digestOf(f.index) || !slices.Equal(img.Archs, []string{"amd64", "arm64"}) || img.User != "node" ||
		!slices.Equal(img.Ports, []uint32{80, 3000}) || !slices.Equal(img.Volumes, []string{"/data"}) {
		t.Errorf("okunan: %+v", img)
	}
}

func TestInspectRefusesContentThatDoesNotMatchItsDigest(t *testing.T) {
	f, c := newFake(t, config)
	f.blobs[digestOf(f.index)] = strings.Replace(f.index, "arm64", "amd64", 1)
	if img, err := c.Inspect(t.Context(), ref(t, "ghcr.io/ben/web:1.2"), "x86_64"); err == nil {
		t.Errorf("değiştirilmiş içerik kabul edildi: %+v", img)
	}
}

func TestMissingAndPrivateImagesLookTheSame(t *testing.T) {
	f, c := newFake(t, config)
	if _, err := c.Inspect(t.Context(), ref(t, "ghcr.io/ben/web:9"), "x86_64"); !errors.Is(err, ErrNotFound) {
		t.Errorf("olmayan etiket: %v", err)
	}
	f.noTokens = true
	if _, err := c.Inspect(t.Context(), ref(t, "ghcr.io/ben/web:1.2"), "x86_64"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "private images are not supported") {
		t.Errorf("özel imaj: %v", err)
	}
}

func TestDigestInTheNameNeedsNoRequest(t *testing.T) {
	f, c := newFake(t, config)
	want := digestOf("x")
	if got, err := c.Digest(t.Context(), ref(t, "ghcr.io/ben/web@"+want)); err != nil || got != want || len(f.seen) != 0 {
		t.Errorf("%q (%v), %d istek", got, err, len(f.seen))
	}
}

// Adsız jeton bile olsa düz http adresine gidilmez.
func TestTokenAddressMustBeHTTPS(t *testing.T) {
	asked := 0
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		_, _ = fmt.Fprint(w, `{"token":"jeton"}`)
	}))
	defer plain.Close()
	for _, realm := range []string{plain.URL + "/token", "file:///etc/passwd", ""} {
		if _, err := New().token(t.Context(), `Bearer realm="`+realm+`"`, "ben/web"); err == nil {
			t.Errorf("%q kabul edildi", realm)
		}
	}
	if asked != 0 {
		t.Error("düz http adresine istek gitti")
	}
}

func TestFitsStopsRootAndUnknownDiskOwners(t *testing.T) {
	for _, c := range []struct {
		imageUser, user string
		volumes, ok     bool
	}{
		{"", "", false, false}, {"root", "", false, false}, {"0", "", false, false}, {"0:1000", "", false, false}, {"root:node", "", true, false},
		{"", "1000", true, true}, {"node", "", false, true}, {"node", "", true, false}, {"node", "1000", true, true}, {"1000", "", true, true}, {"1000:0", "", true, true},
	} {
		if err := (Image{User: c.imageUser}).Fits(c.user, c.volumes); (err == nil) != c.ok {
			t.Errorf("imaj %q, -user %q, disk %v: %v", c.imageUser, c.user, c.volumes, err)
		}
	}
}

func TestSupportsKnowsBothNames(t *testing.T) {
	img := Image{Archs: []string{"amd64"}}
	for arch, want := range map[string]bool{"x86_64": true, "amd64": true, "": true, "aarch64": false, "arm64": false} {
		if img.Supports(arch) != want {
			t.Errorf("%q: %v", arch, !want)
		}
	}
}

func TestUnkeptNamesOnlyLostFolders(t *testing.T) {
	img := Image{Volumes: []string{"/config", "/data/db", "/database"}}
	if got := img.Unkept([]string{"/data", "/config"}); !slices.Equal(got, []string{"/database"}) {
		t.Errorf("%v", got)
	}
}
