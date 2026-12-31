package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/servers"
)

const (
	hetznerTarget = "kadran-client@203.0.113.10"
	gcpTarget     = "kadran-client@198.51.100.7"
)

func savedList() []servers.Server {
	return []servers.Server{
		{Name: "hetzner", Target: hetznerTarget, Admin: "root@203.0.113.10"},
		{Name: "gcp", Target: gcpTarget, Admin: "ops@198.51.100.7", Sudo: true},
		{Name: "noadmin", Target: "kadran-client@192.0.2.5"},
	}
}

func loadSaved() ([]servers.Server, error) { return savedList(), nil }

func TestExpandServerFlag(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"status -s hetzner", "status " + hetznerTarget},
		{"deploy -s gcp blog", "deploy blog " + gcpTarget},
		{"app list --s=hetzner", "app list " + hetznerTarget},
		{"logs -s=gcp -tail 5 blog", "logs -tail 5 blog " + gcpTarget},
		{"bootstrap -s gcp", "bootstrap -sudo ops@198.51.100.7"},
		{"bootstrap -s hetzner", "bootstrap root@203.0.113.10"},
		{"bootstrap -s gcp -sudo=false", "bootstrap -sudo -sudo=false ops@198.51.100.7"},
		{"key list -s hetzner", "key list root@203.0.113.10"},
		{"key add -s gcp -deploy blog k.pub", "key add -sudo -deploy blog k.pub ops@198.51.100.7"},
		{"vault save -s gcp -again", "vault save -sudo -again ops@198.51.100.7"},
		{"backup restore -s gcp kadran-20261230T120000Z.db", "backup restore -sudo kadran-20261230T120000Z.db ops@198.51.100.7"},
		{"uninstall -s gcp -keep-data", "uninstall -sudo -keep-data ops@198.51.100.7"},
		{"totp reset -s gcp", "totp reset -sudo ops@198.51.100.7"},
		{"totp status -s gcp", "totp status " + gcpTarget},
		{"gitlab connect -s gcp", "gitlab connect -sudo ops@198.51.100.7"},
		{"gitlab status -s gcp", "gitlab status " + gcpTarget},
		{"notify telegram -s hetzner", "notify telegram root@203.0.113.10"},
		{"notify test gmail -s gcp", "notify test -sudo gmail ops@198.51.100.7"},
		// Yardım bağlanmaz: yönetici hedefi olmayan kayıtta da çıkar, hedef eklenmez.
		{"notify gmail -h -s noadmin", "notify gmail -h"},
		{"key add --help -s noadmin", "key add --help"},
		{"status", "status"},
		{"status hetzner", "status hetzner"},
		{"status -- -s hetzner", "status -- -s hetzner"},
	} {
		got, name, err := expandServerFlag(strings.Fields(tc.in), loadSaved)
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%q → %q, beklenen %q", tc.in, strings.Join(got, " "), tc.want)
		}
		if strings.Contains(tc.in, "-s") && !strings.Contains(tc.in, "--") && name == "" {
			t.Errorf("%q: ad dönmedi", tc.in)
		}
	}
}

// Yönetici sınıfındaki her komut kaydın yönetici hedefine gider: yeni bir komut
// unutulursa -s onu yetkisiz kadran-client hesabına yollardı.
func TestEveryRootCommandUsesAdminTarget(t *testing.T) {
	var n int
	var walk func(path []string, cmds []Command)
	walk = func(path []string, cmds []Command) {
		for _, cmd := range cmds {
			at := append(slices.Clone(path), cmd.Name)
			walk(at, cmd.Subs)
			if cmd.Class != ClassRoot || len(cmd.Subs) > 0 {
				continue
			}
			n++
			line := append(slices.Clone(at), "-s", "gcp")
			got, _, err := expandServerFlag(line, loadSaved)
			want := strings.Join(at, " ") + " -sudo ops@198.51.100.7"
			if err != nil || strings.Join(got, " ") != want {
				t.Errorf("%v → %q (%v), beklenen %q", line, got, err, want)
			}
		}
	}
	walk(nil, tree())
	if n < 8 {
		t.Fatalf("yalnız %d yönetici komutu bulundu", n)
	}
}

