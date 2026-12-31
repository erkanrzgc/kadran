package vynkapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/vynk"
)

// fakeControl, `vynk` komutu yerine durumu bellekte tutar.
type fakeControl struct {
	root     string
	running  bool
	onPath   bool
	stopErr  error
	checkErr error
	badOpen  string // bu sürüm açılmaz
	calls    []string
}

func (f *fakeControl) State(context.Context) vynk.State {
	switch {
	case vynk.Current(f.root) == "" && !f.onPath:
		return vynk.StateMissing
	case f.running:
		return vynk.StateRunning
	}
	return vynk.StateStopped
}

func (f *fakeControl) Open(context.Context) error {
	version := vynk.Current(f.root)
	f.calls = append(f.calls, "open "+version)
	if version == f.badOpen {
		return vynk.ErrFailed
	}
	f.running = true
	return nil
}

func (f *fakeControl) Stop(context.Context) error {
	f.calls = append(f.calls, "stop "+vynk.Current(f.root))
	if f.stopErr == nil {
		f.running = false
	}
	return f.stopErr
}

func (f *fakeControl) OnPath() bool { return f.onPath }

func (f *fakeControl) Check(_ context.Context, command, _ string) error {
	if _, err := os.Stat(command); err != nil {
		return err
	}
	return f.checkErr
}

const vaultText = "kasa"

func newApp(t *testing.T) (*App, *fakeControl) {
	t.Helper()
	retryWait = time.Millisecond
	base := t.TempDir()
	a := &App{root: filepath.Join(base, "Programs", "Vynk"), data: filepath.Join(base, "Vynk", "data")}
	f := &fakeControl{root: a.root}
	a.ctl = f
	a.pkg = serve(t, "1.1.0", archive(t, entry{name: "Vynk/vynk.cmd", body: "1.1.0"}, entry{name: "Vynk/app/server.js"}))
	if err := os.MkdirAll(a.data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.data, "vault.db"), []byte(vaultText), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if got, err := os.ReadFile(filepath.Join(a.data, "vault.db")); err != nil || string(got) != vaultText {
			t.Errorf("kasa değişti: %q, %v", got, err)
		}
	})
	return a, f
}

