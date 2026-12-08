package agent

import (
	"strings"
	"testing"
)

func TestOwnerReportPortugueseAndScopes(t *testing.T) {
	must := func(r Result) map[string]any { return mustOK(t, r) }
	s := setup(t)
	s.Brain.Language = "pt-BR"
	deal := must(s.Call("crm_save_opportunity", []byte(`{"key":"o","opportunity":{"title":"Piloto Acme","stage":"lead","currency":"BRL","amount_minor":123456789,"next_action":"Enviar proposta","due":"2000-01-01"}}`)))["value"].(map[string]any)
	must(s.Call("crm_actions", []byte(`{"op":"plan","key":"p","plan":{"opportunity_id":"`+deal["id"].(string)+`","channel":"email","recipient":"ana@acme.test","body":"Olá"}}`)))
	r := must(s.Call("crm_reports", []byte(`{"kind":"owner"}`)))
	text := r["text"].(string)
	for _, want := range []string{"Relatório dos últimos 7 dias.", "1 mensagem(ns) esperam sua aprovação", "BRL 1.234.567,89", "1 próximo(s) passo(s)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if len(r["waiting_for_you"].([]any)) != 1 || r["language"] != "pt-BR" {
		t.Fatal(r)
	}
	s.Brain.Language = ""
	en := must(s.Call("crm_reports", []byte(`{"kind":"owner","days":30}`)))["text"].(string)
	if !strings.Contains(en, "Report for the last 30 days.") || !strings.Contains(en, "BRL 1,234,567.89") {
		t.Fatal(en)
	}
	if r := s.Call("crm_reports", []byte(`{"kind":"owner","days":400}`)); r.OK {
		t.Fatal("accepted days=400")
	}
	late := ownerReportText(OwnerReport{Language: "pt-BR", WindowDays: 7, Mode: "autonomous", Sent: map[string]int{}, LatePromises: []OwnerReportItem{{What: "Mandar contrato", Due: "2026-01-02"}}})
	if !strings.Contains(late, "Modo autônomo") || !strings.Contains(late, "Mandar contrato (prazo 2026-01-02)") {
		t.Fatal(late)
	}
}
