package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/erkanrzgc/kadran/internal/appdb"
	"github.com/erkanrzgc/kadran/internal/imageref"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

var partNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)

var errReservedPart = errors.New("part names starting with kadran- are reserved")

func reservedPart(name string) bool { return strings.HasPrefix(name, "kadran-") }

func validateParts(spec *v1.AppSpec) error {
	items := spec.GetParts().GetItems()
	if spec.GetDailyBackup() {
		if len(spec.GetVolumes()) >= maxVolumes {
			return errors.New("daily backups need a free mount: at most 15 app volumes")
		}
		for _, p := range items {
			if len(p.GetVolumes()) >= maxVolumes {
				return errors.New("daily backups allow at most 15 volumes per part")
			}
		}
	}
	if len(items) > 8 {
		return errors.New("at most 8 parts are allowed")
	}
	names, volumes := map[string]bool{}, map[string]bool{}
	for _, v := range spec.GetVolumes() {
		volumes[v.GetName()] = true
	}
	for _, p := range items {
		name := p.GetName()
		if !partNamePattern.MatchString(name) || name == appdb.ReleaseID || name == appdb.RedisReleaseID || names[name] {
			return errors.New("invalid, reserved or duplicate part name")
		}
		names[name] = true
		if err := validatePart(p, volumes); err != nil {
			return fmt.Errorf("part %s: %w", name, err)
		}
	}
	// Eski adlara yalnız güncellemede izin verilir. Diğer hataları gölgeleme.
	for name := range names {
		if reservedPart(name) {
			return errReservedPart
		}
	}
	return nil
}

func validatePart(p *v1.AppPart, volumes map[string]bool) error {
	if src := p.Source; src != nil {
		if !pathSegPattern.MatchString(src.GitOwner) || !pathSegPattern.MatchString(src.GitRepo) || src.GitOwner == imageref.Owner {
			return errors.New("invalid part repository")
		}
		if err := validateCommitSHA(src.CommitSha); err != nil {
			return err
		}
	}
	if p.Port == 0 || p.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if p.DockerfilePath == ".." {
		return errors.New("invalid Dockerfile path")
	}
	if err := validateDockerfilePath(p.DockerfilePath); err != nil {
		return err
	}
	if err := validateLimits(p.Limits); err != nil {
		return err
	}
	if p.Limits.MemoryBytes < 6<<20 || p.Limits.MemoryBytes > 1<<40 || p.Limits.CpuMillis < 10 || p.Limits.CpuMillis > 64000 {
		return errors.New("part limits must be 6 MiB to 1 TiB and 10 to 64000 millicpu")
	}
	if err := validateEnv(p.Env); err != nil {
		return err
	}
	if err := validateVolumes(p.Volumes); err != nil {
		return err
	}
	if err := validateNewVolumeNames(p.Volumes); err != nil {
		return err
	}
	for _, v := range p.Volumes {
		name := p.Name + "-" + v.Name
		if !volumeNamePat.MatchString(name) || appdb.ReservedVolume(name) || volumes[name] {
			return fmt.Errorf("invalid, reserved or duplicate volume %q", name)
		}
		volumes[name] = true
	}
	return nil
}

func partsFromProto(in *v1.AppParts) []store.AppPart {
	var out []store.AppPart
	for _, p := range in.GetItems() {
		out = append(out, partFromProto(p))
	}
	return out
}

func partFromProto(p *v1.AppPart) store.AppPart {
	l := p.GetLimits()
	var source *store.PartSource
	if src := p.GetSource(); src != nil {
		source = &store.PartSource{GitOwner: src.GitOwner, GitRepo: src.GitRepo, CommitSHA: src.CommitSha}
	}
	return store.AppPart{Source: source, Name: p.GetName(), DockerfilePath: p.GetDockerfilePath(), Port: p.GetPort(),
		MemoryBytes: l.GetMemoryBytes(), CPUMillis: l.GetCpuMillis(), BlkioWeight: l.GetBlkioWeight(),
		Env: maps.Clone(p.GetEnv()), Volumes: volumesFromProto(p.GetVolumes())}
}

