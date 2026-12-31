package bootstrap

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const gitlabGizli = "glpat-GIZLI_gizli.gizli0"

func TestGitLabErrorsSayWhatToDo(t *testing.T) {
	for code, want := range map[int]string{
		gitlabOldServer:     "kadran bootstrap",
		gitlabBadToken:      "glpat-",
		gitlabRejected:      "rejected this token",
		gitlabTooBroad:      "fine-grained token",
		gitlabNoBroker:      "did not start on this server",
		sshTransportFailure: "could not connect to the server",
		1:                   "sebep",
	} {
		if err := gitlabError("connect", false, code, "sebep"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v, want %q", code, err, want)
		}
	}
	if err := gitlabError("connect", false, 0, "warning"); err != nil {
		t.Errorf("success became an error: %v", err)
	}
	if err := gitlabError("connect", false, gitlabNoBroker, ""); !strings.Contains(err.Error(), "not installed") {
		t.Error(err)
	}
}

// Anahtar yalnız standart girdiden ve ancak uzakta root olunduğu görüldükten
// sonra gider; uzak uç geri yazsa bile gösterilmez.
func TestGitLabTokenIsSentOnlyToRoot(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv(fakeSSHEnv, "1")
	t.Setenv(fakeSSHLogEnv, log)
	opts := KeyOptions{Host: "root@sunucu", Command: func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		if strings.Contains(strings.Join(args, " "), gitlabGizli) {
			t.Error("anahtar argümana yazıldı")
		}
		return exec.CommandContext(ctx, os.Args[0], args...) //nolint:gosec // test ikilisi kendini ssh yerine koşturur
	}}
	calls := func() string {
		b, _ := os.ReadFile(log) //nolint:gosec // testin kendi dosyası
		_ = os.Remove(log)
		return string(b)
	}

	t.Setenv(fakeGitLabOutEnv, "expires 2027-03-01")
	day, err := ConnectGitLab(t.Context(), opts, gitlabGizli)
	if err != nil || day != "2027-03-01" {
		t.Fatalf("%q, %v", day, err)
	}
	if got := calls(); got != "yetki\ngitlab connect 24\n" {
		t.Fatalf("çağrılar:\n%s", got)
	}
	for _, out := range []string{"", "expires \x1b[31m", "expires", "2027-03-01"} {
		t.Setenv(fakeGitLabOutEnv, out)
		if day, err = ConnectGitLab(t.Context(), opts, gitlabGizli); err != nil || day != "" {
			t.Errorf("%q: %q, %v", out, day, err)
		}
	}
	calls()

	t.Setenv(fakeGitLabRCEnv, "1")
	if _, err = ConnectGitLab(t.Context(), opts, gitlabGizli); err == nil || strings.Contains(err.Error(), "GIZLI") || !strings.Contains(err.Error(), "[hidden]") {
		t.Errorf("uzak hata: %v", err)
	}
	t.Setenv(fakeGitLabRCEnv, "0")
	calls()

	if err := DisconnectGitLab(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	if got := calls(); got != "gitlab disconnect 0\n" {
		t.Fatalf("çağrılar:\n%s", got)
	}

	if _, err = ConnectGitLab(t.Context(), opts, "GIZLI"); err == nil || strings.Contains(err.Error(), "GIZLI") || calls() != "" {
		t.Errorf("anahtar olmayan değer: %v", err)
	}
	t.Setenv(fakeSSHUIDEnv, "998")
	if _, err = ConnectGitLab(t.Context(), opts, gitlabGizli); err == nil || !strings.Contains(err.Error(), "is not root") {
		t.Fatalf("hata: %v", err)
	}
	if got := calls(); strings.Contains(got, "gitlab") {
		t.Fatalf("root olmayan hesaba anahtar gitti:\n%s", got)
	}
}
