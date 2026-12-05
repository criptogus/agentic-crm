package agent

// Workspace financial snapshots must never be read or replayed through a
// partial entity/opportunity projection, even if the caller knows their ID.
func (s Service) economicsAccess() *Result {
	if !s.Brain.ModuleOn("marketing") || !s.Brain.ModuleOn("revenue") {
		r := failure("module_disabled", "marketing and revenue modules required", "Ask the owner to enable the required modules.")
		return &r
	}
	if denied := s.authorizeAll("analytics:read", "marketing:read", "revenue:read", "brain:read", "brain:read_confidential", "opportunities:read"); denied != nil {
		return denied
	}
	if s.Principal != nil && (s.Principal.Brain != nil || (s.Principal.Visibility != "all" && s.Principal.Visibility != "")) {
		r := failure("forbidden", "unit economics requires unrestricted workspace visibility", "Use an authorized workspace financial principal.")
		return &r
	}
	return nil
}
