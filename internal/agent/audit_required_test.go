package agent

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
	"time"
)

func TestReadAuditFailurePolicyAndHealth(t *testing.T) {
	s := phase0Fixture(t)
	if _, err := s.Store.DB.Exec(`DROP TABLE read_audit`); err != nil {
		t.Fatal(err)
	}
	before := auditFailures.Load()
	for _, required := range []bool{false, true} {
		s.Brain.Access.ReadAuditRequired = required
		r := s.Call("crm_search", []byte(`{"query":"Ana"}`))
		if required {
			if r.OK || r.Data != nil || r.Error == nil || r.Error.Code != "audit_unavailable" || !r.Error.Retryable || !strings.Contains(r.Error.Recovery, "owner") {
				t.Fatalf("required: %+v", r)
			}
		} else if !r.OK || !strings.Contains(dump(r), "Ana") {
			t.Fatalf("optional: %+v", r)
		}
		status := s.Call("crm_status", []byte(`{"section":"readiness"}`))
		if !status.OK {
			t.Fatal(status)
		}
		health, ok := status.Data.(map[string]any)["read_audit"].(map[string]any)
		if !ok || health["required"] != required || health["failures_since_start"].(int64) <= before {
			t.Fatalf("health: %+v", status.Data)
		}
	}
	reader := asAgent(s, map[string]string{}, nil)
	r := reader.Call("crm_search", []byte(`{}`))
	if r.OK || r.Error == nil || r.Error.Code != "forbidden" {
		t.Fatalf("refusal changed: %+v", r)
	}
}

func TestPlaybooksRequireAuditStore(t *testing.T) {
	s := phase0Fixture(t)
	writeNote(t, s.Brain.Root, "playbooks/private.md", "id: private-playbook\ntype: playbook\ntitle: Private Playbook")
	s.Store = nil
	s.Brain.Access.ReadAuditRequired = true
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	ss, err := NewMCP(s).Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "audit-test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	result, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "crm://playbooks"})
	if err == nil || !strings.Contains(err.Error(), "Read audit is unavailable") {
		t.Fatalf("read without audit store: %+v %v", result, err)
	}
}
