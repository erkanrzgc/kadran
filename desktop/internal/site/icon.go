package site

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	iconTimeout  = 8 * time.Second
	maxPage      = 512 << 10
	maxIcon      = 256 << 10
	maxIconTries = 4
	maxRedirects = 3
)

var errNoIcon = errors.New("the site has no usable icon")

// Icon, sitenin kendi ikonunu data: adresi olarak döndürür. Ölçümle aynı ağ
// kuralları geçerli: yalnız https, 443 ve genel adres; yönlendirme ve ikon
// başka bir adreste olsa da.
func Icon(domain string) (string, error) { return icon(domain, nil) }

func icon(domain string, tr http.RoundTripper) (string, error) {
	if !Valid(domain) {
		return "", errNoIcon
	}
	slots <- struct{}{}
	defer func() { <-slots }()
	ctx, cancel := context.WithTimeout(context.Background(), iconTimeout)
	defer cancel()
	if tr == nil {
		tr = newTransport(ctx, safeDial(net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: dialTimeout}).DialContext))
	}
	c := &http.Client{Transport: tr, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" || len(via) > maxRedirects {
			return errNoIcon
		}
		return nil
	}}
	base := &url.URL{Scheme: "https", Host: domain, Path: "/"}
	var links []string
	// Sayfa uzunsa baş kısmı yeter: ikon bağlantıları <head> içinde.
	if page, at, err := fetch(ctx, c, base.String(), maxPage); err == nil || errors.Is(err, errTooLong) {
		base = at
		links = iconLinks(page, at)
	}
	links = append(links[:min(len(links), maxIconTries)], base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String())
	for _, link := range links {
		if strings.HasPrefix(link, "data:") {
			return link, nil
		}
		body, _, err := fetch(ctx, c, link, maxIcon)
		if err != nil {
			continue
		}
		if kind := imageType(body); kind != "" {
			return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(body), nil
		}
	}
	return "", errNoIcon
}

var errTooLong = errors.New("response too long")

// fetch, gövdenin en çok limit baytını okur; daha uzunsa okuduğunu errTooLong ile verir.
func fetch(ctx context.Context, c *http.Client, address string, limit int64) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	if req.URL.Scheme != "https" {
		return nil, nil, errNoIcon
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, errNoIcon
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		return body[:limit], resp.Request.URL, errTooLong
	}
	return body, resp.Request.URL, nil
}

// iconLinks, <head> içindeki ikonları en keskin olandan başlayarak verir.
func iconLinks(page []byte, base *url.URL) []string {
	type link struct {
		address string
		rank    int
	}
	var found []link
	z := html.NewTokenizer(bytes.NewReader(page))
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := z.Token()
		if tag.Data == "body" {
			break
		}
		if tag.Data != "link" {
			continue
		}
		attr := map[string]string{}
		for _, a := range tag.Attr {
			attr[a.Key] = strings.TrimSpace(a.Val)
		}
		if rank := iconRank(attr); rank > 0 {
			if address := iconAddress(attr["href"], base); address != "" {
				found = append(found, link{address, rank})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b link) int { return b.rank - a.rank })
	links := make([]string, 0, len(found))
	for _, l := range found {
		if !slices.Contains(links, l.address) {
			links = append(links, l.address)
		}
	}
	return links
}

// iconRank: vektör önce, sonra ana ekran ikonu (en az 180 piksel), sonra ötekiler.
func iconRank(attr map[string]string) int {
	rel := strings.Fields(strings.ToLower(attr["rel"]))
	path, _, _ := strings.Cut(strings.ToLower(attr["href"]), "?")
	switch {
	case slices.Contains(rel, "icon") && (strings.EqualFold(attr["type"], "image/svg+xml") || strings.HasSuffix(path, ".svg")):
		return 3
	case slices.Contains(rel, "apple-touch-icon"):
		return 2
	case slices.Contains(rel, "icon"):
		return 1
	}
	return 0
}

func iconAddress(href string, base *url.URL) string {
	if href == "" || len(href) > maxIcon {
		return ""
	}
	for _, kind := range []string{"png", "svg+xml", "x-icon", "webp", "gif", "jpeg"} {
		if rest, ok := strings.CutPrefix(href, "data:image/"+kind); ok && strings.IndexAny(rest, ";,") == 0 {
			return href
		}
	}
	u, err := base.Parse(href)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ""
	}
	return u.String()
}

// imageType, türü sunucunun dediğine göre değil içeriğe göre belirler. SVG
// yalnız <img> içinde gösterilir: orada betik koşmaz, dışarıdan dosya çekilmez.
func imageType(body []byte) string {
	switch kind := http.DetectContentType(body); kind {
	case "image/png", "image/x-icon", "image/webp", "image/gif", "image/jpeg":
		return kind
	}
	head := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if utf8.Valid(body) && bytes.HasPrefix(head, []byte("<")) && bytes.Contains(head[:min(len(head), 4096)], []byte("<svg")) {
		return "image/svg+xml"
	}
	return ""
}
