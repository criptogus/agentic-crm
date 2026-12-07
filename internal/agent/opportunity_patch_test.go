package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/criptogus/agentic-crm/internal/crm"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"testing"
	"time"
)

func TestPatchScopedReferencesAndHandoff(t *testing.T) {
	base := phase0Fixture(t)
	s := asAgent(base, map[string]string{"opportunities:write": "allow", "opportunities:read": "allow", "brain:read": "allow"}, nil)
	s.Principal.Visibility = "own"
	call := func(args any) Result { b, _ := json.Marshal(args); return s.Call("crm_save_opportunity", b) }
	r := call(map[string]any{"key": "create", "opportunity": crm.Deal{Title: "Fixture", Stage: "lead", Currency: "USD", ContactIDs: []string{"native:ana"}}})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var d crm.Deal
	json.Unmarshal(r.Data.(crm.CommandResult).Value, &d)
	patch := func(key string, changes map[string]any) map[string]any {
		return map[string]any{"op": "patch", "key": key, "target": map[string]any{"id": d.ID, "version": d.Version}, "changes": changes}
	}
	for _, changes := range []map[string]any{{"entity_id": "native:secret"}, {"contact_ids": []string{"native:secret"}}} {
		if r := call(patch("hidden", changes)); r.OK {
			t.Fatal("hidden reference accepted")
		}
	}
	r = call(patch("large", map[string]any{"amount_minor": int64(9007199254740993)}))
	if !r.OK {
		t.Fatal(r.Error)
	}
	json.Unmarshal(r.Data.(crm.CommandResult).Value, &d)
	if d.Amount != 9007199254740993 || len(d.ContactIDs) != 1 || d.ContactIDs[0] != "native:ana" {
		t.Fatal(d.Amount)
	}
	handoff := patch("handoff", map[string]any{"owner": "different-agent"})
	r = call(handoff)
	if !r.OK {
		t.Fatal(r.Error)
	}
	if r = call(handoff); r.OK || r.Error.Code != "not_found" {
		t.Fatal("hidden patch replay", r.Error)
	}
}

func TestDiscoveryCustomScopes(t *testing.T) {
	base := setup(t)
	for _, tc := range []struct {
		tool   string
		scopes map[string]string
		want   bool
	}{
		{"crm_contacts", map[string]string{"opportunities:manage": "allow", "brain:read": "allow"}, true},
		{"crm_contacts", map[string]string{"opportunities:manage": "allow"}, false},
		{"crm_events", map[string]string{"audit:read": "allow"}, true},
		{"crm_backups", map[string]string{}, false},
		{"crm_status", map[string]string{}, true},
	} {
		s := asAgent(base, tc.scopes, nil)
		if got := s.toolDiscoverable(tc.tool); got != tc.want {
			t.Fatal(tc.tool, got)
		}
	}
}

func TestMergeOnlyPrincipalLocalAndRemoteMCP(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprint(remote), func(t *testing.T) {
			s := asAgent(phase0Fixture(t), map[string]string{"brain:read": "allow", "opportunities:manage": "allow"}, nil)
			server := NewMCP(s)
			if remote {
				var err error
				server, err = NewRemoteMCP(Caller(s.CallContext))
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ct, st := mcp.NewInMemoryTransports()
			ss, err := server.Connect(ctx, st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			client := mcp.NewClient(&mcp.Implementation{Name: "merge-scope-fixture", Version: "1"}, nil)
			cs, err := client.Connect(ctx, ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			list, err := cs.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, tool := range list.Tools {
				if tool.Name == "crm_contacts" {
					found = true
				}
			}
			if !found {
				t.Fatal("merge-only tool hidden")
			}
			r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "crm_contacts", Arguments: map[string]any{"op": "merge", "key": "merge", "merge": map[string]any{"survivor_id": "native:ana", "duplicate_id": "native:board", "reason": "Synthetic explicitly verified identity"}}})
			if err != nil || r.IsError {
				t.Fatal(r, err)
			}
		})
	}
}
