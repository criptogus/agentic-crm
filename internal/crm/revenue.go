package crm

// Revenue: line items priced from the catalog, versioned quotes with discount
// approval, a weighted forecast with commit categories, quotas, weekly
// snapshots and forecast accuracy. The agent renders and sends quotes with its
// own tools; the CRM keeps the numbers, the approvals and the receipts.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"
)

// revenueArithmetic computes exact minor units and rejects unrepresentable results.
type revenueArithmetic struct{ err error }

func (a *revenueArithmetic) value(n *big.Int) int64 {
	if !n.IsInt64() {
		a.err = errors.New("revenue amount exceeds int64 range")
		return 0
	}
	return n.Int64()
}
func (a *revenueArithmetic) add(x, y int64) int64 {
	return a.value(new(big.Int).Add(big.NewInt(x), big.NewInt(y)))
}
func (a *revenueArithmetic) ratio(x, multiplier, divisor int64) int64 {
	n := new(big.Int).Mul(big.NewInt(x), big.NewInt(multiplier))
	return a.value(n.Quo(n, big.NewInt(divisor)))
}

type LineItem struct {
	Product     string `json:"product" jsonschema:"Product ID from the catalog"`
	Quantity    int64  `json:"quantity,omitempty" jsonschema:"Default 1"`
	UnitPrice   *int64 `json:"unit_price_minor,omitempty" jsonschema:"Default: the catalog price"`
	DiscountBps int64  `json:"discount_bps,omitempty" jsonschema:"Discount in basis points (1500 = 15%)"`
	Total       int64  `json:"total_minor,omitempty" jsonschema:"Computed; ignored on input"`
}

type Quota struct {
	Owner    string `json:"owner,omitempty" jsonschema:"Agent or person ID; empty = whole team"`
	Month    string `json:"month" jsonschema:"YYYY-MM"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount_minor"`
}

type RevenuePolicy struct {
	MaxDiscountBps *int64  `json:"max_discount_bps,omitempty" jsonschema:"Quotes with a larger discount need approval (default 1500 = 15%)"`
	QuoteValidDays int     `json:"quote_valid_days,omitempty" jsonschema:"Default validity of a quote (default 30)"`
	Quotas         []Quota `json:"quotas,omitempty"`
}

func (p RevenuePolicy) maxDiscount() int64 {
	if p.MaxDiscountBps == nil {
		return 1500
	}
	return *p.MaxDiscountBps
}

var forecastCategories = map[string]bool{"": true, "pipeline": true, "best_case": true, "commit": true, "omitted": true}

func validateRevenueFields(d Deal) error {
	if d.CloseDate != "" {
		if _, e := time.Parse("2006-01-02", d.CloseDate); e != nil {
			return errors.New("close_date must be YYYY-MM-DD")
		}
	}
	if !forecastCategories[d.ForecastCategory] {
		return errors.New("forecast_category must be pipeline, best_case, commit or omitted")
	}
	return nil
}

// priceLineItems fills prices and totals; when items exist they set the amount
// and the product list of the opportunity.
func (c Config) priceLineItems(d *Deal) error {
	if len(d.LineItems) == 0 {
		return nil
	}
	if len(d.LineItems) > 50 {
		return errors.New("at most 50 line items")
	}
	var sum int64
	var arithmetic revenueArithmetic
	ids, seen := []string{}, map[string]bool{}
	for i := range d.LineItems {
		it := &d.LineItems[i]
		p, ok := c.product(it.Product)
		if !ok {
			return fmt.Errorf("unknown product %q; see config.json products", it.Product)
		}
		if p.Currency != "" && d.Currency != "" && p.Currency != d.Currency {
			return fmt.Errorf("product %s is priced in %s but the opportunity is in %s", p.ID, p.Currency, d.Currency)
		}
		if it.Quantity == 0 {
			it.Quantity = 1
		}
		if it.Quantity < 0 || it.Quantity > 1_000_000 || it.DiscountBps < 0 || it.DiscountBps > 10000 {
			return errors.New("quantity 1..1000000 and discount_bps 0..10000")
		}
		unit := p.PriceMin
		if it.UnitPrice != nil {
			if *it.UnitPrice < 0 {
				return errors.New("unit_price_minor must not be negative")
			}
			unit = *it.UnitPrice
		} else {
			it.UnitPrice = &unit
		}
		if unit < 0 {
			return errors.New("unit_price_minor must not be negative")
		}
		gross := new(big.Int).Mul(big.NewInt(it.Quantity), big.NewInt(unit))
		gross.Mul(gross, big.NewInt(10000-it.DiscountBps))
		it.Total = arithmetic.value(gross.Quo(gross, big.NewInt(10000)))
		sum = arithmetic.add(sum, it.Total)
		if arithmetic.err != nil {
			return arithmetic.err
		}
		if !seen[it.Product] {
			seen[it.Product] = true
			ids = append(ids, it.Product)
		}
	}
	d.Amount, d.Products = sum, ids
	return nil
}

