package cli

import (
	"context"
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func TestAppEnvLookup(t *testing.T) {
	const secret = "private-token=a=b"
	vars := map[string]string{"APP_TOKEN": secret, "APP_EMPTY": ""}
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"create", []string{"create", "-repo", "github.com/u/r", "-env", "APP_TOKEN", "-env", "APP_EMPTY", "-env", "X=y=z", "web"}, ""},
		{"update", []string{"update", "-env", "APP_TOKEN", "-env", "APP_EMPTY", "-env", "X=y=z", "web"}, ""},
		{"afterName", []string{"update", "web", "-env", "APP_TOKEN"}, "options go BEFORE"},
		{"missingDuplicate", []string{"update", "-env", "MISSING", "-env", "MISSING=" + secret, "web"}, "given more than once"},
		{"json", []string{"create", "-repo", "github.com/u/r", "-json", "-env", "APP_TOKEN", "web"}, ""},
		{"missing", []string{"update", "-env", "KADRAN_TEST_UNSET", "web"}, "KADRAN_TEST_UNSET is not set"},
		{"duplicate", []string{"update", "-env", "APP_TOKEN", "-env", "APP_TOKEN=" + secret, "web"}, "given more than once"},
		{"reverse", []string{"create", "-env", "APP_TOKEN=x", "-env", "APP_TOKEN", "web"}, "given more than once"},
		{"invalid", []string{"update", "-env", "=" + secret, "web"}, "empty key"},
		{"build", []string{"create", "-build-arg", "APP_TOKEN", "web"}, "expected KEY=VALUE"},
		{"help", []string{"update", "-env", "APP_TOKEN", "-h"}, "Usage of app update"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &fakeRedirectRPC{}
			base, out, stderr := redirectCLI(nil, rpc)
			c := newCLI(Env{Stdin: base.stdin, Stdout: out, Stderr: stderr, Dial: base.dial,
				LookupEnv: func(key string) (string, bool) {
					v, ok := vars[key]
					return v, ok
				},
			})
			if tc.wantErr != "" {
				c.dial = func(context.Context, string) (*client.Client, *kadranv1.PingResponse, error) {
					t.Fatal("hatalı komut bağlantı denedi")
					return nil, nil, nil
				}
			}
			code := c.run(t.Context(), append([]string{"app"}, tc.args...))
			if strings.Contains(out.String()+stderr.String(), "private-token") {
				t.Fatal("çıktıda gizli değer var")
			}
			if tc.wantErr != "" {
				if code != ExitUsage || !strings.Contains(stderr.String(), tc.wantErr) {
					t.Fatalf("çıkış %d, beklenen hata yok: %s", code, tc.wantErr)
				}
				return
			}
			got := rpc.updated.GetEnv()
			if tc.args[0] == "create" {
				got = rpc.created.GetEnv()
			}
			want := map[string]string{"APP_TOKEN": secret}
			if tc.name == "create" || tc.name == "update" {
				want["APP_EMPTY"], want["X"] = "", "y=z"
			}
			if code != ExitOK || !maps.Equal(got, want) {
				t.Fatalf("çıkış %d, istek beklenen değişkenleri taşımıyor", code)
			}
		})
	}
}

func TestEnvFlagStringHidesValue(t *testing.T) {
	c, _, stderr := newTestCLI("")
	fs, _ := c.appCreateFlags()
	if err := fs.Parse([]string{"-env", "TOKEN=private-token"}); err != nil {
		t.Fatal("geçerli -env reddedildi")
	}
	fs.Usage()
	if strings.Contains(fs.Lookup("env").Value.String()+stderr.String(), "private-token") {
		t.Fatal("bayrak veya yardım gizli değeri gösterdi")
	}
}

// TestBuildUpdateRequestCarriesEnv, -env'in isteğe girdiğini doğrular.
func TestBuildUpdateRequestCarriesEnv(t *testing.T) {
	v := appUpdateFlags{env: map[string]string{"DATABASE_URL": "postgres://db/blog"}}

	req := buildUpdateRequest("blog", v, map[string]bool{"env": true})

	if req.GetEnv()["DATABASE_URL"] != "postgres://db/blog" {
		t.Errorf("verilen -env isteğe girmedi: %+v", req.GetEnv())
	}
}

// TestBuildUpdateRequestCarriesEnvRemove, -env-rm'in isteğe girdiğini
// doğrular.
func TestBuildUpdateRequestCarriesEnvRemove(t *testing.T) {
	v := appUpdateFlags{envRemove: []string{"ESKI"}}

	req := buildUpdateRequest("blog", v, map[string]bool{"env-rm": true})

	if len(req.GetEnvRemove()) != 1 || req.GetEnvRemove()[0] != "ESKI" {
		t.Errorf("verilen -env-rm isteğe girmedi: %+v", req.GetEnvRemove())
	}
}

