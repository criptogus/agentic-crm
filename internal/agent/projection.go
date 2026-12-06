package agent

import (
	"errors"
	"path"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// BrainProjection limits what one agent sees of the brain, without copying data:
// which folders, which tags are excluded and which metadata fields (and whether
// the note body) are returned. Owner-controlled in policy.json.
type BrainProjection struct {
	AllowFolders []string            `json:"allow_folders,omitempty" jsonschema:"Brain-relative folders this agent may read; empty means every mapped folder"`
	DenyFolders  []string            `json:"deny_folders,omitempty" jsonschema:"Brain-relative folders this agent may never read"`
	DenyIDs      []string            `json:"deny_ids,omitempty" jsonschema:"Exact entity IDs that are invisible"`
	DenyValues   map[string][]string `json:"deny_values,omitempty" jsonschema:"Frontmatter values that make an entity invisible"`
	DenyTags     []string            `json:"deny_tags,omitempty" jsonschema:"Entities carrying any of these tags are invisible"`
	Fields       []string            `json:"fields,omitempty" jsonschema:"Metadata fields returned; include \"body\" to return note text. Empty means the default safe set and body"`
}

func validateProjection(p *BrainProjection) error {
	if p == nil {
		return nil
	}
	if len(p.AllowFolders) > 50 || len(p.DenyFolders) > 50 || len(p.DenyTags) > 50 || len(p.Fields) > 50 {
		return errors.New("brain projection lists are limited to 50 entries")
	}
	if len(p.DenyIDs) > 1000 {
		return errors.New("deny_ids is limited to 1000 entries")
	}
	if len(p.DenyValues) > 20 {
		return errors.New("deny_values is limited to 20 fields")
	}
	fieldName := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	for field, values := range p.DenyValues {
		if !fieldName.MatchString(field) || len(values) > 50 {
			return errors.New("invalid deny_values field or value count")
		}
	}
	for _, folders := range [][]string{p.AllowFolders, p.DenyFolders} {
		for i, f := range folders {
			f = strings.ReplaceAll(strings.TrimSpace(f), "\\", "/")
			if strings.HasPrefix(f, "/") || (len(f) >= 2 && f[1] == ':') {
				return errors.New("projection folders must be brain-relative")
			}
			for _, part := range strings.Split(f, "/") {
				if part == ".." {
					return errors.New("projection folders must be brain-relative")
				}
			}
			clean := path.Clean(f)
			if clean == "." {
				return errors.New("projection folders must be brain-relative")
			}
			folders[i] = clean
		}
	}
	return nil
}

func tagsOf(meta map[string]any) []string {
	out := []string{}
	switch v := meta["tags"].(type) {
	case []any:
		for _, t := range v {
			if s, ok := t.(string); ok {
				out = append(out, strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "#")))
			}
		}
	case string:
		for _, t := range strings.Split(v, ",") {
			out = append(out, strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#")))
		}
	}
	return out
}

func normalizeValue(s string) string {
	return strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "\"'")))
}

// entityView returns the per-caller filter installed into crm.Config.View.
// The trusted local owner (no policy) sees everything, as before.
func (s Service) entityView() func(crm.Entity) (crm.Entity, bool) {
	if s.Principal == nil {
		return nil
	}
	p := s.Principal.Brain
	readConfidential := s.Principal.Scopes["brain:read_confidential"] == "allow"
	access := s.Brain.Access
	return func(x crm.Entity) (crm.Entity, bool) {
		if access.Confidential(x.Metadata) && !readConfidential {
			return x, false
		}
		if p == nil {
			return x, true
		}
		src := path.Clean(strings.ReplaceAll(x.Source, "\\", "/"))
		for _, f := range p.DenyFolders {
			if src == f || strings.HasPrefix(src, f+"/") {
				return x, false
			}
		}
		for _, id := range p.DenyIDs {
			if x.ID == id {
				return x, false
			}
		}
		for field, denied := range p.DenyValues {
			var values []string
			switch v := x.Metadata[field].(type) {
			case string:
				values = []string{v}
			case []string:
				values = v
			case []any:
				for _, item := range v {
					if value, ok := item.(string); ok {
						values = append(values, value)
					}
				}
			}
			for _, value := range values {
				for _, d := range denied {
					if normalizeValue(value) == normalizeValue(d) {
						return x, false
					}
				}
			}
		}
		if len(p.AllowFolders) > 0 {
			ok := false
			for _, f := range p.AllowFolders {
				if src == f || strings.HasPrefix(src, f+"/") {
					ok = true
					break
				}
			}
			if !ok {
				return x, false
			}
		}
		if len(p.DenyTags) > 0 {
			for _, t := range tagsOf(x.Metadata) {
				for _, d := range p.DenyTags {
					if t == strings.ToLower(strings.TrimPrefix(d, "#")) {
						return x, false
					}
				}
			}
		}
		if len(p.Fields) > 0 {
			keep := map[string]bool{"id": true, "type": true, "title": true, "name": true}
			body := false
			for _, f := range p.Fields {
				if f == "body" {
					body = true
				} else {
					keep[f] = true
				}
			}
			meta := map[string]any{}
			for k, v := range x.Metadata {
				if keep[k] {
					meta[k] = v
				}
			}
			x.Metadata = meta
			if !body {
				x.Content = ""
			}
		}
		return x, true
	}
}

// withView returns a copy of the service whose brain reads apply the caller view.
func (s Service) withView() Service {
	if s.Principal != nil && s.Brain.View == nil {
		s.Brain.View = s.entityView()
	}
	return s
}

