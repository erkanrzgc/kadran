package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/cloudflare"
	"github.com/erkanrzgc/kadran/internal/domaincheck"
	"github.com/erkanrzgc/kadran/internal/domaincheck/dnstest"
	"github.com/erkanrzgc/kadran/internal/localsecret"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const (
	cfToken = "cf-test-token-0123456789"
	cfZone  = "0123456789abcdef0123456789abcdef"
)

// fakeCloudflare, tek bölgeli bir hesap: records adın bugünkü satırları,
// added eklenenler. Eklenen kayıt res'e yazılır ki önkontrol onu görsün.
type fakeCloudflare struct {
	res     cliResolver
	records string
	refuse  bool
	// keepCache: eklenen kayıt res'te görünmez (eski yerel önbellek).
	keepCache bool
	noZone    bool
	added     []map[string]any
}

func (f *fakeCloudflare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("Authorization") != "Bearer "+cfToken:
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"success":false,"errors":[{"message":"Invalid API Token"}]}`)
	case r.URL.Path == "/zones" && f.noZone:
		fmt.Fprint(w, `{"success":true,"result":[]}`)
	case r.URL.Path == "/zones":
		fmt.Fprintf(w, `{"success":true,"result":[{"id":%q,"name":"example.com","status":"active"}]}`, cfZone)
	case r.Method == http.MethodPost && f.refuse:
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"success":false,"errors":[{"message":"Authentication error"}]}`)
	case r.Method == http.MethodPost:
		var rec map[string]any
		_ = json.NewDecoder(r.Body).Decode(&rec)
		f.added = append(f.added, rec)
		if !f.keepCache {
			f.res[fmt.Sprintf("ip4 %v", rec["name"])] = []string{fmt.Sprint(rec["content"])}
		}
		fmt.Fprint(w, `{"success":true,"result":{}}`)
	default:
		fmt.Fprintf(w, `{"success":true,"result":[%s]}`, f.records)
	}
}

func cloudflareCLI(t *testing.T, f *fakeCloudflare, stdin string) (c *cli, stdout, stderr *bytes.Buffer, dials *int) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	if f.res == nil {
		f.res = cliResolver{}
	}
	c, stdout, stderr, dials = dnsTestCLI(f.res)
	n := dials
	c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
		*n++
		return client.NewWithRPC(roomyServer()), nil, nil
	}
	c.stdin = strings.NewReader(stdin)
	c.nsResolver = cliNS{"example.com": {"ada.ns.cloudflare.com", "bob.ns.cloudflare.com"}}
	c.secrets = localsecret.Store{Dir: t.TempDir()}
	c.cloudflareAPI = srv.URL
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c, stdout, stderr, dials
}

func connected(t *testing.T, c *cli) {
	t.Helper()
	if err := c.secrets.Save(cloudflare.SecretName, []byte(cfToken)); err != nil {
		t.Fatal(err)
	}
}

func createApp(t *testing.T, c *cli, extra ...string) int {
	t.Helper()
	args := append([]string{"-repo", "github.com/u/r", "-domain", "app.example.com"}, extra...)
	return c.runAppCreate(t.Context(), append(args, "web", "kimse@203.0.113.10"))
}

func TestCloudflareAddsTheMissingRecord(t *testing.T) {
	f := &fakeCloudflare{records: `{"type":"TXT","name":"app.example.com","content":"x"}`}
	c, stdout, stderr, dials := cloudflareCLI(t, f, "")
	connected(t, c)

	_ = createApp(t, c)

	if len(f.added) != 1 || f.added[0]["type"] != "A" || f.added[0]["name"] != "app.example.com" ||
		f.added[0]["content"] != "203.0.113.10" || f.added[0]["proxied"] != false {
		t.Fatalf("eklenen %v\n%s", f.added, stderr)
	}
	if *dials != 1 {
		t.Errorf("kayıt eklendi ama kuruluma geçilmedi (%d)\n%s", *dials, stderr)
	}
	if !strings.Contains(stderr.String(), "app.example.com → 203.0.113.10") || strings.Contains(stdout.String(), "Cloudflare") {
		t.Errorf("stdout %q\nstderr %s", stdout, stderr)
	}
}

