package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

var usageFailures atomic.Int64

// Allowlisted labels prevent arbitrary tool names and input from becoming logs.
const usageOperations = " economics_evidence  economics_snapshot  catalog product_history relationship list save record resolve plan approve dispatch outcome cancel claim activate retry ack monitor run_cycle reserve rules check_list duplicates merge merges optout takeover triage_add triage_list triage_resolve triage_assign forecast accuracy snapshot quote decide_quote quote_status quotes capture touches spend segment journey enroll advance engagement attribution path segments segment_run journeys due record_response experiment assign decide record_decision decisions record_nps review messages experiments icp fit win_score offers nps nps_due benchmark coach weekly status run record_upload "

func (s Service) recordUsage(name string, raw json.RawMessage, result Result, elapsed time.Duration) {
	var input struct {
		Op      string `json:"op"`
		Section string `json:"section"`
	}
	_ = json.Unmarshal(raw, &input)
	// Exporting metrics must not count as product adoption or cause feedback loops.
	if name == "crm_status" && input.Section == "usage" {
		return
	}
	if !slices.Contains(Names, name) {
		name = "unknown"
	}
	op := "default"
	if input.Op != "" {
		op = "other"
		if !strings.ContainsAny(input.Op, " \t\n\r") && strings.Contains(usageOperations, " "+input.Op+" ") {
			op = input.Op
		}
	}
	s.persistUsage(name, op, result, elapsed)
}

func (s Service) persistUsage(name, op string, result Result, elapsed time.Duration) {
	outcome := "ok"
	if !result.OK {
		outcome = "error"
		if result.Error != nil {
			outcome = safeUsageError(result.Error.Code)
		}
	}
	if s.Store == nil || s.Store.DB == nil {
		usageFailures.Add(1)
		return
	}
	if err := s.Store.RecordUsage(s.actor(), name, op, outcome, elapsed); err != nil {
		usageFailures.Add(1)
	}
}

func safeUsageError(code string) string {
	// Error text is deliberately never retained. Unlisted codes share one bucket.
	const codes = " forbidden invalid_input not_found conflict approval_required module_disabled response_too_large audit_unavailable source_unavailable operation_failed budget_exceeded cycle_incomplete unsupported_tool lease_lost "
	if code != "" && !strings.ContainsAny(code, " \t\n\r") && strings.Contains(codes, " "+code+" ") {
		return code
	}
	return "error"
}

func (s Service) usage(in StatusInput) Result {
	if in.UsageAll {
		if denied := s.authorize("audit:read"); denied != nil {
			return *denied
		}
	}
	hours := in.UsageHours
	if hours == 0 {
		hours = 24
	}
	if hours < 1 || hours > 720 {
		return failure("invalid_input", "usage_hours must be 1..720", "Use an explicit bounded window.")
	}
	now := time.Now().UTC()
	since := now.Truncate(time.Hour).Add(-time.Duration(hours-1) * time.Hour)
	if s.Store == nil || s.Store.DB == nil {
		return usageUnavailable()
	}
	rows, truncated, err := s.Store.Usage(s.actor(), in.UsageAll, since, now)
	if err != nil {
		return usageUnavailable()
	}
	started, err := s.Store.UsageStartedAt()
	if err != nil {
		return usageUnavailable()
	}
	aliases := map[string]string{}
	calls := int64(0)
	failed := int64(0)
	seen := map[string]bool{}
	for i := range rows {
		r := &rows[i]
		if !in.UsageAll {
			r.Agent = "self"
		} else {
			if aliases[r.Actor] == "" {
				aliases[r.Actor] = fmt.Sprintf("agent-%03d", len(aliases)+1)
			}
			r.Agent = aliases[r.Actor]
		}
		calls += r.Calls
		if r.Outcome != "ok" {
			failed += r.Calls
		} else {
			seen[r.Tool] = true
		}
	}
	adoption := []map[string]any{}
	for _, tool := range Names {
		if tool == "crm_status" {
			continue
		}
		m := toolModule[tool]
		enabled := m == "" || s.Brain.ModuleOn(m)
		state := "no_success_observed"
		if seen[tool] {
			state = "success_observed"
		}
		if !enabled {
			state = "disabled"
		}
		if truncated && enabled && !seen[tool] {
			state = "unknown_truncated"
		}
		adoption = append(adoption, map[string]any{"tool": tool, "enabled": enabled, "observation": state})
	}
	scope := "caller_only"
	if in.UsageAll {
		scope = "workspace"
	}
	return Result{OK: true, Data: map[string]any{
		"scope": scope, "window_start": since.Format(time.RFC3339), "window_end": now.Format(time.RFC3339Nano), "bucket": "hour", "instrumentation_started_at": started, "retention_days": crm.UsageRetentionDays,
		"calls": calls, "failed_calls": failed, "rows": rows, "truncated": truncated, "adoption": adoption,
		"process_recording_failures": usageFailures.Load(),
		"limitations":                []string{"Observed Service tool calls and worker_cycle executions only; no backfill, pre-auth transport failures, other direct owner commands or host scripts.", "Calls include retries, not unique business outcomes. Success does not prove task completion or delivery.", "Latency is server processing time, excluding telemetry write, transport and model time; no percentiles or token costs.", "Aliases are local to this report. Enabled modules do not imply granted scopes. No observation is not proof of no use.", "Recording is best effort; failures are counted only in the current process. Totals cover returned rows if truncated."},
	}}
}

func usageUnavailable() Result {
	return failure("usage_unavailable", "Usage metrics could not be read", "Restore the local metrics store; do not interpret unavailable telemetry as zero usage.")
}

func usageQuery(name string, raw json.RawMessage) bool {
	if name != "crm_status" {
		return false
	}
	var in StatusInput
	return json.Unmarshal(raw, &in) == nil && in.Section == "usage"
}
