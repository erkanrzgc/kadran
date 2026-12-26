package vercel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const sites = `{"projects":[{"id":"prj_abc","name":"my-site","targets":{"production":{"id":"dpl_now","readyState":"READY","createdAt":40,"alias":["x.vercel.app","example.org","other.org"],"meta":{"githubCommitMessage":"first\r\nsecret","githubCommitAuthorEmail":"private"}}}}],"pagination":{"next":1}}`
const history = `{"deployments":[
{"uid":"dpl_new","state":"READY","created":50,"target":"production"},
{"uid":"dpl_now","state":"READY","created":40,"target":"production"},
{"uid":"dpl_bad","state":"ERROR","created":30,"target":"production"},
{"uid":"dpl_old","state":"READY","created":20,"target":"production","meta":{"githubCommitAuthorEmail":"private"}},
{"uid":"dpl_first","state":"READY","created":10,"target":"production"}]}`

func TestMain(m *testing.M) {
	if os.Getenv("FAKE_VC") == "1" {
		os.Exit(fakeCLI())
	}
	environmentKeys = append(environmentKeys, "FAKE_VC", "SIGNAL", "MODE", "SITES", "HISTORY")
	os.Exit(m.Run())
}

func fakeCLI() int {
	if os.Args[1] == "child" {
		if os.WriteFile(os.Getenv("SIGNAL"), []byte("up"), 0600) != nil {
			return 9
		}
		time.Sleep(time.Second)
		if os.WriteFile(os.Getenv("SIGNAL"), []byte("orphan"), 0600) != nil {
			return 9
		}
		return 0
	}
	wd, _ := os.Getwd()
	entries, e := os.ReadDir(wd)
	if e != nil || len(entries) != 0 || os.Getenv("VERCEL_TOKEN") != "" {
		return 9
	}
	switch os.Getenv("MODE") {
	case "timeout":
		fmt.Fprint(os.Stderr, "Error: timed out waiting for rollback")
		return 1
	case "lost":
		fmt.Fprint(os.Stderr, "ECONNRESET private")
		return 1
	case "plan":
		fmt.Fprint(os.Stderr, "Hobby plan only supports previous deployment")
		return 1
	case "deny":
		fmt.Fprint(os.Stderr, "Error: forbidden private")
		return 1
	case "auth":
		fmt.Fprint(os.Stderr, "private No existing credentials found")
		return 1
	case "expired":
		fmt.Print("Error: The specified token is not valid.")
		return 1
	case "fail":
		fmt.Print("The specified token is not valid for this operation")
		return 2
	case "big":
		fmt.Print(strings.Repeat(" ", 5<<20) + sites)
		return 0
	case "stderr":
		fmt.Fprint(os.Stderr, strings.Repeat("x", 5<<20))
	case "wait":
		c := exec.Command(os.Args[0], "child")
		if c.Start() != nil {
			return 8
		}
		time.Sleep(10 * time.Second)
	}
	switch strings.Join(os.Args[1:], " ") {
	case "redeploy dpl_now --no-wait --target production --no-color --non-interactive", "promote dpl_new --yes --timeout 60s --no-color --non-interactive", "rollback dpl_old --yes --timeout 60s --no-color --non-interactive":
		return 0
	case "api /v9/projects?limit=100 --raw --no-color --non-interactive":
		fmt.Print(os.Getenv("SITES"))
	case "ls a.b --environment production --format json --no-color --non-interactive", "ls my-site --environment production --format json --no-color --non-interactive":
		fmt.Print(os.Getenv("HISTORY"))
	default:
		return 3
	}
	return 0
}

