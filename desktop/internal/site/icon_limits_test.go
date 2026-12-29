package site

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestIconFetchHTTPSOnly(t *testing.T) {
	var seen []string
	c := &http.Client{Transport: serve(&seen, nil)}
	_, _, err := fetch(t.Context(), c, "http://example.org/icon", 100)
	if !errors.Is(err, errNoIcon) || len(seen) != 0 {
		t.Fatalf("HTTPS dışı istek ağa çıkmamalı: %v, %v", seen, err)
	}
}

func TestIconRedirectLimit(t *testing.T) {
	const home = "https://example.org/"
	const cdn = "https://cdn.example.org/"
	for _, tc := range []struct {
		name, last string
		ok         bool
	}{
		{"üç", pngIcon, true},
		{"dört", "=> /4", false},
		{"http", "=> http://example.org/4", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen []string
			got, err := icon("example.org", serve(&seen, map[string]string{
				home: "<link rel=icon href=/start>", home + "start": "=> " + cdn + "1",
				cdn + "1": "=> /2", cdn + "2": "=> /3", cdn + "3": tc.last, cdn + "4": pngIcon,
			}))
			want := []string{home, home + "start", cdn + "1", cdn + "2", cdn + "3"}
			if !tc.ok {
				want = append(want, home+"favicon.ico")
			}
			if !slices.Equal(seen, want) || tc.ok && (err != nil || !strings.HasPrefix(got, "data:image/png;")) ||
				!tc.ok && (!errors.Is(err, errNoIcon) || got != "") {
				t.Fatalf("istekler %v, hata %v", seen, err)
			}
		})
	}
}

func TestIconReadLimits(t *testing.T) {
	const pageLimit, iconLimit = 512 << 10, 256 << 10
	// Kesilmiş sonuç kadar, kaynaktan gerçekte kaç bayt okunduğu da önemli.
	page := strings.NewReader("<link rel=icon href=/big>" + strings.Repeat(" ", pageLimit))
	big := strings.NewReader(pngIcon + strings.Repeat("a", iconLimit))
	exact := strings.NewReader(pngIcon + strings.Repeat("b", iconLimit-len(pngIcon)))
	var paths []string
	got, err := icon("example.org", transport(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		body := map[string]*strings.Reader{"/": page, "/big": big, "/favicon.ico": exact}[r.URL.Path]
		if body == nil {
			t.Fatalf("beklenmeyen yol %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(body), Request: r}, nil
	}))
	if err != nil || !strings.HasPrefix(got, "data:image/png;") || !slices.Equal(paths, []string{"/", "/big", "/favicon.ico"}) {
		t.Fatalf("büyük ikon atlanıp sınırdaki ikon alınmalı: %v, %v", paths, err)
	}
	if page.Size()-int64(page.Len()) != pageLimit+1 || big.Size()-int64(big.Len()) != iconLimit+1 || exact.Len() != 0 {
		t.Errorf("okunmadan kalan baytlar: sayfa %d, büyük ikon %d, son ikon %d", page.Len(), big.Len(), exact.Len())
	}
}

func TestIconSharedDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		want := time.Now().Add(8 * time.Second)
		var seen []string
		tr := serve(&seen, map[string]string{
			"https://example.org/":            "=> /page",
			"https://example.org/page":        "<link rel=icon href=/icon>",
			"https://example.org/favicon.ico": pngIcon,
		})
		_, err := icon("example.org", transport(func(r *http.Request) (*http.Response, error) {
			if deadline, ok := r.Context().Deadline(); !ok || !deadline.Equal(want) {
				t.Fatalf("%s için ortak süre sınırı yok: %v", r.URL, deadline)
			}
			time.Sleep(time.Second)
			return tr(r)
		}))
		if err != nil || len(seen) != 4 {
			t.Fatalf("istekler %v, hata %v", seen, err)
		}
	})
}

func TestIconAttemptLimit(t *testing.T) {
	const home = "https://example.org/"
	var seen []string
	_, err := icon("example.org", serve(&seen, map[string]string{
		home:                 "<link rel=icon href=/1><link rel=icon href=/2><link rel=icon href=/3><link rel=icon href=/4><link rel=icon href=/5>",
		home + "5":           pngIcon,
		home + "favicon.ico": pngIcon,
	}))
	want := []string{home, home + "1", home + "2", home + "3", home + "4", home + "favicon.ico"}
	if err != nil || !slices.Equal(seen, want) {
		t.Fatalf("dört adaydan sonra favicon.ico denenmeli: %v, %v", seen, err)
	}
}
