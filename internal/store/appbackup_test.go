package store

import (
	"fmt"
	"testing"
)

func TestAppBackupRetention(t *testing.T) {
	s := newAppStore(t)
	ctx := t.Context()
	a, err := s.CreateApp(ctx, sampleApp("web"))
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	if _, err = s.UpdateApp(ctx, a.ID, AppUpdate{DailyBackup: &yes}); err != nil {
		t.Fatal(err)
	}
	a, err = s.GetApp(ctx, a.ID)
	if err != nil || !a.DailyBackup {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		b := AppBackup{Name: fmt.Sprintf("20261201T0101%02dZ", i), Kind: []string{"manual", "daily", "before-restore"}[i%3]}
		if _, err := s.SaveAppBackup(ctx, a.ID, b, ""); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListAppBackups(ctx, a.ID)
	if err != nil || len(list) != 16 || list[0].Name != "20261201T010129Z" {
		t.Fatal(list, err)
	}
	counts := map[string]int{}
	for _, b := range list {
		counts[b.Kind]++
	}
	if counts["manual"] != 7 || counts["daily"] != 7 || counts["before-restore"] != 2 {
		t.Fatal(counts)
	}
}
