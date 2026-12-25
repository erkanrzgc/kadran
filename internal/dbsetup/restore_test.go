package dbsetup

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/erkanrzgc/kadran/internal/appdb"
)

func (f *fixture) restore(ctx context.Context, name string) (string, error) {
	before, err := f.m.Restore(ctx, "blog", name, Progress{
		Step:   func(s string) error { f.steps = append(f.steps, s); return nil },
		Output: func(data []byte, _ bool) error { f.out.Write(data); return nil },
	})
	return before.Previous.Name, err
}

// En eski yedek seçildiğinde, önce alınan yedek onu budamamalı.
func TestRestoreKeepsTheChosenBackup(t *testing.T) {
	f, now := backupFixture(t)
	for range 7 {
		if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(24 * time.Hour)
	}
	oldest := f.host.dumps[0]
	before, err := f.restore(t.Context(), oldest)
	if err != nil {
		t.Fatal(err)
	}
	if f.host.restored != oldest || before != "20270101T223000Z" || !slices.Contains(f.host.dumps, before) {
		t.Errorf("yüklenen %q, önceki halin yedeği %q, diskte %v", f.host.restored, before, f.host.dumps)
	}
	if !strings.Contains(f.backupNames(t), oldest) {
		t.Error("seçilen yedek listeden düştü")
	}
}

// Başarısız bir deneme veriyi değiştirmemeli, yüklediğini bırakmamalı ve
// yükleme olmadıysa yeni yedek alıp eskileri tüketmemeli.
func TestRestoreRefusals(t *testing.T) {
	const name = "20261225T223000Z"
	silent := func(string) []logFrame { return []logFrame{{data: "bozuk\n", isStderr: true}} }
	for reason, tc := range map[string]struct {
		name     string
		mode     string
		output   func(token string) []logFrame
		mentions string
		jobs     string
		dumps    int
	}{
		"yedek yok": {name: "20200101T000000Z", mentions: "no backup named", dumps: 1},
		"yükleme başarısız": {name: name, mode: modeLoad, output: silent, mentions: "was not changed",
			jobs: "load discard", dumps: 1},
		"önceki hal alınamadı": {name: name, mode: modeBackup, output: silent, mentions: "nothing was changed",
			jobs: "load backup discard", dumps: 1},
		"değiştirilemedi": {name: name, mode: modeSwap, mentions: "was not changed", jobs: "load backup swap discard", dumps: 2,
			output: func(k string) []logFrame { return []logFrame{{data: k + " unchanged\n"}} }},
		"son adım yanıtsız": {name: name, mode: modeSwap, output: silent, mentions: "never a mix",
			jobs: "load backup swap", dumps: 2},
	} {
		t.Run(reason, func(t *testing.T) {
			f, now := backupFixture(t)
			if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(time.Hour)
			f.host.jobs, f.host.brokenMode, f.host.brokenOutput = nil, tc.mode, tc.output
			_, err := f.restore(t.Context(), tc.name)
			wantRefusal(t, err, tc.mentions)
			if got := strings.Join(f.host.jobs, " "); got != tc.jobs || f.host.restored != "" || len(f.host.dumps) != tc.dumps {
				t.Errorf("işler %q, yerine konan %q, yedekler %v", got, f.host.restored, f.host.dumps)
			}
		})
	}
}

// Yükleme sırasında kopan istemci hiçbir şeyi değiştirmez; değiştirme
// başladıktan sonra kopan ise sonucu yarıda bırakmaz.
func TestRestoreAndDisconnect(t *testing.T) {
	for during, wantRestored := range map[string]bool{modeLoad: false, modeSwap: true} {
		t.Run(during, func(t *testing.T) {
			f, now := backupFixture(t)
			b, err := f.m.Backup(t.Context(), "blog")
			if err != nil {
				t.Fatal(err)
			}
			*now = now.Add(time.Hour)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.host.onJobLogs = func() {
				if f.host.open(f.host.containers[appdb.JobReleaseID], envMode) == during {
					cancel()
				}
			}
			_, err = f.restore(ctx, b.Name)
			if (err == nil) != wantRestored || (f.host.restored != "") != wantRestored || f.host.loaded != "" {
				t.Errorf("hata %v, yerine konan %q, kalan %q", err, f.host.restored, f.host.loaded)
			}
			if f.host.containers[appdb.JobReleaseID] != nil {
				t.Error("iş konteyneri kaldı")
			}
		})
	}
}

func TestRestoreNeedsAReadyDatabase(t *testing.T) {
	f := newFixture(t)
	f.host.brokenLogin = true
	_, _ = f.create(t.Context(), Limits{})
	_, err := f.restore(t.Context(), "20261225T223000Z")
	wantRefusal(t, err, "not ready")
}
