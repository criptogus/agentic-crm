package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestModulesDisableWorkerSideEffectsAndDiscovery(t *testing.T) {
	s := setup(t)
	d, e := s.Store.SaveWith(s.Brain.Effective(), crm.Deal{Title: "Synthetic", Stage: "lead", Currency: "BRL"})
	if e != nil {
		t.Fatal(e)
	}
	result, e := s.Store.Execute("local-owner", s.Brain, crm.Command{Key: "queued", Operation: "plan_action", Action: &crm.ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "synthetic@example.test", Body: "Hello", ScheduledFor: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)}})
	if e != nil {
		t.Fatal(e)
	}
	var action crm.Action
	if e = json.Unmarshal(result.Value, &action); e != nil {
		t.Fatal(e)
	}
	s.Brain.Modules = map[string]bool{"outbound": false, "intelligence": false, "tasks": false, "backups": false, "reports": false, "learning": false, "revenue": false, "marketing": false}
	// Invalid backup configuration would fail if the disabled module ran.
	s.Brain.Backup = &crm.BackupPolicy{IntervalHours: 1}
	if r := s.Cycle(CycleInput{}); !r.OK {
		t.Fatal(r)
	}
	if r := s.ScheduledBackup(time.Now()); !r.OK || r.Data != nil {
		t.Fatal(r)
	}
	var state string
	s.Store.DB.QueryRow("SELECT state FROM actions WHERE id=?", action.ID).Scan(&state)
	if state != "scheduled" {
		t.Fatal("disabled outbound activated", state)
	}
	var n int
	s.Store.DB.QueryRow("SELECT count(*) FROM signals").Scan(&n)
	if n != 0 {
		t.Fatal("disabled intelligence emitted signals", n)
	}
	ready := s.Readiness()
	if ready["intelligence"] != "disabled" || ready["analytics"] != "disabled" || ready["tasks_available"] != false {
		t.Fatal(ready)
	}
	server, e := NewRemoteMCP(s.CallContext)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	ss, e := server.Connect(ctx, a, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "synthetic", Version: "1"}, nil)
	cs, e := client.Connect(ctx, b, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	list, e := cs.ListTools(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, tool := range list.Tools {
		if module := toolModule[tool.Name]; module != "" {
			t.Fatalf("disabled remote tool advertised: %s", tool.Name)
		}
	}
	if len(list.Tools) != len(s.enabledTools()) {
		t.Fatal("remote/local capability mismatch")
	}
	// Re-enable intelligence only: run_cycle must still leave outbound disabled.
	s.Brain.Modules["intelligence"] = true
	if r := s.Call("crm_signals", []byte(`{"op":"run_cycle"}`)); !r.OK {
		t.Fatal(r)
	}
	s.Store.DB.QueryRow("SELECT state FROM actions WHERE id=?", action.ID).Scan(&state)
	if state != "scheduled" {
		t.Fatal("run_cycle bypassed outbound module", state)
	}
}

func TestRemoteDiscoveryFailsClosed(t *testing.T) {
	_, e := NewRemoteMCP(func(context.Context, string, json.RawMessage) Result { return failure("unavailable", "offline", "") })
	if e == nil {
		t.Fatal("remote discovery failure ignored")
	}
}
