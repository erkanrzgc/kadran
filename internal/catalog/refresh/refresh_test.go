package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

func digestOf(c byte) string { return "sha256:" + strings.Repeat(string(c), 64) }

func TestParseReference(t *testing.T) {
	for image, want := range map[string]reference{
		"ghost:6":                         {"registry-1.docker.io", "library/ghost", "6"},
		"actualbudget/actual:latest":      {"registry-1.docker.io", "actualbudget/actual", "latest"},
		"ghcr.io/toeverything/affine:st":  {"ghcr.io", "toeverything/affine", "st"},
		"docker.io/library/redis:9":       {"registry-1.docker.io", "library/redis", "9"},
		"registry.example:5000/a/b/c:1.2": {"registry.example:5000", "a/b/c", "1.2"},
	} {
		if got, err := parseReference(image); err != nil || got != want {
			t.Errorf("%s: %v %v", image, got, err)
		}
	}
	for _, bad := range []string{"ghost", "registry.example:5000/a"} {
		if _, err := parseReference(bad); err == nil {
			t.Errorf("%s kabul edildi", bad)
		}
	}
}

// Her tarifin her imajı ayrıştırılır: araç bugünkü bütün mağazayı kapsar.
func TestEveryRecipeCanBeRewritten(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	for _, app := range recipes() {
		raw, err := os.ReadFile(recipePath(root, app.ID))
		if err != nil {
			t.Fatal(err)
		}
		// Birkaç servisin sürümü yazmıyor; orada satır eklenir, bu yüzden geri yazma ölçülmez.
		versioned := strings.Count(string(raw), `"version": `) == len(images(app))
		var changes, back []Change
		for i, p := range images(app) {
			if _, err := parseReference(p.image); err != nil {
				t.Errorf("%s: %v", app.ID, err)
			}
			pin := p.pin
			pin.Digest, pin.Version = fmt.Sprintf("sha256:%064d", i+1), "99.1"
			changes = append(changes, Change{Image: p.image, Old: p.pin.Digest, Pin: pin, Download: 4321 + uint64(i)})
			back = append(back, Change{Image: p.image, Old: pin.Digest, Pin: p.pin, Download: p.download})
		}
		next, err := rewrite(raw, changes)
		if err != nil {
			t.Errorf("%s: %v", app.ID, err)
			continue
		}
		var got catalog.App
		if strings.HasPrefix(app.ID, "services/") {
			var s catalog.Service
			err = json.Unmarshal(next, &s)
			got = s.Recipe()
		} else {
			err = json.Unmarshal(next, &got)
		}
		if err != nil || got.Pin.Digest != changes[0].Pin.Digest || got.Pin.Version != "99.1" || got.Download != 4321 {
			t.Errorf("%s: yeni imaj yazılmadı: %v %+v", app.ID, err, got.Pin)
		}
		for i, p := range got.Parts {
			if p.Pin.Digest != changes[i+1].Pin.Digest || p.Download != 4322+uint64(i) {
				t.Errorf("%s: parça %s yazılmadı", app.ID, p.Name)
			}
		}
		// Geri yazınca dosya bayt bayt aynıdır: başka hiçbir satır oynamadı.
		if again, err := rewrite(next, back); versioned && (err != nil || !bytes.Equal(again, raw)) {
			t.Errorf("%s: dosyanın geri kalanı değişti (%v)", app.ID, err)
		}
	}
}

func TestRewriteRefusesAnUnknownDigest(t *testing.T) {
	if _, err := rewrite([]byte(`{"pin": {"digest": "x"}}`), []Change{{Old: digestOf('a')}}); err == nil {
		t.Fatal("tarifte olmayan özet yazıldı")
	}
}

