package notify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAutoDeployAlarmText(t *testing.T) {
	for lang, want := range map[string]string{
		"en": "blog: Auto-deploy needs attention",
		"tr": "blog: Otomatik dağıtımı kontrol edin",
	} {
		_, body := message(lang, []found{{server: "test", alarm: Alarm{Kind: "auto_deploy_failed", Target: "blog"}}})
		if body != want {
			t.Errorf("%s: %q", lang, body)
		}
	}
}

type fixture struct {
	on       bool
	language string
	servers  []Server
	alarms   map[string][]Alarm
	down     map[string]bool
	shown    []string
	warned   []string
	showErr  error
	listErr  error
	onRead   func()
	rules    Rules
	now      time.Time
}

func (f *fixture) watcher() *Watcher {
	return New(Deps{
		Rules: func() Rules {
			rules := f.rules
			rules.Enabled = f.on
			return rules
		},
		Now:      func() time.Time { return f.now },
		Language: func() string { return f.language },
		Servers:  func() ([]Server, error) { return f.servers, f.listErr },
		Alarms: func(_ context.Context, target string) ([]Alarm, error) {
			if f.onRead != nil {
				f.onRead()
			}
			if f.down[target] {
				return nil, errors.New("could not connect")
			}
			return f.alarms[target], nil
		},
		Show: func(title, body string) error {
			f.shown = append(f.shown, title+"|"+body)
			return f.showErr
		},
		Warn: func(m string) { f.warned = append(f.warned, m) },
	})
}

var (
	disk  = Alarm{ID: "disk_low:host", Kind: "disk_low", Target: "host", Since: "100"}
	redis = Alarm{ID: "redis_down:shop", Kind: "redis_down", Target: "shop"}
)

func newFixture() *fixture {
	return &fixture{on: true, language: "en", servers: []Server{{Name: "hetzner", Target: "a@one"}}, alarms: map[string][]Alarm{"a@one": {}}, down: map[string]bool{}}
}

func (f *fixture) expect(t *testing.T, when string, want ...string) {
	t.Helper()
	if !slices.Equal(f.shown, want) {
		t.Fatalf("%s: gösterilen %q, beklenen %q", when, f.shown, want)
	}
	f.shown = nil
}

func TestOnlyNewAlarmsAreShown(t *testing.T) {
	f := newFixture()
	f.alarms["a@one"] = []Alarm{disk}
	w := f.watcher()
	w.Round(t.Context())
	f.expect(t, "açılışta zaten açık olan alarm")
	f.alarms["a@one"] = []Alarm{disk, redis}
	w.Round(t.Context())
	f.expect(t, "yeni alarm", "New alarm on hetzner|shop: Redis is not running")
	w.Round(t.Context())
	f.expect(t, "aynı alarm ikinci turda")
	f.alarms["a@one"] = []Alarm{disk}
	w.Round(t.Context())
	f.alarms["a@one"] = []Alarm{disk, redis}
	w.Round(t.Context())
	f.expect(t, "kapanıp yeniden açılan alarm", "New alarm on hetzner|shop: Redis is not running")
}

func TestFailedReadKeepsWhatWasKnown(t *testing.T) {
	f := newFixture()
	f.alarms["a@one"] = []Alarm{disk}
	w := f.watcher()
	w.Round(t.Context())
	f.down["a@one"] = true
	w.Round(t.Context())
	f.down["a@one"] = false
	w.Round(t.Context())
	f.expect(t, "bağlantı gidip gelince eski alarm")
	f.down["a@one"] = true
	w.Round(t.Context())
	f.down["a@one"], f.alarms["a@one"] = false, []Alarm{disk, redis}
	w.Round(t.Context())
	f.expect(t, "kesintide açılan alarm", "New alarm on hetzner|shop: Redis is not running")
}

func TestTurningOffForgetsAndStaysQuiet(t *testing.T) {
	f := newFixture()
	w := f.watcher()
	w.Round(t.Context())
	f.on, f.alarms["a@one"] = false, []Alarm{redis}
	w.Round(t.Context())
	f.on = true
	w.Round(t.Context())
	f.expect(t, "kapalıyken açılan alarm")
	// Okuma sürerken kapatılırsa bildirim çıkmaz.
	f.alarms["a@one"] = []Alarm{redis, disk}
	f.onRead = func() { f.on = false }
	w.Round(t.Context())
	f.expect(t, "okuma sürerken kapatma")
}

