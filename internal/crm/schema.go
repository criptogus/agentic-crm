package crm

// Owner-configurable pipelines, stages and custom fields. Every stage belongs to
// one category (open, won, lost) so analytics, playbooks and follow-through keep
// working whatever a company names its stages. The schema lives in the
// owner-controlled config.json, never in brain notes or tool arguments.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

type Stage struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category" jsonschema:"open, won or lost"`
}
type Pipeline struct {
	ID     string  `json:"id"`
	Name   string  `json:"name,omitempty"`
	Kind   string  `json:"kind,omitempty" jsonschema:"sales (default) or account for post-sale customer lifecycles"`
	Stages []Stage `json:"stages"`
}
type FieldDef struct {
	Key             string   `json:"key"`
	Label           string   `json:"label,omitempty"`
	Type            string   `json:"type" jsonschema:"text, number, date, enum, boolean or money"`
	Options         []string `json:"options,omitempty"`
	Required        bool     `json:"required,omitempty"`
	Pipelines       []string `json:"pipelines,omitempty" jsonschema:"Pipeline IDs this field applies to; empty means all"`
	AlertDaysBefore *int     `json:"alert_days_before,omitempty" jsonschema:"Date fields only: publish a signal this many days before the date while the opportunity is open"`
}
type Schema struct {
	Pipelines []Pipeline `json:"pipelines,omitempty"`
	Fields    []FieldDef `json:"fields,omitempty"`
}
type Money struct {
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
}

