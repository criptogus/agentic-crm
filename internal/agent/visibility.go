package agent

// People, teams and visibility. Each agent principal can belong to a person and a
// team. Visibility decides which opportunities (and everything attached to them:
// commitments, actions, signals, insights, drafts, timeline, reports) the agent
// can read or reference:
//
//	own  — opportunities owned by agents of the same person, plus unassigned ones
//	team — opportunities owned by agents of the same team, plus unassigned ones
//	all  — everything in the workspace
//
// This is an owner-configured organizational boundary inside one workspace, not
// tenant isolation: workspaces remain the boundary between companies.

import (
	"errors"

	"github.com/criptogus/agentic-crm/internal/crm"
)

var defaultVisibility = map[string]string{"lead_gen": "team", "sdr": "team", "sales": "team", "crm_manager": "all", "approver": "all", "worker": "all"}

type Member struct {
	Agent      string `json:"agent"`
	Role       string `json:"role,omitempty"`
	Person     string `json:"person,omitempty"`
	Team       string `json:"team,omitempty"`
	Visibility string `json:"visibility"`
	// ReadConfidential is used for coverage reports only; never serialized.
	ReadConfidential bool `json:"-"`
}

func (p *Principal) member() Member {
	return Member{Agent: p.ID, Role: p.Role, Person: p.Person, Team: p.Team, Visibility: p.Visibility, ReadConfidential: p.Scopes["brain:read_confidential"] == "allow"}
}

func normalizeVisibility(p *Principal) error {
	if p.Visibility == "" {
		p.Visibility = defaultVisibility[p.Role]
		if p.Visibility == "" {
			p.Visibility = "all"
		}
	}
	if p.Visibility != "own" && p.Visibility != "team" && p.Visibility != "all" {
		return errors.New("visibility must be own, team or all")
	}
	if len(p.Person) > 100 || len(p.Team) > 100 {
		return errors.New("person and team max 100 characters")
	}
	if p.Visibility == "team" && p.Team == "" {
		// Without a team, team visibility would silently mean "everyone with no team".
		p.Visibility = "own"
		if p.Person == "" {
			p.Visibility = "all"
		}
	}
	return nil
}

// canSeeOwner applies the caller's visibility to an opportunity owner (an agent ID).
func (s Service) canSeeOwner(owner string) bool {
	if s.Principal == nil || s.Principal.Visibility == "all" || s.Principal.Visibility == "" || owner == "" || owner == s.Principal.ID {
		return true
	}
	other, ok := s.Principal.directory[owner]
	if !ok {
		// Owner is not a known agent (e.g. legacy or local-owner data): only "all" sees it.
		return false
	}
	switch s.Principal.Visibility {
	case "own":
		return s.Principal.Person != "" && other.Person == s.Principal.Person
	case "team":
		return s.Principal.Team != "" && other.Team == s.Principal.Team
	}
	return false
}

// visibleOpportunities returns the filter for store queries (nil = everything).
func (s Service) visibleOpportunities() (func(string) bool, error) {
	if s.Principal == nil || s.Principal.Visibility == "all" || s.Principal.Visibility == "" {
		return nil, nil
	}
	deals, e := s.Store.Deals()
	if e != nil {
		return nil, e
	}
	ok := map[string]bool{}
	for _, d := range deals {
		if s.canSeeOwner(d.Owner) {
			ok[d.ID] = true
		}
	}
	return func(id string) bool { return ok[id] }, nil
}

func (s Service) canSeeSource(src crm.Source) bool {
	if s.Principal == nil || src.Visibility == "shared" || src.Actor == s.Principal.ID {
		return true
	}
	author, known := s.Principal.directory[src.Actor]
	switch src.Visibility {
	case "private":
		return known && s.Principal.Person != "" && author.Person == s.Principal.Person
	default: // team, and legacy sources without visibility
		if s.Principal.Visibility == "all" && src.Visibility == "" {
			return true
		}
		return known && s.Principal.Team != "" && author.Team == s.Principal.Team
	}
}

type ScoreRow = crm.ScoreRow

func (s Service) scoreboard(groupBy string) ([]ScoreRow, error) {
	if groupBy == "" {
		groupBy = "person"
	}
	if groupBy != "agent" && groupBy != "person" && groupBy != "team" {
		return nil, errors.New("group_by must be agent, person or team")
	}
	groupOf := func(owner string) string {
		if owner == "" {
			return "(unassigned)"
		}
		if groupBy == "agent" || s.Principal == nil {
			return owner
		}
		m, ok := s.Principal.directory[owner]
		if !ok {
			return "(unknown: " + owner + ")"
		}
		if groupBy == "person" {
			return firstNonEmpty(m.Person, "(no person: "+owner+")")
		}
		return firstNonEmpty(m.Team, "(no team)")
	}
	return s.Store.Scoreboard(now(), func(owner string) (string, bool) {
		if !s.canSeeOwner(owner) {
			return "", false
		}
		return groupOf(owner), true
	})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
