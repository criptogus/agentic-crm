package agent

import (
	"sort"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// Panel is the single read that aggregates the operational picture — owner
// digest, pipeline, relationship tiers, follow-up closure and the identity
// triage queue — computed from the canonical records at read time. It stores
// nothing of its own, so it can never drift from the underlying data.
type Panel struct {
	GeneratedAt     string           `json:"generated_at"`
	WindowDays      int              `json:"window_days"`
	VisibilityScope string           `json:"visibility_scope"`
	Digest          OwnerReport      `json:"digest" jsonschema:"The owner report: waiting approvals, sent outcomes, late promises, open pipeline, next actions due"`
	FollowUps       PanelFollowUps   `json:"follow_ups"`
	Triage          crm.TriageStats  `json:"triage"`
	TriageQueue     []crm.TriageItem `json:"triage_queue" jsonschema:"Open triage items, oldest first (max 50); full queue via crm_contacts op=triage_list"`
	Tiers           []PanelTier      `json:"tiers" jsonschema:"Visible people/organizations by metadata tier; untiered counted separately"`
	Untiered        int              `json:"untiered_entities"`
	Basis           string           `json:"basis"`
}

type PanelFollowUps struct {
	Status string `json:"status" jsonschema:"ok, or unavailable when no canonical task provider is configured"`
	crm.FollowUpStats
}

type PanelTier struct {
	Tier     string `json:"tier"`
	Entities int    `json:"entities"`
}

func (s Service) panel(days int, allow func(string) bool) (Panel, error) {
	if days == 0 {
		days = 7
	}
	at := now()
	digest, e := s.ownerReport(days, allow)
	if e != nil {
		return Panel{}, e
	}
	p := Panel{
		GeneratedAt: at.Format(time.RFC3339), WindowDays: days,
		VisibilityScope: digest.VisibilityScope, Digest: digest,
		TriageQueue: []crm.TriageItem{}, Tiers: []PanelTier{},
		Basis: "computed on read from canonical records; nothing is duplicated or cached in the panel",
	}
	// Follow-ups come from the canonical task provider; when none is
	// configured the panel says so instead of inventing an empty queue.
	if tasks, e := s.Store.Tasks(s.Brain); e == nil {
		p.FollowUps = PanelFollowUps{Status: "ok", FollowUpStats: crm.SummarizeFollowUps(tasks, at, days)}
	} else {
		p.FollowUps = PanelFollowUps{Status: "unavailable: " + e.Error()}
	}
	items, e := s.Store.TriageItems("", at)
	if e != nil {
		return Panel{}, e
	}
	p.Triage = crm.SummarizeTriage(items, s.Brain.TriageSLAHours())
	for _, it := range items {
		if it.State == "open" && len(p.TriageQueue) < 50 {
			// The panel is a summary surface: keep the actionable queue
			// fields, leave matching hints to the scoped triage list.
			it.Hint = ""
			p.TriageQueue = append(p.TriageQueue, it)
		}
	}
	scan, e := crm.ScanBrain(s.Brain)
	if e != nil {
		return Panel{}, e
	}
	counts := map[string]int{}
	for _, x := range scan.Entities {
		if x.Kind != "person" && x.Kind != "organization" {
			continue
		}
		tier, _ := x.Metadata["tier"].(string)
		if tier == "" {
			tier, _ = x.Metadata["profile_tier"].(string)
		}
		if tier == "" {
			p.Untiered++
			continue
		}
		counts[tier]++
	}
	for tier, n := range counts {
		p.Tiers = append(p.Tiers, PanelTier{Tier: tier, Entities: n})
	}
	sort.Slice(p.Tiers, func(i, j int) bool { return p.Tiers[i].Tier < p.Tiers[j].Tier })
	return p, nil
}