func TestExpandServerFlagErrors(t *testing.T) {
	for _, tc := range []struct {
		in    string
		usage bool
		want  string
	}{
		{"status -s hetzner -s gcp", true, "-s"},
		{"status -s", true, "-s"},
		{"version -s hetzner", true, "version"},
		{"server list -s hetzner", true, "server"},
		{"sidecar -s hetzner", true, "sidecar"},
		{"bootstrap -s noadmin", false, "-admin"},
		{"notify gmail -s noadmin -- -h", false, "-admin"},
		{"status -s Hetzner", false, "hetzner"},
		{"status -s hetz", false, "hetzner"},
	} {
		_, _, err := expandServerFlag(strings.Fields(tc.in), loadSaved)
		var sfe *serverFlagError
		if !errors.As(err, &sfe) {
			t.Errorf("%q: hata %v, *serverFlagError değil", tc.in, err)
			continue
		}
		if sfe.usage != tc.usage || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: usage=%v hata %q (beklenen usage=%v, %q içermeli)", tc.in, sfe.usage, err, tc.usage, tc.want)
		}
	}
}

// savedCLI, savedList'in kayıtlı olduğu geçici bir listesi olan cli.
func savedCLI(t *testing.T) (*cli, *bytes.Buffer) {
	t.Helper()
	c, _, errOut := newTestCLI("")
	c.servers = servers.Store{Path: filepath.Join(t.TempDir(), "kadran", "servers.json")}
	if _, err := c.servers.Update(func([]servers.Server) ([]servers.Server, error) { return savedList(), nil }); err != nil {
		t.Fatal(err)
	}
	return c, errOut
}

// flagCLI, savedCLI'a bağlanılan hedefleri kaydeden bir dial ekler.
func flagCLI(t *testing.T) (*cli, *[]string, *bytes.Buffer) {
	t.Helper()
	c, errOut := savedCLI(t)
	var dialed []string
	c.dial = func(_ context.Context, raw string) (*client.Client, *kadranv1.PingResponse, error) {
		dialed = append(dialed, raw)
		return nil, nil, errors.New("test: bağlantı yok")
	}
	return c, &dialed, errOut
}

func writeServersFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestServerFlagWithTargetNeverDials(t *testing.T) {
	for _, cmd := range []string{
		"status", "alarms", "app list", "app show blog", "app delete blog",
		"app update -domain a.example.com blog", "deploy blog", "rollback blog", "logs blog",
		"prune blog", "backup list", "backup create", "audit list", "audit verify",
		"db create blog", "db status blog", "db backup blog", "db backups blog", "db restore blog 20261225T223000Z", "db upgrade blog", "db delete blog", "domain check example.com", "login", "logout", "totp status",
	} {
		c, dialed, _ := flagCLI(t)
		// -s komutun hemen ardında, fazladan hedef sonda: kullanıcının yazacağı biçim.
		words := strings.Fields(cmd)
		head := 1
		if slices.Contains([]string{"app", "backup", "audit", "db", "domain", "totp"}, words[0]) {
			head = 2
		}
		args := slices.Concat(words[:head], []string{"-s", "hetzner"}, words[head:], []string{"kadran-client@other"})
		code := c.run(t.Context(), args)
		if code != ExitUsage {
			t.Errorf("%q: çıkış %d, beklenen kullanım hatası", strings.Join(args, " "), code)
		}
		if len(*dialed) != 0 {
			t.Errorf("%q: bağlanıldı: %v", strings.Join(args, " "), *dialed)
		}
	}
}

