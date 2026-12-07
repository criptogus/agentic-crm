package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestRecordHistoricalIsRecordOnlyAndSkipsDispatchScope(t *testing.T) {
	base := setup(t)
	planner := asAgent(base, map[string]string{
		"opportunities:write": "allow",
		"opportunities:read":  "allow",
		"actions:plan":        "allow",
		"actions:read":        "allow",
	}, nil)

	created := planner.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"Historical send","stage":"proposal","currency":"USD"}}`))
	if !created.OK {
		t.Fatal(created.Error)
	}
	var d crm.Deal
	if e := json.Unmarshal(created.Data.(crm.CommandResult).Value, &d); e != nil {
		t.Fatal(e)
	}

	body := `{"op":"record_historical","key":"h1","historical":{"external_ref":"fixture:historical-1","opportunity_id":"` + d.ID + `","channel":"email","recipient":"prospect@example.test","subject":"Proposal","body":"Already sent.","occurred_at":"2026-12-01T15:00:00Z","outcome":"delivered","receipt_ref":"msg:synthetic-1"}}`
	got := planner.Call("crm_actions", []byte(body))
	if !got.OK {
		t.Fatal(got.Error)
	}
	dump, _ := json.Marshal(got.Data)
	if strings.Contains(string(dump), `"send_authorized":true`) {
		t.Fatal("record_historical must never set send_authorized true")
	}
	if strings.Contains(string(dump), "dispatch_token") {
		t.Fatal("record_historical must not issue a dispatch token")
	}
	var wrap struct {
		Value crm.Action `json:"value"`
	}
	if e := json.Unmarshal(dump, &wrap); e != nil {
		t.Fatal(e, string(dump))
	}
	if wrap.Value.State != "delivered" || wrap.Value.NeedsApproval {
		t.Fatalf("unexpected action: %+v", wrap.Value)
	}

	disp := planner.Call("crm_actions", []byte(`{"op":"dispatch","key":"d1","dispatch":{"action_id":"`+wrap.Value.ID+`","payload_hash":"`+wrap.Value.PayloadHash+`"}}`))
	if disp.OK {
		t.Fatal("planner without actions:dispatch must not dispatch")
	}
	if c := disp.Error.Code; c != "forbidden" && c != "already_dispatched" && c != "invalid_input" {
		// Prefer forbidden (missing dispatch scope) over already_dispatched.
		t.Fatalf("expected forbidden dispatch, got %s %v", c, disp.Error)
	}
	if disp.Error.Code != "forbidden" {
		t.Fatalf("expected scope denial, got %s %v", disp.Error.Code, disp.Error)
	}
}
