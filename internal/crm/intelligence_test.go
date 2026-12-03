package crm

import (
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestInsightAtomicityAndBudgetReservation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	c := Config{Mode: "native", Automation: Limits{DailyRuns: 1}}
	d, e := s.Save(Deal{Title: "Evidence", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	reserved, e := s.Execute("a", c, Command{Key: "reserve", Operation: "reserve_reasoning", Reserve: &ReserveInput{OpportunityID: d.ID, ExpectedVersion: d.Version, Model: "synthetic", MaxTokens: 100, MaxCostMicros: 10}})
	if e != nil {
		t.Fatal(e)
	}
	var run ReasoningRun
	json.Unmarshal(reserved.Value, &run)
	_, e = s.Execute("b", c, Command{Key: "reserve", Operation: "reserve_reasoning", Reserve: &ReserveInput{OpportunityID: d.ID, ExpectedVersion: d.Version, Model: "synthetic", MaxTokens: 100, MaxCostMicros: 10}})
	if !errors.Is(e, ErrBudget) {
		t.Fatal("budget partitioned by actor", e)
	}
	in := InsightInput{RunID: run.ID, Kind: "summary", Summary: "Evidence was observed.", Confidence: .5, Evidence: []Evidence{{Kind: "opportunity", ID: d.ID, Revision: strconv.Itoa(d.Version), Quote: "Title: Evidence"}}, UsedTokens: 10, CostMicros: 1}
	if _, e = s.Execute("b", c, Command{Key: "stolen", Operation: "save_insight", Insight: &in}); e == nil {
		t.Fatal("other actor consumed reservation")
	}
	s.DB.Exec(`CREATE TRIGGER reject_insight_event BEFORE INSERT ON command_events BEGIN SELECT RAISE(ABORT,'injected'); END`)
	cmd := Command{Key: "insight", Operation: "save_insight", Insight: &in}
	if _, e = s.Execute("a", c, cmd); e == nil {
		t.Fatal("audit failure ignored")
	}
	list, _ := s.Insights()
	if len(list) != 0 {
		t.Fatal("insight escaped rollback")
	}
	s.DB.Exec("DROP TRIGGER reject_insight_event")
	if _, e = s.Execute("a", c, cmd); e != nil {
		t.Fatal("reservation was consumed by rollback", e)
	}
	if result, e := s.Execute("a", c, cmd); e != nil || !result.Replayed {
		t.Fatal(result, e)
	}
	list, _ = s.Insights()
	if len(list) != 1 {
		t.Fatal(list)
	}
}
func TestMonitorPriorityLimitsAndAnalyticsOverflow(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	c := Config{Mode: "native", Automation: Limits{DailySignals: 1}}
	low, e := s.Save(Deal{Title: "Low", Stage: "lead", Currency: "EUR", Amount: math.MaxInt64})
	if e != nil {
		t.Fatal(e)
	}
	high, e := s.Save(Deal{Title: "High", Stage: "proposal", Currency: "USD", Due: "2020-01-01"})
	if e != nil {
		t.Fatal(e)
	}
	result, e := s.Execute("robot", c, Command{Key: "monitor", Operation: "monitor", Monitor: &MonitorInput{MaxSignals: 100}})
	if e != nil {
		t.Fatal(e)
	}
	var report MonitorResult
	json.Unmarshal(result.Value, &report)
	if report.Created != 1 || !report.BudgetLimited {
		t.Fatal(report)
	}
	signals, _ := s.Signals()
	if len(signals) != 1 || signals[0].OpportunityID != high.ID {
		t.Fatal("budget skipped higher priority", signals)
	}
	result, e = s.Execute("robot", c, Command{Key: "next-monitor", Operation: "monitor", Monitor: &MonitorInput{MaxSignals: 100}})
	if e != nil {
		t.Fatal(e)
	}
	json.Unmarshal(result.Value, &report)
	if report.Created != 0 {
		t.Fatal("duplicated signals", report)
	}
	_, e = s.Save(Deal{Title: "Overflow", Stage: "lead", Currency: low.Currency, Amount: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Analytics(); e == nil {
		t.Fatal("overflow silently accepted")
	}
}
func TestExpiredReservationCannotCreateInsight(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	d, e := saveDeal(tx, Deal{Title: "TTL", Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	c := Config{Mode: "native"}
	run, e := reserveReasoning(tx, c, "a", ReserveInput{OpportunityID: d.ID, ExpectedVersion: d.Version, Model: "synthetic", MaxTokens: 100}, now)
	if e != nil {
		t.Fatal(e)
	}
	_, e = saveInsight(tx, c, "a", InsightInput{RunID: run.ID, Kind: "risk", Summary: "Expired", Evidence: []Evidence{{Kind: "opportunity", ID: d.ID, Revision: "1", Quote: "Title: TTL"}}}, now.Add(11*time.Minute))
	if e == nil {
		t.Fatal("expired reservation accepted")
	}
}
