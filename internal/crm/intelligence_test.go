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

func TestInsightOneStepTwoStepAndBudgetRefund(t *testing.T) {
	dir := t.TempDir()
	if e := Init(dir); e != nil {
		t.Fatal(e)
	}
	c, _ := LoadConfig(filepath.Join(dir, "config.json"))
	c.Automation = Limits{DailyRuns: 2, DailyTokens: 100, DailyCostMicros: 50}
	s, e := Open(filepath.Join(dir, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.DB.Close()

	contact, _ := CreateEntity(c, "person", "Marina")
	d, e := SaveLinked(s, c, Deal{Title: "Evidence", ContactIDs: []string{contact.ID}, Stage: "lead", Currency: "USD"})
	if e != nil {
		t.Fatal(e)
	}
	// Record a meeting linked directly to the opportunity and verify BriefFor includes it.
	srcRes, e := s.Execute("a", c, Command{Key: "src-1", Operation: "record_source", Source: &SourceInput{
		Kind: "meeting", ExternalRef: "call-1", OpportunityID: d.ID, OccurredAt: "2026-12-02T10:00:00Z", Text: "Marina confirmed Q1 rollout.",
	}})
	if e != nil {
		t.Fatal(e)
	}
	var src Source
	json.Unmarshal(srcRes.Value, &src)
	brief, e := s.BriefFor(c, d.ID, nil)
	if e != nil {
		t.Fatal(e)
	}
	ctxSources := brief["sources"].([]ContextSource)
	if len(ctxSources) != 3 {
		t.Fatalf("expected opportunity + contact + meeting source in brief, got %d", len(ctxSources))
	}

	// Reserve all 100 tokens, then consume only 10: 90 tokens must be refunded!
	reserved, e := s.Execute("a", c, Command{Key: "reserve", Operation: "reserve_reasoning", Reserve: &ReserveInput{OpportunityID: d.ID, ExpectedVersion: d.Version, Model: "grok-4", MaxTokens: 100, MaxCostMicros: 50}})
	if e != nil {
		t.Fatal(e)
	}
	var run ReasoningRun
	json.Unmarshal(reserved.Value, &run)

	in := InsightInput{RunID: run.ID, Kind: "summary", Summary: "Evidence was observed.", Confidence: .8, Evidence: []Evidence{{Kind: "source", ID: src.ID, Revision: src.Revision, Quote: "Marina confirmed Q1 rollout."}}, UsedTokens: 10, CostMicros: 5}
	if _, e = s.Execute("b", c, Command{Key: "stolen", Operation: "save_insight", Insight: &in}); e == nil {
		t.Fatal("other actor consumed reservation")
	}
	if _, e = s.Execute("a", c, Command{Key: "insight-1", Operation: "save_insight", Insight: &in}); e != nil {
		t.Fatal(e)
	}

	// 1-step direct save (no RunID, optional 0 used_tokens/cost_micros) uses the second daily run and refunded token headroom.
	direct := InsightInput{
		OpportunityID: d.ID, ExpectedVersion: d.Version, Model: "grok-4",
		Kind: "next_action", Summary: "Send Q1 rollout plan.", Confidence: .9,
		Evidence: []Evidence{{Kind: "opportunity", ID: d.ID, Revision: strconv.Itoa(d.Version), Quote: "Title: Evidence"}},
	}
	if _, e = s.Execute("a", c, Command{Key: "insight-2", Operation: "save_insight", Insight: &direct}); e != nil {
		t.Fatal("1-step insight failed", e)
	}
	// Third run exceeds DailyRuns=2.
	if _, e = s.Execute("a", c, Command{Key: "insight-3", Operation: "save_insight", Insight: &direct}); !errors.Is(e, ErrBudget) {
		t.Fatal("expected daily run budget exhaustion", e)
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
	_, e = saveInsight(tx, c, "a", InsightInput{RunID: run.ID, Kind: "risk", Summary: "Expired", Confidence: .5, Evidence: []Evidence{{Kind: "opportunity", ID: d.ID, Revision: "1", Quote: "Title: TTL"}}}, now.Add(11*time.Minute))
	if e == nil {
		t.Fatal("expired reservation accepted")
	}
}
