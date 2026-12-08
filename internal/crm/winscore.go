package crm

// Win likelihood ("how hot is this lead"): starts from the historical conversion
// of the stage the deal is in, then adjusts with signals that, in this company's
// own closed deals, separated wins from losses. Transparent naive-Bayes style:
// every adjustment is a likelihood ratio shown with its sample.

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

type WinFactor struct {
	Signal  string  `json:"signal"`
	Present bool    `json:"present"`
	Ratio   float64 `json:"likelihood_ratio" jsonschema:">1 raises the chance, <1 lowers it"`
	Sample  string  `json:"sample"`
}
type WinScore struct {
	OpportunityID string      `json:"opportunity_id"`
	Title         string      `json:"title"`
	Owner         string      `json:"owner,omitempty"`
	Stage         string      `json:"stage"`
	Score         int         `json:"score" jsonschema:"Estimated chance of winning, 0..100"`
	Base          int         `json:"stage_base" jsonschema:"Historical win rate from this stage, 0..100"`
	Factors       []WinFactor `json:"factors"`
	Reasons       []string    `json:"reasons"`
}
type WinReport struct {
	Scores      []WinScore `json:"scores"`
	ClosedDeals int        `json:"closed_deals"`
	Brier       *float64   `json:"brier_in_sample,omitempty" jsonschema:"Mean squared error on closed deals (0 perfect, 0.25 coin flip); in-sample, optimistic"`
	Note        string     `json:"note"`
}

type dealSignals struct {
	engaged, theirKept, ourOverdue, decisionMaker, stalled bool
}

var signalNames = []string{"recent_positive_reply_or_meeting", "customer_kept_a_promise", "our_promise_overdue", "decision_maker_identified", "stalled_longer_than_won_deals"}

func (d dealSignals) vec() []bool {
	return []bool{d.engaged, d.theirKept, d.ourOverdue, d.decisionMaker, d.stalled}
}

type winData struct {
	actionsByDeal map[string][]Action
	resp          map[string]map[string]time.Time
	cms           map[string][]Commitment
	reviews       map[string][]Review
	stages        map[string][]stageStep
	medianDays    map[string]float64
}
type stageStep struct {
	stage, cat string
	at         time.Time
}

func (s *Store) loadWinData(allow func(string) bool, sourceAllowed, entityAllowed func(string) bool) (winData, error) {
	visibleSource := func(id string) bool { return id == "" || sourceAllowed == nil || sourceAllowed(id) }
	w := winData{actionsByDeal: map[string][]Action{}, resp: map[string]map[string]time.Time{}, cms: map[string][]Commitment{}, reviews: map[string][]Review{}, stages: map[string][]stageStep{}, medianDays: map[string]float64{}}
	acts, e := s.Actions()
	if e != nil {
		return w, e
	}
	for _, a := range acts {
		if allow != nil && !allow(a.Input.OpportunityID) {
			continue
		}
		w.actionsByDeal[a.Input.OpportunityID] = append(w.actionsByDeal[a.Input.OpportunityID], a)
	}
	rows, e := s.DB.Query("SELECT action_id,kind,at,source_id FROM responses")
	if e != nil {
		return w, e
	}
	type responseRow struct{ id, kind, at, sourceID string }
	responses := []responseRow{}
	for rows.Next() {
		var row responseRow
		if e = rows.Scan(&row.id, &row.kind, &row.at, &row.sourceID); e != nil {
			rows.Close()
			return w, e
		}
		responses = append(responses, row)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return w, e
	}
	for _, row := range responses {
		if !visibleSource(row.sourceID) {
			continue
		}
		t, _ := time.Parse(time.RFC3339Nano, row.at)
		if w.resp[row.id] == nil {
			w.resp[row.id] = map[string]time.Time{}
		}
		w.resp[row.id][row.kind] = t
	}
	cms, e := s.Commitments()
	if e != nil {
		return w, e
	}
	for _, c := range cms {
		if (allow != nil && !allow(c.OpportunityID)) || !visibleSource(c.SourceID) {
			continue
		}
		visible := true
		for _, ev := range c.Evidence {
			if (ev.Kind == "source" && !visibleSource(ev.ID)) || (ev.Kind == "opportunity" && allow != nil && !allow(ev.ID)) || (ev.Kind == "entity" && entityAllowed != nil && !entityAllowed(ev.ID)) {
				visible = false
				break
			}
		}
		if !visible {
			continue
		}
		w.cms[c.OpportunityID] = append(w.cms[c.OpportunityID], c)
	}
	rs, e := s.reviews(nil)
	if e != nil {
		return w, e
	}
	for _, r := range rs {
		if (allow != nil && !allow(r.OpportunityID)) || !visibleSource(r.SourceID) {
			continue
		}
		w.reviews[r.OpportunityID] = append(w.reviews[r.OpportunityID], r)
	}
	rows, e = s.DB.Query("SELECT deal_id,pipeline,to_stage,category,at FROM stage_history ORDER BY id")
	if e != nil {
		return w, e
	}
	for rows.Next() {
		var id, p, st, cat, at string
		if rows.Scan(&id, &p, &st, &cat, &at) == nil {
			t, _ := time.Parse(time.RFC3339Nano, at)
			w.stages[id] = append(w.stages[id], stageStep{p + "/" + st, cat, t})
		}
	}
	rows.Close()
	// Evaluate authorization after releasing the single database connection.
	for id := range w.stages {
		if allow != nil && !allow(id) {
			delete(w.stages, id)
		}
	}
	// Median days spent in each stage by deals that were eventually won.
	dwell := map[string][]float64{}
	for _, steps := range w.stages {
		if len(steps) == 0 || steps[len(steps)-1].cat != "won" {
			continue
		}
		for i := 0; i+1 < len(steps); i++ {
			dwell[steps[i].stage] = append(dwell[steps[i].stage], steps[i+1].at.Sub(steps[i].at).Hours()/24)
		}
	}
	for k, v := range dwell {
		if len(v) >= 3 {
			sort.Float64s(v)
			w.medianDays[k] = v[len(v)/2]
		}
	}
	return w, nil
}

