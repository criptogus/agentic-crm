package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestContactDuplicatesPaginate(t *testing.T) {
	base := setup(t)
	call := func(body any) Result {
		b, _ := json.Marshal(body)
		return base.Call("crm_contacts", b)
	}
	// Five synthetic duplicate pairs, each pair sharing a fictional email.
	for i := 0; i < 5; i++ {
		for j := 0; j < 2; j++ {
			b, _ := json.Marshal(map[string]any{"key": fmt.Sprintf("dup-%d-%d", i, j), "entity": map[string]any{
				"kind": "person", "name": fmt.Sprintf("Sample Person %d%c", i, 'a'+j),
				"metadata": map[string]string{"email": fmt.Sprintf("person%d@example.test", i)},
			}})
			mustOK(t, base.Call("crm_save_entity", b))
		}
	}
	firstIDs := func(groups []any) []string {
		out := []string{}
		for _, g := range groups {
			out = append(out, g.(map[string]any)["members"].([]any)[0].(map[string]any)["id"].(string))
		}
		return out
	}

	all := mustOK(t, call(map[string]any{"op": "duplicates"}))
	if all["total"].(float64) != 5 || len(all["groups"].([]any)) != 5 || all["next_offset"] != nil {
		t.Fatal("default page should hold all five groups", all)
	}
	if all["instruction"] == nil || !strings.Contains(all["instruction"].(string), "nothing was merged") {
		t.Fatal("instruction changed", all["instruction"])
	}
	order := firstIDs(all["groups"].([]any))

	seen := []string{}
	offset := 0
	for pages := 0; ; pages++ {
		if pages > 5 {
			t.Fatal("pagination did not terminate")
		}
		p := mustOK(t, call(map[string]any{"op": "duplicates", "limit": 2, "offset": offset}))
		if p["total"].(float64) != 5 {
			t.Fatal("total must count all groups", p)
		}
		groups := p["groups"].([]any)
		if len(groups) > 2 {
			t.Fatal("limit ignored", p)
		}
		seen = append(seen, firstIDs(groups)...)
		if p["next_offset"] == nil {
			break
		}
		offset = int(p["next_offset"].(float64))
	}
	if strings.Join(seen, ",") != strings.Join(order, ",") {
		t.Fatalf("paged order %v differs from full order %v", seen, order)
	}

	past := mustOK(t, call(map[string]any{"op": "duplicates", "offset": 10}))
	if len(past["groups"].([]any)) != 0 || past["total"].(float64) != 5 || past["next_offset"] != nil {
		t.Fatal("offset past end", past)
	}
	if r := call(map[string]any{"op": "duplicates", "limit": 101}); r.Error == nil {
		t.Fatal("out-of-range limit accepted")
	}
}

func TestDecodeUnknownFieldListsAcceptedArguments(t *testing.T) {
	type inner struct {
		Limit  int `json:"limit,omitempty"`
		Offset int `json:"offset"`
	}
	type target struct {
		inner
		Op      string `json:"op"`
		Hidden  string `json:"-"`
		Key     string `json:"key,omitempty"`
		private string
	}
	var v target
	e := decode(json.RawMessage(`{"op":"x","bogus":1}`), &v)
	if e == nil {
		t.Fatal("unknown field accepted")
	}
	msg := e.Error()
	if !strings.HasPrefix(msg, `json: unknown field "bogus"`) {
		t.Fatal("original prefix lost:", msg)
	}
	if !strings.Contains(msg, "accepted arguments: key, limit, offset, op") {
		t.Fatal("accepted arguments missing or wrong:", msg)
	}
	if strings.Contains(msg, "Hidden") || strings.Contains(msg, "private") || strings.Contains(msg, "inner") {
		t.Fatal("unexpected names listed:", msg)
	}
	_ = v.private

	// Through the public tool surface: ContactsInput embeds Page.
	r := setup(t).Call("crm_contacts", json.RawMessage(`{"op":"duplicates","nope":true}`))
	if r.Error == nil {
		t.Fatal("unknown argument accepted")
	}
	for _, want := range []string{`json: unknown field "nope"`, "accepted arguments:", "op", "limit", "offset"} {
		if !strings.Contains(r.Error.Message, want) {
			t.Fatalf("message %q missing %q", r.Error.Message, want)
		}
	}
}
