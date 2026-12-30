package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/proxydrv"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

type revealed struct {
	texts   []string
	records []vynk.Record
}

func (r *revealed) hook(text string, rec vynk.Record) {
	r.texts, r.records = append(r.texts, text), append(r.records, rec)
}

// Masaüstünde üretilen parola yalnız Reveal'a gider; konsol çıktısı kalıcıdır.
func TestInstallRevealsThePasswordOnlyToTheHook(t *testing.T) {
	recipe := notesRecipe
	rpc := roomyServer()
	c, out, errOut := dbCLI()
	var got revealed
	c.revealFn = got.hook
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitOK {
		t.Fatalf("çıkış %d", code)
	}
	password := rpc.spec.GetEnv()["ADMIN_PASSWORD"]
	if password == "" || strings.Contains(out.String()+errOut.String(), password) {
		t.Fatalf("parola konsol çıktısında")
	}
	if len(got.records) == 0 || !strings.Contains(got.texts[0], password) {
		t.Fatalf("Reveal: %d kayıt", len(got.records))
	}
	r := got.records[0]
	if r.Type != "login" || r.Title != "Notes" || r.App != "notes" || r.Fields["username"] != "admin" ||
		r.Fields["password"] != password || r.Fields["url"] != "https://notes.example.org" {
		t.Errorf("kayıt: %s %s %s", r.Type, r.Title, r.App)
	}
}

func TestInstallRevealsTheGatePassword(t *testing.T) {
	recipe := notesRecipe
	recipe.Login, recipe.Needs = catalog.Login{Kind: catalog.LoginNone}, nil
	rpc := roomyServer()
	c, out, _ := dbCLI()
	var got revealed
	c.revealFn = got.hook
	if code := c.tryInstall(t.Context(), rpc, recipe, notesSpec(t), ""); code != ExitOK || len(got.records) == 0 {
		t.Fatalf("çıkış %d, %d kayıt", code, len(got.records))
	}
	r := got.records[0]
	if proxydrv.GateHash(r.Fields["password"]) != rpc.spec.GetGate() || r.App != "notes" || r.Fields["username"] != "admin" {
		t.Error("kayıt kapının parolasını taşımıyor")
	}
	if strings.Contains(out.String(), r.Fields["password"]) {
		t.Error("parola konsol çıktısında")
	}
}

// Herkesin bildiği parola gizli değildir: konsolda kalır, kayıt önerilmez.
func TestInstallDoesNotRevealAKnownPassword(t *testing.T) {
	recipe := notesRecipe
	recipe.Login = catalog.Login{Kind: catalog.LoginDefault, User: "root", Password: "umami"}
	c, out, _ := dbCLI()
	var got revealed
	c.revealFn = got.hook
	if code := c.tryInstall(t.Context(), roomyServer(), recipe, notesSpec(t), ""); code != ExitOK || !strings.Contains(out.String(), "Password : umami") {
		t.Errorf("çıkış %d:\n%s", code, out)
	}
	for _, r := range got.records {
		if r.Fields["password"] == "umami" {
			t.Error("bilinen parola için kayıt önerildi")
		}
	}
}

func TestRecoveryCodesAreRevealed(t *testing.T) {
	var out, errOut, secret bytes.Buffer
	var got revealed
	if code := envTotpRun(t, Env{Stdout: &out, Stderr: &errOut, Sensitive: &secret, Reveal: got.hook}); code != ExitOK {
		t.Fatalf("çıkış %d: %s", code, &errOut)
	}
	if len(got.records) != 1 || got.records[0].Type != "note" {
		t.Fatalf("%d kayıt", len(got.records))
	}
	codes := strings.Fields(got.records[0].Fields["notes"])
	if len(codes) == 0 {
		t.Fatal("kayıtta kod yok")
	}
	for _, code := range codes {
		if !strings.Contains(got.texts[0], code) || strings.Contains(out.String()+errOut.String()+secret.String(), code) {
			t.Error("kurtarma kodu yanlış yerde")
		}
	}
}