// signals evaluates a deal as of ref (now for open deals, close time for closed).
func (w winData) signals(d Deal, ref time.Time) dealSignals {
	var sg dealSignals
	for _, a := range w.actionsByDeal[d.ID] {
		for k, t := range w.resp[a.ID] {
			if (k == "positive" || k == "meeting") && !t.After(ref) && ref.Sub(t) <= 14*24*time.Hour {
				sg.engaged = true
			}
		}
	}
	day := ref.Format("2006-01-02")
	for _, c := range w.cms[d.ID] {
		created, _ := time.Parse(time.RFC3339Nano, c.Created)
		if created.After(ref) {
			continue
		}
		fulfilled, _ := time.Parse(time.RFC3339Nano, c.FulfilledAt)
		doneBy := c.State == "fulfilled" && !fulfilled.After(ref)
		if c.Owner == "them" && doneBy {
			sg.theirKept = true
		}
		updated, _ := time.Parse(time.RFC3339Nano, c.Updated)
		cancelledBy := c.State == "cancelled" && !updated.After(ref)
		if c.Owner == "us" && c.Due != "" && c.Due < day && !doneBy && !cancelledBy {
			sg.ourOverdue = true
		}
	}
	for _, r := range w.reviews[d.ID] {
		at, _ := time.Parse(time.RFC3339Nano, r.At)
		if at.After(ref) {
			continue
		}
		for _, sc := range r.Scores {
			if sc.Criterion == "decision_maker_identified" && sc.Score == 2 {
				sg.decisionMaker = true
			}
		}
	}
	// The open stage the deal is in (or was in right before closing).
	steps := w.stages[d.ID]
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].at.After(ref) || steps[i].cat != "open" {
			continue
		}
		end := ref
		if i+1 < len(steps) && !steps[i+1].at.After(ref) {
			end = steps[i+1].at
		}
		if m, ok := w.medianDays[steps[i].stage]; ok && end.Sub(steps[i].at).Hours()/24 > 1.5*math.Max(m, 1) {
			sg.stalled = true
		}
		break
	}
	return sg
}

func lastOpenStage(steps []stageStep) string {
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].cat == "open" {
			return steps[i].stage
		}
	}
	return ""
}

func logit(p float64) float64 { return math.Log(p / (1 - p)) }
func sigmoid(x float64) float64 {
	return 1 / (1 + math.Exp(-x))
}

