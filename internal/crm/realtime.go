package crm

// Real-time coordination and history built only from data already recorded:
// the ordered command_events ledger, stage_history, commitments, actions and
// sources. Nothing here calls the network except owner-configured loopback
// webhooks, which carry event metadata only (no source text or payloads).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// ---------- Filtered events ----------

type EventFilter struct {
	After      int64    `json:"after,omitempty" jsonschema:"Cursor: last event id you processed"`
	Limit      int      `json:"limit,omitempty"`
	Operations []string `json:"operations,omitempty" jsonschema:"Only these operations, e.g. save_opportunity, plan_action, record_outcome"`
	RecordIDs  []string `json:"record_ids,omitempty"`
	SkipActor  string   `json:"skip_actor,omitempty" jsonschema:"Ignore events written by this actor (usually yourself)"`
}
type EventBatch struct {
	Events []Event `json:"events"`
	Cursor int64   `json:"cursor" jsonschema:"Pass as after on the next call; advances past filtered-out events too"`
}

// FilteredEvents scans forward from the cursor and returns up to limit matches.
// The cursor advances over skipped events so a waiting agent never rescans them.
func (s *Store) FilteredEvents(f EventFilter) (EventBatch, error) { return filteredEvents(s.DB, f) }
func filteredEvents(q eventQuerier, f EventFilter) (EventBatch, error) {
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.After < 0 || f.Limit < 1 || f.Limit > 100 || len(f.Operations) > 30 || len(f.RecordIDs) > 100 {
		return EventBatch{}, errors.New("after nonnegative, limit 1..100, at most 30 operations and 100 record_ids")
	}
	ops, ids := set(f.Operations), set(f.RecordIDs)
	out := EventBatch{Events: []Event{}, Cursor: f.After}
	for scanned := 0; scanned < 2000; {
		page, e := eventsFrom(q, out.Cursor, 100)
		if e != nil {
			return out, e
		}
		if len(page) == 0 {
			break
		}
		for _, v := range page {
			out.Cursor = v.ID
			scanned++
			if (len(ops) == 0 || ops[v.Operation]) && (len(ids) == 0 || ids[v.RecordID]) && (f.SkipActor == "" || v.Actor != f.SkipActor) {
				out.Events = append(out.Events, v)
				if len(out.Events) == f.Limit {
					return out, nil
				}
			}
		}
	}
	return out, nil
}
func set(list []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range list {
		m[v] = true
	}
	return m
}

// ---------- Loopback webhooks ----------

type Webhook struct {
	URL        string   `json:"url"`
	Operations []string `json:"operations,omitempty"`
}

func validateWebhooks(list []Webhook) error {
	if len(list) > 10 {
		return errors.New("at most 10 webhooks")
	}
	seen := map[string]bool{}
	for _, w := range list {
		if seen[w.URL] {
			return errors.New("duplicate webhook URL")
		}
		seen[w.URL] = true
		u, e := url.Parse(w.URL)
		if e != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") || u.User != nil {
			return errors.New("webhook url must be http on loopback (127.0.0.1, localhost or ::1); expose nothing publicly")
		}
	}
	return nil
}

// DeliverWebhooks posts new matching events to each loopback URL, at least once,
// in order. A failed POST stops that URL for this round; the cursor is kept.
func (s *Store) DeliverWebhooks(c Config, client *http.Client) (int, error) {
	if err := validateWebhooks(c.Webhooks); err != nil {
		return 0, err
	}
	timeout := 5 * time.Second
	if client != nil && client.Timeout > 0 && client.Timeout < timeout {
		timeout = client.Timeout
	}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if host == "localhost" {
			host = "127.0.0.1"
		}
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("webhook destination must be loopback")
		}
		return (&net.Dialer{Timeout: timeout}).DialContext(ctx, network, net.JoinHostPort(host, port))
	}}
	defer transport.CloseIdleConnections()
	safeClient := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sent := 0
	for _, w := range c.Webhooks {
		n, err := func() (int, error) {
			delivered := 0
			tx, err := s.DB.Begin()
			if err != nil {
				return 0, err
			}
			defer tx.Rollback()
			if _, err = tx.Exec("UPDATE webhook_cursors SET after=after WHERE 0"); err != nil {
				return 0, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			var after int64
			if e := tx.QueryRow("SELECT after FROM webhook_cursors WHERE url=?", w.URL).Scan(&after); e != nil && !errors.Is(e, sql.ErrNoRows) {
				return delivered, e
			}
			batch, e := filteredEvents(tx, EventFilter{After: after, Limit: 50, Operations: w.Operations})
			if e != nil {
				return delivered, e
			}
			cursor := after
			for _, ev := range batch.Events {
				body, _ := json.Marshal(map[string]any{"contract": "agentic-crm/v1", "event": ev})
				req, e := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
				if e != nil {
					return delivered, e
				}
				req.Header.Set("Content-Type", "application/json")
				resp, e := safeClient.Do(req)
				if e != nil {
					break
				}
				resp.Body.Close()
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					break
				}
				cursor = ev.ID
				delivered++
			}
			if len(batch.Events) == 0 || (len(batch.Events) > 0 && cursor == batch.Events[len(batch.Events)-1].ID) {
				cursor = batch.Cursor
			}
			if cursor != after {
				if _, e = tx.Exec("INSERT INTO webhook_cursors(url,after) VALUES(?,?) ON CONFLICT(url) DO UPDATE SET after=excluded.after", w.URL, cursor); e != nil {
					return delivered, e
				}
			}
			return delivered, tx.Commit()
		}()
		sent += n
		if err != nil {
			return sent, err
		}
	}

	return sent, nil
}

