package crm

// Learning from what agents record: replies to messages, A/B experiments, the
// ideal customer profile and conversation quality against an internal benchmark.
// Every number comes with its sample size and a 95% interval; correlations are
// reported as associations, never as causes.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

type LearningPolicy struct {
	MinSample      int      `json:"min_sample,omitempty" jsonschema:"Smallest group reported as a finding (default 30)"`
	ICPAttributes  []string `json:"icp_attributes,omitempty" jsonschema:"Opportunity field keys or entity metadata keys used for ICP, e.g. segment, size, region, role"`
	Rubric         []string `json:"rubric,omitempty" jsonschema:"Conversation criteria scored 0..2 by the agent (default set if empty)"`
	OurSpeakers    []string `json:"our_speakers,omitempty" jsonschema:"Speaker names on the company side in transcripts (Name: text)"`
	MaxExperiments int      `json:"max_experiments,omitempty"`
}

var DefaultRubric = []string{"pain_identified", "decision_maker_identified", "budget_or_priority_discussed", "objections_handled", "value_tied_to_their_words", "next_step_with_date"}

// Attributes that must never drive targeting.
var protectedAttr = regexp.MustCompile(`(?i)race|raca|raça|ethnic|etnia|relig|health|saude|saúde|disab|defici|gender|genero|gênero|sexual|orienta|pregnan|gravid|politic|union|sindic|age\b|idade|nationality|nacionalidade|marital|civil`)

func validateLearning(p LearningPolicy) error {
	if p.MinSample < 0 || p.MinSample > 100000 || len(p.ICPAttributes) > 20 || len(p.Rubric) > 15 || len(p.OurSpeakers) > 20 {
		return errors.New("learning: min_sample 0..100000, up to 20 icp_attributes, 15 rubric criteria, 20 our_speakers")
	}
	for _, a := range p.ICPAttributes {
		if protectedAttr.MatchString(a) {
			return errors.New("learning.icp_attributes cannot use protected characteristics: " + a)
		}
	}
	for _, r := range p.Rubric {
		if !idPattern.MatchString(r) {
			return errors.New("rubric criteria are lowercase ids")
		}
	}
	return nil
}
func (p LearningPolicy) min() int {
	if p.MinSample == 0 {
		return 30
	}
	return p.MinSample
}
func (p LearningPolicy) rubric() []string {
	if len(p.Rubric) == 0 {
		return DefaultRubric
	}
	return p.Rubric
}

// Rate is a proportion with a Wilson 95% interval.
type Rate struct {
	N      int     `json:"n"`
	Hits   int     `json:"hits"`
	Rate   float64 `json:"rate"`
	Low95  float64 `json:"low_95"`
	High95 float64 `json:"high_95"`
}

func wilson(hits, n int) Rate {
	r := Rate{N: n, Hits: hits}
	if n == 0 {
		return r
	}
	z := 1.96
	p := float64(hits) / float64(n)
	den := 1 + z*z/float64(n)
	c := (p + z*z/(2*float64(n))) / den
	m := z * math.Sqrt(p*(1-p)/float64(n)+z*z/(4*float64(n)*float64(n))) / den
	r.Rate, r.Low95, r.High95 = round4(p), round4(math.Max(0, c-m)), round4(math.Min(1, c+m))
	return r
}
func round4(f float64) float64 { return math.Round(f*10000) / 10000 }

// twoProportionP returns the two-sided p-value for a difference in proportions.
func twoProportionP(a, b Rate) float64 {
	if a.N == 0 || b.N == 0 {
		return 1
	}
	p := float64(a.Hits+b.Hits) / float64(a.N+b.N)
	se := math.Sqrt(p * (1 - p) * (1/float64(a.N) + 1/float64(b.N)))
	if se == 0 {
		return 1
	}
	z := math.Abs(float64(a.Hits)/float64(a.N)-float64(b.Hits)/float64(b.N)) / se
	return math.Erfc(z / math.Sqrt2)
}

// ---------- Responses ----------

type ResponseInput struct {
	ActionID string `json:"action_id"`
	Kind     string `json:"kind" jsonschema:"reply, positive, meeting, negative, optout or bounce"`
	SourceID string `json:"source_id,omitempty" jsonschema:"Recorded message that shows the response"`
	At       string `json:"at,omitempty" jsonschema:"RFC3339 time of the response; default now"`
}