// monthlyRecurring returns the monthly recurring value of a deal's subscription items.
func (c Config) monthlyRecurring(d Deal) (int64, error) {
	var arithmetic revenueArithmetic
	var m int64
	for _, it := range d.LineItems {
		if p, ok := c.product(it.Product); ok && p.Recurring {
			if p.Interval == "year" {
				m = arithmetic.add(m, it.Total/12)
			} else {
				m = arithmetic.add(m, it.Total)
			}
		}
	}
	return m, arithmetic.err
}

func maxDiscountOf(items []LineItem) int64 {
	var m int64
	for _, it := range items {
		if it.DiscountBps > m {
			m = it.DiscountBps
		}
	}
	return m
}

// ---------- Quotes ----------

type Quote struct {
	ID            string     `json:"id"`
	OpportunityID string     `json:"opportunity_id"`
	Version       int        `json:"version"`
	Currency      string     `json:"currency"`
	Items         []LineItem `json:"items"`
	Total         int64      `json:"total_minor"`
	Monthly       int64      `json:"monthly_recurring_minor,omitempty"`
	MaxDiscount   int64      `json:"max_discount_bps"`
	Terms         string     `json:"terms,omitempty"`
	ValidUntil    string     `json:"valid_until"`
	State         string     `json:"state" jsonschema:"awaiting_approval, approved, rejected, sent, accepted, declined, expired"`
	PayloadHash   string     `json:"payload_hash"`
	CreatedBy     string     `json:"created_by"`
	ApprovedBy    string     `json:"approved_by,omitempty"`
	ApprovalNote  string     `json:"approval_note,omitempty"`
	ReceiptRef    string     `json:"receipt_ref,omitempty"`
	SourceID      string     `json:"source_id,omitempty"`
	CreatedAt     string     `json:"created_at"`
	UpdatedAt     string     `json:"updated_at"`
}

type QuoteInput struct {
	OpportunityID string `json:"opportunity_id"`
	Terms         string `json:"terms,omitempty" jsonschema:"Payment and delivery conditions, up to 4000 characters"`
	ValidDays     int    `json:"valid_days,omitempty"`
}

type QuoteApprovalInput struct {
	QuoteID     string `json:"quote_id"`
	PayloadHash string `json:"payload_hash"`
	Decision    string `json:"decision" jsonschema:"approve or reject"`
	Note        string `json:"note" jsonschema:"The human's confirmation, as recorded in chat"`
}

type QuoteUpdateInput struct {
	QuoteID    string `json:"quote_id"`
	Status     string `json:"status" jsonschema:"sent, accepted, declined or expired"`
	ReceiptRef string `json:"receipt_ref,omitempty" jsonschema:"Message or signature receipt from your channel"`
	SourceID   string `json:"source_id,omitempty" jsonschema:"Recorded message where the customer accepted or declined"`
}

func quoteHash(q Quote) string {
	b, _ := json.Marshal(struct {
		O, C, T string
		I       []LineItem
		V       string
	}{q.OpportunityID, q.Currency, q.Terms, q.Items, q.ValidUntil})
	return digest("quote\x00" + string(b))
}

