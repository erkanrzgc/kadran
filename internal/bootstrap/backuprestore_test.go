package bootstrap

import (
	"context"
	"strings"
	"testing"
)

const (
	testBackup = "kadran-20261230T120000Z.db"
	testSafety = "pre-restore-20261230T130000Z.db"
)

func TestRestoreBackup(t *testing.T) {
	for _, tc := range []struct {
		opts   KeyOptions
		answer string
		call   string
	}{
		{KeyOptions{Host: "root@srv.example"}, testSafety, "restore " + testBackup},
		{KeyOptions{Host: "ops@srv.example", Port: 2222, Sudo: true}, "", "restore sudo " + testBackup},
	} {
		log := sahteSSH(t, map[string]string{fakeRestoreEnv: tc.answer})
		got, err := RestoreBackup(context.Background(), tc.opts, testBackup)
		if err != nil || got != tc.answer {
			t.Fatalf("%+v: %q, %v", tc.opts, got, err)
		}
		if calls := cagrilar(t, log); len(calls) != 1 || calls[0] != tc.call {
			t.Errorf("çağrılar %v", calls)
		}
	}
}

func TestRestoreBackupReportsFailures(t *testing.T) {
	for rc, want := range map[string]string{
		"1": "code 1", "3": "sunucu dedi ki", "4": "sunucu dedi ki", "5": "sunucu dedi ki", "255": "could not connect",
	} {
		sahteSSH(t, map[string]string{fakeRestoreEnv: testSafety, fakeRestoreRCEnv: rc})
		got, err := RestoreBackup(context.Background(), KeyOptions{Host: "root@srv.example"}, testBackup)
		if err == nil || got != "" || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %q, %v", rc, got, err)
		}
	}
	sahteSSH(t, map[string]string{fakeRestoreEnv: "beklenmeyen"})
	if _, err := RestoreBackup(context.Background(), KeyOptions{Host: "root@srv.example"}, testBackup); err == nil {
		t.Error("tanınmayan ad kabul edildi")
	}
}

// Sunucuya giden ad yalnız Kadran'ın verdiği biçimdedir.
func TestRestoreBackupRefusesOtherNames(t *testing.T) {
	for _, name := range []string{
		"", "kadran.db", "../kadran.db", "/etc/passwd", "backups/" + testBackup, testBackup + "\n", "-" + testBackup,
		"kadran-20261230T120000Z.db.capa", "kadran-2026123T120000Z.db", "x" + testBackup,
	} {
		log := sahteSSH(t, nil)
		if _, err := RestoreBackup(context.Background(), KeyOptions{Host: "root@srv.example"}, name); err == nil {
			t.Errorf("%q kabul edildi", name)
		}
		if calls := cagrilar(t, log); len(calls) != 0 {
			t.Errorf("%q için sunucuya bağlanıldı", name)
		}
	}
	if _, err := RestoreBackup(context.Background(), KeyOptions{Host: "-oProxyCommand=x"}, testBackup); err == nil {
		t.Error("seçenek gibi hedef kabul edildi")
	}
}