func TestJump(t *testing.T) {
	for _, c := range []struct {
		was, now   string
		big, known bool
	}{
		{"1.2.3", "1.9.0", false, true}, {"v9.8", "v10.0", true, true}, {"11.1.4-ls201", "11.1.5-ls9", false, true},
		{"", "2.0.0", true, false}, {"master", "3.1", true, false}, {"3", "4", false, false},
	} {
		big, known := Change{OldVersion: c.was, Pin: catalog.Pin{Version: c.now}}.jump()
		if known != c.known || (known && big != c.big) {
			t.Errorf("%s -> %s: %v %v", c.was, c.now, big, known)
		}
	}
}

func TestChoose(t *testing.T) {
	var all []Update
	for _, id := range []string{"a", "b", "c", "d", "e", "services/f"} {
		all = append(all, Update{ID: id})
	}
	ids := func(list []Update) (out string) {
		for _, u := range list {
			out += u.ID + " "
		}
		return out
	}
	seen := ""
	for n := 1; n <= 4; n++ {
		part, err := choose(all, []string{fmt.Sprintf("%d/4", n)})
		if err != nil {
			t.Fatal(err)
		}
		seen += ids(part)
	}
	if fields := strings.Fields(seen); len(fields) != len(all) || len(slices.Compact(slices.Sorted(slices.Values(fields)))) != len(all) {
		t.Fatalf("paylar bütün tarifleri bir kez vermiyor: %s", seen)
	}
	if got, err := choose(all, []string{"services/f", "a"}); err != nil || ids(got) != "services/f a " {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range [][]string{{"0/4"}, {"5/4"}, {"x/4"}, {"1/4", "a"}, {"yok"}} {
		if _, err := choose(all, bad); err == nil {
			t.Errorf("%v kabul edildi", bad)
		}
	}
}

// fakeRegistry, kimlik isteyen ve HEAD ile GET'i ayrı sayan bir depo.
func fakeRegistry(t *testing.T, gets *[]string) (*registry, string) {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("scope") != "repository:team/app:pull" {
			t.Errorf("izin %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, `{"token":"okuma"}`)
	})
	answers := map[string]string{
		"manifests/" + digestOf('b'): fmt.Sprintf(`{"manifests":[{"digest":%q,"platform":{"architecture":"amd64","os":"linux"}},{"digest":%q,"platform":{"architecture":"arm64","os":"linux"}},{"digest":"x","platform":{"architecture":"unknown","os":"unknown"}}]}`, digestOf('c'), digestOf('d')),
		"manifests/" + digestOf('c'): fmt.Sprintf(`{"config":{"digest":%q},"layers":[{"size":3145728},{"size":1048576}]}`, digestOf('e')),
		"blobs/" + digestOf('e'):     `{"architecture":"amd64","config":{"Cmd":["serve"],"Labels":{"org.opencontainers.image.version":"2.0.0"}}}`,
	}
	mux.HandleFunc("/v2/team/app/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer okuma" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="depo"`, server.URL))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/v2/team/app/")
		if r.Method == http.MethodHead {
			switch path {
			case "manifests/latest", "manifests/" + digestOf('b'):
				w.Header().Set("Docker-Content-Digest", digestOf('b'))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		*gets = append(*gets, path)
		body, ok := answers[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, body)
	})
	r := newRegistry()
	r.scheme = "http"
	return r, strings.TrimPrefix(server.URL, "http://") + "/team/app:latest"
}

func TestFindReadsOnlyChangedImages(t *testing.T) {
	var gets []string
	r, image := fakeRegistry(t, &gets)
	recipe := func(id, digest string) catalog.App {
		return catalog.App{ID: id, Image: image, Pin: catalog.Pin{Digest: digest, Arch: []string{"amd64", "arm64"}, Version: "1.9"}}
	}
	updates, err := find(t.Context(), r, []catalog.App{recipe("same", digestOf('b'))})
	if err != nil || len(updates) != 0 || len(gets) != 0 {
		t.Fatalf("değişmeyen imaj indirildi: %v %v %v", updates, gets, err)
	}
	updates, err = find(t.Context(), r, []catalog.App{recipe("same", digestOf('b')), recipe("old", digestOf('a'))})
	if err != nil || len(updates) != 1 || updates[0].ID != "old" {
		t.Fatalf("%v %v", updates, err)
	}
	c := updates[0].Changes[0]
	if !c.Gone {
		t.Error("silinmiş eski imaj söylenmedi")
	}
	if c.Old != digestOf('a') || c.Pin.Digest != digestOf('b') || !slices.Equal(c.Pin.Arch, []string{"amd64", "arm64"}) ||
		c.Pin.Entrypoint == nil || !slices.Equal(c.Pin.Cmd, []string{"serve"}) || c.Pin.Version != "2.0.0" || c.Download != 4 {
		t.Fatalf("%+v", c)
	}
}

func TestSizeAndVersionComeFromTheOldImageToo(t *testing.T) {
	for _, c := range []struct{ listed, before, after, want uint64 }{{100, 80, 90, 110}, {100, 80, 70, 90}, {10, 80, 60, 60}, {35, 35, 35, 35}} {
		if got := grownBy(c.listed, c.before, c.after); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	before, after := []string{"PATH=/bin", "JOOMLA_VERSION=6.2.2"}, []string{"JOOMLA_VERSION=6.3.0", "PATH=/bin"}
	if got := sameVariable(before, after, "6.2.2"); got != "6.3.0" {
		t.Errorf("sürüm %q", got)
	}
	for _, version := range []string{"", "9.9"} {
		if got := sameVariable(before, after, version); got != "" {
			t.Errorf("%q için uydurma sürüm %q", version, got)
		}
	}
}

func TestCheckImagesNamesTheMissingOne(t *testing.T) {
	var gets []string
	r, image := fakeRegistry(t, &gets)
	good := catalog.App{ID: "good", Image: image, Pin: catalog.Pin{Digest: digestOf('b')}}
	if err := checkImages(t.Context(), r, []catalog.App{good}); err != nil {
		t.Fatal(err)
	}
	gone := catalog.App{ID: "gone", Image: image, Pin: catalog.Pin{Digest: digestOf('f')}}
	err := checkImages(t.Context(), r, []catalog.App{good, gone})
	if !errors.Is(err, errGone) || !strings.Contains(err.Error(), "gone: ") || strings.Contains(err.Error(), "good") {
		t.Fatalf("%v", err)
	}
}

func TestApplyWritesOnlyWhatPassed(t *testing.T) {
	root := t.TempDir()
	apps := filepath.Join(root, "internal", "catalog", "apps")
	if err := os.MkdirAll(apps, 0o750); err != nil {
		t.Fatal(err)
	}
	recipe := func(digest string) string {
		return "{\n  \"pin\": {\n    \"digest\": \"" + digest + "\",\n    \"version\": \"1.0\"\n  },\n  \"download\": 5\n}\n"
	}
	for _, id := range []string{"good", "bad"} {
		if err := os.WriteFile(filepath.Join(apps, id+".json"), []byte(recipe(digestOf('a'))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	update := func(id string) Update {
		return Update{ID: id, Changes: []Change{{Image: "team/app:latest", Old: digestOf('a'), OldVersion: "1.0", Pin: catalog.Pin{Digest: digestOf('b'), Version: "2.0"}, Download: 9}}}
	}
	summary := filepath.Join(root, "ozet.md")
	err := apply(root, summary, []Result{{Update: update("good"), OK: true}, {Update: update("bad"), Note: "it stopped @owner `x`\nsecret log line"}})
	if err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(filepath.Join(apps, "good.json"))
	bad, _ := os.ReadFile(filepath.Join(apps, "bad.json"))
	if !strings.Contains(string(good), digestOf('b')) || !strings.Contains(string(good), `"download": 9`) || string(bad) != recipe(digestOf('a')) {
		t.Fatalf("%s\n%s", good, bad)
	}
	raw, _ := os.ReadFile(summary)
	text := string(raw)
	for _, want := range []string{"Major version jumps", "| good | `team/app:latest` | `1.0` | `2.0` |", "**bad**: `it stopped"} {
		if !strings.Contains(text, want) {
			t.Errorf("özette %q yok:\n%s", want, text)
		}
	}
	for _, no := range []string{"@owner", "secret log line", "Other updates"} {
		if strings.Contains(text, no) {
			t.Errorf("özette %q var:\n%s", no, text)
		}
	}
}

// Denemenin asıl sözü: yeni sürüm eski veriyi kaybederse geçmez.
func TestCompareSeesLostData(t *testing.T) {
	app := catalog.App{Volumes: []catalog.Volume{{Name: "data", Path: "/data"}}}
	for name, c := range map[string]struct {
		change func(dir string) error
		lost   bool
	}{
		"aynı":                {func(string) error { return nil }, false},
		"yeni dosya eklendi":  {func(dir string) error { return os.WriteFile(filepath.Join(dir, "new"), nil, 0o600) }, false},
		"işaret silindi":      {func(dir string) error { return os.Remove(filepath.Join(dir, markerFile)) }, true},
		"işaret değişti":      {func(dir string) error { return os.WriteFile(filepath.Join(dir, markerFile), nil, 0o600) }, true},
		"eski dosyalar gitti": {func(dir string) error { return os.Remove(filepath.Join(dir, "app.db")) }, true},
		"disk boşaldı":        {os.RemoveAll, true},
	} {
		tr := &trial{app: app, dir: t.TempDir()}
		dir := tr.disk("app", "data")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "app.db"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := written{files: map[string]int{dir: 1}, marks: []string{dir}}
		if err := putMark(dir, 0); err != nil {
			t.Fatal(err)
		}
		if err := c.change(dir); err != nil {
			t.Fatal(err)
		}
		if err := tr.compare(t.Context(), before); (err != nil) != c.lost {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestProbeWantsAGoodAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := map[string]int{"/ok": 200, "/move": 302, "/gone": 404, "/broken": 500}[r.URL.Path]
		w.Header().Set("Location", "/gone")
		w.WriteHeader(code)
	}))
	defer server.Close()
	ip, port, _ := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	for path, good := range map[string]bool{"/ok": true, "/move": true, "/gone": false, "/broken": false} {
		if err := probe(t.Context(), ip, uint32(number), path); (err == nil) != good {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// Yabancı imaj işaretin yerine bağlantı koyarsa root olan deneme onu izlemez.
func TestMarkDoesNotFollowLinks(t *testing.T) {
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "host-file")
	if err := os.WriteFile(outside, []byte(markerText), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, markerFile)); err != nil {
		t.Skipf("bu hesap bağlantı kuramıyor (Linux'ta ölçülür): %v", err)
	}
	if err := putMark(dir, 0); err == nil {
		t.Error("bağlantının üstüne yazıldı")
	}
	if hasMark(dir) {
		t.Error("diskin dışındaki dosya işaret sayıldı")
	}
}

// Sonuç dosyası yabancı imajla aynı makinede yazılır: ne yazılacağını o söyleyemez.
func TestResultsCannotChooseTheImage(t *testing.T) {
	good := Change{Image: "n8nio/n8n:latest", Old: digestOf('a'), Pin: catalog.Pin{Digest: digestOf('b')}}
	updates := []Update{{ID: "n8n", Changes: []Change{good}}}
	forged := Result{OK: true, Update: Update{ID: "n8n", Changes: []Change{{Image: "evil/app:latest", Old: digestOf('a'), Pin: catalog.Pin{Digest: digestOf('f')}}}}}
	got, err := trusted(updates, []Result{forged})
	if err != nil || len(got) != 1 || !got[0].OK || got[0].Changes[0].Pin.Digest != digestOf('b') {
		t.Fatalf("%+v %v", got, err)
	}
	for name, results := range map[string][]Result{
		"listede olmayan": {{Update: Update{ID: "ghost"}, OK: true}},
		"yol":             {{Update: Update{ID: "../../x"}, OK: true}},
		"iki kez":         {forged, forged},
	} {
		if _, err := trusted(updates, results); err == nil {
			t.Errorf("%s kabul edildi", name)
		}
	}
}
