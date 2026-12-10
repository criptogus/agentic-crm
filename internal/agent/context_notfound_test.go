package agent

import (
	"strings"
	"testing"
)

func TestGetContextMissingOpportunityIsNotFound(t *testing.T) {
	r := setup(t).Call("crm_get_context", []byte(`{"opportunity_id":"opp-does-not-exist"}`))
	if r.OK || r.Error == nil {
		t.Fatal("missing opportunity returned success", r)
	}
	if r.Error.Code != "not_found" {
		t.Fatalf("code = %q (%s), want not_found", r.Error.Code, r.Error.Message)
	}
	if strings.Contains(r.Error.Message, "sql:") {
		t.Fatal("raw SQL error leaked:", r.Error.Message)
	}
	if !strings.Contains(r.Error.Recovery, "crm_list_opportunities") {
		t.Fatal("recovery should point at crm_list_opportunities:", r.Error.Recovery)
	}
}