// Kök yolu (bootstrap, key, totp reset) connect'ten geçmez: -s ile birlikte
// başka bir hedef yazılırsa root başka bir makinede çalışırdı. Hem run()
// üzerinden hem de sayı denetimini atlayan doğrudan çağrıyla sınanır; ikinci
// kilit kayıtlı yönetici hedefinden başkasını reddetmeli.
func adminCLI(t *testing.T) (*cli, *bytes.Buffer, *sahteAnahtarlar, *bool) {
	t.Helper()
	c, errOut := savedCLI(t)
	out := &bytes.Buffer{}
	c.stdout = out
	keys := &sahteAnahtarlar{}
	c.keys = keys
	c.vault = &fakeVault{missing: true}
	reset := false
	c.restoreBackup = func(context.Context, bootstrap.KeyOptions, string) (string, error) {
		reset = true
		return "", nil
	}
	c.totpReset = func(context.Context, bootstrap.KeyOptions, io.Writer) error {
		reset = true
		return nil
	}
	c.remover = &fakeRemover{called: &reset}
	_ = errOut
	return c, out, keys, &reset
}

func TestAdminCommandsWithTargetNeverRun(t *testing.T) {
	for _, args := range [][]string{
		{"bootstrap", "-s", "hetzner", "root@other"},
		{"key", "list", "-s", "hetzner", "root@other"},
		{"key", "add", "-s", "hetzner", "-deploy", "blog", "k.pub", "root@other"},
		{"key", "remove", "-s", "hetzner", "SHA256:x", "root@other"},
		{"totp", "reset", "-s", "hetzner", "root@other"},
		{"vault", "save", "-s", "hetzner", "root@other"},
		{"backup", "restore", "-s", "hetzner", "kadran-20261230T120000Z.db", "root@other"},
		{"leftovers", "list", "-s", "hetzner", "root@other"},
		{"leftovers", "remove", "-s", "hetzner", "blog", "root@other"},
		{"leftovers", "remove", "-s", "hetzner", "-all", "root@other"},
		{"uninstall", "-s", "hetzner", "-delete-data", "root@other"},
	} {
		c, out, keys, reset := adminCLI(t)
		if code := c.run(t.Context(), args); code == ExitOK {
			t.Errorf("%v geçti", args)
		}
		if strings.Contains(out.String(), "Kadran install") || keys.opts.Host != "" || *reset {
			t.Errorf("%v: kök yolunda çalıştı (out=%q keys=%+v reset=%v)", args, out, keys.opts, *reset)
		}
	}
}

func TestAdminGuardRefusesOtherTarget(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(c *cli) int
	}{
		{"bootstrap", func(c *cli) int { return c.runBootstrap(t.Context(), []string{"root@other"}) }},
		{"key list", func(c *cli) int { return c.runKey(t.Context(), []string{"list", "root@other"}) }},
		{"totp reset", func(c *cli) int { return c.runTotp(t.Context(), []string{"reset", "root@other"}) }},
		{"vault save", func(c *cli) int { return c.runVault(t.Context(), []string{"save", "root@other"}) }},
		{"backup restore", func(c *cli) int {
			return c.runBackup(t.Context(), []string{"restore", "kadran-20261230T120000Z.db", "root@other"})
		}},
		{"leftovers list", func(c *cli) int { return c.runLeftovers(t.Context(), []string{"list", "root@other"}) }},
		{"leftovers remove", func(c *cli) int { return c.runLeftovers(t.Context(), []string{"remove", "blog", "root@other"}) }},
		{"uninstall", func(c *cli) int { return c.runUninstall(t.Context(), []string{"-delete-data", "root@other"}) }},
	} {
		c, out, keys, reset := adminCLI(t)
		// run() -s'yi çözmüş gibi: sayı denetimi geçer, yalnız ikinci kilit kalır.
		c.serverName, c.serverTarget = "hetzner", "root@203.0.113.10"
		if code := tc.run(c); code == ExitOK {
			t.Errorf("%s geçti", tc.name)
		}
		if strings.Contains(out.String(), "Kadran install") || keys.opts.Host != "" || *reset {
			t.Errorf("%s: kayıtlı olmayan hedefte çalıştı (out=%q keys=%+v reset=%v)", tc.name, out, keys.opts, *reset)
		}
	}
}

