package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestTestNotification(t *testing.T) {
	hs := newHarness(t, true)
	if err := hs.b.TestNotification(); err != nil {
		t.Fatal(err)
	}
	if _, err := hs.b.SaveAppearance(json.RawMessage(`{"version":2,"language":"tr"}`)); err != nil {
		t.Fatal(err)
	}
	hs.h.notifyErr = errors.New("no\ntray")
	if err := hs.b.TestNotification(); err == nil || err.Error() != "no tray" {
		t.Errorf("hata %v", err)
	}
	want := []string{"Kadran notifications work|This is how a new alarm looks.", "Kadran bildirimleri çalışıyor|Yeni bir alarm açılınca böyle görünür."}
	if !slices.Equal(hs.h.notified, want) {
		t.Errorf("gösterilen %q", hs.h.notified)
	}
}

// Yanıtın gerçek biçimiyle uçtan uca: liste, ayar, alarm, bildirim.
func TestAlarmWatcherReadsServersAndSettings(t *testing.T) {
	hs := newHarness(t, true)
	server := map[string]any{"name": "hetzner", "target": "deploy@example.com"}
	alarms := func(list ...any) any {
		return map[string]any{"alarms": append([]any{}, list...), "delivery_is_local_only": true}
	}
	open := map[string]any{"id": "disk_low:host", "kind": "disk_low", "target": "host", "severity": "ALARM_SEVERITY_WARNING", "since_unix": "1", "detail": "x"}
	set := func(result any) {
		hs.d.mu.Lock()
		defer hs.d.mu.Unlock()
		hs.d.results = map[string]any{"servers.list": map[string]any{"servers": []any{server}}, "alarms.list": result}
	}
	w := newAlarmWatcher(hs.b)
	other := map[string]any{"id": "redis_down:shop", "kind": "redis_down", "target": "shop", "since_unix": "1"}
	set(alarms(other))
	w.Round(t.Context())
	set(map[string]any{"ok": true}) // alarm alanı olmayan yanıt "alarm yok" değildir
	w.Round(t.Context())
	set(alarms(other))
	w.Round(t.Context())
	if len(hs.h.notified) != 0 {
		t.Fatalf("zaten açık olan alarm yeni sanıldı: %q", hs.h.notified)
	}
	set(alarms(other, open))
	w.Round(t.Context())
	if len(hs.h.notified) != 1 || !strings.HasPrefix(hs.h.notified[0], "New alarm on hetzner|") {
		t.Fatalf("gösterilen %q", hs.h.notified)
	}
	if _, err := hs.b.SaveAppearance(json.RawMessage(`{"version":2,"notifications":false}`)); err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := hs.b.openAlarms(stopped, "deploy@example.com"); err == nil {
		t.Error("iptal edilen okuma dağıtıcıya iptal olarak gitmedi")
	}
	before := hs.d.count()
	w.Round(t.Context())
	if hs.d.count() != before {
		t.Error("bildirimler kapalıyken sunucuya soruldu")
	}
}
