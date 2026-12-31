// Package mcp, Model Context Protocol'ün araç kısmını stdio üzerinde konuşur
// (K-195): Claude, Codex gibi bir yardımcı sunucuyu bu araçlarla okur.
//
// İletiler satır satır JSON-RPC 2.0'dır. Paket Kadran'ı bilmez; araçları çağıran
// verir.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"time"
)

// maxMessage, tek iletinin üst sınırı.
const maxMessage = 1 << 20

// versions, konuşulan protokol sürümleri; yenisi önde.
var versions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// JSON-RPC hata kodları.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
)

// Effect, aracın sunucuda bıraktığı iz. İstemci kullanıcıya sorup sormayacağına
// buna bakarak karar verebilir; izin denetimi değildir.
type Effect int

const (
	Reads   Effect = iota // hiçbir şey değişmez
	Adds                  // yeni bir şey oluşur, var olana dokunulmaz
	Changes               // yayındaki bir şey değişir
)

// Tool, yardımcının çağırabildiği bir araç.
type Tool struct {
	Name        string
	Title       string
	Description string
	Effect      Effect
	// Params, aracın aldığı alanlar; başka alan kabul edilmez.
	Params []Param
	Call   func(ctx context.Context, args Args) (string, error)
}

// Param, bir aracın alanı.
type Param struct {
	Name        string
	Description string
	// Integer: tam sayı; değilse metin.
	Integer  bool
	Required bool
}

// Args, denetlenmiş alanlar.
type Args struct {
	// Agent, istemcinin bağlanırken söylediği ad. Denetlenmemiştir.
	Agent   string
	text    map[string]string
	numbers map[string]int
}

// Text, metin alanı; verilmediyse boş.
func (a Args) Text(name string) string { return a.text[name] }

// Int, sayı alanı; verilmediyse fallback.
func (a Args) Int(name string, fallback int) int {
	if n, ok := a.numbers[name]; ok {
		return n
	}
	return fallback
}

// Server, bir istemciyle konuşur.
type Server struct {
	Name, Version string
	// Instructions, yardımcıya bağlanınca verilen kısa açıklama.
	Instructions string
	Tools        []Tool
}

type request struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

// Serve, girdi kapanana kadar istekleri sırayla yanıtlar.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 0, 64<<10), maxMessage)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	c := &connection{Server: s}
	for ctx.Err() == nil && lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 {
			continue
		}
		if reply := c.handle(ctx, line); reply != nil {
			if err := enc.Encode(reply); err != nil {
				return fmt.Errorf("could not answer: %w", err)
			}
		}
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

// connection, tek istemcinin durumudur: araçlar ancak `initialize` sonrası açılır.
type connection struct {
	*Server
	ready bool
	agent string
}