func TestServerFlagWithTargetSaysWhy(t *testing.T) {
	c, errOut := savedCLI(t)
	if code := c.run(t.Context(), []string{"status", "-s", "hetzner", "kadran-client@other"}); code != ExitUsage {
		t.Fatalf("çıkış %d", code)
	}
	if !strings.Contains(errOut.String(), "-s hetzner already names the server") {
		t.Errorf("neden söylenmedi:\n%s", errOut)
	}
}

func TestServerFlagExactName(t *testing.T) {
	for _, name := range []string{"Hetzner", "hetz", "hetzner2"} {
		c, errOut := savedCLI(t)
		dialed := false
		c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
			dialed = true
			return nil, nil, errors.New("test")
		}
		if code := c.run(t.Context(), []string{"status", "-s", name}); code != ExitError {
			t.Errorf("%q: çıkış %d", name, code)
		}
		if dialed {
			t.Errorf("%q: benzer ada bağlanıldı", name)
		}
		if !strings.Contains(errOut.String(), "hetzner, gcp, noadmin") {
			t.Errorf("%q: kayıtlı adlar söylenmedi:\n%s", name, errOut)
		}
	}
}

func TestServerFlagDialsSavedTarget(t *testing.T) {
	c, dialed, _ := flagCLI(t)
	c.run(t.Context(), []string{"status", "-s", "hetzner"})
	if !slices.Equal(*dialed, []string{hetznerTarget}) {
		t.Fatalf("bağlanılan %v, beklenen %s", *dialed, hetznerTarget)
	}
}

func TestServerFlagBadFileNeverDials(t *testing.T) {
	c, _, _ := newTestCLI("")
	c.servers = servers.Store{Path: filepath.Join(t.TempDir(), "kadran", "servers.json")}
	writeServersFile(t, c.servers.Path, `{"version":1,"servers":[{"name":"evil","target":"-oProxyCommand=calc@x"}]}`)
	dialed := false
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		dialed = true
		return nil, nil, errors.New("test")
	}
	if code := c.run(t.Context(), []string{"status", "-s", "evil"}); code != ExitError {
		t.Errorf("çıkış %d", code)
	}
	if dialed {
		t.Error("bozuk kayıtla bağlanıldı")
	}
}

// Uygulama adı unutulursa kayıtlı hedef ad yerine geçer ve hedef boş kalır;
// boş hedef yerel soket demek. connect bunu kayıtlı hedefle karşılaştırıp
// durdurmalı: hiçbir bağlantı denenmez.
func TestDeployWithoutAppNeverDialsElsewhere(t *testing.T) {
	for _, cmd := range [][]string{
		{"deploy", "-s", "hetzner"}, {"rollback", "-s", "hetzner"}, {"logs", "-s", "hetzner"},
		{"prune", "-s", "hetzner"}, {"app", "show", "-s", "hetzner"}, {"app", "delete", "-s", "hetzner"},
	} {
		c, dialed, errOut := flagCLI(t)
		if code := c.run(t.Context(), cmd); code == ExitOK {
			t.Errorf("%v geçti", cmd)
		}
		if len(*dialed) != 0 {
			t.Errorf("%v: bağlanıldı: %q\n%s", cmd, *dialed, errOut)
		}
	}
}

func TestSessionHintUsesServerFlag(t *testing.T) {
	c, errOut := savedCLI(t)
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		return nil, nil, status.Error(codes.Unauthenticated, `session expired: sign in again with "kadran login"`)
	}
	c.run(t.Context(), []string{"status", "-s", "hetzner"})
	if !strings.Contains(errOut.String(), "kadran login -s hetzner") {
		t.Errorf("ipucu -s kullanmıyor:\n%s", errOut)
	}
}
