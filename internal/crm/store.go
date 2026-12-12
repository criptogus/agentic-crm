package crm

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const SchemaVersion = 22

var ErrConflict = errors.New("conflict: record changed; reload before retrying")

type Store struct {
	DB      *sql.DB
	mu      sync.Mutex
	waiters []chan struct{}
}

type Deal struct {
	ID               string         `json:"id,omitempty"`
	Title            string         `json:"title"`
	EntityID         string         `json:"entity_id,omitempty" jsonschema:"Primary linked organization or person entity ID"`
	ContactIDs       []string       `json:"contact_ids,omitempty" jsonschema:"Optional linked person/stakeholder entity IDs"`
	Pipeline         string         `json:"pipeline,omitempty" jsonschema:"Pipeline ID from crm_status; default when omitted"`
	Stage            string         `json:"stage"`
	Category         string         `json:"category,omitempty" jsonschema:"Derived from the stage (open, won, lost); ignored on input"`
	Fields           map[string]any `json:"fields,omitempty" jsonschema:"Custom field values keyed by schema field key"`
	Amount           int64          `json:"amount_minor,omitempty"`
	Currency         string         `json:"currency"`
	NextAction       string         `json:"next_action,omitempty"`
	Due              string         `json:"due,omitempty"`
	Owner            string         `json:"owner,omitempty"`
	ExternalRef      string         `json:"external_ref,omitempty" jsonschema:"Stable reference to the record in another system (set by import)"`
	Products         []string       `json:"products,omitempty" jsonschema:"Product IDs from the catalog (config.json products) this opportunity sells; derived from line_items when present"`
	LineItems        []LineItem     `json:"line_items,omitempty" jsonschema:"Products with quantity, price and discount; when present they set amount_minor and products"`
	CloseDate        string         `json:"close_date,omitempty" jsonschema:"Expected close date YYYY-MM-DD, used by the forecast"`
	ForecastCategory string         `json:"forecast_category,omitempty" jsonschema:"pipeline (default), best_case, commit or omitted"`
	Version          int            `json:"version,omitempty"`
	Updated          string         `json:"updated_at,omitempty"`
	lastActor        string
	amountPresent    bool
	amountDecoded    bool
}

// UnmarshalJSON records whether amount_minor was present so an omitted value
// can keep the previous amount on update instead of clearing it to zero.
func (d *Deal) UnmarshalJSON(b []byte) error {
	type dealJSON Deal
	var aux dealJSON
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&aux); err != nil {
		return err
	}
	raw := map[string]json.RawMessage{}
	scan := json.NewDecoder(bytes.NewReader(b))
	if _, err := scan.Token(); err != nil {
		return err
	}
	for scan.More() {
		token, err := scan.Token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("opportunity requires an object")
		}
		if _, duplicate := raw[key]; duplicate {
			return errors.New("duplicate opportunity field")
		}
		if strings.EqualFold(key, "amount_minor") && key != "amount_minor" {
			return errors.New("use canonical amount_minor field name")
		}
		var value json.RawMessage
		if err := scan.Decode(&value); err != nil {
			return err
		}
		raw[key] = value
	}
	if v, ok := raw["amount_minor"]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		return errors.New("amount_minor must be an integer, not null")
	}
	*d = Deal(aux)
	d.amountDecoded = true
	_, d.amountPresent = raw["amount_minor"]
	return nil
}

// MarshalJSON keeps explicit JSON zero distinct from omission in command identity.
// Native Go zero values are explicit too, so their identity differs from JSON omission.
func (d Deal) MarshalJSON() ([]byte, error) {
	type plain Deal
	if d.Amount == 0 && (!d.amountDecoded || d.amountPresent) {
		return json.Marshal(struct {
			plain
			Amount int64 `json:"amount_minor"`
		}{plain(d), 0})
	}
	return json.Marshal(plain(d))
}

func newID() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}

func Open(path string) (*Store, error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if e = migrate(db); e != nil {
		db.Close()
		return nil, e
	}
	return &Store{DB: db}, nil
}

func (s *Store) notify() {
	s.mu.Lock()
	waiters := s.waiters
	s.waiters = nil
	s.mu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
}

