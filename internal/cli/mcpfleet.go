package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/agents"
	"github.com/erkanrzgc/kadran/internal/mcp"
	"github.com/erkanrzgc/kadran/internal/servers"
)

// ── Tek bağlantıdan bütün sunucular (K-222) ───────────────────────────

const mcpFleetInstructions = "The Kadran servers saved on this computer: their apps, logs, alarms, traffic and backups. " +
	"Call list_servers first; the other tools take one of those names as `server`. " +
	"A server the user has not opened on the Agents page of Kadran answers nothing. " + mcpRules

// mcpFleet, hedefsiz `kadran mcp`: araçlar sunucunun kayıtlı adını alır. Her
// sunucunun bağlantısı, izni, kaydı ve işi ayrıdır.
type mcpFleet struct {
	cli     *cli
	timeout time.Duration
	// sessions, hedefe göre: adı değişen sunucu işini kaybetmez.
	sessions map[string]*mcpSession
	// last, en son değişiklik istenen sunucu.
	last *mcpSession
}

func (c *cli) newMCPFleet(timeout time.Duration) *mcpFleet {
	own := *c
	own.stderr = &lockedWriter{w: c.stderr}
	return &mcpFleet{cli: &own, timeout: timeout, sessions: map[string]*mcpSession{}}
}

// saved, kayıtlı sunucular. Her çağrıda okunur: sonradan eklenen de görünür.
func (f *mcpFleet) saved() ([]servers.Server, error) {
	list, err := f.cli.servers.Load()
	if err != nil {
		fmt.Fprintln(f.cli.stderr, err)
		return nil, errors.New("the list of saved servers could not be read")
	}
	return list, nil
}

// session, adı verilen sunucunun oturumu. Yalnız kayıtlı ad kabul edilir:
// yardımcı kendi seçtiği bir adrese bağlanamasın.
func (f *mcpFleet) session(name string) (*mcpSession, error) {
	list, err := f.saved()
	if err != nil {
		return nil, err
	}
	if name == "" && len(list) == 1 {
		name = list[0].Name
	}
	i := slices.IndexFunc(list, func(s servers.Server) bool { return s.Name == name })
	if i < 0 {
		names := make([]string, 0, len(list))
		for _, s := range list {
			names = append(names, plainText(s.Name))
		}
		if name == "" {
			return nil, fmt.Errorf("say which server you mean: %s", strings.Join(names, ", "))
		}
		return nil, fmt.Errorf("no saved server has this name; the saved servers are: %s", strings.Join(names, ", "))
	}
	if s := f.sessions[list[i].Target]; s != nil {
		return s, nil
	}
	s, err := f.cli.newMCPSession(list[i].Target, f.timeout)
	if err != nil {
		return nil, err
	}
	s.explicit = true
	s.cli.serverName, s.cli.serverTarget = list[i].Name, list[i].Target
	f.sessions[list[i].Target] = s
	return s, nil
}

func (f *mcpFleet) tools() []mcp.Tool {
	out := []mcp.Tool{{Name: "list_servers", Title: "Servers", Call: f.list,
		Description: "The servers saved on this computer and what the user allows you to do on each. Call this first."}}
	for _, tool := range (&mcpSession{}).tools() {
		if tool.Name == "app_store" {
			// Liste Kadran'ın içinden gelir: sunucu da izin de gerekmez.
			tool.Call = mcpCatalog
			out = append(out, tool)
			continue
		}
		out = append(out, f.routed(tool))
	}
	return out
}

// routed, aracı `server` alanının gösterdiği oturuma yollar.
func (f *mcpFleet) routed(tool mcp.Tool) mcp.Tool {
	changes, followsLast := tool.Effect != mcp.Reads, tool.Name == "last_change"
	server := mcp.Param{Name: "server", Required: changes, Description: "the server's name, as list_servers gives it"}
	switch {
	case followsLast:
		server.Description += "; the server you changed last when left out"
	case !changes:
		server.Description += "; may be left out when there is only one"
	}
	tool.Params = append([]mcp.Param{server}, tool.Params...)
	tool.Call = func(ctx context.Context, args mcp.Args) (string, error) {
		name := args.Text("server")
		if changes && name == "" {
			return "", errors.New("say which server to change")
		}
		if followsLast && name == "" {
			if f.last == nil {
				return "nothing was changed in this session", nil
			}
			return f.last.lastChange(ctx, args)
		}
		s, err := f.session(name)
		if err != nil {
			return "", err
		}
		if changes {
			f.last = s
		}
		for _, own := range s.tools() {
			if own.Name == tool.Name {
				return own.Call(ctx, args)
			}
		}
		return "", errors.New("unknown tool")
	}
	return tool
}

type mcpServer struct {
	Name    string             `json:"name"`
	Allowed agents.Permissions `json:"allowed"`
	Note    string             `json:"note,omitempty"`
}

// list, adları ve izinleri verir; adres yardımcıya gitmez.
func (f *mcpFleet) list(context.Context, mcp.Args) (string, error) {
	list, err := f.saved()
	if err != nil {
		return "", err
	}
	out := make([]mcpServer, 0, len(list))
	for _, srv := range list {
		s, err := f.session(srv.Name)
		if err != nil {
			return "", err
		}
		item := mcpServer{Name: plainText(srv.Name)}
		if item.Allowed, err = s.permissions(); err != nil {
			item.Note = "the permissions could not be read, so nothing is allowed"
		} else if !item.Allowed.Read {
			item.Note = "closed: the user can open it on the Agents page of Kadran"
		}
		item.Allowed.Apps = append([]string{}, item.Allowed.Apps...)
		out = append(out, item)
	}
	raw, err := json.Marshal(out)
	return string(raw), err
}

func (f *mcpFleet) finish() {
	for _, s := range f.sessions {
		s.finish()
	}
}
