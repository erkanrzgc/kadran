package api

import (
	"context"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/erkanrzgc/kadran/internal/alarm"
	"github.com/erkanrzgc/kadran/internal/audit"
	"github.com/erkanrzgc/kadran/internal/autodeploy"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
)

func (s *Server) AutoDeployLoop() *autodeploy.Loop {
	return &autodeploy.Loop{
		DB: s.store, Git: s.git, Alarms: s.alarms,
		Acquire: s.acquireApp, Serial: &s.autoSerial,
		Deploy: func(ctx context.Context, id, sha string) (autodeploy.Outcome, error) {
			return s.deployLocked(ctx, id, deploySource{sha: sha}, audit.Actor{Origin: "auto-deploy"}, nil)
		},
	}
}

func (s *Server) clearAutoAlarm(ctx context.Context, id string) {
	if s.alarms != nil {
		finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), sealTimeout)
		defer cancel()
		s.alarms.Clear(finish, alarm.KindAutoDeployFailed+":"+id)
	}
}

func (s *Server) SetAutoDeploy(ctx context.Context, req *kadranv1.SetAutoDeployRequest) (*kadranv1.SetAutoDeployResponse, error) {
	const action = "app.auto_deploy"
	id := req.GetAppId()
	params := map[string]string{"enabled": strconv.FormatBool(req.GetEnabled())}
	unlock, err := s.acquireApp(ctx, id)
	if err != nil {
		return nil, s.completed(ctx, action, appTarget(id), params, err)
	}
	defer unlock()
	app, err := s.store.GetApp(ctx, id)
	if err == nil {
		params["branch"] = app.GitBranch
		err = s.setAutoLocked(ctx, app, req.GetEnabled())
	}
	if err := s.completed(ctx, action, appTarget(id), params, err); err != nil {
		return nil, appError(err)
	}
	a, err := s.store.AutoDeploy(ctx, id)
	if err != nil {
		return nil, appError(err)
	}
	return &kadranv1.SetAutoDeployResponse{AutoDeploy: autoProto(a)}, nil
}

func (s *Server) setAutoLocked(ctx context.Context, app store.App, enabled bool) error {
	if app.PreviewOf != "" {
		return status.Error(codes.FailedPrecondition, "a preview follows its branch automatically")
	}
	if !enabled {
		if err := s.store.DisableAutoDeploy(ctx, app.ID); err != nil {
			return err
		}
		s.clearAutoAlarm(ctx, app.ID)
		return nil
	}
	if !githost.Supported(app.GitHost) || app.Image != "" {
		return status.Error(codes.FailedPrecondition, "auto-deploy requires a github.com or gitlab.com app")
	}
	git, err := s.gitAdmin()
	if err != nil {
		return err
	}
	// GitLab'da herkese açık depo bağlantısız da okunur; özel depoda bağlantı
	// eksikse aşağıdaki dal sorgusu bunu söyler.
	if app.GitHost == githost.GitHub {
		conn, err := git.Status(ctx)
		if err != nil {
			return err
		}
		if conn.GetState() != kadranv1.GitHubConnection_STATE_CONNECTED || conn.GetReconnectRequired() {
			return status.Error(codes.FailedPrecondition, "connect GitHub before enabling auto-deploy")
		}
	}
	if !github.ValidBranch(app.GitBranch) {
		return status.Error(codes.InvalidArgument, "invalid branch name")
	}
	sha, err := git.ResolveBranch(ctx, repoOf(app), "heads/"+app.GitBranch)
	if err != nil {
		return err
	}
	if !github.ValidSHA(sha) {
		return status.Error(codes.Internal, msgGitBadData)
	}
	repoID, err := git.RepositoryID(ctx, repoOf(app))
	if err != nil {
		return err
	}
	if repoID <= 0 {
		return status.Error(codes.Internal, msgGitBadData)
	}
	return s.store.EnableAutoDeploy(ctx, app.ID, app.GitBranch, sha, repoID)
}

func autoProto(a store.AutoDeploy) *kadranv1.AutoDeploy {
	out := &kadranv1.AutoDeploy{Enabled: a.Enabled, Branch: a.Branch, Paused: a.Paused(), SeenSha: a.SeenSHA,
		AttemptSha: a.AttemptSHA, ReleaseId: a.ReleaseID, Outcome: a.Outcome, Detail: a.Detail, CheckError: a.CheckError}
	if a.CheckedAt != 0 {
		out.CheckedAt = timestamppb.New(time.Unix(0, a.CheckedAt))
	}
	if a.AttemptedAt != 0 {
		out.AttemptedAt = timestamppb.New(time.Unix(0, a.AttemptedAt))
	}
	return out
}

func (s *Server) appWithAuto(ctx context.Context, app store.App) (*kadranv1.App, error) {
	a, err := s.store.AutoDeploy(ctx, app.ID)
	if err != nil {
		return nil, appError(err)
	}
	out := appToProto(app)
	out.AutoDeploy = autoProto(a)
	return out, nil
}
