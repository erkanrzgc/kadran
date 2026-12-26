package bridge

import (
	"context"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type VercelReader interface {
	Installed() bool
	Projects(context.Context) (vercel.ProjectList, error)
	Deployments(context.Context, string) ([]vercel.Deployment, error)
}

type sitePage struct {
	sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	hosts  map[string]string
}

func (b *Bridge) VercelInstalled() bool {
	return b.deps.Vercel != nil && b.deps.Vercel.Installed()
}

func (p *sitePage) clear() {
	if p.cancel != nil {
		p.cancel()
	}
	p.hosts = nil
}

func (b *Bridge) CancelVercel() {
	p := &b.sites
	p.Lock()
	defer p.Unlock()
	p.clear()
}

// Liste ve ona bağlı bütün kartlar aynı iptal kapsamındadır.
func (b *Bridge) VercelProjects() (vercel.ProjectList, error) {
	if b.deps.Vercel == nil {
		return vercel.ProjectList{}, vercel.ErrNotInstalled
	}
	p := &b.sites
	p.Lock()
	p.clear()
	ctx, cancel := context.WithCancel(context.Background())
	p.ctx, p.cancel = ctx, cancel
	p.Unlock()
	list, e := b.deps.Vercel.Projects(ctx)
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil {
		return vercel.ProjectList{}, vercel.ErrCancelled
	}
	if e != nil {
		return vercel.ProjectList{}, e
	}
	p.hosts = map[string]string{}
	for _, site := range list.Projects {
		p.hosts[site.Name] = site.Address
	}
	return list, nil
}

func (b *Bridge) VercelDeployments(name string) ([]vercel.Deployment, error) {
	p := &b.sites
	p.Lock()
	ctx := p.ctx
	_, ok := p.hosts[name]
	p.Unlock()
	if !ok {
		return nil, vercel.ErrInvalidName
	}
	rows, e := b.deps.Vercel.Deployments(ctx, name)
	if ctx.Err() != nil {
		return nil, vercel.ErrCancelled
	}
	return rows, e
}

func (b *Bridge) OpenVercel(name string) error {
	p := &b.sites
	p.Lock()
	host := p.hosts[name]
	p.Unlock()
	if !vercel.ValidHost(host) {
		return vercel.ErrInvalidName
	}
	u := "https://" + host
	if !b.openAllowed(u) {
		return nil
	}
	return b.deps.Host.OpenURL(u)
}
