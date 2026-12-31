package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/totp"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

// ── İki aşamalı giriş komutları (K-155) ───────────────────────────────
//
// Kod hiçbir zaman komut satırı argümanı değil: kabuk geçmişine ve süreç
// listesine düşerdi. stdin'den okunur; istem stderr'e yazılır ki stdout
// (kurtarma kodları) bir betikte ayrı yakalanabilsin.

const msgTOTPUnsupported = "this server does not support TOTP; upgrade it with kadran bootstrap"

// lowRecoveryCodes, bu sayıda ya da daha az kurtarma kodu kalınca uyarılır.
const lowRecoveryCodes = 3

// sessionStore, oturum dizinidir. nil alıcıda da çalışır: sidecar'ın
// bazı testleri cli'sız kuruluyor.
func (c *cli) sessionStore() (client.SessionStore, error) {
	if c != nil && c.sessions.Dir != "" {
		return c.sessions, nil
	}
	return client.DefaultSessionStore()
}

// sessionKey, hedefin oturum anahtarıdır: "srv" ile "kadran-client@srv"
// aynı oturumu paylaşır. Oturuma dokunan her yol bunu kullanır.
func sessionKey(rawTarget string) (string, error) {
	t, err := client.ParseTarget(rawTarget)
	if err != nil {
		return "", err
	}
	return t.String(), nil
}

// loadSession, hedefin kayıtlı ve süresi dolmamış jetonunu döner (yoksa boş).
func (c *cli) loadSession(rawTarget string) (string, error) {
	key, err := sessionKey(rawTarget)
	if err != nil {
		return "", err
	}
	store, err := c.sessionStore()
	if err != nil {
		return "", err
	}
	tok, _, err := store.Load(key, time.Now())
	return tok, err
}

// attachSession, kayıtlı jetonu bağlantıya ekler. Okunamayan bir oturum
// dosyası komutu DURDURMAZ, uyarır: login de connect'ten geçiyor ve dosyayı
// yeniden yazacak tek komut o.
func (c *cli) attachSession(conn *client.Client, rawTarget string) {
	tok, err := c.loadSession(rawTarget)
	if err != nil {
		fmt.Fprintln(c.stderr, progName+": warning:", err)
	}
	conn.SetSession(tok)
}

func (c *cli) saveSession(rawTarget, token string, expires time.Time) error {
	key, err := sessionKey(rawTarget)
	if err != nil {
		return err
	}
	store, err := c.sessionStore()
	if err != nil {
		return err
	}
	return store.Save(key, token, expires)
}

func (c *cli) deleteSession(rawTarget string) (string, error) {
	key, err := sessionKey(rawTarget)
	if err != nil {
		return "", err
	}
	store, err := c.sessionStore()
	if err != nil {
		return "", err
	}
	return key, store.Delete(key)
}

// input, komutun TEK stdin okuyucusu: her istem için yeni bir bufio.Reader
// ileriyi tamponlayıp sonraki satırı yutardı.
func (c *cli) input() *bufio.Reader {
	if c.in == nil {
		c.in = bufio.NewReader(c.stdin)
	}
	return c.in
}

// readLine, stdin'den bir satır okur; komut iptal edilirse beklemeyi bırakır.
// Okuma kesilemediği için goroutine süreçle birlikte ölür; iptalden sonra
// stdin'e yeni bir okuma başlamaz.
func (c *cli) readLine() (string, error) {
	select {
	case <-c.done:
		return "", context.Canceled
	default:
	}
	type result struct {
		line string
		err  error
	}
	in, got := c.input(), make(chan result, 1)
	go func() {
		line, err := in.ReadString('\n')
		got <- result{line, err}
	}()
	select {
	case r := <-got:
		return r.line, r.err
	case <-c.done:
		return "", context.Canceled
	}
}

// prompt, stdin'den bir satır okur.
func (c *cli) prompt(label string) (string, error) {
	return c.ask(label, ": ")
}

