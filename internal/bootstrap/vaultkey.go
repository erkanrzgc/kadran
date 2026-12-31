package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
)

// ── Kasa anahtarının kopyası (K-207) ──────────────────────────────────
//
// Anahtar root'un (0600) ve sunucuda kalır; buradan yalnız kullanıcının kendi
// kök yetkisiyle, bir kopyası okunur. Yetki anahtar işlemlerindeki gibi:
// root'a SSH ya da hedef kullanıcının parolasız sudo'su.

// vaultKeyMissing, sunucuda anahtar yoksa betiğin çıkışı.
const vaultKeyMissing = 3

// maxVaultKeyFile, okunan dosyanın üst sınırı; anahtar yaklaşık 75 bayt.
const maxVaultKeyFile = 4 << 10

const remoteVaultKey = `set -euo pipefail
f=/var/lib/kadran-exec/vault.key
[ -f "$f" ] || { echo "there is no vault key on this server — is Kadran installed? run kadran bootstrap first" >&2; exit 3; }
exec head -c 4097 -- "$f"`

// cappedBuffer, sınırdan sonrasını saklamaz; sınırın aşıldığı belli kalır.
// bytes.Buffer gömülmez: ReadFrom'u da taşınır ve io.Copy sınırı atlardı.
type cappedBuffer struct{ buf bytes.Buffer }

func (b *cappedBuffer) Len() int       { return b.buf.Len() }
func (b *cappedBuffer) String() string { return b.buf.String() }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := maxVaultKeyFile + 1 - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// ReadVaultKey, sunucunun kasa anahtarını okur. Dönen hatalarda sunucunun
// standart çıktısı yoktur: anahtarın parçasını taşıyabilir.
func ReadVaultKey(ctx context.Context, opts KeyOptions) (*age.X25519Identity, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}
	var stdout, stderr cappedBuffer
	o := opts.options()
	o.Stderr = &stderr
	code, err := sshRun(ctx, o, privileged(o, remoteVaultKey), nil, &stdout)
	if err != nil {
		return nil, fmt.Errorf("vault key: %w", err)
	}
	msg := strings.TrimSpace(stderr.String())
	switch code {
	case 0:
	case vaultKeyMissing:
		return nil, errors.New(msg)
	default:
		return nil, remoteFailure("reading the vault key", opts.Sudo, code, msg)
	}
	if stdout.Len() > maxVaultKeyFile {
		return nil, errors.New("the server's vault key file is too large to be a key")
	}
	id, err := age.ParseX25519Identity(strings.TrimSpace(stdout.String()))
	if err != nil {
		return nil, errors.New("the server did not return a valid vault key (it must be X25519)")
	}
	return id, nil
}
