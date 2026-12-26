package bridge

import (
	"context"
	"sync"

	"github.com/erkanrzgc/kadran/desktop/internal/confirm"
	"github.com/erkanrzgc/kadran/desktop/internal/vercel"
)

type VercelReader interface {
	Promote(context.Context, string) error
	Redeploy(context.Context, string) error
	Rollback(context.Context, string) error
	Installed() bool
	Projects(context.Context) (vercel.ProjectList, error)
	Deployments(context.Context, string) ([]vercel.Deployment, error)
}

type sitePage struct {
	sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	seq      int64
	projects map[string]vercel.Project
	previous map[string]string
}

func (b *Bridge) VercelInstalled() bool {
	return b.deps.Vercel != nil && b.deps.Vercel.Installed()
}

func (p *sitePage) clear() {
	if p.cancel != nil {
		p.cancel()
	}
	p.projects = nil
	p.previous = nil
}

func (b *Bridge) CancelVercel(seq int64) {
	p := &b.sites
	p.Lock()
	defer p.Unlock()
	if seq >= p.seq {
		p.seq = seq
		p.clear()
	}
}

// Liste ve ona bağlı bütün kartlar aynı iptal kapsamındadır.
func (b *Bridge) VercelProjects(seq int64) (vercel.ProjectList, error) {
	if b.deps.Vercel == nil {
		return vercel.ProjectList{}, vercel.ErrNotInstalled
	}
	p := &b.sites
	p.Lock()
	if seq <= p.seq {
		p.Unlock()
		return vercel.ProjectList{}, vercel.ErrCancelled
	}
	p.seq = seq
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
	p.projects = map[string]vercel.Project{}
	p.previous = map[string]string{}
	for _, site := range list.Projects {
		p.projects[site.Name] = site
	}
	return list, nil
}

func (b *Bridge) VercelDeployments(name string) ([]vercel.Deployment, error) {
	p := &b.sites
	p.Lock()
	ctx := p.ctx
	_, ok := p.projects[name]
	delete(p.previous, name)
	p.Unlock()
	if !ok {
		return nil, vercel.ErrInvalidName
	}
	rows, e := b.deps.Vercel.Deployments(ctx, name)
	p.Lock()
	defer p.Unlock()
	if ctx.Err() != nil {
		return nil, vercel.ErrCancelled
	}
	if e == nil {
		for _, row := range rows {
			if row.RollbackEligible {
				p.previous[name] = row.ID
				break
			}
		}
	}
	return rows[:min(20, len(rows))], e
}

func (b *Bridge) OpenVercel(name string) error {
	p := &b.sites
	p.Lock()
	host := p.projects[name].Address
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

func (b *Bridge) VercelRedeploy(name string) (bool, error) {
	return b.changeSite(name, confirm.RedeploySite, "")
}

func (b *Bridge) VercelRollback(name, id string) (bool, error) {
	if id == "" {
		return false, vercel.ErrStale
	}
	return b.changeSite(name, confirm.RollbackSite, id)
}

func (b *Bridge) VercelPromote(name string) (bool, error) {
	return b.changeSite(name, confirm.PromoteSite, "")
}

func paused(site vercel.Project) bool {
	return site.AutoAssignCustomDomains != nil && !*site.AutoAssignCustomDomains
}

func latestReady(rows []vercel.Deployment) vercel.Deployment {
	var best vercel.Deployment
	tied := false
	for _, row := range rows {
		if row.State != "READY" {
			continue
		}
		if row.CreatedAt > best.CreatedAt {
			best, tied = row, false
		} else if row.CreatedAt == best.CreatedAt {
			tied = true
		}
	}
	if tied {
		return vercel.Deployment{}
	}
	return best
}

func (b *Bridge) changeSite(name string, action confirm.SiteAction, id string) (bool, error) {
	p := &b.sites
	p.Lock()
	site := p.projects[name]
	previous := p.previous[name]
	p.Unlock()
	rollback := action == confirm.RollbackSite
	promote := action == confirm.PromoteSite
	if promote && !paused(site) || !promote && site.Production == nil || rollback && previous != id {
		return false, vercel.ErrStale
	}
	release, err := b.enter("vercel", site.ID)
	if err != nil {
		return false, err
	}
	defer release()

	// Sayfanın iptali yalnız okumaları durdurur.
	ctx := context.Background()
	client := b.deps.Vercel
	var target vercel.Deployment
	if promote {
		rows, e := client.Deployments(ctx, name)
		if e != nil {
			return false, e
		}
		target = latestReady(rows)
		if target.ID == "" {
			return false, vercel.ErrStale
		}
	}
	list, err := client.Projects(ctx)
	if err != nil {
		return false, err
	}
	for _, fresh := range list.Projects {
		if fresh.Name != name || fresh.ID != site.ID || (fresh.Production == nil) != (site.Production == nil) || fresh.Production != nil && fresh.Production.ID != site.Production.ID || fresh.Address != site.Address {
			continue
		}
		run := client.Redeploy
		switch action {
		case confirm.PromoteSite:
			if !paused(fresh) {
				return false, vercel.ErrStale
			}
			run = client.Promote
		case confirm.RedeploySite:
			target = *fresh.Production
		case confirm.RollbackSite:
			rows, err := client.Deployments(ctx, name)
			if err != nil {
				return false, err
			}
			for _, row := range rows {
				if row.ID == id && row.RollbackEligible {
					target = row
					break
				}
			}
			if target.ID == "" {
				return false, vercel.ErrStale
			}
			run = client.Rollback
		}
		if !b.deps.Fixture {
			ok, err := b.confirmBox(func(lang confirm.Language) confirm.Box {
				return confirm.Vercel(lang, action, name, fresh.Address, target.ID, target.CreatedAt, target.CommitMessage)
			})
			if err != nil || !ok {
				return false, err
			}
		}
		err = run(ctx, target.ID)
		return err == nil, err
	}
	return false, vercel.ErrStale
}
