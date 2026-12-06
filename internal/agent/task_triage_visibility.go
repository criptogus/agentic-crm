package agent

import "github.com/criptogus/agentic-crm/internal/crm"

func (s Service) taskVisible(task crm.Task, allow func(string) bool) bool {
	if !s.canSeeOwner(task.Owner) {
		return false
	}
	if task.EntityID != "" && !s.entityVisible(task.EntityID) {
		return false
	}
	if task.OpportunityID != "" {
		if allow != nil && !allow(task.OpportunityID) {
			return false
		}
		deal, err := s.Store.Opportunity(task.OpportunityID)
		if err != nil || !s.canSeeOwner(deal.Owner) {
			return false
		}
		if err = crm.ValidateLink(s.Brain, deal); err != nil {
			return false
		}
	}
	return true
}
func (s Service) triageVisible(item crm.TriageItem) bool {
	if !s.canSeeOwner(item.Owner) {
		return false
	}
	if item.ResolvedEntityID != "" && !s.entityVisible(item.ResolvedEntityID) {
		return false
	}
	for _, id := range item.CandidateEntityIDs {
		if !s.entityVisible(id) {
			return false
		}
	}
	return true
}