// Subscribe returns a channel closed the next time this Store commits an event.
func (s *Store) Subscribe() <-chan struct{} {
	ch := make(chan struct{})
	s.mu.Lock()
	s.waiters = append(s.waiters, ch)
	s.mu.Unlock()
	return ch
}

func (s *Store) Deals() ([]Deal, error) {
	out := []Deal{}
	r, e := s.DB.Query("SELECT payload FROM deals ORDER BY rowid DESC")
	if e != nil {
		return out, e
	}
	defer r.Close()
	for r.Next() {
		var raw string
		var d Deal
		if e = r.Scan(&raw); e != nil {
			return out, e
		}
		if e = json.Unmarshal([]byte(raw), &d); e != nil {
			return out, e
		}
		out = append(out, d)
	}
	return out, r.Err()
}

func (s *Store) Save(d Deal) (Deal, error) {
	return s.SaveWith(Config{}.Effective(), d)
}

// SaveWith validates against an owner schema; the category is always derived.
func (s *Store) SaveWith(schema Schema, d Deal) (Deal, error) {
	if d.lastActor == "" {
		d.lastActor = "local-owner"
	}
	if e := applySchema(schema, &d); e != nil {
		return d, e
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return d, e
	}
	defer tx.Rollback()
	out, e := saveDeal(tx, d)
	if e != nil {
		return d, e
	}
	if e = recordEvent(tx, "local-owner", "save_opportunity", "", "", out.ID); e != nil {
		return d, e
	}
	if e = tx.Commit(); e != nil {
		return d, e
	}
	s.notify()
	return out, nil
}

