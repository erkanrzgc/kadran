package vynkapp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type entry struct {
	name, body string
	mode       fs.FileMode
}

func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode | 0o600)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve, paketi yerel bir https sunucusundan verir.
func serve(t *testing.T, version string, body []byte) Package {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(srv.Close)
	before := client.Transport
	client.Transport = srv.Client().Transport
	t.Cleanup(func() { client.Transport = before })
	sum := sha256.Sum256(body)
	return Package{Version: version, URL: srv.URL, Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}
}

func TestDownloadChecksSizeAndDigest(t *testing.T) {
	good := serve(t, "1.1.0", []byte("paket"))
	var out bytes.Buffer
	if err := download(t.Context(), good, &out); err != nil || out.String() != "paket" {
		t.Fatalf("%v, %q", err, out.String())
	}
	short, long, other := good, good, good
	short.Size--
	long.Size++
	other.SHA256 = hex.EncodeToString(make([]byte, 32))
	for name, p := range map[string]Package{"uzun dosya": short, "kısa dosya": long, "başka özet": other} {
		if err := download(t.Context(), p, &bytes.Buffer{}); !errors.Is(err, ErrPackage) {
			t.Errorf("%s: %v", name, err)
		}
	}
	missing := good
	missing.URL += "\x7f"
	if err := download(t.Context(), missing, &bytes.Buffer{}); !errors.Is(err, ErrDownload) {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := download(ctx, good, &bytes.Buffer{}); !errors.Is(err, ErrDownload) {
		t.Error(err)
	}
}

func TestDownloadRefusesPlainHTTP(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("paket")) }))
	t.Cleanup(plain.Close)
	p := serve(t, "1.1.0", []byte("paket"))
	srv := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(srv.Close)
	client.Transport = srv.Client().Transport
	p.URL = srv.URL
	if err := download(t.Context(), p, &bytes.Buffer{}); !errors.Is(err, ErrDownload) {
		t.Errorf("http'ye yönlendirme izlendi: %v", err)
	}
}

func openArchive(t *testing.T, body []byte) (string, error) {
	t.Helper()
	parent := t.TempDir()
	file, dir := filepath.Join(parent, "p.zip"), filepath.Join(parent, "a", "b")
	if err := os.WriteFile(file, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, unpack(file, dir)
}

func TestUnpack(t *testing.T) {
	dir, err := openArchive(t, archive(t, entry{name: "Vynk/vynk.cmd", body: "x"}, entry{name: "Vynk/app/ui/a.js", body: "y"}))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"vynk.cmd": "x", "app/ui/a.js": "y"} {
		if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestUnpackRefusesUnsafeEntries(t *testing.T) {
	for _, e := range []entry{
		{name: "Vynk/../../kacak"}, {name: "Vynk/../kacak"}, {name: "kacak"}, {name: "/kacak"}, {name: "Vynk//kacak"},
		{name: `Vynk/..\..\kacak`}, {name: "Vynk/C:/kacak"}, {name: "Vynk/a.js:akis"}, {name: "Vynk/"}, {name: "Vynk/."},
		{name: "Vynk/bag", body: "../../kacak", mode: fs.ModeSymlink}, {name: "Vynk/dizin/", mode: fs.ModeDir},
	} {
		dir, err := openArchive(t, archive(t, e))
		if !errors.Is(err, ErrPackage) {
			t.Errorf("%q kabul edildi: %v", e.name, err)
		}
		for _, up := range []string{"..", "../.."} {
			if _, err := os.Lstat(filepath.Join(dir, up, "kacak")); err == nil {
				t.Errorf("%q dizinin dışına yazdı", e.name)
			}
		}
	}
	if _, err := openArchive(t, archive(t, entry{name: "Vynk/a"}, entry{name: "Vynk/a"})); err == nil {
		t.Error("aynı ad iki kez yazıldı")
	}
	if _, err := openArchive(t, []byte("zip değil")); !errors.Is(err, ErrPackage) {
		t.Error(err)
	}
	many := make([]entry, maxFiles+1)
	for i := range many {
		many[i].name = "Vynk/" + hex.EncodeToString([]byte{byte(i >> 8), byte(i)})
	}
	if _, err := openArchive(t, archive(t, many...)); !errors.Is(err, ErrPackage) {
		t.Errorf("çok dosya: %v", err)
	}
}

func TestUnpackStopsAtTheLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "p.zip")
	if err := os.WriteFile(file, archive(t, entry{name: "Vynk/a", body: "0123456789"}), 0o600); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if n, err := unpackFile(root, z.File[0], "a", 10); n != 10 || err != nil {
		t.Errorf("sınırda: %d, %v", n, err)
	}
	if n, err := unpackFile(root, z.File[0], "b", 9); n != 10 || !errors.Is(err, ErrPackage) {
		t.Errorf("sınırın üstünde: %d, %v", n, err)
	}
}

func TestPinnedPackage(t *testing.T) {
	if want := "https://github.com/erkanrzgc/vynk/releases/download/v" + Pinned.Version + "/Vynk-Windows-x64.zip"; Pinned.URL != want {
		t.Errorf("adres %s", Pinned.URL)
	}
	if raw, err := hex.DecodeString(Pinned.SHA256); err != nil || len(raw) != sha256.Size || Pinned.Size <= 0 {
		t.Error("özet ya da boyut geçersiz")
	}
}
