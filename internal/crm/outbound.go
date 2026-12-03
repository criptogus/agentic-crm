package crm

// Responsible outbound: contact rules enforced by the CRM at plan and dispatch
// time (hours, daily caps, spacing, opt-out, human takeover) and a pre-outbound
// list check. The CRM never sends; it refuses actions that break the owner's rules.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrContactRule = errors.New("contact rule")
	ErrOptedOut    = errors.New("recipient opted out; never contact again on any channel")
	ErrTakeover    = errors.New("a human took over this opportunity; agents must not message it until released")
)

// ContactPolicy is owner configuration (config.json → contact). Opt-outs and
// takeovers apply even without it.
type ContactPolicy struct {
	Timezone            string `json:"timezone,omitempty" jsonschema:"Default recipient IANA time zone, e.g. America/Sao_Paulo"`
	StartHour           int    `json:"start_hour,omitempty" jsonschema:"First allowed hour, 0..23 (default 9)"`
	EndHour             int    `json:"end_hour,omitempty" jsonschema:"Sends allowed before this hour, 1..24 (default 18)"`
	Weekdays            []int  `json:"weekdays,omitempty" jsonschema:"Allowed days, 0=Sunday..6=Saturday (default Monday..Friday)"`
	DailyPerAgent       int    `json:"daily_per_agent,omitempty" jsonschema:"Max dispatches per agent per day (0 = unlimited)"`
	MinHoursPerContact  int    `json:"min_hours_per_contact,omitempty" jsonschema:"Minimum hours between two messages to the same recipient"`
	MaxPerContactWeek   int    `json:"max_per_contact_week,omitempty" jsonschema:"Max messages to one recipient in 7 days (0 = unlimited)"`
	ExemptRepliedWithin int    `json:"exempt_replied_within_hours,omitempty" jsonschema:"Spacing rules do not apply when the recipient replied within this many hours"`
}

func validateContact(p *ContactPolicy) error {
	if p == nil {
		return nil
	}
	if p.Timezone != "" {
		if _, e := time.LoadLocation(p.Timezone); e != nil {
			return errors.New("contact.timezone must be an IANA zone")
		}
	}
	if p.StartHour < 0 || p.StartHour > 23 || p.EndHour < 0 || p.EndHour > 24 || (p.EndHour != 0 && p.EndHour <= p.StartHour) {
		return errors.New("contact hours: 0 <= start_hour < end_hour <= 24")
	}
	for _, d := range p.Weekdays {
		if d < 0 || d > 6 {
			return errors.New("contact.weekdays are 0..6")
		}
	}
	if p.DailyPerAgent < 0 || p.MinHoursPerContact < 0 || p.MaxPerContactWeek < 0 || p.ExemptRepliedWithin < 0 {
		return errors.New("contact limits must be nonnegative")
	}
	return nil
}

// MessageTags describe a planned message for learning. They never change what is
// sent and are not part of the payload hash.
type MessageTags struct {
	Hook            string `json:"hook,omitempty" jsonschema:"e.g. data_point, case_study, question, referral, event"`
	CTA             string `json:"cta,omitempty" jsonschema:"e.g. meeting, reply, resource, intro"`
	Personalization string `json:"personalization,omitempty" jsonschema:"none, light (name/company) or deep (a specific fact)"`
	Segment         string `json:"segment,omitempty" jsonschema:"Audience segment label, e.g. hr_director_enterprise"`
	Sequence        int    `json:"sequence,omitempty" jsonschema:"Touch number in the sequence, 1 = first touch"`
	ExperimentID    string `json:"experiment_id,omitempty"`
	Variant         string `json:"variant,omitempty"`
}

func validateTags(t *MessageTags) error {
	if t == nil {
		return nil
	}
	for _, v := range []string{t.Hook, t.CTA, t.Personalization, t.Segment, t.ExperimentID, t.Variant} {
		if len(v) > 100 {
			return errors.New("message tags max 100 characters each")
		}
	}
	if t.Sequence < 0 || t.Sequence > 50 {
		return errors.New("tags.sequence 0..50")
	}
	return nil
}

