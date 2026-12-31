//go:build linux

package bootstrap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Betik gerçek bash'te koşar; systemctl, setpriv ve id sahtedir. `gunluk`
// çağrıları sırasıyla tutar. Sahte setpriv güvenlik kopyasını kadrand gibi bırakır.
func restoreServer(t *testing.T, env ...string) (run func(name string) (string, string, int), log func() string) {
	t.Helper()
	dir := t.TempDir()
	bin, backups := filepath.Join(dir, "bin"), filepath.Join(dir, "backups")
	for _, d := range []string{bin, backups} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	journal := filepath.Join(dir, "gunluk")
	files := map[string]string{
		filepath.Join(backups, testBackup):                        "yedek",
		filepath.Join(backups, "pre-restore-20260101T000000Z.db"): "eski",
		filepath.Join(bin, "id"):                                  "#!/bin/sh\nexit ${ID_RC:-0}\n",
		// Kilidin kendisi gerçek; KILITLI iken onu başka süreç tutuyor.
		filepath.Join(bin, "flock"): `#!/bin/bash
if [ -n "$KILITLI" ]; then
    exec 8>"${GUNLUK%/*}/kadran-restore.lock"
    /usr/bin/flock 8
fi
exec /usr/bin/flock "$@"
`,
		filepath.Join(bin, "systemctl"): `#!/bin/sh
echo "$*" >> "$GUNLUK"
[ "$1" = start ] || exit 0
n=$(grep -c ^start "$GUNLUK")
case " $BOZUK_START " in *" $n "*) exit 1;; esac
`,
		filepath.Join(bin, "setpriv"): `#!/bin/sh
for f; do :; done
echo "restore ${f##*/}" >> "$GUNLUK"
echo "WARNING: uyari" >&2
echo "restored"
[ -z "$BOZUK_YEDEK" ] || { echo "backup is damaged" >&2; exit 1; }
[ -n "$KOPYASIZ" ] || : > "${f%/*}/` + testSafety + `"
`,
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil { //nolint:gosec // çalıştırılabilir olmalı
			t.Fatal(err)
		}
	}
	script := strings.ReplaceAll(remoteBackupRestore, "/var/lib/kadran/backups", backups)
	script = strings.ReplaceAll(script, "/run/", dir+"/")
	if !strings.Contains(script, backups) {
		t.Fatal("yedek dizini betikte bulunamadı")
	}
	run = func(name string) (string, string, int) {
		cmd := exec.Command("bash", "-c", script, "_", name)
		cmd.Env = append(append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GUNLUK="+journal), env...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		_ = cmd.Run()
		return strings.TrimSpace(stdout.String()), stderr.String(), cmd.ProcessState.ExitCode()
	}
	log = func() string {
		b, _ := os.ReadFile(journal)
		return strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", ", ")
	}
	return run, log
}

// İki geri yükleme birbirinin güvenlik kopyasını seçemez.
func TestRemoteBackupRestoreRunsOnce(t *testing.T) {
	run, log := restoreServer(t, "KILITLI=1")
	stdout, stderr, code := run(testBackup)
	if code != restoreNotFound || stdout != "" || !strings.Contains(stderr, "another restore") || log() != "" {
		t.Errorf("çıkış %d, stdout %q, stderr %q, günlük %s", code, stdout, stderr, log())
	}
}

func TestRemoteBackupRestoreRealBash(t *testing.T) {
	const once = "stop kadrand, restore " + testBackup + ", start kadrand"
	for _, tc := range []struct {
		name, backup string
		env          []string
		code         int
		stdout, says string
		log          string
	}{
		{"olağan", testBackup, nil, 0, testSafety, "", once},
		{"veritabanı yoktu", testBackup, []string{"KOPYASIZ=1"}, 0, "", "", once},
		{"kurulu değil", testBackup, []string{"ID_RC=1"}, restoreNotFound, "", "bootstrap first", ""},
		{"yedek yok", "kadran-20200101T000000Z.db", nil, restoreNotFound, "", "no backup named", ""},
		// Bozuk yedekte veritabanı değişmez, kadrand yine de açılır.
		{"bozuk yedek", testBackup, []string{"BOZUK_YEDEK=1"}, 1, "", "nothing was changed", once},
		{"açılmıyor", testBackup, []string{"BOZUK_START=1"}, restoreUndone, "", "previous state is back",
			once + ", stop kadrand, reset-failed kadrand, restore " + testSafety + ", start kadrand"},
		{"hiç açılmıyor", testBackup, []string{"BOZUK_START=1 2 3"}, restoreBroken, "", "could NOT be put back",
			once + ", stop kadrand, reset-failed kadrand, restore " + testSafety + ", start kadrand, start kadrand"},
		{"kopyasız açılmıyor", testBackup, []string{"BOZUK_START=1", "KOPYASIZ=1"}, restoreBroken, "", "did not start", once + ", start kadrand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, log := restoreServer(t, tc.env...)
			stdout, stderr, code := run(tc.backup)
			if code != tc.code || stdout != tc.stdout || !strings.Contains(stderr, tc.says) || log() != tc.log {
				t.Errorf("çıkış %d, stdout %q, stderr %q\ngünlük %s", code, stdout, stderr, log())
			}
			if code == 0 && stderr != "" {
				t.Errorf("başarıda stderr: %q", stderr)
			}
		})
	}
}