func recordResponse(tx *sql.Tx, actor string, in ResponseInput, now time.Time) (map[string]any, error) {
	switch in.Kind {
	case "reply", "positive", "meeting", "negative", "optout", "bounce":
	default:
		return nil, errors.New("kind must be reply, positive, meeting, negative, optout or bounce")
	}
	a, e := actionFrom(tx, in.ActionID)
	if e != nil {
		return nil, e
	}
	if len(a.Attempts) == 0 {
		return nil, errors.New("action was never dispatched")
	}
	at := now
	if in.At != "" {
		t, e := time.Parse(time.RFC3339, in.At)
		if e != nil {
			return nil, errors.New("at must be RFC3339")
		}
		at = t.UTC()
	}
	if at.After(now) {
		return nil, errors.New("response time cannot be in the future")
	}
	var firstDispatch time.Time
	for _, attempt := range a.Attempts {
		started, err := time.Parse(time.RFC3339Nano, attempt.Started)
		if err != nil {
			return nil, errors.New("action has an invalid dispatch timestamp")
		}
		if firstDispatch.IsZero() || started.Before(firstDispatch) {
			firstDispatch = started
		}
	}
	if at.Before(firstDispatch) {
		return nil, errors.New("response time cannot precede dispatch")
	}
	if in.SourceID != "" {
		if _, e = sourceFrom(tx, in.SourceID); e != nil {
			return nil, errors.New("source not found")
		}
	}
	key := recipientKey(a.Input.Recipient)
	kinds := []string{in.Kind}
	switch in.Kind { // a meeting implies a positive reply, a positive one implies a reply
	case "meeting":
		kinds = append(kinds, "positive", "reply")
	case "positive", "negative", "optout":
		kinds = append(kinds, "reply")
	}
	for _, k := range kinds {
		if _, e = tx.Exec("INSERT INTO responses(id,action_id,recipient_key,kind,source_id,actor,at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(action_id,kind) DO NOTHING", newID(), a.ID, key, k, in.SourceID, actor, at.Format(time.RFC3339Nano)); e != nil {
			return nil, e
		}
	}
	out := map[string]any{"recorded": kinds}
	if in.Kind == "optout" {
		r, e := recordOptOut(tx, actor, OptOutInput{Recipient: a.Input.Recipient, Reason: "replied asking to stop", SourceID: in.SourceID}, now)
		if e != nil {
			return nil, e
		}
		out["optout"] = r
	}
	return out, nil
}

type sent struct {
	a       Action
	at      time.Time
	outcome map[string]bool
}

func sentActions(s *Store, allow func(string) bool, since time.Time) ([]sent, error) {
	acts, e := s.Actions()
	if e != nil {
		return nil, e
	}
	resp := map[string]map[string]bool{}
	rows, e := s.DB.Query("SELECT action_id,kind FROM responses")
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var id, k string
		if e = rows.Scan(&id, &k); e != nil {
			rows.Close()
			return nil, e
		}
		if resp[id] == nil {
			resp[id] = map[string]bool{}
		}
		resp[id][k] = true
	}
	rows.Close()
	out := []sent{}
	for _, a := range acts {
		if allow != nil && !allow(a.Input.OpportunityID) {
			continue
		}
		var first time.Time
		ok := false
		for _, at := range a.Attempts {
			if at.Outcome == "failed" {
				continue
			}
			t, err := time.Parse(time.RFC3339Nano, at.Started)
			if err == nil && (!ok || t.Before(first)) {
				first, ok = t, true
			}
		}
		if !ok || first.Before(since) {
			continue
		}
		out = append(out, sent{a, first, resp[a.ID]})
	}
	return out, nil
}

// ---------- Message performance ----------

type GroupStat struct {
	Dimension string `json:"dimension"`
	Value     string `json:"value"`
	Replies   Rate   `json:"reply_rate"`
	Positive  Rate   `json:"positive_rate"`
	Meetings  Rate   `json:"meeting_rate"`
	Finding   string `json:"finding,omitempty" jsonschema:"leading or lagging when its 95% interval does not overlap the rest; empty otherwise"`
}

func dimValues(x sent) map[string]string {
	t := x.a.Input.Tags
	if t == nil {
		t = &MessageTags{}
	}
	seq := ""
	if t.Sequence > 0 {
		seq = fmt.Sprint(t.Sequence)
	}
	return map[string]string{"channel": x.a.Input.Channel, "hook": t.Hook, "cta": t.CTA, "personalization": t.Personalization, "segment": t.Segment, "sequence": seq, "weekday": x.at.Weekday().String(), "hour_utc": fmt.Sprintf("%02d", x.at.Hour())}
}

// MessageStats groups sent messages by tag and timing dimensions.
func (s *Store) MessageStats(c Config, allow func(string) bool, days int, segment string) ([]GroupStat, Rate, error) {
	xs, e := sentActions(s, allow, time.Now().UTC().AddDate(0, 0, -days))
	if e != nil {
		return nil, Rate{}, e
	}
	type acc struct{ n, r, p, m int }
	groups := map[[2]string]*acc{}
	total := acc{}
	for _, x := range xs {
		vals := dimValues(x)
		if segment != "" && vals["segment"] != segment {
			continue
		}
		total.n++
		hit := func(k string) int {
			if x.outcome[k] {
				return 1
			}
			return 0
		}
		total.r += hit("reply")
		for d, v := range vals {
			if v == "" {
				continue
			}
			k := [2]string{d, v}
			if groups[k] == nil {
				groups[k] = &acc{}
			}
			g := groups[k]
			g.n++
			g.r += hit("reply")
			g.p += hit("positive")
			g.m += hit("meeting")
		}
	}
	out := []GroupStat{}
	min := c.Learning.min()
	for k, g := range groups {
		if g.n < min {
			continue
		}
		st := GroupStat{Dimension: k[0], Value: k[1], Replies: wilson(g.r, g.n), Positive: wilson(g.p, g.n), Meetings: wilson(g.m, g.n)}
		rest := wilson(total.r-g.r, total.n-g.n)
		if rest.N >= min {
			if st.Replies.Low95 > rest.High95 {
				st.Finding = "leading"
			} else if st.Replies.High95 < rest.Low95 {
				st.Finding = "lagging"
			}
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dimension != out[j].Dimension {
			return out[i].Dimension < out[j].Dimension
		}
		return out[i].Replies.Rate > out[j].Replies.Rate
	})
	return out, wilson(total.r, total.n), nil
}

