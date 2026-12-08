package agent

import "github.com/criptogus/agentic-crm/internal/crm"

// Match source-linked opportunity identity projection at read and write time.
// Ownership alone cannot authorize a quote involving a hidden buying contact.
func (s Service) evidenceSourceFilter(allow func(string) bool) (func(crm.Source) bool, error) {
	scan, err := crm.ScanBrain(s.Brain)
	if err != nil {
		return nil, err
	}
	entities := map[string]bool{}
	for _, e := range scan.Entities {
		entities[e.ID] = true
	}
	deals, err := s.Store.Deals()
	if err != nil {
		return nil, err
	}
	opportunities := map[string]bool{}
	for _, d := range deals {
		ok := allow == nil || allow(d.ID)
		if d.EntityID != "" && !entities[d.EntityID] {
			ok = false
		}
		for _, id := range d.ContactIDs {
			if !entities[id] {
				ok = false
			}
		}
		opportunities[d.ID] = ok
	}
	return func(src crm.Source) bool {
		if !s.canSeeSource(src) || src.OpportunityID != "" && !opportunities[src.OpportunityID] {
			return false
		}
		for _, id := range src.EntityIDs {
			if !entities[id] {
				return false
			}
		}
		return true
	}, nil
}
