package site

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

const (
	svgIcon = `<svg xmlns="http://www.w3.org/2000/svg"/>`
	pngIcon = "\x89PNG\r\n\x1a\nrest"
)

// serve, adres → yanıt tablosundan sahte bir site kurar; istenen adresleri sırayla yazar.
func serve(seen *[]string, answers map[string]string) transport {
	return func(r *http.Request) (*http.Response, error) {
		address := r.URL.String()
		*seen = append(*seen, address)
		body, ok := answers[address]
		if !ok {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		if to, moved := strings.CutPrefix(body, "=> "); moved {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {to}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
}

func TestIcon(t *testing.T) {
	const home, ico = "https://example.org/", "https://example.org/favicon.ico"
	for name, c := range map[string]struct {
		answers map[string]string
		want    string
		seen    []string
	}{
		"vektör öne geçer": {map[string]string{
			home:                            `<link rel="icon" href="/a.png"><link rel=apple-touch-icon href="/t.png"><link rel="shortcut icon" href="/b.svg?v=4">`,
			"https://example.org/b.svg?v=4": svgIcon,
		}, "data:image/svg+xml;base64,", []string{home, "https://example.org/b.svg?v=4"}},
		"bozuk ikon atlanır": {map[string]string{
			home:                        `<link rel="icon" href="/b.svg"><link rel="icon" href="/a.png">`,
			"https://example.org/b.svg": "<html>giriş</html>", "https://example.org/a.png": pngIcon,
		}, "data:image/png;base64,", []string{home, "https://example.org/b.svg", "https://example.org/a.png"}},
		"bağlantı yoksa favicon.ico": {map[string]string{home: "<p>", ico: "\x00\x00\x01\x00rest"}, "data:image/x-icon;base64,", []string{home, ico}},
		"yönlenen sitenin yolu": {map[string]string{
			home: "=> https://www.example.org/tr/", "https://www.example.org/tr/": `<link rel=icon href="i.png">`, "https://www.example.org/tr/i.png": pngIcon,
		}, "data:image/png;base64,", []string{home, "https://www.example.org/tr/", "https://www.example.org/tr/i.png"}},
		"gömülü ikon":              {map[string]string{home: `<link rel=icon href="data:image/svg+xml,<svg/>">`}, "data:image/svg+xml,", []string{home}},
		"http'ye inen yönlendirme": {map[string]string{home: "=> http://example.org/x"}, "", []string{home, ico}},
		"çok büyük ikon":           {map[string]string{home: "<p>", ico: pngIcon + strings.Repeat("x", maxIcon)}, "", []string{home, ico}},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			got, err := icon("example.org", serve(&seen, c.answers))
			if !slices.Equal(seen, c.seen) {
				t.Errorf("istekler %q", seen)
			}
			if c.want == "" {
				if !errors.Is(err, errNoIcon) || got != "" {
					t.Fatalf("%q, %v", got, err)
				}
				return
			}
			if err != nil || !strings.HasPrefix(got, c.want) {
				t.Fatalf("%.60q, %v", got, err)
			}
		})
	}
	if _, err := icon("127.0.0.1", nil); !errors.Is(err, errNoIcon) {
		t.Fatal(err)
	}
}

func TestIconAddress(t *testing.T) {
	base := &url.URL{Scheme: "https", Host: "example.org", Path: "/"}
	for _, href := range []string{"", "http://example.org/a.png", "javascript:1", "data:text/html,x", "data:image/pngx,1", "https://u:p@example.org/a", "file:///a", strings.Repeat("a", maxIcon+1)} {
		if got := iconAddress(href, base); got != "" {
			t.Errorf("%.40q → %.40q", href, got)
		}
	}
}

// Sayfanın gövdesindeki bağlantı sayılmaz: orada başkasının yazdığı metin olabilir.
func TestIconLinksStayInHead(t *testing.T) {
	page := `<head><link rel="mask-icon" href="/m.svg"><link rel="stylesheet" href="/icon.svg"></head><body><link rel="icon" href="https://other.example/x.svg">`
	if got := iconLinks([]byte(page), &url.URL{Scheme: "https", Host: "example.org"}); len(got) != 0 {
		t.Fatal(got)
	}
}
