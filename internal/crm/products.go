package crm

// Product catalog, purchase history and next-best-offer suggestions. A purchase
// is a won opportunity that lists catalog products; the customer is the
// opportunity's entity (or the opportunity itself when no entity is linked).

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type Product struct {
	Available           *bool                `json:"available,omitempty" jsonschema:"Owner-declared availability; unknown blocks rule-based review readiness"`
	CapacityUnits       *int64               `json:"capacity_units,omitempty" jsonschema:"Optional available units; zero blocks recommendations; not a reservation"`
	RecommendationRules []RecommendationRule `json:"recommendation_rules,omitempty"`
	ID                  string               `json:"id"`
	Family              string               `json:"family,omitempty"`
	Format              string               `json:"format,omitempty"`
	Attributes          map[string]string    `json:"attributes,omitempty" jsonschema:"Industry-neutral catalog attributes; not customer data"`
	Name                string               `json:"name"`
	Category            string               `json:"category,omitempty"`
	PriceMin            int64                `json:"price_minor,omitempty"`
	Currency            string               `json:"currency,omitempty"`
	Recurring           bool                 `json:"recurring,omitempty" jsonschema:"Subscription-like products are offered again only through renewal"`
	Interval            string               `json:"interval,omitempty" jsonschema:"For recurring products: month (default) or year; the price is per interval"`
}

func validateProducts(ps []Product) error {
	if len(ps) > 500 {
		return errors.New("at most 500 products")
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if !idPattern.MatchString(p.ID) || seen[p.ID] || strings.TrimSpace(p.Name) == "" || len(p.Name) > 200 || len(p.Category) > 100 || p.PriceMin < 0 {
			return fmt.Errorf("invalid or duplicate product %q (lowercase id, name required)", p.ID)
		}
		if p.Interval != "" && (!p.Recurring || (p.Interval != "month" && p.Interval != "year")) {
			return fmt.Errorf("product %s: interval must be month or year and only for recurring products", p.ID)
		}
		if p.Currency != "" && (len(p.Currency) != 3 || strings.ToUpper(p.Currency) != p.Currency) {
			return fmt.Errorf("product %s: currency must be 3 uppercase letters", p.ID)
		}
		if len(p.Family) > 100 || len(p.Format) > 100 || len(p.Attributes) > 30 {
			return errors.New("catalog metadata exceeds limits")
		}
		for k, v := range p.Attributes {
			if !idPattern.MatchString(k) || len(k) > 100 || strings.TrimSpace(v) == "" || len(v) > 500 {
				return errors.New("invalid product attribute")
			}
		}
		seen[p.ID] = true
	}
	return validateRecommendationRules(ps)
}

func (c Config) product(id string) (Product, bool) {
	for _, p := range c.Products {
		if p.ID == id {
			return p, true
		}
	}
	return Product{}, false
}

func (c Config) checkProducts(ids []string) error {
	if len(ids) > 20 {
		return errors.New("at most 20 products per opportunity")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if _, ok := c.product(id); !ok || seen[id] {
			return fmt.Errorf("unknown or repeated product %q; see config.json products", id)
		}
		seen[id] = true
	}
	return nil
}

type purchase struct {
	customer, product, dealID, owner string
	at                               time.Time
}

func customerOf(d Deal) string {
	if d.EntityID != "" {
		return d.EntityID
	}
	return "opportunity:" + d.ID
}

// wonAt is when the deal first entered a won stage (falls back to last update).
func (s *Store) wonAt(d Deal) time.Time {
	var at string
	if s.DB.QueryRow("SELECT min(at) FROM stage_history WHERE deal_id=? AND category='won'", d.ID).Scan(&at) == nil && at != "" {
		if t, e := time.Parse(time.RFC3339Nano, at); e == nil {
			return t
		}
	}
	t, _ := time.Parse(time.RFC3339Nano, d.Updated)
	return t
}

func (s *Store) purchases(allow func(string) bool) ([]purchase, error) {
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	out := []purchase{}
	for _, d := range deals {
		if categoryOf(d) != "won" || len(d.Products) == 0 || (allow != nil && !allow(d.ID)) {
			continue
		}
		at := s.wonAt(d)
		for _, p := range d.Products {
			out = append(out, purchase{customerOf(d), p, d.ID, d.Owner, at})
		}
	}
	return out, nil
}