// handle, bildirimlere nil döner: onlara yanıt verilmez.
func (c *connection) handle(ctx context.Context, line []byte) *response {
	if !json.Valid(line) {
		return failed(nil, &rpcError{codeParse, "the message is not JSON"})
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil || len(req.ID) > 0 && !validID(req.ID) {
		return failed(nil, &rpcError{codeInvalidRequest, "the message is not a JSON-RPC 2.0 request"})
	}
	if req.Version != "2.0" || req.Method == "" {
		return failed(req.ID, &rpcError{codeInvalidRequest, "the message is not a JSON-RPC 2.0 request"})
	}
	if len(req.ID) == 0 {
		return nil
	}
	result, err := c.dispatch(ctx, req)
	if err != nil {
		return failed(req.ID, err)
	}
	return &response{Version: "2.0", ID: req.ID, Result: result}
}

// validID: protokol yalnız metin ve tam sayı kimlik kabul eder.
func validID(id json.RawMessage) bool {
	if id[0] == '"' {
		return true
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

func failed(id json.RawMessage, err *rpcError) *response {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return &response{Version: "2.0", ID: id, Error: err}
}

func (c *connection) dispatch(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "ping":
		return struct{}{}, nil
	case "initialize":
		if c.ready {
			return nil, &rpcError{codeInvalidRequest, "this connection is already initialized"}
		}
		result, err := c.initialize(req.Params)
		c.ready = err == nil
		return result, err
	}
	if !c.ready {
		return nil, &rpcError{codeInvalidRequest, "send initialize first"}
	}
	switch req.Method {
	case "tools/list":
		return map[string]any{"tools": c.describe()}, nil
	case "tools/call":
		return c.call(ctx, req.Params)
	default:
		return nil, &rpcError{codeNoMethod, "unknown method: " + req.Method}
	}
}

func (c *connection) initialize(params json.RawMessage) (any, *rpcError) {
	var asked struct {
		Version string `json:"protocolVersion"`
		Client  struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if err := json.Unmarshal(params, &asked); err != nil {
		return nil, &rpcError{codeInvalidParams, "initialize needs a protocolVersion"}
	}
	if _, err := time.Parse(time.DateOnly, asked.Version); err != nil {
		return nil, &rpcError{codeInvalidParams, "protocolVersion must be a date in YYYY-MM-DD format"}
	}
	c.agent = asked.Client.Name
	// Bilinmeyen sürüme en yenisi önerilir; kabul edip etmemek istemcinindir.
	version := versions[0]
	if slices.Contains(versions, asked.Version) {
		version = asked.Version
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": struct{}{}},
		"serverInfo":      map[string]string{"name": c.Name, "version": c.Version},
		"instructions":    c.Instructions,
	}, nil
}

func (s *Server) describe() []any {
	out := make([]any, 0, len(s.Tools))
	for _, tool := range s.Tools {
		properties, required := map[string]any{}, []string{}
		for _, p := range tool.Params {
			kind := "string"
			if p.Integer {
				kind = "integer"
			}
			properties[p.Name] = map[string]string{"type": kind, "description": p.Description}
			if p.Required {
				required = append(required, p.Name)
			}
		}
		out = append(out, map[string]any{
			"name": tool.Name, "title": tool.Title, "description": tool.Description,
			"inputSchema": map[string]any{
				"type": "object", "properties": properties, "required": required, "additionalProperties": false,
			},
			"annotations": map[string]bool{
				"readOnlyHint": tool.Effect == Reads, "destructiveHint": tool.Effect == Changes,
				"idempotentHint": tool.Effect == Reads, "openWorldHint": false,
			},
		})
	}
	return out
}

func (c *connection) call(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var asked struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &asked); err != nil {
		return nil, &rpcError{codeInvalidParams, "tools/call needs a tool name and arguments"}
	}
	i := slices.IndexFunc(c.Tools, func(t Tool) bool { return t.Name == asked.Name })
	if i < 0 {
		return nil, &rpcError{codeInvalidParams, fmt.Sprintf("unknown tool: %q", asked.Name)}
	}
	args, err := c.Tools[i].parse(asked.Arguments)
	if err != nil {
		return nil, &rpcError{codeInvalidParams, err.Error()}
	}
	args.Agent = c.agent
	text, err := c.Tools[i].Call(ctx, args)
	if err != nil {
		// Aracın hatası protokol hatası değildir: yardımcı nedeni okuyabilsin.
		return toolResult(err.Error(), true), nil
	}
	return toolResult(text, false), nil
}

func toolResult(text string, failed bool) any {
	return map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}, "isError": failed}
}

func (t Tool) parse(raw map[string]json.RawMessage) (Args, error) {
	args := Args{text: map[string]string{}, numbers: map[string]int{}}
	for name, value := range raw {
		i := slices.IndexFunc(t.Params, func(p Param) bool { return p.Name == name })
		if i < 0 {
			return Args{}, fmt.Errorf("%s does not take %q", t.Name, name)
		}
		if string(value) == "null" {
			return Args{}, fmt.Errorf("%q must not be null", name)
		}
		if t.Params[i].Integer {
			var n int
			if err := json.Unmarshal(value, &n); err != nil {
				return Args{}, fmt.Errorf("%q must be a whole number", name)
			}
			args.numbers[name] = n
			continue
		}
		var text string
		if err := json.Unmarshal(value, &text); err != nil {
			return Args{}, fmt.Errorf("%q must be text", name)
		}
		args.text[name] = text
	}
	for _, p := range t.Params {
		if _, given := raw[p.Name]; p.Required && !given {
			return Args{}, errors.New("missing: " + p.Name)
		}
	}
	return args, nil
}
