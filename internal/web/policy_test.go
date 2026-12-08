package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPolicyHTTPNoLegacyBypass(t *testing.T) {
	s, e := crm.Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	h := sha256.Sum256([]byte("synthetic"))
	policy := &agent.Policy{Principals: []agent.Principal{{ID: "reader", TokenSHA256: hex.EncodeToString(h[:]), Scopes: map[string]string{"opportunities:read": "allow"}}}}
	handler := HandlerWithPolicy(s, crm.Config{Root: t.TempDir()}, policy)
	for _, tc := range []struct {
		path, token, body string
		status            int
	}{
		{"/api/tools/crm_status", "", `{}`, 401},
		{"/api/tools/crm_status", "bad", `{}`, 401},
		{"/api/tools/crm_list_opportunities", "synthetic", `{}`, 200},
		{"/api/tools/crm_save_opportunity", "synthetic", `{"key":"x","opportunity":{"title":"x","stage":"lead","currency":"USD"}}`, 403},
		{"/api/deals", "synthetic", `{}`, 403},
		{"/api/entities", "synthetic", `{}`, 403},
		{"/api/actions", "synthetic", `{}`, 403},
		{"/api/export", "synthetic", `{}`, 403},
		{"/api/brain", "synthetic", `{}`, 403},
		{"/", "synthetic", `{}`, 403},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:7331"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	for _, path := range []string{"/", "/app.js", "/style.css"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:7331"+path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("owner console asset %s: %d", path, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:7331/api/deals", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("GET data route bypassed policy", w.Code)
	}
	ds, _ := s.Deals()
	if len(ds) != 0 {
		t.Fatal("denied request mutated state")
	}
}

func TestOwnerConsoleApprovesWithOwnerKeyOnly(t *testing.T) {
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
	defer s.DB.Close()
	hash := func(v string) string { h := sha256.Sum256([]byte(v)); return hex.EncodeToString(h[:]) }
	path := filepath.Join(dir, "policy.json")
	raw, _ := json.Marshal(agent.Policy{Principals: []agent.Principal{{ID: "sales", Role: "sales", TokenSHA256: hash("sales-key")}, {ID: "owner", Role: "approver", TokenSHA256: hash("owner-key")}}})
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	policy, e := agent.LoadPolicy(path)
	if e != nil {
		t.Fatal(e)
	}
	h := HandlerWithPolicy(s, c, policy)
	post := func(tokenValue, tool, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "http://127.0.0.1:7331/api/tools/"+tool, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+tokenValue)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, out := post("sales-key", "crm_save_opportunity", `{"key":"o","opportunity":{"title":"Pilot","stage":"lead","currency":"BRL"}}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	deal := out["data"].(map[string]any)["value"].(map[string]any)
	code, out = post("sales-key", "crm_actions", `{"op":"plan","key":"p","plan":{"opportunity_id":"`+deal["id"].(string)+`","channel":"email","recipient":"ana@example.test","body":"Hello"}}`)
	if code != 200 {
		t.Fatal(code, out)
	}
	act := out["data"].(map[string]any)["value"].(map[string]any)
	approve := `{"op":"approve","key":"%s","approve":{"action_id":"` + act["id"].(string) + `","payload_hash":"` + act["payload_hash"].(string) + `","decision":"approve","note":"yes"}}`
	if code, out = post("sales-key", "crm_actions", fmt.Sprintf(approve, "agent")); code != 403 {
		t.Fatal("agent approved through the console API", code, out)
	}
	if code, out = post("owner-key", "crm_actions", `{"op":"list","state":"awaiting_approval"}`); code != 200 || out["data"].(map[string]any)["total"].(float64) != 1 {
		t.Fatal("owner cannot see pending approvals", code, out)
	}
	if code, out = post("owner-key", "crm_actions", fmt.Sprintf(approve, "owner")); code != 200 {
		t.Fatal("owner approval failed", code, out)
	}
	if code, out = post("owner-key", "crm_status", `{"section":"capabilities"}`); code != 200 || out["data"].(map[string]any)["owner_language"] != "en" {
		t.Fatal(code, out)
	}
	if code, out = post("owner-key", "crm_reports", `{"kind":"owner"}`); code != 200 || out["data"].(map[string]any)["text"] == "" {
		t.Fatal("owner key cannot read the owner report", code, out)
	}
}
