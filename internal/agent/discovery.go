package agent

import "github.com/modelcontextprotocol/go-sdk/mcp"

// Discovery is a relevance filter, never an authorization boundary. Calls still
// enforce their operation-specific scopes, visibility and approval policy.
var discoveryScopes = map[string][]string{
	"crm_search": {"brain:read"}, "crm_get_entity": {"brain:read"}, "crm_save_entity": {"brain:write"},
	"crm_list_opportunities": {"opportunities:read"}, "crm_save_opportunity": {"opportunities:write"},
	"crm_get_context": {"opportunities:read", "brain:read", "sources:read"},
	"crm_sources":     {"sources:read", "sources:write"}, "crm_commitments": {"commitments:read", "commitments:write"},
	"crm_actions": {"actions:read", "actions:plan", "actions:work", "actions:dispatch", "approvals:grant"},
	"crm_tasks":   {"tasks:read", "tasks:write"}, "crm_signals": {"signals:read", "automation:write"},
	"crm_insights": {"intelligence:read", "intelligence:write"},
	"crm_reports":  {"analytics:read", "health:read", "audit:read", "commitments:read"}, "crm_events": {"events:read", "audit:read"},
	"crm_backups":   {"backups:read", "backups:run", "backups:write"},
	"crm_contacts":  {"contacts:read", "contacts:write"},
	"crm_learning":  {"learning:read", "learning:write"},
	"crm_revenue":   {"revenue:read", "revenue:write"},
	"crm_marketing": {"marketing:read", "marketing:write"},
}

func (s Service) toolDiscoverable(name string) bool {
	if s.Principal == nil || name == "crm_status" {
		return true
	}
	if name == "crm_contacts" && s.Principal.Scopes["opportunities:manage"] == "allow" && s.Principal.Scopes["brain:read"] == "allow" {
		return true
	}
	for _, scope := range discoveryScopes[name] {
		if s.Principal.Scopes[scope] == "allow" {
			return true
		}
	}
	return false
}

func filterMCPTools(server *mcp.Server, names []string) {
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	for _, name := range Names {
		if !allowed[name] {
			server.RemoveTools(name)
		}
	}
}
