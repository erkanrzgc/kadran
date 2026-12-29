package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"

	"github.com/erkanrzgc/kadran/internal/appdb"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

var partNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,15}$`)

func validateParts(spec *v1.AppSpec) error {
	items := spec.GetParts().GetItems()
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
	return nil
}

func validatePart(p *v1.AppPart, volumes map[string]bool) error {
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
		l := p.GetLimits()
		out = append(out, store.AppPart{Name: p.GetName(), DockerfilePath: p.GetDockerfilePath(), Port: p.GetPort(),
			MemoryBytes: l.GetMemoryBytes(), CPUMillis: l.GetCpuMillis(), BlkioWeight: l.GetBlkioWeight(),
			Env: maps.Clone(p.GetEnv()), Volumes: volumesFromProto(p.GetVolumes())})
	}
	return out
}

func partsToProto(in []store.AppPart) *v1.AppParts {
	out := &v1.AppParts{}
	for _, p := range in {
		out.Items = append(out.Items, &v1.AppPart{Name: p.Name, DockerfilePath: p.DockerfilePath, Port: p.Port,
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
		if err != nil {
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
