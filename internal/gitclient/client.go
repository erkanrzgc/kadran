// Package gitclient, kadrand'in kadran-git yonetim soketine (admin.sock)
// baglanmasini saglar (GitHub K-167, GitLab K-215).
//
// kadran-git'in dondurdugu durum METNI asla iletilmez: yalniz gRPC kodu
// okunur ve metin kadrand'in kendi tablosundan gelir. Boylece kadran-git
// tarafindaki bir hata metni, oraya sizmis olabilecek her seyle birlikte
// kullaniciya ya da denetim kaydina ulasamaz.
package gitclient

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/autobuild"
	"github.com/erkanrzgc/kadran/internal/githost"
	"github.com/erkanrzgc/kadran/internal/imageref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// Cagri basina sure sinirlari.
const (
	shortTimeout   = 15 * time.Second
	resolveTimeout = 30 * time.Second
	// stageTimeout, arsivin indirilmesini kapsar (kadran-git kendi istegini 2 dk ile sinirlar).
	stageTimeout = 3 * time.Minute
)

// MsgNotRunning, kadran-git'e ulasilamadiginda donen sabit metindir.
const MsgNotRunning = "the kadran-git service is not running"

// requestFailed, kadran-git calisirken sitenin istegi geri cevirdigini soyler
// (kadran-git'in genel hata kodu Unknown).
func requestFailed(host string) string { return githost.Label(host) + " request failed, retry later" }

// Client, kadran-git yonetim soketine bagli bir gRPC istemcisidir.
type Client struct {
	conn *grpc.ClientConn
	rpc  kadranv1.GitAdminServiceClient
}

// Dial, yonetim soketine baglanir. Baglanti tembeldir: soket yoksa bile
// kadrand baslar, ilk cagri FailedPrecondition doner.
//
// Soketin erisimi soketin grubuyla degil, kadran-git in uid tabanli
// peercred politikasiyla (yalniz kadran uid i) zorlanir. Kurulumdaki
// "kadran, kadran-git grubunda degil" denetimi bunu destekler.
func Dial(socketPath string) (*Client, error) {
	conn, err := grpc.NewClient("unix:"+socketPath,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		// Varsayilan geri cekilme 120 sn ye cikar: kadran-git kalktiktan sonra
		// iki dakika "calismiyor" denirdi. Kisa tavan hizli toparlar.
		grpc.WithConnectParams(grpc.ConnectParams{
			Backoff: backoff.Config{
				BaseDelay: 500 * time.Millisecond, Multiplier: 1.6, Jitter: 0.2, MaxDelay: 5 * time.Second,
			},
			MinConnectTimeout: 5 * time.Second,
		}))
	if err != nil {
		return nil, fmt.Errorf("could not set up the kadran-git client: %w", err)
	}
	return &Client{conn: conn, rpc: kadranv1.NewGitAdminServiceClient(conn)}, nil
}

// Close, baglantiyi kapatir.
func (c *Client) Close() error { return c.conn.Close() }

// StartDeviceFlow, cihaz akisini baslatir.
func (c *Client) StartDeviceFlow(ctx context.Context) (*kadranv1.GitHubUserCodePrompt, error) {
	ctx, cancel := context.WithTimeout(ctx, shortTimeout)
	defer cancel()
	resp, err := c.rpc.StartDeviceFlow(ctx, &kadranv1.StartDeviceFlowRequest{})
	if err != nil {
		return nil, mapError(err, githost.GitHub)
	}
	return resp.GetPrompt(), nil
}

// Status, baglanti durumunu okur.
func (c *Client) Status(ctx context.Context) (*kadranv1.GitHubConnection, error) {
	ctx, cancel := context.WithTimeout(ctx, shortTimeout)
	defer cancel()
	resp, err := c.rpc.GetGitStatus(ctx, &kadranv1.GetGitStatusRequest{})
	if err != nil {
		return nil, mapError(err, githost.GitHub)
	}
	return resp.GetConnection(), nil
}

// Disconnect, baglantiyi koparir.
func (c *Client) Disconnect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, shortTimeout)
	defer cancel()
	if _, err := c.rpc.DisconnectGit(ctx, &kadranv1.DisconnectGitRequest{}); err != nil {
		return mapError(err, githost.GitHub)
	}
	return nil
}

// ResolveBranch, dali commit karmasina cevirir.
func (c *Client) ResolveBranch(ctx context.Context, repo githost.Repo, branch string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	resp, err := c.rpc.ResolveBranch(ctx, &kadranv1.ResolveBranchRequest{
		Host: repo.Host, Owner: repo.Owner, Repo: repo.Name, Branch: branch,
	})
	if err != nil {
		return "", mapError(err, repo.Host)
	}
	return resp.GetCommitSha(), nil
}

// RepositoryID, adin su anda gosterdigi deponun kimligini okur.
func (c *Client) RepositoryID(ctx context.Context, repo githost.Repo) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	resp, err := c.rpc.GetRepositoryID(ctx, &kadranv1.GetRepositoryIDRequest{Host: repo.Host, Owner: repo.Owner, Repo: repo.Name})
	if err != nil {
		return 0, mapError(err, repo.Host)
	}
	if resp.GetRepositoryId() <= 0 {
		return 0, status.Error(codes.Internal, "invalid repository ID")
	}
	return resp.GetRepositoryId(), nil
}

