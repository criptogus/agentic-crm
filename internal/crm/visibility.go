package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrNotVisible = errors.New("record not found or not visible")

// Resolve references under the same write lock as execution. A concurrent handoff
// cannot change authority between a preflight check and mutation. New outbound
// and learning commands also recheck visibility before returning cached results.
func checkCommandVisibility(tx *sql.Tx, in Command, access *commandAccess) error {
	if access == nil {
		return nil
	}
	checkDeal := func(id string) error {
		if id == "" || access.canSeeOwner == nil {
			return nil
		}
		d, e := dealFrom(tx, id)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotVisible
		}
		if e != nil {
			return e
		}
		if !access.canSeeOwner(d.Owner) {
			return ErrNotVisible
		}
		return nil
	}
	checkSource := func(id string) error {
		if id == "" || access.canSeeSource == nil {
			return nil
		}
		v, e := sourceMetaFrom(tx, id)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotVisible
		}
		if e != nil {
			return e
		}
		if !access.canSeeSource(v) {
			return ErrNotVisible
		}
		return nil
	}
	// Learning references also inherit their source opportunity visibility.
	checkLearningSource := func(id string) error {
		if id == "" {
			return nil
		}
		if err := checkSource(id); err != nil {
			return err
		}
		src, err := sourceMetaFrom(tx, id)
		if err != nil {
			return ErrNotVisible
		}
		return checkDeal(src.OpportunityID)
	}
	id := ""
	evidence := []Evidence{}
	switch {
	case in.NPS != nil:
		id = in.NPS.OpportunityID
		if e := checkSource(in.NPS.SourceID); e != nil {
			return e
		}
	case in.Takeover != nil:
		id = in.Takeover.OpportunityID
	case in.OptOut != nil:
		if e := checkLearningSource(in.OptOut.SourceID); e != nil {
			return e
		}
	case in.Response != nil:
		v, e := actionFrom(tx, in.Response.ActionID)
		if e != nil {
			return ErrNotVisible
		}
		id = v.Input.OpportunityID
		if e := checkLearningSource(in.Response.SourceID); e != nil {
			return e
		}
	case in.Review != nil:
		if e := checkLearningSource(in.Review.SourceID); e != nil {
			return e
		}
		src, e := sourceMetaFrom(tx, in.Review.SourceID)
		if e != nil {
			return ErrNotVisible
		}
		if e := checkDeal(src.OpportunityID); e != nil {
			return e
		}
		id = firstNonEmptyS(in.Review.OpportunityID, src.OpportunityID)
		for _, sc := range in.Review.Scores {
			evidence = append(evidence, sc.Evidence...)
		}
	case in.Opportunity != nil:
		id = in.Opportunity.ID
	case in.Reserve != nil:
		id = in.Reserve.OpportunityID
	case in.Source != nil:
		id = in.Source.OpportunityID
	case in.Commitments != nil:
		id = in.Commitments.OpportunityID
		if e := checkSource(in.Commitments.SourceID); e != nil {
			return e
		}
		for _, item := range in.Commitments.Items {
			evidence = append(evidence, item.Evidence...)
		}
	case in.Action != nil:
		id = in.Action.OpportunityID
	case in.Ack != nil:
		var raw []byte
		var v Signal
		e := tx.QueryRow("SELECT payload FROM signals WHERE id=?", in.Ack.ID).Scan(&raw)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotVisible
		}
		if e != nil {
			return e
		}
		if e = json.Unmarshal(raw, &v); e != nil {
			return e
		}
		id = v.OpportunityID
	case in.Insight != nil:
		if in.Insight.RunID != "" {
			var raw []byte
			var v ReasoningRun
			e := tx.QueryRow("SELECT payload FROM reasoning_runs WHERE id=?", in.Insight.RunID).Scan(&raw)
			if errors.Is(e, sql.ErrNoRows) {
				return ErrNotVisible
			}
			if e != nil {
				return e
			}
			if e = json.Unmarshal(raw, &v); e != nil {
				return e
			}
			id = v.Request.OpportunityID
		} else {
			id = in.Insight.OpportunityID
		}
		evidence = in.Insight.Evidence
	case in.Resolve != nil:
		v, e := commitmentFrom(tx, in.Resolve.ID)
		if errors.Is(e, sql.ErrNoRows) {
			return ErrNotVisible
		}
		if e != nil {
			return e
		}
		id = v.OpportunityID
		evidence = in.Resolve.Evidence
	}
	actionID := ""
	switch {
	case in.Grant != nil:
		actionID = in.Grant.ActionID
	case in.Dispatch != nil:
		actionID = in.Dispatch.ActionID
	case in.Outcome != nil:
		actionID = in.Outcome.ActionID
	case in.Cancel != nil:
		actionID = in.Cancel.ID
	}
	if actionID != "" {
		v, e := actionFrom(tx, actionID)
		if e != nil {
			return ErrNotVisible
		}
		id = v.Input.OpportunityID
	}
	if e := checkDeal(id); e != nil {
		return e
	}
	for _, ev := range evidence {
		var e error
		switch ev.Kind {
		case "source":
			e = checkSource(ev.ID)
		case "opportunity":
			e = checkDeal(ev.ID)
		}
		if e != nil {
			return e
		}
	}
	return nil
}
