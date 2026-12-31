package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ── Kadran'ın kendi veritabanını geri yükleme (K-211) ─────────────────
//
// Geri yükleme kadrand KAPALIYKEN koşar (cmd/kadrand/backup.go), yani bir API
// çağrısı olamaz; durdurup başlatmak root ister. Yetki öteki kök yollarındaki
// gibi kullanıcınındır: root'a SSH ya da hedef kullanıcının parolasız sudo'su.
// Dosyalara root dokunmaz: yedeği kadran kullanıcısı olarak kadrand yerine koyar.

const (
	restoreNotFound = 3 // kurulu değil, yedek yok ya da başka geri yükleme sürüyor; hiçbir şey durdurulmadı
	restoreUndone   = 4 // kadrand bu yedekle açılmadı, önceki durum geri kondu
	restoreBroken   = 5 // önceki durum da geri konamadı
)

var backupName = regexp.MustCompile(`^(kadran|pre-restore)-[0-9]{8}T[0-9]{6}Z\.db$`)

// ValidBackupName, adın Kadran'ın verdiği yedek adlarından olduğunu söyler.
func ValidBackupName(name string) bool { return backupName.MatchString(name) }

// Kadrand her çıkışta yeniden başlatılır (EXIT) ve SSH'ın kopması betiği yarıda
// kesmez (HUP, PIPE). umask: eski kadrand güvenlik kopyasını herkese okunur bırakıyordu. Güvenlik kopyasının adını kadrand'nin çıktısından değil
// dizinden okur: çıktı metni sürüme göre değişebilir. Kilit, iki geri yüklemenin
// birbirinin güvenlik kopyasını seçmesini önler.
const remoteBackupRestore = `set -euo pipefail
id -u kadran >/dev/null 2>&1 || { echo "user kadran does not exist — is the server installed? run kadran bootstrap first" >&2; exit 3; }
d=/var/lib/kadran/backups
[ -f "$d/$1" ] || { echo "this server has no backup named $1 — see kadran backup list" >&2; exit 3; }
cd /
exec 9>/run/kadran-restore.lock
flock -n 9 || { echo "another restore is running on this server; nothing was changed" >&2; exit 3; }
put() {
    setpriv --reuid kadran --regid kadran --clear-groups -- \
        env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin /usr/local/lib/kadran/kadrand --restore "$d/$1" 2>&1 >/dev/null
}
newest() {
    last=
    for f in "$d"/pre-restore-*.db; do if [ -f "$f" ]; then last=${f##*/}; fi; done
    echo "$last"
}
before=$(newest)
umask 077
trap '' HUP PIPE
trap 'systemctl start kadrand || true' EXIT
systemctl stop kadrand
if ! why=$(put "$1"); then
    echo "nothing was changed: $why" >&2
    exit 1
fi
safety=$(newest)
[ "$safety" != "$before" ] || safety=
if systemctl start kadrand; then
    trap - EXIT
    echo "$safety"
    exit 0
fi
echo "kadrand did not start with this backup (journalctl -u kadrand shows why)" >&2
if [ -n "$safety" ]; then
    systemctl stop kadrand
    systemctl reset-failed kadrand || true
    if put "$safety" >/dev/null && systemctl start kadrand; then
        trap - EXIT
        echo "the previous state is back" >&2
        exit 4
    fi
    echo "the previous state could NOT be put back; it is in $d/$safety" >&2
fi
exit 5`

// RestoreBackup, sunucudaki yedeği Kadran'ın veritabanının yerine koyar ve
// önceki durumun yedeğinin adını döndürür (veritabanı yoktuysa boş).
func RestoreBackup(ctx context.Context, opts KeyOptions, name string) (string, error) {
	if err := opts.validate(); err != nil {
		return "", err
	}
	if !ValidBackupName(name) {
		return "", fmt.Errorf("%q is not the name of a Kadran backup", name)
	}
	var stdout, stderr bytes.Buffer
	o := opts.options()
	o.Stderr = &stderr
	code, err := sshRun(ctx, o, privileged(o, remoteBackupRestore, name), nil, &stdout)
	if err != nil {
		return "", fmt.Errorf("backup restore: %w", err)
	}
	msg := strings.TrimSpace(stderr.String())
	switch code {
	case 0:
	case restoreNotFound, restoreUndone, restoreBroken:
		return "", errors.New(msg)
	default:
		return "", remoteFailure("backup restore", opts.Sudo, code, msg)
	}
	safety := strings.TrimSpace(stdout.String())
	if safety != "" && !ValidBackupName(safety) {
		return "", errors.New("the backup was restored, but the server did not name the copy of the previous state")
	}
	return safety, nil
}
