package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/fleet"
	"github.com/erkanrzgc/kadran/desktop/internal/guard"
	"github.com/erkanrzgc/kadran/desktop/internal/site"
	"github.com/erkanrzgc/kadran/internal/client"
)

type fleetKey struct{ target, method string }

// ticket, süren bir okuma. Aynı liste yeniden istenirse yerini yenisi alır.
type ticket struct{ discard bool }

type fleetPage struct {
	sync.Mutex
	store   *fleet.Store
	pending map[fleetKey]*ticket
	domains map[string]map[string]string
}

func newFleet(dir string) fleetPage {
	return fleetPage{store: fleet.New(dir), pending: make(map[fleetKey]*ticket), domains: make(map[string]map[string]string)}
}

func (b *Bridge) AppsOverview(target string) (any, error) {
	t, e := guard.Target(target)
	if e != nil {
		return nil, e
	}
	return b.readFleet(t, "apps.overview")
}

func (b *Bridge) listed(target string) bool {
	profiles, e := b.ListServers()
	if e != nil {
		return false
	}
	for _, p := range profiles {
		if p.Target == target {
			return true
		}
	}
	return false
}

func (b *Bridge) readFleet(t, method string) (any, error) {
	return b.readFleetContext(context.Background(), t, method)
}

func (b *Bridge) readFleetContext(ctx context.Context, t, method string) (any, error) {
	p := &b.fleet
	key := fleetKey{t, method}
	mine := &ticket{}
	p.Lock()
	p.pending[key] = mine
	p.Unlock()
	result, e := b.dispatchContext(ctx, method, map[string]any{"target": t})
	p.Lock()
	defer p.Unlock()
	current := p.pending[key] == mine
	if current {
		delete(p.pending, key)
	}
	if e != nil {
		return nil, e
	}
	// Aynı liste yeniden istendiyse veya sunucu kaldırıldıysa yanıt yalnız sorana döner.
	if !current {
		return result, nil
	}
	if method == "apps.overview" {
		var v struct {
			Apps []struct{ Name, Domain, State string }
		}
		raw, err := json.Marshal(result)
		if err != nil || json.Unmarshal(raw, &v) != nil || v.Apps == nil {
			return nil, errors.New("invalid overview")
		}
		domains := map[string]string{}
		for _, a := range v.Apps {
			if a.State != "failed" && site.Valid(a.Domain) {
				domains[a.Name] = a.Domain
			}
		}
		p.domains[t] = domains
	}
	if mine.discard {
		return result, nil
	}
	if err := p.store.Save(t, method, result, func() bool { return b.listed(t) }); err != nil {
		b.warn("Could not save the last known list.")
	}
	return result, nil
}

// discard, yoldaki yanıtların diske yazılmasını önler; ekrana yine gelirler.
// Çağıran kilidi tutar.
func (p *fleetPage) discard() {
	for _, t := range p.pending {
		t.discard = true
	}
}

func (b *Bridge) FleetSnapshot(target string) (fleet.Snapshot, error) {
	t, e := guard.Target(target)
	if e != nil {
		return fleet.Snapshot{}, e
	}
	p := &b.fleet
	p.Lock()
	defer p.Unlock()
	if !b.listed(t) {
		return fleet.Snapshot{}, nil
	}
	return p.store.Read(t), nil
}

func (b *Bridge) FleetEnabled() bool { return b.fleet.store.Enabled() }

func (b *Bridge) SetFleetEnabled(on bool) error {
	p := &b.fleet
	p.Lock()
	defer p.Unlock()
	// Saklama kapalıyken istenen liste, yanıtı açıldıktan sonra gelse de saklanmaz.
	p.discard()
	if p.store.Enable(on) != nil {
		return errors.New("could not change fleet storage")
	}
	return nil
}

func (b *Bridge) ClearFleet() error {
	p := &b.fleet
	p.Lock()
	defer p.Unlock()
	p.discard()
	if p.store.Clear() != nil {
		return errors.New("could not clear fleet storage")
	}
	return nil
}

// appDomain, uygulamanın alan adını Kadran'ın kendi okuduğu listeden bulur.
// shown, ekranda yazan ad: liste o sırada değiştiyse kullanıcının gördüğünden
// başka bir siteye gidilmez.
func (b *Bridge) appDomain(target, appID, shown string) (string, error) {
	t, id, e := targetAndApp(target, appID)
	if e != nil {
		return "", e
	}
	p := &b.fleet
	p.Lock()
	defer p.Unlock()
	domains, live := p.domains[t]
	host := domains[id]
	if !live && b.listed(t) {
		if apps := p.store.Read(t).Apps; apps != nil {
			for _, a := range apps.Rows {
				if a.Name == id {
					host = a.Domain
					break
				}
			}
		}
	}
	if !site.Valid(host) {
		return "", errors.New("invalid app domain")
	}
	if host != shown {
		return "", errors.New("the app's domain has changed; refresh the list")
	}
	return host, nil
}

func (b *Bridge) CheckSite(target, appID, domain string) (site.Result, error) {
	host, e := b.appDomain(target, appID, domain)
	if e != nil {
		return site.Result{}, e
	}
	// Doğrulanmış hedef ayrışır; ayrışmazsa DNS karşılaştırması yapılmaz.
	server, _ := client.ParseTarget(target)
	return site.Check(host, server.SSHHost), nil
}

func (b *Bridge) OpenApp(target, appID, domain string) error {
	host, e := b.appDomain(target, appID, domain)
	if e != nil {
		return e
	}
	url := "https://" + host
	if !b.openAllowed(url) {
		return nil
	}
	return b.deps.Host.OpenURL(url)
}
