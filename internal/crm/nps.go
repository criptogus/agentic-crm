package crm

// NPS: the agent sends the survey through its own channel and records the answer.
// The CRM computes NPS, blocks agents from selling to detractors (human takeover)
// and lists customers due for a survey.

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

type NPSPolicy struct {
	FirstAfterDays    int   `json:"first_after_days,omitempty" jsonschema:"Days after a purchase before the first survey (default 30)"`
	IntervalDays      int   `json:"interval_days,omitempty" jsonschema:"Days between surveys to the same customer (default 90)"`
	DetractorTakeover *bool `json:"detractor_takeover,omitempty" jsonschema:"Hand detractors to a human automatically (default true)"`
}

func (p NPSPolicy) first() int {
	if p.FirstAfterDays <= 0 {
		return 30
	}
	return p.FirstAfterDays
}
func (p NPSPolicy) interval() int {
	if p.IntervalDays <= 0 {
		return 90
	}
	return p.IntervalDays
}

type NPSInput struct {
	Recipient     string `json:"recipient" jsonschema:"Who answered (email, phone or handle)"`
	Score         int    `json:"score" jsonschema:"0..10"`
	EntityID      string `json:"entity_id,omitempty"`
	OpportunityID string `json:"opportunity_id,omitempty" jsonschema:"The purchase being rated"`
	Product       string `json:"product,omitempty"`
	SourceID      string `json:"source_id,omitempty" jsonschema:"Recorded answer, including any comment"`
	At            string `json:"at,omitempty" jsonschema:"RFC3339; default now"`
}

func npsCategory(score int) string {
	switch {
	case score >= 9:
		return "promoter"
	case score >= 7:
		return "passive"
	}
	return "detractor"
}

func recordNPS(tx *sql.Tx, c Config, actor string, in NPSInput, now time.Time) (map[string]any, error) {
	if in.Score < 0 || in.Score > 10 || strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 {
		return nil, errors.New("score 0..10 and recipient required")
	}
	if in.Product != "" {
		if _, ok := c.product(in.Product); !ok {
			return nil, errors.New("unknown product")
		}
	}
	entity := in.EntityID
	if in.OpportunityID != "" {
		d, e := dealFrom(tx, in.OpportunityID)
		if e != nil {
			return nil, errors.New("opportunity not found")
		}
		if entity == "" {
			entity = customerOf(d)
		}
	}
	if entity == "" {
		return nil, errors.New("entity_id or opportunity_id required to know which customer answered")
	}
	if in.SourceID != "" {
		if _, e := sourceFrom(tx, in.SourceID); e != nil {
			return nil, errors.New("source not found")
		}
	}
	at := now
	if in.At != "" {
		t, e := time.Parse(time.RFC3339, in.At)
		if e != nil {
			return nil, errors.New("at must be RFC3339")
		}
		at = t.UTC()
	}
	id := newID()
	if _, e := tx.Exec("INSERT INTO nps(id,entity_id,opportunity_id,recipient_key,product,score,source_id,actor,at) VALUES(?,?,?,?,?,?,?,?,?)", id, entity, in.OpportunityID, recipientKey(in.Recipient), in.Product, in.Score, in.SourceID, actor, at.Format(time.RFC3339Nano)); e != nil {
		return nil, e
	}
	out := map[string]any{"id": id, "category": npsCategory(in.Score), "customer": entity}
	if in.Score <= 6 && (c.NPS.DetractorTakeover == nil || *c.NPS.DetractorTakeover) {
		// Every open opportunity of this customer goes to a human until released.
		rows, e := tx.Query("SELECT payload FROM deals")
		if e != nil {
			return nil, e
		}
		ids := []string{}
		for rows.Next() {
			var raw string
			var d Deal
			if rows.Scan(&raw) == nil && jsonUnmarshal(raw, &d) == nil && (customerOf(d) == entity || d.ID == in.OpportunityID) && categoryOf(d) != "lost" {
				ids = append(ids, d.ID)
			}
		}
		rows.Close()
		for _, oid := range ids {
			if _, e = recordTakeover(tx, actor, TakeoverInput{OpportunityID: oid, Person: "owner", Reason: fmt.Sprintf("NPS detractor (%d)", in.Score)}, now); e != nil {
				return nil, e
			}
		}
		out["takeover_opportunities"] = ids
		out["instruction"] = "Detractor: a human must follow up. Do not sell or send automated messages to this customer until released."
	} else if in.Score >= 9 {
		out["instruction"] = "Promoter: consider asking for a referral or a testimonial, and check crm_learning op=offers."
	}
	return out, nil
}

func (s *Store) latestNPS() (map[string]int, error) {
	rows, e := s.DB.Query("SELECT entity_id,score FROM nps ORDER BY at")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var ent string
		var sc int
		if e = rows.Scan(&ent, &sc); e != nil {
			return nil, e
		}
		out[ent] = sc
	}
	return out, rows.Err()
}

