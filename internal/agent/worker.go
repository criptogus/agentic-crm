package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/criptogus/agentic-crm/internal/crm"
	"time"
)

type CycleInput struct {
	MaxJobs int `json:"max_jobs"`
}
type CycleReport struct {
	Monitor   crm.MonitorResult `json:"monitor"`
	Completed int               `json:"completed"`
	Canceled  int               `json:"canceled"`
	Errors    []string          `json:"errors"`
	Actor     string            `json:"actor"`
	At        string            `json:"at"`
}

func (s Service) Cycle(in CycleInput) Result {
	// This method is also used by the CLI worker: never bypass tool permissions.
	for _, scope := range []string{"automation:write", "opportunities:read", "jobs:work", "tasks:read", "drafts:write"} {
		if denied := s.authorize(scope); denied != nil {
			return *denied
		}
	}
	if in.MaxJobs < 1 || in.MaxJobs > 10 {
		return failure("invalid_input", "max_jobs must be 1..10", "Use a bounded cycle of 1 to 10 jobs.")
	}
	var nonce [16]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return failure("operation_failed", "cannot generate cycle identity", "Retry later.")
	}
	prefix := "cycle:" + hex.EncodeToString(nonce[:])
	report := CycleReport{Errors: []string{}, Actor: s.actor(), At: time.Now().UTC().Format(time.RFC3339Nano)}
	call := func(suffix, op string, payload any, field string) (json.RawMessage, *Failure) {
		raw, _ := json.Marshal(map[string]any{"key": prefix + suffix, "operation": op, field: payload})
		r := s.Call("crm_execute_command", raw)
		if !r.OK {
			return nil, r.Error
		}
		return r.Data.(crm.CommandResult).Value, nil
	}
	if raw, err := call(":monitor", "monitor", crm.MonitorInput{MaxSignals: 100}, "monitor"); err != nil {
		report.Errors = append(report.Errors, err.Code)
	} else {
		json.Unmarshal(raw, &report.Monitor)
		for i := 0; i < in.MaxJobs; i++ {
			suffix := fmt.Sprintf(":%d", i)
			raw, err := call(suffix+":claim", "claim_job", crm.ClaimInput{LeaseSeconds: 30}, "claim")
			if err != nil {
				report.Errors = append(report.Errors, err.Code)
				break
			}
			var claim crm.ClaimResult
			if e := json.Unmarshal(raw, &claim); e != nil {
				report.Errors = append(report.Errors, "invalid_claim_result")
				break
			}
			if claim.Job == nil {
				break
			}
			j := claim.Job
			raw, err = call(suffix+":finish", "finish_job", crm.LeaseInput{ID: j.ID, Token: j.LeaseToken}, "finish")
			if err != nil {
				report.Errors = append(report.Errors, err.Code)
				_, retryErr := call(suffix+":retry", "retry_job", crm.RetryInput{ID: j.ID, Token: j.LeaseToken, Reason: err.Code}, "retry")
				if retryErr != nil {
					report.Errors = append(report.Errors, retryErr.Code)
				}
				continue
			}
			var done crm.Job
			if e := json.Unmarshal(raw, &done); e != nil {
				report.Errors = append(report.Errors, "invalid_finish_result")
				break
			}
			if done.State == "succeeded" {
				report.Completed++
			} else if done.State == "canceled" {
				report.Canceled++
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
	tasks, taskErr := s.Store.Tasks(s.Brain)
	var workerAt string
	_ = s.Store.DB.QueryRow("SELECT at FROM worker_status ORDER BY at DESC LIMIT 1").Scan(&workerAt)
	return map[string]any{"core_ready": s.Store.DB.Ping() == nil, "brain_available": brainErr == nil, "entity_count": len(scan.Entities), "brain_diagnostic_count": len(scan.Issues), "tasks_available": taskErr == nil, "task_count": len(tasks), "task_provider": s.Brain.TaskMode(), "intelligence": "active; inference supplied by agent runtime", "analytics": "active", "proactive_playbooks": "active", "background_worker_last_cycle": workerAt, "authenticated_principal": s.Principal != nil, "outbound_execution": false, "runtime_connection": "this call confirms transport only; host model and credentials are managed by GrokBot"}
}

// ScheduledBackup applies the same scope as crm_run_backup before filesystem access.
func (s Service) ScheduledBackup(now time.Time) Result {
	if s.Brain.Backup == nil || s.Brain.Backup.IntervalHours == 0 {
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