// Var olan kayıt, yanlış da olsa, kullanıcınındır.
func TestCloudflareNeverTouchesAnExistingRecord(t *testing.T) {
	for _, rec := range []string{
		`{"type":"A","name":"app.example.com","content":"198.51.100.7"}`,
		`{"type":"CNAME","name":"app.example.com","content":"x.vercel.app"}`,
	} {
		f := &fakeCloudflare{res: cliResolver{"ip4 app.example.com": {"198.51.100.7"}}, records: rec}
		c, _, stderr, dials := cloudflareCLI(t, f, "")
		connected(t, c)
		if code := createApp(t, c); code != ExitError || len(f.added) != 0 || *dials != 0 {
			t.Errorf("%s: çıkış %d, eklenen %v, bağlantı %d", rec, code, f.added, *dials)
		}
		if !strings.Contains(stderr.String(), "already a record") {
			t.Errorf("neden yazılmadı:\n%s", stderr)
		}
	}
}

// Joker kayıt cevap verse de ad boştur: eklemek jokeri bozmaz.
func TestCloudflareAddsNextToAWildcard(t *testing.T) {
	f := &fakeCloudflare{res: cliResolver{"ip4 app.example.com": {"198.51.100.7"}}}
	c, _, stderr, dials := cloudflareCLI(t, f, "")
	connected(t, c)
	_ = createApp(t, c)
	if len(f.added) != 1 || *dials != 1 {
		t.Errorf("eklenen %v, bağlantı %d\n%s", f.added, *dials, stderr)
	}
}

// Bu makine "kayıt yok" cevabını önbellekte tutsa da ad sunucusunun yeni cevabı
// yeter; önbelleğin dolması beklenmez.
func TestCloudflareTrustsTheNameserverOverAStaleCache(t *testing.T) {
	f := &fakeCloudflare{keepCache: true, res: cliResolver{
		"ip4 ada.ns.cloudflare.com": {"192.0.2.1"}, "ip4 bob.ns.cloudflare.com": {"192.0.2.1"}}}
	c, _, stderr, dials := cloudflareCLI(t, f, "")
	connected(t, c)
	c.exchange = func(ctx context.Context, server netip.AddrPort, query []byte) ([]byte, error) {
		answer := dnstest.Answer{AA: true}
		if len(f.added) > 0 {
			answer.Addrs = []string{"203.0.113.10"}
		}
		return dnstest.Exchange(map[string]dnstest.Answer{"192.0.2.1": answer})(ctx, server, query)
	}
	_ = createApp(t, c)
	if len(f.added) != 1 || *dials != 1 {
		t.Errorf("eklenen %v, bağlantı %d\n%s", f.added, *dials, stderr)
	}
}

func TestCloudflareAddsTheRedirectNames(t *testing.T) {
	f := &fakeCloudflare{}
	c, _, stderr, _ := cloudflareCLI(t, f, "")
	connected(t, c)
	c.checkRedirectNames(t.Context(), []string{"www.example.com"}, "kimse@203.0.113.10", false)
	if len(f.added) != 1 || f.added[0]["name"] != "www.example.com" || strings.Contains(stderr.String(), "warning") {
		t.Errorf("eklenen %v\n%s", f.added, stderr)
	}
}

