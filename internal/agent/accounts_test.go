package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDuplicatesMergeAndAccountHierarchy(t *testing.T) {
	must := func(r Result) map[string]any { return mustOK(t, r) }
	base := setup(t)
	call := func(s Service, name string, body any) Result {
		b, _ := json.Marshal(body)
		return s.Call(name, b)
	}
	entity := func(key, kind, name string, meta map[string]string) string {
		r := must(call(base, "crm_save_entity", map[string]any{"key": key, "entity": map[string]any{"kind": kind, "name": name, "metadata": meta}}))
		return r["value"].(map[string]any)["id"].(string)
	}
	// Two records for the same person (same email, accents and case differ) and one namesake elsewhere.
	ana1 := entity("p1", "person", "Ana Souza", map[string]string{"email": "Ana@Acme.test", "company": "Acme"})
	ana2 := entity("p2", "person", "Ána  Souza", map[string]string{"email": "ana@acme.test"})
	other := entity("p3", "person", "Bruno Lima", map[string]string{"email": "bruno@other.test"})

	dup := must(call(base, "crm_contacts", map[string]any{"op": "duplicates"}))
	groups := dup["groups"].([]any)
	if len(groups) != 1 {
		t.Fatal("expected one duplicate group", dup)
	}
	g := groups[0].(map[string]any)
	if g["confidence"] != "likely" || len(g["members"].([]any)) != 2 {
		t.Fatal(g)
	}

	// Organizations: headquarters with a branch, and a branch of the branch.
	hq := entity("o1", "organization", "Acme Ltda", map[string]string{"website": "https://www.acme.test"})
	sp := entity("o2", "organization", "Acme São Paulo", map[string]string{"parent_id": hq})
	campinas := entity("o3", "organization", "Acme Campinas", map[string]string{"parent_id": sp})
	if r := call(base, "crm_save_entity", map[string]any{"key": "bad-parent", "entity": map[string]any{"kind": "organization", "name": "X", "metadata": map[string]string{"parent_id": ana1}}}); r.OK {
		t.Fatal("a person was accepted as parent organization")
	}
	if r := call(base, "crm_save_entity", map[string]any{"key": "person-parent", "entity": map[string]any{"kind": "person", "name": "Y", "metadata": map[string]string{"parent_id": hq}}}); r.OK {
		t.Fatal("a person accepted parent_id")
	}

	deal := func(key, entityID string, contacts []string, amount int) string {
		r := must(call(base, "crm_save_opportunity", map[string]any{"key": key, "opportunity": map[string]any{"title": key, "stage": "lead", "currency": "BRL", "amount_minor": amount, "entity_id": entityID, "contact_ids": contacts}}))
		return r["value"].(map[string]any)["id"].(string)
	}
	deal("hq-deal", hq, []string{ana2, ana1}, 1000)
	deal("branch-deal", campinas, []string{ana2}, 500)
	deal("other-deal", other, nil, 9999)

	ctx := must(call(base, "crm_get_context", map[string]any{"entity_id": hq}))
	acct := ctx["account"].(map[string]any)
	if len(acct["subsidiaries"].([]any)) != 2 {
		t.Fatal("expected both branches", acct)
	}
	total := acct["family_open_total"].([]any)[0].(map[string]any)
	if total["open_opportunities"].(float64) != 2 || total["open_amount_minor"].(float64) != 1500 {
		t.Fatal("family rollup", total)
	}
	branch := must(call(base, "crm_get_context", map[string]any{"entity_id": campinas}))["account"].(map[string]any)
	if branch["parent"].(map[string]any)["id"] != sp || len(branch["ancestors"].([]any)) != 2 {
		t.Fatal("branch ancestry", branch)
	}

	// Merging needs opportunities:manage: an SDR cannot, the manager can.
	p := Policy{}
	for i, id := range []string{"sdr", "manager"} {
		h := sha256.Sum256([]byte("token-" + id))
		p.Principals = append(p.Principals, Principal{ID: id, Role: []string{"sdr", "crm_manager"}[i], TokenSHA256: hex.EncodeToString(h[:])})
	}
	raw, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(path, raw, 0600)
	policy, e := LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	as := func(id string) Service {
		s := base
		s.Principal, _ = policy.Authenticate("token-" + id)
		return s
	}
	merge := map[string]any{"op": "merge", "key": "m1", "merge": map[string]any{"survivor_id": ana1, "duplicate_id": ana2, "reason": "same_email"}}
	if r := call(as("sdr"), "crm_contacts", merge); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("sdr merged entities", r)
	}
	if r := call(as("manager"), "crm_contacts", map[string]any{"op": "merge", "key": "m-kind", "merge": map[string]any{"survivor_id": hq, "duplicate_id": ana2, "reason": "x"}}); r.OK {
		t.Fatal("merged a person into an organization")
	}
	res := must(call(as("manager"), "crm_contacts", merge))["value"].(map[string]any)
	if res["opportunities_repointed"].(float64) != 2 {
		t.Fatal("merge did not repoint both opportunities", res)
	}
	// Replay with the same key returns the same result; a second merge of the duplicate fails.
	if r := call(as("manager"), "crm_contacts", merge); !r.OK {
		t.Fatal("replay failed", r)
	}
	if r := call(as("manager"), "crm_contacts", map[string]any{"op": "merge", "key": "m2", "merge": map[string]any{"survivor_id": other, "duplicate_id": ana2, "reason": "again"}}); r.OK {
		t.Fatal("a merged entity was merged again")
	}

	opps := must(call(base, "crm_list_opportunities", map[string]any{}))["items"].([]any)
	for _, o := range opps {
		contacts, _ := o.(map[string]any)["contact_ids"].([]any)
		for _, c := range contacts {
			if c == ana2 {
				t.Fatal("duplicate still referenced", o)
			}
		}
	}
	resolved := must(call(base, "crm_get_context", map[string]any{"entity_id": ana2}))
	if resolved["entity_id"] != ana1 || resolved["merged_from"] != ana2 {
		t.Fatal("merged entity did not resolve to the survivor", resolved)
	}
	search := must(call(base, "crm_search", map[string]any{"query": "souza"}))
	if search["total"].(float64) != 1 {
		t.Fatal("search still lists the merged duplicate", search)
	}
	if left := must(call(base, "crm_contacts", map[string]any{"op": "duplicates"}))["groups"].([]any); len(left) != 0 {
		t.Fatal("merged group still reported", left)
	}
	if log := must(call(base, "crm_contacts", map[string]any{"op": "merges"}))["merges"].([]any); len(log) != 1 || log[0].(map[string]any)["actor"] != "manager" {
		t.Fatal(log)
	}
}

