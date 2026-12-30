package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func talk(t *testing.T, s *Server, lines ...string) []map[string]any {
	t.Helper()
	var out strings.Builder
	if err := s.Serve(t.Context(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var replies []map[string]any
	for line := range strings.Lines(out.String()) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("satır JSON değil: %q", line)
		}
		replies = append(replies, m)
	}
	return replies
}

func testServer() *Server {
	return &Server{Name: "kadran", Version: "v1", Instructions: "read only", Tools: []Tool{{
		Name: "logs", Title: "Logs", Description: "reads logs",
		Params: []Param{{Name: "app", Required: true}, {Name: "lines", Integer: true}},
		Call: func(_ context.Context, a Args) (string, error) {
			if a.Text("app") == "yok" {
				return "", errors.New("app not found: yok")
			}
			return strings.Repeat(a.Text("app")+"<&>", a.Int("lines", 1)), nil
		},
	}}}
}

const hello = `{"jsonrpc":"2.0","id":"start","method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

func initialized(t *testing.T, lines ...string) []map[string]any {
	t.Helper()
	got := talk(t, testServer(), append([]string{hello, `{"jsonrpc":"2.0","method":"notifications/initialized"}`}, lines...)...)
	if len(got) == 0 || got[0]["result"] == nil {
		t.Fatalf("başlatma: %v", got)
	}
	return got[1:]
}

func TestHandshakeAnswersInTheAskedVersion(t *testing.T) {
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2025-03-26": "2025-03-26", "1999-01-01": versions[0]} {
		got := talk(t, testServer(),
			strings.Replace(hello, "2025-11-25", asked, 1),
			`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":"iki","method":"ping"}`)
		if len(got) != 2 {
			t.Fatalf("bildirime yanıt verildi ya da istek yanıtsız kaldı: %v", got)
		}
		result, _ := got[0]["result"].(map[string]any)
		if result["protocolVersion"] != want || got[1]["id"] != "iki" {
			t.Errorf("%q: %v", asked, got)
		}
	}
}

func TestToolsAnnounceWhatTheyChange(t *testing.T) {
	s := &Server{Tools: []Tool{{Name: "bak"}, {Name: "ekle", Effect: Adds}, {Name: "degistir", Effect: Changes}}}
	got := talk(t, s, hello, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	raw, err := json.Marshal(got[1]["result"])
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Tools []struct{ Annotations map[string]bool }
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Tools) != 3 {
		t.Fatalf("%s, %v", raw, err)
	}
	for i, want := range [][2]bool{{true, false}, {false, false}, {false, true}} {
		hints := list.Tools[i].Annotations
		if len(hints) < 3 || hints["readOnlyHint"] != want[0] || hints["destructiveHint"] != want[1] || hints["idempotentHint"] != want[0] {
			t.Errorf("%d. araç: %v", i, hints)
		}
	}
}

func TestToolsLearnTheAgentsName(t *testing.T) {
	var agent string
	s := &Server{Tools: []Tool{{Name: "bak", Call: func(_ context.Context, a Args) (string, error) {
		agent = a.Agent
		return "", nil
	}}}}
	talk(t, s, hello, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"bak"}}`)
	if agent != "test" {
		t.Errorf("ad %q", agent)
	}
}

func TestToolsAreAnnouncedReadOnlyAndClosed(t *testing.T) {
	raw, _ := json.Marshal(initialized(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	for _, want := range []string{`"readOnlyHint":true`, `"destructiveHint":false`, `"additionalProperties":false`, `"required":["app"]`, `"lines":{"description":"","type":"integer"}`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s yok: %s", want, raw)
		}
	}
}

func TestCallChecksArgumentsBeforeTheTool(t *testing.T) {
	for _, tc := range []struct {
		args, want string
		failed     bool
	}{
		{`{"name":"logs","arguments":{"app":"blog","lines":2}}`, "blog<&>blog<&>", false},
		{`{"name":"logs","arguments":{"app":"yok"}}`, "app not found: yok", true},
	} {
		got := initialized(t, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":`+tc.args+`}`)
		result, _ := got[0]["result"].(map[string]any)
		content, _ := result["content"].([]any)
		if len(content) != 1 || !reflect.DeepEqual(content[0], map[string]any{"type": "text", "text": tc.want}) || result["isError"] != tc.failed {
			t.Errorf("%s: %v", tc.args, got)
		}
	}
	for _, args := range []string{
		`{"name":"logs","arguments":{"app":null}}`, `{"name":"delete","arguments":{}}`, `{"name":"logs","arguments":{}}`, `{"name":"logs","arguments":{"app":5}}`,
		`{"name":"logs","arguments":{"app":"blog","lines":"iki"}}`, `{"name":"logs","arguments":{"app":"blog","server":"x"}}`, `[]`,
	} {
		got := initialized(t, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":`+args+`}`)
		if e, _ := got[0]["error"].(map[string]any); e == nil || e["code"] != float64(codeInvalidParams) {
			t.Errorf("%s kabul edildi: %v", args, got)
		}
	}
}