// ask, istemi label+end olarak yazar ve bir satır okur.
func (c *cli) ask(label, end string) (string, error) {
	fmt.Fprint(c.stderr, label+end)
	line, err := c.readLine()
	line = strings.TrimSpace(line)
	if line != "" {
		return line, nil
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("could not read the %s: %w", label, err)
	}
	return "", fmt.Errorf("no %s entered", label)
}

// codeLabel, doğrulayıcı uygulamanın kodu için istemdir (K-156). Yalnız
// "code" canlıda kurulum anahtarıyla karıştırıldı (K-155, GCP).
const codeLabel = "6-digit code from the app"

// maxCodeTries, biçimi bozuk girişte istemin en çok kaç kez sorulacağıdır.
const maxCodeTries = 3

// promptCode, uygulamanın 6 haneli kodunu sorar (K-156). Biçimi bozuk bir
// giriş sunucuya GÖNDERİLMEZ, yani kilit sayacına eklenmez: neye benzediği
// söylenip yeniden sorulur. Kurulumda çıkmak yeni bir sır, telefonda yeni
// bir kayıt demekti. Boşluklar sunucudaki gibi atılır ("123 456", K-155).
func (c *cli) promptCode(label string) (string, error) {
	for try := 1; ; try++ {
		raw, err := c.prompt(label)
		if err != nil {
			return "", err
		}
		code := strings.ReplaceAll(raw, " ", "")
		if isCode(code) {
			return code, nil
		}
		hint := codeHint(code)
		if try == maxCodeTries {
			return "", errors.New(hint)
		}
		fmt.Fprintln(c.stderr, hint)
	}
}

func isCode(s string) bool {
	return len(s) == totp.Digits && strings.Trim(s, "0123456789") == ""
}

// looksLikeRecovery: XXXXX-XXXXX. İçeriğini sunucu denetliyor.
func looksLikeRecovery(s string) bool {
	return len(s) == 11 && strings.Count(s, "-") == 1
}

// codeHint, 6 haneli olmayan bir girişin neye benzediğini söyler.
func codeHint(code string) string {
	switch {
	case looksLikeRecovery(code):
		return "that looks like a recovery code: to use it, run the command again with -recovery"
	case len(code) >= 16 && strings.Trim(strings.ToUpper(code), "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == "":
		return "that is the setup key, which goes into the app: type the 6-digit code the app shows"
	default:
		return "a code is 6 digits: type the number your authenticator app shows"
	}
}

// promptProof, bir kodu ya da (-recovery ile) kurtarma kodunu sorar.
// Kurtarma kodu olduğu gibi gider; biçimini sunucu denetliyor.
func (c *cli) promptProof(recovery bool, label string) (string, error) {
	if recovery {
		return c.prompt("recovery code")
	}
	return c.promptCode(label)
}

// totpErr, TOTP'yi bilmeyen eski bir sunucunun cevabını anlaşılır yapar.
func totpErr(what string, err error) error {
	if status.Code(err) == codes.Unimplemented {
		return errors.New(msgTOTPUnsupported)
	}
	return fmt.Errorf("%s: %w", what, err)
}

func localTime(t time.Time) string { return t.Local().Format("2006-01-02 15:04 MST") }

// singleTarget, en çok bir konumsal argümanı (hedef) kabul eder.
func singleTarget(args []string) (string, bool) {
	switch len(args) {
	case 0:
		return "", true
	case 1:
		return args[0], true
	default:
		return "", false
	}
}

// runLogin, bir TOTP ya da kurtarma koduyla oturum jetonu alır ve saklar.
func (c *cli) runLogin(ctx context.Context, args []string) int {
	fs, o := c.loginFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	raw, ok := singleTarget(fs.Args())
	if !ok {
		return c.argCountError("usage: kadran login [-recovery] [target] (the code is read from stdin, never an argument)")
	}

	// Kod bağlanmadan önce soruluyor: kullanıcı telefonunu ararken bir
	// çağrı süresi işlemesin.
	code, err := c.promptProof(*o.recovery, codeLabel)
	if err != nil {
		return c.fail(err)
	}
	req := &kadranv1.LoginRequest{Code: code}
	if *o.recovery {
		req = &kadranv1.LoginRequest{RecoveryCode: code}
	}

	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, raw)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	resp, err := conn.RPC().Login(ctx, req)
	if err != nil {
		return c.fail(totpErr("sign-in failed", err))
	}
	exp := resp.GetExpiresAt().AsTime()
	if err := c.saveSession(raw, resp.GetSessionToken(), exp); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "signed in until %s\n", localTime(exp))
	return ExitOK
}

