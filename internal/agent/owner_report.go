package agent

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/criptogus/agentic-crm/internal/crm"
)

// OwnerReport is the one report written for the person who owns the
// workspace: what waits for them, what went out, which promises are late and
// how the pipeline stands. Text follows config.json language (en or pt-BR).
type OwnerReport struct {
	Language        string            `json:"language"`
	WindowDays      int               `json:"window_days"`
	GeneratedAt     string            `json:"generated_at"`
	Mode            string            `json:"execution_mode"`
	WaitingForYou   []OwnerReportItem `json:"waiting_for_you"`
	Sent            map[string]int    `json:"sent" jsonschema:"Outcomes in the window: delivered, failed, unknown"`
	LatePromises    []OwnerReportItem `json:"late_promises"`
	PromisesKept    int               `json:"promises_kept"`
	OpenPipeline    []familyTotal     `json:"open_pipeline"`
	SentExternal    *int              `json:"sent_external,omitempty" jsonschema:"Outbound sources (email/message with direction=outbound) occurred in the window: sends made outside the CRM action ledger. Absent when the caller lacks sources:read"`
	Won             int               `json:"won" jsonschema:"Won opportunities updated inside the window (active funnel only)"`
	Lost            int               `json:"lost" jsonschema:"Lost opportunities updated inside the window (active funnel only)"`
	WonTotal        int               `json:"won_total" jsonschema:"All won opportunities in the active funnel, any date (same basis as crm_reports kind=summary)"`
	LostTotal       int               `json:"lost_total" jsonschema:"All lost opportunities in the active funnel, any date"`
	Historical      HistoricalSummary `json:"historical_import" jsonschema:"Opportunities marked with the import_batch field: a bulk historical load, kept out of every active-funnel number"`
	NextActionsDue  []OwnerReportItem `json:"next_actions_due" jsonschema:"Open opportunities whose next action is due within 7 days or overdue"`
	Text            string            `json:"text" jsonschema:"Plain-language summary for the owner, ready to paste in chat"`
	VisibilityScope string            `json:"visibility_scope"`
}

// HistoricalSummary counts opportunities marked as a bulk historical load.
type HistoricalSummary struct {
	Total int `json:"total"`
	Open  int `json:"open"`
	Won   int `json:"won"`
	Lost  int `json:"lost"`
}

type OwnerReportItem struct {
	ID          string `json:"id"`
	Opportunity string `json:"opportunity,omitempty"`
	What        string `json:"what"`
	Due         string `json:"due,omitempty"`
}

func inWindow(ts string, since time.Time) bool {
	t, e := time.Parse(time.RFC3339Nano, ts)
	return e == nil && !t.Before(since)
}

func (s Service) ownerReport(days int, allow func(string) bool) (OwnerReport, error) {
	if days == 0 {
		days = 7
	}
	at := now()
	since := at.AddDate(0, 0, -days)
	lang := firstNonEmpty(s.Brain.Language, "en")
	r := OwnerReport{Language: lang, WindowDays: days, GeneratedAt: at.Format(time.RFC3339), Mode: s.Brain.ExecutionMode(),
		WaitingForYou: []OwnerReportItem{}, Sent: map[string]int{"delivered": 0, "failed": 0, "unknown": 0},
		LatePromises: []OwnerReportItem{}, OpenPipeline: []familyTotal{}, NextActionsDue: []OwnerReportItem{}, VisibilityScope: "all"}
	if allow != nil {
		r.VisibilityScope = "only opportunities you can see"
	}
	ok := func(id string) bool { return allow == nil || id == "" || allow(id) }
	deals, e := s.Store.Deals()
	if e != nil {
		return r, e
	}
	titles := map[string]string{}
	totals := map[string]*familyTotal{}
	soon := at.AddDate(0, 0, 7).Format("2006-01-02")
	for _, d := range deals {
		if !ok(d.ID) {
			continue
		}
		titles[d.ID] = d.Title
		if crm.IsHistoricalImport(d) {
			r.Historical.Total++
			switch {
			case d.Category == "won" || d.Stage == "won":
				r.Historical.Won++
			case d.Category == "lost" || d.Stage == "lost":
				r.Historical.Lost++
			default:
				r.Historical.Open++
			}
			continue
		}
		open := d.Category == "open" || (d.Category == "" && d.Stage != "won" && d.Stage != "lost")
		switch {
		case open:
			t := totals[d.Currency]
			if t == nil {
				t = &familyTotal{Currency: d.Currency}
				totals[d.Currency] = t
			}
			t.Open++
			t.Amount += d.Amount
			if d.Due != "" && d.Due <= soon {
				r.NextActionsDue = append(r.NextActionsDue, OwnerReportItem{ID: d.ID, Opportunity: d.Title, What: d.NextAction, Due: d.Due})
			}
		case d.Category == "won" || d.Stage == "won":
			r.WonTotal++
			if inWindow(d.Updated, since) {
				r.Won++
			}
		case d.Category == "lost" || d.Stage == "lost":
			r.LostTotal++
			if inWindow(d.Updated, since) {
				r.Lost++
			}
		}
	}
	for _, t := range totals {
		r.OpenPipeline = append(r.OpenPipeline, *t)
	}
	sort.Slice(r.OpenPipeline, func(i, j int) bool { return r.OpenPipeline[i].Currency < r.OpenPipeline[j].Currency })
	sort.Slice(r.NextActionsDue, func(i, j int) bool { return r.NextActionsDue[i].Due < r.NextActionsDue[j].Due })
	actions, e := s.Store.Actions()
	if e != nil {
		return r, e
	}
	for _, a := range actions {
		if !ok(a.Input.OpportunityID) {
			continue
		}
		if a.State == "awaiting_approval" {
			r.WaitingForYou = append(r.WaitingForYou, OwnerReportItem{ID: a.ID, Opportunity: titles[a.Input.OpportunityID], What: a.Input.Channel + " → " + a.Input.Recipient, Due: a.ApprovalBy})
		}
		if _, counted := r.Sent[a.State]; counted && inWindow(a.Updated, since) {
			r.Sent[a.State]++
		}
	}
	if s.authorize("sources:read") == nil {
		sources, e := s.Store.Sources()
		if e != nil {
			return r, e
		}
		n := 0
		for _, src := range sources {
			if src.Direction == "outbound" && (src.Kind == "email" || src.Kind == "message") && inWindow(src.OccurredAt, since) && s.canSeeSource(src) && ok(src.OpportunityID) {
				n++
			}
		}
		r.SentExternal = &n
	}
	commitments, e := s.Store.Commitments()
	if e != nil {
		return r, e
	}
	today := at.Format("2006-01-02")
	for _, c := range commitments {
		if !ok(c.OpportunityID) {
			continue
		}
		if c.State == "open" && c.Owner == "us" && c.Due != "" && c.Due < today {
			r.LatePromises = append(r.LatePromises, OwnerReportItem{ID: c.ID, Opportunity: titles[c.OpportunityID], What: c.Description, Due: c.Due})
		}
		if c.State == "fulfilled" && inWindow(c.FulfilledAt, since) {
			r.PromisesKept++
		}
	}
	sort.Slice(r.LatePromises, func(i, j int) bool { return r.LatePromises[i].Due < r.LatePromises[j].Due })
	r.Text = ownerReportText(r)
	return r, nil
}

