package agent

import (
	"strings"
	"testing"
)

func TestPanelAggregatesDigestTiersFollowUpsAndTriage(t *testing.T) {
	s := setup(t)
	must := func(r Result) map[string]any { return mustOK(t, r) }
	must(s.Call("crm_save_entity", []byte(`{"key":"e1","entity":{"kind":"person","name":"Ana Example","metadata":{"tier":"key-account","email":"ana@example.test"}}}`)))
	must(s.Call("crm_save_entity", []byte(`{"key":"e2","entity":{"kind":"person","name":"Ben Example","metadata":{"email":"ben@example.test"}}}`)))
	deal := must(s.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"Acme pilot","stage":"lead","currency":"USD","amount_minor":100000}}`)))["value"].(map[string]any)
	_ = deal
	task := must(s.Call("crm_tasks", []byte(`{"op":"save","key":"fu1","task":{"title":"Call Ana Example","state":"open","owner":"sales","kind":"follow_up","due":"2000-01-01T00:00:00Z"}}`)))["value"].(map[string]any)
	if r := s.Call("crm_tasks", []byte(`{"op":"save","key":"fu1-bad","task":{"id":"`+task["id"].(string)+`","revision":"`+task["revision"].(string)+`","title":"Call Ana Example","state":"done","owner":"sales","kind":"follow_up"}}`)); r.OK {
		t.Fatal("follow-up done without evidence accepted through the tool")
	}
	must(s.Call("crm_tasks", []byte(`{"op":"save","key":"fu1-done","task":{"id":"`+task["id"].(string)+`","revision":"`+task["revision"].(string)+`","title":"Call Ana Example","state":"done","owner":"sales","kind":"follow_up","completed_at":"2026-01-01T00:00:00Z","evidence_ref":"msg-42"}}`)))
	item := must(s.Call("crm_contacts", []byte(`{"op":"triage_add","key":"t1","triage":{"ref":"fair:1","name":"Alex Example","question":"Which Alex is this?","owner":"ops"}}`)))["value"].(map[string]any)
	if item["owner"] != "ops" || item["due_at"] == "" {
		t.Fatal(item)
	}
	queue := must(s.Call("crm_contacts", []byte(`{"op":"triage_list"}`)))
	if queue["total"].(float64) != 1 || !strings.Contains(queue["instruction"].(string), "Never merge by similar name") {
		t.Fatal(queue)
	}
	panel := must(s.Call("crm_reports", []byte(`{"kind":"panel","days":30}`)))
	digest := panel["digest"].(map[string]any)
	if len(digest["open_pipeline"].([]any)) != 1 {
		t.Fatal("panel digest missing pipeline", digest)
	}
	fu := panel["follow_ups"].(map[string]any)
	if fu["status"] != "ok" || fu["done"].(float64) != 1 || fu["completion_rate"].(float64) != 1 {
		t.Fatal("panel follow-ups", fu)
	}
	triage := panel["triage"].(map[string]any)
	if triage["open"].(float64) != 1 || triage["open_by_owner"].(map[string]any)["ops"].(float64) != 1 {
		t.Fatal("panel triage", triage)
	}
	if len(panel["triage_queue"].([]any)) != 1 {
		t.Fatal("panel triage queue", panel["triage_queue"])
	}
	tiers := panel["tiers"].([]any)
	if len(tiers) != 1 || tiers[0].(map[string]any)["tier"] != "key-account" || panel["untiered_entities"].(float64) != 1 {
		t.Fatal("panel tiers", tiers, panel["untiered_entities"])
	}
	if r := s.Call("crm_reports", []byte(`{"kind":"panel","days":400}`)); r.OK {
		t.Fatal("accepted panel days=400")
	}
}