// Recipient normalization: emails lowercased, phones by trailing 10 digits,
// handles lowercased without @. Stored only as SHA-256 for opt-outs.
func normalizeRecipient(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	if strings.Contains(v, "@") && strings.Contains(v[strings.Index(v, "@"):], ".") && !strings.HasPrefix(v, "@") {
		return "e:" + v
	}
	if d := digits(v); len(d) >= 8 && strings.IndexFunc(v, func(r rune) bool { return r >= 'a' && r <= 'z' }) < 0 {
		if len(d) > 10 {
			d = d[len(d)-10:]
		}
		return "p:" + d
	}
	return "h:" + strings.TrimPrefix(v, "@")
}
func recipientKey(v string) string { return digest("recipient\x00" + normalizeRecipient(v)) }

type OptOutInput struct {
	Recipient string `json:"recipient" jsonschema:"Email, phone or handle exactly as the person used"`
	Reason    string `json:"reason,omitempty"`
	SourceID  string `json:"source_id,omitempty" jsonschema:"Recorded message where the person asked to stop"`
}

func recordOptOut(tx *sql.Tx, actor string, in OptOutInput, now time.Time) (map[string]any, error) {
	if strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 || len(in.Reason) > 500 {
		return nil, errors.New("recipient required (max 500); reason max 500")
	}
	key := recipientKey(in.Recipient)
	_, e := tx.Exec("INSERT INTO contact_optouts(recipient_key,kind,reason,source_id,actor,at) VALUES(?,?,?,?,?,?) ON CONFLICT(recipient_key) DO NOTHING", key, normalizeRecipient(in.Recipient)[:1], in.Reason, in.SourceID, actor, now.Format(time.RFC3339Nano))
	if e != nil {
		return nil, e
	}
	// Cancel anything planned or scheduled for that recipient.
	rows, e := tx.Query("SELECT id,payload FROM actions WHERE state IN ('planned','awaiting_approval','ready','scheduled','failed')")
	if e != nil {
		return nil, e
	}
	cancel := []Action{}
	for rows.Next() {
		var id string
		var raw []byte
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return nil, e
		}
		var a Action
		if json.Unmarshal(raw, &a) == nil && recipientKey(a.Input.Recipient) == key {
			cancel = append(cancel, a)
		}
	}
	rows.Close()
	for _, a := range cancel {
		a.State, a.Reason, a.Updated = "cancelled", "recipient opted out", now.Format(time.RFC3339Nano)
		if e = putAction(tx, a, false); e != nil {
			return nil, e
		}
	}
	return map[string]any{"opted_out": true, "cancelled_actions": len(cancel), "stored_as": "sha256 of the normalized recipient; the address itself is not kept"}, nil
}

func optedOut(q snapshotQuery, recipient string) (bool, error) {
	var n int
	err := q.QueryRow("SELECT count(*) FROM contact_optouts WHERE recipient_key=?", recipientKey(recipient)).Scan(&n)
	return n > 0, err
}

type TakeoverInput struct {
	OpportunityID string `json:"opportunity_id"`
	Release       bool   `json:"release,omitempty" jsonschema:"true hands the conversation back to agents"`
	Person        string `json:"person,omitempty" jsonschema:"Human who took over"`
	Reason        string `json:"reason,omitempty"`
}

