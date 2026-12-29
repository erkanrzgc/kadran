package cli

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/erkanrzgc/kadran/internal/catalog"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	freeSslip = "web.203-0-113-10.sslip.io"
	freeNip   = "web.203-0-113-10.nip.io"
)

func TestAutoDomainGivesAFreeAddress(t *testing.T) {
	right := []string{"203.0.113.10"}
	for name, tc := range map[string]struct {
		res  cliResolver
		want string
	}{
		"ilk hizmet":              {cliResolver{"ip4 " + freeSslip: right, "ip4 " + freeNip: right}, freeSslip},
		"ilki cevap vermiyor":     {cliResolver{"ip4 " + freeNip: right}, freeNip},
		"ilki başka yeri veriyor": {cliResolver{"ip4 " + freeSslip: {"198.51.100.7"}, "ip4 " + freeNip: right}, freeNip},
	} {
		t.Run(name, func(t *testing.T) {
			rpc := &fakeRedirectRPC{}
			c, _, stderr := redirectCLI(tc.res, rpc)
			code := c.runAppCreate(t.Context(), []string{"-repo", "github.com/u/r", "-domain", "auto", "web", "kimse@203.0.113.10"})
			if code != ExitOK || rpc.created.GetDomain() != tc.want {
				t.Fatalf("çıkış %d, alan adı %q\n%s", code, rpc.created.GetDomain(), stderr)
			}
			if !strings.Contains(stderr.String(), tc.want) || !strings.Contains(stderr.String(), "certificate limit") {
				t.Errorf("sınır söylenmedi:\n%s", stderr)
			}
		})
	}
}

func TestAutoDomainStopsWithoutAUsableAddress(t *testing.T) {
	for name, tc := range map[string]struct{ target, want string }{
		"özel adres":     {"kimse@10.0.0.5", "public IPv4"},
		"çözülmüyor":     {"kimse@203.0.113.10", "could be looked up"},
		"yerel bağlantı": {"unix:///run/kadran/kadrand.sock", "public IPv4"},
	} {
		c, _, stderr, dials := dnsTestCLI(cliResolver{})
		code := c.runAppCreate(t.Context(), []string{"-repo", "github.com/u/r", "-domain", "auto", "web", tc.target})
		if code == ExitOK || *dials != 0 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%s: çıkış %d, bağlantı %d\n%s", name, code, *dials, stderr)
		}
	}
}

// Mağaza uygulaması kendi adresini ayarında taşır: alan adı değişince o da
// değişmeli, yoksa giriş ve bağlantılar eski adrese gider.
func TestUpdateMovesTheStoreAppsOwnAddress(t *testing.T) {
	recipe, key := catalog.App{}, ""
	for _, a := range catalog.All() {
		for k := range a.AddressEnv("x.example.com") {
			recipe, key = a, k
			break
		}
	}
	if key == "" {
		t.Fatal("adres taşıyan tarif yok")
	}
	spec := &kadranv1.AppSpec{AppId: "web", Www: proto.Bool(false), Domain: freeSslip,
		GitHost: catalog.GitHost, GitOwner: catalog.GitOwner, GitRepo: catalog.GitRepo, GitBranch: catalog.GitBranch, DockerfilePath: recipe.DockerfilePath(), Env: map[string]string{key: ""}}
	update := func(show *kadranv1.AppSpec, extra ...string) (*fakeRedirectRPC, string) {
		t.Helper()
		rpc := &fakeRedirectRPC{show: show}
		c, out, stderr := redirectCLI(cliResolver{"ip4 app.example.com": {"203.0.113.10"}}, rpc)
		args := append([]string{"-domain", "app.example.com"}, extra...)
		if code := c.runAppUpdate(t.Context(), append(args, "web", "kimse@203.0.113.10")); code != ExitOK {
			t.Fatalf("çıkış %d\n%s", code, stderr)
		}
		return rpc, out.String()
	}

	rpc, out := update(spec)
	if got, want := rpc.updated.GetEnv()[key], recipe.AddressEnv("app.example.com")[key]; got != want {
		t.Errorf("%s = %q, beklenen %q", key, got, want)
	}
	if !strings.Contains(out, "kadran deploy web kimse@203.0.113.10") {
		t.Errorf("dağıtım gerektiği söylenmedi:\n%s", out)
	}
	if rpc, _ = update(spec, "-env", key+"=benim"); rpc.updated.GetEnv()[key] != "benim" {
		t.Errorf("kullanıcının değeri ezildi: %q", rpc.updated.GetEnv()[key])
	}

	own := proto.CloneOf(spec)
	own.GitOwner = "someone"
	if rpc, _ = update(own); len(rpc.updated.GetEnv()) != 0 {
		t.Errorf("mağazadan olmayan uygulamanın ayarına dokunuldu: %v", rpc.updated.GetEnv())
	}
}
