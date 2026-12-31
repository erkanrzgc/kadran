package packed

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestFS(t *testing.T) {
	script := strings.Repeat("console.log('kadran');\n", 500)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	front := FS{Inner: fstest.MapFS{
		"index.html":       {Data: []byte("<html>")},
		"assets/app.js.gz": {Data: gz.Bytes()},
		"assets/bad.js.gz": {Data: []byte("bozuk")},
	}}
	for name, want := range map[string]string{"index.html": "<html>", "assets/app.js": script} {
		if got, err := fs.ReadFile(front, name); err != nil || string(got) != want {
			t.Errorf("%s: %d bayt, %v", name, len(got), err)
		}
	}
	if info, err := fs.Stat(front, "assets/app.js"); err != nil || info.Size() != int64(len(script)) || info.Name() != "app.js" {
		t.Errorf("bilgi %v, %v", info, err)
	}
	if _, err := front.Open("assets/yok.js"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("olmayan dosya: %v", err)
	}
	if _, err := front.Open("assets/bad.js"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("bozuk dosya: %v", err)
	}

	// Windows türü kayıt defterinden okur: text/ ya da application/javascript.
	w := httptest.NewRecorder()
	http.FileServerFS(front).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if w.Code != http.StatusOK || w.Body.String() != script || !strings.Contains(w.Header().Get("Content-Type"), "/javascript") {
		t.Errorf("HTTP %d, %q, %d bayt", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
}