type OfferWindow struct {
	Days      int         `json:"days"`
	Eligible  int         `json:"eligible"`
	Converted int         `json:"converted"`
	Rate      *float64    `json:"rate"`
	Wilson95  *[2]float64 `json:"wilson_95"`
}

func offerWindows(owned []map[string]time.Time, from, to string, now time.Time) []OfferWindow {
	var out []OfferWindow
	for _, days := range []int{30, 60, 90, 180} {
		w := OfferWindow{Days: days}
		for _, p := range owned {
			start, ok := p[from]
			if !ok {
				continue
			}
			end := start.AddDate(0, 0, days)
			next, has := p[to]
			if end.After(now) || has && !next.After(start) {
				continue
			}
			w.Eligible++
			if has && !next.After(end) {
				w.Converted++
			}
		}
		if w.Eligible > 0 {
			n := float64(w.Eligible)
			rate := float64(w.Converted) / n
			const z = 1.959963984540054
			denom := 1 + z*z/n
			center := (rate + z*z/(2*n)) / denom
			delta := z * math.Sqrt(rate*(1-rate)/n+z*z/(4*n*n)) / denom
			w.Rate = &rate
			w.Wilson95 = &[2]float64{math.Max(0, center-delta), math.Min(1, center+delta)}
		}
		out = append(out, w)
	}
	return out
}

type OfferRule struct {
	Windows    []OfferWindow `json:"windows"`
	From       string        `json:"from"`
	To         string        `json:"to"`
	Customers  int           `json:"customers_with_from"`
	AlsoBought int           `json:"also_bought_to"`
	Confidence float64       `json:"confidence" jsonschema:"Share of customers with 'from' who later bought 'to'"`
	Lift       float64       `json:"lift" jsonschema:"Confidence divided by how common 'to' is among all customers"`
	MedianDays *int          `json:"median_days_between,omitempty"`
}

type Offer struct {
	Customer            string   `json:"customer" jsonschema:"Entity ID, or opportunity:<id> when no entity is linked"`
	Product             string   `json:"product"`
	Name                string   `json:"name"`
	Score               int      `json:"score" jsonschema:"0..100 heuristic ranking, including NPS adjustment; not purchase probability"`
	ScoreBasis          string   `json:"score_basis"`
	PurchaseProbability *float64 `json:"purchase_probability"`
	SupportingCustomers int      `json:"supporting_customers"`
	EligibleCustomers   int      `json:"eligible_customers"`
	Ready               bool     `json:"ready" jsonschema:"Enough time passed since the related purchase (median gap)"`
	Reasons             []string `json:"reasons"`
	Owner               string   `json:"owner,omitempty"`
	LastNPS             *int     `json:"last_nps,omitempty"`
	Blocked             string   `json:"blocked,omitempty" jsonschema:"detractor or open_opportunity when the offer should not be made now"`
}

type OffersReport struct {
	ExcludedWins int         `json:"excluded_wins"`
	Rules        []OfferRule `json:"rules"`
	Offers       []Offer     `json:"offers"`
	Customers    int         `json:"customers"`
	Note         string      `json:"note"`
}

// Mirror categoryOf and customerOf for persisted deals including pre-category rows.
// Won deals share one key so reverse rowid order preserves the latest owner.
// Send malformed JSON through the mandatory read path so decoding fails visibly.
const offerBucket = `CASE WHEN NOT json_valid(payload) THEN 'w' ELSE
 CASE COALESCE(NULLIF(json_extract(payload,'$.category'),''),CASE json_extract(payload,'$.stage') WHEN 'won' THEN 'won' WHEN 'lost' THEN 'lost' ELSE 'open' END)
 WHEN 'won' THEN 'w'
 WHEN 'open' THEN 'o:' || COALESCE(NULLIF(json_extract(payload,'$.entity_id'),''),'opportunity:' || id)
 ELSE 'l' END END`

