package catalog

import (
	"os/exec"
	"strings"
	"testing"
)

const testDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

func TestFilesPlainImageKeepsItsCommand(t *testing.T) {
	a := App{ID: "memos", Image: "neosmemo/memos:stable", User: 1000, Pin: Pin{Digest: testDigest, Entrypoint: []string{"/run"}, Cmd: []string{"serve"}}}
	files := a.Files()
	want := "FROM neosmemo/memos@" + testDigest + "\nUSER 1000\n"
	if len(files) != 1 || files["memos/Dockerfile"] != want {
		t.Errorf("%q", files)
	}
}

// Kayıt defteri adresindeki port, etiket ayracı sanılmamalı.
func TestFilesKeepsTheRegistryPort(t *testing.T) {
	a := App{ID: "x", Image: "registry.example.org:5000/team/x:1.2", Pin: Pin{Digest: testDigest}}
	if got := a.Files()["x/Dockerfile"]; !strings.HasPrefix(got, "FROM registry.example.org:5000/team/x@sha256:") {
		t.Error(got)
	}
}

func TestFilesOverrideTheCommand(t *testing.T) {
	a := App{ID: "ntfy", Image: "binwiederhier/ntfy:latest", User: 1000, Command: []string{"serve", "a&b"}, Pin: Pin{Digest: testDigest, Entrypoint: []string{"ntfy"}}}
	got := a.Files()["ntfy/Dockerfile"]
	if !strings.HasSuffix(got, "USER 1000\nCMD [\"serve\",\"a&b\"]\n") || strings.Contains(got, "ENTRYPOINT") {
		t.Error(got)
	}
	a.Dockerfile = []string{"RUN chown 1000 /data"}
	if got := a.Files()["ntfy/Dockerfile"]; !strings.Contains(got, "\nUSER 0\nRUN chown 1000 /data\nUSER 1000\n") {
		t.Error(got)
	}
	a.Entrypoint = []string{"/bin/other"}
	a.Command = nil
	if got := a.Files()["ntfy/Dockerfile"]; !strings.HasSuffix(got, "ENTRYPOINT [\"/bin/other\"]\nCMD []\n") {
		t.Error(got)
	}
}

// Giriş betiği taban imajın komutunu korur ve adresi doğru parçalar.
func TestStartScriptSplitsTheAddresses(t *testing.T) {
	a := App{
		ID: "app", Image: "x:1", Pin: Pin{Digest: testDigest, Entrypoint: []string{"entry"}, Cmd: []string{"run"}},
		Connect: map[string]string{
			"OUT": "${db_host}|${db_port}|${db_user}|${db_password}|${db_name}|${db_url}?sslmode=disable",
			"RED": "${redis_host}|${redis_port}|${redis_password}",
		},
		Start: []string{`echo "$OUT $RED"`},
	}
	files := a.Files()
	if got := files["app/Dockerfile"]; !strings.HasSuffix(got, "ENTRYPOINT [\"/bin/sh\",\"/kadran/start.sh\",\"entry\"]\nCMD [\"run\"]\n") {
		t.Error(got)
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh yok") // Windows'ta Git Bash dışında; Linux CI'da her zaman var.
	}
	run := func(env ...string) (string, error) {
		cmd := exec.Command(sh, "-c", files["app/start.sh"], "start", "true")
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	out, err := run("DATABASE_URL=postgresql://app:s3cr3t@db:5432/app", "REDIS_URL=redis://:r3d@redis:6379/0")
	if want := "db|5432|app|s3cr3t|app|postgresql://app:s3cr3t@db:5432/app?sslmode=disable redis|6379|r3d"; err != nil || out != want {
		t.Errorf("%v: %q", err, out)
	}
	if out, err := run("REDIS_URL=redis://:r3d@redis:6379/0"); err == nil || !strings.Contains(out, "this app needs a database") {
		t.Errorf("veritabanı yokken: %v %q", err, out)
	}
}
