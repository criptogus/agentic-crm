package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicyAuthenticationAndFailClosed(t *testing.T) {
	h := sha256.Sum256([]byte("synthetic-test-token"))
	p := Policy{Principals: []Principal{{ID: "reader", TokenSHA256: hex.EncodeToString(h[:]), Scopes: map[string]string{"brain:read": "allow", "health:read": "allow", "actions:plan": "require_approval", "opportunities:read": "allow"}}}}
	raw, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "policy.json")
	os.WriteFile(path, raw, 0600)
	policy, e := LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, token := range []string{"", "invalid"} {
		if _, e = policy.Authenticate(token); e == nil {
			t.Fatal("invalid token accepted")
		}
	}
	who, e := policy.Authenticate("synthetic-test-token")
	if e != nil {
		t.Fatal(e)
	}
	s := setup(t)
	s.Principal = who
	for _, tc := range []struct{ name, raw, code string }{
		{"crm_save_entity", `{"key":"x","entity":{"kind":"person","name":"Denied"}}`, "forbidden"},
		{"crm_actions", `{"op":"plan","key":"x","plan":{"opportunity_id":"missing","channel":"email","recipient":"x","body":"x"}}`, "approval_required"},
		{"crm_save_opportunity", `{"key":"x","opportunity":{"title":"x","stage":"lead","currency":"USD"}}`, "forbidden"},
		{"crm_events", `{"audit_all":true}`, "forbidden"},
	} {
		r := s.Call(tc.name, []byte(tc.raw))
		if r.OK || r.Error.Code != tc.code {
			t.Fatalf("%s: %+v", tc.name, r)
		}
	}
	r := s.Call("crm_status", []byte(`{}`))
	b, _ := json.Marshal(r)
	if !r.OK || strings.Contains(string(b), p.Principals[0].TokenSHA256) {
		t.Fatal("status leaked digest", r)
	}
	who.Scopes["opportunities:write"] = "allow"
	r = s.Call("crm_save_opportunity", []byte(`{"opportunity":{"title":"Missing key","stage":"lead","currency":"USD"}}`))
	if r.OK || r.Error.Code != "command_required" {
		t.Fatal("expected command_required when key omitted", r)
	}
	r = s.Call("crm_save_opportunity", []byte(`{"key":"intent","opportunity":{"title":"Allowed","stage":"lead","currency":"USD"}}`))
	if !r.OK {
		t.Fatal(r)
	}
	who.Scopes["opportunities:write"] = "deny"
	r = s.Call("crm_save_opportunity", []byte(`{"key":"intent","opportunity":{"title":"Allowed","stage":"lead","currency":"USD"}}`))
	if r.OK || r.Error.Code != "forbidden" {
		t.Fatal("revoked scope replayed", r)
	}
	events, _ := s.Store.Events(0, 100)
	if len(events) != 1 || events[0].Actor != "reader" {
		t.Fatal(events)
	}
	for _, bad := range []string{`{}`, `{"principals":[]}`, `{"principals":[{"id":"bad","token_sha256":"x"}]}`, `{"unknown":true}`} {
		os.WriteFile(path, []byte(bad), 0600)
		if _, e = LoadPolicy(path); e == nil {
			t.Fatal("invalid policy accepted", bad)
		}
	}
}
