package agent

import (
	"errors"
	"path"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// BrainProjection limits what one agent sees of the brain, without copying data:
// which folders, which tags are excluded and which metadata fields (and whether
// the note body) are returned. Owner-controlled in policy.json.
type BrainProjection struct {
	AllowFolders []string `json:"allow_folders,omitempty" jsonschema:"Brain-relative folders this agent may read; empty means every mapped folder"`
	DenyTags     []string `json:"deny_tags,omitempty" jsonschema:"Entities carrying any of these tags are invisible"`
	Fields       []string `json:"fields,omitempty" jsonschema:"Metadata fields returned; include \"body\" to return note text. Empty means the default safe set and body"`
}

func validateProjection(p *BrainProjection) error {
	if p == nil {
		return nil
	}
	if len(p.AllowFolders) > 50 || len(p.DenyTags) > 50 || len(p.Fields) > 50 {
		return errors.New("brain projection lists are limited to 50 entries")
	}
	for i, f := range p.AllowFolders {
		clean := path.Clean(strings.Trim(strings.ReplaceAll(f, "\\", "/"), "/"))
		if clean == "." || strings.HasPrefix(clean, "..") {
			return errors.New("allow_folders must be brain-relative folders")
		}
		p.AllowFolders[i] = clean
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
		if len(p.AllowFolders) > 0 {
			src := path.Clean(strings.ReplaceAll(x.Source, "\\", "/"))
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
