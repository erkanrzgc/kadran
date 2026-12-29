package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/erkanrzgc/kadran/internal/cloudflare"
	"github.com/erkanrzgc/kadran/internal/localsecret"
)

// cloudflareTimeout, kartın alan adlarını beklediği en uzun süre.
const cloudflareTimeout = 20 * time.Second

// CloudflareState, Integrations kartının gösterdiği. State: "off" (bağlı
// değil), "ok", "refused" (anahtar reddedildi) ya da "unreachable".
type CloudflareState struct {
	State   string   `json:"state"`
	Domains []string `json:"domains"`
}

// cloudflareClient, testlerin sahtesini koyması için değişken.
var cloudflareClient = func() (*cloudflare.Client, error) {
	store, err := localsecret.Default()
	if err != nil {
		return nil, err
	}
	return cloudflare.Saved(store, "")
}

// Cloudflare, bu bilgisayardaki anahtarın durumunu ve gördüğü alan adlarını
// okur (K-198). Anahtarın kendisi arayüze hiç gitmez; bağlamak ve ayırmak
// konsoldaki komutun işidir.
func (b *Bridge) Cloudflare() (CloudflareState, error) {
	off := CloudflareState{State: "off", Domains: []string{}}
	cf, err := cloudflareClient()
	if err != nil {
		return off, err
	}
	if cf == nil {
		return off, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), cloudflareTimeout)
	defer cancel()
	zones, err := cf.Zones(ctx)
	switch {
	case errors.Is(err, cloudflare.ErrToken):
		return CloudflareState{State: "refused", Domains: []string{}}, nil
	case err != nil:
		return CloudflareState{State: "unreachable", Domains: []string{}}, nil
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, z.Name)
	}
	return CloudflareState{State: "ok", Domains: names}, nil
}
