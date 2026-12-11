package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrOwnership = errors.New("opportunity is owned by another agent")
var ErrKeyReuse = errors.New("idempotency key already used with different arguments")

type Command struct {
	SalesDecision      *SalesDecisionInput     `json:"sales_decision,omitempty"`
	OpportunityChanges OpportunityChanges      `json:"opportunity_changes,omitempty"`
	Observation        *ObservationInput       `json:"observation,omitempty"`
	CommercialEvent    *CommercialEventInput   `json:"commercial_event,omitempty"`
	EconomicsEvidence  *EconomicsEvidenceInput `json:"economics_evidence,omitempty"`
	Economics          *EconomicsInput         `json:"economics,omitempty"`
	Key                string                  `json:"key" jsonschema:"Stable unique retry key, 1 to 200 bytes; never reuse for another intent"`
	Operation          string                  `json:"operation"`
	Entity             *SaveEntityInput        `json:"entity,omitempty"`
	Opportunity        *Deal                   `json:"opportunity,omitempty"`
	Task               *Task                   `json:"task,omitempty"`
	Reserve            *ReserveInput           `json:"reserve,omitempty"`
	Insight            *InsightInput           `json:"insight,omitempty"`
	Monitor            *MonitorInput           `json:"monitor,omitempty"`
	Ack                *AckInput               `json:"ack,omitempty"`
	Source             *SourceInput            `json:"source,omitempty"`
	Commitments        *CommitmentsInput       `json:"commitments,omitempty"`
	Resolve            *ResolveCommitmentInput `json:"resolve,omitempty"`
	Action             *ActionInput            `json:"action,omitempty"`
	Claim              *ClaimInput             `json:"claim,omitempty"`
	Activate           *LeaseInput             `json:"activate,omitempty"`
	Retry              *RetryInput             `json:"retry,omitempty"`
	Cancel             *CancelInput            `json:"cancel,omitempty"`
	Grant              *GrantInput             `json:"grant,omitempty"`
	Dispatch           *DispatchInput          `json:"dispatch,omitempty"`
	Outcome            *OutcomeInput           `json:"outcome,omitempty"`
	Upload             *UploadInput            `json:"upload,omitempty"`
	OptOut             *OptOutInput            `json:"optout,omitempty"`
	Merge              *MergeInput             `json:"merge,omitempty"`
	Triage             *TriageInput            `json:"triage,omitempty"`
	TriageResolve      *TriageResolveInput     `json:"triage_resolve,omitempty"`
	TriageAssign       *TriageAssignInput      `json:"triage_assign,omitempty"`
	Takeover           *TakeoverInput          `json:"takeover,omitempty"`
	Response           *ResponseInput          `json:"response,omitempty"`
	Experiment         *ExperimentInput        `json:"experiment,omitempty"`
	Assign             *AssignInput            `json:"assign,omitempty"`
	Decide             *DecideInput            `json:"decide,omitempty"`
	Review             *ReviewInput            `json:"review,omitempty"`
	NPS                *NPSInput               `json:"nps,omitempty"`
	Capture            *CaptureInput           `json:"capture,omitempty"`
	Touches            *TouchesInput           `json:"touches,omitempty"`
	Spend              *SpendInput             `json:"spend,omitempty"`
	Segment            *SavedSegment           `json:"segment,omitempty"`
	Journey            *Journey                `json:"journey,omitempty"`
	Enroll             *EnrollInput            `json:"enroll,omitempty"`
	Advance            *AdvanceInput           `json:"advance,omitempty"`
	Quote              *QuoteInput             `json:"quote,omitempty"`
	QuoteDecision      *QuoteApprovalInput     `json:"quote_decision,omitempty"`
	QuoteUpdate        *QuoteUpdateInput       `json:"quote_update,omitempty"`
	Snapshot           *SnapshotInput          `json:"snapshot,omitempty"`
	HistoricalOutcome  *HistoricalOutcomeInput `json:"historical_outcome,omitempty"`
	Historical         *HistoricalActionInput  `json:"historical,omitempty"`
	Call               *CallInput              `json:"call,omitempty"`
	Playbook           *PlaybookInput          `json:"playbook,omitempty"`
	PlaybookAct        *PlaybookActivation     `json:"playbook_activation,omitempty"`
	Proposal           *ProposalInput          `json:"proposal,omitempty"`
	ProposalDec        *ProposalDecisionInput  `json:"proposal_decision,omitempty"`
	ProposalUpd        *ProposalUpdateInput    `json:"proposal_update,omitempty"`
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
	for _, present := range []bool{
		in.SalesDecision != nil, in.Observation != nil, in.CommercialEvent != nil, in.EconomicsEvidence != nil, in.Economics != nil, in.Entity != nil, in.Opportunity != nil, in.Task != nil,
		in.Reserve != nil, in.Insight != nil, in.Monitor != nil, in.Ack != nil,
		in.Source != nil, in.Commitments != nil, in.Resolve != nil,
		in.Action != nil, in.Claim != nil, in.Activate != nil, in.Retry != nil, in.Cancel != nil,
		in.Grant != nil, in.Dispatch != nil, in.Outcome != nil, in.Upload != nil,
		in.OptOut != nil, in.Takeover != nil, in.Response != nil, in.Experiment != nil, in.Assign != nil, in.Decide != nil, in.Review != nil, in.NPS != nil,
		in.Capture != nil, in.Touches != nil, in.Spend != nil, in.Segment != nil, in.Journey != nil, in.Enroll != nil, in.Advance != nil,
		in.Quote != nil, in.QuoteDecision != nil, in.QuoteUpdate != nil, in.Snapshot != nil, in.Merge != nil,
		in.Triage != nil, in.TriageResolve != nil, in.TriageAssign != nil,
		in.Historical != nil, in.HistoricalOutcome != nil,
		in.Call != nil, in.Playbook != nil, in.PlaybookAct != nil,
		in.Proposal != nil, in.ProposalDec != nil, in.ProposalUpd != nil,
	} {
		if present {
			count++
		}
	}
	valid := map[string]bool{
		"save_entity":                 in.Entity != nil,
		"save_opportunity":            in.Opportunity != nil,
		"save_task":                   in.Task != nil,
		"reserve_reasoning":           in.Reserve != nil,
		"save_insight":                in.Insight != nil,
		"monitor":                     in.Monitor != nil,
		"ack_signal":                  in.Ack != nil,
		"record_source":               in.Source != nil,
		"save_commitments":            in.Commitments != nil,
		"resolve_commitment":          in.Resolve != nil,
		"plan_action":                 in.Action != nil,
		"claim_action":                in.Claim != nil,
		"activate_action":             in.Activate != nil,
		"retry_action":                in.Retry != nil,
		"cancel_action":               in.Cancel != nil,
		"grant_approval":              in.Grant != nil,
		"begin_dispatch":              in.Dispatch != nil,
		"record_outcome":              in.Outcome != nil,
		"record_backup_upload":        in.Upload != nil,
		"record_optout":               in.OptOut != nil,
		"takeover":                    in.Takeover != nil,
		"record_response":             in.Response != nil,
		"create_experiment":           in.Experiment != nil,
		"assign_variant":              in.Assign != nil,
		"decide_experiment":           in.Decide != nil,
		"save_review":                 in.Review != nil,
		"record_nps":                  in.NPS != nil,
		"capture_lead":                in.Capture != nil,
		"record_touches":              in.Touches != nil,
		"record_spend":                in.Spend != nil,
		"record_economics":            in.Economics != nil,
		"record_economics_evidence":   in.EconomicsEvidence != nil,
		"record_commercial_event":     in.CommercialEvent != nil,
		"record_decision":             in.SalesDecision != nil,
		"record_observation":          in.Observation != nil,
		"save_segment":                in.Segment != nil,
		"save_journey":                in.Journey != nil,
		"enroll_journey":              in.Enroll != nil,
		"advance_journey":             in.Advance != nil,
		"save_quote":                  in.Quote != nil,
		"decide_quote":                in.QuoteDecision != nil,
		"update_quote":                in.QuoteUpdate != nil,
		"snapshot_forecast":           in.Snapshot != nil,
		"merge_entities":              in.Merge != nil,
		"add_triage":                  in.Triage != nil,
		"resolve_triage":              in.TriageResolve != nil,
		"assign_triage":               in.TriageAssign != nil,
		"record_historical_action":    in.Historical != nil,
		"reconcile_historical_action": in.HistoricalOutcome != nil,
		"save_call":                   in.Call != nil,
		"save_playbook":               in.Playbook != nil,
		"activate_playbook":           in.PlaybookAct != nil,
		"save_proposal":               in.Proposal != nil,
		"decide_proposal":             in.ProposalDec != nil,
		"update_proposal":             in.ProposalUpd != nil,
	}
	if count != 1 || !valid[in.Operation] {
		return result, errors.New("exactly the payload matching operation is required")
	}
	if len(in.OpportunityChanges) > 0 && in.Operation != "save_opportunity" {
		return result, errors.New("changes require save_opportunity")
	}
	// Resolve marketing references through the caller's brain view even on deduplication.
	var links []Deal
	if in.Capture != nil {
		links = append(links, Deal{EntityID: in.Capture.EntityID, ContactIDs: in.Capture.ContactIDs}, Deal{EntityID: in.Capture.Touch.EntityID})
	}
	if in.Enroll != nil {
		links = append(links, Deal{EntityID: in.Enroll.EntityID})
	}
	if in.Touches != nil {
		for _, touch := range in.Touches.Touches {
			links = append(links, Deal{EntityID: touch.EntityID})
		}
	}
	for _, link := range links {
		if err := ValidateLink(c, link); err != nil {
			return result, err
		}
	}
	mergeKind := ""
	if in.Merge != nil {
		var err error
		if mergeKind, err = ValidateMerge(c, *in.Merge); err != nil {
			return result, err
		}
	}
	b, e := json.Marshal(in)
	if e != nil {
		return result, e
	}
	hash := digest(string(b))
	// Reads that use the whole store run before the write transaction (single connection).
	var forecast Forecast
	if in.Operation == "snapshot_forecast" {
		if forecast, e = s.Forecast(c, nil, in.Snapshot.Months, "", time.Now().UTC(), func(string) bool { return false }, func(string) bool { return false }); e != nil {
			return result, e
		}
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	// Acquire the SQLite write lock before reading the ledger, including across processes.
	if _, e = tx.Exec("UPDATE commands SET key=key WHERE 0"); e != nil {
		return result, e
	}
	if e = taskTriageCommandAccess(tx, c, actor, in, access); e != nil {
		return result, e
	}
	if in.SalesDecision != nil {
		if e = checkDecisionAccess(tx, in.SalesDecision.OpportunityID, access); e != nil {
			return result, e
		}
	}
	if in.Observation != nil {
		if e = checkObservationAccess(tx, c, *in.Observation, access, true, 0); e != nil {
			return result, e
		}
	}
	if in.CommercialEvent != nil {
		if e = validateCommercialAccess(tx, c, *in.CommercialEvent, access); e != nil {
			return result, e
		}
	}
	if in.NPS != nil {
		if e = validateNPSTarget(tx, c, *in.NPS, access, time.Now().UTC()); e != nil {
			return result, e
		}
	}
	// Replays must not disclose review evidence or preserve cross-team authority
	// after a handoff. Keep this check inside the same write transaction.
	if len(in.OpportunityChanges) > 0 || in.Takeover != nil || in.Response != nil || in.Review != nil || in.OptOut != nil ||
		in.Capture != nil || in.Touches != nil || in.Enroll != nil || in.Advance != nil ||
		in.Quote != nil || in.QuoteDecision != nil || in.QuoteUpdate != nil || in.Historical != nil || in.HistoricalOutcome != nil ||
		in.Call != nil || in.Playbook != nil || in.Proposal != nil || in.ProposalDec != nil || in.ProposalUpd != nil {
		if e = checkCommandVisibility(tx, in, access); e != nil {
			return result, e
		}
	}
	var oldHash string
	var cached []byte
	e = tx.QueryRow("SELECT request_hash,result FROM commands WHERE actor=? AND key=?", actor, in.Key).Scan(&oldHash, &cached)
	if e == nil {
		if oldHash != hash {
			return result, ErrKeyReuse
		}
		if e = taskTriageReplayAccess(tx, c, in, cached, access); e != nil {
			return result, e
		}
		if in.Capture != nil && access != nil && access.canSeeOwner != nil {
			var prior struct {
				Opportunity Deal `json:"opportunity"`
			}
			if e = json.Unmarshal(cached, &prior); e != nil {
				return result, e
			}
			if prior.Opportunity.ID != "" {
				current, err := dealFrom(tx, prior.Opportunity.ID)
				if err != nil || !access.canSeeOwner(current.Owner) {
					return result, ErrNotVisible
				}
			}
		}
		if in.NPS != nil {
			if e = validateNPSReplay(tx, cached, access); e != nil {
				return result, e
			}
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
			current.LeaseToken = ""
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
	var createdEntityPath string
	switch in.Operation {
	case "save_entity":
		var out Entity
		isNew := in.Entity.ID == ""
		out, e = SaveEntity(c, *in.Entity)
		if e == nil && isNew && c.Root != "" && out.Source != "" {
			createdEntityPath = filepath.Join(c.Root, filepath.FromSlash(out.Source))
		}
		value, id = out, out.ID
	case "save_opportunity":
		if len(in.OpportunityChanges) > 0 {
			current, err := dealFrom(tx, in.Opportunity.ID)
			if err != nil {
				return result, err
			}
			patched, err := patchDeal(current, *in.Opportunity, in.OpportunityChanges)
			if err != nil {
				return result, err
			}
			in.Opportunity = &patched
		}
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
		if e = c.priceLineItems(&checked); e != nil {
			return result, e
		}
		if e = c.checkProducts(checked.Products); e != nil {
			return result, e
		}
		// An omitted amount_minor must not blank a previously stored amount.
		// Explicit 0 (amount_minor present) still clears it. Line items keep control.
		if checked.ID != "" && checked.amountDecoded && !checked.amountPresent && checked.Amount == 0 && len(checked.LineItems) == 0 {
			if prev, err := dealFrom(tx, checked.ID); err == nil {
				checked.Amount = prev.Amount
			}
		}
		var out Deal
		out, e = saveDeal(tx, checked)
		value, id = out, out.ID
	case "reserve_reasoning":
		var out ReasoningRun
		out, e = reserveReasoning(tx, c, actor, *in.Reserve, time.Now().UTC())
		value, id = out, out.ID
	case "save_insight":
		var out Insight
		out, e = saveInsight(tx, c, actor, *in.Insight, time.Now().UTC())
		value, id = out, out.ID
	case "monitor":
		var out MonitorResult
		out, e = monitor(tx, c, actor, *in.Monitor, time.Now().UTC())
		value = out
	case "ack_signal":
		var out Signal
		out, e = ackSignal(tx, *in.Ack, time.Now().UTC())
		value, id = out, out.ID
	case "record_optout":
		value, e = recordOptOut(tx, actor, *in.OptOut, time.Now().UTC())
		id = "optout"
	case "merge_entities":
		value, e = mergeEntities(tx, actor, mergeKind, *in.Merge, time.Now().UTC())
		id = in.Merge.DuplicateID
	case "add_triage":
		var out TriageItem
		out, e = addTriage(tx, c, actor, *in.Triage, time.Now().UTC())
		value, id = out, out.ID
	case "resolve_triage":
		var out TriageItem
		out, e = resolveTriage(tx, actor, *in.TriageResolve, time.Now().UTC())
		value, id = out, out.ID
	case "assign_triage":
		var out TriageItem
		out, e = assignTriage(tx, actor, *in.TriageAssign, time.Now().UTC())
		value, id = out, out.ID
	case "takeover":
		value, e = recordTakeover(tx, actor, *in.Takeover, time.Now().UTC())
		id = in.Takeover.OpportunityID
	case "record_response":
		value, e = recordResponse(tx, actor, *in.Response, time.Now().UTC())
		id = in.Response.ActionID
	case "create_experiment":
		var out Experiment
		out, e = createExperiment(tx, c, actor, *in.Experiment, time.Now().UTC())
		value, id = out, out.ID
	case "assign_variant":
		value, e = assignVariant(tx, *in.Assign)
		id = in.Assign.ExperimentID
	case "decide_experiment":
		var out Experiment
		out, e = decideExperiment(tx, in.Decide.ExperimentID, in.Decide.Winner, in.Decide.Stop, time.Now().UTC())
		value, id = out, out.ID
	case "record_nps":
		value, e = recordNPS(tx, c, actor, *in.NPS, time.Now().UTC())
		if e == nil {
			id, _ = value.(map[string]any)["id"].(string)
		}
	case "capture_lead":
		var out map[string]any
		out, e = captureLead(tx, c, actor, *in.Capture, time.Now().UTC())
		if e == nil {
			if d, ok := out["opportunity"].(Deal); ok {
				id = d.ID
				if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(d.Owner) {
					// Captured into someone else's book: confirm without disclosing it.
					out = map[string]any{"status": out["status"], "instruction": "Lead captured for another owner."}
				}
			}
		}
		value = out
	case "record_touches":
		value, e = recordTouches(tx, c, *in.Touches, time.Now().UTC())
		id = "touches"
	case "record_decision":
		id, e = recordSalesDecision(tx, c, actor, *in.SalesDecision)
		value = map[string]string{"decision_id": id}
	case "record_observation":
		var out RelationshipObservation
		out, e = recordObservation(tx, actor, *in.Observation, time.Now().UTC())
		value, id = out, out.ID
	case "record_commercial_event":
		var out CommercialEvent
		out, e = recordCommercialEvent(tx, c, actor, *in.CommercialEvent, time.Now().UTC())
		value, id = out, out.ID
	case "record_economics_evidence":
		var out EvidenceReceipt
		out, e = recordEconomicsEvidence(tx, actor, *in.EconomicsEvidence, time.Now().UTC())
		value, id = out, out.ID
	case "record_economics":
		var out EconomicsSnapshot
		out, e = recordEconomics(tx, actor, *in.Economics, time.Now().UTC())
		value, id = out, out.ID
	case "record_spend":
		value, e = recordSpend(tx, *in.Spend)
		id = "ad_spend"
	case "save_segment":
		var out SavedSegment
		out, e = saveSegment(tx, *in.Segment)
		value, id = out, "segment:"+out.ID
	case "save_journey":
		var out Journey
		out, e = saveJourney(tx, *in.Journey)
		value, id = out, "journey:"+out.ID
	case "enroll_journey":
		value, e = enrollJourney(tx, c, *in.Enroll, time.Now().UTC())
		id = "journey:" + in.Enroll.JourneyID
	case "advance_journey":
		value, e = advanceJourney(tx, *in.Advance, time.Now().UTC(), c)
		id = in.Advance.EnrollmentID
	case "save_quote":
		var out Quote
		out, e = saveQuote(tx, c, actor, *in.Quote, time.Now().UTC())
		value, id = out, out.OpportunityID
	case "decide_quote":
		var out Quote
		out, e = approveQuote(tx, c, actor, *in.QuoteDecision, time.Now().UTC())
		value, id = out, out.OpportunityID
	case "update_quote":
		var out Quote
		out, e = updateQuote(tx, *in.QuoteUpdate, time.Now().UTC())
		value, id = out, out.OpportunityID
	case "snapshot_forecast":
		value, e = snapshotForecast(tx, forecast, time.Now().UTC())
		id = "forecast"
	case "save_review":
		var out Review
		out, e = saveReview(tx, c, actor, *in.Review, time.Now().UTC())
		value, id = out, out.ID
	case "record_backup_upload":
		var out Upload
		out, e = recordUpload(tx, actor, *in.Upload, time.Now().UTC())
		value, id = out, in.Upload.File
	case "record_source":
		var out Source
		out, e = recordSource(tx, c, actor, *in.Source, time.Now().UTC())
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
	case "claim_action":
		var out ClaimResult
		out, e = claimAction(tx, c, actor, *in.Claim, time.Now().UTC())
		value = out
		if out.Action != nil {
			id = out.Action.ID
		}
	case "activate_action":
		var out Action
		out, e = activateAction(tx, c, actor, *in.Activate, time.Now().UTC())
		value, id = out, out.ID
	case "retry_action":
		var out Action
		out, e = retryAction(tx, actor, *in.Retry, time.Now().UTC())
		value, id = out, out.ID
	case "cancel_action":
		var out Action
		out, e = cancelAction(tx, *in.Cancel, time.Now().UTC())
		value, id = out, out.ID
	case "grant_approval":
		var out Action
		out, e = grantApproval(tx, c, actor, *in.Grant, time.Now().UTC())
		value, id = out, out.ID
	case "begin_dispatch":
		var out DispatchResult
		out, e = beginDispatch(tx, c, actor, *in.Dispatch, time.Now().UTC())
		value, id = out, out.Action.ID
	case "record_outcome":
		var out Action
		out, e = recordOutcome(tx, c, *in.Outcome, time.Now().UTC())
		value, id = out, out.ID
	case "record_historical_action":
		var out Action
		out, e = recordHistoricalAction(tx, actor, *in.Historical, time.Now().UTC())
		value, id = out, out.ID
	case "reconcile_historical_action":
		var out Action
		out, e = reconcileHistoricalAction(tx, *in.HistoricalOutcome, time.Now().UTC())
		value, id = out, out.ID
	case "save_task":
		var out Task
		out, e = saveTask(tx, c, *in.Task)
		value, id = out, out.ID
	case "save_call":
		var out Call
		out, e = saveCall(tx, c, actor, *in.Call, time.Now().UTC())
		value, id = out, out.ID
	case "save_playbook":
		var out Playbook
		out, e = savePlaybook(tx, c, actor, *in.Playbook, time.Now().UTC())
		value, id = out, out.ID
	case "activate_playbook":
		var out Playbook
		out, e = activatePlaybook(tx, *in.PlaybookAct, time.Now().UTC())
		value, id = out, out.ID
	case "save_proposal":
		var out Proposal
		out, e = saveProposal(tx, c, actor, *in.Proposal, time.Now().UTC())
		value, id = out, out.ID
	case "decide_proposal":
		var out Proposal
		out, e = approveProposal(tx, c, actor, *in.ProposalDec, time.Now().UTC())
		value, id = out, out.ID
	case "update_proposal":
		var out Proposal
		out, e = updateProposal(tx, *in.ProposalUpd, time.Now().UTC())
		value, id = out, out.ID
	}
	if e != nil {
		if createdEntityPath != "" {
			_ = os.Remove(createdEntityPath)
		}
		return result, e
	}
	payload, e := json.Marshal(value)
	if e != nil {
		if createdEntityPath != "" {
			_ = os.Remove(createdEntityPath)
		}
		return result, e
	}
	if e = recordEvent(tx, actor, in.Operation, in.Key, hash, id); e != nil {
		if createdEntityPath != "" {
			_ = os.Remove(createdEntityPath)
		}
		return result, e
	}
	if _, e = tx.Exec("INSERT INTO commands(actor,key,request_hash,result) VALUES(?,?,?,?)", actor, in.Key, hash, payload); e != nil {
		if createdEntityPath != "" {
			_ = os.Remove(createdEntityPath)
		}
		return result, e
	}
	if e = tx.Commit(); e != nil {
		if createdEntityPath != "" {
			_ = os.Remove(createdEntityPath)
		}
		return result, e
	}
	s.notify()
	return CommandResult{Value: payload}, nil
}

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
