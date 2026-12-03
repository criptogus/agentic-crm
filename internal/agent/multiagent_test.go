package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestMultiAgentRolesOwnershipAndApproval(t *testing.T) {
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

	// Lead generation registers a lead; it becomes the owner automatically.
	created := must(call(as("leadgen"), "crm_execute_command", `{"key":"l1","operation":"save_opportunity","opportunity":{"title":"Acme keynote","stage":"lead","currency":"BRL"}}`))
	var deal crm.Deal
	b, _ := json.Marshal(created["value"])
	json.Unmarshal(b, &deal)
	if deal.Owner != "leadgen" {
		t.Fatal("owner not defaulted", deal)
	}
	if r := call(as("leadgen"), "crm_execute_command", `{"key":"a","operation":"plan_action","action":{"opportunity_id":"`+deal.ID+`","channel":"email","recipient":"x","body":"x"}}`); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("lead_gen planned outbound action", r)
	}
	// SDR cannot take someone else's lead; the manager reassigns.
	deal.Owner = "sdr"
	body, _ := json.Marshal(map[string]any{"key": "steal", "operation": "save_opportunity", "opportunity": deal})
	if r := call(as("sdr"), "crm_execute_command", string(body)); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("sdr took an owned opportunity", r)
	}
	body, _ = json.Marshal(map[string]any{"key": "assign", "operation": "save_opportunity", "opportunity": deal})
	b, _ = json.Marshal(must(call(as("manager"), "crm_execute_command", string(body)))["value"])
	json.Unmarshal(b, &deal)
	// SDR qualifies and hands off to sales.
	deal.Stage, deal.Owner = "qualified", "sales"
	body, _ = json.Marshal(map[string]any{"key": "handoff", "operation": "save_opportunity", "opportunity": deal})
	must(call(as("sdr"), "crm_execute_command", string(body)))
	mine := must(call(as("sales"), "crm_list_opportunities", `{"owner":"me"}`))
	if mine["total"].(float64) != 1 {
		t.Fatal("handoff not visible in sales book", mine)
	}
	// Sales plans; only the approver identity can grant.
	act := must(call(as("sales"), "crm_execute_command", `{"key":"p","operation":"plan_action","action":{"opportunity_id":"`+deal.ID+`","channel":"whatsapp","recipient":"+5531","body":"Proposta enviada"}}`))["value"].(map[string]any)
	grant := `{"key":"g","operation":"grant_approval","grant":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve"}}`
	if r := call(as("sales"), "crm_execute_command", grant); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("planner granted approval", r)
	}
	must(call(as("approver"), "crm_execute_command", grant))
	if r := call(as("approver"), "crm_execute_command", `{"key":"d","operation":"begin_dispatch","dispatch":{"action_id":"`+act["id"].(string)+`","payload_hash":"`+act["payload_hash"].(string)+`"}}`); r.OK {
		t.Fatal("approver could dispatch")
	}
	must(call(as("sales"), "crm_execute_command", `{"key":"d","operation":"begin_dispatch","dispatch":{"action_id":"`+act["id"].(string)+`","payload_hash":"`+act["payload_hash"].(string)+`"}}`))
	who := must(call(as("sdr"), "crm_whoami", `{}`))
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

func TestHandoffReplayAndManagerWorker(t *testing.T) {
	s := setup(t)
	s.Principal = &Principal{ID: "sdr", Role: "sdr"}
	expandRole(s.Principal)
	command := func(s Service, key, op, field string, payload any) Result {
		raw, _ := json.Marshal(map[string]any{"key": key, "operation": op, field: payload})
		return s.Call("crm_execute_command", raw)
	}
	r := command(s, "create", "save_opportunity", "opportunity", crm.Deal{Title: "Replay", Stage: "lead", Currency: "USD"})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var d crm.Deal
	json.Unmarshal(r.Data.(crm.CommandResult).Value, &d)
	d.Owner = "closer"
	r = command(s, "handoff", "save_opportunity", "opportunity", d)
	if !r.OK {
		t.Fatal(r.Error)
	}
	r = command(s, "handoff", "save_opportunity", "opportunity", d)
	if !r.OK || !r.Data.(crm.CommandResult).Replayed {
		t.Fatal("handoff replay denied", r.Error)
	}
	manager := s
	manager.Principal = &Principal{ID: "manager", Role: "crm_manager"}
	expandRole(manager.Principal)
	if denied := manager.authorize("drafts:write"); denied != nil {
		t.Fatal("manager cannot finish its claimed jobs", denied.Error)
	}
}

