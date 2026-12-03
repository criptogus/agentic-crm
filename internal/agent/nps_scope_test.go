package agent

import (
	"strings"
	"testing"
)

func TestNPSRequiresEvidenceAndTakeoverScopes(t *testing.T) {
	s := setup(t)
	s.Principal = &Principal{ID: "synthetic", Visibility: "all", Scopes: map[string]string{"learning:write": "allow"}}
	for _, raw := range []string{
		`{"op":"record_nps","key":"evidence","nps":{"recipient":"synthetic@example.test","score":10,"entity_id":"native:customer","source_id":"source"}}`,
		`{"op":"record_nps","key":"takeover","nps":{"recipient":"synthetic@example.test","score":4,"entity_id":"native:customer"}}`,
	} {
		r := s.Call("crm_learning", []byte(raw))
		if r.OK || r.Error.Code != "forbidden" {
			t.Fatal(r)
		}
		if !strings.Contains(r.Error.Message, "sources:read") && !strings.Contains(r.Error.Message, "contacts:write") {
			t.Fatal(r.Error)
		}
	}
}
