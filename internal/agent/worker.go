package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

type CycleInput struct {
	MaxActions int `json:"max_actions,omitempty" jsonschema:"Maximum due scheduled actions to activate in one cycle (1..10, default 5)"`
}

type CycleReport struct {
	Monitor   crm.MonitorResult `json:"monitor"`
	Activated int               `json:"activated"`
	Canceled  int               `json:"canceled"`
	Errors    []string          `json:"errors"`
	Actor     string            `json:"actor"`
	At        string            `json:"at"`
}

func (s Service) Cycle(in CycleInput) Result {
	scopes := []string{"automation:write"}
	if s.Brain.ModuleOn("intelligence") || s.Brain.ModuleOn("outbound") {
		scopes = append(scopes, "opportunities:read")
	}
	if s.Brain.ModuleOn("outbound") && s.Brain.ModuleOn("tasks") {
		scopes = append(scopes, "actions:work", "tasks:read")
	}
	if denied := s.authorizeAll(scopes...); denied != nil {
		return *denied
	}
	maxActions := in.MaxActions
	if maxActions == 0 {
		maxActions = 5
	}
	if maxActions < 1 || maxActions > 10 {
		return failure("invalid_input", "max_actions must be 1..10", "Use a bounded cycle of 1 to 10 scheduled actions.")
	}
	var nonce [16]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return failure("operation_failed", "cannot generate cycle identity", "Retry later.")
	}
	prefix := "cycle:" + hex.EncodeToString(nonce[:])
	report := CycleReport{Errors: []string{}, Actor: s.actor(), At: time.Now().UTC().Format(time.RFC3339Nano)}
	execCmd := func(suffix string, cmd crm.Command) (json.RawMessage, *Failure) {
		cmd.Key = prefix + suffix
		res, fail := s.executeCommand(cmd)
		if fail != nil {
			return nil, fail
		}
		return res.Value, nil
	}
	if s.Brain.ModuleOn("intelligence") {
		if raw, err := execCmd(":monitor", crm.Command{Operation: "monitor", Monitor: &crm.MonitorInput{MaxSignals: 100}}); err != nil {
			report.Errors = append(report.Errors, err.Code)
		} else {
			_ = json.Unmarshal(raw, &report.Monitor)
		}
	}
	if s.Brain.ModuleOn("outbound") && s.Brain.ModuleOn("tasks") {
		for i := 0; i < maxActions; i++ {
			suffix := fmt.Sprintf(":%d", i)
			raw, err := execCmd(suffix+":claim", crm.Command{Operation: "claim_action", Claim: &crm.ClaimInput{LeaseSeconds: 30}})
			if err != nil {
				report.Errors = append(report.Errors, err.Code)
				break
			}
			var claim crm.ClaimResult
			if e := json.Unmarshal(raw, &claim); e != nil {
				report.Errors = append(report.Errors, "invalid_claim_result")
				break
			}
			if claim.Action == nil {
				break
			}
			act := claim.Action
			raw, err = execCmd(suffix+":activate", crm.Command{Operation: "activate_action", Activate: &crm.LeaseInput{ID: act.ID, Token: act.LeaseToken}})
			if err != nil {
				report.Errors = append(report.Errors, err.Code)
				_, retryErr := execCmd(suffix+":retry", crm.Command{Operation: "retry_action", Retry: &crm.RetryInput{ID: act.ID, Token: act.LeaseToken, Reason: err.Code}})
				if retryErr != nil {
					report.Errors = append(report.Errors, retryErr.Code)
				}
				continue
			}
			var done crm.Action
			if e := json.Unmarshal(raw, &done); e != nil {
				report.Errors = append(report.Errors, "invalid_activate_result")
				break
			}
			if done.State == "canceled" {
				report.Canceled++
			} else {
				report.Activated++
			}
		}
	}
	raw, _ := json.Marshal(report)
	if _, e := s.Store.DB.Exec("INSERT INTO worker_status(actor,at,payload) VALUES(?,?,?) ON CONFLICT(actor) DO UPDATE SET at=excluded.at,payload=excluded.payload", s.actor(), report.At, raw); e != nil {
		report.Errors = append(report.Errors, "heartbeat_failed")
	}
	if len(report.Errors) > 0 {
		return Result{Data: report, Error: &Failure{Code: "cycle_incomplete", Message: "Some cycle operations failed", Recovery: "Inspect reported error codes; committed local actions remain durable. Retry with a new cycle."}}
	}
	return Result{OK: true, Data: report}
}

