package main

import (
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/github"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// maxStagedBuilds, bellekte tutulan Dockerfile sayısı. kadrand her derlemeden
// hemen önce yeniden hazırlatır.
const maxStagedBuilds = 32

type stagedBuild struct{ source, path, file string }

// buildStore, Kadran'ın yazdığı Dockerfile'lar (K-209). Yalnız bellekte.
type buildStore struct {
	mu     sync.Mutex
	builds []stagedBuild // en eskisi başta
}

func buildSource(owner, repo, sha string) string {
	return strings.ToLower(owner+"/"+repo) + "@" + sha
}

func (s *buildStore) stage(owner, repo, sha string, plan autobuild.Plan) {
	b := stagedBuild{buildSource(owner, repo, sha), plan.Path(), plan.Dockerfile}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.builds = append(slices.DeleteFunc(s.builds, func(o stagedBuild) bool { return o == b }), b)
	if len(s.builds) > maxStagedBuilds {
		s.builds = slices.Delete(s.builds, 0, 1)
	}
}

// staged, bu commit için hazırlanmış dosyaları verir; yoksa nil. Aynı commit'i
// ayrı ayarlarla derleyen uygulamaların dosyaları yan yana durur.
func (s *buildStore) staged(owner, repo, sha string) map[string]string {
	source := buildSource(owner, repo, sha)
	s.mu.Lock()
	defer s.mu.Unlock()
	var files map[string]string
	for _, b := range s.builds {
		if b.source != source {
			continue
		}
		if files == nil {
			files = map[string]string{}
		}
		files[b.path] = b.file
	}
	return files
}

// StageBuild, arşivi indirip türünü tanır. Arşiv saklanmaz: derlemede yeniden
// iner, commit özeti aynı içeriği garanti eder.
func (a *adminServer) StageBuild(ctx context.Context, req *kadranv1.StageBuildRequest) (*kadranv1.StageBuildResponse, error) {
	owner, repo, sha := req.GetOwner(), req.GetRepo(), req.GetCommitSha()
	if !github.ValidRepoRef(owner, repo) || !github.ValidSHA(sha) {
		return nil, status.Error(codes.InvalidArgument, "invalid repository reference")
	}
	opts := autobuild.Options{Kind: req.GetKind(), Start: req.GetStart(), Port: req.GetPort(), BuildArgs: req.GetBuildArgs()}
	if err := opts.Validate(); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid build settings")
	}
	plan, err := a.plan(ctx, owner, repo, sha, opts)
	var p autobuild.Problem
	switch {
	case errors.As(err, &p):
		return &kadranv1.StageBuildResponse{Problem: p.Code, ProblemPaths: validPaths(p.Paths)}, nil
	case err != nil:
		return nil, statusFor(err)
	}
	if plan.Dockerfile != "" {
		a.svc.stage(owner, repo, sha, plan)
	}
	return &kadranv1.StageBuildResponse{Kind: plan.Kind, Start: plan.Start, DockerfilePath: plan.Path()}, nil
}

func (a *adminServer) plan(ctx context.Context, owner, repo, sha string, opts autobuild.Options) (autobuild.Plan, error) {
	body, err := a.svc.BuildArchive(ctx, owner, repo, sha)
	if err != nil {
		return autobuild.Plan{}, err
	}
	defer func() { _ = body.Close() }()
	return autobuild.Read(body, autobuild.DefaultLimits, opts)
}

// validPaths, tar'dan gelen adı protobuf'un taşıyabileceği metne çevirir.
func validPaths(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, strings.ToValidUTF8(p, "?"))
	}
	return out
}

// sendBuild, arşivi hazırlanmış Dockerfile'larla verir. Karar önce gider:
// arşiv açılamazsa derleme burada düşer, Docker depoyu kendisi aramaz.
func (f *fetchServer) sendBuild(stream kadranv1.GitFetchService_FetchArchiveServer, owner, repo, sha string, files map[string]string) error {
	ctx := stream.Context()
	if err := stream.Send(decisionMsg(kadranv1.FetchArchiveResponse_DECISION_ARCHIVE)); err != nil {
		return statusFor(sendErr(ctx))
	}
	body, err := f.svc.BuildArchive(ctx, owner, repo, sha)
	if err != nil {
		return statusFor(err)
	}
	defer func() { _ = body.Close() }()
	pr, pw := io.Pipe()
	defer func() { _ = pr.Close() }()
	go func() { pw.CloseWithError(autobuild.Inject(pw, body, autobuild.DefaultLimits, maps.Clone(files))) }()
	return streamBody(stream, pr)
}