func recordTakeover(tx *sql.Tx, actor string, in TakeoverInput, now time.Time) (map[string]any, error) {
	if _, e := dealFrom(tx, in.OpportunityID); e != nil {
		return nil, errors.New("opportunity not found")
	}
	if len(in.Person) > 200 || len(in.Reason) > 500 {
		return nil, errors.New("person max 200, reason max 500")
	}
	if in.Release {
		_, e := tx.Exec("DELETE FROM takeovers WHERE opportunity_id=?", in.OpportunityID)
		return map[string]any{"released": true}, e
	}
	_, e := tx.Exec("INSERT INTO takeovers(opportunity_id,person,reason,actor,at) VALUES(?,?,?,?,?) ON CONFLICT(opportunity_id) DO UPDATE SET person=excluded.person,reason=excluded.reason,actor=excluded.actor,at=excluded.at", in.OpportunityID, in.Person, in.Reason, actor, now.Format(time.RFC3339Nano))
	return map[string]any{"taken_over": true, "until": "released"}, e
}

func takenOver(q snapshotQuery, opportunityID string) (bool, error) {
	var n int
	err := q.QueryRow("SELECT count(*) FROM takeovers WHERE opportunity_id=?", opportunityID).Scan(&n)
	return n > 0, err
}

// checkBeforePlan refuses messages to opted-out recipients and taken-over deals.
func checkBeforePlan(tx *sql.Tx, in ActionInput) error {
	if blocked, err := optedOut(tx, in.Recipient); err != nil {
		return err
	} else if blocked {
		return ErrOptedOut
	}
	if blocked, err := takenOver(tx, in.OpportunityID); err != nil {
		return err
	} else if blocked {
		return ErrTakeover
	}
	return nil
}

type sendRecord struct {
	actor, key string
	at         time.Time
}

func recentSends(tx *sql.Tx, since time.Time) ([]sendRecord, error) {
	rows, e := tx.Query("SELECT payload FROM actions WHERE state IN ('dispatched','delivered','unknown','failed')")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []sendRecord{}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		var a Action
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("invalid contact history: %w", err)
		}
		for _, at := range a.Attempts {
			if at.Outcome == "failed" {
				continue
			}
			t, err := time.Parse(time.RFC3339Nano, at.Started)
			if err != nil {
				return nil, fmt.Errorf("invalid contact history timestamp: %w", err)
			}
			if !t.Before(since) {
				out = append(out, sendRecord{firstNonEmptyS(at.Actor, a.Actor), recipientKey(a.Input.Recipient), t})
			}
		}
	}
	return out, rows.Err()
}

func lastReply(tx *sql.Tx, key string) (time.Time, error) {
	var at sql.NullString
	if err := tx.QueryRow("SELECT max(at) FROM responses WHERE recipient_key=? AND kind IN ('reply','positive','meeting')", key).Scan(&at); err != nil {
		return time.Time{}, err
	}
	if !at.Valid {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, at.String)
}