// ---------- Experiments ----------

type ExperimentInput struct {
	Name       string   `json:"name"`
	Hypothesis string   `json:"hypothesis"`
	Variants   []string `json:"variants" jsonschema:"2..4 variant names; the first is the control"`
	Metric     string   `json:"metric" jsonschema:"reply, positive or meeting"`
	Segment    string   `json:"segment,omitempty"`
	MaxSample  int      `json:"max_sample_per_variant,omitempty" jsonschema:"Stop collecting after this many sends per variant (default 500)"`
}
type Experiment struct {
	ID      string          `json:"id"`
	Input   ExperimentInput `json:"definition"`
	State   string          `json:"state" jsonschema:"running, decided or stopped"`
	Winner  string          `json:"winner,omitempty"`
	Actor   string          `json:"actor"`
	Created string          `json:"created_at"`
	Decided string          `json:"decided_at,omitempty"`
}

func createExperiment(tx *sql.Tx, c Config, actor string, in ExperimentInput, now time.Time) (Experiment, error) {
	var x Experiment
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 || len(in.Hypothesis) > 1000 || len(in.Variants) < 2 || len(in.Variants) > 4 {
		return x, errors.New("name (max 200), hypothesis (max 1000) and 2..4 variants required")
	}
	seen := map[string]bool{}
	for _, v := range in.Variants {
		if !idPattern.MatchString(v) || seen[v] {
			return x, errors.New("variants are distinct lowercase ids")
		}
		seen[v] = true
	}
	if in.Metric != "reply" && in.Metric != "positive" && in.Metric != "meeting" {
		return x, errors.New("metric must be reply, positive or meeting")
	}
	if in.MaxSample == 0 {
		in.MaxSample = 500
	}
	if in.MaxSample < c.Learning.min() || in.MaxSample > 100000 {
		return x, fmt.Errorf("max_sample_per_variant %d..100000", c.Learning.min())
	}
	var running int
	tx.QueryRow("SELECT count(*) FROM experiments WHERE state='running'").Scan(&running)
	limit := c.Learning.MaxExperiments
	if limit == 0 {
		limit = 10
	}
	if running >= limit {
		return x, errors.New("too many running experiments; decide or stop one first")
	}
	x = Experiment{ID: newID(), Input: in, State: "running", Actor: actor, Created: now.Format(time.RFC3339Nano)}
	raw, _ := json.Marshal(x)
	_, e := tx.Exec("INSERT INTO experiments(id,payload,state) VALUES(?,?,?)", x.ID, raw, x.State)
	return x, e
}

func experimentFrom(q snapshotQuery, id string) (Experiment, error) {
	var raw []byte
	var x Experiment
	if e := q.QueryRow("SELECT payload FROM experiments WHERE id=?", id).Scan(&raw); e != nil {
		return x, errors.New("experiment not found")
	}
	return x, json.Unmarshal(raw, &x)
}

type AssignInput struct {
	ExperimentID string `json:"experiment_id"`
	Recipient    string `json:"recipient"`
}

// assignVariant is random but sticky: the same recipient always gets the same
// variant, and the agent cannot choose it.
func assignVariant(tx *sql.Tx, in AssignInput) (map[string]any, error) {
	x, e := experimentFrom(tx, in.ExperimentID)
	if e != nil {
		return nil, e
	}
	if x.State != "running" {
		return nil, errors.New("experiment is " + x.State)
	}
	key := recipientKey(in.Recipient)
	var v string
	if tx.QueryRow("SELECT variant FROM experiment_assignments WHERE experiment_id=? AND contact_key=?", x.ID, key).Scan(&v) != nil {
		h := digest(x.ID + "\x00" + key)
		var n uint64
		fmt.Sscanf(h[:12], "%x", &n)
		v = x.Input.Variants[n%uint64(len(x.Input.Variants))]
		if _, e = tx.Exec("INSERT INTO experiment_assignments(experiment_id,contact_key,variant) VALUES(?,?,?)", x.ID, key, v); e != nil {
			return nil, e
		}
	}
	return map[string]any{"experiment_id": x.ID, "variant": v, "tags": MessageTags{ExperimentID: x.ID, Variant: v, Segment: x.Input.Segment}, "instruction": "Write the message for this variant and pass these tags in plan."}, nil
}

type VariantStat struct {
	Variant string  `json:"variant"`
	Rate    Rate    `json:"rate"`
	PValue  float64 `json:"p_value_vs_control,omitempty"`
}
type ExperimentResult struct {
	Experiment Experiment    `json:"experiment"`
	Variants   []VariantStat `json:"variants"`
	Decision   string        `json:"decision" jsonschema:"collecting, winner, no_difference"`
	Note       string        `json:"note"`
}

