package proxydrv

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// trafficHandler, kadran-caddy'nin istek sayan modülü (build/caddy/traffic).
const trafficHandler = "kadran_traffic"

// trafficKeyBytes, anahtarın bayt uzunluğu; metni bunun iki katı hex.
const trafficKeyBytes = 16

// TrafficKey, bir uygulamanın trafik sayaçlarının anahtarı. Oluşturulma zamanı
// da girer: silinip aynı adla kurulan uygulama eskisinin sayılarını göremez.
func TrafficKey(appID string, created time.Time) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("kadran-traffic\x00%s\x00%d", appID, created.UnixNano())))
	return hex.EncodeToString(sum[:trafficKeyBytes])
}

func validTrafficKey(key string) bool {
	if len(key) != 2*trafficKeyBytes {
		return false
	}
	for _, c := range key {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Traffic, son dakikanın özeti: build/caddy/traffic Report'un JSON'u. İki
// modül kod paylaşmaz; şeklin aynı olduğunu iki tarafın da okuduğu
// testdata/traffic-report.json kanıtlar.
type Traffic struct {
	At       int64            `json:"at"`       // Unix milisaniyesi
	Requests []uint32         `json:"requests"` // saniye saniye, en eski önce
	Errors   []uint32         `json:"errors"`   // 5xx
	Client   uint32           `json:"client"`   // 4xx
	Codes    []TrafficCode    `json:"codes"`
	Other    uint32           `json:"other"` // tabloya sığmayan kodlar
	Streams  uint32           `json:"streams"`
	Timed    uint32           `json:"timed"` // süresi ölçülen yanıtlar
	AvgMicro int64            `json:"avg_us"`
	P95Micro int64            `json:"p95_us"`
	Pages    []TrafficPage    `json:"pages"`
	Visitors []TrafficVisitor `json:"visitors"`
	Apps     []TrafficApp     `json:"apps"`
}

type TrafficCode struct {
	Code  int    `json:"code"`
	Count uint32 `json:"count"`
}

type TrafficPage struct {
	Key   string `json:"key"`
	Path  string `json:"path"`
	Count uint32 `json:"count"`
}

type TrafficVisitor struct {
	Key   string `json:"key"`
	IP    string `json:"ip"`
	Count uint32 `json:"count"`
	Seen  int64  `json:"seen"` // Unix saniyesi
}

type TrafficApp struct {
	Key    string `json:"key"`
	Count  uint32 `json:"count"`
	Errors uint32 `json:"errors"`
}

// Kabul edilen en büyük özet. Caddy internete bakar: ele geçirilse bile
// buradan sınırsız ya da biçimsiz veri geçiremez.
const (
	trafficSeconds   = 60
	maxTrafficCodes  = 20
	maxTrafficPages  = 10
	maxTrafficRows   = 50 // ziyaretçiler ve uygulamalar
	maxTrafficPath   = 64
	maxTrafficReport = 64 << 10
)

// Aracının ve Caddy'nin trafik adresleri.
const (
	brokerTraffic = "/v1/traffic"
	adminTraffic  = "/kadran/traffic"
)

func isTraffic(path string) bool {
	path, _, _ = strings.Cut(path, "?")
	return path == "/v1/activity" || path == "/kadran/activity" || path == brokerTraffic || path == adminTraffic
}

// TrafficQuestion, sorguyu okur. Tanınmayan ya da yinelenen alan reddedilir.
func TrafficQuestion(raw string) (key string, withIPs bool, err error) {
	invalid := errors.New("invalid traffic query")
	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", false, invalid
	}
	for name, values := range query {
		switch {
		case len(values) != 1:
			return "", false, invalid
		case name == "key" && validTrafficKey(values[0]):
			key = values[0]
		case name == "ips" && values[0] == "1":
			withIPs = true
		default:
			return "", false, invalid
		}
	}
	return key, withIPs, nil
}

// Traffic, bir uygulamanın ya da (anahtar boşsa) hepsinin son dakikasını okur.
// withIPs ziyaretçi adreslerini de ister ve toplama iznini yeniler.
func (c *Client) Traffic(ctx context.Context, key string, withIPs bool) (*Traffic, error) {
	path := brokerTraffic
	if c.admin {
		path = adminTraffic
	}
	query := url.Values{}
	if key != "" {
		query.Set("key", key)
	}
	if withIPs {
		query.Set("ips", "1")
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	raw, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	return decodeTraffic(raw, key, withIPs)
}

// decodeTraffic, özeti çözer ve sınırlarına uyduğunu doğrular. Hata metni
// içeriği taşımaz: adres günlüğe düşmesin.
func decodeTraffic(raw []byte, key string, withIPs bool) (*Traffic, error) {
	invalid := errors.New("proxy: invalid traffic report")
	if len(raw) > maxTrafficReport {
		return nil, invalid
	}
	var t Traffic
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return nil, invalid
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, invalid
	}
	if !t.valid(key, withIPs) {
		return nil, invalid
	}
	return &t, nil
}

func (t *Traffic) valid(key string, withIPs bool) bool {
	if t.At <= 0 || t.AvgMicro < 0 || t.P95Micro < 0 || len(t.Requests) != trafficSeconds || len(t.Errors) != trafficSeconds {
		return false
	}
	if len(t.Codes) > maxTrafficCodes || len(t.Pages) > maxTrafficPages || max(len(t.Visitors), len(t.Apps)) > maxTrafficRows {
		return false
	}
	if !withIPs && len(t.Visitors) > 0 {
		return false
	}
	for i, n := range t.Errors {
		if n > t.Requests[i] {
			return false
		}
	}
	known := func(k string) bool { return validTrafficKey(k) && (key == "" || k == key) }
	for _, c := range t.Codes {
		if c.Code < 100 || c.Code > 999 {
			return false
		}
	}
	for _, p := range t.Pages {
		if !known(p.Key) || !validTrafficPath(p.Path) {
			return false
		}
	}
	for _, v := range t.Visitors {
		if ip, err := netip.ParseAddr(v.IP); err != nil || ip.Zone() != "" || !known(v.Key) || v.Seen <= 0 {
			return false
		}
	}
	for _, a := range t.Apps {
		if !known(a.Key) || a.Errors > a.Count {
			return false
		}
	}
	return true
}

// validTrafficPath: modülün yazabildiği tek biçim. "other", olduğu gibi
// yazılamayan yolların ortak satırıdır.
func validTrafficPath(path string) bool {
	if path == "other" {
		return true
	}
	return strings.HasPrefix(path, "/") && len(path) <= maxTrafficPath && utf8.ValidString(path) &&
		!strings.ContainsFunc(path, func(c rune) bool { return !unicode.IsPrint(c) })
}

// AppActivity, aynı uygulamanın son sayılan isteği (Unix saniyesi) ve açık istek sayısı.
type AppActivity struct {
	Last   int64 `json:"last"`
	Active int64 `json:"active"`
}

// Activity, adres ve yol içermeyen anlık sayaçlar. At Unix milisaniyesidir.
type Activity struct {
	At   int64                  `json:"at"`
	Apps map[string]AppActivity `json:"apps"`
}

func (c *Client) Activity(ctx context.Context) (*Activity, error) {
	path := "/v1/activity"
	if c.admin {
		path = "/kadran/activity"
	}
	raw, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var wire struct {
		At   int64
		Apps map[string]struct{ Last, Active *int64 }
	}
	// Bilinmeyen JSON alanının adı bile sır içerebilir. Çözücünün hatasını dışarı taşıma.
	invalid := errors.New("proxy: invalid activity report")
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&wire) != nil || dec.Decode(new(any)) != io.EOF || wire.At <= 0 || wire.Apps == nil || len(wire.Apps) > MaxRoutes {
		return nil, invalid
	}
	out := &Activity{At: wire.At, Apps: map[string]AppActivity{}}
	for key, a := range wire.Apps {
		if !validTrafficKey(key) || a.Last == nil || a.Active == nil || *a.Last < 0 || *a.Active < 0 {
			return nil, invalid
		}
		out.Apps[key] = AppActivity{Last: *a.Last, Active: *a.Active}
	}
	return out, nil
}
