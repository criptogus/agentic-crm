package agent

import (
	"sort"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// mergedInto resolves an entity merged into another (crm_contacts op=merge).
func (s Service) mergedInto(id string) (string, bool) {
	merged, e := s.Store.Merges()
	if e != nil || merged[id] == "" {
		return "", false
	}
	return merged[id], true
}

type familyTotal struct {
	Currency string `json:"currency"`
	Open     int    `json:"open_opportunities"`
	Amount   int64  `json:"open_amount_minor"`
}

// accountRollup returns the parent, branches and open pipeline across an
// organization and its branches, counting only opportunities the caller sees.
// It returns nil for people and for organizations with no parent or branches.
// familyVisible reports whether the caller sees any opportunity in the family.
func (s Service) accountRollup(entityID string, visible func(string) bool) (map[string]any, bool, error) {
	scan, e := crm.ScanBrain(s.Brain)
	if e != nil {
		return nil, false, e
	}
	isOrg := false
	for _, x := range scan.Entities {
		if x.ID == entityID && x.Kind == "organization" {
			isOrg = true
		}
	}
	if !isOrg {
		return nil, false, nil
	}
	tree := crm.Account(scan, entityID)
	if tree.Parent == nil && len(tree.Subsidiaries) == 0 {
		return nil, false, nil
	}
	family := map[string]bool{}
	for _, id := range tree.Family {
		family[id] = true
	}
	deals, e := s.Store.Deals()
	if e != nil {
		return nil, false, e
	}
	totals := map[string]*familyTotal{}
	familyVisible := false
	for _, d := range deals {
		if !family[d.EntityID] || !visible(d.ID) {
			continue
		}
		familyVisible = true
		if d.Category != "" && d.Category != "open" {
			continue
		}
		if d.Category == "" && (d.Stage == "won" || d.Stage == "lost") {
			continue
		}
		t := totals[d.Currency]
		if t == nil {
			t = &familyTotal{Currency: d.Currency}
			totals[d.Currency] = t
		}
		t.Open++
		t.Amount += d.Amount
	}
	list := []familyTotal{}
	for _, t := range totals {
		list = append(list, *t)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Currency < list[j].Currency })
	return map[string]any{
		"parent":            tree.Parent,
		"ancestors":         tree.Ancestors,
		"subsidiaries":      tree.Subsidiaries,
		"family_open_total": list,
		"note":              "Totals cover this organization and every branch below it, counting only opportunities you can see.",
	}, familyVisible, nil
}
