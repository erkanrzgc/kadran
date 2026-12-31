package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/agents"
)

const agentTarget = "root@203.0.113.10"

func agentHarness(t *testing.T, answer bool) (*harness, agents.Store) {
	t.Helper()
	hs := newHarness(t, answer)
	hs.b.deps.Agents = agents.Store{Dir: filepath.Join(t.TempDir(), "agents")}
	return hs, hs.b.deps.Agents
}

func TestAgentAccessGrowsOnlyWithConfirmation(t *testing.T) {
	const deploy = `{"read":true,"deploy":true,"rollback":false,"backup":false,"apps":["blog"]}`
	hs, store := agentHarness(t, false)
	if got, err := hs.b.AgentPermissions(agentTarget, json.RawMessage(deploy)); err != nil || got != (Cancelled{Cancelled: true}) {
		t.Fatalf("%v, %v", got, err)
	}
	if p, _ := store.Load(agentTarget); p.Deploy {
		t.Error("vazgeçilen izin kaydedildi")
	}
	hs, store = agentHarness(t, true)
	if _, err := hs.b.AgentPermissions(agentTarget, json.RawMessage(deploy)); err != nil {
		t.Fatal(err)
	}
	if p, _ := store.Load(agentTarget); !p.Deploy || len(hs.h.boxes) != 1 {
		t.Errorf("%+v, %d kutu", p, len(hs.h.boxes))
	}
	if box := hs.h.boxes[0]; !strings.Contains(box.Detail, agentTarget) || !strings.Contains(box.Detail, "blog") || !strings.Contains(box.Detail, "deploy") || strings.Contains(box.Detail, "back up") {
		t.Errorf("kutu: %+v", box)
	}
}

func TestWhichAgentChangesAsk(t *testing.T) {
	p := func(deploy, backup, read bool, apps ...string) agents.Permissions {
		return agents.Permissions{Read: read, Deploy: deploy, Backup: backup, Apps: apps}
	}
	for name, c := range map[string]struct {
		now, next agents.Permissions
		ask       bool
	}{
		"dağıtım açılıyor":           {p(false, false, true, "a"), p(true, false, true, "a"), true},
		"uygulamasız açılıyor":       {p(false, false, true), p(true, false, true), true},
		"yeni uygulama":              {p(true, false, true, "a"), p(true, false, true, "a", "b"), true},
		"yedek açılıyor":             {p(false, false, true), p(false, true, true), true},
		"okuma açılıyor":             {p(false, false, false), p(false, false, true), true},
		"kapatılıyor":                {p(true, true, true, "a"), p(false, false, false, "a"), false},
		"uygulama çıkarılıyor":       {p(true, false, true, "a", "b"), p(true, false, true, "a"), false},
		"yazma kapalıyken seçiliyor": {p(false, false, true), p(false, false, true, "a"), false},
	} {
		if widens(c.now, c.next) != c.ask {
			t.Errorf("%s: sorulsun mu beklenen %v", name, c.ask)
		}
	}
}

func TestAgentPermissionsRejectBadInput(t *testing.T) {
	hs, _ := agentHarness(t, true)
	for _, raw := range []string{``, `[]`, `{"read":true,"delete":true}`, `{"read":true,"apps":["../a"]}`, `{"read":"evet"}`} {
		if _, err := hs.b.AgentPermissions(agentTarget, json.RawMessage(raw)); err == nil {
			t.Errorf("%q kabul edildi", raw)
		}
	}
	if _, err := hs.b.AgentPermissions("-oProxyCommand=x", json.RawMessage(`{"read":true}`)); err == nil || len(hs.h.boxes) != 0 {
		t.Error("geçersiz hedef kabul edildi")
	}
	if _, err := hs.b.AgentState(""); err == nil {
		t.Error("boş hedef okundu")
	}
}

func TestAgentStateShowsWorkAndProblems(t *testing.T) {
	hs, store := agentHarness(t, true)
	state, err := hs.b.AgentState(agentTarget)
	if err != nil || state.Permissions.Read || state.Saved || state.Problem != "" || state.Permissions.Apps == nil || state.Entries == nil {
		t.Errorf("ilk hâl: %+v, %v", state, err)
	}
	if err := store.Append(agentTarget, agents.Entry{ID: "1", Agent: "codex", Tool: "alarms", Outcome: agents.Done}); err != nil {
		t.Fatal(err)
	}
	if state, _ = hs.b.AgentState(agentTarget); len(state.Entries) != 1 || state.Entries[0].Agent != "codex" {
		t.Errorf("%+v", state.Entries)
	}
	if err := store.Save(agentTarget, agents.Permissions{Read: true}); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(store.Dir, "*.json"))
	if err := os.WriteFile(files[0], []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if state, _ = hs.b.AgentState(agentTarget); state.Problem != "damaged" || state.Permissions.Read {
		t.Errorf("bozuk dosya: %+v", state)
	}
	// Bozuk dosyadan sonra okumayı açmak da onay ister.
	if _, err := hs.b.AgentPermissions(agentTarget, json.RawMessage(`{"read":true}`)); err != nil || len(hs.h.boxes) != 1 {
		t.Errorf("%v, %d kutu", err, len(hs.h.boxes))
	}
	if state, _ = hs.b.AgentState(agentTarget); state.Problem != "" || !state.Permissions.Read {
		t.Errorf("onarılmadı: %+v", state)
	}
}

func TestAgentVersionLine(t *testing.T) {
	for line, want := range map[string]string{"kadran v0.32.0 (abc)\nprotocol 3": "v0.32.0", "kadran dev": "dev", "başka": ""} {
		got := ""
		if m := versionLine.FindSubmatch([]byte(line)); m != nil {
			got = string(m[1])
		}
		if got != want {
			t.Errorf("%q: %q", line, got)
		}
	}
	if !slices.Contains(Whitelist, "AgentCommand") {
		t.Error("yöntem listede yok")
	}
}

func TestSetupCommand(t *testing.T) {
	root := t.TempDir()
	if got := setupCommand(root); got != "" {
		t.Errorf("kurulmamış komut: %q", got)
	}
	want := filepath.Join(root, "Programs", "kadran", "kadran.exe")
	if err := os.MkdirAll(want, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := setupCommand(root); got != "" {
		t.Errorf("dizin komut sayıldı: %q", got)
	}
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := setupCommand(root); got != want {
		t.Errorf("%q", got)
	}
	t.Chdir(root)
	if got := setupCommand(""); got != "" {
		t.Errorf("çalışma dizinindeki dosya seçildi: %q", got)
	}
}