func quoteFrom(q snapshotQuery, id string) (Quote, error) {
	var raw []byte
	var out Quote
	if e := q.QueryRow("SELECT payload FROM quotes WHERE id=?", id).Scan(&raw); e != nil {
		return out, errors.New("quote not found")
	}
	return out, json.Unmarshal(raw, &out)
}

func putQuote(tx *sql.Tx, q Quote, fresh bool) error {
	b, _ := json.Marshal(q)
	if fresh {
		_, e := tx.Exec("INSERT INTO quotes(id,opportunity_id,version,state,payload) VALUES(?,?,?,?,?)", q.ID, q.OpportunityID, q.Version, q.State, b)
		return e
	}
	_, e := tx.Exec("UPDATE quotes SET state=?,payload=? WHERE id=?", q.State, b, q.ID)
	return e
}

func saveQuote(tx *sql.Tx, c Config, actor string, in QuoteInput, now time.Time) (Quote, error) {
	if len(in.Terms) > 4000 || in.ValidDays < 0 || in.ValidDays > 365 {
		return Quote{}, errors.New("terms max 4000 characters; valid_days 0..365")
	}
	d, e := dealFrom(tx, in.OpportunityID)
	if e != nil {
		return Quote{}, errors.New("opportunity not found")
	}
	if len(d.LineItems) == 0 {
		return Quote{}, errors.New("add line_items to the opportunity before quoting")
	}
	if categoryOf(d) != "open" {
		return Quote{}, errors.New("only open opportunities can be quoted")
	}
	if blockedOpportunity(tx, d.ID) {
		return Quote{}, ErrTakeover
	}
	var n int
	tx.QueryRow("SELECT count(*) FROM quotes WHERE opportunity_id=?", d.ID).Scan(&n)
	days := in.ValidDays
	if days == 0 {
		days = c.Revenue.QuoteValidDays
	}
	if days <= 0 {
		days = 30
	}
	monthly, err := c.monthlyRecurring(d)
	if err != nil {
		return Quote{}, err
	}
	q := Quote{ID: newID(), OpportunityID: d.ID, Version: n + 1, Currency: d.Currency, Items: d.LineItems, Total: d.Amount,
		Monthly: monthly, MaxDiscount: maxDiscountOf(d.LineItems), Terms: in.Terms,
		ValidUntil: now.AddDate(0, 0, days).Format("2006-01-02"), CreatedBy: actor,
		CreatedAt: now.Format(time.RFC3339Nano), UpdatedAt: now.Format(time.RFC3339Nano)}
	q.State = "approved"
	if q.MaxDiscount > c.Revenue.maxDiscount() {
		q.State = "awaiting_approval"
	}
	q.PayloadHash = quoteHash(q)
	// Older open versions are superseded.
	if _, e = tx.Exec("UPDATE quotes SET state='superseded',payload=json_set(payload,'$.state','superseded') WHERE opportunity_id=? AND state IN ('awaiting_approval','approved')", d.ID); e != nil {
		return q, e
	}
	return q, putQuote(tx, q, true)
}

func approveQuote(tx *sql.Tx, c Config, actor string, in QuoteApprovalInput, now time.Time) (Quote, error) {
	q, e := quoteFrom(tx, in.QuoteID)
	if e != nil {
		return q, e
	}
	if q.State != "awaiting_approval" {
		return q, errors.New("quote is not awaiting approval")
	}
	if in.PayloadHash != q.PayloadHash {
		return q, errors.New("payload_hash does not match this quote version")
	}
	if strings.TrimSpace(in.Note) == "" || len(in.Note) > 1000 {
		return q, errors.New("note required: record the human's confirmation (max 1000)")
	}
	if c.Execution.RequireSeparateApprover && actor == q.CreatedBy {
		return q, ErrOwnership
	}
	switch in.Decision {
	case "approve":
		q.State = "approved"
	case "reject":
		q.State = "rejected"
	default:
		return q, errors.New("decision must be approve or reject")
	}
	q.ApprovedBy, q.ApprovalNote, q.UpdatedAt = actor, in.Note, now.Format(time.RFC3339Nano)
	return q, putQuote(tx, q, false)
}

