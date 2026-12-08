package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const DefaultResponseBytes = 16384

// DefaultListOpportunityFields is the compact list summary used when the
// caller omits output.fields on crm_list_opportunities. It keeps id, name
// (title), stage, company/person links (entity_id, contact_ids), value
// (amount_minor + currency) and updated_at — enough to triage a page inside
// the 16 KiB budget. For the full record, pass output.fields=["items"] and
// raise output.max_bytes only if that page still exceeds the budget. Do not
// send a compact list item back to crm_save_opportunity; that write replaces
// the stored record.
var DefaultListOpportunityFields = []string{
	"items.id",
	"items.title",
	"items.stage",
	"items.amount_minor",
	"items.currency",
	"items.entity_id",
	"items.contact_ids",
	"items.updated_at",
}

// ResponseOptions apply only to read operations. Writes always return their
// complete receipt; a delivery limit must never disguise a completed mutation.
type ResponseOptions struct {
	Output *ResponseBudget `json:"output,omitempty" jsonschema:"Optional read output controls"`
}
type ResponseBudget struct {
	Fields   []string `json:"fields,omitempty"`
	MaxBytes int      `json:"max_bytes,omitempty"`
}

// Explicit allowlist: mixed tools default to a read only for documented read ops.
func communicationRead(name string, args map[string]json.RawMessage) bool {
	var op string
	_ = json.Unmarshal(args["op"], &op)
	switch name {
	case "crm_status", "crm_search", "crm_get_entity", "crm_get_context", "crm_list_opportunities", "crm_events":
		return true
	case "crm_reports":
		return true
	case "crm_sources", "crm_commitments", "crm_actions", "crm_tasks", "crm_signals", "crm_insights":
		return op == "" || op == "list"
	case "crm_contacts":
		return op == "" || op == "rules" || op == "duplicates" || op == "merges" || op == "check_list" || op == "triage_list"
	case "crm_revenue":
		return op == "" || op == "forecast" || op == "accuracy" || op == "quote_status" || op == "quotes" || op == "catalog" || op == "product_history"
	case "crm_marketing":
		switch op {
		case "", "engagement", "attribution", "path", "segments", "segment_run", "journeys", "due":
			return true
		}
	case "crm_learning":
		switch op {
		case "", "messages", "experiments", "icp", "fit", "win_score", "offers", "recommendations", "nps", "nps_due", "benchmark", "coach", "weekly", "relationship":
			return true
		}
	case "crm_backups":
		return op == "" || op == "status"
	}
	return false
}

func rankPriorityRequested(args map[string]json.RawMessage) bool {
	var rank bool
	if value, ok := args["rank_priority"]; ok {
		_ = json.Unmarshal(value, &rank)
	}
	return rank
}

func prepareCommunication(name string, raw json.RawMessage) (json.RawMessage, *ResponseBudget, error) {
	var args map[string]json.RawMessage
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return raw, nil, nil
	} // normal decoder owns input errors
	read := communicationRead(name, args)
	var budget *ResponseBudget
	if value, ok := args["output"]; ok {
		dec := json.NewDecoder(strings.NewReader(string(value)))
		dec.DisallowUnknownFields()
		var b ResponseBudget
		if err := dec.Decode(&b); err != nil {
			return nil, nil, errors.New("invalid response controls")
		}
		if !read {
			return nil, nil, errors.New("response controls are read-only; writes return complete receipts")
		}
		budget = &b
		delete(args, "output")
		raw, _ = json.Marshal(args)
	}
	if !read {
		return raw, nil, nil
	}
	if budget == nil {
		budget = &ResponseBudget{}
	}
	if budget.MaxBytes == 0 {
		budget.MaxBytes = DefaultResponseBytes
	}
	if len(budget.Fields) == 0 && name == "crm_list_opportunities" && !rankPriorityRequested(args) {
		budget.Fields = append([]string(nil), DefaultListOpportunityFields...)
	}
	if budget.MaxBytes < 512 || budget.MaxBytes > 262144 {
		return nil, nil, errors.New("output.max_bytes must be 512..262144")
	}
	if len(budget.Fields) > 20 {
		return nil, nil, errors.New("output.fields is limited to 20 paths")
	}
	for _, path := range budget.Fields {
		if path == "" || len(path) > 160 {
			return nil, nil, errors.New("invalid response field path")
		}
		for _, part := range strings.Split(path, ".") {
			if part == "" {
				return nil, nil, errors.New("invalid response field path")
			}
		}
	}
	return raw, budget, nil
}

func selectResponse(value any, paths []string) any {
	switch v := value.(type) {
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = selectResponse(x, paths)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for _, path := range paths {
			key, rest, nested := strings.Cut(path, ".")
			x, ok := v[key]
			if !ok {
				continue
			}
			if !nested {
				out[key] = x
				continue
			}
			// Combine all requested children before traversing, including arrays.
			children := []string{rest}
			for _, p := range paths {
				if p != path && strings.HasPrefix(p, key+".") {
					children = append(children, strings.TrimPrefix(p, key+"."))
				}
			}
			if _, exists := out[key]; !exists {
				out[key] = selectResponse(x, children)
			}
		}
		for _, key := range []string{"total", "next_offset", "cursor", "next_cursor", "has_more", "issues", "content_truncated", "source_trust"} {
			if x, ok := v[key]; ok {
				out[key] = x
			}
		}
		return out
	default:
		return value
	}
}

func deliverResponse(result Result, budget *ResponseBudget) Result {
	if !result.OK || budget == nil {
		return result
	}
	if len(budget.Fields) > 0 {
		raw, err := json.Marshal(result.Data)
		if err != nil {
			return failure("invalid_input", err.Error(), "Check the response controls.")
		}
		var value any
		if err = json.Unmarshal(raw, &value); err != nil {
			return failure("invalid_input", err.Error(), "Check the response controls.")
		}
		result.Data = selectResponse(value, budget.Fields)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return failure("invalid_input", err.Error(), "Check the response controls.")
	}
	if len(raw) > budget.MaxBytes {
		return failure("response_too_large", fmt.Sprintf("Read response is %d bytes; budget is %d", len(raw), budget.MaxBytes), "Narrow filters, limit or output.fields; request a larger output.max_bytes only when needed. Do not repeat unchanged.")
	}
	return result
}
