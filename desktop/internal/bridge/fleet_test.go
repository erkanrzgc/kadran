package bridge

import (
	"encoding/json"
	"runtime"
	"testing"

	"github.com/erkanrzgc/kadran/internal/sidecar"
)

func TestFleetIdentity(t *testing.T) {
	h := newHarness(t, true)
	b, d := h.b, h.d
	other := "kadran-client@203.0.113.8"
	d.results["servers.list"] = json.RawMessage(`{"servers":[{"name":"one","target":"` + target + `"},{"name":"two","target":"` + other + `"}]}`)
	for _, p := range []struct{ server, domain string }{{target, "one.example.org"}, {other, "two.example.org"}} {
		d.results["apps.overview"] = json.RawMessage(`{"apps":[{"name":"blog","domain":"` + p.domain + `","replicas":1,"branch":"main","repository":"repo","releaseCount":0,"state":"never"}]}`)
		if _, e := b.AppsOverview(p.server); e != nil {
			t.Fatal(e)
		}
	}
	if runtime.GOOS == "windows" {
		v, e := b.FleetSnapshot(target)
		if e != nil || v.Apps == nil || v.Apps.Rows[0].Domain != "one.example.org" {
			t.Fatal(e, h.warn)
		}
		for _, msg := range []string{"session expired", "server unavailable"} {
			d.fail = &sidecar.Error{Message: msg}
			if _, e := b.AppsOverview(target); e == nil {
				t.Fatal(msg)
			}
			d.fail = nil
			after, e := b.FleetSnapshot(target)
			if e != nil || after.Apps == nil || !after.Apps.Seen.Equal(v.Apps.Seen) {
				t.Fatal(msg, after, e)
			}
		}
	}
	if b.OpenApp(target, "blog", "one.example.org") != nil || h.h.opened[0] != "https://one.example.org" || b.OpenApp(other, "bad", "") == nil {
		t.Fatal(h.h.opened)
	}
	// Ekrandaki ad eskidiyse başka site açılmaz, ölçülmez.
	if _, e := b.CheckSite(target, "blog", "old.example.org"); e == nil || b.OpenApp(target, "blog", "old.example.org") == nil || len(h.h.opened) != 1 {
		t.Fatal(e, h.h.opened)
	}
	// Aynı liste iki yerden istenir (filo turu ve Alarms sayfası): eskisi hata vermez.
	d.results["alarms.list"] = json.RawMessage(`{"alarms":[]}`)
	d.blockMethod = "alarms.list"
	d.started = make(chan struct{})
	d.unblock = make(chan struct{})
	first := make(chan error)
	go func() { _, e := b.AlarmsList(target); first <- e }()
	<-d.started
	if e := b.ClearFleet(); e != nil {
		t.Fatal(e)
	}
	close(d.unblock)
	if e := <-first; e != nil {
		t.Fatal("canlı yanıt atıldı:", e)
	}
	if v, _ := b.FleetSnapshot(target); v.Alarms != nil {
		t.Fatal("temizlenen liste geç yanıtla geri geldi")
	}
	// Saklama kapalıyken istenen liste, açıldıktan sonra gelse de saklanmaz.
	if e := b.SetFleetEnabled(false); e != nil {
		t.Fatal(e)
	}
	d.started, d.unblock = make(chan struct{}), make(chan struct{})
	go func() { _, e := b.AlarmsList(target); first <- e }()
	<-d.started
	if e := b.SetFleetEnabled(true); e != nil {
		t.Fatal(e)
	}
	close(d.unblock)
	if e := <-first; e != nil {
		t.Fatal(e)
	}
	if v, _ := b.FleetSnapshot(target); v.Alarms != nil {
		t.Fatal("kapalıyken istenen liste saklandı")
	}
	d.blockMethod = ""
	if _, e := b.AlarmsList(target); e != nil {
		t.Fatal(e)
	}
	if v, _ := b.FleetSnapshot(target); runtime.GOOS == "windows" && v.Alarms == nil {
		t.Fatal("açıkken okunan liste saklanmadı")
	}
	// Sunucu listeden başka bir yoldan (CLI) çıktıysa saklananı okunmaz.
	list := d.results["servers.list"]
	d.results["servers.list"] = json.RawMessage(`{"servers":[]}`)
	if v, e := b.FleetSnapshot(target); e != nil || v.Alarms != nil {
		t.Fatal("listede olmayan sunucunun kaydı okundu", e)
	}
	d.results["servers.list"] = list
	d.results["servers.remove"] = json.RawMessage(`{"servers":[]}`)
	d.blockMethod = "apps.overview"
	d.started = make(chan struct{})
	d.unblock = make(chan struct{})
	done := make(chan struct{})
	go func() { defer close(done); _, _ = b.AppsOverview(target) }()
	<-d.started
	if _, e := b.RemoveServer(target); e != nil {
		t.Fatal(e)
	}
	close(d.unblock)
	<-done
	v, e := b.FleetSnapshot(target)
	if e != nil || v.Apps != nil || b.OpenApp(target, "blog", "one.example.org") == nil {
		t.Fatal(v, e)
	}
}