func offerQuery(customer string) (string, []any) {
	open := offerBucket + " >= 'o:' AND " + offerBucket + " < 'p'"
	var args []any
	if customer != "" {
		open = offerBucket + "=?"
		args = []any{"o:" + customer}
	}
	return `SELECT * FROM (SELECT d.payload,coalesce((SELECT at FROM stage_history WHERE deal_id=d.id AND category='won' ORDER BY id LIMIT 1),'') FROM deals d WHERE ` + offerBucket + `='w' ORDER BY d.rowid DESC)
 UNION ALL SELECT payload,'' FROM deals WHERE ` + open, args
}

// Offers mines "customers who bought A later bought B" from won deals and
// suggests products each customer does not have yet. minSupport is the minimum
// number of customers who bought both (default 5).
func (s *Store) Offers(c Config, allow func(string) bool, customer string, minSupport int, views ...func(string) bool) (OffersReport, error) {
	r := OffersReport{Rules: []OfferRule{}, Offers: []Offer{}}
	if len(c.Products) == 0 {
		r.Note = "Configure a product catalog (config.json products) and list products on won opportunities."
		return r, nil
	}
	if minSupport <= 0 {
		minSupport = 5
	}
	// Load first wins in one query. Close rows before visibility callbacks
	// because the store can be backed by a single SQLite connection.
	query, args := offerQuery(customer)
	rows, e := s.DB.Query(query, args...)
	if e != nil {
		return r, e
	}
	type entry struct {
		id, entity, owner, category, at string
		products                        []string
	}
	var entries []entry
	for rows.Next() {
		var v entry
		var raw []byte
		if e = rows.Scan(&raw, &v.at); e != nil {
			rows.Close()
			return r, e
		}
		var d Deal
		if e = json.Unmarshal(raw, &d); e != nil {
			rows.Close()
			return r, e
		}
		v.category = categoryOf(d)
		if v.category != "open" && (v.category != "won" || len(d.Products) == 0) {
			continue
		}
		v.id, v.entity, v.owner, v.products = d.ID, d.EntityID, d.Owner, d.Products
		entries = append(entries, v)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return r, e
	}
	now := time.Now().UTC()
	owned := map[string]map[string]time.Time{}
	owners := map[string]string{}
	openByCustomer := map[string]bool{}
	for _, v := range entries {
		d := Deal{ID: v.id, EntityID: v.entity, Owner: v.owner, Products: v.products, Category: v.category}
		if allow != nil && !allow(d.ID) || len(views) > 0 && views[0] != nil && d.EntityID != "" && !views[0](d.EntityID) {
			continue
		}
		cust := customerOf(d)
		if categoryOf(d) == "open" {
			openByCustomer[cust] = true
			continue
		}
		if categoryOf(d) != "won" || len(d.Products) == 0 {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, v.at)
		if err != nil || at.After(now) {
			r.ExcludedWins++
			continue
		}
		if owned[cust] == nil {
			owned[cust] = map[string]time.Time{}
			owners[cust] = d.Owner
		}
		for _, product := range d.Products {
			if t, ok := owned[cust][product]; !ok || at.Before(t) {
				owned[cust][product] = at
			}
		}
	}
	r.Customers = len(owned)
	byProduct := map[string][]map[string]time.Time{}
	count := map[string]int{}
	pair := map[[2]string]int{}
	gaps := map[[2]string][]int{}
	for _, prods := range owned {
		for a, ta := range prods {
			count[a]++
			byProduct[a] = append(byProduct[a], prods)
			for b, tb := range prods {
				if a == b || ta.IsZero() || !tb.After(ta) {
					continue
				}
				pair[[2]string{a, b}]++
				gaps[[2]string{a, b}] = append(gaps[[2]string{a, b}], int(tb.Sub(ta).Hours()/24))
			}
		}
	}
	rules := map[[2]string]OfferRule{}
	for k, n := range pair {
		if n < minSupport || r.Customers == 0 {
			continue
		}
		rule := OfferRule{From: k[0], To: k[1], Customers: count[k[0]], AlsoBought: n, Confidence: round4(float64(n) / float64(count[k[0]]))}
		base := float64(count[k[1]]) / float64(r.Customers)
		if base > 0 {
			rule.Lift = round4(rule.Confidence / base)
		}
		if g := gaps[k]; len(g) > 0 {
			sort.Ints(g)
			m := g[len(g)/2]
			rule.MedianDays = &m
		}
		if rule.Lift <= 1 {
			continue
		}
		rule.Windows = offerWindows(byProduct[k[0]], k[0], k[1], now)
		rules[k] = rule
		r.Rules = append(r.Rules, rule)
	}
	sort.Slice(r.Rules, func(i, j int) bool {
		a, b := r.Rules[i], r.Rules[j]
		if a.Lift != b.Lift {
			return a.Lift > b.Lift
		}
		if a.Customers != b.Customers {
			return a.Customers > b.Customers
		}
		if a.AlsoBought != b.AlsoBought {
			return a.AlsoBought > b.AlsoBought
		}
		return a.From+a.To < b.From+b.To
	})
	latestNPS, e := s.latestCustomerNPS(customer, allow, views...)
	if e != nil {
		return r, e
	}
	for cust, prods := range owned {
		if customer != "" && cust != customer {
			continue
		}
		best := map[string]Offer{}
		bestFrom := map[string]string{}
		for _, p := range c.Products {
			if _, has := prods[p.ID]; has || p.Recurring {
				continue
			}
			for a, ta := range prods {
				rule, ok := rules[[2]string{a, p.ID}]
				if !ok {
					continue
				}
				score := int(math.Round(rule.Confidence * 100))
				o := best[p.ID]
				if score < o.Score || (score == o.Score && o.Product != "" && a >= bestFrom[p.ID]) {
					continue
				}
				o = Offer{Customer: cust, Product: p.ID, Name: p.Name, Score: score, Owner: owners[cust], Ready: true, ScoreBasis: "ordered_first_purchase_with_nps_adjustment", SupportingCustomers: rule.AlsoBought, EligibleCustomers: rule.Customers}
				reason := fmt.Sprintf("%d of %d customers with %s later bought %s (lift %.1f)", rule.AlsoBought, rule.Customers, a, p.ID, rule.Lift)
				if rule.MedianDays != nil {
					since := int(now.Sub(ta).Hours() / 24)
					o.Ready = since >= *rule.MedianDays
					reason += fmt.Sprintf("; usually %d days after; it has been %d", *rule.MedianDays, since)
				}
				o.Reasons = []string{reason}
				bestFrom[p.ID] = a
				best[p.ID] = o
			}
		}
		for _, o := range best {
			if v, ok := latestNPS[cust]; ok {
				score := v
				o.LastNPS = &score
				if v <= 6 {
					o.Blocked = "detractor"
					o.Reasons = append(o.Reasons, "Last NPS was a detractor: resolve satisfaction before offering.")
				} else if v >= 9 {
					o.Score = int(math.Min(100, float64(o.Score)+10))
					o.Reasons = append(o.Reasons, "Promoter: good moment to offer and ask for a referral.")
				}
			}
			if o.Blocked == "" && openByCustomer[cust] {
				o.Blocked = "open_opportunity"
				o.Reasons = append(o.Reasons, "An opportunity with this customer is already open; coordinate with its owner.")
			}
			r.Offers = append(r.Offers, o)
		}
	}
	sort.Slice(r.Offers, func(i, j int) bool {
		if (r.Offers[i].Blocked == "") != (r.Offers[j].Blocked == "") {
			return r.Offers[i].Blocked == ""
		}
		if r.Offers[i].Ready != r.Offers[j].Ready {
			return r.Offers[i].Ready
		}
		if r.Offers[i].Score != r.Offers[j].Score {
			return r.Offers[i].Score > r.Offers[j].Score
		}
		if r.Offers[i].Customer != r.Offers[j].Customer {
			return r.Offers[i].Customer < r.Offers[j].Customer
		}
		return r.Offers[i].Product < r.Offers[j].Product
	})
	if len(r.Offers) > 200 {
		r.Offers = r.Offers[:200]
	}
	r.Note = fmt.Sprintf("%d customers with purchases. Rules need %d customers who bought the second product strictly later and lift above 1. Windows exclude immature cohorts and prior ownership. Descriptive only.", r.Customers, minSupport)
	return r, nil
}