var auditFailures atomic.Int64

// entityVisible reports whether an entity ID is visible through the caller view.
func (s Service) entityVisible(id string) bool {
	if s.Brain.View == nil {
		return true
	}
	scan, e := crm.ScanBrain(s.Brain)
	if e != nil {
		return false
	}
	for _, x := range scan.Entities {
		if x.ID == id {
			return true
		}
	}
	return false
}

// auditRecordIDs traverses response containers, never arbitrary metadata or text.
// Only known domain record types contribute identifiers.
func auditRecordIDs(value any, ids map[string]bool) {
	add := func(id string) {
		if id != "" {
			ids[id] = true
		}
	}
	switch v := value.(type) {
	case PageResult:
		auditRecordIDs(v.Items, ids)
	case EntitySummary:
		add(v.ID)
	case EntityContext:
		add(v.Entity.ID)
	case crm.Entity:
		add(v.ID)
	case crm.CACReconciliation:
		add(v.EvidenceID)
		add(v.SnapshotID)
	case crm.LTVMonitor:
		add(v.EvidenceID)
		add(v.EvaluationEvidenceID)
		add(v.ModelID)
	case crm.LTVForecast:
		add(v.EvidenceID)
		add(v.ModelID)
	case crm.EvidenceReceipt:
		add(v.ID)
	case crm.EconomicsSnapshot:
		add(v.ID)
	case crm.CommercialAnalytics:
		add(v.Customer)
	case crm.RelationshipReport:
		add(v.EntityID)
		for _, o := range v.Observations {
			add(o.Input.SubjectID)
			add(o.ID)
			for _, ev := range o.Input.Evidence {
				add(ev.ID)
			}
		}
		for _, e := range v.Evidence {
			add(e.SourceID)
		}
	case crm.RecommendationsReport:
		add(v.Customer)
		for _, recommendation := range v.Recommendations {
			for _, id := range recommendation.EvidenceEventIDs {
				add(id)
			}
		}
	case crm.CommercialHistory:
		add(v.Customer)
		for _, event := range v.Events {
			add(event.ID)
			add(event.Input.OpportunityID)
			add(event.Input.Customer)
			add(event.Input.Beneficiary)
			for _, id := range event.BuyingContacts {
				add(id)
			}
			for _, ev := range event.Input.Evidence {
				add(ev.ID)
			}
		}
	case crm.ProductHistoryReport:
		add(v.Customer)
		for _, r := range v.Rows {
			add(r.OpportunityID)
			add(r.QuoteID)
		}
	case crm.Quote:
		add(v.ID)
		add(v.OpportunityID)
	case crm.Forecast:
		auditRecordIDs(v.Opportunities, ids)
		auditRecordIDs(v.Unscheduled, ids)
	case crm.ForecastLine:
		add(v.OpportunityID)
	case crm.SegmentMember:
		add(v.OpportunityID)
		add(v.EntityID)
	case crm.DueStep:
		add(v.EnrollmentID)
		add(v.OpportunityID)
		add(v.EntityID)
	case crm.LeadScore:
		add(v.OpportunityID)
	case crm.Deal:
		add(v.ID)
	case crm.Source:
		add(v.ID)
	case crm.Commitment:
		add(v.ID)
	case crm.Action:
		add(v.ID)
	case OwnerReport:
		auditRecordIDs(v.WaitingForYou, ids)
		auditRecordIDs(v.LatePromises, ids)
		auditRecordIDs(v.NextActionsDue, ids)
	case OwnerReportItem:
		add(v.ID)
		add(v.Opportunity)
	case Panel:
		auditRecordIDs(v.Digest, ids)
		auditRecordIDs(v.TriageQueue, ids)
	case crm.TriageItem:
		add(v.ID)
	case crm.Task:
		add(v.ID)
	case crm.Signal:
		add(v.ID)
	case crm.Insight:
		add(v.ID)
	case crm.Recommendation:
		add(v.OpportunityID)
	case crm.ContextSource:
		add(v.ID)
	case crm.TimelineItem:
		add(v.RefID)
		add(v.OpportunityID)
	case crm.EventBatch:
		auditRecordIDs(v.Events, ids)
	case crm.Event:
		add(v.RecordID)
	case map[string]any:
		for _, item := range v {
			auditRecordIDs(item, ids)
		}
	default:
		items := reflect.ValueOf(value)
		if items.IsValid() && items.Kind() == reflect.Slice {
			for i := 0; i < items.Len(); i++ {
				auditRecordIDs(items.Index(i).Interface(), ids)
			}
		}
	}
}

func (s Service) eventVisible(ev crm.Event, allow func(string) bool) bool {
	if ev.Operation == "save_task" {
		task, err := s.Store.Task(ev.RecordID)
		return err == nil && s.taskVisible(task, allow)
	}
	if ev.Operation == "add_triage" || ev.Operation == "assign_triage" || ev.Operation == "resolve_triage" {
		item, err := s.Store.TriageItem(ev.RecordID)
		return err == nil && s.triageVisible(item)
	}
	if ev.Operation == "save_entity" {
		return s.entityVisible(ev.RecordID)
	}
	if ev.Operation == "record_source" {
		source, err := s.Store.Source(ev.RecordID)
		if err != nil || !s.canSeeSource(source) {
			return false
		}
	}
	opportunity, err := s.Store.EventOpportunity(ev)
	if err != nil {
		return false
	}
	return opportunity == "" || allow == nil || allow(opportunity)
}
