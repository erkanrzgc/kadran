package console

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/cli"
	"github.com/erkanrzgc/kadran/internal/vynk"
)

func login(title, password string) vynk.Record {
	return vynk.Record{Type: "login", Title: title, App: "ghost", Fields: map[string]string{"url": "https://" + title, "username": "admin", "password": password}}
}

// revealRun, verilen kayıtları gösteren bir çalışmayı bitirir.
func revealRun(t *testing.T, h *harness, exit int, records ...vynk.Record) string {
	t.Helper()
	h.setRun(func(_ context.Context, _ []string, env cli.Env) int {
		for _, r := range records {
			env.Reveal("  Password : "+r.Fields["password"]+"\n", r)
		}
		return exit
	})
	id, _ := h.exec("hetzner", "status")
	return id
}

func (h *harness) kept(id string) string {
	var b strings.Builder
	for _, e := range h.snapshot() {
		if d, ok := e.Data.(SecretData); ok && d.Run == id && d.Keep {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func TestRevealGoesToTheCardOnce(t *testing.T) {
	h := newHarness(t)
	id := revealRun(t, h, cli.ExitOK, login("blog.example.org", "PW-1"), login("blog.example.org", "PW-1"), login("gate.example.org", "PW-2"))
	card := h.kept(id)
	if strings.Count(card, "PW-1") != 1 || strings.Count(card, "PW-2") != 1 || !strings.Contains(card, "https://blog.example.org") {
		t.Errorf("kart: %d ve %d kez", strings.Count(card, "PW-1"), strings.Count(card, "PW-2"))
	}
	if out := h.output(id, ""); strings.Contains(out, "PW-") || !strings.Contains(out, "secret output shown in a separate card") {
		t.Errorf("çıktı %q", out)
	}
	files, err := filepath.Glob(filepath.Join(h.dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "PW-") {
			t.Errorf("%s parolayı içeriyor", name)
		}
	}
}

func TestSaveSecretWritesEachRecordOnce(t *testing.T) {
	h := newHarness(t)
	id := revealRun(t, h, cli.ExitError, login("a.example.org", "PW-1"), login("b.example.org", "PW-2"))
	var saved []vynk.Record
	fail := errors.New("denied")
	create := func(_ context.Context, r vynk.Record) error {
		if r.Title == "b.example.org" && fail != nil {
			return fail
		}
		saved = append(saved, r)
		return nil
	}
	if err := h.r.SaveSecret(id, create); !errors.Is(err, fail) || len(saved) != 1 {
		t.Fatalf("ilk deneme: %v, %d kayıt", err, len(saved))
	}
	fail = nil
	for range 2 {
		if err := h.r.SaveSecret(id, create); err != nil || len(saved) != 2 {
			t.Fatalf("sonraki deneme: %v, %d kayıt", err, len(saved))
		}
	}
	if saved[0].Server != "hetzner" || saved[0].Fields["password"] != "PW-1" || saved[1].Fields["password"] != "PW-2" {
		t.Errorf("kayıtlar %s, %s", saved[0].Title, saved[1].Title)
	}
	h.r.DropSecret(id)
	if err := h.r.SaveSecret(id, create); !errors.Is(err, ErrNoSecret) || len(saved) != 2 {
		t.Errorf("kapanan kart: %v, %d kayıt", err, len(saved))
	}
	for _, other := range []string{"", "0000000000000000"} {
		if err := h.r.SaveSecret(other, create); !errors.Is(err, ErrNoSecret) {
			t.Errorf("%q: %v", other, err)
		}
	}
}

// Kaydetme sürerken: ikinci istek reddedilir, kartın kapanması isteği iptal eder.
func TestSaveSecretWhileSaving(t *testing.T) {
	h := newHarness(t)
	id := revealRun(t, h, cli.ExitOK, login("a.example.org", "PW-1"))
	waiting, result := make(chan struct{}), make(chan error, 1)
	go func() {
		result <- h.r.SaveSecret(id, func(ctx context.Context, _ vynk.Record) error {
			close(waiting)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-waiting
	if err := h.r.SaveSecret(id, func(context.Context, vynk.Record) error { return nil }); !errors.Is(err, ErrSecretBusy) {
		t.Errorf("ikinci istek: %v", err)
	}
	h.r.DropSecret(id)
	if err := <-result; !errors.Is(err, ErrNoSecret) {
		t.Errorf("kapanınca: %v", err)
	}
}

func TestShutdownDropsSecrets(t *testing.T) {
	h := newHarness(t)
	id := revealRun(t, h, cli.ExitOK, login("a.example.org", "PW-1"))
	h.r.Shutdown()
	if err := h.r.SaveSecret(id, func(context.Context, vynk.Record) error { return nil }); !errors.Is(err, ErrNoSecret) {
		t.Fatal(err)
	}
}