func TestBrokenMessagesDoNotStopTheServer(t *testing.T) {
	got := initialized(t, `{bozuk`, ``, `{"id":1,"method":"ping"}`, `{"jsonrpc":"2.0","id":2,"method":"yok"}`, `{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if len(got) != 4 || got[3]["error"] != nil {
		t.Fatalf("yanıtlar: %v", got)
	}
	for i, code := range []int{codeParse, codeInvalidRequest, codeNoMethod} {
		if e, _ := got[i]["error"].(map[string]any); e == nil || e["code"] != float64(code) {
			t.Errorf("%d. yanıt: %v", i, got[i])
		}
	}
	if _, has := got[0]["id"]; !has {
		t.Error("okunamayan isteğin yanıtında id yok")
	}
}

func TestOversizedMessageEndsTheConversation(t *testing.T) {
	var out strings.Builder
	if err := testServer().Serve(t.Context(), strings.NewReader(strings.Repeat("a", maxMessage+1)), &out); err == nil || out.Len() != 0 {
		t.Errorf("sınırı aşan ileti: %v, %q", err, out.String())
	}
}

func TestInitializeOncePerConnection(t *testing.T) {
	s := testServer()
	for range 2 {
		got := talk(t, s, `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"logs","arguments":{"app":"blog"}}}`,
			`{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":7}}`,
			hello, strings.Replace(hello, "start", "again", 1), `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`)
		if len(got) != 7 {
			t.Fatal(got)
		}
		for i, want := range []int{0, -32600, -32600, -32602, 0, -32600, 0} {
			e, _ := got[i]["error"].(map[string]any)
			if want == 0 && got[i]["result"] == nil || want != 0 && e["code"] != float64(want) {
				t.Errorf("%d: %v", i, got[i])
			}
		}
	}
}

func TestInvalidRequests(t *testing.T) {
	lines := []string{`[]`, `{"jsonrpc":"2.0","method":5}`}
	for _, id := range []string{"null", "true", "2.5", "{}", "[]"} {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"method":"ping"}`, id))
	}
	got := initialized(t, lines...)
	if len(got) != len(lines) {
		t.Fatal(got)
	}
	for i, r := range got {
		e, _ := r["error"].(map[string]any)
		if id, ok := r["id"]; !ok || id != nil || e["code"] != float64(codeInvalidRequest) {
			t.Errorf("%s: %v", lines[i], r)
		}
	}
}

func TestInvalidVersionLeavesConnectionUninitialized(t *testing.T) {
	for _, params := range []string{`null`, `{}`, `{"protocolVersion":null}`, `{"protocolVersion":""}`, `{"protocolVersion":"bad"}`, `{"protocolVersion":"2025-02-30"}`} {
		got := talk(t, testServer(), `{"jsonrpc":"2.0","id":1,"method":"initialize","params":`+params+`}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, hello)
		for i, want := range []int{-32602, -32600} {
			e, _ := got[i]["error"].(map[string]any)
			if e["code"] != float64(want) || got[2]["result"] == nil {
				t.Errorf("%s: %v", params, got)
				break
			}
		}
	}
}
