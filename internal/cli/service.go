package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/gitref"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

type serviceOpts struct {
	memory                  string
	reuse, remove, noDeploy bool
}

func (c *cli) serviceAddFlags() (*flag.FlagSet, *serviceOpts) {
	fs := c.newFlagSet("service add")
	o := &serviceOpts{}
	fs.StringVar(&o.memory, "memory", "", "service memory limit, e.g. 512Mi")
	fs.BoolVar(&o.reuse, "reuse-data", false, "reuse retained data and prompt for the original credentials")
	fs.BoolVar(&o.noDeploy, "no-deploy", false, "save without redeploying the app")
	return fs, o
}

func (c *cli) serviceRemoveFlags() (*flag.FlagSet, *serviceOpts) {
	fs := c.newFlagSet("service remove")
	o := &serviceOpts{remove: true}
	fs.BoolVar(&o.noDeploy, "no-deploy", false, "save without redeploying the app")
	return fs, o
}

func (c *cli) runService(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("service needs a subcommand: list, add or remove")
	}
	var fs *flag.FlagSet
	var o *serviceOpts
	switch args[0] {
	case "list":
		return c.listServices(args[1:])
	case "add":
		fs, o = c.serviceAddFlags()
	case "remove":
		fs, o = c.serviceRemoveFlags()
	default:
		return c.usageError("unknown service subcommand %q — list, add or remove", args[0])
	}
	if fs.Parse(args[1:]) != nil {
		return ExitUsage
	}
	if fs.NArg() < 2 || fs.NArg() > 3 {
		return c.argCountError("usage: kadran " + fs.Name() + " [options] <app> <service> [target]")
	}
	s, ok := catalog.FindService(fs.Arg(1))
	if !ok {
		return c.usageError("unknown service %q — see kadran service list", fs.Arg(1))
	}
	if _, err := o.limit(s); err != nil {
		return c.usageError("%v", err)
	}
	conn, _, err := c.connect(ctx, fs.Arg(2))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()
	return c.changeService(ctx, conn.RPC(), fs.Arg(0), s, *o)
}

func (o serviceOpts) limit(s catalog.Service) (uint64, error) {
	if o.memory == "" {
		return s.Memory << 20, nil
	}
	n, err := parseSize(o.memory)
	if err != nil {
		return 0, fmt.Errorf("-memory: %w", err)
	}
	if n < 6<<20 || n > 1<<40 {
		return 0, errors.New("-memory must be between 6 MiB and 1 TiB")
	}
	return n, nil
}

func (c *cli) listServices(args []string) int {
	fs := c.newFlagSet("service list")
	if fs.Parse(args) != nil {
		return ExitUsage
	}
	if fs.NArg() > 1 {
		return c.argCountError("usage: kadran service list [word]")
	}
	word := strings.ToLower(fs.Arg(0))
	found := false
	for _, s := range catalog.Services() {
		if strings.Contains(strings.ToLower(s.Name+" "+s.Title+" "+s.About.EN), word) {
			fmt.Fprintf(c.stdout, "%-16s %-16s %4d MiB  %s\n", s.Name, s.Title, s.Memory, s.About.EN)
			found = true
		}
	}
	if !found {
		return c.fail(errors.New("no matching service in the catalog"))
	}
	fmt.Fprintln(c.stdout, "To add a service: kadran service add <app> <service> [target]")
	return ExitOK
}

// Canlı uygulamanın yalnız ayarını değiştiririz. Dalın ucu yeni sürüm olabilir.
func (c *cli) changeService(ctx context.Context, rpc v1.KadranServiceClient, id string, s catalog.Service, o serviceOpts) int {
	var header metadata.MD
	app, err := rpc.GetApp(ctx, &v1.GetAppRequest{AppId: id}, grpc.Header(&header))
	if err != nil {
		return c.fail(err)
	}
	if !slices.Contains(header.Get("kadran-services"), "1") || app == nil || app.ActiveReleaseId == nil || app.GetApp().GetSpec().GetAppId() != id {
		return c.fail(errors.New("upgrade the server before changing services"))
	}
	spec := app.GetApp().GetSpec()
	if spec.GetImage() != "" {
		return c.fail(errors.New("an app that runs a ready-made image cannot have side services"))
	}
	commit := ""
	if !o.noDeploy && app.GetActiveReleaseId() != "" {
		for _, r := range app.GetReleases() {
			if r.GetReleaseId() == app.GetActiveReleaseId() {
				commit = r.GetCommitSha()
				break
			}
		}
		if !gitref.FullSHA.MatchString(commit) {
			return c.fail(errors.New("cannot identify the live commit; save with -no-deploy and deploy explicitly"))
		}
	}
	if err := c.saveService(ctx, rpc, spec, s, o); err != nil {
		return c.fail(err)
	}
	if commit == "" {
		fmt.Fprintf(c.stdout, "Saved. Apply with: kadran deploy %s\n", id)
		return ExitOK
	}
	stream, err := rpc.Deploy(ctx, &v1.DeployRequest{AppId: id, CommitSha: commit})
	if err != nil {
		return c.fail(fmt.Errorf("saved; run kadran deploy -commit %s %s to apply: %w", commit, id, err))
	}
	code := c.consumeDeploy(serviceStream{stream})
	if code != ExitOK {
		fmt.Fprintf(c.stderr, "Settings saved. Retry with: kadran deploy -commit %s %s\n", commit, id)
	}
	return code
}