func TestMergedEntityReadsRespectProjection(t *testing.T) {
	base := phase0Fixture(t)
	r := base.Call("crm_contacts", []byte(`{"op":"merge","key":"merge-visible","merge":{"survivor_id":"native:ana","duplicate_id":"native:board","reason":"synthetic duplicate"}}`))
	if !r.OK {
		t.Fatal(dump(r))
	}
	scopes := allRead()
	scopes["contacts:read"] = "allow"
	for _, hidden := range []string{"native:board", "native:ana"} {
		reader := asAgent(base, scopes, &BrainProjection{DenyIDs: []string{hidden}})
		for _, tool := range []string{"crm_get_entity", "crm_get_context"} {
			args := `{"id":"native:board"}`
			if tool == "crm_get_context" {
				args = `{"entity_id":"native:board"}`
			}
			r := reader.Call(tool, []byte(args))
			if r.OK || r.Error == nil || r.Error.Code != "not_found" {
				t.Fatalf("%s hidden=%s: %s", tool, hidden, dump(r))
			}
		}
		log := mustOK(t, reader.Call("crm_contacts", []byte(`{"op":"merges"}`)))
		if len(log["merges"].([]any)) != 0 {
			t.Fatalf("hidden merge leaked: %+v", log)
		}
	}
}