func (s *Store) ExperimentResults(c Config, allow func(string) bool, id string) ([]ExperimentResult, error) {
	rows, e := s.DB.Query("SELECT payload FROM experiments ORDER BY rowid DESC")
	if e != nil {
		return nil, e
	}
	exps := []Experiment{}
	for rows.Next() {
		var raw []byte
		var x Experiment
		if e = rows.Scan(&raw); e != nil {
			rows.Close()
			return nil, e
		}
		if json.Unmarshal(raw, &x) == nil && (id == "" || x.ID == id) {
			exps = append(exps, x)
		}
	}
	rows.Close()
	xs, e := sentActions(s, allow, time.Time{})
	if e != nil {
		return nil, e
	}
	out := []ExperimentResult{}
	min := c.Learning.min()
	for _, x := range exps {
		counts := map[string][2]int{}
		for _, m := range xs {
			t := m.a.Input.Tags
			if t == nil || t.ExperimentID != x.ID {
				continue
			}
			v := counts[t.Variant]
			v[0]++
			if m.outcome[x.Input.Metric] {
				v[1]++
			}
			counts[t.Variant] = v
		}
		r := ExperimentResult{Experiment: x, Decision: "collecting"}
		control := wilson(counts[x.Input.Variants[0]][1], counts[x.Input.Variants[0]][0])
		ready, full := true, true
		best := 0
		for i, v := range x.Input.Variants {
			st := VariantStat{Variant: v, Rate: wilson(counts[v][1], counts[v][0])}
			if st.Rate.N < min {
				ready = false
			}
			if st.Rate.N < x.Input.MaxSample {
				full = false
			}
			if i > 0 {
				st.PValue = twoProportionP(st.Rate, control)

			}
			r.Variants = append(r.Variants, st)
			if float64(st.Rate.Hits)/float64(max(st.Rate.N, 1)) > float64(r.Variants[best].Rate.Hits)/float64(max(r.Variants[best].Rate.N, 1)) {
				best = i
			}
		}
		// A winner must outperform every other variant, not merely differ from
		// control. Correct for all pairwise comparisons, including selection.
		comparisons := len(r.Variants) * (len(r.Variants) - 1) / 2
		alpha := 0.05 / float64(comparisons)
		winner := r.Variants[best]
		winsAll, worstP := true, 0.0
		for i, candidate := range r.Variants {
			if i == best {
				continue
			}
			p := twoProportionP(winner.Rate, candidate.Rate)
			worstP = math.Max(worstP, p)
			if winner.Rate.Hits*candidate.Rate.N <= candidate.Rate.Hits*winner.Rate.N || p >= alpha {
				winsAll = false
			}
		}
		switch {
		case !ready:
			r.Note = fmt.Sprintf("Need at least %d sends per variant before deciding.", min)
		case winsAll:
			r.Decision = "winner"
			r.Experiment.Winner = winner.Variant
			r.Note = fmt.Sprintf("%s outperforms every other variant on %s (largest pairwise p=%.4f < %.4f, Bonferroni corrected). Association within this experiment's audience.", winner.Variant, x.Input.Metric, worstP, alpha)
		case full:
			r.Decision = "no_difference"
			r.Note = "Max sample reached without a unique winner over every alternative; pairwise differences may still exist. Keep the simpler variant."
		default:
			r.Note = fmt.Sprintf("No variant significantly outperforms every alternative (largest p for the leading variant=%.4f, needs < %.4f).", worstP, alpha)
		}
		out = append(out, r)
	}
	return out, nil
}

func decideExperiment(tx *sql.Tx, id, winner string, stop bool, now time.Time) (Experiment, error) {
	x, e := experimentFrom(tx, id)
	if e != nil {
		return x, e
	}
	if x.State != "running" {
		return x, errors.New("experiment is " + x.State)
	}
	if stop {
		x.State = "stopped"
	} else {
		ok := false
		for _, v := range x.Input.Variants {
			if v == winner {
				ok = true
			}
		}
		if !ok {
			return x, errors.New("winner must be one of the variants")
		}
		x.State, x.Winner = "decided", winner
	}
	x.Decided = now.Format(time.RFC3339Nano)
	raw, _ := json.Marshal(x)
	_, e = tx.Exec("UPDATE experiments SET payload=?,state=? WHERE id=?", raw, x.State, x.ID)
	return x, e
}

// ---------- Ideal customer profile ----------

type Segment struct {
	Attribute string  `json:"attribute"`
	Value     string  `json:"value"`
	WinRate   Rate    `json:"win_rate"`
	Lift      float64 `json:"lift" jsonschema:"win rate / overall win rate"`
	Kind      string  `json:"kind" jsonschema:"icp (better than average with confidence), anti_icp (worse) or neutral"`
}
type ICPReport struct {
	Overall     Rate      `json:"overall_win_rate"`
	Segments    []Segment `json:"segments"`
	ICP         []Segment `json:"icp"`
	AntiICP     []Segment `json:"anti_icp"`
	SearchHints []string  `json:"search_hints" jsonschema:"Attribute filters to find look-alikes with your own tools (Apollo, Clay)"`
	Attributes  []string  `json:"attributes"`
	Note        string    `json:"note"`
}

func attrValues(c Config, d Deal, ents map[string]Entity) map[string]string {
	out := map[string]string{}
	for _, a := range c.Learning.ICPAttributes {
		if v := str(d.Fields[a]); v != "" {
			out[a] = strings.ToLower(v)
			continue
		}
		for _, id := range append([]string{d.EntityID}, d.ContactIDs...) {
			if x, ok := ents[id]; ok {
				if v := str(x.Metadata[a]); v != "" {
					out[a] = strings.ToLower(v)
					break
				}
			}
		}
	}
	return out
}

func entityMap(c Config) map[string]Entity {
	out := map[string]Entity{}
	if scan, e := ScanBrain(c); e == nil {
		for _, x := range scan.Entities {
			out[x.ID] = x
		}
	}
	return out
}

