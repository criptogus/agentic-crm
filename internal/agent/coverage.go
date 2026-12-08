package agent

import (
	"encoding/json"
	"github.com/criptogus/agentic-crm/internal/crm"
)

// coverage is deliberately on-demand. Agent reports never expose raw scan
// diagnostics, hidden folders, global counts or another principal's grants.
func (s Service) coverage() Result {
	if denied := s.authorizeAll("brain:read", "opportunities:read"); denied != nil {
		return *denied
	}
	scan, err := crm.ScanBrain(s.Brain)
	if err != nil {
		return failure("coverage_unavailable", "Coverage could not be read", "Run the owner doctor command; retry after the source is available")
	}
	if s.Principal == nil {
		return Result{OK: true, Data: crm.BuildCoverage(s.Brain, scan, s.Store, nil, true, nil)}
	}
	visible := len(scan.Entities)
	deals, err := s.Store.Deals()
	if err != nil {
		return failure("coverage_unavailable", "Coverage could not be read", "Run the owner doctor command; retry after the source is available")
	}
	opportunities, imported := 0, 0
	for _, deal := range deals {
		if s.canSeeOwner(deal.Owner) {
			opportunities++
			if deal.ExternalRef != "" {
				imported++
			}
		}
	}
	return Result{OK: true, Data: map[string]any{
		"scope": "caller_visible_only", "visible_to_you": visible,
		"opportunities": opportunities, "imported_opportunities": imported,
		"migration_verification": "unknown", "details": "Owner CLI: crm doctor --workspace DIR",
		"tell_the_human": "This report covers only records this agent may read. The owner must compare the source inventory with the owner-only doctor report before declaring migration complete.",
	}}
}

func coverageQuery(name string, raw json.RawMessage) bool {
	if name != "crm_status" {
		return false
	}
	var args StatusInput
	return json.Unmarshal(raw, &args) == nil && args.Section == "coverage"
}
