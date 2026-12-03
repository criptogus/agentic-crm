package agent

import (
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestVisibilityPermissionRegressions(t *testing.T) {
	base := setup(t)
	_, e := base.Store.Execute("north", base.Brain, crm.Command{Key: "north-create", Operation: "save_opportunity", Opportunity: &crm.Deal{Title: "Hidden north opportunity", Owner: "north", Stage: "lead", Currency: "USD", Amount: 9900}})
	if e != nil {
		t.Fatal(e)
	}
	p := &Principal{ID: "south", Person: "South", Team: "south", Visibility: "team", Scopes: map[string]string{"analytics:read": "allow", "commitments:read": "allow", "signals:read": "allow", "automation:write": "allow"}, directory: map[string]Member{"north": {Agent: "north", Person: "North", Team: "north"}}}
	restricted := base
	restricted.Principal = p
	t.Run("history excludes hidden stages", func(t *testing.T) {
		result := restricted.Call("crm_reports", []byte(`{"kind":"pipeline_history"}`))
		if !result.OK {
			t.Fatal(result.Error)
		}
		stages := result.Data.(map[string]any)["stages"].([]crm.StageStats)
		if len(stages) != 0 {
			t.Fatal("hidden history exposed", stages)
		}
	})
	t.Run("scoreboard respects denied financial scopes", func(t *testing.T) {
		copy := *p
		copy.Visibility = "all"
		copy.Scopes = map[string]string{"commitments:read": "allow", "opportunities:read": "deny", "analytics:read": "deny"}
		s := base
		s.Principal = &copy
		result := s.Call("crm_reports", []byte(`{"kind":"scoreboard"}`))
		if result.OK || result.Error.Code != "forbidden" {
			t.Fatal("financial scope bypass", result)
		}
	})
	_, e = base.Store.Execute("north", base.Brain, crm.Command{Key: "monitor", Operation: "monitor", Monitor: &crm.MonitorInput{MaxSignals: 10}})
	if e != nil {
		t.Fatal(e)
	}
	signals, e := base.Store.Signals()
	if e != nil || len(signals) == 0 {
		t.Fatal("fixture signals", signals, e)
	}
	t.Run("ack denies hidden signal", func(t *testing.T) {
		result := restricted.Call("crm_signals", []byte(`{"op":"ack","key":"south-ack","ack":{"id":"`+signals[0].ID+`"}}`))
		if result.OK || result.Error.Code != "not_found" {
			t.Fatal("hidden mutation permitted", result)
		}
		current, _ := base.Store.Signals()
		if current[0].State != "open" {
			t.Fatal("denied mutation wrote state")
		}
	})
	t.Run("visibility read failure denies access", func(t *testing.T) {
		if _, e = base.Store.DB.Exec("ALTER TABLE deals RENAME TO unavailable_deals"); e != nil {
			t.Fatal(e)
		}
		defer base.Store.DB.Exec("ALTER TABLE unavailable_deals RENAME TO deals")
		result := restricted.Call("crm_signals", []byte(`{"op":"list"}`))
		if result.OK {
			t.Fatal("visibility storage error allowed reads", result)
		}
	})
}