// StageImage, imajdan kurulan uygulamanin kaynagini hazirlatir (K-200).
func (c *Client) StageImage(ctx context.Context, src imageref.Source) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, shortTimeout)
	defer cancel()
	resp, err := c.rpc.StageImage(ctx, &kadranv1.StageImageRequest{Name: src.Name, Digest: src.Digest, User: src.User})
	if err != nil {
		return "", mapError(err, githost.GitHub)
	}
	return resp.GetCommitSha(), nil
}

// StageBuild, Dockerfile'i olmayan deponun derlemesini hazirlatir (K-209).
// Hazirlanamayan depo icin hata autobuild.Problem'dir.
func (c *Client) StageBuild(ctx context.Context, repo githost.Repo, sha string, opts autobuild.Options) (autobuild.Staged, error) {
	ctx, cancel := context.WithTimeout(ctx, stageTimeout)
	defer cancel()
	resp, err := c.rpc.StageBuild(ctx, &kadranv1.StageBuildRequest{
		Host: repo.Host, Owner: repo.Owner, Repo: repo.Name, CommitSha: sha,
		Kind: opts.Kind, Start: opts.Start, Port: opts.Port, BuildArgs: opts.BuildArgs,
	})
	if err != nil {
		return autobuild.Staged{}, mapError(err, repo.Host)
	}
	if resp.GetProblem() != "" {
		return autobuild.Staged{}, autobuild.Problem{Code: resp.GetProblem(), Paths: resp.GetProblemPaths()}
	}
	return autobuild.Staged{Kind: resp.GetKind(), Start: resp.GetStart(), Path: resp.GetDockerfilePath()}, nil
}

func msgNotFound(host string) string {
	if host == githost.GitLab {
		// GitLab, anahtarin gormedigi projeye de "yok" der.
		return "repository or branch not found on GitLab (renamed or moved, or not among the projects your token covers)"
	}
	return "repository or branch not found (renamed or moved on GitHub? update the app's repository URL)"
}

func msgNoAccess(host string) string {
	if host == githost.GitLab {
		return "the GitLab token lacks a permission for this repository: it needs Read for Project, Branch and Repository"
	}
	return "the GitHub app lacks access to this repository"
}

// GitLabStatus, GitLab baglantisinin durumunu okur (K-215).
func (c *Client) GitLabStatus(ctx context.Context) (*kadranv1.GitLabConnection, error) {
	ctx, cancel := context.WithTimeout(ctx, shortTimeout)
	defer cancel()
	resp, err := c.rpc.GetGitLabConnection(ctx, &kadranv1.GetGitLabConnectionRequest{})
	if err != nil {
		return nil, mapError(err, githost.GitLab)
	}
	return resp.GetConnection(), nil
}

// mapError, kadran-git hatasini kadrand'in KENDI sabit metniyle eslar.
// Gelen durum mesajina hic bakilmaz.
//
// Unavailable yalniz gercek arama ya da tasima hatasidir (gRPC'nin kendi
// kodu): "calismiyor". kadran-git'in genel hatasi Unknown gelir ve
// "calismiyor" DEGILDIR; yeniden denenebilir bir Unavailable'a cevrilir.
func mapError(err error, host string) error {
	st, ok := status.FromError(err)
	if !ok {
		return status.Error(codes.FailedPrecondition, MsgNotRunning)
	}
	switch st.Code() {
	case codes.Unavailable:
		return status.Error(codes.FailedPrecondition, MsgNotRunning)
	case codes.DeadlineExceeded:
		return status.Error(codes.Unavailable, "the kadran-git service did not answer")
	case codes.Unimplemented:
		return status.Error(codes.FailedPrecondition, "kadran-git is older than kadrand: upgrade the server")
	case codes.NotFound:
		return status.Error(codes.NotFound, msgNotFound(host))
	case codes.PermissionDenied:
		return status.Error(codes.PermissionDenied, msgNoAccess(host))
	case codes.FailedPrecondition:
		return status.Error(codes.FailedPrecondition, githost.Label(host)+" connection needs attention: run "+githost.StatusCommand(host))
	case codes.ResourceExhausted:
		limited := status.New(codes.ResourceExhausted, githost.Label(host)+" rate limit reached, retry later")
		for _, detail := range st.Details() {
			if info, ok := detail.(*errdetails.RetryInfo); ok && info.GetRetryDelay().IsValid() {
				if timed, e := limited.WithDetails(&errdetails.RetryInfo{RetryDelay: info.GetRetryDelay()}); e == nil {
					return timed.Err()
				}
			}
		}
		return limited.Err()
	case codes.InvalidArgument:
		return status.Error(codes.InvalidArgument, "invalid repository or branch name")
	case codes.Canceled:
		return status.Error(codes.Canceled, "the request was canceled")
	case codes.Unknown:
		return status.Error(codes.Unavailable, requestFailed(host))
	default:
		return status.Error(codes.Internal, "kadran-git failed")
	}
}

// ListBranches, deponun dallarini ve uclarini okur.
func (c *Client) ListBranches(ctx context.Context, repo githost.Repo) (*kadranv1.ListBranchesResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	page, err := c.rpc.ListBranches(ctx, &kadranv1.ListBranchesRequest{Host: repo.Host, Owner: repo.Owner, Repo: repo.Name})
	if err != nil {
		return nil, mapError(err, repo.Host)
	}
	return page, nil
}
