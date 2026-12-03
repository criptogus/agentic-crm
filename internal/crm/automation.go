package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

type AutomationRule struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Trigger string `json:"trigger"`
	Action  string `json:"action"`
	Stop    string `json:"stop_condition"`
}

var AutomationRules = []AutomationRule{
	{"overdue_follow_up", "1", "Open opportunity due date is before today UTC", "Publish a durable signal; agent reconciles canonical tasks and plans a follow-up", "Opportunity closed, due changed, or signal acknowledged"},
	{"missing_next_action", "1", "Open opportunity has no next action", "Publish a durable signal; agent reasons from a fresh context brief", "Next action supplied, opportunity closed, or signal acknowledged"},
	{"stale_opportunity", "1", "Open opportunity unchanged for 14 days", "Publish a durable signal; agent checks current evidence before updating", "Opportunity updated, closed, or signal acknowledged"},
	{"date_field_alert", "1", "A schema date field with alert_days_before is within its window (or past) on an open opportunity, e.g. renewal_date, trial_end, proposal_valid_until", "Publish a durable signal named date_field_alert:<field>; agent applies the company playbook for that date", "Date moved out of the window, opportunity closed or updated, or signal acknowledged"},
	{"proposal_review", "1", "Opportunity is at proposal stage", "Publish a durable signal; agent assesses proposal risks and next steps", "Stage changed or signal acknowledged"},
}

type Signal struct {
	ID                 string `json:"id"`
	Rule               string `json:"rule"`
	RuleVersion        string `json:"rule_version"`
	OpportunityID      string `json:"opportunity_id"`
	OpportunityVersion int    `json:"opportunity_version"`
	Score              int    `json:"score"`
	State              string `json:"state"`
	Created            string `json:"created_at"`
	Updated            string `json:"updated_at"`
}

type MonitorInput struct {
	MaxSignals int `json:"max_signals"`
}

type MonitorResult struct {
	Created       int  `json:"created"`
	Resolved      int  `json:"resolved"`
	BudgetLimited bool `json:"budget_limited"`
	Scanned       int  `json:"scanned"`
}

type AckInput struct {
	ID string `json:"id"`
}

func monitor(tx *sql.Tx, c Config, actor string, in MonitorInput, now time.Time) (MonitorResult, error) {
	var result MonitorResult
	if in.MaxSignals < 1 || in.MaxSignals > 100 {
		return result, errors.New("max_signals must be 1..100")
	}
	rows, e := tx.Query("SELECT payload FROM deals ORDER BY id")
	if e != nil {
		return result, e
	}
	deals := []Deal{}
	for rows.Next() {
		var raw []byte
		var d Deal
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return result, e
		}
		if e = json.Unmarshal(raw, &d); e != nil {
			rows.Close()
			return result, e
		}
		deals = append(deals, d)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	sort.Slice(deals, func(i, j int) bool {
		a, b := recommend(deals[i], now), recommend(deals[j], now)
		if a.Score == b.Score {
			return deals[i].ID < deals[j].ID
		}
		return a.Score > b.Score
	})
	active := map[string]Signal{}
	ordered := []string{}
	for _, d := range deals {
		result.Scanned++
		r := recommend(d, now)
		for _, reason := range r.Reasons {
			id := digest(fmt.Sprintf("%s:1:%s:%d", reason, d.ID, d.Version))
			active[id] = Signal{ID: id, Rule: reason, RuleVersion: "1", OpportunityID: d.ID, OpportunityVersion: d.Version, Score: r.Score, State: "open", Created: now.Format(time.RFC3339Nano), Updated: now.Format(time.RFC3339Nano)}
			ordered = append(ordered, id)
		}
		for _, key := range dateAlerts(c.Effective(), d, now) {
			id := digest(fmt.Sprintf("date_field_alert:%s:1:%s:%d", key, d.ID, d.Version))
			active[id] = Signal{ID: id, Rule: "date_field_alert:" + key, RuleVersion: "1", OpportunityID: d.ID, OpportunityVersion: d.Version, Score: r.Score + 30, State: "open", Created: now.Format(time.RFC3339Nano), Updated: now.Format(time.RFC3339Nano)}
			ordered = append(ordered, id)
		}
	}
	for _, id := range ordered {
		var n int
		if e = tx.QueryRow("SELECT count(*) FROM signals WHERE id=?", id).Scan(&n); e != nil {
			return result, e
		}
		if n > 0 {
			continue
		}
		if result.Created >= in.MaxSignals {
			result.BudgetLimited = true
			continue
		}
		e = spend(tx, now.Format("2006-01-02"), "signals", 1, c.Limits().DailySignals)
		if errors.Is(e, ErrBudget) {
			result.BudgetLimited = true
			continue
		}
		if e != nil {
			return result, e
		}
		raw, _ := json.Marshal(active[id])
		if _, e = tx.Exec("INSERT INTO signals(id,payload,state) VALUES(?,?,'open')", id, raw); e != nil {
			return result, e
		}
		if e = recordEvent(tx, actor, "signal.created", "", "", id); e != nil {
			return result, e
		}
		result.Created++
	}
	rows, e = tx.Query("SELECT payload FROM signals WHERE state IN ('open','acknowledged')")
	if e != nil {
		return result, e
	}
	stale := []Signal{}
	for rows.Next() {
		var raw []byte
		var v Signal
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return result, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			rows.Close()
			return result, e
		}
		if _, ok := active[v.ID]; !ok {
			stale = append(stale, v)
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	for _, v := range stale {
		v.State = "resolved"
		v.Updated = now.Format(time.RFC3339Nano)
		raw, _ := json.Marshal(v)
		if _, e = tx.Exec("UPDATE signals SET payload=?,state=? WHERE id=?", raw, v.State, v.ID); e != nil {
			return result, e
		}
		if e = recordEvent(tx, actor, "signal.resolved", "", "", v.ID); e != nil {
			return result, e
		}
		result.Resolved++
	}
	return result, nil
}

func ackSignal(tx *sql.Tx, in AckInput, now time.Time) (Signal, error) {
	var v Signal
	var raw []byte
	if e := tx.QueryRow("SELECT payload FROM signals WHERE id=?", in.ID).Scan(&raw); e != nil {
		return v, e
	}
	if e := json.Unmarshal(raw, &v); e != nil {
		return v, e
	}
	if v.State != "open" {
		return v, ErrConflict
	}
	v.State = "acknowledged"
	v.Updated = now.Format(time.RFC3339Nano)
	raw, _ = json.Marshal(v)
	_, e := tx.Exec("UPDATE signals SET payload=?,state=? WHERE id=?", raw, v.State, v.ID)
	return v, e
}

func (s *Store) Signals() ([]Signal, error) {
	rows, e := s.DB.Query("SELECT payload FROM signals ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Signal{}
	for rows.Next() {
		var raw []byte
		var v Signal
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
