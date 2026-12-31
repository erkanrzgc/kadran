package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const server = "kimse@203.0.113.10"

func newStore(t *testing.T) Store {
	t.Helper()
	return Store{Dir: filepath.Join(t.TempDir(), "agents")}
}

func TestMissingFileAllowsOnlyReading(t *testing.T) {
	p, err := newStore(t).Load(server)
	if err != nil || !p.Read || p.Deploy || p.Rollback || p.Backup || len(p.Apps) != 0 {
		t.Errorf("%+v, %v", p, err)
	}
	if p.Allows(Read, "") != nil || p.Allows(Read, "blog") != nil {
		t.Error("okuma kapalı")
	}
	for _, a := range []Action{Deploy, Rollback, Backup, "delete", ""} {
		if p.Allows(a, "blog") == nil {
			t.Errorf("%q açık", a)
		}
	}
}

func TestWritesStayInsideTheChosenApps(t *testing.T) {
	p := Permissions{Deploy: true, Rollback: true, Backup: true, Apps: []string{"blog"}}
	for _, a := range []Action{Deploy, Rollback} {
		if p.Allows(a, "blog") != nil || p.Allows(a, "shop") == nil || p.Allows(a, "") == nil {
			t.Errorf("%s uygulama listesine uymuyor", a)
		}
	}
	if p.Allows(Backup, "") != nil {
		t.Error("yedek kapalı")
	}
	if p.Allows(Read, "blog") == nil {
		t.Error("kapatılan okuma açık")
	}
	p.Deploy = false
	if p.Allows(Deploy, "blog") == nil || p.Allows(Rollback, "blog") != nil {
		t.Error("izinler birbirine karıştı")
	}
}

