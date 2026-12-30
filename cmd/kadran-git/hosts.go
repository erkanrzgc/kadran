package main

import (
	"context"
	"io"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/github"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// repoHost, bir sitedeki depoları okuyan yüzdür (K-215).
type repoHost interface {
	ValidRepoRef(owner, repo string) bool
	ResolveBranch(ctx context.Context, owner, repo, branch string) (string, error)
	ListBranches(ctx context.Context, owner, repo string) (*kadranv1.ListBranchesResponse, error)
	RepositoryID(ctx context.Context, owner, repo string) (int64, error)
	Decide(ctx context.Context, owner, repo string) (github.Decision, error)
	Tarball(ctx context.Context, owner, repo, sha string) (io.ReadCloser, error)
	BuildArchive(ctx context.Context, owner, repo, sha string) (io.ReadCloser, error)
}

type githubHost struct{ *github.Service }

func (githubHost) ValidRepoRef(owner, repo string) bool { return github.ValidRepoRef(owner, repo) }

func (b broker) host(name string) repoHost {
	switch name {
	case githost.GitHub:
		return githubHost{b.Service}
	case githost.GitLab:
		return b.gitlab
	}
	return nil
}

func (b broker) GitLabStatus() *kadranv1.GitLabConnection { return b.gitlab.Status() }

// source, doğrulanmış bir depo adı; sha yalnız commitOf'tan gelirse doludur.
type source struct {
	at               repoHost
	name             string
	owner, repo, sha string
}

// key, kaynağın harf ayrımsız kimliği. Site de içindedir: iki sitedeki aynı ad
// ayrı iki depodur.
func (s source) key() string {
	return strings.ToLower(s.name+"/"+s.owner+"/"+s.repo) + "@" + s.sha
}

type repoRequest interface {
	GetHost() string
	GetOwner() string
	GetRepo() string
}

// hostName: site göndermeyen istek github.com içindir (git.proto).
func hostName(req repoRequest) string {
	if h := req.GetHost(); h != "" {
		return h
	}
	return githost.GitHub
}

func (a *adminServer) source(req repoRequest) (source, error) {
	return sourceOf(a.svc.host(hostName(req)), req)
}

func sourceOf(at repoHost, req repoRequest) (source, error) {
	if at == nil || !at.ValidRepoRef(req.GetOwner(), req.GetRepo()) {
		return source{}, status.Error(codes.InvalidArgument, "invalid repository reference")
	}
	return source{at: at, name: hostName(req), owner: req.GetOwner(), repo: req.GetRepo()}, nil
}

func commitOf(at repoHost, req interface {
	repoRequest
	GetCommitSha() string
}) (source, error) {
	src, err := sourceOf(at, req)
	if err != nil {
		return source{}, err
	}
	if src.sha = req.GetCommitSha(); !github.ValidSHA(src.sha) {
		return source{}, status.Error(codes.InvalidArgument, "invalid repository reference")
	}
	return src, nil
}

func (a *adminServer) GetGitLabConnection(context.Context, *kadranv1.GetGitLabConnectionRequest) (*kadranv1.GetGitLabConnectionResponse, error) {
	return &kadranv1.GetGitLabConnectionResponse{Connection: a.svc.GitLabStatus()}, nil
}
