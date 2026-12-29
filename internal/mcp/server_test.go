package mcp

import (
	"context"
	"encoding/json"
	"errors"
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

func TestHandshakeAnswersInTheAskedVersion(t *testing.T) {
	for asked, want := range map[string]string{"2025-03-26": "2025-03-26", "1999-01-01": versions[0], "": versions[0]} {
		got := talk(t, testServer(),
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"`+asked+`","capabilities":{}}}`,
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

func TestToolsAreAnnouncedReadOnlyAndClosed(t *testing.T) {
	raw, _ := json.Marshal(talk(t, testServer(), `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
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
		got := talk(t, testServer(), `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":`+tc.args+`}`)
		result, _ := got[0]["result"].(map[string]any)
		content, _ := result["content"].([]any)
		if len(content) != 1 || !reflect.DeepEqual(content[0], map[string]any{"type": "text", "text": tc.want}) || result["isError"] != tc.failed {
			t.Errorf("%s: %v", tc.args, got)
		}
	}
	for _, args := range []string{
		`{"name":"delete","arguments":{}}`, `{"name":"logs","arguments":{}}`, `{"name":"logs","arguments":{"app":5}}`,
		`{"name":"logs","arguments":{"app":"blog","lines":"iki"}}`, `{"name":"logs","arguments":{"app":"blog","server":"x"}}`, `[]`,
	} {
		got := talk(t, testServer(), `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":`+args+`}`)
		if e, _ := got[0]["error"].(map[string]any); e == nil || e["code"] != float64(codeInvalidParams) {
			t.Errorf("%s kabul edildi: %v", args, got)
		}
	}
}

func TestBrokenMessagesDoNotStopTheServer(t *testing.T) {
	got := talk(t, testServer(), `{bozuk`, ``, `{"id":1,"method":"ping"}`, `{"jsonrpc":"2.0","id":2,"method":"yok"}`, `{"jsonrpc":"2.0","id":3,"method":"ping"}`)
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
