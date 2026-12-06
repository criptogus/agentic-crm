package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

func linkedRecordAccess(tx *sql.Tx, c Config, owner, entity, opportunity string, access *commandAccess) error {
	if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(owner) {
		return ErrNotVisible
	}
	if entity != "" {
		if err := ValidateLink(c, Deal{EntityID: entity}); err != nil {
			return ErrNotVisible
		}
	}
	if opportunity != "" {
		d, err := dealFrom(tx, opportunity)
		if err != nil {
			return ErrNotVisible
		}
		if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(d.Owner) {
			return ErrNotVisible
		}
		if err = ValidateLink(c, d); err != nil {
			return ErrNotVisible
		}
	}
	return nil
}

func taskFrom(tx *sql.Tx, id string) (Task, error) {
	var raw []byte
	var task Task
	if err := tx.QueryRow("SELECT payload FROM tasks WHERE id=?", id).Scan(&raw); err != nil {
		return task, err
	}
	err := json.Unmarshal(raw, &task)
	return task, err
}

func triageAccess(tx *sql.Tx, c Config, item TriageItem, access *commandAccess) error {
	if err := linkedRecordAccess(tx, c, item.Owner, item.ResolvedEntityID, "", access); err != nil {
		return err
	}
	for _, id := range item.CandidateEntityIDs {
		if err := ValidateLink(c, Deal{EntityID: id}); err != nil {
			return ErrNotVisible
		}
	}
	return nil
}

// Check current records and incoming references under the write lock before a
// cached result can be returned. Removing a link must not bypass old authority.
func taskTriageCommandAccess(tx *sql.Tx, c Config, actor string, in Command, access *commandAccess) error {
	if in.Task != nil {
		if in.Task.ID != "" {
			old, err := taskFrom(tx, in.Task.ID)
			if err != nil {
				return err
			}
			if err = linkedRecordAccess(tx, c, old.Owner, old.EntityID, old.OpportunityID, access); err != nil {
				return err
			}
			if old.Kind == "follow_up" && in.Task.Kind != "follow_up" {
				return errors.New("follow_up task kind cannot be removed")
			}
		}
		return linkedRecordAccess(tx, c, in.Task.Owner, in.Task.EntityID, in.Task.OpportunityID, access)
	}
	if in.Triage != nil {
		owner := strings.TrimSpace(in.Triage.Owner)
		if owner == "" && c.Triage != nil {
			owner = strings.TrimSpace(c.Triage.DefaultOwner)
		}
		if owner == "" {
			owner = actor
		}
		if err := triageAccess(tx, c, TriageItem{Owner: owner, CandidateEntityIDs: in.Triage.CandidateEntityIDs}, access); err != nil {
			return err
		}
		var raw []byte
		err := tx.QueryRow("SELECT payload FROM triage_items WHERE ref=? AND state='open'", strings.TrimSpace(in.Triage.Ref)).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var old TriageItem
		if err = json.Unmarshal(raw, &old); err != nil {
			return err
		}
		return triageAccess(tx, c, old, access)
	}
	id := ""
	if in.TriageResolve != nil {
		id = in.TriageResolve.ID
	}
	if in.TriageAssign != nil {
		id = in.TriageAssign.ID
	}
	if id == "" {
		return nil
	}
	old, err := triageFrom(tx, id)
	if err != nil {
		return err
	}
	if err = triageAccess(tx, c, old, access); err != nil {
		return err
	}
	if in.TriageResolve != nil && in.TriageResolve.ResolvedEntityID != "" {
		return linkedRecordAccess(tx, c, old.Owner, in.TriageResolve.ResolvedEntityID, "", access)
	}
	if in.TriageAssign != nil && in.TriageAssign.Owner != "" {
		return linkedRecordAccess(tx, c, in.TriageAssign.Owner, "", "", access)
	}
	return nil
}

func taskTriageReplayAccess(tx *sql.Tx, c Config, in Command, cached []byte, access *commandAccess) error {
	if in.Task != nil {
		var previous Task
		if err := json.Unmarshal(cached, &previous); err != nil {
			return err
		}
		current, err := taskFrom(tx, previous.ID)
		if err != nil {
			return err
		}
		for _, task := range []Task{previous, current} {
			if err = linkedRecordAccess(tx, c, task.Owner, task.EntityID, task.OpportunityID, access); err != nil {
				return err
			}
		}
	}
	if in.Triage != nil || in.TriageResolve != nil || in.TriageAssign != nil {
		var previous TriageItem
		if err := json.Unmarshal(cached, &previous); err != nil {
			return err
		}
		current, err := triageFrom(tx, previous.ID)
		if err != nil {
			return err
		}
		for _, item := range []TriageItem{previous, current} {
			if err = triageAccess(tx, c, item, access); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) Task(id string) (Task, error) {
	var raw []byte
	var task Task
	err := s.DB.QueryRow("SELECT payload FROM tasks WHERE id=?", id).Scan(&raw)
	if err != nil {
		return task, err
	}
	err = json.Unmarshal(raw, &task)
	return task, err
}
func (s *Store) TriageItem(id string) (TriageItem, error) {
	var raw []byte
	var item TriageItem
	err := s.DB.QueryRow("SELECT payload FROM triage_items WHERE id=?", id).Scan(&raw)
	if err != nil {
		return item, err
	}
	err = json.Unmarshal(raw, &item)
	return item, err
}

func (s *Store) Opportunity(id string) (Deal, error) { return dealFrom(s.DB, id) }