func (s Service) Readiness() map[string]any {
	scan, brainErr := crm.ScanBrain(s.Brain)
	taskCount := 0
	var taskErr error
	if s.Brain.ModuleOn("tasks") {
		tasks, err := s.Store.Tasks(s.Brain)
		taskCount = len(tasks)
		taskErr = err
	}
	var workerAt string
	_ = s.Store.DB.QueryRow("SELECT at FROM worker_status ORDER BY at DESC LIMIT 1").Scan(&workerAt)
	return map[string]any{
		"core_ready":                   s.Store.DB.Ping() == nil,
		"read_audit":                   map[string]any{"required": s.Brain.Access.ReadAuditRequired, "failures_since_start": auditFailures.Load()},
		"brain_available":              brainErr == nil,
		"entity_count":                 len(scan.Entities),
		"brain_diagnostic_count":       len(scan.Issues),
		"coverage_complete":            s.Coverage().Complete,
		"coverage_details":             "crm_status section=coverage",
		"tasks_available":              s.Brain.ModuleOn("tasks") && taskErr == nil,
		"task_count":                   taskCount,
		"task_provider":                s.Brain.TaskMode(),
		"intelligence":                 moduleState(s.Brain.ModuleOn("intelligence")),
		"analytics":                    moduleState(s.Brain.ModuleOn("reports")),
		"automation_rules":             moduleState(s.Brain.ModuleOn("intelligence")),
		"wake_configured":              s.Brain.Wake != nil,
		"background_worker_last_cycle": workerAt,
		"authenticated_principal":      s.Principal != nil,
		"outbound_execution":           false,
		"runtime_connection":           "this call confirms transport only; host model and connectors are managed by GrokBot",
	}
}

// ScheduledBackup applies the same scope as crm_backups op=run before filesystem access.
func (s Service) ScheduledBackup(now time.Time) Result {
	if !s.Brain.ModuleOn("backups") || s.Brain.Backup == nil || s.Brain.Backup.IntervalHours == 0 {
		return Result{OK: true}
	}
	if denied := s.authorize("backups:run"); denied != nil {
		return *denied
	}
	m, err := crm.DueBackup(s.Store, s.Brain, now)
	if err != nil {
		return failure("operation_failed", "Scheduled backup failed: "+err.Error(), "Check the backup configuration and destination, then retry.")
	}
	return Result{OK: true, Data: m}
}

func moduleState(on bool) string {
	if on {
		return "active"
	}
	return "disabled"
}

// Coverage reports how much of the owner's data the CRM loaded and how much
// this caller can read, with plain instructions to close the gaps.
func (s Service) Coverage() crm.CoverageReport {
	raw := s.Brain
	raw.View = nil
	scan, _ := crm.ScanBrain(raw)
	var visible *int
	readConf := s.Principal == nil || s.Principal.Scopes["brain:read_confidential"] == "allow"
	if s.Principal != nil {
		if view := s.entityView(); view != nil {
			n := 0
			for _, x := range scan.Entities {
				if _, ok := view(x); ok {
					n++
				}
			}
			visible = &n
		}
	}
	var agents []string
	if s.Principal != nil {
		agents = []string{}
		for _, m := range s.Principal.directory {
			if m.ReadConfidential {
				agents = append(agents, m.Agent)
			}
		}
		if readConf && !contains(agents, s.Principal.ID) {
			agents = append(agents, s.Principal.ID)
		}
	}
	return crm.BuildCoverage(s.Brain, scan, s.Store, visible, readConf, agents)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
