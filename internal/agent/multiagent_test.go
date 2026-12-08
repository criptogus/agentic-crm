package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestMultiAgentRolesOwnershipAndGrokBotApproval(t *testing.T) {
	ids := []string{"leadgen", "sdr", "sales", "manager", "approver"}
	roles := []string{"lead_gen", "sdr", "sales", "crm_manager", "approver"}
	p := Policy{}
	for i, id := range ids {
		h := sha256.Sum256([]byte("token-" + id))
		p.Principals = append(p.Principals, Principal{ID: id, Role: roles[i], TokenSHA256: hex.EncodeToString(h[:])})
	}
	raw, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(path, raw, 0600)
	policy, e := LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	base := setup(t)
	as := func(id string) Service {
		who, e := policy.Authenticate("token-" + id)
		if e != nil {
			t.Fatal(e)
		}
		s := base
		s.Principal = who
		return s
	}
	call := func(s Service, name, body string) Result { return s.Call(name, []byte(body)) }
	must := func(r Result) map[string]any {
		if !r.OK {
			t.Fatalf("%+v", r.Error)
		}
		b, _ := json.Marshal(r.Data)
		var m map[string]any
		json.Unmarshal(b, &m)
		return m
	}

	created := must(call(as("leadgen"), "crm_save_opportunity", `{"key":"l1","opportunity":{"title":"Acme keynote","stage":"lead","currency":"BRL"}}`))
	var deal crm.Deal
	b, _ := json.Marshal(created["value"])
	json.Unmarshal(b, &deal)
	if deal.Owner != "leadgen" {
		t.Fatal("owner not defaulted", deal)
	}
	if r := call(as("leadgen"), "crm_actions", `{"op":"plan","key":"a","plan":{"opportunity_id":"`+deal.ID+`","channel":"email","recipient":"x","body":"x"}}`); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("lead_gen planned outbound action", r)
	}
	// SDR cannot steal someone else's lead; manager reassigns.
	deal.Owner = "sdr"
	body, _ := json.Marshal(map[string]any{"key": "steal", "opportunity": deal})
	if r := call(as("sdr"), "crm_save_opportunity", string(body)); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("sdr took an owned opportunity", r)
	}
	body, _ = json.Marshal(map[string]any{"key": "assign", "opportunity": deal})
	b, _ = json.Marshal(must(call(as("manager"), "crm_save_opportunity", string(body)))["value"])
	json.Unmarshal(b, &deal)

	deal.Stage, deal.Owner = "qualified", "sales"
	body, _ = json.Marshal(map[string]any{"key": "handoff", "opportunity": deal})
	must(call(as("sdr"), "crm_save_opportunity", string(body)))
	mine := must(call(as("sales"), "crm_list_opportunities", `{"owner":"me"}`))
	if mine["total"].(float64) != 1 {
		t.Fatal("handoff not visible in sales book", mine)
	}

	// Approval mode (default): the planning agent and other agents cannot record a
	// human's yes; only the owner's approver credential can approve.
	act := must(call(as("sales"), "crm_actions", `{"op":"plan","key":"p","plan":{"opportunity_id":"`+deal.ID+`","channel":"whatsapp","recipient":"+5531","body":"Proposta enviada"}}`))["value"].(map[string]any)
	if act["needs_approval"] != true {
		t.Fatal("approval mode did not require approval", act)
	}
	withNote := `{"op":"approve","key":"g-ok","approve":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve","note":"Human replied sim in GrokBot"}}`
	for _, agent := range []string{"sales", "manager"} {
		if r := call(as(agent), "crm_actions", withNote); r.OK || r.Error.Code != "forbidden" {
			t.Fatal(agent+" recorded a human approval in approval mode", r)
		}
	}
	if r := call(as("sales"), "crm_actions", `{"op":"dispatch","key":"early","dispatch":{"action_id":"`+act["id"].(string)+`","payload_hash":"`+act["payload_hash"].(string)+`"}}`); r.OK {
		t.Fatal("dispatched before the owner approved")
	}
	must(call(as("approver"), "crm_actions", withNote))

	if r := call(as("approver"), "crm_actions", `{"op":"dispatch","key":"d","dispatch":{"action_id":"`+act["id"].(string)+`","payload_hash":"`+act["payload_hash"].(string)+`"}}`); r.OK {
		t.Fatal("approver could dispatch")
	}
	must(call(as("sales"), "crm_actions", `{"op":"dispatch","key":"d","dispatch":{"action_id":"`+act["id"].(string)+`","payload_hash":"`+act["payload_hash"].(string)+`"}}`))
	who := must(call(as("sdr"), "crm_status", `{"section":"whoami"}`))
	if who["role"] != "sdr" {
		t.Fatal(who)
	}
}

func TestUnknownRoleRejected(t *testing.T) {
	h := sha256.Sum256([]byte("t"))
	raw, _ := json.Marshal(Policy{Principals: []Principal{{ID: "x", Role: "god", TokenSHA256: hex.EncodeToString(h[:])}}})
	path := filepath.Join(t.TempDir(), "p.json")
	os.WriteFile(path, raw, 0600)
	if _, e := LoadPolicy(path); e == nil {
		t.Fatal("unknown role accepted")
	}
}