func TestStoppedWatcherIsQuiet(t *testing.T) {
	f := newFixture()
	w := f.watcher()
	w.Round(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	f.alarms["a@one"] = []Alarm{disk}
	f.onRead = cancel
	w.Run(ctx)
	f.expect(t, "Kadran kapanırken")
}

func TestServersComeAndGo(t *testing.T) {
	f := newFixture()
	w := f.watcher()
	w.Round(t.Context())
	f.servers = append(f.servers, Server{Name: "gcp", Target: "b@two"})
	f.alarms["b@two"] = []Alarm{disk}
	w.Round(t.Context())
	f.expect(t, "yeni eklenen sunucunun eski alarmı")
	// Kaldırılıp yeniden eklenen sunucu baştan başlar.
	both := f.servers
	f.servers = both[:1]
	w.Round(t.Context())
	f.servers, f.alarms["b@two"] = both, []Alarm{disk, redis}
	w.Round(t.Context())
	f.expect(t, "yeniden eklenen sunucu")
	// Liste okunamazsa bilinenler durur.
	f.listErr = errors.New("busy")
	w.Round(t.Context())
	f.listErr = nil
	f.alarms["a@one"] = []Alarm{disk}
	w.Round(t.Context())
	f.expect(t, "liste okunamadıktan sonra", "New alarm on hetzner|The disk is almost full")
}

func TestOneNotificationPerRound(t *testing.T) {
	f := newFixture()
	f.language = "tr"
	f.servers = append(f.servers, Server{Name: "gcp", Target: "b@two"})
	f.alarms["b@two"] = []Alarm{}
	w := f.watcher()
	w.Round(t.Context())
	f.alarms["a@one"] = []Alarm{disk, redis}
	f.alarms["b@two"] = []Alarm{disk, {ID: "login_lockout:SHA256:x", Kind: "login_lockout", Target: "SHA256:x"}, {ID: "z", Kind: "z"}}
	f.showErr = errors.New("no tray")
	w.Round(t.Context())
	f.expect(t, "beş alarm", "5 yeni alarm|hetzner: Disk dolmak üzere\nhetzner: shop: Redis çalışmıyor\ngcp: Disk dolmak üzere\nve 2 tane daha")
	if !slices.Equal(f.warned, []string{"no tray"}) {
		t.Errorf("gösterim hatası günlüğe yazılmadı: %q", f.warned)
	}
}

func TestTextFromTheServerIsContained(t *testing.T) {
	long := strings.Repeat("a", 500)
	title, body := message("en", []found{{server: "x\ny\u202ez", alarm: Alarm{Kind: "redis_down", Target: long}}})
	if title != "New alarm on x yz" {
		t.Errorf("başlık %q", title)
	}
	if want := strings.Repeat("a", maxName-1) + "…: Redis is not running"; body != want {
		t.Errorf("gövde %q", body)
	}
	// Parmak izi, bilinmeyen tür ve onun metni bildirime girmez.
	for _, a := range []Alarm{{Kind: "login_lockout", Target: "SHA256:secret"}, {Kind: "secret", Target: "secret"}} {
		if _, body := message("en", []found{{server: "x", alarm: a}}); strings.Contains(body, "secret") {
			t.Errorf("%q bildirime girdi", body)
		}
	}
}

// Sunucuya eklenen bir alarm türü burada adsız kalmasın.
func TestEveryAlarmKindHasWords(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "internal", "alarm", "alarm.go"))
	if err != nil {
		t.Fatal(err)
	}
	kinds := regexp.MustCompile(`(?m)^\tKind\w+\s*= "([a-z_]+)"`).FindAllSubmatch(src, -1)
	if len(kinds) < 10 {
		t.Fatalf("yalnız %d alarm türü bulundu", len(kinds))
	}
	for _, k := range kinds {
		for lang, w := range map[string]words{"en": english, "tr": turkish} {
			if w.kinds[string(k[1])] == "" {
				t.Errorf("%s: %s için metin yok", lang, k[1])
			}
		}
	}
	if len(english.kinds) != len(kinds) || len(turkish.kinds) != len(kinds) {
		t.Errorf("sunucuda olmayan tür: %d, %d, sunucuda %d", len(english.kinds), len(turkish.kinds), len(kinds))
	}
}

// Düzelip iki yoklama arasında yeniden açılan alarm aynı ID ile gelir.
func TestReopenedAlarmIsNew(t *testing.T) {
	f := newFixture()
	f.alarms["a@one"] = []Alarm{disk}
	w := f.watcher()
	w.Round(t.Context())
	again := disk
	again.Since = "200"
	f.alarms["a@one"] = []Alarm{again}
	w.Round(t.Context())
	if len(f.shown) != 1 {
		t.Fatalf("gösterilen %q", f.shown)
	}
}

func TestMutedKindIsNotShownLater(t *testing.T) {
	f := newFixture()
	f.rules.Muted = []string{"redis_down"}
	w := f.watcher()
	w.Round(t.Context())
	f.alarms["a@one"] = []Alarm{disk, redis}
	w.Round(t.Context())
	f.expect(t, "kapatılan tür", "New alarm on hetzner|The disk is almost full")
	f.rules.Muted = nil
	w.Round(t.Context())
	f.expect(t, "tür yeniden açılınca eski alarm")
}

func TestQuietHoursHoldWarnings(t *testing.T) {
	f := newFixture()
	f.rules = Rules{Quiet: true, QuietFrom: 23 * 60, QuietTo: 8 * 60}
	at := func(hour, minute int) { f.now = time.Date(2027, 1, 2, hour, minute, 0, 0, time.Local) }
	at(23, 0)
	w := f.watcher()
	w.Round(t.Context())
	lockout := Alarm{ID: "l", Kind: "login_lockout", Severity: "ALARM_SEVERITY_CRITICAL"}
	f.alarms["a@one"] = []Alarm{disk, redis, lockout}
	w.Round(t.Context())
	f.expect(t, "gece yalnız kritik", "New alarm on hetzner|Too many wrong sign-in codes")
	// Düzelen alarm sabah bildirilmez.
	f.alarms["a@one"] = []Alarm{disk, lockout}
	at(7, 59)
	w.Round(t.Context())
	f.expect(t, "sessiz saatin sonu")
	at(8, 0)
	w.Round(t.Context())
	f.expect(t, "sabah hâlâ açık olan", "New alarm on hetzner|The disk is almost full")
	w.Round(t.Context())
	f.expect(t, "ikinci kez")
}

func TestQuietRange(t *testing.T) {
	for _, c := range []struct {
		from, to, at int
		want         bool
	}{{60, 120, 60, true}, {60, 120, 120, false}, {60, 120, 59, false}, {1380, 480, 0, true}, {1380, 480, 480, false}, {1380, 480, 1379, false}, {60, 60, 60, false}} {
		now := time.Date(2027, 1, 2, c.at/60, c.at%60, 0, 0, time.Local)
		if got := (Rules{Quiet: true, QuietFrom: c.from, QuietTo: c.to}).waits(disk, now); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
