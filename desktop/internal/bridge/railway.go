package bridge

import (
	"context"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/confirm"
	"github.com/erkanrzgc/kadran/desktop/internal/railway"
)

type RailwayClient interface {
	Installed() bool
	Services(context.Context) (railway.ServiceList, error)
	Current(context.Context, railway.Service) (railway.Service, error)
	Deployments(context.Context, railway.Ref) ([]railway.Deployment, error)
	Logs(context.Context, railway.Ref) ([]railway.LogLine, error)
	DeployLatest(context.Context, railway.Ref) error
	Restart(context.Context, railway.Ref) error
}

// servicePage, son okunan liste. Arayüz yalnız buradaki bir anahtarı seçebilir.
type servicePage struct {
	sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	seq      int64
	services map[string]railway.Service
}

func (p *servicePage) clear() {
	if p.cancel != nil {
		p.cancel()
	}
	p.services = nil
}

func (p *servicePage) find(key string) (context.Context, railway.Service, error) {
	p.Lock()
	defer p.Unlock()
	s, ok := p.services[key]
	if !ok {
		return nil, railway.Service{}, railway.ErrInvalid
	}
	return p.ctx, s, nil
}

func (b *Bridge) RailwayInstalled() bool {
	return b.deps.Railway != nil && b.deps.Railway.Installed()
}

func (b *Bridge) CancelRailway(seq int64) {
	p := &b.services
	p.Lock()
	defer p.Unlock()
	if seq >= p.seq {
		p.seq = seq
		p.clear()
	}
}

func (b *Bridge) RailwayServices(seq int64) (railway.ServiceList, error) {
	if b.deps.Railway == nil {
		return railway.ServiceList{}, railway.ErrNotInstalled
	}
	p := &b.services
	p.Lock()
	if seq <= p.seq {
		p.Unlock()
		return railway.ServiceList{}, railway.ErrCancelled
	}
	p.seq = seq
	p.clear()
	ctx, cancel := context.WithCancel(context.Background())
	p.ctx, p.cancel = ctx, cancel
	p.Unlock()
	list, e := b.deps.Railway.Services(ctx)
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil {
		return railway.ServiceList{}, railway.ErrCancelled
	}
	if e != nil {
		return railway.ServiceList{}, e
	}
	p.services = map[string]railway.Service{}
	for _, s := range list.Services {
		p.services[s.Key] = s
	}
	return list, nil
}

func (b *Bridge) RailwayDeployments(key string) ([]railway.Deployment, error) {
	ctx, s, e := b.services.find(key)
	if e != nil {
		return nil, e
	}
	rows, e := b.deps.Railway.Deployments(ctx, s.Ref)
	if ctx.Err() != nil {
		return nil, railway.ErrCancelled
	}
	return rows, e
}

func (b *Bridge) RailwayLogs(key string) ([]railway.LogLine, error) {
	ctx, s, e := b.services.find(key)
	if e != nil {
		return nil, e
	}
	lines, e := b.deps.Railway.Logs(ctx, s.Ref)
	if ctx.Err() != nil {
		return nil, railway.ErrCancelled
	}
	return lines, e
}

func (b *Bridge) OpenRailway(key string) error {
	_, s, e := b.services.find(key)
	if e != nil {
		return e
	}
	if s.Address == "" {
		return railway.ErrInvalid
	}
	u := "https://" + s.Address
	if !b.openAllowed(u) {
		return nil
	}
	return b.deps.Host.OpenURL(u)
}

func (b *Bridge) RailwayDeploy(key string) (bool, error) {
	return b.changeService(key, confirm.DeployService)
}

func (b *Bridge) RailwayRestart(key string) (bool, error) {
	return b.changeService(key, confirm.RestartService)
}

func (b *Bridge) unchanged(ctx context.Context, known railway.Service) error {
	fresh, e := b.deps.Railway.Current(ctx, known)
	if e != nil {
		return e
	}
	if fresh.Ref != known.Ref || fresh.DeploymentID != known.DeploymentID || fresh.Name != known.Name || fresh.Address != known.Address ||
		fresh.Project != known.Project || fresh.Environment != known.Environment {
		return railway.ErrStale
	}
	return nil
}

func (b *Bridge) changeService(key string, action confirm.ServiceAction) (bool, error) {
	_, known, e := b.services.find(key)
	if e != nil {
		return false, e
	}
	restart := action == confirm.RestartService
	if restart && known.DeploymentID == "" {
		return false, railway.ErrStale
	}
	release, e := b.enter("railway", key)
	if e != nil {
		return false, e
	}
	defer release()

	// Sayfanın iptali yalnız okumaları durdurur. Servis onaydan önce ve sonra yeniden okunur:
	// kutuda ekrandaki yayın yazar ve kutu açıkken gelen yeni yayına dokunulmaz.
	ctx := context.Background()
	if e := b.unchanged(ctx, known); e != nil {
		return false, e
	}
	if !b.deps.Fixture {
		ok, e := b.confirmBox(func(lang confirm.Language) confirm.Box {
			return confirm.Railway(lang, action, known.Name, known.Project, known.Environment, known.Address)
		})
		if e != nil || !ok {
			return false, e
		}
		if e := b.unchanged(ctx, known); e != nil {
			return false, e
		}
	}
	run := b.deps.Railway.DeployLatest
	if restart {
		run = b.deps.Railway.Restart
	}
	e = run(ctx, known.Ref)
	return e == nil, e
}