// put, eski bir sürümü kurulu gösterir.
func put(t *testing.T, a *App, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(a.root, version), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vynk.Command(a.root, version), []byte(version), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := vynk.SetCurrent(a.root, version); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestInstallAndRemove(t *testing.T) {
	a, f := newApp(t)
	if s := a.Status(t.Context()); s.State != vynk.StateMissing || s.Available != "1.1.0" || s.Managed || s.Data != "" {
		t.Errorf("önce %+v", s)
	}
	if err := a.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := a.Status(t.Context()); s.State != vynk.StateStopped || !s.Managed || s.Version != "1.1.0" || s.Available != "" || s.Data != a.data {
		t.Errorf("sonra %+v", s)
	}
	if got := names(t, a.root); !slices.Equal(got, []string{"1.1.0", "current"}) {
		t.Errorf("dizin %v", got)
	}
	if err := a.Install(t.Context()); !errors.Is(err, ErrInstalled) {
		t.Errorf("ikinci kurulum: %v", err)
	}
	// Kadran'ın yazmadığı dosya silinmez.
	if err := os.WriteFile(filepath.Join(a.root, "notlarim.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.running = true
	if err := a.Remove(t.Context()); err != nil || f.running {
		t.Errorf("kaldır: %v, çalışıyor %v", err, f.running)
	}
	if got := names(t, a.root); !slices.Equal(got, []string{"notlarim.txt"}) {
		t.Errorf("kaldırınca %v", got)
	}
	if err := a.Remove(t.Context()); !errors.Is(err, ErrNotManaged) {
		t.Errorf("ikinci kaldırma: %v", err)
	}
}

func TestInstallLeavesNothingAfterAFailure(t *testing.T) {
	a, f := newApp(t)
	f.checkErr = errors.New("açılmıyor")
	if err := a.Install(t.Context()); !errors.Is(err, ErrPackage) {
		t.Errorf("çalışmayan paket: %v", err)
	}
	f.checkErr = nil
	a.pkg.SHA256 = "00"
	if err := a.Install(t.Context()); !errors.Is(err, ErrPackage) {
		t.Errorf("başka özet: %v", err)
	}
	if got := names(t, a.root); len(got) != 0 {
		t.Errorf("geride kaldı: %v", got)
	}
}

func TestInstallKeepsTheUsersOwnCopy(t *testing.T) {
	a, f := newApp(t)
	f.onPath = true
	if s := a.Status(t.Context()); s.Available != "" || s.Managed {
		t.Errorf("%+v", s)
	}
	if err := a.Install(t.Context()); !errors.Is(err, ErrInstalled) {
		t.Error(err)
	}
	for name, err := range map[string]error{"güncelle": a.Update(t.Context()), "kaldır": a.Remove(t.Context())} {
		if !errors.Is(err, ErrNotManaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("kullanıcının Vynk'ine dokunuldu: %v", f.calls)
	}
}

func TestUnsupportedComputer(t *testing.T) {
	a, _ := newApp(t)
	a.root = ""
	if s := a.Status(t.Context()); s.Available != "" {
		t.Errorf("%+v", s)
	}
	if err := a.Install(t.Context()); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
}

func TestUpdate(t *testing.T) {
	a, f := newApp(t)
	put(t, a, "1.0.9")
	f.running = true
	if s := a.Status(t.Context()); s.Available != "1.1.0" || s.Version != "1.0.9" {
		t.Errorf("önce %+v", s)
	}
	if err := a.Update(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"stop 1.0.9", "open 1.1.0"}; !slices.Equal(f.calls, want) {
		t.Errorf("sıra %v", f.calls)
	}
	if got := names(t, a.root); !slices.Equal(got, []string{"1.1.0", "current"}) {
		t.Errorf("dizin %v", got)
	}
	if err := a.Update(t.Context()); !errors.Is(err, ErrInstalled) {
		t.Errorf("güncelken: %v", err)
	}
	// Bu Kadran'dan yeni sürüm eskisine döndürülmez.
	put(t, a, "1.10.0")
	if s := a.Status(t.Context()); s.Available != "" {
		t.Errorf("yeni sürüme eski önerildi: %+v", s)
	}
}

func TestUpdateOfAStoppedVynkStaysStopped(t *testing.T) {
	a, f := newApp(t)
	put(t, a, "1.0.9")
	if err := a.Update(t.Context()); err != nil || len(f.calls) != 0 || vynk.Current(a.root) != "1.1.0" {
		t.Errorf("%v, %v", err, f.calls)
	}
}

func TestUpdateGoesBackWhenTheNewOneDoesNotStart(t *testing.T) {
	a, f := newApp(t)
	put(t, a, "1.0.9")
	f.running, f.badOpen = true, "1.1.0"
	if err := a.Update(t.Context()); !errors.Is(err, ErrRolledBack) {
		t.Fatal(err)
	}
	if vynk.Current(a.root) != "1.0.9" || !f.running || f.calls[len(f.calls)-1] != "open 1.0.9" {
		t.Errorf("sürüm %s, %v", vynk.Current(a.root), f.calls)
	}
}

func TestVynkThatDoesNotStopIsLeftAlone(t *testing.T) {
	a, f := newApp(t)
	put(t, a, "1.0.9")
	f.running, f.stopErr = true, vynk.ErrFailed
	for name, err := range map[string]error{"güncelle": a.Update(t.Context()), "kaldır": a.Remove(t.Context())} {
		if !errors.Is(err, ErrInUse) || vynk.Current(a.root) != "1.0.9" {
			t.Errorf("%s: %v, sürüm %q", name, err, vynk.Current(a.root))
		}
	}
}

func TestOneOperationAtATime(t *testing.T) {
	a, _ := newApp(t)
	put(t, a, "1.0.9")
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.Status(t.Context()); !s.Busy || s.Version != "1.0.9" {
		t.Errorf("%+v", s)
	}
	for name, err := range map[string]error{"kur": a.Install(t.Context()), "güncelle": a.Update(t.Context()), "kaldır": a.Remove(t.Context())} {
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOlder(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.0.9", "1.1.0", true}, {"1.9.0", "1.10.0", true}, {"1.1.0", "1.1.0", false}, {"2.0.0", "1.9.9", false}} {
		if older(c.a, c.b) != c.want {
			t.Errorf("%s < %s", c.a, c.b)
		}
	}
}
