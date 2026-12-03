package agent

import (
	"context"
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

	// Sales plans; inside GrokBot, approval requires asking the human and recording a non-empty note.
	act := must(call(as("sales"), "crm_actions", `{"op":"plan","key":"p","plan":{"opportunity_id":"`+deal.ID+`","channel":"whatsapp","recipient":"+5531","body":"Proposta enviada"}}`))["value"].(map[string]any)
	noNote := `{"op":"approve","key":"g-bad","approve":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve"}}`
	if r := call(as("sales"), "crm_actions", noNote); r.OK || r.Error.Code != "approval_required" {
		t.Fatal("planner approved without recording human confirmation note", r)
	}
	withNote := `{"op":"approve","key":"g-ok","approve":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve","note":"Human replied sim in GrokBot"}}`
	must(call(as("sales"), "crm_actions", withNote))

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
