package crm

// Marketing: lead capture with consent, touchpoints (site, ads, email, analytics)
// stitched to a lead, attribution (first, last, linear) with ad spend, engagement
// scoring, saved segments and journeys. The CRM has no connectors: the agent
// reads Google Analytics, Amplitude, ad platforms and the site form with its own
// tools and records what it found here. People are keyed by a hash of their
// email or phone; touches never store the address itself.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
)

type MarketingPolicy struct {
	LeadOwner      string             `json:"lead_owner,omitempty" jsonschema:"Default owner of captured leads (default: the capturing agent)"`
	Pipeline       string             `json:"pipeline,omitempty" jsonschema:"Pipeline for captured leads (default pipeline when empty)"`
	Currency       string             `json:"currency,omitempty" jsonschema:"Currency of captured leads (default USD)"`
	MQLThreshold   float64            `json:"mql_threshold,omitempty" jsonschema:"Engagement score that makes a lead marketing-qualified (default 50)"`
	HalfLifeDays   float64            `json:"half_life_days,omitempty" jsonschema:"Engagement points halve after this many days (default 30)"`
	Points         map[string]float64 `json:"points,omitempty" jsonschema:"Points per touch kind; overrides the defaults"`
	RequireConsent *bool              `json:"require_consent,omitempty" jsonschema:"Journeys need recorded marketing consent (default true)"`
}

var defaultPoints = map[string]float64{"form": 20, "demo_request": 40, "pricing_view": 10, "page_view": 2, "visit": 2, "ad_click": 3, "email_open": 1, "email_click": 5, "event": 15, "content_download": 15, "reply": 25, "meeting": 30, "other": 1}

func (p MarketingPolicy) points(kind string) float64 {
	if v, ok := p.Points[kind]; ok {
		return v
	}
	if v, ok := defaultPoints[kind]; ok {
		return v
	}
	return 1
}
func (p MarketingPolicy) threshold() float64 {
	if p.MQLThreshold <= 0 {
		return 50
	}
	return p.MQLThreshold
}
func (p MarketingPolicy) halfLife() float64 {
	if p.HalfLifeDays <= 0 {
		return 30
	}
	return p.HalfLifeDays
}
func (p MarketingPolicy) consentRequired() bool { return p.RequireConsent == nil || *p.RequireConsent }

// ExternalID links a person to an analytics or ad identity (GA client_id,
// Amplitude device_id or user_id, gclid, fbclid). Stored only as a hash.
type ExternalID struct {
	Platform string `json:"platform" jsonschema:"ga4, amplitude, google_ads, meta, linkedin, tiktok, site or other"`
	ID       string `json:"id"`
}

type Touch struct {
	Recipient     string      `json:"recipient,omitempty" jsonschema:"Email or phone of the person, when known; stored only as a hash"`
	ExternalID    *ExternalID `json:"external_id,omitempty" jsonschema:"Analytics/ad identity when the person is not known yet; stitched to the person on capture"`
	OpportunityID string      `json:"opportunity_id,omitempty"`
	EntityID      string      `json:"entity_id,omitempty"`
	Kind          string      `json:"kind" jsonschema:"visit, page_view, pricing_view, form, demo_request, ad_click, email_open, email_click, event, content_download, reply, meeting or other"`
	At            string      `json:"at,omitempty" jsonschema:"RFC3339; default now"`
	Platform      string      `json:"platform,omitempty" jsonschema:"Where the data came from: ga4, amplitude, google_ads, meta, linkedin, tiktok, site, email or other"`
	Source        string      `json:"source,omitempty" jsonschema:"utm_source or analytics source (google, facebook, newsletter)"`
	Medium        string      `json:"medium,omitempty" jsonschema:"utm_medium (cpc, paid_social, email, organic, referral)"`
	Campaign      string      `json:"campaign,omitempty"`
	Content       string      `json:"content,omitempty" jsonschema:"utm_content or creative name"`
	Term          string      `json:"term,omitempty" jsonschema:"Keyword"`
	AdID          string      `json:"ad_id,omitempty"`
	AdName        string      `json:"ad_name,omitempty"`
	ClickID       string      `json:"click_id,omitempty" jsonschema:"gclid, fbclid, li_fat_id or similar"`
	LandingPage   string      `json:"landing_page,omitempty"`
	Referrer      string      `json:"referrer,omitempty"`
	Page          string      `json:"page,omitempty" jsonschema:"Page or screen of this touch"`
	Points        *float64    `json:"points,omitempty" jsonschema:"Overrides the engagement points of this kind"`
	Channel       string      `json:"channel,omitempty" jsonschema:"Derived: paid_search, paid_social, display, organic_search, organic_social, email, referral, direct or other; ignored on input"`
}

var touchKinds = map[string]bool{"visit": true, "page_view": true, "pricing_view": true, "form": true, "demo_request": true, "ad_click": true, "email_open": true, "email_click": true, "event": true, "content_download": true, "reply": true, "meeting": true, "other": true}

var searchEngines = []string{"google.", "bing.", "duckduckgo.", "yahoo.", "yandex.", "ecosia.", "baidu."}
var socialSites = []string{"facebook.", "instagram.", "linkedin.", "lnkd.in", "t.co", "x.com", "twitter.", "tiktok.", "youtube.", "reddit.", "whatsapp.", "pinterest."}
var socialSources = []string{"facebook", "fb", "instagram", "ig", "linkedin", "tiktok", "twitter", "x", "youtube", "meta", "reddit", "pinterest"}

func hostOf(v string) string {
	u, e := url.Parse(strings.TrimSpace(v))
	if e != nil || u.Host == "" {
		return strings.ToLower(v)
	}
	return strings.ToLower(u.Host)
}