type NPSGroup struct {
	Group      string  `json:"group"`
	Responses  int     `json:"responses"`
	Promoters  int     `json:"promoters"`
	Passives   int     `json:"passives"`
	Detractors int     `json:"detractors"`
	NPS        float64 `json:"nps" jsonschema:"% promoters - % detractors, -100..100"`
	Margin95   float64 `json:"margin_95" jsonschema:"Approximate 95% margin of error in NPS points"`
}

func npsGroup(name string, scores []int) NPSGroup {
	g := NPSGroup{Group: name, Responses: len(scores)}
	for _, s := range scores {
		switch npsCategory(s) {
		case "promoter":
			g.Promoters++
		case "passive":
			g.Passives++
		default:
			g.Detractors++
		}
	}
	if g.Responses == 0 {
		return g
	}
	n := float64(g.Responses)
	p, d := float64(g.Promoters)/n, float64(g.Detractors)/n
	g.NPS = round4((p - d) * 100)
	variance := p + d - (p-d)*(p-d)
	g.Margin95 = round4(1.96 * 100 * sqrt(variance/n))
	return g
}

// NPSReport groups the latest answer per customer in the window by product,
// owner, team-visible owner or month.
func (s *Store) NPSReport(allow func(string) bool, days int, groupBy string) (map[string]any, error) {
	if days <= 0 {
		days = 365
	}
	since := time.Now().UTC().AddDate(0, 0, -days).Format(time.RFC3339Nano)
	rows, e := s.DB.Query("SELECT entity_id,opportunity_id,product,score,at FROM nps WHERE at>=? ORDER BY at", since)
	if e != nil {
		return nil, e
	}
	type ans struct {
		ent, opp, product, at string
		score                 int
	}
	latest := map[string]ans{}
	for rows.Next() {
		var a ans
		if e = rows.Scan(&a.ent, &a.opp, &a.product, &a.score, &a.at); e != nil {
			rows.Close()
			return nil, e
		}
		if a.opp != "" && allow != nil && !allow(a.opp) {
			continue
		}
		latest[a.ent+"\x00"+a.product] = a
	}
	rows.Close()
	owners := map[string]string{}
	deals, _ := s.Deals()
	for _, d := range deals {
		owners[d.ID] = d.Owner
	}
	all := []int{}
	groups := map[string][]int{}
	for _, a := range latest {
		all = append(all, a.score)
		key := ""
		switch groupBy {
		case "product":
			key = firstNonEmptyS(a.product, "(no product)")
		case "owner":
			key = firstNonEmptyS(owners[a.opp], "(unassigned)")
		case "month":
			key = a.at[:7]
		}
		if key != "" {
			groups[key] = append(groups[key], a.score)
		}
	}
	out := []NPSGroup{}
	for k, v := range groups {
		out = append(out, npsGroup(k, v))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Group < out[j].Group })
	return map[string]any{"overall": npsGroup("all", all), "groups": out, "window_days": days, "basis": "Latest answer per customer and product in the window. Margins are approximate; small groups swing widely."}, nil
}

type SurveyDue struct {
	Customer string   `json:"customer"`
	DealID   string   `json:"opportunity_id"`
	Owner    string   `json:"owner,omitempty"`
	Products []string `json:"products,omitempty"`
	Reason   string   `json:"reason"`
}

// SurveysDue lists customers to survey: first survey after first_after_days from
// a purchase, then every interval_days. Taken-over deals are skipped.
func (s *Store) SurveysDue(c Config, allow func(string) bool, now time.Time) ([]SurveyDue, error) {
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	last := map[string]time.Time{}
	rows, e := s.DB.Query("SELECT entity_id,max(at) FROM nps GROUP BY entity_id")
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var ent, at string
		if rows.Scan(&ent, &at) == nil {
			t, _ := time.Parse(time.RFC3339Nano, at)
			last[ent] = t
		}
	}
	rows.Close()
	seen := map[string]bool{}
	out := []SurveyDue{}
	for _, d := range deals {
		if categoryOf(d) != "won" || (allow != nil && !allow(d.ID)) || takenOver(s.DB, d.ID) {
			continue
		}
		cust := customerOf(d)
		if seen[cust] {
			continue
		}
		won := s.wonAt(d)
		if now.Sub(won) < time.Duration(c.NPS.first())*24*time.Hour {
			continue
		}
		t, ok := last[cust]
		if ok && now.Sub(t) < time.Duration(c.NPS.interval())*24*time.Hour {
			continue
		}
		seen[cust] = true
		reason := fmt.Sprintf("first survey: purchase %d days ago", int(now.Sub(won).Hours()/24))
		if ok {
			reason = fmt.Sprintf("last survey %d days ago", int(now.Sub(t).Hours()/24))
		}
		out = append(out, SurveyDue{Customer: cust, DealID: d.ID, Owner: d.Owner, Products: d.Products, Reason: reason})
	}
	return out, nil
}
