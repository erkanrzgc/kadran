package bootstrap

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/gitlab"
)

// ── GitLab bağlantısı (K-215) ─────────────────────────────────────────
//
// Anahtarı kadran-git kendi kullanıcısıyla yazar (cmd/kadran-git/gitlab.go);
// kök yalnız o programı başlatır. Anahtar ssh'ın standart girdisinden gider,
// argümana yazılmaz.

// Uzak uçtaki çıkış kodları: 2 bayrağı bilmeyen eski program, 3-5
// cmd/kadran-git, 6 bu betik.
const (
	gitlabOldServer = 2
	gitlabBadToken  = 3
	gitlabRejected  = 4
	gitlabTooBroad  = 5
	gitlabNoBroker  = 6
)

// Servis burada başlatılır, çünkü yazılacak dizini systemd onun için açar.
// systemctl'ın kendi çıkış kodları (4, 5) yukarıdakilerle karışmasın diye 6'ya çevrilir.
const remoteGitLab = `set -euo pipefail
cd /
bin=/usr/local/lib/kadran/kadran-git
[ -x "$bin" ] && systemctl start kadran-git.service </dev/null >&2 || exit 6
exec runuser -u kadran-git -- "$bin" "-gitlab-$1"`

// ConnectGitLab, anahtarı sunucudaki kadran-git'e verir; o GitLab'a sorar ve
// geçerliyse saklar. Dönen gün, GitLab söylediyse anahtarın bitişidir.
func ConnectGitLab(ctx context.Context, opts KeyOptions, token string) (expires string, err error) {
	if !gitlab.ValidToken(token) {
		return "", errGitLabToken
	}
	out, err := runGitLab(ctx, opts, "connect", token)
	if err != nil {
		return "", err
	}
	day, ok := strings.CutPrefix(strings.TrimSpace(out), "expires ")
	if end, bad := time.Parse(time.DateOnly, day); ok && bad == nil {
		expires = end.Format(time.DateOnly)
	}
	return expires, nil
}

// DisconnectGitLab, anahtarı sunucudan siler; GitLab'daki kaydı durur.
func DisconnectGitLab(ctx context.Context, opts KeyOptions) error {
	_, err := runGitLab(ctx, opts, "disconnect", "")
	return err
}

func runGitLab(ctx context.Context, opts KeyOptions, verb, token string) (string, error) {
	if err := opts.validate(); err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	o := opts.options()
	o.Stderr = &stderr
	// Zorlanmış komutlu bir hesap anahtarı betik yerine kadrand'ın soketine taşırdı.
	if token != "" {
		if err := checkPrivilege(ctx, o); err != nil {
			return "", err
		}
	}
	code, err := sshRun(ctx, o, privileged(o, remoteGitLab, verb), strings.NewReader(token), &stdout)
	if err != nil {
		return "", fmt.Errorf("gitlab %s: %w", verb, err)
	}
	msg := strings.TrimSpace(stderr.String())
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "[hidden]")
	}
	return stdout.String(), gitlabError(verb, opts.Sudo, code, msg)
}

var errGitLabToken = errors.New("that is not a GitLab personal access token: it starts with glpat-")

// gitlabError, uzak programın çıkışını kullanıcının yapacağı şeye çevirir.
func gitlabError(verb string, sudo bool, code int, msg string) error {
	switch code {
	case 0:
		return nil
	case gitlabOldServer:
		return errors.New("this server does not support GitLab connect: upgrade it with kadran bootstrap")
	case gitlabBadToken:
		return errGitLabToken
	case gitlabRejected:
		return errors.New("GitLab rejected this token: it was revoked, it expired or it was copied incompletely")
	case gitlabTooBroad:
		return errors.New("this token opens your whole GitLab account, so Kadran did not save it: create a fine-grained token " +
			"for the projects Kadran may build, and delete this one if you do not need it")
	case gitlabNoBroker:
		return fmt.Errorf("the kadran-git service did not start on this server, so private repositories cannot be read: %s",
			cmp.Or(msg, "it is not installed; run kadran bootstrap"))
	default:
		return remoteFailure("gitlab "+verb, sudo, code, msg)
	}
}