// loginOpts, `login` komutunun bayrak değerleri.
type loginOpts struct {
	recovery *bool
}

// loginFlags, `login` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) loginFlags() (*flag.FlagSet, *loginOpts) {
	fs := c.newFlagSet("login")
	recovery := fs.Bool("recovery", false, "sign in with a recovery code instead of a TOTP code")
	return fs, &loginOpts{recovery: recovery}
}

// runLogout, hedefin kayıtlı jetonunu bu makineden siler. Sunucuya
// bağlanmaz; jeton sunucuda süresi dolana kadar geçerli kalır, ama bu
// makinede artık yoktur.
func (c *cli) runLogout(_ context.Context, args []string) int {
	raw, ok := singleTarget(args)
	if !ok {
		return c.argCountError("usage: kadran logout [target]")
	}
	key, err := c.deleteSession(raw)
	if err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "saved session for %s deleted from this machine\n", key)
	return ExitOK
}

const totpUsage = "usage:\n" +
	"  kadran totp status [target]\n" +
	"  kadran totp enable|disable [-recovery] [target]   (-recovery: prove with a recovery code)\n" +
	"  kadran totp reset [-sudo] root@server             (lost phone and recovery codes)"

// runTotp, TOTP'yi yönetir.
func (c *cli) runTotp(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return c.usageError("%s", totpUsage)
	}
	switch args[0] {
	case "reset":
		return c.runTotpReset(ctx, args[1:])
	case "status":
		raw, ok := singleTarget(args[1:])
		if !ok {
			return c.argCountError("%s", totpUsage)
		}
		return c.runTotpStatus(ctx, raw)
	case "enable", "disable":
		fs, recovery := c.totpProofFlags("totp " + args[0])
		if err := fs.Parse(args[1:]); err != nil {
			return ExitUsage
		}
		raw, ok := singleTarget(fs.Args())
		if !ok {
			return c.argCountError("%s", totpUsage)
		}
		if args[0] == "enable" {
			return c.runTotpEnable(ctx, raw, *recovery)
		}
		return c.runTotpDisable(ctx, raw, *recovery)
	default:
		return c.usageError("unknown totp subcommand %q — status, enable, disable or reset", args[0])
	}
}

// totpProofFlags, `totp enable` ve `totp disable`ın bayrak kümesi; çalıştırma
// ve Inspect aynı kurucuyu kullanır.
func (c *cli) totpProofFlags(name string) (*flag.FlagSet, *bool) {
	fs := c.newFlagSet(name)
	recovery := fs.Bool("recovery", false, "prove with a recovery code instead of a code from the authenticator app")
	return fs, recovery
}

