package crm

import "time"

// FullProfileReadiness checks local prerequisites, not a host model or connectors.
// An enabled module is not evidence of a configured backup or a delivered message.
type ProfileReadiness struct {
	Name              string          `json:"name"`
	Ready             bool            `json:"configuration_ready"`
	Blockers          []string        `json:"blockers"`
	Modules           map[string]bool `json:"modules"`
	TaskProvider      string          `json:"task_provider"`
	RuntimeValidation string          `json:"runtime_validation"`
	BackupConfigured  bool            `json:"backup_configured"`
	WakeConfigured    bool            `json:"wake_configured"`
}

func (c Config) FullProfileReadiness(scan Scan) ProfileReadiness {
	r := ProfileReadiness{Name: "agent-full", Blockers: []string{}, Modules: map[string]bool{}, TaskProvider: c.TaskMode(), RuntimeValidation: "pending_host_acceptance", BackupConfigured: c.Backup != nil, WakeConfigured: c.Wake != nil}
	for _, name := range KnownModules {
		r.Modules[name] = c.ModuleOn(name)
		if !r.Modules[name] {
			r.Blockers = append(r.Blockers, "module_disabled:"+name)
		}
	}
	if len(scan.Entities) == 0 {
		r.Blockers = append(r.Blockers, "brain_empty")
	}
	if len(scan.Issues) > 0 {
		r.Blockers = append(r.Blockers, "brain_diagnostics")
	}
	if scan.IdentitySources["path"] > 0 {
		r.Blockers = append(r.Blockers, "unstable_path_identity")
	}
	ids, err := AssignIDs(c, false, false)
	if err != nil {
		r.Blockers = append(r.Blockers, "identity_scan_failed")
	} else if len(ids.DuplicateIDs) > 0 {
		r.Blockers = append(r.Blockers, "duplicate_identity")
	}
	switch c.TaskMode() {
	case "json":
		if _, err := externalSnapshot(c, time.Now().UTC()); err != nil {
			r.Blockers = append(r.Blockers, "external_tasks_unavailable_or_stale")
		}
	case "native":
	default:
		r.Blockers = append(r.Blockers, "task_authority_missing")
	}
	r.Ready = len(r.Blockers) == 0
	return r
}