func TestLegacyCreateReplaySurvivesOwnerDefaulting(t *testing.T) {
	s := setup(t)
	input := crm.Command{Key: "pre-owner-command", Operation: "save_opportunity", Opportunity: &crm.Deal{Title: "Existing", Stage: "lead", Currency: "USD"}}
	original, e := s.Store.Execute("sdr", s.Brain, input)
	if e != nil {
		t.Fatal(e)
	}
	s.Principal = &Principal{ID: "sdr", Role: "sdr"}
	expandRole(s.Principal)
	raw, _ := json.Marshal(input)
	r := s.Call("crm_execute_command", raw)
	if !r.OK || !r.Data.(crm.CommandResult).Replayed || string(r.Data.(crm.CommandResult).Value) != string(original.Value) {
		t.Fatal("migration broke retry", r.Error)
	}
}

func TestWaitEventsWakesOnAnotherAgentsHandoff(t *testing.T) {
	base := setup(t)
	sdr, sales := base, base
	sdr.Principal = &Principal{ID: "sdr", Role: "sdr"}
	sales.Principal = &Principal{ID: "closer", Role: "sales"}
	expandRole(sdr.Principal)
	expandRole(sales.Principal)
	start := time.Now()
	done := make(chan Result, 1)
	go func() {
		done <- sales.Call("crm_wait_events", []byte(`{"timeout_seconds":10,"operations":["save_opportunity"],"skip_self":true}`))
	}()
	time.Sleep(300 * time.Millisecond)
	if r := sdr.Call("crm_execute_command", []byte(`{"key":"h","operation":"save_opportunity","opportunity":{"title":"Handoff","stage":"qualified","currency":"USD","owner":"closer"}}`)); !r.OK {
		t.Fatal(r.Error)
	}
	r := <-done
	if !r.OK || time.Since(start) > 5*time.Second {
		t.Fatal("did not wake promptly", r.Error)
	}
	batch := r.Data.(crm.EventBatch)
	if len(batch.Events) != 1 || batch.Events[0].Actor != "sdr" {
		t.Fatal(batch)
	}
	quiet := sales.Call("crm_wait_events", []byte(`{"after":`+strconv.FormatInt(batch.Cursor, 10)+`,"timeout_seconds":1}`))
	if !quiet.OK || len(quiet.Data.(crm.EventBatch).Events) != 0 {
		t.Fatal("timeout should return an empty batch", quiet)
	}
	if r := sales.Call("crm_schema", []byte(`{}`)); !r.OK {
		t.Fatal(r.Error)
	}
}

func TestTimelineRequiresEveryContributingReadScope(t *testing.T) {
	s := setup(t)
	deal, err := s.Store.Save(crm.Deal{Title: "Timeline fixture", Stage: "lead", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"opportunity_id": deal.ID})
	scopes := []string{"opportunities:read", "sources:read", "commitments:read", "actions:read"}
	for _, missing := range scopes {
		for _, decision := range []string{"deny", "require_approval"} {
			grants := map[string]string{}
			for _, scope := range scopes {
				grants[scope] = "allow"
			}
			grants[missing] = decision
			s.Principal = &Principal{ID: "reader", Scopes: grants}
			r := s.Call("crm_timeline", args)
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
	if r := s.Call("crm_timeline", args); !r.OK {
		t.Fatal(r.Error)
	}
}
