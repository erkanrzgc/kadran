// Package cloudflare, kullanıcının bilgisayarından Cloudflare'in DNS
// kayıtlarını okur ve yeni kayıt ekler (K-198). Var olan kaydı değiştiren ya
// da silen bir işlev yoktur.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/erkanrzgc/kadran/internal/localsecret"
)

const (
	defaultAPI = "https://api.cloudflare.com/client/v4"

	// SecretName, anahtarın localsecret'teki adı.
	SecretName = "cloudflare"
	// KeysPage, anahtarın açıldığı sayfa.
	KeysPage = "https://dash.cloudflare.com/profile/api-tokens"
	// Template, o sayfada seçilecek şablon.
	Template = "Edit zone DNS"

	timeout = 20 * time.Second
	maxBody = 4 << 20
	// zonesPerPage, GET /zones'un en büyük sayfası.
	zonesPerPage = 50
	maxZonePages = 20
	maxMessage   = 200
)

// ErrToken, anahtarın reddedildiğini ya da yetmediğini söyler.
var ErrToken = errors.New("the token was not accepted by Cloudflare")

var (
	tokenPat = regexp.MustCompile(`^[A-Za-z0-9._-]{20,300}$`)
	idPat    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// Client, tek bir anahtarla konuşur.
type Client struct {
	token string
	api   string
	http  *http.Client
}

// Zone, hesaptaki bir alan adıdır.
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Record, bölgedeki bir DNS satırıdır; Name tam addır.
type Record struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

// New, anahtarın biçimini denetler. api boşsa gerçek adres kullanılır.
func New(token, api string) (*Client, error) {
	if !tokenPat.MatchString(token) {
		return nil, errors.New("this does not look like a Cloudflare API token")
	}
	if api == "" {
		api = defaultAPI
	}
	return &Client{token: token, api: api, http: &http.Client{
		Timeout: timeout,
		// Anahtar başka bir adrese gitmesin.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("refusing a redirect")
		},
	}}, nil
}

// Saved, depodaki anahtarla istemci; anahtar kaydedilmemişse nil.
func Saved(store localsecret.Store, api string) (*Client, error) {
	token, ok, err := store.Load(SecretName)
	if err != nil || !ok {
		return nil, err
	}
	return New(string(token), api)
}

// Zones, anahtarın gördüğü alan adları.
func (c *Client) Zones(ctx context.Context) ([]Zone, error) {
	var all []Zone
	for page := 1; page <= maxZonePages; page++ {
		var got []Zone
		q := url.Values{"per_page": {strconv.Itoa(zonesPerPage)}, "page": {strconv.Itoa(page)}, "order": {"name"}}
		if err := c.do(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &got); err != nil {
			return nil, err
		}
		for _, z := range got {
			if idPat.MatchString(z.ID) && z.Name != "" {
				all = append(all, z)
			}
		}
		if len(got) < zonesPerPage {
			return all, nil
		}
	}
	return nil, errors.New("the account has too many domains to list")
}

// ZoneFor, adı taşıyan en dar bölge: "a.b.example.com" için b.example.com
// varsa o, yoksa example.com.
func ZoneFor(zones []Zone, name string) (Zone, bool) {
	var best Zone
	for _, z := range zones {
		if (name == z.Name || strings.HasSuffix(name, "."+z.Name)) && len(z.Name) > len(best.Name) {
			best = z
		}
	}
	return best, best.ID != ""
}

// Records, tam olarak bu addaki kayıtlar. Joker kayıt burada görünmez.
func (c *Client) Records(ctx context.Context, z Zone, name string) ([]Record, error) {
	if !idPat.MatchString(z.ID) {
		return nil, errors.New("invalid zone id")
	}
	var got []Record
	q := url.Values{"name.exact": {name}}
	if err := c.do(ctx, http.MethodGet, "/zones/"+z.ID+"/dns_records?"+q.Encode(), nil, &got); err != nil {
		return nil, err
	}
	// Süzgeç yok sayılırsa başka adların kayıtları "var olan kayıt" görünürdü.
	exact := got[:0]
	for _, r := range got {
		if strings.EqualFold(r.Name, name) {
			exact = append(exact, r)
		}
	}
	return exact, nil
}

// Add, yeni bir A ya da AAAA kaydı ekler; Cloudflare vekili (turuncu bulut)
// kapalıdır, yoksa Caddy sertifika alamaz.
func (c *Client) Add(ctx context.Context, z Zone, typ, name, address string) error {
	if !idPat.MatchString(z.ID) || (typ != "A" && typ != "AAAA") {
		return errors.New("invalid record")
	}
	body, err := json.Marshal(map[string]any{
		"type": typ, "name": name, "content": address,
		"ttl": 1, "proxied": false, "comment": "Added by Kadran",
	})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/zones/"+z.ID+"/dns_records", body, nil)
}

type envelope struct {
	Info struct {
		TotalPages int `json:"total_pages"`
	} `json:"result_info"`
	Success bool            `json:"success"`
	Errors  []apiError      `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type apiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.api+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not build the request to Cloudflare")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach Cloudflare: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("could not read Cloudflare's answer: %w", err)
	}
	var env envelope
	if len(raw) > maxBody || json.Unmarshal(raw, &env) != nil {
		return fmt.Errorf("the answer from Cloudflare could not be read (HTTP %d)", resp.StatusCode)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || malformedToken(env.Errors):
		return fmt.Errorf("%w%s", ErrToken, reason(env.Errors))
	case resp.StatusCode/100 != 2 || !env.Success:
		return fmt.Errorf("the request was refused by Cloudflare (HTTP %d)%s", resp.StatusCode, reason(env.Errors))
	case strings.HasSuffix(req.URL.Path, "/dns_records") && method == http.MethodGet && env.Info.TotalPages > 1:
		return errors.New("the list of DNS records from Cloudflare is incomplete")
	case out == nil:
		return nil
	}
	if err := json.Unmarshal(env.Result, out); err != nil {
		return errors.New("the answer from Cloudflare could not be read")
	}
	return nil
}

// malformedToken, anahtarın biçiminin bozuk olduğu cevap: 403 değil 400 ile
// "Invalid request headers" gelir (gerçek API, 29 Aralık 2026).
func malformedToken(errs []apiError) bool {
	return slices.ContainsFunc(errs, func(e apiError) bool { return e.Code == 6003 })
}

// reason, Cloudflare'in ilk hata metni; uzak metin olduğu için kısaltılır ve
// denetim karakterlerinden arındırılır.
func reason(errs []apiError) string {
	if len(errs) == 0 {
		return ""
	}
	text := strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, errs[0].Message)
	if r := []rune(text); len(r) > maxMessage {
		text = string(r[:maxMessage]) + "…"
	}
	return ": " + text
}