type closedDeal struct {
	id  string
	won bool
	sg  dealSignals
	st  string
	at  time.Time
}

type winLR struct {
	yes, no float64
	ok      bool
	sample  string
}

// winModel holds the trained pieces of a win-score computation so the same
// math can score open deals or backtest closed ones at a past point in time.
type winModel struct {
	ratios []winLR
	passed map[string][2]int
	total  int
	won    int
	min    int
}

func (m winModel) base(stage string) (float64, string) {
	if v, ok := m.passed[stage]; ok && v[0] >= m.min {
		return (float64(v[1]) + 1) / (float64(v[0]) + 2), fmt.Sprintf("%d of %d closed deals that reached this stage were won", v[1], v[0])
	}
	if m.total >= m.min {
		return (float64(m.won) + 1) / (float64(m.total) + 2), fmt.Sprintf("stage history too short; overall win rate %d of %d", m.won, m.total)
	}
	return 0.5, "not enough closed deals yet; neutral starting point"
}

func (m winModel) score(stage string, sg dealSignals) (float64, float64, []WinFactor, []string) {
	p0, why := m.base(stage)
	x := logit(math.Max(0.01, math.Min(0.99, p0)))
	factors := []WinFactor{}
	reasons := []string{why}
	for i, name := range signalNames {
		if !m.ratios[i].ok {
			continue
		}
		present := sg.vec()[i]
		ratio := m.ratios[i].no
		if present {
			ratio = m.ratios[i].yes
		}
		x += math.Log(ratio)
		factors = append(factors, WinFactor{Signal: name, Present: present, Ratio: round4(ratio), Sample: m.ratios[i].sample})
		if present && math.Abs(math.Log(ratio)) > 0.2 {
			dir := "raises"
			if ratio < 1 {
				dir = "lowers"
			}
			reasons = append(reasons, fmt.Sprintf("%s %s the chance (x%.1f)", name, dir, ratio))
		}
	}
	return sigmoid(x), p0, factors, reasons
}

func trainWinModel(cl []closedDeal, min int) winModel {
	m := winModel{passed: map[string][2]int{}, total: len(cl), min: min}
	m.ratios = make([]winLR, len(signalNames))
	for _, x := range cl {
		if x.won {
			m.won++
		}
	}
	nWon, nLost := m.won, m.total-m.won
	for i := range signalNames {
		var wy, ly int
		for _, x := range cl {
			if x.sg.vec()[i] {
				if x.won {
					wy++
				} else {
					ly++
				}
			}
		}
		if nWon < 5 || nLost < 5 || wy+ly < min/2 {
			continue
		}
		pwy := (float64(wy) + 1) / (float64(nWon) + 2)
		ply := (float64(ly) + 1) / (float64(nLost) + 2)
		clip := func(v float64) float64 { return math.Max(0.2, math.Min(5, v)) }
		m.ratios[i] = winLR{clip(pwy / ply), clip((1 - pwy) / (1 - ply)), true, fmt.Sprintf("present in %d of %d won and %d of %d lost deals", wy, nWon, ly, nLost)}
	}
	return m
}

// stageReachedBefore reports whether a closed deal passed through the given
// combined pipeline/stage before ref, using the earliest open step.
func stageReachedBefore(steps []stageStep, stage string, ref time.Time) bool {
	for _, st := range steps {
		if st.stage == stage && st.cat == "open" && !st.at.After(ref) {
			return true
		}
	}
	return false
}

func lastOpenStageBefore(steps []stageStep, ref time.Time) string {
	for i := len(steps) - 1; i >= 0; i-- {
		if steps[i].cat == "open" && !steps[i].at.After(ref) {
			return steps[i].stage
		}
	}
	return ""
}