func TestSaveAndLoad(t *testing.T) {
	s := newStore(t)
	want := Permissions{Read: true, Deploy: true, Apps: []string{"blog", "shop"}}
	if err := s.Save(server, Permissions{Read: true, Deploy: true, Apps: []string{"shop", "blog", "shop"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(server)
	if err != nil || !got.Read || !got.Deploy || got.Rollback || got.Backup || !slices.Equal(got.Apps, want.Apps) {
		t.Errorf("%+v, %v", got, err)
	}
	if other, err := s.Load("baska@203.0.113.11"); err != nil || other.Deploy {
		t.Errorf("izin başka sunucuya geçti: %+v, %v", other, err)
	}
	if err := s.Save(server, Permissions{Apps: []string{"../blog"}}); err == nil {
		t.Error("geçersiz ad kaydedildi")
	}
	if err := s.Save(server, Permissions{Apps: make([]string, maxApps+1)}); err == nil {
		t.Error("sınırsız liste kaydedildi")
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, ".*")); len(left) != 0 {
		t.Errorf("geçici dosya kaldı: %v", left)
	}
}

func TestUnreadableFileAllowsNothing(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want error
	}{
		"bozuk":          {`{"version":1,`, ErrDamaged},
		"boş":            {``, ErrDamaged},
		"sürümsüz":       {`{"target":"` + server + `","permissions":{"read":true,"deploy":true}}`, ErrDamaged},
		"başka sunucu":   {`{"version":1,"target":"baska","permissions":{"read":true}}`, ErrDamaged},
		"bilinmeyen ad":  {`{"version":1,"target":"` + server + `","permissions":{"read":true,"dploy":true}}`, ErrDamaged},
		"geçersiz ad":    {`{"version":1,"target":"` + server + `","permissions":{"read":true,"apps":["../a"]}}`, ErrDamaged},
		"yeni sürüm":     {`{"version":2,"target":"` + server + `","permissions":{"read":true},"x":1}`, ErrNewer},
		"sınırdan büyük": {`{"version":1,"target":"` + server + `","permissions":{"read":true}}` + strings.Repeat(" ", maxPolicy), ErrDamaged},
	} {
		s := newStore(t)
		if err := s.Save(server, Permissions{Read: true}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.policy(server), []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		p, err := s.Load(server)
		if !errors.Is(err, c.want) || p.Read || p.Deploy {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
		// Bozuk dosya kullanıcının yeni seçimiyle onarılır, yeni sürümünki korunur.
		if err := s.Save(server, Permissions{Read: true}); (err != nil) != errors.Is(c.want, ErrNewer) {
			t.Errorf("%s: kaydet %v", name, err)
		}
	}
}

// Kapatılan okuma, aynı sunucu başka yazılınca açılmaz.
func TestOtherSpellingsShareThePermissions(t *testing.T) {
	s := newStore(t)
	if err := s.Save("kadran-client@web.example.com", Permissions{}); err != nil {
		t.Fatal(err)
	}
	for _, same := range []string{"web.example.com", " kadran-client@WEB.example.com:22 ", "Web.Example.com."} {
		if p, err := s.Load(same); err != nil || p.Read {
			t.Errorf("%q: %+v, %v", same, p, err)
		}
		if err := s.Append(same, Entry{ID: same, Tool: "alarms", Outcome: Denied}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Recent("web.example.com"); err != nil || len(got) != 3 {
		t.Errorf("%v, %v", got, err)
	}
	for _, other := range []string{"root@web.example.com", "web.example.com:2222", "/run/kadran/api.sock"} {
		if p, err := s.Load(other); err != nil || !p.Read {
			t.Errorf("%q: %+v, %v", other, p, err)
		}
	}
}

// Çok okuyan yardımcı, değiştirdiğini kayıttan düşüremez.
func TestReadsDoNotPushOutChanges(t *testing.T) {
	s := newStore(t)
	at := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	work := Entry{ID: "deploy", At: at, Tool: "deploy_app", App: "blog", Outcome: Started, Change: true}
	if err := s.Append(server, work); err != nil {
		t.Fatal(err)
	}
	for i := range 2 * maxRecent {
		if err := s.Append(server, Entry{ID: fmt.Sprint(i), At: at.Add(time.Duration(i+1) * time.Second), Tool: "alarms", Outcome: Done}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(s.log(server), []byte(strings.Repeat("x", maxLog)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range maxRecent {
		if err := s.Append(server, Entry{ID: fmt.Sprint("son", i), At: at.Add(time.Hour), Tool: "alarms", Outcome: Denied}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Recent(server)
	if err != nil || len(got) != maxRecent || got[maxRecent-1].ID != "deploy" {
		t.Errorf("%d kayıt, sonuncusu %+v, %v", len(got), got[len(got)-1], err)
	}
}

func TestRecentShowsTheLastStateOfEachWork(t *testing.T) {
	s := newStore(t)
	if got, err := s.Recent(server); err != nil || got == nil || len(got) != 0 {
		t.Errorf("boş kayıt: %v, %v", got, err)
	}
	at := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	for _, e := range []Entry{
		{ID: "1", At: at, Agent: "claude-code", Tool: "app_logs", App: "blog", Outcome: Done},
		{ID: "2", At: at.Add(time.Minute), Agent: "codex", Tool: "deploy_app", App: "blog", Outcome: Started, Change: true},
		{ID: "3", At: at.Add(2 * time.Minute), Agent: "codex", Tool: "alarms", Outcome: Denied},
		{ID: "2", At: at.Add(9 * time.Minute), Agent: "codex", Tool: "deploy_app", App: "blog", Outcome: Failed, Change: true},
	} {
		if err := s.Append(server, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Recent(server)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v, %v", got, err)
	}
	if got[0].ID != "3" || got[1].ID != "2" || got[1].Outcome != Failed || !got[1].At.Equal(at.Add(time.Minute)) || got[2].ID != "1" {
		t.Errorf("sıra ya da son durum yanlış: %+v", got)
	}
}

func TestLogSurvivesBrokenLines(t *testing.T) {
	s := newStore(t)
	if err := s.Append(server, Entry{ID: "1", Tool: "alarms", Outcome: Done}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(s.log(server), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("yarım {\n{\"id\":\"\"}\n")
	_ = f.Close()
	if err := s.Append(server, Entry{ID: "2", Tool: "alarms", Outcome: Done}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Recent(server); err != nil || len(got) != 2 {
		t.Errorf("%v, %v", got, err)
	}
}

func TestAgentNameIsCleaned(t *testing.T) {
	s := newStore(t)
	dirty := "\x1b[31mko\u202edex\n" + strings.Repeat("ş", 200)
	if err := s.Append(server, Entry{ID: "1", Agent: dirty, Tool: "alarms", App: "blog\nsahte satır", Outcome: Done}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Recent(server)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if name := got[0].Agent; strings.ContainsAny(name, "\x1b\n\u202e") || len([]rune(name)) != maxAgentName || got[0].App != "" {
		t.Errorf("ad %q, uygulama %q", name, got[0].App)
	}
}

func TestLogStaysSmall(t *testing.T) {
	s := newStore(t)
	if err := s.Append(server, Entry{ID: "ilk", Tool: "alarms", Outcome: Done}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.log(server), []byte(strings.Repeat("x", maxLog)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := s.Append(server, Entry{ID: fmt.Sprint(i), Tool: "alarms", Outcome: Done}); err != nil {
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(s.log(server)); err != nil || info.Size() > 1000 {
		t.Errorf("günlük dönmedi: %v, %v", info, err)
	}
	if got, err := s.Recent(server); err != nil || len(got) != 3 {
		t.Errorf("%v, %v", got, err)
	}
}

func TestTwoAgentsWriteAtOnce(t *testing.T) {
	s := newStore(t)
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 50 {
				if err := s.Append(server, Entry{ID: fmt.Sprintf("%d-%d", w, i), At: time.Now(), Tool: "alarms", Outcome: Done}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if got, err := s.Recent(server); err != nil || len(got) != maxRecent {
		t.Errorf("%d kayıt, %v", len(got), err)
	}
	raw, err := os.ReadFile(s.log(server))
	if err != nil || strings.Count(string(raw), "\n") != 200 {
		t.Errorf("satır kayboldu: %d, %v", strings.Count(string(raw), "\n"), err)
	}
}
