package vynk

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/toolrun"
)

// Test ikilisi sahte `vynk` olarak PATH'e kopyalanır: argümanlarını ve
// girdisini dosyaya yazar, istenen çıktıyı ve çıkış kodunu verir.
const (
	fakeDir  = "KADRAN_VYNK_TEST_DIR"
	fakeOut  = "KADRAN_VYNK_TEST_OUT"
	fakeErr  = "KADRAN_VYNK_TEST_ERR"
	fakeExit = "KADRAN_VYNK_TEST_EXIT"
)

const secret = "s3cret-\"%PATH%\"\nşifre "

func TestMain(m *testing.M) {
	if dir := os.Getenv(fakeDir); dir != "" {
		os.Exit(fakeVynk(dir))
	}
	// Bu bilgisayarda gerçekten kurulu olan Vynk hiçbir testte bulunmasın.
	if os.Unsetenv("LOCALAPPDATA") != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func fakeVynk(dir string) int {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 98
	}
	args, err := json.Marshal(os.Args[1:])
	if err != nil {
		return 98
	}
	if os.WriteFile(filepath.Join(dir, "args"), args, 0o600) != nil || os.WriteFile(filepath.Join(dir, "input"), input, 0o600) != nil {
		return 98
	}
	_, _ = os.Stdout.WriteString(os.Getenv(fakeOut))
	_, _ = os.Stderr.WriteString(os.Getenv(fakeErr))
	code, _ := strconv.Atoi(os.Getenv(fakeExit))
	return code
}

type fake struct{ dir string }

func (f fake) ran() bool { _, err := os.Stat(filepath.Join(f.dir, "args")); return err == nil }

func (f fake) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func install(t *testing.T, out string, exit int) fake {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	bin, name := t.TempDir(), "vynk"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), b, 0o700); err != nil { //nolint:gosec // sahte araç çalışabilmeli
		t.Fatal(err)
	}
	f := fake{dir: t.TempDir()}
	before := toolrun.EnvironmentKeys
	toolrun.EnvironmentKeys = append(slices.Clone(before), fakeDir, fakeOut, fakeErr, fakeExit)
	t.Cleanup(func() { toolrun.EnvironmentKeys = before })
	t.Setenv("PATH", bin)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv(fakeDir, f.dir)
	t.Setenv(fakeOut, out)
	t.Setenv(fakeErr, "vynk: "+secret)
	t.Setenv(fakeExit, strconv.Itoa(exit))
	return f
}

func TestNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if Installed() {
		t.Fatal("installed")
	}
	if err := Create(t.Context(), Record{Type: "note", Title: "x", Fields: map[string]string{"notes": "y"}}); !errors.Is(err, ErrNotInstalled) {
		t.Fatal(err)
	}
}

func TestCreateSendsTheValueOnlyOnStdin(t *testing.T) {
	f := install(t, `{"id":"abc"}`, 0)
	if !Installed() {
		t.Fatal("not installed")
	}
	r := Record{Type: "login", Title: "Ghost", App: "ghost", Server: "hetzner", Fields: map[string]string{"username": "admin", "password": secret}}
	if err := Create(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if got := f.read(t, "args"); got != `["create","--stdin-json"]` {
		t.Errorf("args %s", got)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(f.read(t, "input")), &sent); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"type": "login", "title": "Ghost", "kadranApp": "ghost", "kadranServer": "hetzner", "username": "admin", "password": secret}
	if len(sent) != len(want) {
		t.Errorf("sent %d keys, want %d", len(sent), len(want))
	}
	for k, v := range want {
		if sent[k] != v {
			t.Errorf("%s = %q, want %q", k, sent[k], v)
		}
	}
}

func TestCreateRefusesABadRecord(t *testing.T) {
	f := install(t, `{}`, 0)
	for _, r := range []Record{
		{},
		{Type: "login", Title: " ", Fields: map[string]string{"password": "x"}},
		{Type: "card", Title: "x", Fields: map[string]string{"cardNumber": "1"}},
		{Type: "login", Title: "x"},
		{Type: "login", Title: "x", Fields: map[string]string{"password": ""}},
		{Type: "login", Title: "x", Fields: map[string]string{"bridgeExposed": "true"}},
		{Type: "login", Title: "x", Fields: map[string]string{"password": strings.Repeat("x", 2049)}},
	} {
		if err := Create(t.Context(), r); !errors.Is(err, ErrFailed) {
			t.Errorf("%v: %v", r.Title, err)
		}
	}
	if f.ran() {
		t.Error("the tool ran")
	}
}