func (s *Store) ICP(c Config, allow func(string) bool) (ICPReport, error) {
	r := ICPReport{Segments: []Segment{}, ICP: []Segment{}, AntiICP: []Segment{}, SearchHints: []string{}, Attributes: c.Learning.ICPAttributes}
	if len(c.Learning.ICPAttributes) == 0 {
		r.Note = "Configure learning.icp_attributes (e.g. segment, size, region, role) and record them on opportunities or entities."
		return r, nil
	}
	deals, e := s.Deals()
	if e != nil {
		return r, e
	}
	ents := entityMap(c)
	type acc struct{ n, won int }
	groups := map[[2]string]*acc{}
	total := acc{}
	for _, d := range deals {
		if allow != nil && !allow(d.ID) {
			continue
		}
		cat := categoryOf(d)
		if cat == "open" {
			continue
		}
		total.n++
		w := 0
		if cat == "won" {
			total.won++
			w = 1
		}
		for a, v := range attrValues(c, d, ents) {
			k := [2]string{a, v}
			if groups[k] == nil {
				groups[k] = &acc{}
			}
			groups[k].n++
			groups[k].won += w
		}
	}
	r.Overall = wilson(total.won, total.n)
	min := c.Learning.min()
	for k, g := range groups {
		if g.n < min {
			continue
		}
		seg := Segment{Attribute: k[0], Value: k[1], WinRate: wilson(g.won, g.n), Kind: "neutral"}
		if r.Overall.Rate > 0 {
			seg.Lift = round4(seg.WinRate.Rate / r.Overall.Rate)
		}
		rest := wilson(total.won-g.won, total.n-g.n)
		if rest.N >= min && seg.WinRate.Low95 > rest.High95 {
			seg.Kind = "icp"
			r.ICP = append(r.ICP, seg)
			r.SearchHints = append(r.SearchHints, k[0]+" = "+k[1])
		} else if rest.N >= min && seg.WinRate.High95 < rest.Low95 {
			seg.Kind = "anti_icp"
			r.AntiICP = append(r.AntiICP, seg)
		}
		r.Segments = append(r.Segments, seg)
	}
	sort.Slice(r.Segments, func(i, j int) bool { return r.Segments[i].Lift > r.Segments[j].Lift })
	sort.Slice(r.ICP, func(i, j int) bool { return r.ICP[i].Lift > r.ICP[j].Lift })
	r.Note = fmt.Sprintf("Closed opportunities only (n=%d). Segments under %d closed deals are not reported. Associations, not causes.", total.n, min)
	return r, nil
}

type FitScore struct {
	Score   int      `json:"score" jsonschema:"0..100; 50 means average"`
	Reasons []string `json:"reasons"`
	Known   int      `json:"attributes_with_evidence"`
}

// Fit scores a lead or opportunity against the ICP with explained reasons.
func (s *Store) Fit(c Config, allow func(string) bool, attrs map[string]string, opportunityID string) (FitScore, error) {
	f := FitScore{Score: 50, Reasons: []string{}}
	if opportunityID != "" {
		d, e := dealFrom(s.DB, opportunityID)
		if e != nil {
			return f, errors.New("opportunity not found")
		}
		attrs = attrValues(c, d, entityMap(c))
	}
	icp, e := s.ICP(c, allow)
	if e != nil {
		return f, e
	}
	if icp.Overall.Hits == 0 {
		f.Reasons = append(f.Reasons, "No won opportunities in the comparison data; score is neutral.")
		return f, nil
	}
	logSum := 0.0
	for _, seg := range icp.Segments {
		if v, ok := attrs[seg.Attribute]; ok && strings.EqualFold(v, seg.Value) {
			// Jeffreys smoothing keeps zero-win evidence finite instead of
			// discarding precisely the strongest observed negative evidence.
			segmentRate := (float64(seg.WinRate.Hits) + 0.5) / (float64(seg.WinRate.N) + 1)
			overallRate := (float64(icp.Overall.Hits) + 0.5) / (float64(icp.Overall.N) + 1)
			logSum += math.Log(segmentRate / overallRate)
			f.Known++
			f.Reasons = append(f.Reasons, fmt.Sprintf("%s=%s wins %.0f%% vs %.0f%% overall (n=%d)", seg.Attribute, seg.Value, seg.WinRate.Rate*100, icp.Overall.Rate*100, seg.WinRate.N))
		}
	}
	if f.Known == 0 {
		f.Reasons = append(f.Reasons, "No attribute with enough closed deals to compare; score is neutral.")
		return f, nil
	}
	f.Score = int(math.Round(100 / (1 + math.Exp(-logSum))))
	return f, nil
}

// ---------- Conversations ----------

type ConversationMetrics struct {
	Turns           int            `json:"turns"`
	WordsBySpeaker  map[string]int `json:"words_by_speaker,omitempty"`
	OurTalkShare    *float64       `json:"our_talk_share,omitempty" jsonschema:"Share of words spoken by our side (needs learning.our_speakers)"`
	OurQuestions    int            `json:"our_questions"`
	TheirQuestions  int            `json:"their_questions"`
	NextStepPhrases int            `json:"next_step_phrases" jsonschema:"Heuristic count of next-step or date phrases"`
	Basis           string         `json:"basis"`
}

