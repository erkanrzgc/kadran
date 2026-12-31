package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/githost"
	pb "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/preview"
	"github.com/erkanrzgc/kadran/internal/store"
)

var reservedPreview = regexp.MustCompile(`-pre[123]$`)

func previewProto(p store.Previews) *pb.AppPreviews {
	if p.Branches == "" {
		return nil
	}
	return &pb.AppPreviews{Branches: p.Branches, Domain: p.Domain, EnvKeys: slices.Sorted(maps.Keys(p.Env[0]))}
}

func previewChange(r *pb.UpdateAppRequest) bool {
	return r.Previews != nil || len(r.PreviewEnv)+len(r.UnsetPreviewEnv) > 0
}

func validatePreview(a store.App, p store.Previews, r *pb.UpdateAppRequest) error {
	_, recipe := catalog.FromSource(a.GitHost, a.GitOwner, a.GitRepo, catalog.GitBranch, a.DockerfilePath)
	if recipe || !githost.Supported(a.GitHost) || a.Image != "" {
		return errors.New("previews require a github.com or gitlab.com app outside the store")
	}
	if len(a.ID) > 27 {
		return errors.New("previews require an app name of at most 27 characters")
	}
	if len(p.Branches) > 255 || strings.ContainsAny(p.Branches, "\x00\n\r\t") {
		return errors.New("invalid preview branch pattern")
	}
	if _, err := path.Match(p.Branches, ""); err != nil {
		return fmt.Errorf("invalid preview branch pattern: %w", err)
	}
	if p.Domain == "" || len(p.Domain) > maxDomainLen-64 {
		return errors.New("provide a preview domain of at most 189 characters")
	}
	if err := validateDomain(p.Domain); err != nil {
		return fmt.Errorf("preview domain: %w", err)
	}
	if err := validateEnvRemove(r.PreviewEnv, r.UnsetPreviewEnv); err != nil {
		return err
	}
	env, err := envForValidation(store.PreviewID(a.ID, 0), p.Env[0], store.AppUpdate{Env: r.PreviewEnv, EnvRemove: r.UnsetPreviewEnv})
	if err != nil {
		return err
	}
	return validateEnv(env)
}

func (s *Server) previewSettings(ctx context.Context, a store.App, r *pb.UpdateAppRequest) (*store.Previews, error) {
	p := a.Previews
	if r.Previews != nil {
		p.Branches = r.Previews.Branches
		if r.Previews.Domain != "" {
			p.Domain = r.Previews.Domain
		}
	}
	if p.Branches == "" {
		if len(r.PreviewEnv)+len(r.UnsetPreviewEnv) > 0 || r.Previews.GetDomain() != "" {
			return nil, status.Error(codes.InvalidArgument, "enable previews before setting their environment or domain")
		}
		return &store.Previews{}, nil
	}
	if err := validatePreview(a, p, r); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if p.RepoID == 0 {
		git, err := s.gitAdmin()
		if err != nil {
			return nil, err
		}
		p.RepoID, err = git.RepositoryID(ctx, repoOf(a))
		if err != nil {
			return nil, fmt.Errorf("cannot enable previews: %w", err)
		}
		if p.RepoID <= 0 {
			return nil, status.Error(codes.Internal, msgGitBadData)
		}
	}
	for i := range p.Env {
		slot, err := s.store.GetApp(ctx, store.PreviewID(a.ID, i))
		if errors.Is(err, store.ErrAppNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if slot.PreviewOf != a.ID {
			return nil, status.Errorf(codes.AlreadyExists, "preview slot %s already in use", slot.ID)
		}
	}
	sealed, err := s.store.SealPreviews(a.ID, p, r.PreviewEnv, r.UnsetPreviewEnv)
	return &sealed, err
}

func (s *Server) PreviewLoop(auto *autodeploy.Loop) *preview.Loop {
	return &preview.Loop{DB: s.store, Git: s.git, Auto: auto, Acquire: s.acquireApp, Remove: s.removePreview,
		Deploy: func(ctx context.Context, id, sha string) error {
			outcome, err := s.deployLocked(ctx, id, deploySource{sha: sha}, audit.Actor{Origin: "preview"}, nil)
			// Derleyici çıktısı sır taşıyabilir. Ayrıntı sürümde kalır, günlüğe yazılmaz.
			if err != nil && outcome == autodeploy.BuildFailed {
				return nil
			}
			if err != nil {
				return fmt.Errorf("preview %s deploy ended: %s", id, outcome)
			}
			return nil
		}}
}

func (s *Server) deletePreviews(ctx context.Context, a store.App) error {
	if a.PreviewOf != "" || len(a.ID) > 27 {
		return nil
	}
	if a.Previews.Branches != "" {
		var err error
		a, err = s.store.UpdateApp(ctx, a.ID, store.AppUpdate{Previews: &store.Previews{}})
		if err != nil {
			return err
		}
	}
	return s.cleanPreviews(ctx, a)
}

func (s *Server) cleanPreviews(ctx context.Context, a store.App) error {
	var result error
	for i := range a.Previews.Env {
		if err := s.cleanSlot(ctx, a, i); err != nil {
			result = errors.Join(result, fmt.Errorf("could not clean preview %s: %w", store.PreviewID(a.ID, i), err))
		}
	}
	return result
}

func (s *Server) cleanSlot(ctx context.Context, a store.App, i int) error {
	id := store.PreviewID(a.ID, i)
	// Uyan yer için beklenmez. Kapatırken kilit şart: döngü o an yer açıyor olabilir.
	if a.Previews.Branches != "" {
		slot, err := s.store.GetApp(ctx, id)
		if errors.Is(err, store.ErrAppNotFound) || err == nil && preview.Keeps(a, slot, i) {
			return nil
		}
	}
	// Çağıran asıl uygulamanın kilidini tutuyor: süren bir önizleme derlemesi
	// onu bekletmez, kalanı döngü bitirir.
	wait, cancel := context.WithTimeout(ctx, preview.SlotWait)
	unlock, err := s.acquireApp(wait, id)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			return errors.New("it is being deployed; the settings are saved and Kadran cleans it up when the deploy ends")
		}
		return err
	}
	defer unlock()
	slot, err := s.store.GetApp(ctx, id)
	if errors.Is(err, store.ErrAppNotFound) {
		return nil
	}
	if err != nil || slot.PreviewOf != a.ID {
		return err
	}
	if preview.Keeps(a, slot, i) {
		return nil
	}
	return s.removePreview(ctx, slot)
}

func (s *Server) removePreview(ctx context.Context, a store.App) error {
	if a.PreviewOf == "" || !reservedPreview.MatchString(a.ID) {
		return errors.New("refusing to remove a regular app")
	}
	services, err := s.attachedServices(ctx, a.ID)
	if err != nil {
		return err
	}
	live, err := s.checkDeletable(ctx, a.ID, true, services, false)
	if err != nil {
		return err
	}
	if live != "" {
		if err := s.takeOffline(ctx, a); err != nil {
			return err
		}
	}
	if _, err := s.removeContainers(ctx, a.ID); err != nil {
		return err
	}
	if _, err := s.store.DeleteApp(ctx, a.ID); err != nil {
		return err
	}
	if s.alarms != nil {
		s.alarms.Clear(ctx, alarm.KindHealExhausted+":"+a.ID)
		s.alarms.Clear(ctx, alarm.KindAppCrashing+":"+a.ID)
	}
	return s.completedAs(ctx, audit.Actor{Origin: "preview"}, "app.delete", appTarget(a.ID), map[string]string{"parent": a.PreviewOf}, nil)
}
