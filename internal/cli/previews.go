package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"

	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type previewFlags struct {
	pattern, domain string
	env             []string
	remove          *[]string
}

func (c *cli) bindPreviews(fs *flag.FlagSet, p *previewFlags) {
	fs.StringVar(&p.pattern, "previews", "", "preview the three newest matching GitHub branches (e.g. feature/*) or off to delete all previews")
	fs.StringVar(&p.domain, "preview-domain", "", "wildcard DNS base such as preview.example.com or auto (default on first use)")
	fs.Func("preview-env", "set KEY from the local environment or KEY=VALUE for previews only (repeatable). Use test credentials only.", func(v string) error { p.env = append(p.env, v); return nil })
	p.remove = c.stringSliceFlag(fs, "preview-env-rm", "remove KEY from previews (repeatable)")
}

func (c *cli) previewRequest(r *pb.UpdateAppRequest, p previewFlags, set map[string]bool) error {
	if set["previews"] && p.pattern == "" || set["preview-domain"] && p.domain == "" {
		return errors.New("use -previews off to disable previews")
	}
	if p.pattern == "off" {
		if p.domain != "" || len(p.env)+len(*p.remove) > 0 {
			return errors.New("-previews off cannot be combined with preview settings")
		}
		r.Previews = &pb.AppPreviews{}
		return nil
	}
	if p.pattern != "" || p.domain != "" {
		r.Previews = &pb.AppPreviews{Branches: p.pattern, Domain: p.domain}
	}
	env, err := c.resolveEnv(p.env)
	if err != nil {
		return fmt.Errorf("-preview-env: %w", err)
	}
	if len(env) > 0 {
		r.PreviewEnv = env
	}
	r.UnsetPreviewEnv = *p.remove
	return nil
}

func (c *cli) checkPreviewDomain(ctx context.Context, r *pb.UpdateAppRequest, target string, skip bool) error {
	d := r.Previews.GetDomain()
	if d == "" {
		return nil
	}
	if d == autoDomain {
		full, err := c.readyDomain(ctx, d, r.AppId, target)
		if err != nil {
			return fmt.Errorf("-preview-domain auto: %w", err)
		}
		r.Previews.Domain = strings.TrimPrefix(full, r.AppId+".")
		return nil
	}
	fmt.Fprintf(c.stderr, "Previews need a wildcard DNS record for *.%s pointing at this server.\n", d)
	if skip {
		return nil
	}
	server, ok := c.serverHostFor(ctx, target)
	if !ok {
		return errors.New("cannot check wildcard DNS without a server; use -skip-dns-check to continue")
	}
	report := c.dnsChecker().Check(ctx, "kadran-preview-check."+d, server)
	if err := c.judgeDomain(report, target); err != nil {
		return fmt.Errorf("wildcard DNS for *.%s: %w", d, err)
	}
	return nil
}

// Tek ayar değişiyorsa öbürünü koru. İlk açılışta alan adı verilmezse auto kullan.
func (c *cli) completePreviews(ctx context.Context, rpc pb.KadranServiceClient, r *pb.UpdateAppRequest, target string) error {
	p := r.Previews
	if p == nil || (p.Branches == "") == (p.Domain == "") {
		return nil
	}
	current, err := rpc.GetApp(ctx, &pb.GetAppRequest{AppId: r.AppId, ReleaseLimit: 1})
	if err != nil {
		return fmt.Errorf("cannot read preview settings: %w", err)
	}
	old := current.GetApp().GetSpec().GetPreviews()
	if p.Branches == "" {
		p.Branches = old.GetBranches()
		if p.Branches == "" {
			return errors.New("specify -previews to enable previews")
		}
	}
	if p.Domain == "" {
		p.Domain = old.GetDomain()
		if p.Domain == "" {
			p.Domain = autoDomain
			return c.checkPreviewDomain(ctx, r, target, false)
		}
	}
	return nil
}

func listAppName(s *pb.AppSpec) string {
	if s.GetPreviewOf() != "" {
		return "  " + s.GetAppId()
	}
	return s.GetAppId()
}

func (c *cli) printPreviewSettings(s *pb.AppSpec) {
	if s.GetPreviewOf() != "" {
		fmt.Fprintf(c.stdout, "  Preview of: %s (%s)\n", s.GetPreviewOf(), s.GetPreviewBranch())
	}
	p := s.GetPreviews()
	if p == nil {
		return
	}
	fmt.Fprintf(c.stdout, "  Previews: %s on *.%s\n", p.Branches, p.Domain)
	if len(p.EnvKeys) > 0 {
		fmt.Fprintf(c.stdout, "  Preview environment: %s\n", strings.Join(p.EnvKeys, ", "))
	}
	missing := slices.DeleteFunc(sortedKeys(s.Env), func(k string) bool { return slices.Contains(p.EnvKeys, k) })
	if len(missing) > 0 {
		fmt.Fprintf(c.stdout, "  Missing in previews: %s\n", strings.Join(missing, ", "))
	}
	if len(s.BuildArgs) > 0 {
		fmt.Fprintf(c.stdout, "  Build arguments missing in previews: %s\n", strings.Join(sortedKeys(s.BuildArgs), ", "))
	}
}

func (c *cli) printPreviewReleases(ctx context.Context, rpc pb.KadranServiceClient, id string) error {
	apps, err := rpc.ListApps(ctx, &pb.ListAppsRequest{})
	if err != nil {
		return fmt.Errorf("cannot list previews: %w", err)
	}
	for _, app := range apps.GetApps() {
		s := app.GetSpec()
		if s.GetPreviewOf() != id {
			continue
		}
		resp, err := rpc.GetApp(ctx, &pb.GetAppRequest{AppId: s.AppId, ReleaseLimit: 1})
		if err != nil {
			return fmt.Errorf("cannot read preview %s: %w", s.AppId, err)
		}
		state := "pending"
		if len(resp.GetReleases()) > 0 {
			state = releaseStatusLabel(resp.Releases[0].GetStatus())
		}
		fmt.Fprintf(c.stdout, "  %s  %s  https://%s  %s\n", s.AppId, s.PreviewBranch, s.Domain, state)
	}
	return nil
}
