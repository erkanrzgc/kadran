package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/erkanrzgc/kadran/internal/bootstrap"
	"github.com/erkanrzgc/kadran/internal/localsecret"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

type fakeVault struct {
	missing   bool
	id        *age.X25519Identity
	readErr   error
	createErr error
	reads     []bootstrap.KeyOptions
	records   []vynk.Record
}

func (f *fakeVault) Installed() bool { return !f.missing }

func (f *fakeVault) Read(_ context.Context, o bootstrap.KeyOptions) (*age.X25519Identity, error) {
	f.reads = append(f.reads, o)
	return f.id, f.readErr
}

func (f *fakeVault) Create(_ context.Context, r vynk.Record) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.records = append(f.records, r)
	return nil
}

func newKey(t *testing.T) *age.X25519Identity {
	t.Helper()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func vaultCLI(t *testing.T, fake *fakeVault) (run func(args ...string) (int, string)) {
	t.Helper()
	store := localsecret.Store{Dir: t.TempDir()}
	return func(args ...string) (int, string) {
		c, out, errOut := newTestCLI("")
		c.vault, c.secrets = fake, store
		c.now = func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local) }
		var card bytes.Buffer
		c.revealFn = func(text string, _ vynk.Record) { card.WriteString(text) }
		code := c.run(t.Context(), append([]string{"vault", "save"}, args...))
		all := out.String() + errOut.String() + card.String()
		if fake.id != nil && strings.Contains(all, fake.id.String()) {
			t.Error("özel anahtar çıktıda")
		}
		return code, all
	}
}

func TestVaultSave(t *testing.T) {
	fake := &fakeVault{id: newKey(t)}
	run := vaultCLI(t, fake)
	if code, out := run("-sudo", "ops@srv.example:2222"); code != ExitOK || !strings.Contains(out, "saved in Vynk") {
		t.Fatalf("çıkış %d: %s", code, out)
	}
	if o := fake.reads[0]; o.Host != "ops@srv.example" || o.Port != 2222 || !o.Sudo {
		t.Errorf("okuma %+v", o)
	}
	r := fake.records[0]
	if r.Type != "ssh" || r.Fields["ageSecretKey"] != fake.id.String() || r.Fields["agePublicKey"] != fake.id.Recipient().String() || r.Server != "ops@srv.example" {
		t.Errorf("kayıt türü %q, sunucu %q", r.Type, r.Server)
	}

	// Aynı anahtar ikinci kez yalnız -again ile; ilk tarih yazar.
	code, out := run("root@srv.example:2222")
	if code != ExitError || len(fake.records) != 1 || !strings.Contains(out, "2026-12-30 12:00") || !strings.Contains(out, "-again") {
		t.Errorf("ikinci: çıkış %d, %d kayıt: %s", code, len(fake.records), out)
	}
	if code, _ := run("-again", "root@srv.example:2222"); code != ExitOK || len(fake.records) != 2 {
		t.Errorf("-again: çıkış %d, %d kayıt", code, len(fake.records))
	}
	// Yeniden kurulan sunucunun anahtarı başkadır: eski kayıt onu engellemez.
	fake.id = newKey(t)
	if code, out := run("root@srv.example:2222"); code != ExitOK || len(fake.records) != 3 {
		t.Errorf("yeni anahtar: çıkış %d: %s", code, out)
	}
}

func TestVaultSaveFailures(t *testing.T) {
	missing := &fakeVault{missing: true, id: newKey(t)}
	if code, out := vaultCLI(t, missing)("root@srv"); code != ExitError || len(missing.reads) != 0 || !strings.Contains(out, "not installed") {
		t.Errorf("Vynk yok: çıkış %d, %d okuma: %s", code, len(missing.reads), out)
	}
	unread := &fakeVault{readErr: errors.New("no key")}
	if code, _ := vaultCLI(t, unread)("root@srv"); code != ExitError || len(unread.records) != 0 {
		t.Errorf("okunamadı: çıkış %d", code)
	}
	// Reddedilen kayıt tarih bırakmaz: sonraki deneme -again istemez.
	denied := &fakeVault{id: newKey(t), createErr: vynk.ErrDenied}
	run := vaultCLI(t, denied)
	if code, out := run("root@srv"); code != ExitError || !strings.Contains(out, "denied") {
		t.Errorf("ret: çıkış %d: %s", code, out)
	}
	denied.createErr = nil
	if code, out := run("root@srv"); code != ExitOK {
		t.Errorf("retten sonra: çıkış %d: %s", code, out)
	}
	for _, args := range [][]string{{}, {"root@srv", "x"}, {"unix:///run/x.sock"}} {
		fake := &fakeVault{id: newKey(t)}
		if code, _ := vaultCLI(t, fake)(args...); code == ExitOK || len(fake.reads) != 0 {
			t.Errorf("%v: çıkış %d", args, code)
		}
	}
}
