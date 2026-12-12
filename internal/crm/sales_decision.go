package crm

import (
	"database/sql"
	"errors"
	"regexp"
	"time"
)

// Decisions are observations, never authority to execute an action.
type SalesDecisionInput struct {
	CorrectsRevision *int64 `json:"corrects_revision,omitempty" jsonschema:"Current report revision, only for explicit corrections by its reporter"`
	CorrectionReason string `json:"correction_reason,omitempty" jsonschema:"entry_error or new_evidence, corrections only"`
	PolicyVersion    string `json:"policy_version,omitempty"`
	CostMicroUSD     *int64 `json:"cost_microusd,omitempty" jsonschema:"Reported decision cost in millionths of USD"`
	ModelVersion     string `json:"model_version,omitempty" jsonschema:"Immutable model release identifier, not a prompt"`
	StrategyVersion  string `json:"strategy_version,omitempty" jsonschema:"Immutable commercial strategy identifier"`
	QuoteID          string `json:"quote_id,omitempty" jsonschema:"Bind an offer to one pre-send quote version for automatic reconciliation"`

	OpportunityID string `json:"opportunity_id"`
	Action        string `json:"action,omitempty" jsonschema:"offer, follow_up, wait or skip when creating a decision"`
	Product       string `json:"product,omitempty" jsonschema:"Catalog ID required for offer"`
	DecisionID    string `json:"decision_id,omitempty" jsonschema:"For a result only, supply the original decision ID and outcome"`
	Outcome       string `json:"outcome,omitempty" jsonschema:"Agent-reported accepted, rejected or no_response"`
}
type SalesDecision struct {
	ReportRevision   int64  `json:"report_revision,omitempty"`
	OriginalOutcome  string `json:"original_outcome,omitempty"`
	CorrectionReason string `json:"correction_reason,omitempty"`
	QuoteOutcome     string `json:"quote_outcome,omitempty"`
	QuoteAnsweredAt  string `json:"quote_answered_at,omitempty"`
	Reconciliation   string `json:"reconciliation,omitempty"`
	PolicyVersion    string `json:"policy_version,omitempty"`
	CostMicroUSD     *int64 `json:"cost_microusd,omitempty" jsonschema:"Reported decision cost in millionths of USD"`
	ModelVersion     string `json:"model_version,omitempty" jsonschema:"Immutable model release identifier, not a prompt"`
	StrategyVersion  string `json:"strategy_version,omitempty" jsonschema:"Immutable commercial strategy identifier"`
	QuoteID          string `json:"quote_id,omitempty" jsonschema:"Bind an offer to one pre-send quote version for automatic reconciliation"`

	ID            string `json:"id"`
	OpportunityID string `json:"opportunity_id"`
	Action        string `json:"action"`
	Product       string `json:"product,omitempty"`
	Actor         string `json:"actor"`
	Created       string `json:"created"`
	Stage         string `json:"stage"`
	Outcome       string `json:"outcome"`
	ReportedBy    string `json:"reported_by,omitempty"`
	ReportedAt    string `json:"reported_at,omitempty"`
}

func checkDecisionAccess(tx *sql.Tx, id string, access *commandAccess) error {
	d, err := dealFrom(tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotVisible
	}
	if err != nil {
		return err
	}
	if access != nil && access.canSeeOwner != nil && !access.canSeeOwner(d.Owner) {
		return ErrNotVisible
	}
	return nil
}

var decisionVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$`)

func recordSalesDecision(tx *sql.Tx, c Config, actor string, in SalesDecisionInput) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if in.DecisionID != "" {
		if in.PolicyVersion != "" || in.CostMicroUSD != nil || in.ModelVersion != "" || in.StrategyVersion != "" || in.QuoteID != "" || in.Action != "" || in.Product != "" || (in.Outcome != "accepted" && in.Outcome != "rejected" && in.Outcome != "no_response") {
			return "", errors.New("result requires only decision_id, opportunity_id and accepted, rejected or no_response outcome")
		}
		if in.CorrectsRevision != nil || in.CorrectionReason != "" {
			return correctSalesResult(tx, actor, now, in)
		}
		res, err := tx.Exec("INSERT INTO sales_results(decision_id,outcome,actor,at) SELECT id,?,?,? FROM sales_decisions WHERE id=? AND opportunity_id=? ON CONFLICT(decision_id) DO NOTHING", in.Outcome, actor, now, in.DecisionID, in.OpportunityID)
		if err != nil {
			return "", err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return "", err
		}
		if n != 1 {
			return "", errors.New("decision unavailable or already resolved")
		}
		return in.DecisionID, nil
	}
	if in.Outcome != "" || in.CorrectsRevision != nil || in.CorrectionReason != "" {
		return "", errors.New("outcome requires decision_id")
	}
	if in.CostMicroUSD != nil && (*in.CostMicroUSD < 0 || *in.CostMicroUSD > 1<<53-1) {
		return "", errors.New("cost_microusd must be a nonnegative safe integer")
	}
	for _, v := range []string{in.PolicyVersion, in.ModelVersion, in.StrategyVersion} {
		if v != "" && !decisionVersion.MatchString(v) {
			return "", errors.New("invalid decision version identifier")
		}
	}
	if in.QuoteID != "" {
		q, err := quoteFrom(tx, in.QuoteID)
		if err != nil || q.OpportunityID != in.OpportunityID || in.Action != "offer" || (q.State != "approved" && q.State != "awaiting_approval") {
			return "", ErrNotVisible
		}
		match := false
		for _, item := range q.Items {
			if item.Product == in.Product {
				match = true
			}
		}
		if !match {
			return "", errors.New("decision product absent from quote")
		}
	}
	switch in.Action {
	case "offer":
		if _, ok := c.product(in.Product); !ok {
			return "", errors.New("offer requires catalog product")
		}
	case "follow_up", "wait", "skip":
		if in.Product != "" {
			return "", errors.New("product only applies to offer")
		}
	default:
		return "", errors.New("unknown decision action")
	}
	d, err := dealFrom(tx, in.OpportunityID)
	if err != nil {
		return "", err
	}
	id := newID()
	_, err = tx.Exec("INSERT INTO sales_decisions(id,opportunity_id,action,product,actor,at,stage) VALUES(?,?,?,?,?,?,?)", id, d.ID, in.Action, in.Product, actor, now, d.Stage)
	if err == nil && (in.ModelVersion != "" || in.StrategyVersion != "" || in.QuoteID != "") {
		_, err = tx.Exec("INSERT INTO decision_context(decision_id,model_version,strategy_version,quote_id) VALUES(?,?,?,nullif(?,''))", id, in.ModelVersion, in.StrategyVersion, in.QuoteID)
	}
	if err == nil && (in.PolicyVersion != "" || in.CostMicroUSD != nil) {
		_, err = tx.Exec("INSERT INTO decision_policy(decision_id,policy_version,cost_microusd) VALUES(?,?,?)", id, in.PolicyVersion, in.CostMicroUSD)
	}
	return id, err
}

func (s *Store) SalesDecisions(id string, owner func(string) bool, revenue bool) ([]SalesDecision, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = checkDecisionAccess(tx, id, &commandAccess{canSeeOwner: owner}); err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT d.id,d.opportunity_id,d.action,d.product,d.actor,d.at,d.stage,coalesce(x.outcome,r.outcome,'unknown'),coalesce(r.actor,''),coalesce(x.at,r.at,''),
 coalesce(x.revision,case when r.decision_id is null then 0 else 1 end),case when x.revision is null then '' else r.outcome end,coalesce(x.reason,''),
 coalesce(p.policy_version,''),p.cost_microusd,coalesce(c.model_version,''),coalesce(c.strategy_version,''),coalesce(c.quote_id,''),coalesce(a.outcome,''),coalesce(a.at,'')
 FROM sales_decisions d LEFT JOIN decision_policy p ON p.decision_id=d.id LEFT JOIN decision_context c ON c.decision_id=d.id LEFT JOIN decision_answers a ON a.decision_id=d.id LEFT JOIN sales_results r ON r.decision_id=d.id
 LEFT JOIN result_corrections x ON x.decision_id=r.decision_id AND x.revision=(SELECT max(revision) FROM result_corrections WHERE decision_id=r.decision_id)
 WHERE d.opportunity_id=? ORDER BY d.rowid DESC LIMIT 101`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SalesDecision{}
	for rows.Next() {
		var v SalesDecision
		if err = rows.Scan(&v.ID, &v.OpportunityID, &v.Action, &v.Product, &v.Actor, &v.Created, &v.Stage, &v.Outcome, &v.ReportedBy, &v.ReportedAt, &v.ReportRevision, &v.OriginalOutcome, &v.CorrectionReason, &v.PolicyVersion, &v.CostMicroUSD, &v.ModelVersion, &v.StrategyVersion, &v.QuoteID, &v.QuoteOutcome, &v.QuoteAnsweredAt); err != nil {
			return nil, err
		}
		if !revenue {
			v.CostMicroUSD = nil
			v.QuoteID, v.QuoteOutcome, v.QuoteAnsweredAt = "", "", ""
		} else if v.QuoteID != "" {
			switch {
			case v.QuoteOutcome == "":
				v.Reconciliation = "unconfirmed"
			case v.Outcome == "unknown":
				v.Outcome = v.QuoteOutcome
				v.Reconciliation = "quote_only"
			case v.Outcome == v.QuoteOutcome:
				v.Reconciliation = "matched"
			default:
				v.Reconciliation = "conflict"
			}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Append only when the original reporter still owns the supplied revision.
// The comparison and insert share a single statement so concurrent retries
// cannot both advance the same revision.
func correctSalesResult(tx *sql.Tx, actor, now string, in SalesDecisionInput) (string, error) {
	if in.CorrectsRevision == nil || *in.CorrectsRevision < 1 || (in.CorrectionReason != "entry_error" && in.CorrectionReason != "new_evidence") {
		return "", errors.New("correction requires a positive report revision and entry_error or new_evidence")
	}
	res, err := tx.Exec(`INSERT INTO result_corrections(decision_id,revision,outcome,reason,actor,at)
 SELECT r.decision_id,coalesce(x.revision,1)+1,?,?,r.actor,?
 FROM sales_results r JOIN sales_decisions d ON d.id=r.decision_id
 LEFT JOIN result_corrections x ON x.decision_id=r.decision_id AND x.revision=(SELECT max(revision) FROM result_corrections WHERE decision_id=r.decision_id)
 WHERE r.decision_id=? AND d.opportunity_id=? AND r.actor=?
 AND coalesce(x.revision,1)=? AND coalesce(x.outcome,r.outcome)<>?`,
		in.Outcome, in.CorrectionReason, now, in.DecisionID, in.OpportunityID, actor, *in.CorrectsRevision, in.Outcome)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", errors.New("report unavailable, stale or unchanged")
	}
	return in.DecisionID, nil
}