var DefaultPipeline = Pipeline{ID: "default", Name: "Sales", Kind: "sales", Stages: []Stage{
	{"lead", "Lead", "open"}, {"qualified", "Qualified", "open"}, {"proposal", "Proposal", "open"}, {"won", "Won", "won"}, {"lost", "Lost", "lost"},
}}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,49}$`)
var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Effective returns the configured schema with the default pipeline included
// unless the owner redefines "default".
func (c Config) Effective() Schema {
	s := Schema{}
	if c.Schema != nil {
		s = *c.Schema
	}
	for _, p := range s.Pipelines {
		if p.ID == "default" {
			return s
		}
	}
	s.Pipelines = append([]Pipeline{DefaultPipeline}, s.Pipelines...)
	return s
}

func ValidateSchema(s Schema) error {
	if len(s.Pipelines) > 20 || len(s.Fields) > 100 {
		return errors.New("schema allows at most 20 pipelines and 100 fields")
	}
	pipes := map[string]bool{}
	for _, p := range s.Pipelines {
		if !idPattern.MatchString(p.ID) || pipes[p.ID] || len(p.Name) > 100 {
			return fmt.Errorf("invalid or duplicate pipeline id %q (lowercase, digits, underscore)", p.ID)
		}
		if p.Kind != "" && p.Kind != "sales" && p.Kind != "account" {
			return fmt.Errorf("pipeline %s: kind must be sales or account", p.ID)
		}
		pipes[p.ID] = true
		if len(p.Stages) < 2 || len(p.Stages) > 20 {
			return fmt.Errorf("pipeline %s needs 2..20 stages", p.ID)
		}
		seen, cats := map[string]bool{}, map[string]bool{}
		for _, st := range p.Stages {
			if !idPattern.MatchString(st.ID) || seen[st.ID] || len(st.Name) > 100 {
				return fmt.Errorf("pipeline %s: invalid or duplicate stage %q", p.ID, st.ID)
			}
			if st.Category != "open" && st.Category != "won" && st.Category != "lost" {
				return fmt.Errorf("pipeline %s stage %s: category must be open, won or lost", p.ID, st.ID)
			}
			seen[st.ID], cats[st.Category] = true, true
		}
		if !cats["open"] {
			return fmt.Errorf("pipeline %s needs at least one open stage", p.ID)
		}
	}
	keys := map[string]bool{}
	for _, f := range s.Fields {
		if !idPattern.MatchString(f.Key) || keys[f.Key] || len(f.Label) > 100 {
			return fmt.Errorf("invalid or duplicate field key %q", f.Key)
		}
		keys[f.Key] = true
		switch f.Type {
		case "text", "number", "date", "boolean", "money":
			if len(f.Options) > 0 {
				return fmt.Errorf("field %s: options only for enum", f.Key)
			}
		case "enum":
			if len(f.Options) < 1 || len(f.Options) > 50 {
				return fmt.Errorf("field %s: enum needs 1..50 options", f.Key)
			}
		default:
			return fmt.Errorf("field %s: unsupported type %q", f.Key, f.Type)
		}
		if f.AlertDaysBefore != nil && (*f.AlertDaysBefore < 0 || *f.AlertDaysBefore > 365 || f.Type != "date") {
			return fmt.Errorf("field %s: alert_days_before is 0..365 and only for date fields", f.Key)
		}
		for _, p := range f.Pipelines {
			if !pipes[p] && p != "default" {
				return fmt.Errorf("field %s references unknown pipeline %s", f.Key, p)
			}
		}
	}
	return nil
}

func (s Schema) pipeline(id string) (Pipeline, bool) {
	for _, p := range s.Pipelines {
		if p.ID == id {
			return p, true
		}
	}
	return Pipeline{}, false
}
func (f FieldDef) appliesTo(pipeline string) bool {
	if len(f.Pipelines) == 0 {
		return true
	}
	for _, p := range f.Pipelines {
		if p == pipeline {
			return true
		}
	}
	return false
}

// applySchema validates pipeline, stage and fields and sets the derived category.
// Callers must run it on every write so a client cannot choose the category.
func applySchema(s Schema, d *Deal) error {
	if d.Pipeline == "" {
		d.Pipeline = "default"
	}
	p, ok := s.pipeline(d.Pipeline)
	if !ok {
		return errors.New("unknown pipeline; read crm_schema")
	}
	d.Category = ""
	for _, st := range p.Stages {
		if st.ID == d.Stage {
			d.Category = st.Category
		}
	}
	if d.Category == "" {
		return errors.New("invalid stage for pipeline " + p.ID + "; read crm_schema")
	}
	defs := map[string]FieldDef{}
	for _, f := range s.Fields {
		if f.appliesTo(d.Pipeline) {
			defs[f.Key] = f
		}
	}
	for k, v := range d.Fields {
		f, ok := defs[k]
		if !ok {
			return fmt.Errorf("unknown field %q for pipeline %s", k, d.Pipeline)
		}
		norm, e := checkField(f, v)
		if e != nil {
			return e
		}
		if norm == nil {
			delete(d.Fields, k)
		} else {
			d.Fields[k] = norm
		}
	}
	for _, f := range defs {
		if f.Required {
			if _, ok := d.Fields[f.Key]; !ok {
				return fmt.Errorf("required field %q missing", f.Key)
			}
		}
	}
	if len(d.Fields) == 0 {
		d.Fields = nil
	}
	return nil
}

func checkField(f FieldDef, v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	bad := func(want string) error { return fmt.Errorf("field %s must be %s", f.Key, want) }
	switch f.Type {
	case "text":
		s, ok := v.(string)
		if !ok || len(s) > 2000 {
			return nil, bad("text up to 2000 bytes")
		}
		return s, nil
	case "number":
		n, ok := v.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, bad("a number")
		}
		return n, nil
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return nil, bad("true or false")
		}
		return b, nil
	case "date":
		s, ok := v.(string)
		if _, e := time.Parse("2006-01-02", s); !ok || e != nil {
			return nil, bad("a YYYY-MM-DD date")
		}
		return s, nil
	case "enum":
		s, ok := v.(string)
		if !ok {
			return nil, bad("one of " + strings.Join(f.Options, ", "))
		}
		for _, o := range f.Options {
			if o == s {
				return s, nil
			}
		}
		return nil, bad("one of " + strings.Join(f.Options, ", "))
	case "money":
		raw, _ := json.Marshal(v)
		var m struct {
			Amount   *int64  `json:"amount_minor"`
			Currency *string `json:"currency"`
		}
		d := json.NewDecoder(strings.NewReader(string(raw)))
		d.DisallowUnknownFields()
		if e := d.Decode(&m); e != nil || m.Amount == nil || *m.Amount < 0 || m.Currency == nil || !currencyPattern.MatchString(*m.Currency) {
			return nil, bad(`{"amount_minor": nonnegative integer, "currency": "ABC"}`)
		}
		return map[string]any{"amount_minor": *m.Amount, "currency": *m.Currency}, nil
	}
	return nil, bad("valid")
}

// HistoricalImportField is the custom field (define it as a text field in
// config.json schema.fields) that marks an opportunity as part of a bulk
// historical load. Reports show marked opportunities apart, outside the active
// funnel, so a load stamped with the import date does not read as this week's
// activity.
const HistoricalImportField = "import_batch"

// IsHistoricalImport reports whether the opportunity carries a non-empty
// import_batch value.
func IsHistoricalImport(d Deal) bool {
	v, _ := d.Fields[HistoricalImportField].(string)
	return strings.TrimSpace(v) != ""
}

// categoryOf works for records written before schemas existed.
func categoryOf(d Deal) string {
	if d.Category != "" {
		return d.Category
	}
	switch d.Stage {
	case "won":
		return "won"
	case "lost":
		return "lost"
	}
	return "open"
}

// dateAlerts lists date fields due within their alert window for an open deal.
func dateAlerts(s Schema, d Deal, now time.Time) []string {
	if categoryOf(d) != "open" {
		return nil
	}
	out := []string{}
	for _, f := range s.Fields {
		if f.AlertDaysBefore == nil || !f.appliesTo(pipelineOf(d)) {
			continue
		}
		v, _ := d.Fields[f.Key].(string)
		if v == "" {
			continue
		}
		limit := now.UTC().AddDate(0, 0, *f.AlertDaysBefore).Format("2006-01-02")
		if v <= limit {
			out = append(out, f.Key)
		}
	}
	return out
}
func pipelineOf(d Deal) string {
	if d.Pipeline == "" {
		return "default"
	}
	return d.Pipeline
}
