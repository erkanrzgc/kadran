package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// ── Oturum seçeneği ve taze kod (K-177) ───────────────────────────────

const (
	sessionUsage = "usage: kadran session policy <ssh|7d|8h> [target]\n" +
		"  ssh  only the SSH key, no codes (turns TOTP off)\n" +
		"  7d   a code once a week, and again for deletes, restores, upgrades and manual backups\n" +
		"  8h   a code every 8 hours"

	msgPolicyUnsupported = "this server does not support choosing how long a sign-in lasts; upgrade it with kadran bootstrap"

	freshCodeLabel  = codeLabel + ", or a recovery code"
	msgRecoveryBurn = "a recovery code works once: it is used up even if the action is then refused"
)

// policyNames, seçeneklerin yazılışı. UNSPECIFIED yok: onu yalnız seçeneği
// bilmeyen eski sunucu döner.
var policyNames = map[kadranv1.SessionPolicy]string{
	kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS: "8 hours",
	kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS:  "7 days",
}

// askFreshCode, sunucu bir işlem için taze kod isteyince çağrılır
// (client.WithFreshCode).
func (c *cli) askFreshCode(context.Context) (client.Proof, error) {
	fmt.Fprintln(c.stderr, "the server asks for a fresh code before this action")
	p, err := c.promptAnyProof()
	if err != nil {
		return client.Proof{}, fmt.Errorf("nothing was changed: %w", err)
	}
	return p, nil
}

// promptAnyProof, uygulamanın kodunu ya da bir kurtarma kodunu alır; hangisi
// olduğunu biçiminden anlar. Biçimi bozuk giriş sunucuya gitmez.
func (c *cli) promptAnyProof() (client.Proof, error) {
	fmt.Fprintln(c.stderr, msgRecoveryBurn)
	for try := 1; ; try++ {
		raw, err := c.prompt(freshCodeLabel)
		if err != nil {
			return client.Proof{}, err
		}
		entry := strings.ReplaceAll(raw, " ", "")
		switch {
		case isCode(entry):
			return client.Proof{Code: entry}, nil
		case looksLikeRecovery(entry):
			return client.Proof{Recovery: entry}, nil
		}
		hint := codeHint(entry)
		if try == maxCodeTries {
			return client.Proof{}, errors.New(hint)
		}
		fmt.Fprintln(c.stderr, hint)
	}
}

func (c *cli) runSession(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] != "policy" {
		return c.usageError("%s", sessionUsage)
	}
	fs := c.newFlagSet("session policy")
	if err := fs.Parse(args[1:]); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("%s", sessionUsage)
	}
	raw := fs.Arg(1)
	switch fs.Arg(0) {
	case "ssh":
		return c.sessionSSHOnly(ctx, raw)
	case "7d":
		return c.sessionTimed(ctx, raw, kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS)
	case "8h":
		return c.sessionTimed(ctx, raw, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	default:
		return c.usageError("%s", sessionUsage)
	}
}

// sessionSSHOnly, `totp disable` ile aynı işi yapar.
func (c *cli) sessionSSHOnly(ctx context.Context, raw string) int {
	on, err := c.totpIsOn(ctx, raw)
	if err != nil {
		return c.fail(err)
	}
	if !on {
		fmt.Fprintln(c.stdout, "this server already asks for the SSH key only")
		return ExitOK
	}
	p, err := c.promptAnyProof()
	if err != nil {
		return c.fail(err)
	}
	return c.disableTotp(ctx, raw, p)
}

func (c *cli) totpIsOn(ctx context.Context, raw string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, ping, err := c.connect(ctx, raw)
	if err != nil {
		return false, err
	}
	defer func() { _ = conn.Close() }()
	return ping.GetTotpRequired(), nil
}

// sessionTimed, 7 gün ya da 8 saat seçer; TOTP kapalıysa önce kurar.
func (c *cli) sessionTimed(ctx context.Context, raw string, want kadranv1.SessionPolicy) int {
	on, err := c.totpIsOn(ctx, raw)
	if err != nil {
		return c.fail(err)
	}
	if !on {
		if want == kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS {
			if err := c.checkPolicySupport(ctx, raw); err != nil {
				return c.fail(err)
			}
		}
		fmt.Fprintln(c.stderr, "this needs two-step sign-in, which is off: setting it up first")
		if code := c.runTotpEnable(ctx, raw, false); code != ExitOK {
			return code
		}
	}
	return c.setPolicy(ctx, raw, want, !on)
}

// checkPolicySupport, seçeneği bilmeyen sunucuyu TOTP kurulmadan ÖNCE bulur:
// yoksa TOTP açılmış ama istenen süre seçilememiş kalırdı. TOTP kapalıyken bu
// çağrı yeni sunucuda da reddedilir ve hiçbir şey yazmaz.
func (c *cli) checkPolicySupport(ctx context.Context, raw string) error {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, raw)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.RPC().SetSessionPolicy(ctx, &kadranv1.SetSessionPolicyRequest{
		Policy: kadranv1.SessionPolicy_SESSION_POLICY_SEVEN_DAYS,
	})
	switch status.Code(err) {
	case codes.FailedPrecondition: // "TOTP is not on": sunucu seçeneği biliyor
		return nil
	case codes.Unimplemented:
		return errors.New(msgPolicyUnsupported)
	default: // öğrenilemedi: kuruluma geçilmez
		return fmt.Errorf("could not check whether the server supports this; nothing was changed: %w", err)
	}
}

// setPolicy, TOTP açıkken seçeneği yazar. justEnrolled: kurulum az önce bir
// kod harcadı.
func (c *cli) setPolicy(ctx context.Context, raw string, want kadranv1.SessionPolicy, justEnrolled bool) int {
	connCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(connCtx, raw)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	st, err := conn.RPC().GetTotpStatus(connCtx, &kadranv1.GetTotpStatusRequest{})
	if err != nil {
		return c.fail(totpErr("session policy", err))
	}
	if !st.GetEnabled() { // Ping'den sonra başka biri kapatmış
		return c.fail(errors.New("two-step sign-in was just turned off on this server; run the command again"))
	}
	switch st.GetSessionPolicy() {
	case want:
		fmt.Fprintf(c.stdout, "a sign-in lasts %s on this server\n", policyNames[want])
		return ExitOK
	case kadranv1.SessionPolicy_SESSION_POLICY_UNSPECIFIED:
		if want == kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS {
			fmt.Fprintln(c.stdout, "a sign-in lasts 8 hours on this server")
			return ExitOK
		}
		return c.fail(errors.New(msgPolicyUnsupported))
	}

	if justEnrolled {
		fmt.Fprintln(c.stderr, "one more code is needed: wait for the next code in the app, the last one does not work twice")
	}
	p, err := c.promptAnyProof()
	if err != nil {
		return c.fail(err)
	}
	callCtx, cancelCall := context.WithTimeout(ctx, defaultTimeout)
	defer cancelCall()
	resp, err := conn.RPC().SetSessionPolicy(callCtx, &kadranv1.SetSessionPolicyRequest{
		Policy: want, Code: p.Code, RecoveryCode: p.Recovery,
	})
	if err != nil {
		return c.fail(fmt.Errorf("session policy: %w", err))
	}
	exp := resp.GetExpiresAt().AsTime()
	if err := c.saveSession(raw, resp.GetSessionToken(), exp); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "a sign-in now lasts %s on this server; you are signed in until %s\n", policyNames[want], localTime(exp))
	fmt.Fprintln(c.stdout, "other computers have to sign in again")
	return ExitOK
}