var speakerLine = regexp.MustCompile(`^\s*(?:\[[^\]]{1,20}\]\s*)?([^:\n]{1,40}):\s*(.+)$`)
var nextStep = regexp.MustCompile(`(?i)next step|próximo passo|proximo passo|follow[- ]?up|agend|marcar|reuni[aã]o|segunda|terça|terca|quarta|quinta|sexta|monday|tuesday|wednesday|thursday|friday|amanhã|amanha|tomorrow|\b\d{1,2}/\d{1,2}\b|\b\d{4}-\d{2}-\d{2}\b`)

func conversationMetrics(c Config, body string) ConversationMetrics {
	m := ConversationMetrics{WordsBySpeaker: map[string]int{}, Basis: "deterministic text heuristics on the recorded source; no model involved"}
	ours := map[string]bool{}
	for _, n := range c.Learning.OurSpeakers {
		ours[strings.ToLower(strings.TrimSpace(n))] = true
	}
	ourWords, total := 0, 0
	for _, line := range strings.Split(body, "\n") {
		g := speakerLine.FindStringSubmatch(line)
		if g == nil {
			continue
		}
		who, text := strings.TrimSpace(g[1]), g[2]
		w := len(strings.Fields(text))
		m.Turns++
		m.WordsBySpeaker[who] += w
		total += w
		q := strings.Count(text, "?")
		if ours[strings.ToLower(who)] {
			ourWords += w
			m.OurQuestions += q
		} else {
			m.TheirQuestions += q
		}
		m.NextStepPhrases += len(nextStep.FindAllString(text, -1))
	}
	if len(ours) > 0 && total > 0 {
		v := round4(float64(ourWords) / float64(total))
		m.OurTalkShare = &v
	}
	if len(m.WordsBySpeaker) > 30 {
		m.WordsBySpeaker = nil
	}
	return m
}

type CriterionScore struct {
	Criterion string     `json:"criterion"`
	Score     int        `json:"score" jsonschema:"0 absent, 1 partial, 2 clear"`
	Evidence  []Evidence `json:"evidence,omitempty" jsonschema:"Exact quotes from the source; required for scores above 0"`
}
type ReviewInput struct {
	SourceID      string           `json:"source_id"`
	OpportunityID string           `json:"opportunity_id,omitempty" jsonschema:"Defaults to the source's opportunity"`
	Scores        []CriterionScore `json:"scores"`
	Summary       string           `json:"summary,omitempty"`
	Followed      string           `json:"followed,omitempty" jsonschema:"applied, partial, not_applied or unknown: whether the rep applied this review's coaching on the next contact; re-save the review to update"`
	FollowedNote  string           `json:"followed_note,omitempty" jsonschema:"What happened when the suggestion was (not) applied; max 500 characters"`
}
type Review struct {
	ID            string              `json:"id"`
	SourceID      string              `json:"source_id"`
	OpportunityID string              `json:"opportunity_id"`
	Scores        []CriterionScore    `json:"scores"`
	Metrics       ConversationMetrics `json:"metrics"`
	Summary       string              `json:"summary,omitempty"`
	Followed      string              `json:"followed,omitempty" jsonschema:"applied, partial, not_applied or unknown"`
	FollowedNote  string              `json:"followed_note,omitempty"`
	Actor         string              `json:"actor"`
	At            string              `json:"at"`
	Status        string              `json:"epistemic_status"`
}

func saveReview(tx *sql.Tx, c Config, actor string, in ReviewInput, now time.Time) (Review, error) {
	var r Review
	src, e := sourceFrom(tx, in.SourceID)
	if e != nil {
		return r, errors.New("source not found")
	}
	var body string
	if e = tx.QueryRow("SELECT body FROM sources WHERE id=?", in.SourceID).Scan(&body); e != nil {
		return r, e
	}
	opp := firstNonEmptyS(in.OpportunityID, src.OpportunityID)
	if opp == "" {
		return r, errors.New("link the review to an opportunity (opportunity_id) so it can be benchmarked")
	}
	if _, e = dealFrom(tx, opp); e != nil {
		return r, errors.New("opportunity not found")
	}
	if len(in.Summary) > 2000 || len(in.Scores) == 0 {
		return r, errors.New("scores required; summary max 2000")
	}
	switch in.Followed {
	case "", "applied", "partial", "not_applied", "unknown":
	default:
		return r, errors.New("followed must be applied, partial, not_applied or unknown")
	}
	if len(in.FollowedNote) > 500 {
		return r, errors.New("followed_note max 500 characters")
	}
	allowed := map[string]bool{}
	for _, k := range c.Learning.rubric() {
		allowed[k] = true
	}
	seen := map[string]bool{}
	for _, sc := range in.Scores {
		if !allowed[sc.Criterion] || seen[sc.Criterion] || sc.Score < 0 || sc.Score > 2 || len(sc.Evidence) > 4 {
			return r, errors.New("each rubric criterion once, score 0..2, up to 4 quotes; criteria: " + strings.Join(c.Learning.rubric(), ", "))
		}
		seen[sc.Criterion] = true
		if sc.Score > 0 && len(sc.Evidence) == 0 {
			return r, fmt.Errorf("%w: %s scored above 0 needs a quote", ErrEvidence, sc.Criterion)
		}
		for _, ev := range sc.Evidence {
			if ev.Kind != "source" || ev.ID != src.ID || ev.Revision != src.Revision || strings.TrimSpace(ev.Quote) == "" || !strings.Contains(body, ev.Quote) {
				return r, ErrEvidence
			}
		}
	}
	id := newID()
	err := tx.QueryRow("SELECT id FROM conversation_reviews WHERE source_id=?", src.ID).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	r = Review{ID: id, SourceID: src.ID, OpportunityID: opp, Scores: in.Scores, Metrics: conversationMetrics(c, body), Summary: in.Summary, Followed: in.Followed, FollowedNote: in.FollowedNote, Actor: actor, At: now.Format(time.RFC3339Nano), Status: "agent_assessment; quotes_checked; about the conversation, not the person"}
	raw, _ := json.Marshal(r)
	_, e = tx.Exec("INSERT INTO conversation_reviews(id,source_id,opportunity_id,payload) VALUES(?,?,?,?) ON CONFLICT(source_id) DO UPDATE SET opportunity_id=excluded.opportunity_id,payload=excluded.payload", r.ID, r.SourceID, r.OpportunityID, raw)
	return r, e
}