// checkBeforeDispatch applies every contact rule at the moment of sending.
func checkBeforeDispatch(tx *sql.Tx, c Config, actor string, a Action, now time.Time) error {
	if err := checkBeforePlan(tx, a.Input); err != nil {
		return err
	}
	p := c.Contact
	if p == nil || a.Input.Channel == "meeting" {
		return nil
	}
	tz := firstNonEmptyS(a.Input.RecipientTimezone, firstNonEmptyS(p.Timezone, "UTC"))
	loc, e := time.LoadLocation(tz)
	if e != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	start, end := p.StartHour, p.EndHour
	if start == 0 && end == 0 {
		start, end = 9, 18
	}
	days := p.Weekdays
	if len(days) == 0 {
		days = []int{1, 2, 3, 4, 5}
	}
	dayOK := false
	for _, d := range days {
		if int(local.Weekday()) == d {
			dayOK = true
		}
	}
	if !dayOK || local.Hour() < start || local.Hour() >= end {
		return fmt.Errorf("%w: outside contact hours for the recipient (%s %02d:00-%02d:00, %s)", ErrContactRule, tz, start, end, local.Format("Mon 15:04"))
	}
	lookback := 7 * 24 * time.Hour
	if spacing := time.Duration(p.MinHoursPerContact) * time.Hour; spacing > lookback {
		lookback = spacing
	}
	sends, e := recentSends(tx, now.Add(-lookback))
	if e != nil {
		return e
	}
	key := recipientKey(a.Input.Recipient)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	byAgentToday, toContactWeek := 0, 0
	var last time.Time
	for _, sr := range sends {
		if sr.actor == actor && !sr.at.Before(dayStart) {
			byAgentToday++
		}
		if sr.key == key {
			if !sr.at.Before(now.Add(-7 * 24 * time.Hour)) {
				toContactWeek++
			}
			if sr.at.After(last) {
				last = sr.at
			}
		}
	}
	if p.DailyPerAgent > 0 && byAgentToday >= p.DailyPerAgent {
		return fmt.Errorf("%w: daily limit of %d sends for this agent reached", ErrContactRule, p.DailyPerAgent)
	}
	reply, err := lastReply(tx, key)
	if err != nil {
		return err
	}
	age := now.Sub(reply)
	replied := p.ExemptRepliedWithin > 0 && !reply.IsZero() && age >= 0 && age < time.Duration(p.ExemptRepliedWithin)*time.Hour
	if !replied {
		if p.MinHoursPerContact > 0 && !last.IsZero() && now.Sub(last) < time.Duration(p.MinHoursPerContact)*time.Hour {
			return fmt.Errorf("%w: last message to this recipient was %s ago; minimum spacing is %dh", ErrContactRule, now.Sub(last).Round(time.Minute), p.MinHoursPerContact)
		}
		if p.MaxPerContactWeek > 0 && toContactWeek >= p.MaxPerContactWeek {
			return fmt.Errorf("%w: %d messages to this recipient in 7 days (max %d)", ErrContactRule, toContactWeek, p.MaxPerContactWeek)
		}
	}
	return nil
}

// ---------- Pre-outbound list check ----------

type ListContact struct {
	Ref       string `json:"ref,omitempty" jsonschema:"Your own row ID, echoed back"`
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
	Handle    string `json:"handle,omitempty"`
	Company   string `json:"company,omitempty"`
	Recipient string `json:"recipient,omitempty"`
}
type ListVerdict struct {
	Ref     string   `json:"ref,omitempty"`
	Status  string   `json:"status" jsonschema:"ok, opted_out, customer, open_opportunity, recently_contacted"`
	Reasons []string `json:"reasons"`
	Owner   string   `json:"owner,omitempty" jsonschema:"Agent that owns the existing opportunity"`
}

func normCompany(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, s := range []string{" ltda", " s.a.", " s/a", " sa", " inc", " llc", " ltd", " me", " eireli", "."} {
		v = strings.TrimSuffix(v, s)
	}
	return strings.Join(strings.Fields(v), " ")
}