// runTotpReset, kökün kaçış yolu: TOTP'yi sunucudaki root olarak kapatır.
// kadran-client'tan değil, anahtar işlemleriyle aynı root yolundan gider;
// TOTP o yolu korumuyor (SSH anahtarı + root ya da parolasız sudo).
func (c *cli) runTotpReset(ctx context.Context, args []string) int {
	fs, o := c.totpResetFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() != 1 {
		return c.argCountError("%s", totpUsage)
	}
	if err := c.checkServerTarget(fs.Arg(0)); err != nil {
		return c.fail(err)
	}
	opts, err := rootTarget("totp reset", fs.Arg(0), *o.sudo, c.totpReset != nil || c.command != nil)
	if err != nil {
		return c.fail(err)
	}
	opts.Command = c.command
	reset := c.totpReset
	if reset == nil {
		reset = bootstrap.ResetTOTP
	}
	ctx, cancel := context.WithTimeout(ctx, keyTimeout)
	defer cancel()
	if err := reset(ctx, opts, c.stdout); err != nil {
		return c.fail(err)
	}
	fmt.Fprintln(c.stdout, "turn it back on with kadran totp enable (new secret, new recovery codes)")
	return ExitOK
}

// totpResetOpts, `totp reset` komutunun bayrak değerleri.
type totpResetOpts struct {
	sudo *bool
}

// totpResetFlags, `totp reset` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) totpResetFlags() (*flag.FlagSet, *totpResetOpts) {
	fs := c.newFlagSet("totp reset")
	sudo := fs.Bool("sudo", false, "through the target user's PASSWORDLESS sudo (never asks for a password)")
	return fs, &totpResetOpts{sudo: sudo}
}

func (c *cli) runTotpStatus(ctx context.Context, raw string) int {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, raw)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	st, err := conn.RPC().GetTotpStatus(ctx, &kadranv1.GetTotpStatusRequest{})
	if err != nil {
		return c.fail(totpErr("totp status", err))
	}
	if !st.GetEnabled() {
		fmt.Fprintln(c.stdout, "TOTP: off")
		return ExitOK
	}
	fmt.Fprintf(c.stdout, "TOTP: on since %s\n", localTime(st.GetConfirmedAt().AsTime()))
	if name, ok := policyNames[st.GetSessionPolicy()]; ok {
		fmt.Fprintf(c.stdout, "sign-in lasts: %s\n", name)
	}
	left := st.GetRecoveryRemaining()
	fmt.Fprintf(c.stdout, "recovery codes left: %d\n", left)
	if len(st.GetLocked()) > 0 {
		fmt.Fprintln(c.stdout, "locked keys:")
		for _, l := range st.GetLocked() {
			fmt.Fprintf(c.stdout, "  %s  until %s  (%d failures)\n",
				l.GetKeyFingerprint(), localTime(l.GetUntil().AsTime()), l.GetFailures())
		}
	}
	if left <= lowRecoveryCodes {
		fmt.Fprintln(c.stderr,
			"WARNING: few recovery codes left: run kadran totp enable to replace the secret and get new codes")
	}
	return ExitOK
}

// runTotpEnable, TOTP'yi kurar ya da (açıksa) yeniden kurar. recovery:
// yeniden kurulumda şu anki kod yerine kurtarma kodu (telefon kayıp).
func (c *cli) runTotpEnable(ctx context.Context, raw string, recovery bool) int {
	connCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, ping, err := c.connect(connCtx, raw)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	req := &kadranv1.BeginTotpEnrollmentRequest{}
	switch {
	case ping.GetTotpRequired():
		// Yeniden kurulum: oturumun yanında şu anki sırrın kodu ya da bir
		// kurtarma kodu (K-155).
		fmt.Fprintln(c.stderr, "TOTP is already on: replacing it needs a code from your current authenticator, or a recovery code with -recovery")
		proof, err := c.promptProof(recovery, "current "+codeLabel)
		if err != nil {
			return c.fail(err)
		}
		if recovery {
			req.RecoveryCode = proof
		} else {
			req.CurrentCode = proof
		}
	case recovery:
		return c.fail(errors.New("TOTP is not on for this server; -recovery only applies when replacing it"))
	}
	callCtx, cancelCall := context.WithTimeout(ctx, defaultTimeout)
	b, err := conn.RPC().BeginTotpEnrollment(callCtx, req)
	cancelCall()
	if err != nil {
		return c.fail(totpErr("totp enable", err))
	}

	c.printEnrollment(b)
	code, err := c.promptCode(codeLabel)
	if err != nil {
		return c.fail(err)
	}

	callCtx, cancelCall = context.WithTimeout(ctx, defaultTimeout)
	r, err := conn.RPC().ConfirmTotpEnrollment(callCtx, &kadranv1.ConfirmTotpEnrollmentRequest{Code: code})
	cancelCall()
	if err != nil {
		return c.fail(totpErr("totp enable", err))
	}

	fmt.Fprintln(c.stdout, "TOTP is on.")
	codes := r.GetRecoveryCodes()
	c.reveal("recovery codes (shown once, store them offline):\n  "+strings.Join(codes, "\n  ")+"\n",
		vynk.Record{Type: "note", Title: "Kadran recovery codes", Fields: map[string]string{"notes": strings.Join(codes, "\n")}})
	exp := r.GetExpiresAt().AsTime()
	if err := c.saveSession(raw, r.GetSessionToken(), exp); err != nil {
		return c.fail(err)
	}
	fmt.Fprintf(c.stdout, "signed in until %s\n", localTime(exp))
	return ExitOK
}