// ---------- Timeline ----------

type TimelineItem struct {
	At            string `json:"at"`
	Kind          string `json:"kind"`
	OpportunityID string `json:"opportunity_id"`
	RefID         string `json:"ref_id,omitempty"`
	Actor         string `json:"actor,omitempty"`
	Summary       string `json:"summary"`
}

// Timeline merges everything recorded about one opportunity, or every opportunity
// linked to an entity, newest first.
func (s *Store) Timeline(opportunityID, entityID string, limit int) ([]TimelineItem, error) {
	return s.TimelineFor(opportunityID, entityID, limit, nil)
}

// TimelineFor omits opportunities the filter rejects (nil = all).
func (s *Store) TimelineFor(opportunityID, entityID string, limit int, allow func(string) bool) ([]TimelineItem, error) {
	if (opportunityID == "") == (entityID == "") {
		return nil, errors.New("give exactly one of opportunity_id or entity_id")
	}
	if limit == 0 {
		limit = 100
	}
	if limit < 1 || limit > 500 {
		return nil, errors.New("limit 1..500")
	}
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	ids := map[string]Deal{}
	for _, d := range deals {
		if (d.ID == opportunityID || (entityID != "" && d.EntityID == entityID)) && (allow == nil || allow(d.ID)) {
			ids[d.ID] = d
		}
	}
	if len(ids) == 0 {
		return nil, ErrNotVisible
	}
	out := []TimelineItem{}
	for id := range ids {
		rows, e := s.DB.Query("SELECT pipeline,from_stage,to_stage,at FROM stage_history WHERE deal_id=? ORDER BY id", id)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var p, from, to, at string
			if e = rows.Scan(&p, &from, &to, &at); e != nil {
				rows.Close()
				return nil, e
			}
			summary := "Created in " + p + "/" + to
			if from != "" {
				summary = "Stage " + from + " → " + to + " (" + p + ")"
			}
			out = append(out, TimelineItem{At: at, Kind: "stage", OpportunityID: id, Summary: summary})
		}
		rows.Close()
		rows, e = s.DB.Query("SELECT from_owner,to_owner,actor,at FROM owner_history WHERE deal_id=? ORDER BY id", id)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var from, to, actor, at string
			if e = rows.Scan(&from, &to, &actor, &at); e != nil {
				rows.Close()
				return nil, e
			}
			out = append(out, TimelineItem{At: at, Kind: "handoff", OpportunityID: id, Actor: actor, Summary: firstNonEmpty(from, "unassigned") + " → " + firstNonEmpty(to, "unassigned")})
		}
		rows.Close()
	}
	cms, e := s.Commitments()
	if e != nil {
		return nil, e
	}
	sources := map[string]bool{}
	for _, c := range cms {
		if _, ok := ids[c.OpportunityID]; !ok {
			continue
		}
		sources[c.SourceID] = true
		out = append(out, TimelineItem{At: c.Created, Kind: "commitment", OpportunityID: c.OpportunityID, RefID: c.ID, Actor: c.Actor, Summary: "Promise (" + c.Owner + "): " + c.Description + dueText(c.Due)})
		if c.State != "open" {
			out = append(out, TimelineItem{At: c.Updated, Kind: "commitment_" + c.State, OpportunityID: c.OpportunityID, RefID: c.ID, Summary: c.Resolution})
		}
	}
	srcs, e := s.Sources()
	if e != nil {
		return nil, e
	}
	for _, src := range srcs {
		if sources[src.ID] {
			out = append(out, TimelineItem{At: src.OccurredAt, Kind: "source_" + src.Kind, RefID: src.ID, Actor: src.Actor, Summary: firstNonEmpty(src.Title, src.ExternalRef)})
		}
	}
	acts, e := s.Actions()
	if e != nil {
		return nil, e
	}
	for _, a := range acts {
		if _, ok := ids[a.Input.OpportunityID]; !ok {
			continue
		}
		out = append(out, TimelineItem{At: a.Created, Kind: "action_planned", OpportunityID: a.Input.OpportunityID, RefID: a.ID, Actor: a.Actor, Summary: a.Input.Channel + " to " + a.Input.Recipient + firstNonEmpty(": "+a.Input.Subject, "")})
		if a.Approval != nil {
			out = append(out, TimelineItem{At: a.Approval.At, Kind: "approval_" + a.Approval.Decision, OpportunityID: a.Input.OpportunityID, RefID: a.ID, Actor: a.Approval.Actor, Summary: a.Approval.Note})
		}
		for _, at := range a.Attempts {
			if at.Outcome != "" {
				out = append(out, TimelineItem{At: at.Recorded, Kind: "outcome_" + at.Outcome, OpportunityID: a.Input.OpportunityID, RefID: a.ID, Summary: firstNonEmpty(at.ReceiptRef, at.Detail)})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func dueText(d string) string {
	if d == "" {
		return ""
	}
	return " (due " + d + ")"
}
func firstNonEmpty(a, b string) string {
	if a != "" && a != ": " {
		return a
	}
	return b
}

// ---------- Pipeline history ----------

type StageStats struct {
	Pipeline       string   `json:"pipeline"`
	Stage          string   `json:"stage"`
	Entered        int      `json:"entered"`
	Exited         int      `json:"exited"`
	AvgDaysInStage *float64 `json:"avg_days_in_stage" jsonschema:"Average over completed stays only"`
	ReachedWon     int      `json:"reached_won" jsonschema:"Opportunities that entered this stage and later reached a won stage"`
}

// PipelineHistory derives stage throughput and dwell time from recorded
// transitions since a date. History starts when schema v6 was installed.
func (s *Store) PipelineHistory(since time.Time) ([]StageStats, error) {
	return s.PipelineHistoryFor(since, nil)
}
func (s *Store) PipelineHistoryFor(since time.Time, allow func(string) bool) ([]StageStats, error) {
	rows, e := s.DB.Query("SELECT deal_id,pipeline,to_stage,category,at FROM stage_history ORDER BY deal_id,id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	type step struct {
		pipeline, stage, cat string
		at                   time.Time
	}
	byDeal := map[string][]step{}
	for rows.Next() {
		var id, p, st, cat, at string
		if e = rows.Scan(&id, &p, &st, &cat, &at); e != nil {
			return nil, e
		}
		if allow != nil && !allow(id) {
			continue
		}
		t, _ := time.Parse(time.RFC3339Nano, at)
		byDeal[id] = append(byDeal[id], step{p, st, cat, t})
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	type acc struct {
		StageStats
		days float64
		n    int
	}
	stats := map[string]*acc{}
	for _, steps := range byDeal {
		entered, exited, reached := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for i, st := range steps {
			entryInWindow := !st.at.Before(since)
			exitInWindow := i+1 < len(steps) && !steps[i+1].at.Before(since)
			if !entryInWindow && !exitInWindow {
				continue
			}
			k := st.pipeline + "\x00" + st.stage
			a := stats[k]
			if a == nil {
				a = &acc{StageStats: StageStats{Pipeline: st.pipeline, Stage: st.stage}}
				stats[k] = a
			}
			if entryInWindow && !entered[k] {
				a.Entered++
				entered[k] = true
			}
			if entryInWindow && !reached[k] {
				for _, later := range steps[i+1:] {
					if later.cat == "won" {
						a.ReachedWon++
						reached[k] = true
						break
					}
				}
			}
			if exitInWindow {
				if !exited[k] {
					a.Exited++
					exited[k] = true
				}
				a.days += steps[i+1].at.Sub(st.at).Hours() / 24
				a.n++
			}
		}
	}

	out := []StageStats{}
	for _, a := range stats {
		if a.n > 0 {
			v := a.days / float64(a.n)
			a.AvgDaysInStage = &v
		}
		out = append(out, a.StageStats)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pipeline == out[j].Pipeline {
			return out[i].Stage < out[j].Stage
		}
		return out[i].Pipeline < out[j].Pipeline
	})
	return out, nil
}