func containsAny(s string, list []string) bool {
	for _, x := range list {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// Channel classifies a touch the same way for every analytics source.
func Channel(t Touch) string {
	src, med := strings.ToLower(t.Source), strings.ToLower(t.Medium)
	ref := hostOf(t.Referrer)
	social := false
	for _, s := range socialSources {
		if src == s {
			social = true
		}
	}
	social = social || containsAny(ref, socialSites)
	paid := med == "cpc" || med == "ppc" || med == "paid" || med == "paidsearch" || med == "paid_search" || med == "paid_social" || med == "paidsocial" || med == "cpm" || med == "display" || strings.Contains(med, "paid") ||
		t.ClickID != "" || t.AdID != "" || t.Platform == "google_ads" || t.Platform == "meta" || t.Platform == "linkedin" || t.Platform == "tiktok" || t.Kind == "ad_click"
	switch {
	case med == "display" || med == "cpm" || med == "banner":
		return "display"
	case paid && (social || med == "paid_social" || med == "paidsocial" || t.Platform == "meta" || t.Platform == "linkedin" || t.Platform == "tiktok" || strings.HasPrefix(t.ClickID, "fb")):
		return "paid_social"
	case paid:
		return "paid_search"
	case med == "email" || src == "newsletter" || t.Kind == "email_open" || t.Kind == "email_click":
		return "email"
	case med == "organic" || containsAny(ref, searchEngines):
		return "organic_search"
	case med == "social" || social:
		return "organic_social"
	case med == "referral" || ref != "":
		return "referral"
	case src == "" && med == "" && (src == "(direct)" || ref == ""):
		return "direct"
	case src == "(direct)" || med == "(none)":
		return "direct"
	}
	return "other"
}

func externalKey(x ExternalID) string {
	return digest("external\x00" + strings.ToLower(strings.TrimSpace(x.Platform)) + ":" + strings.TrimSpace(x.ID))
}

func validTouch(t Touch) error {
	if !touchKinds[t.Kind] {
		return fmt.Errorf("kind %q not supported", t.Kind)
	}
	for _, f := range []string{t.Platform, t.Source, t.Medium, t.Campaign, t.Content, t.Term, t.AdID, t.AdName, t.ClickID} {
		if len(f) > 300 {
			return errors.New("attribution fields max 300 characters")
		}
	}
	for _, f := range []string{t.LandingPage, t.Referrer, t.Page} {
		if len(f) > 2000 {
			return errors.New("urls max 2000 characters")
		}
	}
	if len(t.Recipient) > 500 || (t.ExternalID != nil && (t.ExternalID.ID == "" || len(t.ExternalID.ID) > 300 || len(t.ExternalID.Platform) > 50)) {
		return errors.New("recipient max 500; external_id needs platform and id (max 300)")
	}
	if t.Points != nil && (*t.Points < -100 || *t.Points > 100) {
		return errors.New("points -100..100")
	}
	return nil
}

// stripPII removes query strings that may carry emails or tokens from URLs.
func stripQuery(v string) string {
	u, e := url.Parse(v)
	if e != nil {
		return ""
	}
	q := u.Query()
	keep := url.Values{}
	for k := range q {
		if strings.HasPrefix(k, "utm_") || k == "gclid" || k == "fbclid" || k == "li_fat_id" || k == "ttclid" || k == "msclkid" {
			if strings.HasPrefix(k, "utm_") {
				keep[k] = q[k]
			} else {
				for _, value := range q[k] {
					keep.Add(k, digest("click\x00"+value))
				}
			}
		}
	}
	u.RawQuery, u.Fragment, u.User = keep.Encode(), "", nil
	return u.String()
}

// leadKeyFor resolves who a touch belongs to, in order: person, known analytics
// identity, opportunity, entity, unknown analytics identity.
func leadKeyFor(tx *sql.Tx, t Touch) (string, error) {
	if t.Recipient != "" {
		return recipientKey(t.Recipient), nil
	}
	if t.ExternalID != nil {
		var lk string
		if tx.QueryRow("SELECT lead_key FROM identities WHERE external_key=?", externalKey(*t.ExternalID)).Scan(&lk) == nil {
			return lk, nil
		}
	}
	if t.OpportunityID != "" {
		var lk string
		if tx.QueryRow("SELECT lead_key FROM touches WHERE opportunity_id=? AND lead_key NOT LIKE 'opp:%' ORDER BY at LIMIT 1", t.OpportunityID).Scan(&lk) == nil {
			return lk, nil
		}
		return "opp:" + t.OpportunityID, nil
	}
	if t.EntityID != "" {
		return "ent:" + t.EntityID, nil
	}
	if t.ExternalID != nil {
		return "ext:" + externalKey(*t.ExternalID), nil
	}
	return "", errors.New("each touch needs recipient, external_id, opportunity_id or entity_id")
}

func linkIdentity(tx *sql.Tx, x ExternalID, lead string, now time.Time) error {
	k := externalKey(x)
	var existing string
	if e := tx.QueryRow("SELECT lead_key FROM identities WHERE external_key=?", k).Scan(&existing); e == nil && existing != lead {
		return errors.New("analytics identity already belongs to another person")
	} else if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	if _, e := tx.Exec("INSERT INTO identities(external_key,lead_key,at) VALUES(?,?,?) ON CONFLICT(external_key) DO UPDATE SET lead_key=excluded.lead_key", k, lead, now.Format(time.RFC3339Nano)); e != nil {
		return e
	}
	// Stitch anonymous history to the person.
	_, e := tx.Exec("UPDATE OR IGNORE touches SET lead_key=? WHERE lead_key=?", lead, "ext:"+k)
	return e
}

func insertTouch(tx *sql.Tx, c Config, t Touch, now time.Time) (string, bool, error) {
	if e := validTouch(t); e != nil {
		return "", false, e
	}
	at := now
	if t.At != "" {
		v, e := time.Parse(time.RFC3339, t.At)
		if e != nil {
			return "", false, errors.New("at must be RFC3339")
		}
		at = v.UTC()
	}
	if t.OpportunityID != "" {
		if _, e := dealFrom(tx, t.OpportunityID); e != nil {
			return "", false, errors.New("opportunity not found: " + t.OpportunityID)
		}
	}
	lead, e := leadKeyFor(tx, t)
	if e != nil {
		return "", false, e
	}
	if t.Recipient != "" && t.ExternalID != nil {
		if e = linkIdentity(tx, *t.ExternalID, lead, now); e != nil {
			return "", false, e
		}
	}
	if t.OpportunityID == "" {
		// Inherit the person's open opportunity so later touches count for it.
		tx.QueryRow("SELECT opportunity_id FROM touches WHERE lead_key=? AND opportunity_id!='' ORDER BY at DESC LIMIT 1", lead).Scan(&t.OpportunityID)
	}
	t.Channel = Channel(t)
	pts := c.Marketing.points(t.Kind)
	if t.Points != nil {
		pts = *t.Points
	}
	t.LandingPage, t.Referrer, t.Page = stripQuery(t.LandingPage), stripQuery(t.Referrer), stripQuery(t.Page)
	stored := t
	stored.Recipient, stored.ExternalID = "", nil
	if stored.ClickID != "" {
		stored.ClickID = digest("click\x00" + stored.ClickID)
	}
	if t.ExternalID != nil {
		stored.Platform = firstNonEmptyString(stored.Platform, t.ExternalID.Platform)
	}
	b, _ := json.Marshal(stored)
	id := newID()
	r, e := tx.Exec("INSERT OR IGNORE INTO touches(id,lead_key,opportunity_id,entity_id,kind,channel,points,payload,at) VALUES(?,?,?,?,?,?,?,?,?)", id, lead, t.OpportunityID, t.EntityID, t.Kind, t.Channel, pts, b, at.Format(time.RFC3339Nano))
	if e != nil {
		return "", false, e
	}
	n, _ := r.RowsAffected()
	return id, n == 1, nil
}

type TouchesInput struct {
	Touches []Touch `json:"touches" jsonschema:"Up to 500 touches read from Google Analytics, Amplitude, ad platforms, email or the site"`
}

func recordTouches(tx *sql.Tx, c Config, in TouchesInput, now time.Time) (map[string]any, error) {
	if len(in.Touches) == 0 || len(in.Touches) > 500 {
		return nil, errors.New("1..500 touches")
	}
	saved, dup := 0, 0
	channels := map[string]int{}
	for i, t := range in.Touches {
		_, fresh, e := insertTouch(tx, c, t, now)
		if e != nil {
			return nil, fmt.Errorf("touch %d: %w", i, e)
		}
		if fresh {
			saved++
			channels[Channel(t)]++
		} else {
			dup++
		}
	}
	return map[string]any{"saved": saved, "duplicates_ignored": dup, "channels": channels}, nil
}

type Consent struct {
	Marketing bool   `json:"marketing" jsonschema:"The person agreed to receive marketing messages"`
	Text      string `json:"text,omitempty" jsonschema:"Exact consent wording shown to the person"`
	SourceID  string `json:"source_id,omitempty"`
}

type CaptureInput struct {
	Recipient   string         `json:"recipient" jsonschema:"Email or phone from the form"`
	Title       string         `json:"title" jsonschema:"Opportunity title, e.g. company and interest"`
	EntityID    string         `json:"entity_id,omitempty" jsonschema:"Person or organization entity, when you created one"`
	ContactIDs  []string       `json:"contact_ids,omitempty"`
	Pipeline    string         `json:"pipeline,omitempty"`
	Stage       string         `json:"stage,omitempty" jsonschema:"Default: first open stage"`
	Owner       string         `json:"owner,omitempty"`
	Currency    string         `json:"currency,omitempty"`
	Amount      int64          `json:"amount_minor,omitempty"`
	Fields      map[string]any `json:"fields,omitempty"`
	Consent     *Consent       `json:"consent,omitempty"`
	Touch       Touch          `json:"touch" jsonschema:"The form submission with its attribution (utm, referrer, landing page, ad and click ids)"`
	ExternalIDs []ExternalID   `json:"external_ids,omitempty" jsonschema:"GA client_id, Amplitude device_id/user_id, gclid, fbclid captured with the form; earlier anonymous touches are stitched"`
}

func firstOpenStage(c Config, pipeline string) string {
	for _, p := range c.Effective().Pipelines {
		if pipeline == "" || p.ID == pipeline {
			for _, st := range p.Stages {
				if st.Category == "open" {
					return st.ID
				}
			}
			if pipeline == "" {
				break
			}
		}
	}
	return "lead"
}

func captureLead(tx *sql.Tx, c Config, actor string, in CaptureInput, now time.Time) (map[string]any, error) {
	if strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 {
		return nil, errors.New("recipient (email or phone) required")
	}
	if len(in.ExternalIDs) > 10 {
		return nil, errors.New("at most 10 external_ids")
	}
	lead := recipientKey(in.Recipient)
	for _, x := range in.ExternalIDs {
		if x.ID == "" || len(x.ID) > 300 || x.Platform == "" || len(x.Platform) > 50 {
			return nil, errors.New("external_ids need platform and id")
		}
		if e := linkIdentity(tx, x, lead, now); e != nil {
			return nil, e
		}
	}
	if in.Consent != nil {
		if len(in.Consent.Text) > 2000 {
			return nil, errors.New("consent text max 2000")
		}
		m := 0
		if in.Consent.Marketing {
			m = 1
		}
		if _, e := tx.Exec("INSERT INTO consents(lead_key,marketing,text,source_id,actor,at) VALUES(?,?,?,?,?,?) ON CONFLICT(lead_key) DO UPDATE SET marketing=excluded.marketing,text=excluded.text,source_id=excluded.source_id,actor=excluded.actor,at=excluded.at",
			lead, m, in.Consent.Text, in.Consent.SourceID, actor, now.Format(time.RFC3339Nano)); e != nil {
			return nil, e
		}
	}
	out := map[string]any{}
	// An open opportunity for the same person absorbs the new touch.
	var existing string
	rows, e := tx.Query("SELECT DISTINCT opportunity_id FROM touches WHERE lead_key=? AND opportunity_id!=''", lead)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if d, e := dealFrom(tx, id); e == nil && categoryOf(d) == "open" {
			existing = id
			break
		}
	}
	var deal Deal
	if existing != "" {
		deal, _ = dealFrom(tx, existing)
		out["status"] = "existing_opportunity"
	} else {
		if strings.TrimSpace(in.Title) == "" {
			return nil, errors.New("title required")
		}
		d := Deal{Title: in.Title, EntityID: in.EntityID, ContactIDs: in.ContactIDs, Pipeline: firstNonEmptyString(in.Pipeline, c.Marketing.Pipeline),
			Currency: firstNonEmptyString(in.Currency, c.Marketing.Currency, "USD"), Amount: in.Amount, Fields: in.Fields,
			Owner: firstNonEmptyString(in.Owner, c.Marketing.LeadOwner, actor), lastActor: actor}
		d.Stage = firstNonEmptyString(in.Stage, firstOpenStage(c, d.Pipeline))
		if e = ValidateLink(c, d); e != nil {
			return nil, e
		}
		if e = applySchema(c.Effective(), &d); e != nil {
			return nil, e
		}
		if deal, e = saveDeal(tx, d); e != nil {
			return nil, e
		}
		out["status"] = "new_opportunity"
	}
	t := in.Touch
	t.Recipient, t.OpportunityID = in.Recipient, deal.ID
	if t.Kind == "" {
		t.Kind = "form"
	}
	if t.EntityID == "" {
		t.EntityID = in.EntityID
	}
	if _, _, e = insertTouch(tx, c, t, now); e != nil {
		return nil, e
	}
	// Older touches of this person now count for the opportunity.
	if _, e = tx.Exec("UPDATE touches SET opportunity_id=? WHERE lead_key=? AND opportunity_id=''", deal.ID, lead); e != nil {
		return nil, e
	}
	path, e := leadPath(tx, lead)
	if e != nil {
		return nil, e
	}
	out["opportunity"] = deal
	out["first_touch"] = path.First
	out["last_touch"] = path.Last
	out["touches"] = len(path.Touches)
	if blockedRecipient(tx, in.Recipient) {
		out["opted_out"] = true
		out["instruction"] = "This person opted out: do not message them; only a human may follow up if they asked for contact."
	} else if in.Consent == nil || !in.Consent.Marketing {
		out["instruction"] = "No marketing consent recorded: reply to the request, but do not enroll in journeys."
	} else {
		out["instruction"] = "Lead captured. Check crm_marketing op=engagement and enroll in a journey if it fits."
	}
	return out, nil
}

// ---------- Lead path and attribution ----------

type StoredTouch struct {
	Touch
	ID     string  `json:"id"`
	At     string  `json:"at"`
	Points float64 `json:"points"`
}

type LeadPath struct {
	First   *StoredTouch  `json:"first_touch,omitempty"`
	Last    *StoredTouch  `json:"last_touch,omitempty"`
	Touches []StoredTouch `json:"touches"`
}

func scanTouches(rows *sql.Rows) ([]StoredTouch, error) {
	defer rows.Close()
	out := []StoredTouch{}
	for rows.Next() {
		var st StoredTouch
		var raw []byte
		if e := rows.Scan(&st.ID, &raw, &st.At, &st.Points); e != nil {
			return nil, e
		}
		if json.Unmarshal(raw, &st.Touch) != nil {
			continue
		}
		st.Touch.At = ""
		out = append(out, st)
	}
	return out, rows.Err()
}

func leadPath(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, lead string) (LeadPath, error) {
	rows, e := q.Query("SELECT id,payload,at,points FROM touches WHERE lead_key=? ORDER BY at,id", lead)
	if e != nil {
		return LeadPath{}, e
	}
	ts, e := scanTouches(rows)
	p := LeadPath{Touches: ts}
	if len(ts) > 0 {
		p.First, p.Last = &ts[0], &ts[len(ts)-1]
	}
	return p, e
}

// OpportunityPath returns every touch that led to an opportunity.
func (s *Store) OpportunityPath(opportunityID string) (LeadPath, error) {
	rows, e := s.DB.Query("SELECT id,payload,at,points FROM touches WHERE opportunity_id=? ORDER BY at,id", opportunityID)
	if e != nil {
		return LeadPath{}, e
	}
	ts, e := scanTouches(rows)
	p := LeadPath{Touches: ts}
	if len(ts) > 0 {
		p.First, p.Last = &ts[0], &ts[len(ts)-1]
	}
	return p, e
}

type SpendRow struct {
	Day      string `json:"day" jsonschema:"YYYY-MM-DD"`
	Platform string `json:"platform" jsonschema:"google_ads, meta, linkedin, tiktok or other"`
	Campaign string `json:"campaign,omitempty"`
	AdID     string `json:"ad_id,omitempty"`
	Currency string `json:"currency"`
	Amount   int64  `json:"amount_minor"`
}

type SpendInput struct {
	Rows []SpendRow `json:"rows" jsonschema:"Daily spend read from the ad platforms, up to 1000 rows; re-sending a day replaces it"`
}

func recordSpend(tx *sql.Tx, in SpendInput) (map[string]any, error) {
	if len(in.Rows) == 0 || len(in.Rows) > 1000 {
		return nil, errors.New("1..1000 rows")
	}
	for _, r := range in.Rows {
		if _, e := time.Parse("2006-01-02", r.Day); e != nil || r.Platform == "" || len(r.Platform) > 50 || len(r.Campaign) > 300 || len(r.AdID) > 300 || r.Amount < 0 || len(r.Currency) != 3 || strings.ToUpper(r.Currency) != r.Currency {
			return nil, errors.New("each row needs day YYYY-MM-DD, platform, 3-letter currency and amount_minor >= 0")
		}
		if _, e := tx.Exec("INSERT INTO ad_spend(id,day,platform,campaign,ad_id,currency,amount) VALUES(?,?,?,?,?,?,?) ON CONFLICT(day,platform,campaign,ad_id) DO UPDATE SET amount=excluded.amount,currency=excluded.currency",
			newID(), r.Day, r.Platform, r.Campaign, r.AdID, r.Currency, r.Amount); e != nil {
			return nil, e
		}
	}
	return map[string]any{"rows": len(in.Rows)}, nil
}

func platformChannel(p string) string {
	switch p {
	case "google_ads", "bing_ads", "microsoft_ads":
		return "paid_search"
	case "meta", "facebook", "instagram", "linkedin", "tiktok", "x", "reddit":
		return "paid_social"
	}
	return "display"
}

type AttributionRow struct {
	Group         string             `json:"group"`
	Leads         int                `json:"leads" jsonschema:"People whose first touch is in this group"`
	Opportunities int                `json:"opportunities"`
	Won           int                `json:"won"`
	Revenue       map[string]float64 `json:"revenue_minor" jsonschema:"Won revenue credited by the model, per currency"`
	Spend         map[string]int64   `json:"spend_minor,omitempty"`
	CostPerLead   map[string]int64   `json:"cost_per_lead_minor,omitempty"`
	ROAS          map[string]float64 `json:"roas,omitempty" jsonschema:"Revenue / spend for the same currency"`
}

type AttributionReport struct {
	Model   string           `json:"model"`
	GroupBy string           `json:"group_by"`
	Days    int              `json:"days"`
	Rows    []AttributionRow `json:"rows"`
	Note    string           `json:"note"`
}

func groupOf(t Touch, by string) string {
	switch by {
	case "source":
		return firstNonEmptyString(strings.ToLower(t.Source), "(none)")
	case "campaign":
		return firstNonEmptyString(t.Campaign, "(none)")
	case "ad":
		return firstNonEmptyString(t.AdID, t.AdName, t.Content, "(none)")
	case "landing_page":
		return firstNonEmptyString(t.LandingPage, "(none)")
	}
	return firstNonEmptyString(t.Channel, Channel(t))
}

// Attribution credits leads, opportunities and won revenue to channels,
// sources, campaigns, ads or landing pages.
func (s *Store) Attribution(allow func(string) bool, model, by string, days int, now time.Time) (AttributionReport, error) {
	if days <= 0 {
		days = 180
	}
	model = firstNonEmptyString(model, "first")
	by = firstNonEmptyString(by, "channel")
	r := AttributionReport{Model: model, GroupBy: by, Days: days, Rows: []AttributionRow{},
		Note: "first = first touch gets all credit; last = last touch before the deal was won (or the latest); linear = split equally. Only touches recorded by your agents are counted; anonymous visits count once stitched to a person."}
	if model != "first" && model != "last" && model != "linear" {
		return r, errors.New("model must be first, last or linear")
	}
	switch by {
	case "channel", "source", "campaign", "ad", "landing_page":
	default:
		return r, errors.New("group_by must be channel, source, campaign, ad or landing_page")
	}
	since := now.AddDate(0, 0, -days).Format(time.RFC3339Nano)
	rows, e := s.DB.Query("SELECT id,lead_key,opportunity_id,payload,at,points FROM touches WHERE at>=? ORDER BY at,id", since)
	if e != nil {
		return r, e
	}
	type tt struct {
		Touch
		lead, opp, at string
	}
	byLead := map[string][]tt{}
	leads := []string{}
	for rows.Next() {
		var id, lead, opp, at string
		var raw []byte
		var pts float64
		if rows.Scan(&id, &lead, &opp, &raw, &at, &pts) != nil {
			continue
		}
		var t Touch
		if json.Unmarshal(raw, &t) != nil || strings.HasPrefix(lead, "ext:") {
			continue
		}
		if opp != "" && allow != nil && !allow(opp) {
			continue
		}
		if _, ok := byLead[lead]; !ok {
			leads = append(leads, lead)
		}
		byLead[lead] = append(byLead[lead], tt{t, lead, opp, at})
	}
	rows.Close()
	acc := map[string]*AttributionRow{}
	row := func(g string) *AttributionRow {
		if acc[g] == nil {
			acc[g] = &AttributionRow{Group: g, Revenue: map[string]float64{}}
		}
		return acc[g]
	}
	deals := map[string]Deal{}
	for _, lead := range leads {
		ts := byLead[lead]
		row(groupOf(ts[0].Touch, by)).Leads++
		opps := map[string]bool{}
		for _, t := range ts {
			if t.opp != "" {
				opps[t.opp] = true
			}
		}
		for opp := range opps {
			d, ok := deals[opp]
			if !ok {
				var e error
				if d, e = dealFrom(s.DB, opp); e != nil {
					continue
				}
				deals[opp] = d
			}
			cut := ""
			won := categoryOf(d) == "won"
			if won {
				cut = s.wonAt(d).Format(time.RFC3339Nano)
			}
			path := []tt{}
			for _, t := range ts {
				if t.opp == opp || t.opp == "" {
					if cut == "" || t.at <= cut {
						path = append(path, t)
					}
				}
			}
			if len(path) == 0 {
				continue
			}
			credit := map[string]float64{}
			switch model {
			case "first":
				credit[groupOf(path[0].Touch, by)] = 1
			case "last":
				credit[groupOf(path[len(path)-1].Touch, by)] = 1
			default:
				for _, t := range path {
					credit[groupOf(t.Touch, by)] += 1 / float64(len(path))
				}
			}
			for g := range credit {
				row(g).Opportunities++
				if won {
					row(g).Won++
				}
			}
			if won {
				for g, w := range credit {
					row(g).Revenue[d.Currency] += math.Round(float64(d.Amount) * w)
				}
			}
		}
	}
	// Spend joins on campaign, ad or the platform's channel.
	if by == "channel" || by == "campaign" || by == "ad" {
		srows, e := s.DB.Query("SELECT platform,campaign,ad_id,currency,sum(amount) FROM ad_spend WHERE day>=? GROUP BY platform,campaign,ad_id,currency", now.AddDate(0, 0, -days).Format("2006-01-02"))
		if e != nil {
			return r, e
		}
		for srows.Next() {
			var p, camp, ad, cur string
			var amt int64
			if srows.Scan(&p, &camp, &ad, &cur, &amt) != nil {
				continue
			}
			g := platformChannel(p)
			if by == "campaign" {
				g = firstNonEmptyString(camp, "(none)")
			} else if by == "ad" {
				g = firstNonEmptyString(ad, "(none)")
			}
			x := row(g)
			if x.Spend == nil {
				x.Spend = map[string]int64{}
			}
			x.Spend[cur] += amt
		}
		srows.Close()
	}
	for _, x := range acc {
		for cur, sp := range x.Spend {
			if sp <= 0 {
				continue
			}
			if x.Leads > 0 {
				if x.CostPerLead == nil {
					x.CostPerLead = map[string]int64{}
				}
				x.CostPerLead[cur] = sp / int64(x.Leads)
			}
			if x.ROAS == nil {
				x.ROAS = map[string]float64{}
			}
			x.ROAS[cur] = math.Round(x.Revenue[cur]/float64(sp)*100) / 100
		}
		r.Rows = append(r.Rows, *x)
	}
	sort.Slice(r.Rows, func(i, j int) bool {
		if r.Rows[i].Won != r.Rows[j].Won {
			return r.Rows[i].Won > r.Rows[j].Won
		}
		if r.Rows[i].Leads != r.Rows[j].Leads {
			return r.Rows[i].Leads > r.Rows[j].Leads
		}
		return r.Rows[i].Group < r.Rows[j].Group
	})
	return r, nil
}

// ---------- Engagement ----------

type LeadScore struct {
	OpportunityID string  `json:"opportunity_id,omitempty"`
	Title         string  `json:"title,omitempty"`
	Owner         string  `json:"owner,omitempty"`
	EntityID      string  `json:"entity_id,omitempty"`
	Score         float64 `json:"score"`
	MQL           bool    `json:"mql"`
	Touches       int     `json:"touches"`
	LastTouch     string  `json:"last_touch_at"`
	FirstChannel  string  `json:"first_channel"`
	Consent       bool    `json:"marketing_consent"`
	lead          string
}

func decayed(pts float64, at string, now time.Time, half float64) float64 {
	t, e := time.Parse(time.RFC3339Nano, at)
	if e != nil {
		return 0
	}
	age := now.Sub(t).Hours() / 24
	if age < 0 {
		age = 0
	}
	return pts * math.Pow(0.5, age/half)
}

func (s *Store) leadScores(c Config, allow func(string) bool, now time.Time, entityViews ...func(string) bool) ([]LeadScore, error) {
	rows, e := s.DB.Query("SELECT lead_key,opportunity_id,entity_id,channel,points,at FROM touches ORDER BY at,id")
	if e != nil {
		return nil, e
	}
	acc := map[string]*LeadScore{}
	order := []string{}
	for rows.Next() {
		var lead, opp, ent, ch, at string
		var pts float64
		if rows.Scan(&lead, &opp, &ent, &ch, &pts, &at) != nil || strings.HasPrefix(lead, "ext:") {
			continue
		}
		if opp != "" && allow != nil && !allow(opp) {
			continue
		}
		if ent != "" && len(entityViews) > 0 && entityViews[0] != nil && !entityViews[0](ent) {
			continue
		}
		x := acc[lead]
		if x == nil {
			x = &LeadScore{FirstChannel: ch, lead: lead}
			acc[lead] = x
			order = append(order, lead)
		}
		x.Score += decayed(pts, at, now, c.Marketing.halfLife())
		x.Touches++
		x.LastTouch = at
		if opp != "" {
			x.OpportunityID = opp
		}
		if ent != "" {
			x.EntityID = ent
		}
	}
	rows.Close()
	out := []LeadScore{}
	for _, lead := range order {
		x := acc[lead]
		if x.OpportunityID != "" {
			if allow != nil && !allow(x.OpportunityID) {
				continue
			}
			if d, e := dealFrom(s.DB, x.OpportunityID); e == nil {
				x.Title, x.Owner = d.Title, d.Owner
				if x.EntityID == "" {
					x.EntityID = d.EntityID
				}
			}
		} else if allow != nil {
			// Leads without an opportunity are shared marketing data.
		}
		if x.EntityID != "" && len(entityViews) > 0 && entityViews[0] != nil && !entityViews[0](x.EntityID) {
			continue
		}
		var m int
		x.Consent = s.DB.QueryRow("SELECT marketing FROM consents WHERE lead_key=?", lead).Scan(&m) == nil && m == 1
		x.Score = math.Round(x.Score*10) / 10
		x.MQL = x.Score >= c.Marketing.threshold()
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

// Engagement lists leads by decayed engagement score.
func (s *Store) Engagement(c Config, allow func(string) bool, onlyMQL bool, limit int, now time.Time, entityViews ...func(string) bool) (map[string]any, error) {
	all, e := s.leadScores(c, allow, now, entityViews...)
	if e != nil {
		return nil, e
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	out := []LeadScore{}
	for _, x := range all {
		if onlyMQL && !x.MQL {
			continue
		}
		if len(out) < limit {
			out = append(out, x)
		}
	}
	return map[string]any{"leads": out, "threshold": c.Marketing.threshold(), "half_life_days": c.Marketing.halfLife(),
		"instruction": "MQLs with an open opportunity in an early stage are ready for the SDR: hand off with crm_save_opportunity."}, nil
}

// ---------- Segments ----------

type SegmentFilter struct {
	Categories    []string `json:"categories,omitempty" jsonschema:"open, won, lost"`
	Pipelines     []string `json:"pipelines,omitempty"`
	Stages        []string `json:"stages,omitempty"`
	Owners        []string `json:"owners,omitempty"`
	Bought        []string `json:"bought,omitempty" jsonschema:"Customer bought every one of these products"`
	NotBought     []string `json:"not_bought,omitempty" jsonschema:"Customer bought none of these products"`
	NPS           []string `json:"nps,omitempty" jsonschema:"promoter, passive, detractor (latest answer)"`
	FirstChannels []string `json:"first_channels,omitempty"`
	MinEngagement float64  `json:"min_engagement,omitempty"`
	CreatedWithin int      `json:"created_within_days,omitempty"`
	Consent       bool     `json:"marketing_consent,omitempty" jsonschema:"Only people with recorded marketing consent"`
}

type SavedSegment struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Filter SegmentFilter `json:"filter"`
}

func saveSegment(tx *sql.Tx, in SavedSegment) (SavedSegment, error) {
	if !idPattern.MatchString(in.ID) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 {
		return in, errors.New("lowercase id and name required")
	}
	b, _ := json.Marshal(in)
	_, e := tx.Exec("INSERT INTO segments(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", in.ID, b)
	return in, e
}

func (s *Store) Segments() ([]SavedSegment, error) {
	rows, e := s.DB.Query("SELECT payload FROM segments ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []SavedSegment{}
	for rows.Next() {
		var raw []byte
		var g SavedSegment
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &g) == nil {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

type SegmentMember struct {
	OpportunityID string  `json:"opportunity_id"`
	Title         string  `json:"title"`
	EntityID      string  `json:"entity_id,omitempty"`
	Owner         string  `json:"owner,omitempty"`
	Category      string  `json:"category"`
	Engagement    float64 `json:"engagement"`
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// RunSegment lists opportunities (and the customers behind them) matching a filter.
func (s *Store) RunSegment(c Config, allow func(string) bool, f SegmentFilter, now time.Time, views ...func(string) bool) ([]SegmentMember, error) {
	deals, e := s.Deals()
	if e != nil {
		return nil, e
	}
	scores, e := s.leadScores(c, allow, now, views...)
	if e != nil {
		return nil, e
	}
	byOpp := map[string]LeadScore{}
	for _, x := range scores {
		if x.OpportunityID != "" {
			byOpp[x.OpportunityID] = x
		}
	}
	bought := map[string]map[string]bool{}
	if len(f.Bought) > 0 || len(f.NotBought) > 0 {
		ps, e := s.purchases(allow)
		if e != nil {
			return nil, e
		}
		for _, p := range ps {
			if bought[p.customer] == nil {
				bought[p.customer] = map[string]bool{}
			}
			bought[p.customer][p.product] = true
		}
	}
	npsOf := map[string]string{}
	if len(f.NPS) > 0 {
		latest, e := s.latestNPS(allow, views...)
		if e != nil {
			return nil, e
		}
		for ent, score := range latest {
			npsOf[ent] = npsCategory(score)
		}
	}
	out := []SegmentMember{}
	for _, d := range deals {
		if allow != nil && !allow(d.ID) {
			continue
		}
		cat := categoryOf(d)
		if (len(f.Categories) > 0 && !inList(f.Categories, cat)) || (len(f.Pipelines) > 0 && !inList(f.Pipelines, pipelineOf(d))) ||
			(len(f.Stages) > 0 && !inList(f.Stages, d.Stage)) || (len(f.Owners) > 0 && !inList(f.Owners, d.Owner)) {
			continue
		}
		cust := customerOf(d)
		if len(views) > 0 && views[0] != nil && d.EntityID != "" && !views[0](d.EntityID) {
			continue
		}
		ok := true
		for _, p := range f.Bought {
			ok = ok && bought[cust][p]
		}
		for _, p := range f.NotBought {
			ok = ok && !bought[cust][p]
		}
		if len(f.NPS) > 0 && !inList(f.NPS, npsOf[cust]) {
			ok = false
		}
		ls := byOpp[d.ID]
		if len(f.FirstChannels) > 0 && !inList(f.FirstChannels, ls.FirstChannel) {
			ok = false
		}
		if f.MinEngagement > 0 && ls.Score < f.MinEngagement {
			ok = false
		}
		if f.Consent && !ls.Consent {
			ok = false
		}
		if f.CreatedWithin > 0 {
			var at string
			s.DB.QueryRow("SELECT min(at) FROM stage_history WHERE deal_id=?", d.ID).Scan(&at)
			if t, e := time.Parse(time.RFC3339Nano, at); e != nil || now.Sub(t) > time.Duration(f.CreatedWithin)*24*time.Hour {
				ok = false
			}
		}
		if ok {
			out = append(out, SegmentMember{d.ID, d.Title, d.EntityID, d.Owner, cat, ls.Score})
		}
	}
	return out, nil
}

// ---------- Journeys ----------

type JourneyStep struct {
	WaitDays int    `json:"wait_days" jsonschema:"Days after enrollment (step 1) or after the previous step"`
	Channel  string `json:"channel" jsonschema:"Channel your agent will use (email, whatsapp, linkedin...)"`
	Purpose  string `json:"purpose" jsonschema:"What this message must achieve; the agent writes it with the playbook and voice"`
	Template string `json:"template,omitempty" jsonschema:"Optional template or playbook reference"`
}

type Journey struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Steps       []JourneyStep `json:"steps"`
	ExitOnReply *bool         `json:"exit_on_reply,omitempty" jsonschema:"Leave the journey when the person replies (default true)"`
	ExitStages  []string      `json:"exit_on_categories,omitempty" jsonschema:"Leave when the opportunity becomes won or lost (default [won, lost])"`
}

func saveJourney(tx *sql.Tx, in Journey) (Journey, error) {
	if !idPattern.MatchString(in.ID) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 || len(in.Steps) == 0 || len(in.Steps) > 20 {
		return in, errors.New("lowercase id, name and 1..20 steps required")
	}
	for _, st := range in.Steps {
		if st.WaitDays < 0 || st.WaitDays > 365 || !Channels[st.Channel] || strings.TrimSpace(st.Purpose) == "" || len(st.Purpose) > 1000 || len(st.Template) > 300 {
			return in, errors.New("each step needs wait_days 0..365, a supported channel and a purpose (max 1000)")
		}
	}
	if len(in.ExitStages) == 0 {
		in.ExitStages = []string{"won", "lost"}
	}
	b, _ := json.Marshal(in)
	_, e := tx.Exec("INSERT INTO journeys(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", in.ID, b)
	return in, e
}

func journeyFrom(q snapshotQuery, id string) (Journey, error) {
	var raw []byte
	var j Journey
	if e := q.QueryRow("SELECT payload FROM journeys WHERE id=?", id).Scan(&raw); e != nil {
		return j, errors.New("journey not found")
	}
	return j, json.Unmarshal(raw, &j)
}

func (s *Store) Journeys() ([]Journey, error) {
	rows, e := s.DB.Query("SELECT payload FROM journeys ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Journey{}
	for rows.Next() {
		var raw []byte
		var j Journey
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &j) == nil {
			out = append(out, j)
		}
	}
	return out, rows.Err()
}

type EnrollInput struct {
	JourneyID     string `json:"journey_id"`
	Recipient     string `json:"recipient" jsonschema:"Email, phone or handle the journey will message"`
	OpportunityID string `json:"opportunity_id,omitempty"`
	EntityID      string `json:"entity_id,omitempty"`
}

var ErrNoConsent = errors.New("no marketing consent recorded for this person")

func enrollJourney(tx *sql.Tx, c Config, in EnrollInput, now time.Time) (map[string]any, error) {
	j, e := journeyFrom(tx, in.JourneyID)
	if e != nil {
		return nil, e
	}
	if strings.TrimSpace(in.Recipient) == "" || len(in.Recipient) > 500 {
		return nil, errors.New("recipient required")
	}
	if blockedRecipient(tx, in.Recipient) {
		return nil, ErrOptedOut
	}
	if in.OpportunityID != "" {
		if _, e = dealFrom(tx, in.OpportunityID); e != nil {
			return nil, errors.New("opportunity not found")
		}
		if blockedOpportunity(tx, in.OpportunityID) {
			return nil, ErrTakeover
		}
	}
	lead := recipientKey(in.Recipient)
	if c.Marketing.consentRequired() {
		var m int
		if tx.QueryRow("SELECT marketing FROM consents WHERE lead_key=?", lead).Scan(&m) != nil || m != 1 {
			return nil, ErrNoConsent
		}
	}
	id := newID()
	due := now.AddDate(0, 0, j.Steps[0].WaitDays).Unix()
	if _, e = tx.Exec("INSERT INTO enrollments(id,journey_id,lead_key,recipient,opportunity_id,entity_id,step,next_due,state,reason,enrolled_at) VALUES(?,?,?,?,?,?,0,?,'active','',?)",
		id, j.ID, lead, in.Recipient, in.OpportunityID, in.EntityID, due, now.Format(time.RFC3339Nano)); e != nil {
		if strings.Contains(e.Error(), "UNIQUE") {
			return nil, errors.New("this person is already active in the journey")
		}
		return nil, e
	}
	return map[string]any{"enrollment_id": id, "journey_id": j.ID, "first_step_due": time.Unix(due, 0).UTC().Format(time.RFC3339)}, nil
}

type DueStep struct {
	EnrollmentID  string      `json:"enrollment_id"`
	JourneyID     string      `json:"journey_id"`
	Step          int         `json:"step" jsonschema:"1-based"`
	Of            int         `json:"of"`
	Recipient     string      `json:"recipient"`
	OpportunityID string      `json:"opportunity_id,omitempty"`
	EntityID      string      `json:"entity_id,omitempty"`
	Detail        JourneyStep `json:"detail"`
}

type enrollment struct {
	id, journey, lead, recipient, opp, ent, enrolled string
	step                                             int
}

// exitReason checks whether an active enrollment must stop.
func exitReason(q snapshotQuery, j Journey, en enrollment) string {
	if blockedRecipient(q, en.recipient) {
		return "opted_out"
	}
	if j.ExitOnReply == nil || *j.ExitOnReply {
		var n int
		q.QueryRow("SELECT count(*) FROM responses WHERE recipient_key=? AND kind IN ('reply','meeting_booked','optout') AND at>=?", en.lead, en.enrolled).Scan(&n)
		if n > 0 {
			return "replied"
		}
	}
	if en.opp != "" {
		if d, e := dealFrom(q, en.opp); e == nil && inList(j.ExitStages, categoryOf(d)) {
			return "opportunity_" + categoryOf(d)
		}
	}
	return ""
}

func loadEnrollments(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, where string, args ...any) ([]enrollment, error) {
	rows, e := q.Query("SELECT id,journey_id,lead_key,recipient,opportunity_id,entity_id,step,enrolled_at FROM enrollments WHERE "+where, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []enrollment{}
	for rows.Next() {
		var en enrollment
		if e = rows.Scan(&en.id, &en.journey, &en.lead, &en.recipient, &en.opp, &en.ent, &en.step, &en.enrolled); e != nil {
			return nil, e
		}
		out = append(out, en)
	}
	return out, rows.Err()
}

// JourneySteps lists the steps due now; enrollments that must stop are reported
// (and closed by op=advance with exit).
func (s *Store) JourneySteps(allow func(string) bool, now time.Time) (map[string]any, error) {
	return s.JourneyStepsWithPolicy(Config{}, allow, now)
}

func (s *Store) JourneyStepsWithPolicy(c Config, allow func(string) bool, now time.Time, entityViews ...func(string) bool) (map[string]any, error) {
	ens, e := loadEnrollments(s.DB, "state='active' AND next_due<=? ORDER BY next_due", now.Unix())
	if e != nil {
		return nil, e
	}
	due, stop := []DueStep{}, []map[string]string{}
	for _, en := range ens {
		if en.ent != "" && len(entityViews) > 0 && entityViews[0] != nil && !entityViews[0](en.ent) {
			continue
		}
		if en.opp != "" && allow != nil && !allow(en.opp) {
			continue
		}
		j, e := journeyFrom(s.DB, en.journey)
		if e != nil {
			continue
		}
		if c.Marketing.consentRequired() {
			var consent int
			if s.DB.QueryRow("SELECT marketing FROM consents WHERE lead_key=?", en.lead).Scan(&consent) != nil || consent != 1 {
				stop = append(stop, map[string]string{"enrollment_id": en.id, "reason": "no_consent"})
				continue
			}
		}
		if r := exitReason(s.DB, j, en); r != "" {
			stop = append(stop, map[string]string{"enrollment_id": en.id, "reason": r})
			continue
		}
		if en.opp != "" && blockedOpportunity(s.DB, en.opp) {
			continue
		}
		if en.step >= len(j.Steps) {
			continue
		}
		due = append(due, DueStep{en.id, j.ID, en.step + 1, len(j.Steps), en.recipient, en.opp, en.ent, j.Steps[en.step]})
	}
	return map[string]any{"due": due, "must_exit": stop,
		"instruction": "For each due step, plan the message with crm_actions op=plan (tags.sequence = journey id) and then call op=advance with the action_id. Close must_exit rows with op=advance exit=true."}, nil
}

type AdvanceInput struct {
	EnrollmentID string `json:"enrollment_id"`
	ActionID     string `json:"action_id,omitempty" jsonschema:"Planned action for this step"`
	Skip         bool   `json:"skip,omitempty" jsonschema:"Skip this step without sending"`
	Exit         bool   `json:"exit,omitempty" jsonschema:"Leave the journey"`
	Reason       string `json:"reason,omitempty"`
}

func advanceJourney(tx *sql.Tx, in AdvanceInput, now time.Time, configs ...Config) (map[string]any, error) {
	ens, e := loadEnrollments(tx, "id=?", in.EnrollmentID)
	if e != nil || len(ens) == 0 {
		return nil, errors.New("enrollment not found")
	}
	en := ens[0]
	var state string
	tx.QueryRow("SELECT state FROM enrollments WHERE id=?", en.id).Scan(&state)
	if state != "active" {
		return nil, errors.New("enrollment is not active")
	}
	if len(in.Reason) > 300 {
		return nil, errors.New("reason max 300")
	}
	j, e := journeyFrom(tx, en.journey)
	if e != nil {
		return nil, e
	}
	if in.Exit {
		_, e = tx.Exec("UPDATE enrollments SET state='exited',reason=? WHERE id=?", firstNonEmptyString(in.Reason, "exited"), en.id)
		return map[string]any{"state": "exited"}, e
	}
	if !in.Skip {
		c := Config{}
		if len(configs) > 0 {
			c = configs[0]
		}
		if c.Marketing.consentRequired() {
			var consent int
			if tx.QueryRow("SELECT marketing FROM consents WHERE lead_key=?", en.lead).Scan(&consent) != nil || consent != 1 {
				return nil, ErrNoConsent
			}
		}
		if reason := exitReason(tx, j, en); reason != "" {
			return nil, errors.New("journey must exit: " + reason)
		}
		if en.opp != "" && blockedOpportunity(tx, en.opp) {
			return nil, ErrTakeover
		}
	}
	if in.ActionID == "" && !in.Skip {
		return nil, errors.New("action_id of the planned message, or skip=true")
	}
	if in.ActionID != "" {
		action, err := actionFrom(tx, in.ActionID)
		if err != nil {
			return nil, errors.New("action not found")
		}
		if en.step >= len(j.Steps) || recipientKey(action.Input.Recipient) != en.lead || (en.opp != "" && action.Input.OpportunityID != en.opp) || action.Input.Channel != j.Steps[en.step].Channel {
			return nil, errors.New("action must match the journey recipient, opportunity and step channel")
		}
	}
	next := en.step + 1
	if next >= len(j.Steps) {
		_, e = tx.Exec("UPDATE enrollments SET step=?,state='completed',reason='completed' WHERE id=?", next, en.id)
		return map[string]any{"state": "completed"}, e
	}
	due := now.AddDate(0, 0, j.Steps[next].WaitDays).Unix()
	_, e = tx.Exec("UPDATE enrollments SET step=?,next_due=? WHERE id=?", next, due, en.id)
	return map[string]any{"state": "active", "next_step": next + 1, "next_due": time.Unix(due, 0).UTC().Format(time.RFC3339)}, e
}

// EnrollmentOpportunity returns the opportunity an enrollment belongs to ("" if none).
func (s *Store) EnrollmentOpportunity(id string) (string, error) {
	ens, e := loadEnrollments(s.DB, "id=?", id)
	if e != nil || len(ens) == 0 {
		return "", errors.New("enrollment not found")
	}
	return ens[0].opp, nil
}

// Fail-closed wrappers: a lookup error counts as blocked.
func blockedRecipient(q snapshotQuery, r string) bool {
	v, e := optedOut(q, r)
	return v || e != nil
}

func blockedOpportunity(q snapshotQuery, id string) bool {
	v, e := takenOver(q, id)
	return v || e != nil
}
