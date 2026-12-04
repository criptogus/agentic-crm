package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/criptogus/agentic-crm/internal/crm"
)

func TestRevenueAndMarketingTools(t *testing.T) {
	base := setup(t)
	base.Brain.Products = []crm.Product{{ID: "keynote", Name: "Keynote", PriceMin: 100000, Currency: "BRL"}}
	as := func(id, role string) Service {
		s := base
		s.Principal = &Principal{ID: id, Role: role}
		expandRole(s.Principal)
		return s
	}
	must := func(r Result) map[string]any {
		t.Helper()
		if !r.OK {
			t.Fatalf("%+v", r.Error)
		}
		b, _ := json.Marshal(r.Data)
		var m map[string]any
		json.Unmarshal(b, &m)
		return m
	}
	lead, sales := as("leads", "lead_gen"), as("closer", "sales")
	cap := must(lead.Call("crm_marketing", []byte(`{"op":"capture","key":"c","capture":{"recipient":"ana@x.test","title":"Acme","currency":"BRL","owner":"closer","consent":{"marketing":true},"touch":{"source":"google","medium":"cpc","campaign":"brand"}}}`)))
	if cap["value"].(map[string]any)["status"] != "new_opportunity" {
		t.Fatal(cap)
	}
	mine := must(sales.Call("crm_list_opportunities", []byte(`{"owner":"me","output":{"fields":["items"]}}`)))
	opp := mine["items"].([]any)[0].(map[string]any)
	id := opp["id"].(string)
	path := must(sales.Call("crm_marketing", []byte(`{"op":"path","opportunity_id":"`+id+`"}`)))
	if path["first_touch"].(map[string]any)["channel"] != "paid_search" {
		t.Fatal(path)
	}
	opp["line_items"] = []map[string]any{{"product": "keynote", "discount_bps": 2500}}
	opp["close_date"] = "2999-01-10"
	body, _ := json.Marshal(map[string]any{"key": "li", "opportunity": opp})
	must(sales.Call("crm_save_opportunity", body))
	if r := lead.Call("crm_revenue", []byte(`{"op":"quote","key":"q","quote":{"opportunity_id":"`+id+`"}}`)); r.OK || r.Error.Code != "forbidden" {
		t.Fatal("lead_gen created a quote", r)
	}
	q := must(sales.Call("crm_revenue", []byte(`{"op":"quote","key":"q","quote":{"opportunity_id":"`+id+`"}}`)))["value"].(map[string]any)
	if q["state"] != "awaiting_approval" || q["total_minor"].(float64) != 75000 {
		t.Fatal(q)
	}
	must(sales.Call("crm_revenue", []byte(`{"op":"decide_quote","key":"d","decision":{"quote_id":"`+q["id"].(string)+`","payload_hash":"`+q["payload_hash"].(string)+`","decision":"approve","note":"approved in chat"}}`)))
	f := must(sales.Call("crm_revenue", []byte(`{"op":"forecast","months":1}`)))
	if _, ok := f["months"]; !ok {
		t.Fatal(f)
	}
	// Another team's SDR cannot read the lead's path.
	other := as("sdr2", "sdr")
	other.Principal.Visibility = "own"
	if r := other.Call("crm_marketing", []byte(`{"op":"path","opportunity_id":"`+id+`"}`)); r.OK {
		t.Fatal("hidden opportunity path leaked")
	}
	att := must(sales.Call("crm_marketing", []byte(`{"op":"attribution","group_by":"campaign"}`)))
	if !strings.Contains(dump(Result{OK: true, Data: att}), "brand") {
		t.Fatal(att)
	}
	base.Brain.Modules = map[string]bool{"marketing": false}
	if r := base.Call("crm_marketing", []byte(`{}`)); r.OK || r.Error.Code != "module_disabled" {
		t.Fatal(r)
	}
}
