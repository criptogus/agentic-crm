package crm

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// OpportunityChanges keeps JSON integers exact and rejects ambiguous duplicate keys.
type OpportunityChanges map[string]json.RawMessage

func (c *OpportunityChanges) UnmarshalJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil {
		return err
	}
	if tok != json.Delim('{') {
		return errors.New("changes must be an object")
	}
	fields := OpportunityChanges{}
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return err
		}
		key, ok := tok.(string)
		if !ok {
			return errors.New("invalid change field")
		}
		if _, exists := fields[key]; exists {
			return errors.New("duplicate change field")
		}
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return err
		}
		fields[key] = value
	}
	if _, err = d.Token(); err != nil {
		return err
	}
	if _, err = d.Token(); err != io.EOF {
		return errors.New("invalid changes object")
	}
	*c = fields
	return nil
}

// patchDeal runs inside the command transaction; changes are part of its retry identity.
func patchDeal(current, ref Deal, changes map[string]json.RawMessage) (Deal, error) {
	if ref.ID == "" || ref.Version < 1 || ref.Version != current.Version {
		return Deal{}, ErrConflict
	}
	// Prevent silently ignored full-record fields alongside a patch reference.
	rawRef, _ := json.Marshal(ref)
	var reference map[string]json.RawMessage
	if err := json.Unmarshal(rawRef, &reference); err != nil {
		return Deal{}, err
	}
	for k, v := range reference {
		if k == "id" || k == "version" {
			continue
		}
		if string(v) != `""` && string(v) != "0" && string(v) != "null" {
			return Deal{}, errors.New("patch opportunity must contain only id and version; put edits in changes")
		}
	}
	allowed := map[string]bool{}
	for _, k := range []string{"title", "entity_id", "contact_ids", "pipeline", "stage", "fields", "amount_minor", "currency", "next_action", "due", "owner", "external_ref", "products", "line_items", "close_date", "forecast_category"} {
		allowed[k] = true
	}
	raw, err := json.Marshal(current)
	if err != nil {
		return Deal{}, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return Deal{}, err
	}
	for k, v := range changes {
		if !allowed[k] || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return Deal{}, errors.New("patch requires mutable canonical fields and non-null values; clear with empty string, array or object")
		}
		fields[k] = v
	}
	raw, err = json.Marshal(fields)
	if err != nil {
		return Deal{}, err
	}
	var out Deal
	err = json.Unmarshal(raw, &out)
	return out, err
}