func partsToProto(in []store.AppPart) *v1.AppParts {
	out := &v1.AppParts{}
	for _, p := range in {
		var source *v1.AppPartSource
		if src := p.Source; src != nil {
			source = &v1.AppPartSource{GitOwner: src.GitOwner, GitRepo: src.GitRepo, CommitSha: src.CommitSHA}
		}
		out.Items = append(out.Items, &v1.AppPart{Source: source, Name: p.Name, DockerfilePath: p.DockerfilePath, Port: p.Port,
			Limits: &v1.ResourceLimits{MemoryBytes: p.MemoryBytes, CpuMillis: p.CPUMillis, BlkioWeight: p.BlkioWeight},
			Env:    envNamesOnly(p.Env), Volumes: volumesToProto(p.Volumes)})
	}
	return out
}

func (s *Server) partStatus(ctx context.Context, app store.App) []*v1.AppPartStatus {
	if len(app.Parts) == 0 {
		return nil
	}
	reps, err := s.exec.ListParts(ctx, app.ID)
	var out []*v1.AppPartStatus
	for _, p := range app.Parts {
		st := &v1.AppPartStatus{Name: p.Name, Detail: "not running"}
		if app.AsleepSince != 0 {
			st.Detail = "Sleeping"
		} else if err != nil {
			st.Detail = "status unavailable"
		} else {
			for _, r := range reps {
				if r.ReleaseID == appdb.PartPrefix+p.Name && r.Running() && r.Index == app.PartStates[p.Name].Index {
					st.Running = true
					st.Detail = ""
					break
				}
			}
		}
		out = append(out, st)
	}
	return out
}

// Uygulama kilidi altında, birleştirilmiş tanımın göremediği çakışmaları yakalar.
func (s *Server) checkPartChange(ctx context.Context, app store.App, u store.AppUpdate) error {
	if u.RemovePart != "" {
		if u.AddPart != nil {
			return errors.New("add and remove parts separately")
		}
		if !slices.ContainsFunc(app.Parts, func(p store.AppPart) bool { return p.Name == u.RemovePart }) {
			return errors.New("part not found")
		}
	}
	p := u.AddPart
	if p == nil {
		return nil
	}
	if reservedPart(p.Name) {
		return errReservedPart
	}
	if _, ok := app.PartStates[p.Name]; ok {
		return fmt.Errorf("part %s already has a container; deploy any pending removal first", p.Name)
	}
	for key := range u.Env {
		if _, ok := app.Env[key]; ok {
			return fmt.Errorf("environment variable %s already exists", key)
		}
	}
	if p.Source == nil {
		return nil
	}
	md, _ := metadata.FromIncomingContext(ctx)
	if single(md, "kadran-reuse-data") == p.Name {
		return nil
	}
	for _, name := range p.VolumeNames() {
		used, err := s.store.VolumeUsed(ctx, app.ID, name)
		if err != nil {
			return fmt.Errorf("could not check previous service data: %w", err)
		}
		if used {
			return fmt.Errorf("volume %s may contain data; use kadran service add -reuse-data %s %s with the original password", name, app.ID, p.Name)
		}
	}
	return nil
}

// Önceki dağıtımın veritabanı kapanmadan aynı diske ikinci bir yazıcı başlatma.
func validateRetiredVolumes(app store.App) error {
	names := app.VolumeNames()
	for _, state := range app.PartStates {
		for _, name := range state.RetiredVolumes {
			if slices.Contains(names, name) {
				return fmt.Errorf("volume %s is in use; deploy the pending removal first", name)
			}
		}
	}
	return nil
}

// Eski sunucu add_part alanını atlayıp yalnız env yazabilir. İstemci
// değişiklikten önce desteği salt okunur GetApp çağrısında doğrular.
func advertiseServices(ctx context.Context) error {
	if grpc.ServerTransportStreamFromContext(ctx) == nil {
		return nil
	}
	return grpc.SetHeader(ctx, metadata.Pairs("kadran-services", "1"))
}
