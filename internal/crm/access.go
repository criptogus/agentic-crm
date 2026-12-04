package crm

import (
	"errors"
	"strings"
)

// AccessPolicy is owner configuration for which brain records exist for agents at
// all (blocked, hidden statuses) and which need an extra scope (confidential).
// Defaults keep the historical behavior for blocked and hidden records and make
// "confidential" require brain:read_confidential.
type AccessPolicy struct {
	BlockedLevels      []string `json:"blocked_levels,omitempty" jsonschema:"confidentiality values never shown to any agent; default restricted, secret"`
	ConfidentialLevels []string `json:"confidential_levels,omitempty" jsonschema:"values shown only with brain:read_confidential; default confidential"`
	HiddenStatuses     []string `json:"hidden_statuses,omitempty" jsonschema:"status values excluded from the brain; default archived, superseded"`
	ReadAuditRequired  bool     `json:"read_audit_required,omitempty" jsonschema:"withhold audited reads when audit writes fail"`
	ReadAuditDays      int      `json:"read_audit_days,omitempty" jsonschema:"retention of the read audit, default 180 days"`
}

func orDefault(v, d []string) []string {
	if len(v) == 0 {
		return d
	}
	return v
}
func has(list []string, v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, x := range list {
		if strings.ToLower(x) == v {
			return true
		}
	}
	return false
}
func (a AccessPolicy) blocked(level string) bool {
	return level != "" && has(orDefault(a.BlockedLevels, []string{"restricted", "secret"}), level)
}
func (a AccessPolicy) hidden(status string) bool {
	return status != "" && has(orDefault(a.HiddenStatuses, []string{"archived", "superseded"}), status)
}

// Confidential reports whether a record needs brain:read_confidential.
func (a AccessPolicy) Confidential(meta map[string]any) bool {
	level, _ := meta["confidentiality"].(string)
	return level != "" && has(orDefault(a.ConfidentialLevels, []string{"confidential"}), level)
}
func (a AccessPolicy) AuditDays() int {
	if a.ReadAuditDays <= 0 {
		return 180
	}
	return a.ReadAuditDays
}
func validateAccess(a AccessPolicy) error {
	if a.ReadAuditDays < 0 || a.ReadAuditDays > 3650 {
		return errors.New("access.read_audit_days must be 0..3650")
	}
	for _, l := range a.BlockedLevels {
		if has(a.ConfidentialLevels, l) {
			return errors.New("a confidentiality level cannot be both blocked and confidential")
		}
	}
	return nil
}

var KnownModules = []string{"intelligence", "outbound", "tasks", "backups", "reports", "learning", "revenue", "marketing"}

// DefaultOffModules are advanced modules a new workspace does not need on day
// one: they need data a new customer does not have yet. Enable them in
// config.json modules (for example "revenue": true).
var DefaultOffModules = []string{"learning", "revenue", "marketing"}

// ModuleOn reports whether an optional module is enabled. Core modules are on
// unless set false; DefaultOffModules are off unless set true.
func (c Config) ModuleOn(name string) bool {
	if v, ok := c.Modules[name]; ok {
		return v
	}
	return !has(DefaultOffModules, name)
}
func validateModules(m map[string]bool) error {
	for k := range m {
		if !has(KnownModules, k) {
			return errors.New("unknown module " + k + "; known: " + strings.Join(KnownModules, ", "))
		}
	}
	return nil
}
