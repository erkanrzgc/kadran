// Package updates, yayınlanan son Kadran sürümünün adını okur (K-179).
//
// Hiçbir şey indirmez ve kurmaz: kurulum dosyası imzasız olduğundan indirme
// ve özet karşılaştırması kullanıcının tarayıcısında, sürüm sayfasında kalır.
package updates

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/erkanrzgc/kadran/internal/version"
)

const releases = "https://github.com/erkanrzgc/kadran/releases/"

const timeout = 10 * time.Second

// releasePage, GitHub'ın "son sürüm" adresinin yönlendirdiği sayfa.
var releasePage = regexp.MustCompile(`^https://github\.com/erkanrzgc/kadran/releases/tag/(v(?:0|[1-9][0-9]{0,3})(?:\.(?:0|[1-9][0-9]{0,3})){2})$`)

var errUnavailable = errors.New("could not read the latest version from github.com")

// Latest, son sürümün etiketi (ör. "v0.25.0"). GitHub'ın yönlendirme adresini
// okur, sayfayı izlemez: yanıtın gövdesine hiç bakılmaz.
func Latest(ctx context.Context) (string, error) {
	return latest(ctx, http.DefaultTransport)
}

func latest(ctx context.Context, transport http.RoundTripper) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, releases+"latest", nil)
	if err != nil {
		return "", errUnavailable
	}
	req.Header.Set("User-Agent", "kadran/"+version.Version)
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return "", errUnavailable
	}
	resp.Body.Close()
	page := releasePage.FindStringSubmatch(resp.Header.Get("Location"))
	if resp.StatusCode/100 != 3 || page == nil {
		return "", errUnavailable
	}
	return page[1], nil
}

// Page, bir sürümün sayfası; tag Latest'ten gelmiş olmalı.
func Page(tag string) string { return releases + "tag/" + tag }