func normalizeContacts(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > 20 {
		return nil, errors.New("at most 20 contact_ids allowed")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, errors.New("contact_ids must not contain empty values")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func saveDeal(tx *sql.Tx, d Deal) (Deal, error) {
	if strings.TrimSpace(d.Title) == "" || len(d.Title) > 300 {
		return d, errors.New("title required, max 300 characters")
	}
	contacts, err := normalizeContacts(d.ContactIDs)
	if err != nil {
		return d, err
	}
	d.ContactIDs = contacts
	if d.Category == "" {
		if e := applySchema(Config{}.Effective(), &d); e != nil {
			return d, e
		}
	}
	if d.Amount < 0 {
		return d, errors.New("amount must not be negative")
	}
	if len(d.Currency) != 3 || strings.ToUpper(d.Currency) != d.Currency {
		return d, errors.New("currency must be 3 uppercase letters")
	}
	if d.Due != "" {
		if _, e := time.Parse("2006-01-02", d.Due); e != nil {
			return d, errors.New("due must be YYYY-MM-DD")
		}
	}
	if e := validateRevenueFields(d); e != nil {
		return d, e
	}
	if len(d.ExternalRef) > 500 {
		return d, errors.New("external_ref max 500 characters")
	}
	if len(d.Owner) > 200 {
		return d, errors.New("owner max 200 characters")
	}
	old := d.Version
	fresh := d.ID == ""
	if fresh {
		d.ID = newID()
		old = 0
	}
	d.Version = old + 1
	d.Updated = time.Now().UTC().Format(time.RFC3339Nano)
	b, _ := json.Marshal(d)
	var e error
	from, fromPipeline, fromOwner, fromClose := "", "", "", ""
	if !fresh {
		if prev, pe := dealFrom(tx, d.ID); pe == nil {
			from, fromPipeline, fromOwner, fromClose = prev.Stage, pipelineOf(prev), prev.Owner, prev.CloseDate
		}
	}
	if fresh {
		_, e = tx.Exec("INSERT INTO deals VALUES(?,?,?)", d.ID, string(b), d.Version)
	} else {
		var r sql.Result
		r, e = tx.Exec("UPDATE deals SET payload=?,version=? WHERE id=? AND version=?", string(b), d.Version, d.ID, old)
		if e == nil {
			n, _ := r.RowsAffected()
			if n != 1 {
				return d, ErrConflict
			}
		}
	}
	if e != nil {
		return d, e
	}
	if fresh || from != d.Stage || fromPipeline != pipelineOf(d) {
		if _, e = tx.Exec("INSERT INTO stage_history(deal_id,pipeline,from_stage,to_stage,category,at) VALUES(?,?,?,?,?,?)", d.ID, pipelineOf(d), from, d.Stage, d.Category, d.Updated); e != nil {
			return d, e
		}
	}
	if fromClose != "" && d.CloseDate > fromClose {
		if _, e = tx.Exec("INSERT INTO close_date_changes(deal_id,from_date,to_date,at) VALUES(?,?,?,?)", d.ID, fromClose, d.CloseDate, d.Updated); e != nil {
			return d, e
		}
	}
	if !fresh && fromOwner != d.Owner {
		_, e = tx.Exec("INSERT INTO owner_history(deal_id,from_owner,to_owner,actor,at) VALUES(?,?,?,?,?)", d.ID, fromOwner, d.Owner, d.lastActor, d.Updated)
	}
	return d, e
}

func (s *Store) Export() (map[string]any, error) {
	ds, e := s.Deals()
	if e != nil {
		return nil, e
	}
	tasks, e := s.Tasks(Config{Mode: "native"})
	if e != nil {
		return nil, e
	}
	insights, e := s.Insights()
	if e != nil {
		return nil, e
	}
	signals, e := s.Signals()
	if e != nil {
		return nil, e
	}
	commitments, e := s.Commitments()
	if e != nil {
		return nil, e
	}
	actions, e := s.Actions()
	if e != nil {
		return nil, e
	}
	sources, e := s.Sources()
	if e != nil {
		return nil, e
	}
	return map[string]any{
		"schema":       "agentic-crm/v2",
		"deals":        ds,
		"commitments":  commitments,
		"actions":      actions,
		"sources":      sources,
		"insights":     insights,
		"signals":      signals,
		"native_tasks": tasks,
		"exported_at":  time.Now().UTC(),
		"note":         fmt.Sprint("Record export only: excludes command ledger, audit, reasoning reservations, budgets, lease tokens, external tasks and brain files. Use `crm backup` for encrypted full-workspace snapshots."),
	}, nil
}

func hasColumn(ctx context.Context, conn *sql.Conn, table, column string) (bool, error) {
	rows, err := conn.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func migrate(db *sql.DB) error {
	if _, e := db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;"); e != nil {
		return e
	}
	ctx := context.Background()
	conn, e := db.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	if _, e = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); e != nil {
		return e
	}
	defer conn.ExecContext(ctx, "ROLLBACK")
	var version int
	if e = conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); e != nil {
		return e
	}
	if version > SchemaVersion {
		return fmt.Errorf("unsupported database schema %d", version)
	}
	_, e = conn.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS deals(id TEXT PRIMARY KEY,payload TEXT NOT NULL,version INTEGER NOT NULL);
 CREATE INDEX IF NOT EXISTS deals_offer_bucket ON deals(`+offerBucket+`);
 CREATE TABLE IF NOT EXISTS commands(actor TEXT NOT NULL,key TEXT NOT NULL,request_hash TEXT NOT NULL,result BLOB NOT NULL,PRIMARY KEY(actor,key));
 CREATE TABLE IF NOT EXISTS command_events(id INTEGER PRIMARY KEY,actor TEXT NOT NULL,operation TEXT NOT NULL,command_key TEXT NOT NULL,request_hash TEXT NOT NULL,record_id TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS task_source_heads(provider TEXT PRIMARY KEY,generated_at INTEGER NOT NULL,hash TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS tasks(id TEXT PRIMARY KEY,payload BLOB NOT NULL,revision TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS budgets(day TEXT NOT NULL,metric TEXT NOT NULL,used INTEGER NOT NULL,PRIMARY KEY(day,metric));
 CREATE TABLE IF NOT EXISTS reasoning_runs(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS insights(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS signals(id TEXT PRIMARY KEY,payload BLOB NOT NULL,state TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS worker_status(actor TEXT PRIMARY KEY,at TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS sources(id TEXT PRIMARY KEY,external_ref TEXT NOT NULL,revision TEXT NOT NULL,payload BLOB NOT NULL,body TEXT NOT NULL DEFAULT '',UNIQUE(external_ref,revision));
 CREATE TABLE IF NOT EXISTS commitments(id TEXT PRIMARY KEY,dedupe TEXT NOT NULL UNIQUE,payload BLOB NOT NULL,state TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS actions(id TEXT PRIMARY KEY,payload BLOB NOT NULL,state TEXT NOT NULL,due INTEGER NOT NULL DEFAULT 0,lease_until INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS stage_history(id INTEGER PRIMARY KEY,deal_id TEXT NOT NULL,pipeline TEXT NOT NULL,from_stage TEXT NOT NULL,to_stage TEXT NOT NULL,category TEXT NOT NULL,at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS stage_history_deal ON stage_history(deal_id,id);
 CREATE TABLE IF NOT EXISTS webhook_cursors(url TEXT PRIMARY KEY,after INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS owner_history(id INTEGER PRIMARY KEY,deal_id TEXT NOT NULL,from_owner TEXT NOT NULL,to_owner TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS owner_history_deal ON owner_history(deal_id,id);
 CREATE TABLE IF NOT EXISTS backups(file TEXT PRIMARY KEY,created TEXT NOT NULL,bytes INTEGER NOT NULL,sha256 TEXT NOT NULL,rotated INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS backup_uploads(id INTEGER PRIMARY KEY,file TEXT NOT NULL,destination TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS wake_state(url TEXT PRIMARY KEY,fingerprint TEXT NOT NULL,sent_at INTEGER NOT NULL);`)
	if e != nil {
		return e
	}
	if version > 0 && version < 9 {
		if ok, err := hasColumn(ctx, conn, "sources", "body"); err != nil {
			return err
		} else if !ok {
			if _, err = conn.ExecContext(ctx, "ALTER TABLE sources ADD COLUMN body TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
			if _, err = conn.ExecContext(ctx, "UPDATE sources SET body=COALESCE(json_extract(payload,'$.text'),''), payload=json_remove(payload,'$.text') WHERE body=''"); err != nil {
				return err
			}
		}
		for _, col := range []string{"due", "lease_until"} {
			if ok, err := hasColumn(ctx, conn, "actions", col); err != nil {
				return err
			} else if !ok {
				if _, err = conn.ExecContext(ctx, "ALTER TABLE actions ADD COLUMN "+col+" INTEGER NOT NULL DEFAULT 0"); err != nil {
					return err
				}
			}
		}
	}
	_, e = conn.ExecContext(ctx, `
 DROP TABLE IF EXISTS events;
 DROP TABLE IF EXISTS drafts;
 DROP TABLE IF EXISTS jobs;
 CREATE INDEX IF NOT EXISTS actions_due ON actions(state,due);
 CREATE INDEX IF NOT EXISTS actions_lease ON actions(state,lease_until);
 CREATE TABLE IF NOT EXISTS read_audit(id INTEGER PRIMARY KEY,actor TEXT NOT NULL,tool TEXT NOT NULL,record_id TEXT NOT NULL,decision TEXT NOT NULL,detail TEXT NOT NULL DEFAULT '',at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS tool_usage(hour INTEGER NOT NULL,actor TEXT NOT NULL,tool TEXT NOT NULL,operation TEXT NOT NULL,outcome TEXT NOT NULL,calls INTEGER NOT NULL,total_ms REAL NOT NULL,max_ms REAL NOT NULL,last_at TEXT NOT NULL,PRIMARY KEY(hour,actor,tool,operation,outcome));
 CREATE TABLE IF NOT EXISTS usage_metadata(id INTEGER PRIMARY KEY CHECK(id=1),started_at TEXT NOT NULL);
 INSERT OR IGNORE INTO usage_metadata(id,started_at) VALUES(1,strftime('%Y-%m-%dT%H:%M:%SZ','now'));
 CREATE INDEX IF NOT EXISTS read_audit_at ON read_audit(at);
 CREATE INDEX IF NOT EXISTS read_audit_record ON read_audit(record_id);
 CREATE TABLE IF NOT EXISTS subject_requests(id INTEGER PRIMARY KEY,kind TEXT NOT NULL,subject_hash TEXT NOT NULL,summary TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS contact_optouts(recipient_key TEXT PRIMARY KEY,kind TEXT NOT NULL,reason TEXT NOT NULL,source_id TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS takeovers(opportunity_id TEXT PRIMARY KEY,person TEXT NOT NULL,reason TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS responses(id TEXT PRIMARY KEY,action_id TEXT NOT NULL,recipient_key TEXT NOT NULL,kind TEXT NOT NULL,source_id TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL,UNIQUE(action_id,kind));
 CREATE INDEX IF NOT EXISTS responses_recipient ON responses(recipient_key,at);
 CREATE TABLE IF NOT EXISTS experiments(id TEXT PRIMARY KEY,payload BLOB NOT NULL,state TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS experiment_assignments(experiment_id TEXT NOT NULL,contact_key TEXT NOT NULL,variant TEXT NOT NULL,PRIMARY KEY(experiment_id,contact_key));
 CREATE TABLE IF NOT EXISTS conversation_reviews(id TEXT PRIMARY KEY,source_id TEXT NOT NULL,opportunity_id TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(source_id));
 CREATE TABLE IF NOT EXISTS nps(id TEXT PRIMARY KEY,entity_id TEXT NOT NULL,opportunity_id TEXT NOT NULL,recipient_key TEXT NOT NULL,product TEXT NOT NULL,score INTEGER NOT NULL,source_id TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS nps_entity ON nps(entity_id,at);
 CREATE TABLE IF NOT EXISTS close_date_changes(id INTEGER PRIMARY KEY,deal_id TEXT NOT NULL,from_date TEXT NOT NULL,to_date TEXT NOT NULL,at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS close_date_changes_deal ON close_date_changes(deal_id);
 CREATE TABLE IF NOT EXISTS quotes(id TEXT PRIMARY KEY,opportunity_id TEXT NOT NULL,version INTEGER NOT NULL,state TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS quotes_opportunity ON quotes(opportunity_id,version);
 CREATE TABLE IF NOT EXISTS forecast_snapshots(week TEXT NOT NULL,month TEXT NOT NULL,owner TEXT NOT NULL,currency TEXT NOT NULL,pipeline INTEGER NOT NULL,weighted INTEGER NOT NULL,best_case INTEGER NOT NULL,commit_amount INTEGER NOT NULL,at TEXT NOT NULL,PRIMARY KEY(week,month,owner,currency));
 CREATE TABLE IF NOT EXISTS touches(id TEXT PRIMARY KEY,lead_key TEXT NOT NULL,opportunity_id TEXT NOT NULL,entity_id TEXT NOT NULL,kind TEXT NOT NULL,channel TEXT NOT NULL,points REAL NOT NULL,payload BLOB NOT NULL,at TEXT NOT NULL,UNIQUE(lead_key,kind,at,channel));
 CREATE INDEX IF NOT EXISTS touches_lead ON touches(lead_key,at);
 CREATE INDEX IF NOT EXISTS touches_opportunity ON touches(opportunity_id);
 CREATE TABLE IF NOT EXISTS identities(external_key TEXT PRIMARY KEY,lead_key TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS consents(lead_key TEXT PRIMARY KEY,marketing INTEGER NOT NULL,text TEXT NOT NULL,source_id TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS ad_spend(id TEXT PRIMARY KEY,day TEXT NOT NULL,platform TEXT NOT NULL,campaign TEXT NOT NULL,ad_id TEXT NOT NULL,currency TEXT NOT NULL,amount INTEGER NOT NULL,UNIQUE(day,platform,campaign,ad_id));
 CREATE TABLE IF NOT EXISTS segments(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS journeys(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS enrollments(id TEXT PRIMARY KEY,journey_id TEXT NOT NULL,lead_key TEXT NOT NULL,recipient TEXT NOT NULL,opportunity_id TEXT NOT NULL,entity_id TEXT NOT NULL,step INTEGER NOT NULL,next_due INTEGER NOT NULL,state TEXT NOT NULL,reason TEXT NOT NULL,enrolled_at TEXT NOT NULL);
 CREATE UNIQUE INDEX IF NOT EXISTS enrollments_active ON enrollments(journey_id,lead_key) WHERE state='active';
 CREATE TABLE IF NOT EXISTS entity_merges(duplicate_id TEXT PRIMARY KEY,survivor_id TEXT NOT NULL,payload BLOB NOT NULL,at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS entity_merges_survivor ON entity_merges(survivor_id);
 CREATE TABLE IF NOT EXISTS economics_snapshots(id TEXT PRIMARY KEY,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS economics_evidence(id TEXT PRIMARY KEY,source_ref TEXT NOT NULL,revision TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(source_ref,revision));
 CREATE TABLE IF NOT EXISTS commercial_events(id TEXT PRIMARY KEY,source_ref TEXT NOT NULL,external_ref TEXT NOT NULL,customer TEXT NOT NULL,opportunity_id TEXT NOT NULL,related_id TEXT NOT NULL,supersedes TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(source_ref,external_ref));
 CREATE INDEX IF NOT EXISTS commercial_events_customer ON commercial_events(customer);
 CREATE INDEX IF NOT EXISTS commercial_events_related ON commercial_events(related_id);
 CREATE UNIQUE INDEX IF NOT EXISTS commercial_events_correction ON commercial_events(supersedes) WHERE supersedes!='';
 CREATE TABLE IF NOT EXISTS sales_decisions(id TEXT PRIMARY KEY,opportunity_id TEXT NOT NULL,action TEXT NOT NULL,product TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL,stage TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS sales_decisions_opp ON sales_decisions(opportunity_id);
 CREATE TABLE IF NOT EXISTS decision_context(decision_id TEXT PRIMARY KEY REFERENCES sales_decisions(id),model_version TEXT NOT NULL,strategy_version TEXT NOT NULL,quote_id TEXT UNIQUE);
 CREATE TABLE IF NOT EXISTS decision_answers(decision_id TEXT PRIMARY KEY REFERENCES sales_decisions(id),outcome TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS sales_results(decision_id TEXT PRIMARY KEY REFERENCES sales_decisions(id),outcome TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS relationship_observations(id TEXT PRIMARY KEY,subject_id TEXT NOT NULL,supersedes TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS triage_items(id TEXT PRIMARY KEY,ref TEXT NOT NULL,payload BLOB NOT NULL,state TEXT NOT NULL);
 CREATE UNIQUE INDEX IF NOT EXISTS triage_open_ref ON triage_items(ref) WHERE state='open';
 CREATE INDEX IF NOT EXISTS relationship_observations_subject ON relationship_observations(subject_id);
 CREATE UNIQUE INDEX IF NOT EXISTS relationship_observations_correction ON relationship_observations(supersedes) WHERE supersedes!='';
 CREATE TABLE IF NOT EXISTS calls(id TEXT PRIMARY KEY,source_id TEXT NOT NULL UNIQUE,opportunity_id TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS calls_opportunity ON calls(opportunity_id);
 CREATE TABLE IF NOT EXISTS playbooks(id TEXT PRIMARY KEY,slug TEXT NOT NULL,version INTEGER NOT NULL,status TEXT NOT NULL,payload BLOB NOT NULL,UNIQUE(slug,version));
 CREATE INDEX IF NOT EXISTS playbooks_slug ON playbooks(slug,version);
 CREATE TABLE IF NOT EXISTS proposals(id TEXT PRIMARY KEY,opportunity_id TEXT NOT NULL,quote_id TEXT NOT NULL,version INTEGER NOT NULL,state TEXT NOT NULL,payload BLOB NOT NULL);
 CREATE INDEX IF NOT EXISTS proposals_opportunity ON proposals(opportunity_id,version);
 CREATE TABLE IF NOT EXISTS decision_policy(decision_id TEXT PRIMARY KEY REFERENCES sales_decisions(id),policy_version TEXT NOT NULL,cost_microusd INTEGER CHECK(cost_microusd>=0));
 CREATE TABLE IF NOT EXISTS result_corrections(
 decision_id TEXT NOT NULL REFERENCES sales_results(decision_id),revision INTEGER NOT NULL CHECK(revision>1),
 outcome TEXT NOT NULL,reason TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL,PRIMARY KEY(decision_id,revision));
 PRAGMA user_version=22;`)
	if e != nil {
		return e
	}
	_, e = conn.ExecContext(ctx, "COMMIT")
	return e
}
