package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrOwnership = errors.New("opportunity is owned by another agent")

var ErrKeyReuse = errors.New("idempotency key already used with different arguments")

type Command struct {
	Reserve     *ReserveInput           `json:"reserve,omitempty"`
	Insight     *InsightInput           `json:"insight,omitempty"`
	Monitor     *MonitorInput           `json:"monitor,omitempty"`
	Ack         *AckInput               `json:"ack,omitempty"`
	Source      *SourceInput            `json:"source,omitempty"`
	Commitments *CommitmentsInput       `json:"commitments,omitempty"`
	Resolve     *ResolveCommitmentInput `json:"resolve,omitempty"`
	Action      *ActionInput            `json:"action,omitempty"`
	Grant       *GrantInput             `json:"grant,omitempty"`
	Dispatch    *DispatchInput          `json:"dispatch,omitempty"`
	Outcome     *OutcomeInput           `json:"outcome,omitempty"`
	Upload      *UploadInput            `json:"upload,omitempty"`
	Key         string                  `json:"key" jsonschema:"Stable unique retry key, 1 to 200 bytes; never reuse for another intent"`
	Operation   string                  `json:"operation" jsonschema:"Mutation name from crm_capabilities"`
	Opportunity *Deal                   `json:"opportunity,omitempty"`
	Draft       *Draft                  `json:"draft,omitempty"`
	Task        *Task                   `json:"task,omitempty"`
	Schedule    *ScheduleInput          `json:"schedule,omitempty"`
	Claim       *ClaimInput             `json:"claim,omitempty"`
	Finish      *LeaseInput             `json:"finish,omitempty"`
	Retry       *RetryInput             `json:"retry,omitempty"`
	Cancel      *CancelInput            `json:"cancel,omitempty"`
}
type CommandResult struct {
	Value    json.RawMessage `json:"value"`
	Replayed bool            `json:"replayed"`
}
type Event struct {
	ID          int64  `json:"id"`
	Actor       string `json:"actor"`
	Operation   string `json:"operation"`
	Key         string `json:"command_key,omitempty"`
	RequestHash string `json:"request_hash,omitempty"`
	RecordID    string `json:"record_id"`
	At          string `json:"at"`
}

func recordEvent(tx *sql.Tx, actor, operation, key, hash, id string) error {
	_, e := tx.Exec("INSERT INTO command_events(actor,operation,command_key,request_hash,record_id,at) VALUES(?,?,?,?,?,?)", actor, operation, key, hash, id, time.Now().UTC().Format(time.RFC3339Nano))
	return e
}

// Execute commits the mutation, attribution and replay response together. Failed
// commands are rolled back and do not reserve their keys. No external effects.
func (s *Store) Execute(actor string, c Config, in Command) (CommandResult, error) {
	return s.execute(actor, c, in, nil)
}

type commandAccess struct {
	manageOpportunities bool
	canSeeOwner         func(string) bool
	canSeeSource        func(Source) bool
}

func (s *Store) ExecuteVisible(actor string, c Config, in Command, manage bool, owner func(string) bool, source func(Source) bool) (CommandResult, error) {
	return s.execute(actor, c, in, &commandAccess{manageOpportunities: manage, canSeeOwner: owner, canSeeSource: source})
}

