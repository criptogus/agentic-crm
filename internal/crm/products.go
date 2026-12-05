package crm

// Product catalog, purchase history and next-best-offer suggestions. A purchase
// is a won opportunity that lists catalog products; the customer is the
// opportunity's entity (or the opportunity itself when no entity is linked).

import (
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

type OfferRule struct {
	From       string  `json:"from"`
	To         string  `json:"to"`
	Customers  int     `json:"customers_with_from"`
	AlsoBought int     `json:"also_bought_to"`
	Confidence float64 `json:"confidence" jsonschema:"Share of customers with 'from' who later or also bought 'to'"`
	Lift       float64 `json:"lift" jsonschema:"Confidence divided by how common 'to' is among all customers"`
	MedianDays *int    `json:"median_days_between,omitempty"`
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
	Rules     []OfferRule `json:"rules"`
	Offers    []Offer     `json:"offers"`
	Customers int         `json:"customers"`
	Note      string      `json:"note"`
}

// Offers mines "customers who bought A also bought B" from won deals and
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
	visibleDeal := func(id string) bool {
		if allow != nil && !allow(id) {
			return false
		}
		if len(views) > 0 && views[0] != nil {
			d, e := dealFrom(s.DB, id)
			return e == nil && (d.EntityID == "" || views[0](d.EntityID))
		}
		return true
	}
	ps, e := s.purchases(visibleDeal)
	if e != nil {
		return r, e
	}
	owned := map[string]map[string]time.Time{}
	owners := map[string]string{}
	for _, p := range ps {
		if owned[p.customer] == nil {
			owned[p.customer] = map[string]time.Time{}
		}
		if t, ok := owned[p.customer][p.product]; !ok || p.at.Before(t) {
			owned[p.customer][p.product] = p.at
		}
		owners[p.customer] = p.owner
	}
	r.Customers = len(owned)
	count := map[string]int{}
	pair := map[[2]string]int{}
	gaps := map[[2]string][]int{}
	for _, prods := range owned {
		for a, ta := range prods {
			count[a]++
			for b, tb := range prods {
				if a == b {
					continue
				}
				pair[[2]string{a, b}]++
				if tb.After(ta) {
					gaps[[2]string{a, b}] = append(gaps[[2]string{a, b}], int(tb.Sub(ta).Hours()/24))
				}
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
	latestNPS, e := s.latestNPS(allow, views...)
	if e != nil {
		return r, e
	}
	openByCustomer := map[string]bool{}
	deals, _ := s.Deals()
	for _, d := range deals {
		if categoryOf(d) == "open" && visibleDeal(d.ID) {
			openByCustomer[customerOf(d)] = true
		}
	}
	now := time.Now().UTC()
	for cust, prods := range owned {
		if customer != "" && cust != customer {
			continue
		}
		best := map[string]Offer{}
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
				if score <= o.Score {
					continue
				}
				o = Offer{Customer: cust, Product: p.ID, Name: p.Name, Score: score, Owner: owners[cust], Ready: true, ScoreBasis: "co_purchase_association_with_nps_adjustment", SupportingCustomers: rule.AlsoBought, EligibleCustomers: rule.Customers}
				reason := fmt.Sprintf("%d of %d customers with %s also bought %s (lift %.1f)", rule.AlsoBought, rule.Customers, a, p.ID, rule.Lift)
				if rule.MedianDays != nil {
					since := int(now.Sub(ta).Hours() / 24)
					o.Ready = since >= *rule.MedianDays
					reason += fmt.Sprintf("; usually %d days after; it has been %d", *rule.MedianDays, since)
				}
				o.Reasons = []string{reason}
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
		return r.Offers[i].Score > r.Offers[j].Score
	})
	if len(r.Offers) > 200 {
		r.Offers = r.Offers[:200]
	}
	r.Note = fmt.Sprintf("%d customers with purchases. Rules need %d customers who bought both and lift above 1. Associations, not causes.", r.Customers, minSupport)
	return r, nil
}