func servicePart(spec *v1.AppSpec, name string) *v1.AppPart {
	for _, p := range spec.GetParts().GetItems() {
		if p.GetName() == name {
			return p
		}
	}
	return nil
}

func matchesService(p *v1.AppPart, s catalog.Service) bool {
	src := p.GetSource()
	return src.GetGitOwner() == catalog.GitOwner && src.GetGitRepo() == catalog.GitRepo && p.GetDockerfilePath() == s.Recipe().DockerfilePath()
}

func (c *cli) saveService(ctx context.Context, rpc v1.KadranServiceClient, spec *v1.AppSpec, s catalog.Service, o serviceOpts) error {
	p := servicePart(spec, s.Name)
	if p != nil && !matchesService(p, s) {
		return fmt.Errorf("part %s belongs to the app; choose a different service", s.Name)
	}
	if o.remove {
		if p == nil {
			return fmt.Errorf("service %s is not configured; run kadran deploy %s to apply a pending removal", s.Name, spec.AppId)
		}
		return c.removeService(ctx, rpc, spec.AppId, s, p)
	}
	limit, err := o.limit(s)
	if err != nil {
		return err
	}
	var conflicts []string
	for k := range s.Connect {
		if _, exists := spec.Env[k]; exists {
			conflicts = append(conflicts, k)
		}
	}
	if p != nil {
		differentMemory := o.memory != "" && p.GetLimits().GetMemoryBytes() != limit
		if differentMemory || len(conflicts) != len(s.Connect) || p.Source.CommitSha != s.Commit {
			return fmt.Errorf("part %s already exists with different settings", s.Name)
		}
		fmt.Fprintf(c.stderr, "Continuing with the saved %s settings.\n", s.Title)
		return nil
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return fmt.Errorf("environment variables already exist: %s", strings.Join(conflicts, ", "))
	}
	if err := c.checkFits(ctx, rpc, s.Recipe(), limit); err != nil {
		return err
	}
	return c.addService(ctx, rpc, spec.AppId, s, limit, o.reuse)
}

func (c *cli) addService(ctx context.Context, rpc v1.KadranServiceClient, id string, s catalog.Service, limit uint64, reuse bool) error {
	secrets := map[string]string{}
	if reuse {
		for _, key := range slices.Sorted(maps.Keys(s.Secrets)) {
			value, err := c.promptSecret("original " + key)
			if err != nil {
				return err
			}
			secrets[key] = value
		}
		ctx = metadata.AppendToOutgoingContext(ctx, "kadran-reuse-data", s.Name)
	}
	cfg := s.Settings(secrets)
	part := &v1.AppPart{Name: s.Name, DockerfilePath: s.Recipe().DockerfilePath(), Port: s.Port,
		Limits:  &v1.ResourceLimits{MemoryBytes: limit, CpuMillis: installCPUMillis, BlkioWeight: installBlkioWeight},
		Source:  &v1.AppPartSource{GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, CommitSha: s.Commit},
		Volumes: recipeVolumes(s.Volumes), Env: cfg.Parts[0]}
	res, err := rpc.UpdateApp(ctx, &v1.UpdateAppRequest{AppId: id, AddPart: part, Env: cfg.App})
	if err != nil {
		return err
	}
	spec := res.GetApp().GetSpec()
	if !proto.Equal(servicePart(spec, s.Name).GetSource(), part.Source) {
		return errors.New("server did not save the service source; upgrade before deploying")
	}
	for key := range s.Connect {
		if _, ok := spec.GetEnv()[key]; !ok {
			return fmt.Errorf("server did not save %s", key)
		}
	}
	fmt.Fprintf(c.stdout, "Added %s. Connection variables: %s\n", s.Title, strings.Join(slices.Sorted(maps.Keys(s.Connect)), ", "))
	return nil
}

func (c *cli) removeService(ctx context.Context, rpc v1.KadranServiceClient, id string, s catalog.Service, p *v1.AppPart) error {
	keys := slices.Sorted(maps.Keys(s.Connect))
	res, err := rpc.UpdateApp(ctx, &v1.UpdateAppRequest{AppId: id, RemovePart: s.Name, UnsetEnv: keys})
	if err != nil {
		return err
	}
	spec := res.GetApp().GetSpec()
	if spec == nil || servicePart(spec, s.Name) != nil {
		return errors.New("server did not remove the service")
	}
	for _, key := range keys {
		if _, ok := spec.Env[key]; ok {
			return fmt.Errorf("server did not remove %s", key)
		}
	}
	fmt.Fprintf(c.stdout, "%s will stop on the next successful deploy.\n", s.Title)
	for _, v := range p.Volumes {
		fmt.Fprintf(c.stdout, "Data kept at /var/lib/kadran/volumes/%s/%s-%s\n", id, s.Name, v.Name)
	}
	return nil
}

// Açılmayan uygulamanın veya servisin son satırlarında parola olabilir.
// Yeniden denemede istemci parolayı bilmez. Ham çıktıyı atlar, hatayı koruruz.
type serviceStream struct{ v1.KadranService_DeployClient }

func (s serviceStream) Recv() (*v1.DeployResponse, error) {
	for {
		msg, err := s.KadranService_DeployClient.Recv()
		if err != nil || msg.GetOutput() == nil {
			return msg, err
		}
	}
}
