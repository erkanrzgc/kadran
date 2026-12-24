package dbsetup

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func (f *fixture) restore(ctx context.Context, name string) (string, error) {
	before, err := f.m.Restore(ctx, "blog", name, Progress{
		Step:   func(s string) error { f.steps = append(f.steps, s); return nil },
		Output: func(data []byte, _ bool) error { f.out.Write(data); return nil },
	})
	return before.Name, err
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

func TestRestoreRefusals(t *testing.T) {
	const name = "20261225T223000Z"
	for reason, tc := range map[string]struct {
		output   func(k string) []logFrame
		name     string
		mentions string
		calls    int
	}{
		"yedek yok": {name: "20200101T000000Z", mentions: "no backup named"},
		"önceki hal alınamadı": {name: name, mentions: "nothing was changed", calls: 1,
			output: func(string) []logFrame { return nil }},
		"yükleme başarısız": {name: name, mentions: "was not changed", calls: 2,
			output: func(string) []logFrame { return []logFrame{{data: "bozuk\n", isStderr: true}} }},
		"son adımda kesildi": {name: name, mentions: "never a mix", calls: 2,
			output: func(k string) []logFrame { return []logFrame{{data: k + " swapping\n"}} }},
	} {
		t.Run(reason, func(t *testing.T) {
			f, now := backupFixture(t)
			if _, err := f.m.Backup(t.Context(), "blog"); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(time.Hour)
			calls := 0
			f.host.onJobLogs = func() {
				calls++
				if calls == tc.calls { // öncekiler sahte sunucunun gerçek yanıtını alır
					f.host.jobOutput = tc.output
				}
			}
			_, err := f.restore(t.Context(), tc.name)
			wantRefusal(t, err, tc.mentions)
			if calls != tc.calls || f.host.restored != "" {
				t.Errorf("%d iş koştu, %d bekleniyordu; yüklenen %q", calls, tc.calls, f.host.restored)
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
