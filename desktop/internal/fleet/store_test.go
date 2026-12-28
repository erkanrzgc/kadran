package fleet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPlatform(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	v := json.RawMessage(`{"alarms":[{"kind":"database_down","target":"blog","severity":"ALARM_SEVERITY_WARNING","since_unix":"123"}]}`)
	save := func(listed bool) {
		t.Helper()
		if e := s.Save("target", "alarms.list", v, func() bool { return listed }); e != nil {
			t.Fatal(e)
		}
	}
	save(false)
	if s.Read("target").Alarms != nil {
		t.Fatal("sunucu silindi")
	}
	save(true)
	raw, e := os.ReadFile(filepath.Join(dir, "fleet.json"))
	if runtime.GOOS != "windows" {
		if !os.IsNotExist(e) || s.Enabled() {
			t.Fatal(e)
		}
		return
	}
	if e != nil || strings.Contains(string(raw), "database_down") || New(dir).Read("target").Alarms == nil {
		t.Fatal(e)
	}
	if e = s.Enable(false); e != nil || New(dir).Enabled() {
		t.Fatal(e)
	}
}

func TestSnapshot(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	var plain string
	identity := func(b []byte) ([]byte, error) { return b, nil }
	s.seal = func(b []byte) ([]byte, error) { plain = string(b); return b, nil }
	s.open = identity
	listed := func() bool { return true }
	save := func(kind, raw string) {
		t.Helper()
		if e := s.Save("a", kind, json.RawMessage(raw), listed); e != nil {
			t.Fatal(e)
		}
	}
	save("apps.overview", `{"apps":[{"name":"blog","domain":"a.example.org","repository":"web","branch":"main","replicas":1,"state":"never","releaseCount":0,"env":{"ENV_KEY":"ENV_VALUE"},"build_args":{"BUILD_KEY":"BUILD_VALUE"}}]}`)
	save("alarms.list", `{"alarms":[{"kind":"database_down","target":"blog","severity":"ALARM_SEVERITY_WARNING","since_unix":"123","detail":"DETAIL"}]}`)
	save("databases.list", `{"apps":[{"id":"blog","db":{"state":"running","memory":"123"},"redis":{"state":"absent","memory":"0"}}]}`)
	for _, word := range []string{"ENV_KEY", "ENV_VALUE", "BUILD_KEY", "BUILD_VALUE", "DETAIL"} {
		if strings.Contains(plain, word) {
			t.Fatal(word)
		}
	}
	v := s.Read("a")
	if v.Apps == nil || v.Alarms == nil || v.Databases == nil || len(v.Databases.Rows) != 1 || v.Apps.Seen.IsZero() {
		t.Fatal(plain)
	}
	save("apps.overview", `{"apps":[{"name":"blog","state":"failed"}]}`)
	save("databases.list", `{"apps":[{"id":"blog","db":{"state":"failed"}}]}`)
	save("alarms.list", `{}`)
	save("alarms.list", `{"alarms":[],"incomplete":true}`)
	save("databases.list", `{"apps":[{"id":"blog","db":{"state":"running"},"redis":{"state":"absent"}}]}`)
	if s.Read("a").Apps.Seen != v.Apps.Seen || s.Read("a").Databases.Seen != v.Databases.Seen || s.Read("a").Alarms.Seen != v.Alarms.Seen {
		t.Fatal("partial")
	}
	path := filepath.Join(dir, "fleet.json")
	original := plain
	for _, bad := range []string{"{", strings.Replace(original, `"version":1`, `"version":3`, 1), strings.Replace(original, "a.example.org", "a.example.org/path", 1), strings.Replace(original, v.Apps.Seen.Format(time.RFC3339Nano), "2000-01-01T00:00:00Z", 1)} {
		if e := os.WriteFile(path, []byte(bad), 0600); e != nil {
			t.Fatal(e)
		}
		if s.Read("a").Apps != nil {
			t.Fatal(bad)
		}
		// Bozuk dosya kalıcı engel olmaz: sonraki başarılı okuma üstüne yazar.
		save("alarms.list", `{"alarms":[]}`)
		if s.Read("a").Alarms == nil {
			t.Fatal("bozuk dosyadan sonra yazılmadı", bad)
		}
	}
	if e := os.WriteFile(path, []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := s.Remove("a"); e != nil {
		t.Fatal("bozuk dosyada sunucu silinemedi", e)
	}
	if e := s.Enable(false); e != nil {
		t.Fatal(e)
	}
	save("alarms.list", `{"alarms":[]}`)
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