func TestCloudflareLeavesTheRestAlone(t *testing.T) {
	t.Run("bağlı değil", func(t *testing.T) {
		f := &fakeCloudflare{}
		c, _, stderr, _ := cloudflareCLI(t, f, "")
		if code := createApp(t, c); code != ExitError || len(f.added) != 0 || !strings.Contains(stderr.String(), "kadran cloudflare connect") {
			t.Errorf("çıkış %d, eklenen %v\n%s", code, f.added, stderr)
		}
	})
	t.Run("denetim atlandı", func(t *testing.T) {
		f := &fakeCloudflare{}
		c, _, _, _ := cloudflareCLI(t, f, "")
		connected(t, c)
		if _ = createApp(t, c, "-skip-dns-check"); len(f.added) != 0 {
			t.Errorf("eklenen %v", f.added)
		}
	})
	t.Run("başka DNS firması", func(t *testing.T) {
		f := &fakeCloudflare{}
		c, _, stderr, _ := cloudflareCLI(t, f, "")
		connected(t, c)
		c.nsResolver = cliNS{"example.com": {"ns1.vercel-dns.com"}}
		if _ = createApp(t, c); len(f.added) != 0 || strings.Contains(stderr.String(), "kadran cloudflare") {
			t.Errorf("eklenen %v\n%s", f.added, stderr)
		}
	})
	t.Run("yalnız okuyan komut", func(t *testing.T) {
		f := &fakeCloudflare{}
		c, _, _, _ := cloudflareCLI(t, f, "")
		connected(t, c)
		rep := c.probeDNS(t.Context(), &domainReport{out: c.stdout}, "app.example.com", "kimse@203.0.113.10")
		if rep.Verdict != domaincheck.Stop || len(f.added) != 0 {
			t.Errorf("karar %v, eklenen %v", rep.Verdict, f.added)
		}
	})
	t.Run("yetki yetmiyor", func(t *testing.T) {
		f := &fakeCloudflare{refuse: true}
		c, _, stderr, _ := cloudflareCLI(t, f, "")
		connected(t, c)
		rpc := roomyServer()
		c.dial = newRPCCLI(rpc).dial
		if code := createApp(t, c); code != ExitError || slices.Contains(rpc.calls, "app") || !strings.Contains(stderr.String(), cloudflare.Template) {
			t.Errorf("çıkış %d\n%s", code, stderr)
		}
	})
}

func TestCloudflareConnectSavesOnlyAWorkingToken(t *testing.T) {
	for name, tc := range map[string]struct {
		token  string
		noZone bool
		code   int
	}{
		"çalışan":           {cfToken, false, ExitOK},
		"reddedilen":        {"cf-test-token-yanlis-000000", false, ExitError},
		"alan adı görmeyen": {cfToken, true, ExitError},
		"anahtar değil":     {"merhaba", false, ExitError},
	} {
		t.Run(name, func(t *testing.T) {
			c, stdout, stderr, _ := cloudflareCLI(t, &fakeCloudflare{noZone: tc.noZone}, tc.token+"\n")
			if code := c.runCloudflare(t.Context(), []string{"connect"}); code != tc.code {
				t.Fatalf("çıkış %d\n%s%s", code, stdout, stderr)
			}
			_, ok, err := c.secrets.Load(cloudflare.SecretName)
			if err != nil || ok != (tc.code == ExitOK) {
				t.Errorf("saklandı=%v hata=%v", ok, err)
			}
			if all := stdout.String() + stderr.String(); strings.Contains(all, tc.token) {
				t.Errorf("anahtar ekrana yazıldı:\n%s", all)
			}
			if tc.code == ExitOK && !strings.Contains(stdout.String(), "example.com") {
				t.Errorf("alan adı yazılmadı:\n%s", stdout)
			}
		})
	}
}

func TestCloudflareStatusAndDisconnect(t *testing.T) {
	c, stdout, _, _ := cloudflareCLI(t, &fakeCloudflare{}, "")
	run := func(sub, want string) {
		t.Helper()
		stdout.Reset()
		if code := c.runCloudflare(t.Context(), []string{sub}); code != ExitOK || !strings.Contains(stdout.String(), want) {
			t.Errorf("%s: çıkış %d\n%s", sub, code, stdout)
		}
	}
	run("status", "not connected")
	connected(t, c)
	run("status", "example.com")
	run("disconnect", "deleted")
	run("status", "not connected")
	if code := c.runCloudflare(t.Context(), []string{"status", "root@203.0.113.10"}); code != ExitUsage {
		t.Errorf("hedef kabul edildi: %d", code)
	}
}