// WinScores scores open opportunities (all visible ones, or one).
func (s *Store) WinScores(c Config, allow func(string) bool, only string, now time.Time, sourceAllowed ...func(string) bool) (WinReport, error) {
	r := WinReport{Scores: []WinScore{}}
	deals, e := s.Deals()
	if e != nil {
		return r, e
	}
	var canReadSource func(string) bool
	if len(sourceAllowed) > 0 {
		canReadSource = sourceAllowed[0]
	}
	var canReadEntity func(string) bool
	if len(sourceAllowed) > 1 {
		canReadEntity = sourceAllowed[1]
	}
	w, e := s.loadWinData(allow, canReadSource, canReadEntity)
	if e != nil {
		return r, e
	}
	cl := []closedDeal{}
	for _, d := range deals {
		cat := categoryOf(d)
		if cat == "open" || (allow != nil && !allow(d.ID)) {
			continue
		}
		steps := w.stages[d.ID]
		ref := s.wonAt(d)
		if cat == "lost" && len(steps) > 0 {
			ref = steps[len(steps)-1].at
		}
		cl = append(cl, closedDeal{id: d.ID, won: cat == "won", sg: w.signals(d, ref), st: lastOpenStage(steps), at: ref})
	}
	r.ClosedDeals = len(cl)
	min := c.Learning.min()
	if min > 10 {
		min = 10
	}
	model := trainWinModel(cl, min)
	// Stage base rate: of closed deals that passed through each stage, the share won.
	for id, steps := range w.stages {
		d, ok := findDeal(deals, id)
		if !ok || categoryOf(d) == "open" || (allow != nil && !allow(id)) {
			continue
		}
		seen := map[string]bool{}
		for _, st := range steps {
			if st.cat == "open" && !seen[st.stage] {
				seen[st.stage] = true
				v := model.passed[st.stage]
				v[0]++
				if categoryOf(d) == "won" {
					v[1]++
				}
				model.passed[st.stage] = v
			}
		}
	}
	// In-sample Brier score on closed deals.
	if model.total >= min {
		sum := 0.0
		for _, x := range cl {
			p, _, _, _ := model.score(x.st, x.sg)
			y := 0.0
			if x.won {
				y = 1
			}
			sum += (p - y) * (p - y)
		}
		b := round4(sum / float64(model.total))
		r.Brier = &b
	}
	for _, d := range deals {
		if categoryOf(d) != "open" || (allow != nil && !allow(d.ID)) || (only != "" && d.ID != only) {
			continue
		}
		stage := pipelineOf(d) + "/" + d.Stage
		p, p0, factors, reasons := model.score(stage, w.signals(d, now))
		r.Scores = append(r.Scores, WinScore{OpportunityID: d.ID, Title: d.Title, Owner: d.Owner, Stage: d.Stage, Score: int(math.Round(p * 100)), Base: int(math.Round(p0 * 100)), Factors: factors, Reasons: reasons})
	}
	sort.Slice(r.Scores, func(i, j int) bool { return r.Scores[i].Score > r.Scores[j].Score })
	if len(r.Scores) > 200 {
		r.Scores = r.Scores[:200]
	}
	r.Note = "Chance of winning estimated from this company's closed deals. Signals only count when both won and lost deals have samples. A ranking aid, not a promise; record replies, promises and reviews to sharpen it."
	return r, nil
}