func updateQuote(tx *sql.Tx, in QuoteUpdateInput, now time.Time) (Quote, error) {
	q, e := quoteFrom(tx, in.QuoteID)
	if e != nil {
		return q, e
	}
	if len(in.ReceiptRef) > 500 {
		return q, errors.New("receipt_ref max 500")
	}
	if in.SourceID != "" {
		if _, e := sourceFrom(tx, in.SourceID); e != nil {
			return q, errors.New("source not found")
		}
	}
	expired := now.Format("2006-01-02") > q.ValidUntil
	switch in.Status {
	case "sent":
		if q.State != "approved" {
			return q, errors.New("only an approved quote can be sent")
		}
		if expired {
			return q, errors.New("quote expired; create a new version")
		}
		if blockedOpportunity(tx, q.OpportunityID) {
			return q, ErrTakeover
		}
	case "accepted", "declined":
		if q.State != "sent" {
			return q, errors.New("record status sent before the customer's answer")
		}
		if in.Status == "accepted" && expired {
			return q, errors.New("quote expired before acceptance; create a new version")
		}
		if strings.TrimSpace(in.ReceiptRef) == "" && in.SourceID == "" {
			return q, errors.New("receipt_ref or source_id required as proof of the customer's answer")
		}
	case "expired":
		if q.State != "sent" && q.State != "approved" {
			return q, errors.New("only approved or sent quotes can expire")
		}
	default:
		return q, errors.New("status must be sent, accepted, declined or expired")
	}
	q.State, q.UpdatedAt = in.Status, now.Format(time.RFC3339Nano)
	if in.ReceiptRef != "" {
		q.ReceiptRef = in.ReceiptRef
	}
	if in.SourceID != "" {
		q.SourceID = in.SourceID
	}
	// Keep the agent report independent. Never reuse a prior send receipt.
	if in.Status == "accepted" || in.Status == "declined" {
		outcome := "accepted"
		if in.Status == "declined" {
			outcome = "rejected"
		}
		if _, err := tx.Exec("INSERT INTO decision_answers(decision_id,outcome,at) SELECT decision_id,?,? FROM decision_context WHERE quote_id=?", outcome, q.UpdatedAt, q.ID); err != nil {
			return q, err
		}
	}
	return q, putQuote(tx, q, false)
}

