package crm

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrKeyReuse = errors.New("idempotency key already used with different arguments")

type Command struct {
	Key         string `json:"key" jsonschema:"Stable unique retry key, 1 to 200 bytes; never reuse for another intent"`
	Operation   string `json:"operation" jsonschema:"save_opportunity or create_draft"`
	Opportunity *Deal  `json:"opportunity,omitempty"`
	Draft       *Draft `json:"draft,omitempty"`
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
	var result CommandResult
	if actor == "" || strings.TrimSpace(in.Key) == "" || len(in.Key) > 200 {
		return result, errors.New("actor and key required; key max 200 bytes")
	}
	switch in.Operation {
	case "save_opportunity":
		if in.Opportunity == nil || in.Draft != nil {
			return result, errors.New("exactly opportunity required")
		}
	case "create_draft":
		if in.Draft == nil || in.Opportunity != nil {
			return result, errors.New("exactly draft required")
		}
	default:
		return result, errors.New("unsupported command operation")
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
		return CommandResult{Value: json.RawMessage(cached), Replayed: true}, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return result, e
	}
	var value any
	var id string
	switch in.Operation {
	case "save_opportunity":
		if e = ValidateLink(c, *in.Opportunity); e != nil {
			return result, e
		}
		var out Deal
		out, e = saveDeal(tx, *in.Opportunity)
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
func (s *Store) Events(after int64, limit int) ([]Event, error) {
	if after < 0 || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("after must be nonnegative and limit 1..100")
	}
	rows, e := s.DB.Query("SELECT id,actor,operation,command_key,request_hash,record_id,at FROM command_events WHERE id>? ORDER BY id LIMIT ?", after, limit)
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