func install(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fake cli")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "vercel"
	if runtime.GOOS == "windows" {
		name = "vercel.cmd"
		err = os.WriteFile(filepath.Join(dir, name), []byte("@echo off\r\n\""+exe+"\" %*\r\n"), 0600)
	} else {
		err = os.Symlink(exe, filepath.Join(dir, name))
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_VC", "1")
	t.Setenv("PATH", dir)
	t.Setenv("VERCEL_TOKEN", "sentinel")
	t.Setenv("SITES", sites)
	t.Setenv("HISTORY", history)
	t.Setenv("MODE", "")
	return dir
}

func TestRead(t *testing.T) {
	dir := install(t)
	t.Setenv("VERCEL_PROJECT_ID", "prj_unrelated")
	for _, entry := range environment() {
		if strings.HasPrefix(strings.ToUpper(entry), "VERCEL_") {
			t.Fatal("inherited Vercel settings")
		}
	}
	path, e := Find()
	if e != nil || filepath.Dir(path) != dir {
		t.Fatal(path, e)
	}
	p, e := Projects(t.Context())
	if e != nil || len(p.Projects) != 1 || !p.Incomplete {
		t.Fatal(p, e)
	}
	s := p.Projects[0]
	if s.Address != "example.org" || s.Production.CommitMessage != "first" || s.Production.CreatedAt != 40 {
		t.Fatal(s)
	}
	d, e := Deployments(t.Context(), "my-site")
	if e != nil || len(d) != 5 {
		t.Fatal(d, e)
	}
	for _, x := range d {
		if x.RollbackEligible != (x.ID == "dpl_old") {
			t.Fatal(d)
		}
	}
	b, _ := json.Marshal([]any{p, d})
	if strings.Contains(string(b), "private") || strings.Contains(string(b), "secret") {
		t.Fatal("unexpected metadata")
	}
	t.Chdir(dir)
	if _, e = Find(); !errors.Is(e, ErrNotInstalled) {
		t.Fatal(e)
	}
}

func TestErrors(t *testing.T) {
	install(t)
	for mode, want := range map[string]error{"expired": ErrNotSignedIn, "auth": ErrNotSignedIn, "fail": ErrFailed, "big": ErrResponse, "stderr": ErrResponse} {
		t.Setenv("MODE", mode)
		if _, e := Projects(t.Context()); !errors.Is(e, want) {
			t.Fatal(mode, e)
		}
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, e := Projects(ctx); !errors.Is(e, ErrTimeout) {
		t.Fatal(e)
	}
}

func TestCancelTree(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		checkCancelTree(t, func(ctx context.Context) error { _, e := Projects(ctx); return e }, ErrCancelled)
	})
	t.Run("write", func(t *testing.T) {
		checkCancelTree(t, func(ctx context.Context) error { return Rollback(ctx, "dpl_old") }, ErrUnknown)
	})
}
func checkCancelTree(t *testing.T, op func(context.Context) error, want error) {
	install(t)
	file := filepath.Join(t.TempDir(), "signal")
	t.Setenv("SIGNAL", file)
	t.Setenv("MODE", "wait")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- op(ctx) }()
	limit := time.Now().Add(5 * time.Second)
	for {
		if b, _ := os.ReadFile(file); string(b) == "up" {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("child missing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case e := <-done:
		if !errors.Is(e, want) {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still running")
	}
	time.Sleep(1100 * time.Millisecond)
	if b, _ := os.ReadFile(file); string(b) != "up" {
		t.Fatal("child survived")
	}
}

func TestReject(t *testing.T) {
	install(t)
	// cmd.exe, .cmd dosyasına giderken metni yeniden yorumlar. Sabit seçenekler dışında
	// yalnız bu süzgeçten geçen ad argv'ye girer. Yazma komutlarında kimlik ayrıca doğrulanır.
	for _, v := range []string{"-help", "a&b", "a|b", "%PATH%", "a!b", "a b", "a\nx", "a\"", "a^b", "a>", "a/b", "$(id)", ".bad", ""} {
		if _, e := Deployments(t.Context(), v); !errors.Is(e, ErrInvalidName) {
			t.Fatal(v, e)
		}
		if validID(v, "dpl_") || validID("dpl_"+v, "dpl_") {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"{}", `{"projects":[],"pagination":{}}`, sites + "!"} {
		if _, e := parseProjects([]byte(v)); !errors.Is(e, ErrResponse) {
			t.Fatal(v, e)
		}
	}
}

func TestPartial(t *testing.T) {
	s := strings.Replace(sites, "example.org", `*.example.org",42,"evil.org@other.org`, 1)
	s = strings.Replace(s, "next\":1", "next\":null", 1)
	s = strings.Replace(s, "[", `[{"id":"prj_a","name":"a.b"},{"id":"prj_b","name":"b","targets":{}},`, 1)
	p, e := parseProjects([]byte(s))
	if e != nil || p.Incomplete || len(p.Projects) != 3 || p.Projects[0].Production != nil || p.Projects[2].Address != "other.org" {
		t.Fatal(p, e)
	}
	for _, bad := range []string{`42`, `{"name":3}`, `{"id":"prj_bad","name":"bad","targets":{"production":{}}}`, `{"id":"prj_cc","name":".bad"}`} {
		p, e = parseProjects([]byte(strings.Replace(s, "[", "["+bad+",", 1)))
		if e != nil || !p.Incomplete || len(p.Projects) != 3 {
			t.Fatal(p, e)
		}
	}
	if validID("dpl_a.b", "dpl_") {
		t.Fatal("ID")
	}
}

func TestParent(t *testing.T) {
	install(t)
	dir := t.TempDir()
	for _, k := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(k, dir)
	}
	if e := os.Mkdir(filepath.Join(dir, ".vercel"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := Projects(t.Context()); e != nil {
		t.Error(e)
	}
	if _, e := Deployments(t.Context(), "a.b"); e != nil {
		t.Error(e)
	}
}

func TestWrites(t *testing.T) {
	install(t)
	if e := Redeploy(t.Context(), "dpl_now"); e != nil {
		t.Fatal(e)
	}
	if e := Rollback(t.Context(), "dpl_old"); e != nil {
		t.Fatal(e)
	}
	if e := Promote(t.Context(), "dpl_new"); e != nil {
		t.Fatal(e)
	}
	for _, op := range []func(context.Context, string) error{Redeploy, Rollback, Promote} {
		for _, id := range []string{"--help", "dpl_bad&x", "dpl_a.b", "dpl_.", ""} {
			if !errors.Is(op(t.Context(), id), ErrInvalidName) {
				t.Fatal(id)
			}
		}
	}
	for mode, want := range map[string]error{"timeout": ErrUnknown, "lost": ErrUnknown, "plan": ErrPlan, "deny": ErrRefused} {
		t.Setenv("MODE", mode)
		if e := Promote(t.Context(), "dpl_new"); !errors.Is(e, want) {
			t.Fatal(mode, e)
		}
		if e := Rollback(t.Context(), "dpl_old"); !errors.Is(e, want) {
			t.Fatal(mode, e)
		}
	}
}