func TestEventsWakeInstantlyAndRespectContextCancellation(t *testing.T) {
	base := setup(t)
	sdr, sales := base, base
	sdr.Principal = &Principal{ID: "sdr", Role: "sdr"}
	sales.Principal = &Principal{ID: "closer", Role: "sales"}
	expandRole(sdr.Principal)
	expandRole(sales.Principal)

	start := time.Now()
	done := make(chan Result, 1)
	go func() {
		done <- sales.Call("crm_events", []byte(`{"timeout_seconds":10,"operations":["save_opportunity"],"skip_self":true}`))
	}()
	time.Sleep(50 * time.Millisecond)
	if r := sdr.Call("crm_save_opportunity", []byte(`{"key":"h","opportunity":{"title":"Handoff","stage":"qualified","currency":"USD","owner":"closer"}}`)); !r.OK {
		t.Fatal(r.Error)
	}
	r := <-done
	if !r.OK || time.Since(start) > time.Second {
		t.Fatal("did not wake promptly via pub/sub", r.Error, time.Since(start))
	}
	batch := r.Data.(crm.EventBatch)
	if len(batch.Events) != 1 || batch.Events[0].Actor != "sdr" {
		t.Fatal(batch)
	}

	// Context cancellation returns immediately without waiting full timeout_seconds.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	cancelStart := time.Now()
	quiet := sales.CallContext(ctx, "crm_events", []byte(`{"after":`+strconv.FormatInt(batch.Cursor, 10)+`,"timeout_seconds":20}`))
	if !quiet.OK || len(quiet.Data.(crm.EventBatch).Events) != 0 || time.Since(cancelStart) > time.Second {
		t.Fatal("context cancellation ignored", quiet, time.Since(cancelStart))
	}
}

func TestContextRequiresEveryContributingReadScope(t *testing.T) {
	s := setup(t)
	deal, err := s.Store.Save(crm.Deal{Title: "Context fixture", Stage: "lead", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"opportunity_id": deal.ID})
	scopes := []string{"opportunities:read", "sources:read", "commitments:read", "actions:read", "brain:read", "intelligence:read"}
	for _, missing := range scopes {
		for _, decision := range []string{"deny", "require_approval"} {
			grants := map[string]string{}
			for _, scope := range scopes {
				grants[scope] = "allow"
			}
			grants[missing] = decision
			s.Principal = &Principal{ID: "reader", Scopes: grants}
			r := s.Call("crm_get_context", args)
			expected := "forbidden"
			if decision == "require_approval" {
				expected = "approval_required"
			}
			if r.OK || r.Error == nil || r.Error.Code != expected {
				t.Fatalf("%s=%s: %+v", missing, decision, r)
			}
		}
	}
	for _, scope := range scopes {
		s.Principal.Scopes[scope] = "allow"
	}
	if r := s.Call("crm_get_context", args); !r.OK {
		t.Fatal(r.Error)
	}
}

func mustOK(t *testing.T, r Result) map[string]any {
	t.Helper()
	if !r.OK {
		t.Fatalf("%+v", r.Error)
	}
	b, _ := json.Marshal(r.Data)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

func TestLegacyChatApprovalRequiresNote(t *testing.T) {
	must := func(r Result) map[string]any { return mustOK(t, r) }
	p := Policy{}
	for i, id := range []string{"sales", "approver"} {
		h := sha256.Sum256([]byte("token-" + id))
		p.Principals = append(p.Principals, Principal{ID: id, Role: []string{"sales", "approver"}[i], TokenSHA256: hex.EncodeToString(h[:])})
	}
	raw, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(path, raw, 0600)
	policy, e := LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	s := setup(t)
	s.Brain.Execution.AllowChatApproval = true
	s.Principal, _ = policy.Authenticate("token-sales")
	deal := must(s.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"Pilot","stage":"lead","currency":"BRL"}}`)))["value"].(map[string]any)
	act := must(s.Call("crm_actions", []byte(`{"op":"plan","key":"p","plan":{"opportunity_id":"`+deal["id"].(string)+`","channel":"email","recipient":"x@example.test","body":"Hello"}}`)))["value"].(map[string]any)
	base := `{"op":"approve","key":"%s","approve":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve"%s}}`
	if r := s.Call("crm_actions", []byte(fmt.Sprintf(base, "no-note", ""))); r.OK || r.Error.Code != "approval_required" {
		t.Fatal("legacy chat approval accepted without a note", r)
	}
	must(s.Call("crm_actions", []byte(fmt.Sprintf(base, "note", `,"note":"Human said yes in chat"`))))
	st := must(s.Call("crm_status", []byte(`{"section":"capabilities"}`)))
	if st["approval_policy"].(map[string]any)["approved_by"] != "agent_relays_human_yes_from_chat" {
		t.Fatal(st["approval_policy"])
	}
}

func TestAutonomousModeAndDefaultOffModules(t *testing.T) {
	must := func(r Result) map[string]any { return mustOK(t, r) }
	s := setup(t)
	s.Brain.Execution.Mode = "autonomous"
	s.Brain.Execution.AlwaysAsk = []string{"linkedin"}
	deal := must(s.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"Pilot","stage":"lead","currency":"BRL"}}`)))["value"].(map[string]any)
	plan := func(key, channel string) map[string]any {
		return must(s.Call("crm_actions", []byte(`{"op":"plan","key":"`+key+`","plan":{"opportunity_id":"`+deal["id"].(string)+`","channel":"`+channel+`","recipient":"x","body":"Hello"}}`)))["value"].(map[string]any)
	}
	if a := plan("e", "email"); a["needs_approval"] != false || a["state"] != "ready" {
		t.Fatal("autonomous email should not wait", a)
	}
	if a := plan("l", "linkedin"); a["needs_approval"] != true {
		t.Fatal("always_ask channel should wait for the owner", a)
	}
	fresh := crm.Config{}
	for _, m := range crm.DefaultOffModules {
		if fresh.ModuleOn(m) {
			t.Fatal(m + " should be off by default")
		}
	}
	for _, m := range []string{"intelligence", "outbound", "tasks", "backups", "reports"} {
		if !fresh.ModuleOn(m) {
			t.Fatal(m + " should be on by default")
		}
	}
}
