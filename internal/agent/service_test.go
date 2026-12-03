package agent

import (
	"context"
	"encoding/json"
	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"path/filepath"
	"testing"
	"time"
)

func setup(t *testing.T) Service {
	t.Helper()
	dir := t.TempDir()
	if e := crm.Init(dir); e != nil {
		t.Fatal(e)
	}
	c, e := crm.LoadConfig(filepath.Join(dir, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	s, e := crm.Open(filepath.Join(dir, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return Service{Store: s, Brain: c}
}
func TestHeadlessAgentJourney(t *testing.T) {
	s := setup(t)
	call := func(name string, v any) Result { b, _ := json.Marshal(v); return s.Call(name, b) }
	r := call("crm_create_entity", EntityInput{"person", "Alex Example"})
	if !r.OK {
		t.Fatal(r)
	}
	entity := r.Data.(crm.Entity)
	r = call("crm_search", Search{Query: "Alex", Limit: 1})
	if !r.OK || r.Data.(PageResult).Total != 1 {
		t.Fatal(r)
	}
	d := crm.Deal{Title: "Agent pilot", EntityID: entity.ID, Stage: "lead", Currency: "USD"}
	r = call("crm_save_opportunity", d)
	if !r.OK {
		t.Fatal(r)
	}
	d = r.Data.(crm.Deal)
	old := d
	d.Stage = "proposal"
	if r = call("crm_save_opportunity", d); !r.OK {
		t.Fatal(r)
	}
	r = call("crm_save_opportunity", old)
	if r.OK || r.Error.Code != "conflict" || r.Error.Retryable {
		t.Fatal(r)
	}
	r = call("crm_create_draft", crm.Draft{DealID: d.ID, Recipient: "alex@example.test", Body: "Scope ready"})
	if !r.OK || r.Data.(crm.Draft).Status != "draft" {
		t.Fatal(r)
	}
	r = call("crm_search", Search{Limit: 101})
	if r.OK || r.Error.Code != "invalid_input" {
		t.Fatal(r)
	}
	s.Brain.Mode = "markdown"
	r = call("crm_create_entity", EntityInput{"person", "Must not write"})
	if r.OK || r.Error.Code != "read_only" {
		t.Fatal(r)
	}
	r = call("crm_save_opportunity", crm.Deal{Title: "Invalid link", EntityID: "missing", Stage: "lead", Currency: "USD"})
	if r.OK {
		t.Fatal("unknown entity accepted")
	}
}
func TestMCPDiscoveryAndCalls(t *testing.T) {
	s := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	server := NewMCP(s)
	ss, e := server.Connect(ctx, a, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "robot-test", Version: "1"}, nil)
	cs, e := client.Connect(ctx, b, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil || len(list.Tools) != len(Names) {
		t.Fatal(list, e)
	}
	for _, tool := range list.Tools {
		if tool.InputSchema == nil {
			t.Fatal("missing tool schema")
		}
	}
	for _, c := range []struct {
		name      string
		args      map[string]any
		wantError bool
	}{
		{"crm_capabilities", map[string]any{}, false},
		{"crm_create_entity", map[string]any{"kind": "person", "name": "Alex Example"}, false},
		{"crm_search", map[string]any{"query": "Alex", "limit": 1}, false},
		{"crm_save_opportunity", map[string]any{"title": "MCP pilot", "stage": "lead", "currency": "USD"}, false},
		{"crm_search", map[string]any{"limit": 101}, true},
	} {
		result, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: c.name, Arguments: c.args})
		if e != nil || result == nil || result.IsError != c.wantError {
			t.Fatalf("%s: %#v %v", c.name, result, e)
		}
		if result.StructuredContent == nil {
			t.Fatalf("%s missing structured result", c.name)
		}
	}
}
func TestPaginationAndInput(t *testing.T) {
	s := setup(t)
	for _, name := range []string{"A", "B", "C"} {
		if _, e := crm.CreateEntity(s.Brain, "person", name); e != nil {
			t.Fatal(e)
		}
	}
	r := s.Call("crm_search", []byte(`{"limit":2}`))
	p := r.Data.(PageResult)
	if p.NextOffset == nil || *p.NextOffset != 2 || len(p.Items.([]EntitySummary)) != 2 {
		t.Fatal(r)
	}
	r = s.Call("crm_search", []byte(`{"offset":2,"limit":2}`))
	p = r.Data.(PageResult)
	if p.NextOffset != nil || len(p.Items.([]EntitySummary)) != 1 {
		t.Fatal(r)
	}
	for _, raw := range []string{`null`, `{"unknown":true}`, `{} {}`} {
		r = s.Call("crm_capabilities", []byte(raw))
		if r.OK {
			t.Fatal(raw)
		}
	}
}