// CheckList classifies contacts before outbound. allow limits which opportunities
// the caller may learn about; hidden ones still block, without naming the owner.
func (s *Store) CheckList(c Config, list []ListContact, allow func(string) bool) ([]ListVerdict, error) {
	if len(list) == 0 || len(list) > 500 {
		return nil, errors.New("1..500 contacts per call")
	}
	for i, contact := range list {
		identified := false
		for _, value := range []string{contact.Email, contact.Phone, contact.Handle, contact.Recipient, contact.Company} {
			if strings.TrimSpace(value) != "" {
				identified = true
				break
			}
		}
		if !identified {
			return nil, fmt.Errorf("contact row %d requires an email, phone, handle, recipient or company", i+1)
		}
	}
	scan, e := ScanBrain(Config{Mode: c.Mode, Root: c.Root, Namespace: c.Namespace, Mappings: c.Mappings, RequireType: c.RequireType, Access: c.Access})
	if e != nil {
		return nil, e
	}
	entityKeys := map[string][]string{}
	entityName := map[string]string{}
	for _, x := range scan.Entities {
		entityName[x.ID] = normCompany(x.Name)
		for _, f := range []string{"email", "phone", "whatsapp", "linkedin", "x"} {
			if v, _ := x.Metadata[f].(string); v != "" {
				entityKeys[x.ID] = append(entityKeys[x.ID], recipientKey(v))
			}
		}
	}
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	keyDeals := map[string][]Deal{}
	companyDeals := map[string][]Deal{}
	for _, d := range deals {
		ids := append([]string{d.EntityID}, d.ContactIDs...)
		for _, id := range ids {
			for _, k := range entityKeys[id] {
				keyDeals[k] = append(keyDeals[k], d)
			}
			if n := entityName[id]; n != "" {
				companyDeals[n] = append(companyDeals[n], d)
			}
		}
		companyDeals[normCompany(d.Title)] = append(companyDeals[normCompany(d.Title)], d)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	sends, e := recentSends(tx, time.Now().UTC().Add(-30*24*time.Hour))
	if e != nil {
		return nil, e
	}
	recent := map[string]time.Time{}
	for _, sr := range sends {
		if sr.at.After(recent[sr.key]) {
			recent[sr.key] = sr.at
		}
	}
	out := []ListVerdict{}
	for _, lc := range list {
		v := ListVerdict{Ref: lc.Ref, Status: "ok", Reasons: []string{}}
		keys := []string{}
		for _, r := range []string{lc.Email, lc.Phone, lc.Handle, lc.Recipient} {
			if strings.TrimSpace(r) != "" {
				keys = append(keys, recipientKey(r))
			}
		}
		rank := map[string]int{"ok": 0, "recently_contacted": 1, "open_opportunity": 2, "customer": 3, "opted_out": 4}
		set := func(status, reason, owner string) {
			v.Reasons = append(v.Reasons, reason)
			if rank[status] > rank[v.Status] {
				v.Status = status
				if owner != "" {
					v.Owner = owner
				}
			}
		}
		for _, k := range keys {
			var n int
			if err := tx.QueryRow("SELECT count(*) FROM contact_optouts WHERE recipient_key=?", k).Scan(&n); err != nil {
				return nil, err
			}
			if n > 0 {
				set("opted_out", "asked not to be contacted", "")
			}
			if t, ok := recent[k]; ok {
				set("recently_contacted", "messaged on "+t.Format("2006-01-02"), "")
			}
		}
		related := []Deal{}
		for _, k := range keys {
			related = append(related, keyDeals[k]...)
		}
		if lc.Company != "" {
			related = append(related, companyDeals[normCompany(lc.Company)]...)
		}
		for _, d := range related {
			owner := ""
			if allow == nil || allow(d.ID) {
				owner = d.Owner
			}
			switch categoryOf(d) {
			case "won":
				set("customer", "already a customer", owner)
			case "open":
				set("open_opportunity", "open opportunity in progress", owner)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Validate the assignment at both acceptance and dispatch so arbitrary tags cannot
// manufacture experiment evidence.
func checkExperimentTags(tx *sql.Tx, in ActionInput) error {
	t := in.Tags
	if t == nil || t.ExperimentID == "" && t.Variant == "" {
		return nil
	}
	if t.ExperimentID == "" || t.Variant == "" {
		return errors.New("experiment_id and variant must be supplied together")
	}
	x, err := experimentFrom(tx, t.ExperimentID)
	if err != nil {
		return err
	}
	if x.State != "running" {
		return errors.New("experiment is " + x.State)
	}
	var assigned string
	if err := tx.QueryRow("SELECT variant FROM experiment_assignments WHERE experiment_id=? AND contact_key=?", x.ID, recipientKey(in.Recipient)).Scan(&assigned); err != nil || assigned != t.Variant {
		return errors.New("experiment variant must match the CRM assignment for this recipient; use learning assign first")
	}
	if t.Segment != x.Input.Segment {
		return errors.New("experiment segment must match its definition")
	}
	return nil
}
