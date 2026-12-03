package web

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/criptogus/agentic-crm/internal/agent"
	"github.com/criptogus/agentic-crm/internal/crm"
	"net/http/httptest"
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
	handler := HandlerWithPolicy(s, crm.Config{}, policy)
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
	ds, _ := s.Deals()
	if len(ds) != 0 {
		t.Fatal("denied request mutated state")
	}
}
