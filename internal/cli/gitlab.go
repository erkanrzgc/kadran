package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// ── `kadran gitlab`: özel GitLab depoları (K-215) ─────────────────────
//
// GitLab'ın cihaz koduyla girişi hesabın bütün projelerini açıyor; kullanıcı
// bunun yerine yalnız seçtiği projeleri okuyan bir anahtar oluşturur. Anahtar
// `notify` gibi yönetici bağlantısından gider ve yalnız gizli istemde sorulur.

const gitlabUsage = "usage:\n" +
	"  kadran gitlab connect    [-sudo] root@server\n" +
	"  kadran gitlab status     [target]\n" +
	"  kadran gitlab disconnect [-sudo] root@server"

const gitlabTokenPage = "https://gitlab.com/-/user_settings/personal_access_tokens" //nolint:gosec // G101: sayfa adresi, anahtar değil

const gitlabTokenSteps = "On GitLab, create a fine-grained token for the projects Kadran may build:\n" +
	"  " + gitlabTokenPage + "\n" +
	"  scope:        only the projects you choose\n" +
	"  permissions:  Project: Read, Branch: Read, Repository: Read"

// gitlabTimeout: ssh girişi, servisin açılışı ve GitLab'a tek soru.
const gitlabTimeout = time.Minute

// gitlabConnector, sunucudaki GitLab anahtarı; testler sahtesini koyuyor.
type gitlabConnector interface {
	Connect(ctx context.Context, opts bootstrap.KeyOptions, token string) (expires string, err error)
	Disconnect(ctx context.Context, opts bootstrap.KeyOptions) error
}

type realGitLab struct{}

func (realGitLab) Connect(ctx context.Context, o bootstrap.KeyOptions, token string) (string, error) {
	return bootstrap.ConnectGitLab(ctx, o, token)
}

func (realGitLab) Disconnect(ctx context.Context, o bootstrap.KeyOptions) error {
	return bootstrap.DisconnectGitLab(ctx, o)
}

func (c *cli) gitlabConnector() gitlabConnector {
	if c.gitlab != nil {
		return c.gitlab
	}
	return realGitLab{}
}

func (c *cli) runGitLab(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", gitlabUsage)
	}
	switch args[0] {
	case "connect":
		return c.runGitLabAdmin(ctx, "connect", args[1:], c.gitlabConnect)
	case "status":
		return c.runGitHubWith(ctx, "gitlab status", args[1:], c.gitlabStatus)
	case "disconnect":
		return c.runGitLabAdmin(ctx, "disconnect", args[1:], c.gitlabDisconnect)
	default:
		return c.usageError("unknown gitlab subcommand %q — connect, status or disconnect", args[0])
	}
}

func (c *cli) gitlabAdminFlags(verb string) (*flag.FlagSet, *bool) {
	fs := c.newFlagSet("gitlab " + verb)
	return fs, sudoFlag(fs)
}

// runGitLabAdmin, anahtarı değiştiren iki komutun ortak kısmı.
func (c *cli) runGitLabAdmin(ctx context.Context, verb string, args []string, run func(context.Context, bootstrap.KeyOptions) error) int {
	fs, sudo := c.gitlabAdminFlags(verb)
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", gitlabUsage)
	}
	if err := c.checkServerTarget(fs.Arg(0)); err != nil {
		return c.fail(err)
	}
	opts, err := rootTarget("gitlab "+verb, fs.Arg(0), *sudo, c.gitlab != nil || c.command != nil)
	if err != nil {
		return c.fail(err)
	}
	opts.Command = c.command
	if err := run(ctx, opts); err != nil {
		return c.fail(err)
	}
	return ExitOK
}

func (c *cli) gitlabConnect(ctx context.Context, opts bootstrap.KeyOptions) error {
	fmt.Fprintln(c.stderr, gitlabTokenSteps)
	token, err := c.promptSecret("GitLab token")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, gitlabTimeout)
	defer cancel()
	expires, err := c.gitlabConnector().Connect(ctx, opts, token)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "GitLab is connected. Kadran can now build the projects this token covers (gitlab.com/owner/project).")
	if expires == "" {
		fmt.Fprintln(c.stdout, "GitLab did not say when the token expires: note the date you chose, and run this again with a new token before then.")
		return nil
	}
	fmt.Fprintf(c.stdout, "The token expires on %s: run this again with a new one before then.\n", expires)
	return nil
}

func (c *cli) gitlabDisconnect(ctx context.Context, opts bootstrap.KeyOptions) error {
	ctx, cancel := context.WithTimeout(ctx, gitlabTimeout)
	defer cancel()
	if err := c.gitlabConnector().Disconnect(ctx, opts); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "Disconnected. The token was deleted on the server.")
	fmt.Fprintf(c.stdout, "It still works on GitLab until you revoke it: %s\n", gitlabTokenPage)
	return nil
}

func (c *cli) gitlabStatus(ctx context.Context, rpc kadranv1.KadranServiceClient) int {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	resp, err := rpc.GetGitLabStatus(ctx, &kadranv1.GetGitLabStatusRequest{})
	switch {
	case status.Code(err) == codes.Unimplemented:
		return c.fail(errors.New("this server does not support GitLab connect: upgrade the server"))
	case err != nil:
		return c.githubFail("could not get the GitLab status", err)
	}
	conn := resp.GetConnection()
	if !conn.GetConnected() {
		fmt.Fprintln(c.stdout, "not connected: run kadran gitlab connect")
		return ExitOK
	}
	fmt.Fprintf(c.stdout, "connected (since %s)\n", localTime(conn.GetConnectedAt().AsTime()))
	if end := conn.GetExpiresAt(); end != nil {
		// Anahtar o gün UTC gece yarısı biter; yerel saat başka bir gün gösterebilirdi.
		fmt.Fprintf(c.stdout, "token expires on %s\n", end.AsTime().UTC().Format(time.DateOnly))
	}
	if conn.GetReconnectRequired() {
		fmt.Fprintln(c.stdout, "reconnect required: the token expired or GitLab rejected it; run kadran gitlab connect with a new one")
	}
	return ExitOK
}
