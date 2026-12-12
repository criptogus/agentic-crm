package crm

import (
	"encoding/json"
	"strings"
	"time"
)

// ReviewTiming concerns internal review only. Dates use the UTC commitment calendar.
type ReviewTiming struct {
	State        string `json:"state"`
	ReviewOn     string `json:"review_on,omitempty"`
	CommitmentID string `json:"commitment_id,omitempty"`
	Version      int    `json:"commitment_version,omitempty"`
}

func (s *Store) TimeOfferReview(g CommercialGuidance, allow func(string) bool, visible func(Source) bool, now time.Time) (CommercialGuidance, error) {
	if g.Action != "review_offer" || g.Customer == "" {
		return g, nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT c.payload FROM commitments c JOIN deals d
 ON d.id=json_extract(c.payload,'$.opportunity_id')
 WHERE c.state='open' AND json_extract(d.payload,'$.entity_id')=?`, g.Customer)
	if err != nil {
		return g, err
	}
	defer rows.Close()
	var pending []Commitment
	for rows.Next() {
		var raw []byte
		var cm Commitment
		if err = rows.Scan(&raw); err != nil {
			return g, err
		}
		if err = json.Unmarshal(raw, &cm); err != nil {
			return g, err
		}
		if allow == nil || allow(cm.OpportunityID) {
			pending = append(pending, cm)
		}
	}
	if err = rows.Err(); err != nil {
		return g, err
	}
	var eligible []Commitment
	for _, cm := range pending {
		src, err := sourceFrom(tx, cm.SourceID)
		if err != nil {
			return g, err
		}
		if visible != nil && !visible(src) {
			continue
		}
		if src.OpportunityID != cm.OpportunityID || !sourceRevisionCurrent(tx, src) || len(cm.Evidence) == 0 {
			return withTiming(g, ReviewTiming{State: "review_commitment_evidence"}), nil
		}
		for _, ev := range cm.Evidence {
			if ev.Kind != "source" || ev.ID != src.ID || ev.Revision != src.Revision || ev.Quote == "" || !strings.Contains(src.Text, ev.Quote) {
				return withTiming(g, ReviewTiming{State: "review_commitment_evidence"}), nil
			}
		}
		eligible = append(eligible, cm)
	}
	return withTiming(g, reviewTiming(eligible, now)), nil
}

func reviewTiming(items []Commitment, now time.Time) ReviewTiming {
	today := now.UTC().Format(time.DateOnly)
	best := ReviewTiming{State: "review_now", ReviewOn: today}
	priority := 4
	for _, cm := range items {
		if cm.State != "open" {
			continue
		}
		candidate := ReviewTiming{CommitmentID: cm.ID, Version: cm.Version, ReviewOn: today}
		rank := 0
		if _, err := time.Parse(time.DateOnly, cm.Due); err != nil {
			rank, candidate.State = 2, "confirm_commitment_date"
		} else if cm.Due > today {
			rank, candidate.State, candidate.ReviewOn = 3, "await_commitment", cm.Due
		} else if cm.Due == today {
			rank, candidate.State = 1, "commitment_due_today"
		} else {
			candidate.State = "commitment_overdue"
		}
		if rank < priority || rank == priority && (candidate.ReviewOn < best.ReviewOn || candidate.ReviewOn == best.ReviewOn && candidate.CommitmentID < best.CommitmentID) {
			best, priority = candidate, rank
		}
	}
	return best
}

func withTiming(g CommercialGuidance, t ReviewTiming) CommercialGuidance {
	g.Timing = &t
	if t.State != "review_now" {
		g.Action, g.Reason, g.Recommendation = "review_commitment", t.State, nil
		if t.State == "await_commitment" {
			g.Action = "wait"
		}
	}
	return g
}