// runTotpDisable, TOTP'yi kapatır; sunucu oturumun yanında taze bir kod (ya
// da kurtarma kodu) ister.
func (c *cli) runTotpDisable(ctx context.Context, raw string, recovery bool) int {
	proof, err := c.promptProof(recovery, codeLabel)
	if err != nil {
		return c.fail(err)
	}
	if recovery {
		return c.disableTotp(ctx, raw, client.Proof{Recovery: proof})
	}
	return c.disableTotp(ctx, raw, client.Proof{Code: proof})
}

func (c *cli) disableTotp(ctx context.Context, raw string, p client.Proof) int {
	req := &kadranv1.DisableTotpRequest{Code: p.Code, RecoveryCode: p.Recovery}
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	conn, _, err := c.connect(ctx, raw)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.RPC().DisableTotp(ctx, req); err != nil {
		return c.fail(totpErr("totp disable", err))
	}
	if _, err := c.deleteSession(raw); err != nil {
		fmt.Fprintln(c.stderr, progName+": warning:", err)
	}
	fmt.Fprintln(c.stdout, "TOTP is off")
	return ExitOK
}

// printEnrollment, yeni sırrı doğrulayıcı uygulamaya eklemenin yollarını
// yazar (K-156): QR, tek parça anahtar ve bağlantı. Anahtar boşlukla
// GRUPLANMIYOR: canlıda bir uygulama gruplu hâlini kabul etmedi (K-155).
func (c *cli) printEnrollment(b *kadranv1.BeginTotpEnrollmentResponse) {
	fmt.Fprintf(c.sensitive(), "add this server to your authenticator app (confirm before %s):\n",
		localTime(b.GetExpiresAt().AsTime()))
	fmt.Fprintln(c.sensitive(), "  1. scan this QR code with the app:")
	fmt.Fprintln(c.sensitive())
	if q, err := qrBlock(qrLink(b.GetOtpauthUri())); err != nil {
		fmt.Fprintln(c.stderr, progName+": warning: could not draw the QR code:", err)
	} else {
		fmt.Fprint(c.sensitive(), q)
	}
	fmt.Fprintln(c.sensitive())
	fmt.Fprintln(c.sensitive(), "     if the app does not scan it (some cannot read light-on-dark codes),")
	fmt.Fprintln(c.sensitive(), "     add an account by hand, time based, with this key:")
	fmt.Fprintf(c.sensitive(), "       %s\n", b.GetSecretBase32())
	fmt.Fprintf(c.sensitive(), "     link: %s\n", b.GetOtpauthUri())
	fmt.Fprintln(c.sensitive(), "  2. type the 6-digit code the app shows (not the key)")
}