// money formats minor units: "BRL 1.234,50" in pt-BR, "BRL 1,234.50" in en.
func money(minor int64, currency string, pt bool) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	thousands, decimal := ",", "."
	if pt {
		thousands, decimal = ".", ","
	}
	digits := fmt.Sprint(minor / 100)
	var b strings.Builder
	for i, ch := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteString(thousands)
		}
		b.WriteRune(ch)
	}
	return fmt.Sprintf("%s %s%s%s%02d", currency, sign, b.String(), decimal, minor%100)
}

func ownerReportText(r OwnerReport) string {
	pt := r.Language == "pt-BR"
	pick := func(en, ptText string) string {
		if pt {
			return ptText
		}
		return en
	}
	lines := []string{}
	if pt {
		lines = append(lines, fmt.Sprintf("Relatório dos últimos %d dias.", r.WindowDays))
	} else {
		lines = append(lines, fmt.Sprintf("Report for the last %d days.", r.WindowDays))
	}
	switch {
	case len(r.WaitingForYou) > 0:
		lines = append(lines, fmt.Sprintf(pick("%d message(s) wait for your approval in the owner console.", "%d mensagem(ns) esperam sua aprovação no painel do dono."), len(r.WaitingForYou)))
	case r.Mode == "autonomous":
		lines = append(lines, pick("Autonomous mode: nothing waits for you.", "Modo autônomo: nada espera por você."))
	default:
		lines = append(lines, pick("Nothing waits for your approval.", "Nada espera sua aprovação."))
	}
	lines = append(lines, fmt.Sprintf(pick("Sent: %d delivered, %d failed, %d with unknown outcome.", "Enviadas: %d entregues, %d com falha, %d com resultado incerto."), r.Sent["delivered"], r.Sent["failed"], r.Sent["unknown"]))
	if r.SentExternal != nil {
		lines = append(lines, fmt.Sprintf(pick("Sent outside the CRM (sources marked outbound): %d.", "Enviadas fora do CRM (fontes marcadas como saída): %d."), *r.SentExternal))
	}
	if len(r.LatePromises) > 0 {
		lines = append(lines, fmt.Sprintf(pick("%d promise(s) to customers are late; the oldest: %s (due %s).", "%d promessa(s) a clientes estão atrasadas; a mais antiga: %s (prazo %s)."), len(r.LatePromises), r.LatePromises[0].What, r.LatePromises[0].Due))
	}
	if r.PromisesKept > 0 {
		lines = append(lines, fmt.Sprintf(pick("%d promise(s) kept.", "%d promessa(s) cumpridas."), r.PromisesKept))
	}
	if len(r.OpenPipeline) == 0 {
		lines = append(lines, pick("No open opportunities.", "Nenhuma oportunidade aberta."))
	}
	for _, t := range r.OpenPipeline {
		lines = append(lines, fmt.Sprintf(pick("Open pipeline: %d opportunities, %s.", "Funil aberto: %d oportunidade(s), %s."), t.Open, money(t.Amount, t.Currency, pt)))
	}
	if r.Won+r.Lost+r.WonTotal+r.LostTotal > 0 {
		lines = append(lines, fmt.Sprintf(pick("Closed in the last %d days: %d won, %d lost (all time: %d won, %d lost).", "Fechadas nos últimos %d dias: %d ganhas, %d perdidas (total histórico: %d ganhas, %d perdidas)."), r.WindowDays, r.Won, r.Lost, r.WonTotal, r.LostTotal))
	}
	if r.Historical.Total > 0 {
		lines = append(lines, fmt.Sprintf(pick("Historical import (outside the active funnel): %d opportunities (%d won, %d lost, %d open).", "Carga histórica (fora do funil ativo): %d oportunidade(s) (%d ganhas, %d perdidas, %d abertas)."), r.Historical.Total, r.Historical.Won, r.Historical.Lost, r.Historical.Open))
	}
	if len(r.NextActionsDue) > 0 {
		lines = append(lines, fmt.Sprintf(pick("%d next step(s) due within a week or overdue.", "%d próximo(s) passo(s) vencem nesta semana ou já venceram."), len(r.NextActionsDue)))
	}
	return strings.Join(lines, "\n")
}
