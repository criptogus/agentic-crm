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
	// Implicit recipient/analytics links must obey the same opportunity boundary.
	checkTouch := func(touch Touch) error {
		if err := checkDeal(touch.OpportunityID); err != nil {
			return err
		}
		lead, err := leadKeyFor(tx, touch)
		if err != nil {
			return err
		}
		rows, err := tx.Query("SELECT DISTINCT opportunity_id FROM touches WHERE lead_key=? AND opportunity_id!=''", lead)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var linked string
			if err = rows.Scan(&linked); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, linked)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, linked := range ids {
			if err = checkDeal(linked); err != nil {
				return err
			}
		}
		return nil
	}
	id := ""
	evidence := []Evidence{}
	switch {
	case in.Capture != nil:
		id = in.Capture.Touch.OpportunityID
		if in.Capture.Consent != nil {
			if err := checkLearningSource(in.Capture.Consent.SourceID); err != nil {
				return err
			}
		}
	case in.Touches != nil:
		for _, touch := range in.Touches.Touches {
			if err := checkTouch(touch); err != nil {
				return err
			}
		}
	case in.Enroll != nil:
		id = in.Enroll.OpportunityID
		if err := checkTouch(Touch{Recipient: in.Enroll.Recipient, OpportunityID: id, EntityID: in.Enroll.EntityID}); err != nil {
			return err
		}
	case in.Advance != nil:
		enrollments, err := loadEnrollments(tx, "id=?", in.Advance.EnrollmentID)
		if err != nil || len(enrollments) != 1 {
			return ErrNotVisible
		}
		id = enrollments[0].opp
		if in.Advance.ActionID != "" {
			action, err := actionFrom(tx, in.Advance.ActionID)
			if err != nil {
				return ErrNotVisible
			}
			if err = checkDeal(action.Input.OpportunityID); err != nil {
				return err
			}
		}
	case in.Quote != nil:
		id = in.Quote.OpportunityID
	case in.QuoteDecision != nil:
		quote, err := quoteFrom(tx, in.QuoteDecision.QuoteID)
		if err != nil {
			return ErrNotVisible
		}
		id = quote.OpportunityID
	case in.QuoteUpdate != nil:
		quote, err := quoteFrom(tx, in.QuoteUpdate.QuoteID)
		if err != nil {
			return ErrNotVisible
		}
		id = quote.OpportunityID
		if err := checkLearningSource(in.QuoteUpdate.SourceID); err != nil {
			return err
		}
	case in.Call != nil:
		if e := checkLearningSource(in.Call.SourceID); e != nil {
			return e
		}
		src, e := sourceMetaFrom(tx, in.Call.SourceID)
		if e != nil {
			return ErrNotVisible
		}
		id = firstNonEmptyS(in.Call.OpportunityID, src.OpportunityID)
	case in.Playbook != nil:
		for _, ev := range in.Playbook.Evidence {
			switch ev.Kind {
			case "source":
				if e := checkLearningSource(ev.ID); e != nil {
					return e
				}
			case "opportunity":
				if e := checkDeal(ev.ID); e != nil {
					return e
				}
			}
		}
	case in.Proposal != nil:
		quote, err := quoteFrom(tx, in.Proposal.QuoteID)
		if err != nil {
			return ErrNotVisible
		}
		id = quote.OpportunityID
	case in.ProposalDec != nil:
		proposal, err := proposalFrom(tx, in.ProposalDec.ProposalID)
		if err != nil {
			return ErrNotVisible
		}
		id = proposal.OpportunityID
	case in.ProposalUpd != nil:
		proposal, err := proposalFrom(tx, in.ProposalUpd.ProposalID)
		if err != nil {
			return ErrNotVisible
		}
		id = proposal.OpportunityID
		if e := checkLearningSource(in.ProposalUpd.SourceID); e != nil {
			return e
		}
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
	case in.Historical != nil:
		id = in.Historical.OpportunityID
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
	case in.HistoricalOutcome != nil:
		actionID = in.HistoricalOutcome.ActionID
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