func (s *Store) Quotes(allow func(string) bool, opportunityID string) ([]Quote, error) {
	rows, e := s.DB.Query("SELECT payload FROM quotes WHERE (?='' OR opportunity_id=?) ORDER BY opportunity_id,version", opportunityID, opportunityID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Quote{}
	for rows.Next() {
		var raw []byte
		var q Quote
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &q) != nil || (allow != nil && !allow(q.OpportunityID)) {
			continue
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// ---------- Forecast ----------

type ForecastBucket struct {
	Month       string `json:"month" jsonschema:"YYYY-MM of the expected close date"`
	Currency    string `json:"currency"`
	Open        int    `json:"open_opportunities"`
	Pipeline    int64  `json:"pipeline_minor"`
	Weighted    int64  `json:"weighted_minor" jsonschema:"Sum of amount x chance of winning"`
	BestCase    int64  `json:"best_case_minor" jsonschema:"best_case + commit"`
	Commit      int64  `json:"commit_minor"`
	Won         int64  `json:"won_minor" jsonschema:"Closed-won in this month"`
	Quota       int64  `json:"quota_minor,omitempty"`
	Attainment  *int   `json:"attainment_pct,omitempty"`
	Gap         int64  `json:"gap_minor,omitempty" jsonschema:"Quota minus won"`
	CoverageX10 *int   `json:"coverage_x10,omitempty" jsonschema:"Open pipeline / gap, times 10 (30 = 3.0x)"`
}

type ForecastRisk struct {
	OpportunityID string `json:"opportunity_id"`
	Title         string `json:"title"`
	Owner         string `json:"owner,omitempty"`
	Amount        int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	Reason        string `json:"reason"`
}

type ForecastLine struct {
	OpportunityID string `json:"opportunity_id"`
	Title         string `json:"title"`
	Owner         string `json:"owner,omitempty"`
	Month         string `json:"month"`
	Amount        int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	Chance        int    `json:"chance"`
	Category      string `json:"forecast_category"`
}

type Forecast struct {
	Months        []ForecastBucket            `json:"months"`
	ByOwner       map[string][]ForecastBucket `json:"by_owner"`
	Unscheduled   []ForecastLine              `json:"unscheduled" jsonschema:"Open opportunities with an amount but no close_date"`
	Risks         []ForecastRisk              `json:"risks"`
	Recurring     map[string]int64            `json:"monthly_recurring_won_minor" jsonschema:"Current monthly recurring revenue from won subscription items, per currency"`
	Opportunities []ForecastLine              `json:"opportunities"`
	Basis         string                      `json:"basis"`
}

func month(t time.Time) string { return t.Format("2006-01") }

// Forecast covers the current month and the next months-1 months.
func (s *Store) Forecast(c Config, allow func(string) bool, months int, owner string, now time.Time, visibility ...func(string) bool) (Forecast, error) {
	if months <= 0 {
		months = 3
	}
	if months > 12 {
		return Forecast{}, errors.New("months 1..12")
	}
	var arithmetic revenueArithmetic
	f := Forecast{ByOwner: map[string][]ForecastBucket{}, Unscheduled: []ForecastLine{}, Risks: []ForecastRisk{}, Recurring: map[string]int64{}, Opportunities: []ForecastLine{},
		Basis: "Weighted uses crm_learning win_score chances. Overdue close dates count in the current month. Amounts are never summed across currencies."}
	deals, e := s.Deals()
	if e != nil {
		return f, e
	}
	scores, e := s.WinScores(c, allow, "", now, visibility...)
	if e != nil {
		return f, e
	}
	chance := map[string]int{}
	for _, w := range scores.Scores {
		chance[w.OpportunityID] = w.Score
	}
	pushes := map[string]int{}
	rows, e := s.DB.Query("SELECT deal_id,count(*) FROM close_date_changes GROUP BY deal_id")
	if e != nil {
		return f, e
	}
	for rows.Next() {
		var id string
		var n int
		if rows.Scan(&id, &n) == nil {
			pushes[id] = n
		}
	}
	rows.Close()
	window := map[string]bool{}
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	order := []string{}
	for i := 0; i < months; i++ {
		m := month(first.AddDate(0, i, 0))
		window[m] = true
		order = append(order, m)
	}
	type key struct{ owner, month, cur string }
	acc := map[key]*ForecastBucket{}
	get := func(o, m, cur string) *ForecastBucket {
		k := key{o, m, cur}
		if acc[k] == nil {
			acc[k] = &ForecastBucket{Month: m, Currency: cur}
		}
		return acc[k]
	}
	today := now.Format("2006-01-02")
	ownersOf := func(o string) []string {
		if o == "" {
			return []string{""}
		}
		return []string{"", o}
	}
	for _, d := range deals {
		if (allow != nil && !allow(d.ID)) || (owner != "" && d.Owner != owner) {
			continue
		}
		cat := categoryOf(d)
		if cat == "won" {
			m, err := c.monthlyRecurring(d)
			if err != nil {
				return Forecast{}, err
			}
			if m > 0 {
				f.Recurring[d.Currency] = arithmetic.add(f.Recurring[d.Currency], m)
			}
			wm := month(s.wonAt(d))
			if window[wm] {
				for _, o := range ownersOf(d.Owner) {
					b := get(o, wm, d.Currency)
					b.Won = arithmetic.add(b.Won, d.Amount)
				}
			}
			continue
		}
		if cat != "open" || d.Amount <= 0 || d.ForecastCategory == "omitted" {
			continue
		}
		p := 50
		if v, ok := chance[d.ID]; ok {
			p = v
		}
		fc := firstNonEmptyString(d.ForecastCategory, "pipeline")
		line := ForecastLine{d.ID, d.Title, d.Owner, "", d.Amount, d.Currency, p, fc}
		risk := func(r string) {
			f.Risks = append(f.Risks, ForecastRisk{d.ID, d.Title, d.Owner, d.Amount, d.Currency, r})
		}
		if d.CloseDate == "" {
			f.Unscheduled = append(f.Unscheduled, line)
			risk("no close_date: the opportunity is invisible to the monthly forecast")
			continue
		}
		m := d.CloseDate[:7]
		if d.CloseDate < today {
			m = month(now)
			risk("close_date " + d.CloseDate + " already passed; confirm or move it")
		}
		if pushes[d.ID] >= 2 {
			risk(fmt.Sprintf("close_date pushed %d times", pushes[d.ID]))
		}
		if fc == "commit" && p < 40 {
			risk(fmt.Sprintf("marked commit but estimated chance is %d%%", p))
		}
		if !window[m] {
			continue
		}
		line.Month = m
		f.Opportunities = append(f.Opportunities, line)
		for _, o := range ownersOf(d.Owner) {
			b := get(o, m, d.Currency)
			b.Open++
			b.Pipeline = arithmetic.add(b.Pipeline, d.Amount)
			b.Weighted = arithmetic.add(b.Weighted, arithmetic.ratio(d.Amount, int64(p), 100))
			if fc == "commit" {
				b.Commit = arithmetic.add(b.Commit, d.Amount)
				b.BestCase = arithmetic.add(b.BestCase, d.Amount)
			} else if fc == "best_case" {
				b.BestCase = arithmetic.add(b.BestCase, d.Amount)
			}
		}
	}
	visibleOwners := map[string]bool{}
	if allow != nil {
		for _, d := range deals {
			if allow(d.ID) {
				visibleOwners[d.Owner] = true
			}
		}
	}
	for _, q := range c.Revenue.Quotas {
		// Workspace targets are not comparable to a partial pipeline, and another
		// owner's quota must not create a row outside the caller's visibility.
		if allow != nil && (q.Owner == "" || !visibleOwners[q.Owner]) {
			continue
		}
		if window[q.Month] && (owner == "" || q.Owner == owner || q.Owner == "") {
			b := get(q.Owner, q.Month, q.Currency)
			b.Quota = arithmetic.add(b.Quota, q.Amount)
		}
	}
	finish := func(o string) []ForecastBucket {
		out := []ForecastBucket{}
		for k, b := range acc {
			if k.owner != o {
				continue
			}
			if b.Quota > 0 {
				pct := int(arithmetic.ratio(b.Won, 100, b.Quota))
				b.Attainment = &pct
				if b.Gap = b.Quota - b.Won; b.Gap > 0 {
					cov := int(arithmetic.ratio(b.Pipeline, 10, b.Gap))
					b.CoverageX10 = &cov
				} else {
					b.Gap = 0
				}
			}
			out = append(out, *b)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Month != out[j].Month {
				return out[i].Month < out[j].Month
			}
			return out[i].Currency < out[j].Currency
		})
		return out
	}
	f.Months = finish("")
	owners := map[string]bool{}
	for k := range acc {
		if k.owner != "" {
			owners[k.owner] = true
		}
	}
	for o := range owners {
		f.ByOwner[o] = finish(o)
	}
	_ = order
	sort.Slice(f.Opportunities, func(i, j int) bool {
		left := new(big.Int).Mul(big.NewInt(f.Opportunities[i].Amount), big.NewInt(int64(f.Opportunities[i].Chance)))
		right := new(big.Int).Mul(big.NewInt(f.Opportunities[j].Amount), big.NewInt(int64(f.Opportunities[j].Chance)))
		return left.Cmp(right) > 0
	})
	sort.Slice(f.Risks, func(i, j int) bool { return f.Risks[i].Amount > f.Risks[j].Amount })
	if arithmetic.err != nil {
		return Forecast{}, arithmetic.err
	}
	return f, nil
}

func firstNonEmptyString(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}

type SnapshotInput struct {
	Months int `json:"months,omitempty" jsonschema:"Months ahead to freeze (default 3)"`
}

// snapshotForecast freezes the team and per-owner numbers once per ISO week.
func snapshotForecast(tx *sql.Tx, f Forecast, now time.Time) (map[string]any, error) {
	y, w := now.ISOWeek()
	week := fmt.Sprintf("%d-W%02d", y, w)
	n := 0
	put := func(owner string, bs []ForecastBucket) error {
		for _, b := range bs {
			r, e := tx.Exec("INSERT OR IGNORE INTO forecast_snapshots(week,month,owner,currency,pipeline,weighted,best_case,commit_amount,at) VALUES(?,?,?,?,?,?,?,?,?)",
				week, b.Month, owner, b.Currency, b.Pipeline, b.Weighted, b.BestCase, b.Commit, now.Format(time.RFC3339Nano))
			if e != nil {
				return e
			}
			k, _ := r.RowsAffected()
			n += int(k)
		}
		return nil
	}
	if e := put("", f.Months); e != nil {
		return nil, e
	}
	for o, bs := range f.ByOwner {
		if e := put(o, bs); e != nil {
			return nil, e
		}
	}
	return map[string]any{"week": week, "rows_saved": n, "note": "One snapshot per ISO week; later calls in the same week keep the first."}, nil
}

type AccuracyRow struct {
	Month          string `json:"month"`
	Owner          string `json:"owner,omitempty"`
	Currency       string `json:"currency"`
	Week           string `json:"snapshot_week" jsonschema:"Earliest snapshot for this month"`
	Commit         int64  `json:"commit_minor"`
	Weighted       int64  `json:"weighted_minor"`
	Won            int64  `json:"won_minor"`
	CommitErrPct   *int   `json:"commit_error_pct,omitempty" jsonschema:"(commit - won) / won"`
	WeightedErrPct *int   `json:"weighted_error_pct,omitempty"`
}

// ForecastAccuracy compares the first snapshot of each finished month with what was won.
func (s *Store) ForecastAccuracy(allow func(string) bool, now time.Time) ([]AccuracyRow, error) {
	// Historical aggregates lack membership and cannot be projected after handoffs.
	if allow != nil {
		return nil, errors.New("forecast accuracy requires all-opportunity visibility")
	}
	var arithmetic revenueArithmetic
	rows, e := s.DB.Query("SELECT week,month,owner,currency,weighted,commit_amount FROM forecast_snapshots WHERE month<? ORDER BY week", month(now))
	if e != nil {
		return nil, e
	}
	type k struct{ m, o, c string }
	firstSnap := map[k]AccuracyRow{}
	for rows.Next() {
		var r AccuracyRow
		if rows.Scan(&r.Week, &r.Month, &r.Owner, &r.Currency, &r.Weighted, &r.Commit) != nil {
			continue
		}
		if _, ok := firstSnap[k{r.Month, r.Owner, r.Currency}]; !ok {
			firstSnap[k{r.Month, r.Owner, r.Currency}] = r
		}
	}
	rows.Close()
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	won := map[k]int64{}
	for _, d := range deals {
		if categoryOf(d) != "won" {
			continue
		}
		m := month(s.wonAt(d))
		teamKey := k{m, "", d.Currency}
		won[teamKey] = arithmetic.add(won[teamKey], d.Amount)
		if d.Owner != "" {
			ownerKey := k{m, d.Owner, d.Currency}
			won[ownerKey] = arithmetic.add(won[ownerKey], d.Amount)
		}
	}
	out := []AccuracyRow{}
	for key, r := range firstSnap {

		r.Won = won[key]
		if r.Won > 0 {
			c := int(arithmetic.ratio(arithmetic.add(r.Commit, -r.Won), 100, r.Won))
			w := int(arithmetic.ratio(arithmetic.add(r.Weighted, -r.Won), 100, r.Won))
			r.CommitErrPct, r.WeightedErrPct = &c, &w
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Month != out[j].Month {
			return out[i].Month > out[j].Month
		}
		return out[i].Owner < out[j].Owner
	})
	if arithmetic.err != nil {
		return nil, arithmetic.err
	}
	return out, nil
}

// Quote returns one quote (for visibility checks in the agent layer).
func (s *Store) Quote(id string) (Quote, error) { return quoteFrom(s.DB, id) }