func (s *Store) ExecuteScoped(actor string, c Config, in Command, manageOpportunities bool) (CommandResult, error) {
	return s.execute(actor, c, in, &commandAccess{manageOpportunities: manageOpportunities})
}
func (s *Store) execute(actor string, c Config, in Command, access *commandAccess) (CommandResult, error) {
	var result CommandResult
	if actor == "" || strings.TrimSpace(in.Key) == "" || len(in.Key) > 200 {
		return result, errors.New("actor and key required; key max 200 bytes")
	}
	count := 0
	for _, present := range []bool{in.Opportunity != nil, in.Draft != nil, in.Task != nil, in.Schedule != nil, in.Claim != nil, in.Finish != nil, in.Retry != nil, in.Cancel != nil, in.Reserve != nil, in.Insight != nil, in.Monitor != nil, in.Ack != nil, in.Source != nil, in.Commitments != nil, in.Resolve != nil, in.Action != nil, in.Grant != nil, in.Dispatch != nil, in.Outcome != nil, in.Upload != nil} {
		if present {
			count++
		}
	}
	valid := map[string]bool{"save_opportunity": in.Opportunity != nil, "create_draft": in.Draft != nil, "save_task": in.Task != nil, "schedule_job": in.Schedule != nil, "claim_job": in.Claim != nil, "finish_job": in.Finish != nil, "retry_job": in.Retry != nil, "cancel_job": in.Cancel != nil, "reserve_reasoning": in.Reserve != nil, "save_insight": in.Insight != nil, "monitor": in.Monitor != nil, "ack_signal": in.Ack != nil, "record_source": in.Source != nil, "save_commitments": in.Commitments != nil, "resolve_commitment": in.Resolve != nil, "plan_action": in.Action != nil, "grant_approval": in.Grant != nil, "begin_dispatch": in.Dispatch != nil, "record_outcome": in.Outcome != nil, "record_backup_upload": in.Upload != nil}
	if count != 1 || !valid[in.Operation] {
		return result, errors.New("exactly the payload matching operation is required")
	}
	b, e := json.Marshal(in)
	if e != nil {
		return result, e
	}
	hash := digest(string(b))
	tx, e := s.DB.Begin()
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	// Acquire the SQLite write lock before reading the ledger, including across processes.
	if _, e = tx.Exec("UPDATE commands SET key=key WHERE 0"); e != nil {
		return result, e
	}
	var oldHash string
	var cached []byte
	e = tx.QueryRow("SELECT request_hash,result FROM commands WHERE actor=? AND key=?", actor, in.Key).Scan(&oldHash, &cached)
	if e == nil {
		if oldHash != hash {
			return result, ErrKeyReuse
		}
		if in.Operation == "begin_dispatch" {
			var prior DispatchResult
			if e = json.Unmarshal(cached, &prior); e != nil {
				return result, e
			}
			current, err := actionFrom(tx, in.Dispatch.ActionID)
			if err != nil {
				return result, err
			}
			// A replay may reconcile an old attempt after handoff, but must not
			// reveal changes made after the opportunity became hidden.
			if access == nil || access.canSeeOwner == nil {
				prior.Action = current
			} else {
				d, err := dealFrom(tx, current.Input.OpportunityID)
				if err != nil {
					return result, err
				}
				if access.canSeeOwner(d.Owner) {
					prior.Action = current
				}
			}
			prior.SendAuthorized = false
			prior.Instruction = "Reconciliation only: this is a replay, not permission to send. Check the provider and record delivered, failed or unknown using the original token. Never resend based on a replayed response."
			cached, e = json.Marshal(prior)
			if e != nil {
				return result, e
			}
		}
		return CommandResult{Value: json.RawMessage(cached), Replayed: true}, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return result, e
	}
	if e = checkCommandVisibility(tx, in, access); e != nil {
		return result, e
	}
	var value any
	var id string
	switch in.Operation {
	case "save_opportunity":
		if access != nil {
			if in.Opportunity.ID != "" {
				current, err := dealFrom(tx, in.Opportunity.ID)
				if err != nil {
					return result, err
				}
				if current.Owner != "" && current.Owner != actor && !access.manageOpportunities {
					return result, ErrOwnership
				}
			} else if in.Opportunity.Owner == "" {
				owned := *in.Opportunity
				owned.Owner = actor
				in.Opportunity = &owned
			}
		}
		if e = ValidateLink(c, *in.Opportunity); e != nil {
			return result, e
		}
		checked := *in.Opportunity
		checked.lastActor = actor
		if e = applySchema(c.Effective(), &checked); e != nil {
			return result, e
		}
		var out Deal
		out, e = saveDeal(tx, checked)
		value = out
		id = out.ID
	case "reserve_reasoning":
		var out ReasoningRun
		out, e = reserveReasoning(tx, c, actor, *in.Reserve, time.Now().UTC())
		value = out
		id = out.ID
	case "save_insight":
		var out Insight
		out, e = saveInsight(tx, c, actor, *in.Insight, time.Now().UTC())
		value = out
		id = out.ID
	case "monitor":
		var out MonitorResult
		out, e = monitor(tx, c, actor, *in.Monitor, time.Now().UTC())
		value = out
	case "ack_signal":
		var out Signal
		out, e = ackSignal(tx, *in.Ack, time.Now().UTC())
		value = out
		id = out.ID
	case "record_backup_upload":
		var out Upload
		out, e = recordUpload(tx, actor, *in.Upload, time.Now().UTC())
		value, id = out, in.Upload.File
	case "record_source":
		var out Source
		out, e = recordSource(tx, actor, *in.Source, time.Now().UTC())
		if e == nil && access != nil && access.canSeeSource != nil && !access.canSeeSource(out) {
			e = ErrNotVisible
		}
		value, id = out, out.ID
	case "save_commitments":
		var out SaveCommitmentsResult
		out, e = saveCommitments(tx, c, actor, *in.Commitments, time.Now().UTC())
		value, id = out, in.Commitments.OpportunityID
	case "resolve_commitment":
		var out Commitment
		out, e = resolveCommitment(tx, c, *in.Resolve, time.Now().UTC())
		value, id = out, out.ID
	case "plan_action":
		var out Action
		out, e = planAction(tx, c, actor, *in.Action, time.Now().UTC())
		value, id = out, out.ID
	case "grant_approval":
		var out Action
		out, e = grantApproval(tx, actor, *in.Grant, time.Now().UTC())
		value, id = out, out.ID
	case "begin_dispatch":
		var out DispatchResult
		out, e = beginDispatch(tx, c, actor, *in.Dispatch, time.Now().UTC())
		value, id = out, out.Action.ID
	case "record_outcome":
		var out Action
		out, e = recordOutcome(tx, c, *in.Outcome, time.Now().UTC())
		value, id = out, out.ID
	case "save_task":
		var out Task
		out, e = saveTask(tx, c, *in.Task)
		value = out
		id = out.ID
	case "schedule_job":
		var out Job
		out, e = scheduleJob(tx, c, actor, *in.Schedule, time.Now().UTC())
		value = out
		id = out.ID
	case "claim_job":
		var out ClaimResult
		out, e = claimJob(tx, c, actor, *in.Claim, time.Now().UTC())
		value = out
		if out.Job != nil {
			id = out.Job.ID
		}
	case "finish_job":
		var out Job
		out, e = finishJob(tx, c, actor, *in.Finish, time.Now().UTC())
		value = out
		id = out.ID
	case "retry_job":
		var out Job
		out, e = retryJob(tx, actor, *in.Retry, time.Now().UTC())
		value = out
		id = out.ID
	case "cancel_job":
		var out Job
		out, e = cancelJob(tx, *in.Cancel)
		value = out
		id = out.ID
	case "create_draft":
		var out Draft
		out, e = createDraft(tx, *in.Draft)
		value = out
		id = out.ID
	}
	if e != nil {
		return result, e
	}
	payload, e := json.Marshal(value)
	if e != nil {
		return result, e
	}
	if e = recordEvent(tx, actor, in.Operation, in.Key, hash, id); e != nil {
		return result, e
	}
	if _, e = tx.Exec("INSERT INTO commands(actor,key,request_hash,result) VALUES(?,?,?,?)", actor, in.Key, hash, payload); e != nil {
		return result, e
	}
	if e = tx.Commit(); e != nil {
		return result, e
	}
	return CommandResult{Value: payload}, nil
}

// Events uses an increasing cursor, not offsets, so appends cannot shift pages.
type eventQuerier interface {
	Query(string, ...any) (*sql.Rows, error)
}

func (s *Store) Events(after int64, limit int) ([]Event, error) {
	return eventsFrom(s.DB, after, limit)
}
func eventsFrom(q eventQuerier, after int64, limit int) ([]Event, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("after must be nonnegative and limit 1..100")
	}
	rows, e := q.Query("SELECT id,actor,operation,command_key,request_hash,record_id,at FROM command_events WHERE id>? ORDER BY id LIMIT ?", after, limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var v Event
		if e = rows.Scan(&v.ID, &v.Actor, &v.Operation, &v.Key, &v.RequestHash, &v.RecordID, &v.At); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
