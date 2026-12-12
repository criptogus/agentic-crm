package crm

// NPS: the agent sends the survey through its own channel and records the answer.
// The CRM computes NPS, blocks agents from selling to detractors (human takeover)
// and lists customers due for a survey.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	if e := validateNPSTarget(tx, c, in, nil, now); e != nil {
		return nil, e
	}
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
			if e = rows.Scan(&raw); e != nil {
				rows.Close()
				return nil, e
			}
			if e = jsonUnmarshal(raw, &d); e != nil {
				rows.Close()
				return nil, e
			}
			if (customerOf(d) == entity || d.ID == in.OpportunityID) && categoryOf(d) == "open" {
				ids = append(ids, d.ID)
			}
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return nil, e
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

func (s *Store) latestNPS(allow func(string) bool, views ...func(string) bool) (map[string]int, error) {
	return s.latestCustomerNPS("", allow, views...)
}

func (s *Store) latestCustomerNPS(customer string, allow func(string) bool, views ...func(string) bool) (map[string]int, error) {
	query := "SELECT entity_id,opportunity_id,source_id,score FROM nps WHERE at<=?"
	args := []any{time.Now().UTC().Format(time.RFC3339Nano)}
	if customer != "" {
		query += " AND entity_id=?"
		args = append(args, customer)
	}
	rows, e := s.DB.Query(query+" ORDER BY at,id", args...)
	if e != nil {
		return nil, e
	}
	type answer struct {
		ent, opp, src string
		score         int
	}
	answers := []answer{}
	for rows.Next() {
		var v answer
		if e = rows.Scan(&v.ent, &v.opp, &v.src, &v.score); e != nil {
			rows.Close()
			return nil, e
		}
		answers = append(answers, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := map[string]int{}
	if len(answers) == 0 {
		return out, nil
	}
	visible, e := s.npsVisibility(allow, views...)
	if e != nil {
		return nil, e
	}
	// Source callbacks may query this single-connection Store. Release rows first.
	for _, v := range answers {
		if visible(v.ent, v.opp, v.src) {
			out[v.ent] = v.score
		}
	}
	return out, nil
}

// Entity-only answers need an unambiguous visible customer relationship. Sources
// and projected entities may further narrow visibility through caller callbacks.
func (s *Store) npsVisibility(allow func(string) bool, views ...func(string) bool) (func(string, string, string) bool, error) {
	var deals []Deal
	var e error
	if allow != nil {
		deals, e = s.Deals()
	}
	if e != nil {
		return nil, e
	}
	visibleCustomers := map[string]bool{}
	hiddenCustomers := map[string]bool{}
	for _, d := range deals {
		cust := customerOf(d)
		if allow == nil || allow(d.ID) {
			visibleCustomers[cust] = true
		} else {
			hiddenCustomers[cust] = true
		}
	}
	return func(ent, opp, src string) bool {
		if opp != "" && allow != nil && !allow(opp) {
			return false
		}
		if opp == "" && allow != nil && (!visibleCustomers[ent] || hiddenCustomers[ent]) {
			return false
		}
		if len(views) > 0 && views[0] != nil && !strings.HasPrefix(ent, "opportunity:") && !views[0](ent) {
			return false
		}
		if src != "" && len(views) > 1 && views[1] != nil && !views[1](src) {
			return false
		}
		return true
	}, nil
}

type NPSGroup struct {
	Group      string  `json:"group"`
	Responses  int     `json:"responses"`
	Promoters  int     `json:"promoters"`
	Passives   int     `json:"passives"`
	Detractors int     `json:"detractors"`
	NPS        float64 `json:"nps" jsonschema:"% promoters - % detractors, -100..100"`
	Margin95   float64 `json:"margin_95" jsonschema:"Largest distance from observed NPS to the conservative bounded interval"`
	Lower95    float64 `json:"lower_95" jsonschema:"Conservative joint 95% lower bound from Bonferroni-adjusted Wilson intervals"`
	Upper95    float64 `json:"upper_95" jsonschema:"Conservative joint 95% upper bound from Bonferroni-adjusted Wilson intervals"`
}

func npsGroup(name string, scores []int) NPSGroup {
	g := NPSGroup{Group: name, Responses: len(scores), Lower95: -100, Upper95: 100, Margin95: 100}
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
	// Two 97.5% Wilson intervals give at least nominal joint 95% coverage
	// by Bonferroni; subtracting their endpoints bounds promoter minus detractor.
	bounds := func(rate float64) (float64, float64) {
		const z = 2.241402727604947
		den := 1 + z*z/n
		center := (rate + z*z/(2*n)) / den
		half := z * math.Sqrt(rate*(1-rate)/n+z*z/(4*n*n)) / den
		return math.Max(0, center-half), math.Min(1, center+half)
	}
	pl, pu := bounds(p)
	dl, du := bounds(d)
	g.Lower95 = round4(100 * (pl - du))
	g.Upper95 = round4(100 * (pu - dl))
	g.Margin95 = round4(math.Max(g.NPS-g.Lower95, g.Upper95-g.NPS))
	return g
}

// NPSReport groups the latest answer per customer in the window by product,
// owner, team-visible owner or month.
func (s *Store) NPSReport(allow func(string) bool, days int, groupBy string, views ...func(string) bool) (map[string]any, error) {
	if days <= 0 {
		days = 365
	}
	now := time.Now().UTC()
	since := now.AddDate(0, 0, -days).Format(time.RFC3339Nano)
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	visible, e := s.npsVisibility(allow, views...)
	if e != nil {
		return nil, e
	}
	rows, e := s.DB.Query("SELECT entity_id,opportunity_id,source_id,product,score,at FROM nps WHERE at>=? AND at<=? ORDER BY at,id", since, now.Format(time.RFC3339Nano))
	if e != nil {
		return nil, e
	}
	type ans struct {
		ent, opp, src, product, at string
		score                      int
	}
	answers := []ans{}
	for rows.Next() {
		var a ans
		if e = rows.Scan(&a.ent, &a.opp, &a.src, &a.product, &a.score, &a.at); e != nil {
			rows.Close()
			return nil, e
		}
		answers = append(answers, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	latest := map[string]ans{}
	for _, a := range answers {
		if visible(a.ent, a.opp, a.src) {
			latest[a.ent+"\x00"+a.product] = a
		}
	}
	owners := map[string]string{}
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
	return map[string]any{"overall": npsGroup("all", all), "groups": out, "window_days": days, "basis": "Latest answer per customer and product in the window. Bounds use Bonferroni-adjusted Wilson intervals for promoters and detractors; margin_95 is the largest distance to a bound. Small or unanimous groups retain uncertainty."}, nil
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
func (s *Store) SurveysDue(c Config, allow func(string) bool, now time.Time, views ...func(string) bool) ([]SurveyDue, error) {
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	visible, e := s.npsVisibility(allow, views...)
	if e != nil {
		return nil, e
	}
	last := map[string]time.Time{}
	rows, e := s.DB.Query("SELECT entity_id,opportunity_id,source_id,at FROM nps WHERE at<=? ORDER BY at,id", now.UTC().Format(time.RFC3339Nano))
	if e != nil {
		return nil, e
	}
	type answer struct {
		ent, opp, src string
		at            time.Time
	}
	answers := []answer{}
	for rows.Next() {
		var a answer
		var stamp string
		if e = rows.Scan(&a.ent, &a.opp, &a.src, &stamp); e != nil {
			rows.Close()
			return nil, e
		}
		if a.at, e = time.Parse(time.RFC3339Nano, stamp); e != nil {
			rows.Close()
			return nil, e
		}
		answers = append(answers, a)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	for _, a := range answers {
		if visible(a.ent, a.opp, a.src) {
			last[a.ent] = a.at
		}
	}
	seen := map[string]bool{}
	out := []SurveyDue{}
	for _, d := range deals {
		if categoryOf(d) != "won" || !visible(customerOf(d), d.ID, "") {
			continue
		}
		blocked, err := takenOver(s.DB, d.ID)
		if err != nil {
			return nil, err
		}
		if blocked {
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

// Validate every referenced record under the command transaction, including
// requests replayed after a handoff. A detractor cannot mutate hidden deals.
func validateNPSTarget(tx *sql.Tx, c Config, in NPSInput, access *commandAccess, now time.Time) error {
	if in.At != "" {
		at, e := time.Parse(time.RFC3339, in.At)
		if e != nil {
			return errors.New("at must be RFC3339")
		}
		if at.After(now) {
			return errors.New("NPS answer cannot be in the future")
		}
	}
	entity := in.EntityID
	visible := func(d Deal) bool { return access == nil || access.canSeeOwner == nil || access.canSeeOwner(d.Owner) }
	if in.OpportunityID != "" {
		d, e := dealFrom(tx, in.OpportunityID)
		if e != nil || !visible(d) {
			return ErrNotVisible
		}
		if entity != "" && entity != customerOf(d) {
			return errors.New("entity_id does not match opportunity customer")
		}
		entity = customerOf(d)
	}
	if entity == "" {
		return errors.New("entity_id or opportunity_id required")
	}
	if access != nil && c.View != nil && !strings.HasPrefix(entity, "opportunity:") {
		scan, e := ScanBrain(c)
		if e != nil {
			return e
		}
		found := false
		for _, x := range scan.Entities {
			if x.ID == entity {
				found = true
				break
			}
		}
		if !found {
			return ErrNotVisible
		}
	}
	rows, e := tx.Query("SELECT payload FROM deals")
	if e != nil {
		return e
	}
	hasVisible := false
	for rows.Next() {
		var raw []byte
		var d Deal
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return e
		}
		if e = json.Unmarshal(raw, &d); e != nil {
			rows.Close()
			return e
		}
		if customerOf(d) != entity {
			continue
		}
		if visible(d) {
			hasVisible = true
		}
		if in.Score <= 6 && (c.NPS.DetractorTakeover == nil || *c.NPS.DetractorTakeover) && categoryOf(d) == "open" && !visible(d) {
			rows.Close()
			return ErrNotVisible
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	if access != nil && in.OpportunityID == "" && !hasVisible {
		return ErrNotVisible
	}
	if in.SourceID != "" {
		src, e := sourceMetaFrom(tx, in.SourceID)
		if e != nil {
			return ErrNotVisible
		}
		if access != nil && access.canSeeSource != nil && !access.canSeeSource(src) {
			return ErrNotVisible
		}
		matches := false
		for _, id := range src.EntityIDs {
			if id == entity {
				matches = true
			}
		}
		if src.OpportunityID != "" {
			d, e := dealFrom(tx, src.OpportunityID)
			if e != nil || !visible(d) {
				return ErrNotVisible
			}
			if customerOf(d) != entity || (in.OpportunityID != "" && src.OpportunityID != in.OpportunityID) {
				return errors.New("source does not match NPS customer and opportunity")
			}
			matches = true
		}
		if !matches {
			return errors.New("source must link to the NPS customer or opportunity")
		}
	}
	return nil
}

func validateNPSReplay(tx *sql.Tx, raw []byte, access *commandAccess) error {
	if access == nil || access.canSeeOwner == nil {
		return nil
	}
	var cached struct {
		Takeovers []string `json:"takeover_opportunities"`
	}
	if e := json.Unmarshal(raw, &cached); e != nil {
		return e
	}
	for _, id := range cached.Takeovers {
		d, e := dealFrom(tx, id)
		if e != nil || !access.canSeeOwner(d.Owner) {
			return ErrNotVisible
		}
	}
	return nil
}

// NPSRecordVisible applies the same policy to event metadata as to report rows.
func (s *Store) NPSRecordVisible(id string, allow func(string) bool, views ...func(string) bool) (bool, error) {
	var ent, opp, src string
	if e := s.DB.QueryRow("SELECT entity_id,opportunity_id,source_id FROM nps WHERE id=?", id).Scan(&ent, &opp, &src); e != nil {
		return false, e
	}
	visible, e := s.npsVisibility(allow, views...)
	if e != nil {
		return false, e
	}
	return visible(ent, opp, src), nil
}