// TestBuildUpdateRequestLeavesEnvUnsetWhenNotGiven, KONTROL GRUBUdur.
//
// ⚠ Burada kaybedilecek şey diğer alanlardakinden farklı. Boş bir harita
// göndermek zararsız görünür (sunucu birleştirme yapıyor, boş harita
// hiçbir şeyi değiştirmez) — ama `-env` verilmediği hâlde isteğe giren
// boş harita, sunucu tarafında "env değişti" uyarısını tetikler ve
// kullanıcı hiç dokunmadığı bir şey için "yeniden dağıtın" uyarısı alır.
func TestBuildUpdateRequestLeavesEnvUnsetWhenNotGiven(t *testing.T) {
	v := appUpdateFlags{branch: "develop"}

	req := buildUpdateRequest("blog", v, map[string]bool{"branch": true})

	if len(req.GetEnv()) != 0 {
		t.Errorf("verilmeyen -env isteğe girdi: %+v", req.GetEnv())
	}
	if len(req.GetEnvRemove()) != 0 {
		t.Errorf("verilmeyen -env-rm isteğe girdi: %+v", req.GetEnvRemove())
	}
}

// TestEnvOnlyUpdateIsNotEmpty, yalnızca env taşıyan komutun
// reddedilmediğini doğrular.
//
// isEmptyUpdate'e env eklenmezse `kadran app update -env X=1 blog`
// istemci tarafında "değiştirilecek bir alan verilmedi" ile durur ve
// sunucuya HİÇ gitmez. Mekanizma bağlanır, komut çalışmaz.
func TestEnvOnlyUpdateIsNotEmpty(t *testing.T) {
	req := buildUpdateRequest("blog",
		appUpdateFlags{env: map[string]string{"A": "1"}},
		map[string]bool{"env": true})
	if isEmptyUpdate(req) {
		t.Error("yalnızca -env taşıyan güncelleme boş sayıldı")
	}

	rmReq := buildUpdateRequest("blog",
		appUpdateFlags{envRemove: []string{"A"}},
		map[string]bool{"env-rm": true})
	if isEmptyUpdate(rmReq) {
		t.Error("yalnızca -env-rm taşıyan güncelleme boş sayıldı")
	}
}

// TestStringSliceFlagCollectsRepeats, tekrarlanabilir bayrağı doğrular.
func TestStringSliceFlagCollectsRepeats(t *testing.T) {
	c := &cli{}
	fs := c.newFlagSet("test")
	keys := c.stringSliceFlag(fs, "env-rm", "silinecek anahtar")

	if err := fs.Parse([]string{"-env-rm", "BIR", "-env-rm", "IKI"}); err != nil {
		t.Fatalf("ayrıştırma başarısız: %v", err)
	}
	if len(*keys) != 2 || (*keys)[0] != "BIR" || (*keys)[1] != "IKI" {
		t.Errorf("tekrarlanan bayrak toplanmadı: %+v", *keys)
	}
}

// TestStringSliceFlagRejectsDuplicates, aynı anahtarın iki kez
// verilmesini doğrular.
//
// stringMapFlag'in aynı kuralı var ve gerekçesi aynı: sessizce yutmak,
// kullanıcının yazdığı bir şeyin yok sayıldığını gizler.
func TestStringSliceFlagRejectsDuplicates(t *testing.T) {
	c := &cli{}
	fs := c.newFlagSet("test")
	// Kullanım hatasını stderr'e basmasın; test çıktısını kirletir.
	fs.SetOutput(io.Discard)
	c.stringSliceFlag(fs, "env-rm", "silinecek anahtar")

	err := fs.Parse([]string{"-env-rm", "BIR", "-env-rm", "BIR"})
	if err == nil {
		t.Fatal("aynı anahtar iki kez verildiği hâlde kabul edildi")
	}
	if !strings.Contains(err.Error(), "BIR") {
		t.Errorf("hata hangi anahtarı anlatmıyor: %v", err)
	}
}

// TestStringSliceFlagRejectsEmpty, boş anahtarı doğrular.
func TestStringSliceFlagRejectsEmpty(t *testing.T) {
	c := &cli{}
	fs := c.newFlagSet("test")
	fs.SetOutput(io.Discard)
	c.stringSliceFlag(fs, "env-rm", "silinecek anahtar")

	if err := fs.Parse([]string{"-env-rm", ""}); err == nil {
		t.Error("boş anahtar kabul edildi")
	}
}