// WinCalibration backtests the win-score: each closed deal is rescored as of
// daysBefore its close, using only deals that had already closed by then. The
// result shows whether the estimate actually discriminated wins from losses,
// unlike the in-sample Brier on WinScores.
func (s *Store) WinCalibration(c Config, allow func(string) bool, daysBefore int, now time.Time, sourceAllowed ...func(string) bool) (map[string]any, error) {
	if daysBefore <= 0 {
		daysBefore = 14
	}
	if daysBefore > 90 {
		return nil, errors.New("days_before_close max 90")
	}
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	var canReadSource func(string) bool
	if len(sourceAllowed) > 0 {
		canReadSource = sourceAllowed[0]
	}
	var canReadEntity func(string) bool
	if len(sourceAllowed) > 1 {
		canReadEntity = sourceAllowed[1]
	}
	w, e := s.loadWinData(allow, canReadSource, canReadEntity)
	if e != nil {
		return nil, e
	}
	min := c.Learning.min()
	if min > 10 {
		min = 10
	}
	closed := []closedDeal{}
	for _, d := range deals {
		cat := categoryOf(d)
		if cat == "open" || (allow != nil && !allow(d.ID)) {
			continue
		}
		steps := w.stages[d.ID]
		ref := s.wonAt(d)
		if cat == "lost" && len(steps) > 0 {
			ref = steps[len(steps)-1].at
		}
		closed = append(closed, closedDeal{id: d.ID, won: cat == "won", at: ref})
	}
	// Cap the backtest: models are rebuilt per deal, so bound the quadratic cost.
	if len(closed) > 500 {
		sort.Slice(closed, func(i, j int) bool { return closed[i].at.After(closed[j].at) })
		closed = closed[:500]
	}
	// Precompute each closed deal's signals at its own close and the stages it
	// passed through, so per-deal models only filter by time.
	type prior struct {
		sg       dealSignals
		stages   []string // combined pipeline/stage of open steps, in order
		firstAt  map[string]time.Time
	}
	priors := map[string]prior{}
	for _, d := range deals {
		cat := categoryOf(d)
		if cat == "open" || (allow != nil && !allow(d.ID)) {
			continue
		}
		steps := w.stages[d.ID]
		ref := s.wonAt(d)
		if cat == "lost" && len(steps) > 0 {
			ref = steps[len(steps)-1].at
		}
		p := prior{sg: w.signals(d, ref), firstAt: map[string]time.Time{}}
		for _, st := range steps {
			if st.cat != "open" {
				continue
			}
			p.stages = append(p.stages, st.stage)
			if _, seen := p.firstAt[st.stage]; !seen || st.at.Before(p.firstAt[st.stage]) {
				p.firstAt[st.stage] = st.at
			}
		}
		priors[d.ID] = p
	}
	type point struct {
		p float64
		y float64
	}
	points := []point{}
	skipped := 0
	for _, cd := range closed {
		d, ok := findDeal(deals, cd.id)
		if !ok {
			continue
		}
		ref := cd.at.AddDate(0, 0, -daysBefore)
		// Only deals already closed before ref may train this point.
		train := []closedDeal{}
		for _, td := range closed {
			if td.id == cd.id || !td.at.Before(ref) {
				continue
			}
			train = append(train, closedDeal{id: td.id, won: td.won, sg: priors[td.id].sg, at: td.at})
		}
		model := trainWinModel(train, min)
		// Rebuild stage pass-through restricted to ref.
		for _, td := range train {
			seen := map[string]bool{}
			for _, st := range priors[td.id].stages {
				if seen[st] || priors[td.id].firstAt[st].After(ref) {
					continue
				}
				seen[st] = true
				v := model.passed[st]
				v[0]++
				if td.won {
					v[1]++
				}
				model.passed[st] = v
			}
		}
		if model.total < min {
			skipped++
			continue
		}
		stage := lastOpenStageBefore(w.stages[cd.id], ref)
		if stage == "" {
			stage = pipelineOf(d) + "/" + d.Stage
		}
		p, _, _, _ := model.score(stage, w.signals(d, ref))
		y := 0.0
		if cd.won {
			y = 1
		}
		points = append(points, point{p: p, y: y})
	}
	out := map[string]any{
		"days_before_close": daysBefore,
		"closed_deals":      len(closed),
		"scored":            len(points),
		"skipped_min_sample": skipped,
	}
	if len(points) == 0 {
		out["note"] = "Not enough closed deals before each point in time to backtest; keep recording outcomes."
		return out, nil
	}
	sum := 0.0
	for _, pt := range points {
		sum += (pt.p - pt.y) * (pt.p - pt.y)
	}
	out["brier"] = round4(sum / float64(len(points)))
	buckets := []map[string]any{}
	for i := 0; i < 5; i++ {
		lo, hi := float64(i)*0.2, float64(i+1)*0.2
		n, sp, sy := 0, 0.0, 0.0
		for _, pt := range points {
			if pt.p >= lo && (pt.p < hi || i == 4 && pt.p <= hi) {
				n++
				sp += pt.p
				sy += pt.y
			}
		}
		if n > 0 {
			buckets = append(buckets, map[string]any{"predicted": fmt.Sprintf("%.0f-%.0f%%", lo*100, hi*100), "n": n, "mean_predicted": round4(sp / float64(n)), "observed_win_rate": round4(sy / float64(n))})
		}
	}
	out["reliability"] = buckets
	out["note"] = "Backtest: each closed deal rescored using only data available days_before_close before it closed. Calibration, not a guarantee; small samples are noisy."
	return out, nil
}

func findDeal(ds []Deal, id string) (Deal, bool) {
	for _, d := range ds {
		if d.ID == id {
			return d, true
		}
	}
	return Deal{}, false
}