func (s *Store) reviews(allow func(string) bool, sourceVisible ...func(Source) bool) ([]Review, error) {
	// Load metadata in the same query: never load transcript bodies, and omit
	// reviews whose source has been removed. Source visibility is independent
	// of the opportunity's ownership boundary.
	rows, e := s.DB.Query("SELECT r.id,r.source_id,r.payload,s.payload FROM conversation_reviews r JOIN sources s ON s.id=r.source_id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Review{}
	for rows.Next() {
		var id, sourceID string
		var raw, sourceRaw []byte
		var r Review
		var source Source
		if e = rows.Scan(&id, &sourceID, &raw, &sourceRaw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &r); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(sourceRaw, &source); e != nil {
			return nil, e
		}
		if r.ID != id || r.SourceID != sourceID || source.ID != sourceID {
			return nil, errors.New("review/source identity mismatch")
		}
		if allow != nil && (!allow(r.OpportunityID) || source.OpportunityID != "" && !allow(source.OpportunityID)) {
			continue
		}
		visible := true
		for _, canSee := range sourceVisible {
			if canSee != nil && !canSee(source) {
				visible = false
				break
			}
		}
		if visible {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

type CriterionBenchmark struct {
	Criterion string `json:"criterion"`
	Won       Rate   `json:"won_met" jsonschema:"Share of conversations in won deals scoring 2"`
	Lost      Rate   `json:"lost_met"`
	Separates bool   `json:"separates_won_from_lost" jsonschema:"Intervals do not overlap"`
}
type Benchmark struct {
	Criteria []CriterionBenchmark `json:"criteria"`
	Note     string               `json:"note"`
}

func (s *Store) ConversationBenchmark(c Config, allow func(string) bool, sourceVisible ...func(Source) bool) (Benchmark, error) {
	b := Benchmark{Criteria: []CriterionBenchmark{}}
	rs, e := s.reviews(allow, sourceVisible...)
	if e != nil {
		return b, e
	}
	cats := map[string]string{}
	deals, err := s.Deals()
	if err != nil {
		return b, err
	}
	for _, d := range deals {
		cats[d.ID] = categoryOf(d)
	}
	nWon, nLost := 0, 0
	for _, crit := range c.Learning.rubric() {
		var won, lost [2]int
		for _, r := range rs {
			score := 0
			for _, sc := range r.Scores {
				if sc.Criterion == crit {
					score = sc.Score
				}
			}
			switch cats[r.OpportunityID] {
			case "won":
				won[0]++
				if score == 2 {
					won[1]++
				}
			case "lost":
				lost[0]++
				if score == 2 {
					lost[1]++
				}
			}
		}
		nWon, nLost = won[0], lost[0]
		cb := CriterionBenchmark{Criterion: crit, Won: wilson(won[1], won[0]), Lost: wilson(lost[1], lost[0])}
		cb.Separates = cb.Won.N >= 5 && cb.Lost.N >= 5 && (cb.Won.Low95 > cb.Lost.High95 || cb.Won.High95 < cb.Lost.Low95)
		b.Criteria = append(b.Criteria, cb)
	}
	b.Note = fmt.Sprintf("Reviewed conversations in closed deals: %d won, %d lost. Associations, not causes.", nWon, nLost)
	return b, nil
}

type CoachingGap struct {
	Criterion string  `json:"criterion"`
	Score     int     `json:"score"`
	Benchmark string  `json:"benchmark"`
	Suggest   string  `json:"suggestion"`
	Weight    float64 `json:"won_minus_lost" jsonschema:"How much more often won-deal conversations meet this criterion"`
}

var coachText = map[string]string{
	"pain_identified":              "Ask what happens if nothing changes and quote their answer back.",
	"decision_maker_identified":    "Ask who else decides and how they decided last time.",
	"budget_or_priority_discussed": "Ask where this sits among their priorities this quarter.",
	"objections_handled":           "Name the concern you heard and ask what would resolve it.",
	"value_tied_to_their_words":    "Restate the value using their own words from the call.",
	"next_step_with_date":          "End with one concrete next step and a date both sides confirm.",
}

// Coach compares one reviewed conversation with the won-deal benchmark.
func (s *Store) Coach(c Config, allow func(string) bool, sourceID string, sourceVisible ...func(Source) bool) (map[string]any, error) {
	rs, e := s.reviews(allow, sourceVisible...)
	if e != nil {
		return nil, e
	}
	var mine *Review
	for i := range rs {
		if rs[i].SourceID == sourceID {
			mine = &rs[i]
		}
	}
	if mine == nil {
		return nil, errors.New("no review for this source; save one with op=review first")
	}
	b, e := s.ConversationBenchmark(c, allow, sourceVisible...)
	if e != nil {
		return nil, e
	}
	gaps := []CoachingGap{}
	for _, cb := range b.Criteria {
		score := 0
		for _, sc := range mine.Scores {
			if sc.Criterion == cb.Criterion {
				score = sc.Score
			}
		}
		if score < 2 && cb.Won.N > 0 && cb.Won.Rate > 0 && cb.Won.Rate >= cb.Lost.Rate {
			gaps = append(gaps, CoachingGap{Weight: cb.Won.Rate - cb.Lost.Rate, Criterion: cb.Criterion, Score: score, Benchmark: fmt.Sprintf("%.0f%% of won-deal conversations score 2 (n=%d) vs %.0f%% in lost (n=%d)", cb.Won.Rate*100, cb.Won.N, cb.Lost.Rate*100, cb.Lost.N), Suggest: coachText[cb.Criterion]})
		}
	}
	// Gaps that most separate won from lost deals come first.
	sort.SliceStable(gaps, func(i, j int) bool {
		if gaps[i].Weight != gaps[j].Weight {
			return gaps[i].Weight > gaps[j].Weight
		}
		return gaps[i].Score < gaps[j].Score
	})
	return map[string]any{"review": mine, "gaps": gaps, "benchmark_note": b.Note, "use": "Coach the next contact on this opportunity; never rate the person."}, nil
}

// ---------- Weekly learning report ----------

func (s *Store) WeeklyLearning(c Config, allow func(string) bool, now time.Time, sourceVisible ...func(Source) bool) (map[string]any, error) {
	week := func(from, to time.Time) (Rate, Rate, error) {
		xs, e := sentActions(s, allow, from)
		if e != nil {
			return Rate{}, Rate{}, e
		}
		var n, r, m int
		for _, x := range xs {
			if !x.at.Before(to) {
				continue
			}
			n++
			if x.outcome["reply"] {
				r++
			}
			if x.outcome["meeting"] {
				m++
			}
		}
		return wilson(r, n), wilson(m, n), nil
	}
	thisR, thisM, e := week(now.AddDate(0, 0, -7), now)
	if e != nil {
		return nil, e
	}
	prevR, prevM, e := week(now.AddDate(0, 0, -14), now.AddDate(0, 0, -7))
	if e != nil {
		return nil, e
	}
	stats, _, e := s.MessageStats(c, allow, 90, "")
	if e != nil {
		return nil, e
	}
	leading, lagging := []GroupStat{}, []GroupStat{}
	for _, g := range stats {
		if g.Finding == "leading" {
			leading = append(leading, g)
		} else if g.Finding == "lagging" {
			lagging = append(lagging, g)
		}
	}
	exps, e := s.ExperimentResults(c, allow, "")
	if e != nil {
		return nil, e
	}
	icp, e := s.ICP(c, allow)
	if e != nil {
		return nil, e
	}
	bench, e := s.ConversationBenchmark(c, allow, sourceVisible...)
	if e != nil {
		return nil, e
	}
	separating := []CriterionBenchmark{}
	for _, cb := range bench.Criteria {
		if cb.Separates {
			separating = append(separating, cb)
		}
	}
	followThrough := map[string]int{"applied": 0, "partial": 0, "not_applied": 0, "unknown": 0}
	rs, e := s.reviews(allow, sourceVisible...)
	if e != nil {
		return nil, e
	}
	cats := map[string]string{}
	if deals, derr := s.Deals(); derr == nil {
		for _, d := range deals {
			cats[d.ID] = categoryOf(d)
		}
	}
	followedWon, followedLost := 0, 0
	for _, r := range rs {
		if r.Followed == "" {
			followThrough["unknown"]++
			continue
		}
		followThrough[r.Followed]++
		if r.Followed == "applied" || r.Followed == "partial" {
			switch cats[r.OpportunityID] {
			case "won":
				followedWon++
			case "lost":
				followedLost++
			}
		}
	}
	return map[string]any{
		"week":                 map[string]any{"reply_rate": thisR, "meeting_rate": thisM},
		"previous_week":        map[string]any{"reply_rate": prevR, "meeting_rate": prevM},
		"keep_doing":           leading,
		"stop_doing":           lagging,
		"experiments":          exps,
		"icp":                  icp.ICP,
		"anti_icp":             icp.AntiICP,
		"conversation_drivers": separating,
		"coaching_follow_through": map[string]any{
			"reviews_by_followed": followThrough,
			"applied_or_partial_on_won": followedWon,
			"applied_or_partial_on_lost": followedLost,
			"note": "Whether reps applied coaching, recorded via review op=review fields followed/followed_note; outcomes are the linked deal's stage. Associations, not causes.",
		},
		"playbook_update":      "Propose playbook changes only from items above; log the evidence in the playbook changelog and change one variable at a time.",
		"basis":                fmt.Sprintf("Findings need %d+ samples and non-overlapping 95%% intervals. Associations, not causes.", c.Learning.min()),
		"as_of":                now.Format(time.RFC3339),
	}, nil
}

type DecideInput struct {
	ExperimentID string `json:"experiment_id"`
	Winner       string `json:"winner,omitempty"`
	Stop         bool   `json:"stop,omitempty" jsonschema:"Stop without a winner"`
}

func sqrt(f float64) float64              { return math.Sqrt(f) }
func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