func TestExitCodes(t *testing.T) {
	for code, want := range map[int]error{1: ErrFailed, 2: ErrFailed, 10: ErrLocked, 11: ErrDenied, 12: ErrExpired, 13: ErrNotFound, 14: ErrNotFound, 99: ErrFailed} {
		install(t, `{"values":{"A":"x"}}`, code)
		_, err := Values(t.Context(), "rec_1", []string{"A"})
		if !errors.Is(err, want) {
			t.Errorf("exit %d: %v, want %v", code, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("exit %d: the error carries the tool's text", code)
		}
	}
}

func TestEnvRecords(t *testing.T) {
	f := install(t, `{"records":[
		{"id":"rec_1","type":"env","title":"Shop","projectApp":"shop","projectTarget":"hetzner","bridgeExposed":true,"fields":[{"name":"API_KEY"},{"name":"bad name","unsupported":true}]},
		{"id":"rec_2","type":"login","title":"Mail","fields":[{"name":"password"}]},
		{"id":"rec_3","type":"env","title":"Empty","fields":[]},
		{"id":"-x","type":"env","title":"Flag","fields":[{"name":"A"}]}]}`, 0)
	got, err := EnvRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "rec_1" || got[0].Title != "Shop" || got[0].App != "shop" || got[0].Server != "hetzner" || !slices.Equal(got[0].Fields, []string{"API_KEY"}) {
		t.Errorf("%+v", got)
	}
	if args := f.read(t, "args"); args != `["list","--json","--type","env"]` {
		t.Errorf("args %s", args)
	}
	for _, out := range []string{"", "{}", "[]", `{"records":[{"id":1}]}`, `{"records":[]} x`} {
		install(t, out, 0)
		if _, err := EnvRecords(t.Context()); !errors.Is(err, ErrFailed) {
			t.Errorf("%q: %v", out, err)
		}
	}
}

func TestValues(t *testing.T) {
	out, err := json.Marshal(map[string]any{"values": map[string]string{"A": secret, "B": ""}})
	if err != nil {
		t.Fatal(err)
	}
	f := install(t, string(out), 0)
	got, err := Values(t.Context(), "rec_1", []string{"A", "B"})
	if err != nil || len(got) != 2 || got["A"] != secret || got["B"] != "" {
		t.Fatalf("%d values, %v", len(got), err)
	}
	if args := f.read(t, "args"); args != `["get","rec_1","--fields","A,B","--json"]` {
		t.Errorf("args %s", args)
	}
	for _, out := range []string{"", "{}", `{"values":{"A":"x"}}`, `{"values":{"A":"x","B":"y","C":"z"}}`, `{"values":{"A":"x","C":"y"}}`, `{"values":{"A":"x","B":2}}`} {
		install(t, out, 0)
		if got, err := Values(t.Context(), "rec_1", []string{"A", "B"}); !errors.Is(err, ErrFailed) || got != nil {
			t.Errorf("%q: %v", out, err)
		}
	}
}

func TestValuesRefusesUnsafeNames(t *testing.T) {
	f := install(t, `{"values":{}}`, 0)
	for _, c := range []struct {
		id     string
		fields []string
	}{
		{"", []string{"A"}}, {"-x", []string{"A"}}, {"a&b", []string{"A"}}, {"a b", []string{"A"}}, {strings.Repeat("a", 129), []string{"A"}},
		{"a\n", []string{"A"}},
		{"a", nil}, {"a", []string{"A", "A"}}, {"a", []string{"A,B"}}, {"a", []string{"1A"}}, {"a", []string{"A|calc"}}, {"a", []string{"A\n"}},
	} {
		if _, err := Values(t.Context(), c.id, c.fields); !errors.Is(err, ErrFailed) {
			t.Errorf("%q %q: %v", c.id, c.fields, err)
		}
	}
	if f.ran() {
		t.Error("the tool ran")
	}
}

func TestCancelled(t *testing.T) {
	install(t, `{}`, 0)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Create(ctx, Record{Type: "note", Title: "x", Fields: map[string]string{"notes": "y"}})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestApprovalTimeIsLongerThanVynks(t *testing.T) {
	if approvalTimeout <= time.Minute || approvalTimeout > 2*time.Minute {
		t.Fatal(approvalTimeout)
	}
}
