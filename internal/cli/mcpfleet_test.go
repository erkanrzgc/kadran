package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/client"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/servers"
)

const homeServer, shopServer = "kimse@home.example", "kimse@shop.example"

type fleetHarness struct {
	t     *testing.T
	c     *cli
	store agents.Store
	rpcs  map[string]*writeRPC
	dials []string
}

func newFleet(t *testing.T, list ...servers.Server) *fleetHarness {
	t.Helper()
	c, _, _ := newTestCLI("")
	dir := t.TempDir()
	c.agents = agents.Store{Dir: filepath.Join(dir, "agents")}
	c.servers = servers.Store{Path: filepath.Join(dir, "servers.json")}
	if _, err := c.servers.Update(func([]servers.Server) ([]servers.Server, error) { return list, nil }); err != nil {
		t.Fatal(err)
	}
	h := &fleetHarness{t: t, c: c, store: c.agents, rpcs: map[string]*writeRPC{}}
	c.dial = func(_ context.Context, target string) (*client.Client, *kadranv1.PingResponse, error) {
		h.dials = append(h.dials, target)
		if h.rpcs[target] == nil {
			h.rpcs[target] = &writeRPC{}
		}
		return client.NewWithRPC(h.rpcs[target]), &kadranv1.PingResponse{}, nil
	}
	return h
}

func twoServers(t *testing.T) *fleetHarness {
	return newFleet(t, servers.Server{Name: "home", Target: homeServer}, servers.Server{Name: "shop", Target: shopServer})
}

func (h *fleetHarness) allow(target string, p agents.Permissions) {
	h.t.Helper()
	if err := h.store.Save(target, p); err != nil {
		h.t.Fatal(err)
	}
}

// ask, çağrıları tek bağlantıda, gerçek protokolle ve gerçek komutla yapar.
func (h *fleetHarness) ask(calls ...string) []string {
	h.t.Helper()
	var in, out bytes.Buffer
	in.WriteString(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"test"}}}` + "\n")
	for i, call := range calls {
		tool, args, _ := strings.Cut(call, " ")
		if args == "" {
			args = "{}"
		}
		fmt.Fprintf(&in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`+"\n", i+1, tool, args)
	}
	h.c.stdin, h.c.stdout = &in, &out
	if code := h.c.runMCP(h.t.Context(), nil); code != ExitOK {
		h.t.Fatalf("çıkış %d", code)
	}
	return strings.Split(strings.TrimSpace(out.String()), "\n")[1:]
}

func TestFleetStartsClosedAndNamesThePlaceToOpenIt(t *testing.T) {
	h := twoServers(t)
	h.allow(homeServer, agents.Permissions{Read: true, Deploy: true, Apps: []string{"web"}})
	got := h.ask("list_servers", `list_apps {"server":"shop"}`, `list_apps {"server":"home"}`)
	var reply struct {
		Result struct{ Content []struct{ Text string } }
	}
	if err := json.Unmarshal([]byte(got[0]), &reply); err != nil {
		t.Fatal(err)
	}
	var list []mcpServer
	if err := json.Unmarshal([]byte(reply.Result.Content[0].Text), &list); err != nil || len(list) != 2 {
		t.Fatalf("%s, %v", got[0], err)
	}
	if !list[0].Allowed.Read || list[0].Allowed.Apps[0] != "web" || list[1].Allowed.Read || !strings.Contains(list[1].Note, "Agents page") {
		t.Errorf("%+v", list)
	}
	if strings.Contains(got[0], "example") {
		t.Errorf("adres yardımcıya gitti: %s", got[0])
	}
	if !strings.Contains(got[1], `"isError":true`) || !strings.Contains(got[1], "Agents page") {
		t.Errorf("izni kaydedilmemiş sunucu açık: %s", got[1])
	}
	if strings.Contains(got[2], `"isError":true`) {
		t.Error(got[2])
	}
	// Bağlantı yalnız okunan sunucuya, ilk araçta.
	if len(h.dials) != 1 || h.dials[0] != homeServer {
		t.Errorf("bağlantılar %v", h.dials)
	}
}

func TestFleetWritesOnlyToTheNamedServer(t *testing.T) {
	h := twoServers(t)
	h.allow(homeServer, agents.Permissions{Backup: true})
	h.allow(shopServer, agents.Permissions{Backup: true})
	got := h.ask("create_backup", `create_backup {"server":""}`, `create_backup {"server":"kimse@shop.example"}`, `create_backup {"server":"shop"}`, "last_change")
	for i, want := range []string{"missing: server", "say which server", "no saved server", "backup taken", "backup taken"} {
		if !strings.Contains(got[i], want) {
			t.Errorf("%d: %s", i, got[i])
		}
	}
	if h.rpcs[homeServer] != nil || len(h.rpcs[shopServer].calls) != 1 {
		t.Errorf("çağrılar %v", h.rpcs)
	}
	if log, err := h.store.Recent(shopServer); err != nil || len(log) != 1 || log[0].Tool != "create_backup" {
		t.Errorf("%v, %v", log, err)
	}
	if log, _ := h.store.Recent(homeServer); len(log) != 0 {
		t.Errorf("öteki sunucunun kaydı: %v", log)
	}
}

func TestFleetWithOneServerNeedsNoNameToRead(t *testing.T) {
	h := newFleet(t, servers.Server{Name: "home", Target: homeServer})
	h.allow(homeServer, agents.Permissions{Read: true})
	if got := h.ask("alarms", "last_change"); strings.Contains(got[0], `"isError":true`) || !strings.Contains(got[1], "nothing was changed") {
		t.Error(got)
	}
	// Değiştiren araç tek sunucuda da adı ister.
	h.allow(homeServer, agents.Permissions{Read: true, Backup: true})
	if got := h.ask(`create_backup {"server":""}`); !strings.Contains(got[0], "say which server") {
		t.Error(got)
	}
	two := twoServers(t)
	two.allow(homeServer, agents.Permissions{Read: true})
	if got := two.ask("alarms", "app_store"); !strings.Contains(got[0], "home, shop") || strings.Contains(got[1], `"isError":true`) {
		t.Error(got)
	}
}

// Kayıtlı sunucu yoksa hedefsiz komut eskisi gibi bu makinedeki Kadran'dır;
// hedefli komut da izni kaydedilmemiş sunucuda okumaya devam eder.
func TestMCPWithoutSavedServersIsTheLocalOne(t *testing.T) {
	h := newFleet(t)
	if got := h.ask("alarms"); strings.Contains(got[0], `"isError":true`) || len(h.dials) != 1 || h.dials[0] != "" {
		t.Errorf("%v, %v", got, h.dials)
	}
}

func TestFleetToolsRequireAServerToChange(t *testing.T) {
	c, _, _ := newTestCLI("")
	for _, tool := range c.newMCPFleet(defaultTimeout).tools() {
		has, required := false, false
		for _, p := range tool.Params {
			if p.Name == "server" {
				has, required = true, p.Required
			}
		}
		if own := tool.Name == "list_servers" || tool.Name == "app_store"; has == own || required != (tool.Effect != 0) {
			t.Errorf("%s: server alanı %v, zorunlu %v", tool.Name, has, required)
		}
	}
}
