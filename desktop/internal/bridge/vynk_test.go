package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/desktop/internal/vynkapp"
	"github.com/erkanrzgc/kadran/internal/cli"
	"github.com/erkanrzgc/kadran/internal/localsecret"
	"github.com/erkanrzgc/kadran/internal/vaultcopy"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

type fakeVynk struct {
	missing bool
	err     error
	saved   []vynk.Record
	values  map[string]string
	asked   []string
	state   vynk.State
}

func (f *fakeVynk) Status(context.Context) vynkapp.Status { return vynkapp.Status{State: f.state} }

func (f *fakeVynk) Install(context.Context) error { return f.err }
func (f *fakeVynk) Update(context.Context) error  { return f.err }
func (f *fakeVynk) Remove(context.Context) error  { return f.err }

func (f *fakeVynk) Open(context.Context) error {
	if f.err == nil {
		f.state = vynk.StateRunning
	}
	return f.err
}

func (f *fakeVynk) Stop(context.Context) error {
	if f.err == nil {
		f.state = vynk.StateStopped
	}
	return f.err
}

func (f *fakeVynk) EnvRecords(context.Context) ([]vynk.Entry, error) {
	return []vynk.Entry{{ID: "r1", Title: "blog", Fields: []string{"DB_PASSWORD"}}}, f.err
}

func (f *fakeVynk) Values(_ context.Context, id string, fields []string) (map[string]string, error) {
	f.asked = append([]string{id}, fields...)
	if f.err != nil {
		return nil, f.err
	}
	return f.values, nil
}

func (f *fakeVynk) Installed() bool { return !f.missing }

func (f *fakeVynk) Create(_ context.Context, r vynk.Record) error {
	if f.err != nil {
		return f.err
	}
	f.saved = append(f.saved, r)
	return nil
}

func TestVynkSaveSecret(t *testing.T) {
	ch := newConsoleHarness(t, false, false)
	fake := &fakeVynk{err: vynk.ErrLocked}
	ch.b.deps.Vynk = fake
	ch.onRun = func(env cli.Env) int {
		env.Reveal("  Password : PW-1\n", vynk.Record{Type: "login", Title: "Ghost", App: "ghost", Fields: map[string]string{"password": "PW-1"}})
		return 0
	}
	id, err := ch.b.ConsoleRun("web1", "status")
	if err != nil {
		t.Fatal(err)
	}
	ch.waitDone(t)
	if err := ch.b.VynkSaveSecret(id); err == nil || err.Error() != "vynk:locked" {
		t.Errorf("kilitli: %v", err)
	}
	fake.err = nil
	for range 2 {
		if err := ch.b.VynkSaveSecret(id); err != nil {
			t.Fatal(err)
		}
	}
	if len(fake.saved) != 1 || fake.saved[0].Server != "web1" || fake.saved[0].Fields["password"] != "PW-1" {
		t.Errorf("%d kayıt", len(fake.saved))
	}
	if err := ch.b.ConsoleSecretClosed(id); err != nil {
		t.Fatal(err)
	}
	if err := ch.b.VynkSaveSecret(id); err == nil || err.Error() != "vynk:closed" || len(fake.saved) != 1 {
		t.Errorf("kapanan kart: %v", err)
	}
	for _, bad := range []string{"", "x", "../x"} {
		if ch.b.VynkSaveSecret(bad) == nil || ch.b.ConsoleSecretClosed(bad) == nil {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}

func TestVynkMissing(t *testing.T) {
	ch := newConsoleHarness(t, false, false)
	if ch.b.VynkInstalled() {
		t.Error("istemci yokken kurulu")
	}
	if err := ch.b.VynkSaveSecret("0123456789abcdef"); err == nil || err.Error() != "vynk:missing" {
		t.Error(err)
	}
	ch.b.deps.Vynk = &fakeVynk{missing: true}
	if ch.b.VynkInstalled() {
		t.Error("komut yokken kurulu")
	}
}

// Bilinmeyen hatanın metni gizli değer taşıyabilir: arayüze yalnız kod gider.
func TestVynkErrorHidesTheText(t *testing.T) {
	err := vynkError(errors.New("PW-1"))
	body, _ := json.Marshal(err.Error())
	if strings.Contains(string(body), "PW-1") || err.Error() != "vynk:failed" {
		t.Error(err)
	}
	if vynkError(nil) != nil {
		t.Error("nil hata oldu")
	}
}

// Kayıt yönetici hedefinin sunucusuna aittir; arayüz onu günlük hedefle görür.
func TestVaultCopies(t *testing.T) {
	hs := newHarness(t, false)
	hs.d.results["servers.list"] = map[string]any{"servers": []map[string]any{
		{"name": "a", "target": "kadran-client@a", "admin": "root@a:2222"},
		{"name": "b", "target": "kadran-client@b", "admin": "root@b"},
		{"name": "c", "target": "kadran-client@c"},
	}}
	store := localsecret.Store{Dir: t.TempDir()}
	old := vaultNotes
	vaultNotes = func() (localsecret.Store, error) { return store, nil }
	t.Cleanup(func() { vaultNotes = old })
	saved := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for host, port := range map[string]int{"root@a": 2222, "root@c": 0} {
		if err := vaultcopy.Save(store, host, port, vaultcopy.Copy{Saved: saved, PublicKey: "age1x"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := hs.b.VaultCopies()
	if want := map[string]string{"kadran-client@a": "2026-12-30T09:00:00Z"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestVynkSwitch(t *testing.T) {
	hs := newHarness(t, false)
	if hs.b.VynkStatus().State != "missing" || hs.b.VynkOpen() == nil || hs.b.VynkStop() == nil {
		t.Error("istemci yokken çalışıyor")
	}
	fake := &fakeVynk{state: vynk.StateStopped}
	hs.b.deps.Vynk = fake
	if err := hs.b.VynkOpen(); err != nil || hs.b.VynkStatus().State != "running" {
		t.Errorf("aç: %v, %s", err, hs.b.VynkStatus().State)
	}
	if err := hs.b.VynkStop(); err != nil || hs.b.VynkStatus().State != "stopped" {
		t.Errorf("durdur: %v, %s", err, hs.b.VynkStatus().State)
	}
	fake.err = vynk.ErrFailed
	if err := hs.b.VynkOpen(); err == nil || err.Error() != "vynk:failed" {
		t.Error(err)
	}
}

func TestVynkInstallErrors(t *testing.T) {
	hs := newHarness(t, false)
	fake := &fakeVynk{}
	for _, c := range vynkCodes {
		fake.err = c.err
		for name, call := range map[string]func() error{"kur": hs.b.VynkInstall, "güncelle": hs.b.VynkUpdate, "kaldır": hs.b.VynkRemove} {
			hs.b.deps.Vynk = nil
			if err := call(); err == nil || err.Error() != "vynk:missing" {
				t.Errorf("%s, istemci yok: %v", name, err)
			}
			hs.b.deps.Vynk = fake
			if err := call(); err == nil || err.Error() != "vynk:"+c.code {
				t.Errorf("%s: %v, beklenen %s", name, err, c.code)
			}
		}
	}
}
