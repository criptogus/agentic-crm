package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUsageRecordingFailureDoesNotMaskResult(t *testing.T) {
	s := setup(t)
	before := usageFailures.Load()
	if _, err := s.Store.DB.Exec("DROP TABLE tool_usage"); err != nil {
		t.Fatal(err)
	}
	if r := s.Call("crm_search", []byte(`{}`)); !r.OK {
		t.Fatal(r)
	}
	if usageFailures.Load() <= before {
		t.Fatal("missing recording failure")
	}
	r := s.Call("crm_status", []byte(`{"section":"usage"}`))
	if r.OK || r.Error.Code != "usage_unavailable" {
		t.Fatal(r)
	}
}

func TestUsageCountsDeliveredErrorAndKeepsSecretsOut(t *testing.T) {
	s := setup(t)
	r := s.Call("crm_status", []byte(`{"section":"all","output":{"max_bytes":512}}`))
	if r.OK || r.Error.Code != "response_too_large" {
		t.Fatal(r)
	}
	s.Call("SECRET_TOOL", []byte(`{"op":"SECRET_OPERATION"}`))
	r = s.Call("crm_status", []byte(`{"section":"usage"}`))
	if !r.OK {
		t.Fatal(r)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), "response_too_large") || strings.Contains(string(b), "SECRET") {
		t.Fatal(string(b))
	}
	for _, hours := range []string{"-1", "721"} {
		r = s.Call("crm_status", []byte(`{"section":"usage","usage_hours":`+hours+`}`))
		if r.OK || r.Error.Code != "invalid_input" {
			t.Fatal(r)
		}
	}
}

func TestUnknownToolCannotImpersonateWorkerMetric(t *testing.T) {
	s := setup(t)
	s.Call("worker_cycle", []byte(`{}`))
	var n int
	if err := s.Store.DB.QueryRow("SELECT COUNT(*) FROM tool_usage WHERE tool='worker_cycle'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("untrusted tool name masqueraded as worker")
	}
}

func TestUsageReportHonorsRequiredReadAudit(t *testing.T) {
	s := setup(t)
	s.Brain.Access.ReadAuditRequired = true
	if _, err := s.Store.DB.Exec("DROP TABLE read_audit"); err != nil {
		t.Fatal(err)
	}
	r := s.Call("crm_status", []byte(`{"section":"usage"}`))
	if r.OK || r.Error.Code != "audit_unavailable" {
		t.Fatal(r)
	}
}
