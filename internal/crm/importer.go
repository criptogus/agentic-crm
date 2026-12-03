package crm

// Import from files a company already has (Markdown notes with frontmatter or a
// CSV export), with a suggested schema, idempotent upserts keyed by external_ref
// and a shadow report that compares the CRM with the source. Owner-only (CLI).

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type ImportSource struct {
	Namespace string `json:"namespace,omitempty" jsonschema:"Stable source identity; defaults to its canonical absolute path"`
	Kind      string `json:"kind" jsonschema:"markdown or csv"`
	Path      string `json:"path"`
	IDColumn  string `json:"id_column,omitempty" jsonschema:"CSV column with a stable ID; row numbers are used otherwise"`
}

type ImportPlan struct {
	Source          ImportSource      `json:"source"`
	Pipeline        string            `json:"pipeline"`
	TitleField      string            `json:"title_field"`
	StageField      string            `json:"stage_field"`
	StageMap        map[string]string `json:"stage_map" jsonschema:"Source stage value -> CRM stage ID"`
	AmountField     string            `json:"amount_field,omitempty"`
	AmountScale     int               `json:"amount_scale,omitempty" jsonschema:"Multiply amounts by this to get minor units; default 100"`
	CurrencyField   string            `json:"currency_field,omitempty"`
	DefaultCurrency string            `json:"default_currency"`
	OwnerField      string            `json:"owner_field,omitempty"`
	OwnerMap        map[string]string `json:"owner_map,omitempty" jsonschema:"Source owner value -> agent ID"`
	DueField        string            `json:"due_field,omitempty"`
	NextActionField string            `json:"next_action_field,omitempty"`
	Fields          map[string]string `json:"fields,omitempty" jsonschema:"CRM field key -> source field"`
	SuggestedSchema *Schema           `json:"suggested_schema,omitempty" jsonschema:"Paste into config.json schema (adjusted) before importing"`
	Notes           []string          `json:"notes,omitempty"`
}

type record struct {
	Ref    string
	Values map[string]any
}

// Reference namespaces prevent identical row IDs or relative paths in different
// sources from silently merging. Explicit namespaces survive source relocation.
func (src ImportSource) referencePrefix() (string, error) {
	identity := strings.TrimSpace(src.Namespace)
	if identity == "" {
		absolute, err := filepath.Abs(src.Path)
		if err != nil {
			return "", err
		}
		canonical, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return "", err
		}
		identity = canonical
	}
	kind := src.Kind
	if kind == "markdown" {
		kind = "md"
	}
	return kind + ":" + digest(identity)[:24] + ":", nil
}

func uniqueRecords(records []record) error {
	seen := map[string]bool{}
	for _, record := range records {
		if seen[record.Ref] {
			return fmt.Errorf("duplicate source identity %s", record.Ref)
		}
		seen[record.Ref] = true
	}
	return nil
}

func readRecords(src ImportSource) ([]record, error) {
	prefix, err := src.referencePrefix()
	if err != nil {
		return nil, err
	}
	switch src.Kind {
	case "markdown":
		out := []record{}
		root, e := os.OpenRoot(src.Path)
		if e != nil {
			return nil, e
		}
		defer root.Close()
		e = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && p != "." {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(p), ".md") {
				return nil
			}
			b, err := root.ReadFile(p)
			if err != nil {
				return err
			}
			if len(b) > 1<<20 {
				return fmt.Errorf("%s: note exceeds 1 MiB", p)
			}
			s := strings.ReplaceAll(string(b), "\r\n", "\n")
			if !strings.HasPrefix(s, "---\n") {
				return nil
			}
			parts := strings.SplitN(s[4:], "\n---", 2)
			meta := map[string]any{}
			if len(parts) != 2 {
				return fmt.Errorf("%s: unterminated frontmatter", p)
			}
			if err := yaml.Unmarshal([]byte(parts[0]), &meta); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			out = append(out, record{Ref: prefix + filepath.ToSlash(p), Values: meta})
			return nil
		})
		if e != nil {
			return nil, e
		}
		return out, uniqueRecords(out)
	case "csv":
		f, e := os.Open(src.Path)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		r := csv.NewReader(f)
		r.FieldsPerRecord = -1
		rows, e := r.ReadAll()
		if e != nil {
			return nil, e
		}
		if len(rows) < 1 {
			return nil, errors.New("empty csv")
		}
		head := rows[0]
		columns := map[string]bool{}
		for _, h := range head {
			h = strings.TrimSpace(h)
			if h == "" || columns[h] {
				return nil, errors.New("CSV headers must be nonempty and unique")
			}
			columns[h] = true
		}
		if src.IDColumn != "" && !columns[src.IDColumn] {
			return nil, errors.New("CSV ID column does not exist")
		}
		out := []record{}
		for i, row := range rows[1:] {
			v := map[string]any{}
			for j, h := range head {
				if j < len(row) && strings.TrimSpace(row[j]) != "" {
					v[strings.TrimSpace(h)] = strings.TrimSpace(row[j])
				}
			}
			ref := fmt.Sprintf("%srow:%d", prefix, i+2)
			if src.IDColumn != "" {
				id, _ := v[src.IDColumn].(string)
				if id == "" {
					return nil, fmt.Errorf("CSV row %d has no stable ID", i+2)
				}
				ref = prefix + id
			}
			out = append(out, record{Ref: ref, Values: v})
		}
		return out, uniqueRecords(out)
	}
	return nil, errors.New("source kind must be markdown or csv")
}

var keyClean = regexp.MustCompile(`[^a-z0-9_]+`)

func fieldKey(s string) string {
	k := strings.Trim(keyClean.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "_"), "_")
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "f_" + k
	}
	if len(k) > 50 {
		k = k[:50]
	}
	return k
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case time.Time:
		return x.Format("2006-01-02")
	case []any:
		parts := []string{}
		for _, p := range x {
			parts = append(parts, str(p))
		}
		return strings.Join(parts, ", ")
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(strings.NewReplacer("R$", "", "US$", "", "$", "", "€", "", " ", "").Replace(s))
	if s == "" {
		return 0, false
	}
	if strings.Count(s, ",") == 1 && strings.Count(s, ".") >= 1 && strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
		s = strings.ReplaceAll(s, ".", "")
	}
	s = strings.Replace(s, ",", ".", 1)
	f, e := strconv.ParseFloat(s, 64)
	return f, e == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func parseDate(s string) (string, bool) {
	for _, l := range []string{"2006-01-02", time.RFC3339, "02/01/2006", "2006-01-02 15:04:05"} {
		if t, e := time.Parse(l, s); e == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

var sensitive = regexp.MustCompile(`(?i)phone|telefone|celular|whats|email|e-mail|cpf|cnpj|rg\b|passport|senha|password|token|secret`)

func pick(cols map[string]int, names ...string) string {
	for _, n := range names {
		for c := range cols {
			if strings.EqualFold(c, n) {
				return c
			}
		}
	}
	return ""
}

// SuggestImport inspects the source and proposes a plan and schema. Nothing is
// written. Contact fields (phone, email, documents) are never proposed as fields.
func SuggestImport(src ImportSource) (ImportPlan, error) {
	p := ImportPlan{Source: src, Pipeline: "imported", DefaultCurrency: "BRL", AmountScale: 100, StageMap: map[string]string{}, Fields: map[string]string{}}
	recs, e := readRecords(src)
	if e != nil {
		return p, e
	}
	if len(recs) == 0 {
		return p, errors.New("no records found")
	}
	cols := map[string]int{}
	values := map[string][]string{}
	for _, r := range recs {
		for k, v := range r.Values {
			s := str(v)
			if s == "" {
				continue
			}
			cols[k]++
			if len(values[k]) < 5000 {
				values[k] = append(values[k], s)
			}
		}
	}
	p.TitleField = pick(cols, "title", "name", "nome", "deal", "empresa", "company", "titulo")
	p.StageField = pick(cols, "stage_canonic", "stage", "estagio", "etapa", "status", "fase")
	p.AmountField = pick(cols, "amount", "valor", "valor_bruto", "value", "price", "preco")
	p.CurrencyField = pick(cols, "currency", "moeda")
	p.OwnerField = pick(cols, "owner", "responsavel", "dono", "vendedor")
	p.DueField = pick(cols, "next_best_action_due", "proximo_followup", "due", "prazo", "follow_up")
	p.NextActionField = pick(cols, "next_best_action", "next_action", "proxima_acao")
	core := map[string]bool{p.TitleField: true, p.StageField: true, p.AmountField: true, p.CurrencyField: true, p.OwnerField: true, p.DueField: true, p.NextActionField: true, "type": true, "id": true}
	if p.TitleField == "" {
		p.Notes = append(p.Notes, "No title column recognized: set title_field.")
	}
	stages := []Stage{}
	if p.StageField != "" {
		counts := map[string]int{}
		for _, v := range values[p.StageField] {
			counts[v]++
		}
		names := []string{}
		for v := range counts {
			names = append(names, v)
		}
		sort.Slice(names, func(i, j int) bool { return counts[names[i]] > counts[names[j]] })
		seen := map[string]bool{}
		for _, v := range names {
			id := fieldKey(v)
			if seen[id] {
				id = fmt.Sprintf("%s_%d", id, len(seen))
			}
			seen[id] = true
			cat := "open"
			l := strings.ToLower(v)
			switch {
			case strings.Contains(l, "won") || strings.Contains(l, "ganh") || strings.Contains(l, "fechad") || strings.Contains(l, "closed_won") || strings.Contains(l, "contratad"):
				cat = "won"
			case strings.Contains(l, "lost") || strings.Contains(l, "perd") || strings.Contains(l, "cancel") || strings.Contains(l, "descart"):
				cat = "lost"
			}
			stages = append(stages, Stage{ID: id, Name: v, Category: cat})
			p.StageMap[v] = id
		}
		if len(stages) > 20 {
			p.Notes = append(p.Notes, fmt.Sprintf("%d distinct stages found; a pipeline allows 20. Merge values in stage_map.", len(stages)))
		}
	} else {
		p.Notes = append(p.Notes, "No stage column recognized: set stage_field and stage_map.")
	}
	hasOpen := false
	for _, st := range stages {
		if st.Category == "open" {
			hasOpen = true
		}
	}
	if !hasOpen {
		stages = append(stages, Stage{ID: "open", Name: "Open", Category: "open"})
	}
	fields := []FieldDef{}
	keys := []string{}
	for k := range cols {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if core[k] || cols[k] < 1 {
			continue
		}
		if sensitive.MatchString(k) {
			p.Notes = append(p.Notes, "Skipped contact or sensitive column "+k+"; keep it in the brain, not as an opportunity field.")
			continue
		}
		if len(fields) >= 60 {
			p.Notes = append(p.Notes, "More than 60 extra columns; only the first 60 are proposed.")
			break
		}
		f := FieldDef{Key: fieldKey(k), Label: k, Type: inferType(values[k])}
		if f.Type == "enum" {
			f.Options = distinct(values[k])
		}
		fields = append(fields, f)
		p.Fields[f.Key] = k
	}
	if p.CurrencyField == "" {
		p.Notes = append(p.Notes, "No currency column: default_currency is used for every record.")
	}
	p.SuggestedSchema = &Schema{Pipelines: []Pipeline{{ID: p.Pipeline, Name: "Imported", Kind: "sales", Stages: stages}}, Fields: fields}
	for i := range p.SuggestedSchema.Fields {
		p.SuggestedSchema.Fields[i].Pipelines = []string{p.Pipeline}
	}
	if e := ValidateSchema(*p.SuggestedSchema); e != nil {
		p.Notes = append(p.Notes, "Suggested schema needs edits before use: "+e.Error())
	}
	p.Notes = append(p.Notes, fmt.Sprintf("%d records, %d columns inspected. Review stage categories, then copy suggested_schema into config.json and run crm import --plan (dry run) before --apply.", len(recs), len(cols)))
	return p, nil
}

func distinct(vs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range vs {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func inferType(vs []string) string {
	if len(vs) == 0 {
		return "text"
	}
	num, date, boolean := true, true, true
	for _, v := range vs {
		if _, ok := parseNumber(v); !ok {
			num = false
		}
		if _, ok := parseDate(v); !ok {
			date = false
		}
		l := strings.ToLower(v)
		if l != "true" && l != "false" && l != "sim" && l != "não" && l != "nao" && l != "yes" && l != "no" {
			boolean = false
		}
	}
	switch {
	case date:
		return "date"
	case boolean:
		return "boolean"
	case num:
		return "number"
	}
	if d := distinct(vs); len(d) <= 12 && len(vs) >= 3 && len(d) < len(vs) {
		for _, v := range d {
			if len(v) > 60 {
				return "text"
			}
		}
		return "enum"
	}
	return "text"
}

func (p ImportPlan) validate() error {
	if p.TitleField == "" || p.StageField == "" || len(p.StageMap) == 0 {
		return errors.New("plan needs title_field, stage_field and stage_map")
	}
	if p.DefaultCurrency == "" && p.CurrencyField == "" {
		return errors.New("plan needs default_currency or currency_field")
	}
	return nil
}

// toDeal converts one record; errors are per record.
func (p ImportPlan) toDeal(c Config, r record) (Deal, error) {
	d := Deal{Pipeline: firstNonEmptyS(p.Pipeline, "default"), ExternalRef: r.Ref, Currency: strings.ToUpper(firstNonEmptyS(str(r.Values[p.CurrencyField]), p.DefaultCurrency))}
	d.Title = str(r.Values[p.TitleField])
	if d.Title == "" {
		return d, errors.New("missing title")
	}
	if len(d.Title) > 300 {
		d.Title = d.Title[:300]
	}
	raw := str(r.Values[p.StageField])
	st, ok := p.StageMap[raw]
	if !ok {
		return d, fmt.Errorf("stage %q not in stage_map", raw)
	}
	d.Stage = st
	if p.AmountField != "" {
		if v := str(r.Values[p.AmountField]); v != "" {
			f, ok := parseNumber(v)
			if !ok || f < 0 {
				return d, fmt.Errorf("amount %q is not a positive number", v)
			}
			scale := p.AmountScale
			if scale == 0 {
				scale = 100
			}
			minor := math.Round(f * float64(scale))
			if scale < 0 || math.IsInf(minor, 0) || minor >= float64(math.MaxInt64) {
				return d, errors.New("amount exceeds supported minor units")
			}
			d.Amount = int64(minor)
		}
	}
	if p.OwnerField != "" {
		o := str(r.Values[p.OwnerField])
		if m, ok := p.OwnerMap[o]; ok {
			o = m
		}
		d.Owner = o
	}
	if p.DueField != "" {
		if v := str(r.Values[p.DueField]); v != "" {
			day, ok := parseDate(v)
			if !ok {
				return d, fmt.Errorf("due %q is not a date", v)
			}
			d.Due = day
		}
	}
	if p.NextActionField != "" {
		d.NextAction = str(r.Values[p.NextActionField])
		if len(d.NextAction) > 2000 {
			d.NextAction = d.NextAction[:2000]
		}
	}
	defs := map[string]FieldDef{}
	for _, f := range c.Effective().Fields {
		defs[f.Key] = f
	}
	for key, col := range p.Fields {
		v := str(r.Values[col])
		if v == "" {
			continue
		}
		f, ok := defs[key]
		if !ok {
			return d, fmt.Errorf("field %s is not in config.json schema; add it first", key)
		}
		if d.Fields == nil {
			d.Fields = map[string]any{}
		}
		switch f.Type {
		case "number":
			n, ok := parseNumber(v)
			if !ok {
				return d, fmt.Errorf("field %s: %q is not a number", key, v)
			}
			d.Fields[key] = n
		case "date":
			day, ok := parseDate(v)
			if !ok {
				return d, fmt.Errorf("field %s: %q is not a date", key, v)
			}
			d.Fields[key] = day
		case "boolean":
			l := strings.ToLower(v)
			switch l {
			case "true", "sim", "yes":
				d.Fields[key] = true
			case "false", "não", "nao", "no":
				d.Fields[key] = false
			default:
				return d, fmt.Errorf("field %s is not a boolean", key)
			}
		default:
			if len(v) > 2000 {
				v = v[:2000]
			}
			d.Fields[key] = v
		}
	}
	return d, applySchema(c.Effective(), &d)
}

func firstNonEmptyS(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type ImportReport struct {
	Records   int      `json:"records"`
	Create    int      `json:"create"`
	Update    int      `json:"update"`
	Unchanged int      `json:"unchanged"`
	Failed    int      `json:"failed"`
	Errors    []string `json:"errors"`
	Applied   bool     `json:"applied"`
}

func comparable(d Deal) string {
	b, _ := json.Marshal(map[string]any{"t": d.Title, "p": pipelineOf(d), "s": d.Stage, "a": d.Amount, "c": d.Currency, "o": d.Owner, "d": d.Due, "n": d.NextAction, "f": d.Fields})
	return string(b)
}

func byExternalRef(s *Store) (map[string]Deal, error) {
	all, e := s.Deals()
	if e != nil {
		return nil, e
	}
	out := map[string]Deal{}
	for _, d := range all {
		if d.ExternalRef != "" {
			if _, exists := out[d.ExternalRef]; exists {
				return nil, fmt.Errorf("duplicate CRM external_ref %s", d.ExternalRef)
			}
			out[d.ExternalRef] = d
		}
	}
	return out, nil
}

// Import upserts by external_ref. Without apply it only reports (dry run).
// Re-running is idempotent; local CRM changes to imported deals are overwritten
// only for fields the plan maps.
func Import(s *Store, c Config, p ImportPlan, apply bool) (ImportReport, error) {
	r := ImportReport{Errors: []string{}, Applied: apply}
	if e := p.validate(); e != nil {
		return r, e
	}
	recs, e := readRecords(p.Source)
	if e != nil {
		return r, e
	}
	existing, e := byExternalRef(s)
	if e != nil {
		return r, e
	}
	r.Records = len(recs)
	if len(recs) == 0 {
		return r, errors.New("no records found; nothing imported")
	}
	for _, rec := range recs {
		d, err := p.toDeal(c, rec)
		if err != nil {
			r.Failed++
			if len(r.Errors) < 200 {
				r.Errors = append(r.Errors, rec.Ref+": "+err.Error())
			}
			continue
		}
		old, found := existing[rec.Ref]
		if found {
			merged := old
			merged.Fields = maps.Clone(old.Fields)
			merged.Title, merged.Pipeline, merged.Stage = d.Title, d.Pipeline, d.Stage
			if p.AmountField != "" {
				merged.Amount = d.Amount
			}
			if p.CurrencyField != "" || p.DefaultCurrency != "" {
				merged.Currency = d.Currency
			}
			if p.OwnerField != "" {
				merged.Owner = d.Owner
			}
			if p.DueField != "" {
				merged.Due = d.Due
			}
			if p.NextActionField != "" {
				merged.NextAction = d.NextAction
			}
			if len(p.Fields) > 0 {
				if merged.Fields == nil {
					merged.Fields = map[string]any{}
				}
				for k := range p.Fields {
					if v, ok := d.Fields[k]; ok {
						merged.Fields[k] = v
					} else {
						delete(merged.Fields, k)
					}
				}
			}
			if comparable(merged) == comparable(old) {
				r.Unchanged++
				continue
			}
			d = merged
			r.Update++
		} else {
			r.Create++
		}
		if !apply {
			continue
		}
		key := "import:" + digest(fmt.Sprintf("%s\x00%s\x00%d\x00%s", rec.Ref, d.ID, d.Version, comparable(d)))[:40]
		result, saveErr := s.Execute("import", c, Command{Key: key, Operation: "save_opportunity", Opportunity: &d})
		err = saveErr
		if err == nil {
			var saved Deal
			if err = json.Unmarshal(result.Value, &saved); err == nil {
				existing[rec.Ref] = saved
			}
		}
		if err != nil {
			r.Failed++
			if found {
				r.Update--
			} else {
				r.Create--
			}
			if len(r.Errors) < 200 {
				r.Errors = append(r.Errors, rec.Ref+": "+err.Error())
			}
		}
	}
	return r, nil
}

type Divergence struct {
	Ref           string            `json:"external_ref"`
	OpportunityID string            `json:"opportunity_id,omitempty"`
	Kind          string            `json:"kind" jsonschema:"missing_in_crm, missing_in_source or differs"`
	Fields        map[string][2]any `json:"fields,omitempty" jsonschema:"field -> [source, crm]"`
}
type ShadowReport struct {
	Records        int          `json:"records"`
	Matching       int          `json:"matching"`
	Divergent      int          `json:"divergent"`
	DivergenceRate float64      `json:"divergence_rate"`
	Items          []Divergence `json:"items"`
	AsOf           string       `json:"as_of"`
}

// Shadow compares the source (truth during a pilot) with the CRM, field by field.
func Shadow(s *Store, c Config, p ImportPlan) (ShadowReport, error) {
	rep := ShadowReport{Items: []Divergence{}, AsOf: time.Now().UTC().Format(time.RFC3339)}
	if e := p.validate(); e != nil {
		return rep, e
	}
	recs, e := readRecords(p.Source)
	if e != nil {
		return rep, e
	}
	existing, e := byExternalRef(s)
	if e != nil {
		return rep, e
	}
	seen := map[string]bool{}
	prefix, err := p.Source.referencePrefix()
	if err != nil {
		return rep, err
	}
	for _, rec := range recs {
		rep.Records++
		seen[rec.Ref] = true
		d, err := p.toDeal(c, rec)
		old, found := existing[rec.Ref]
		if !found {
			rep.Divergent++
			rep.Items = append(rep.Items, Divergence{Ref: rec.Ref, Kind: "missing_in_crm"})
			continue
		}
		diff := map[string][2]any{}
		if err != nil {
			diff["record"] = [2]any{err.Error(), nil}
		} else {
			cmp := func(name string, a, b any) {
				if fmt.Sprint(a) != fmt.Sprint(b) {
					diff[name] = [2]any{a, b}
				}
			}
			cmp("title", d.Title, old.Title)
			cmp("stage", d.Stage, old.Stage)
			cmp("pipeline", pipelineOf(d), pipelineOf(old))
			if p.NextActionField != "" {
				cmp("next_action", d.NextAction, old.NextAction)
			}
			if p.AmountField != "" {
				cmp("amount_minor", d.Amount, old.Amount)
			}
			cmp("currency", d.Currency, old.Currency)
			if p.OwnerField != "" {
				cmp("owner", d.Owner, old.Owner)
			}
			if p.DueField != "" {
				cmp("due", d.Due, old.Due)
			}
			for k := range p.Fields {
				cmp("fields."+k, d.Fields[k], old.Fields[k])
			}
		}
		if len(diff) == 0 {
			rep.Matching++
		} else {
			rep.Divergent++
			rep.Items = append(rep.Items, Divergence{Ref: rec.Ref, OpportunityID: old.ID, Kind: "differs", Fields: diff})
		}
	}
	for ref, d := range existing {
		if !seen[ref] && strings.HasPrefix(ref, prefix) {
			rep.Divergent++
			rep.Items = append(rep.Items, Divergence{Ref: ref, OpportunityID: d.ID, Kind: "missing_in_source"})
		}
	}
	sort.Slice(rep.Items, func(i, j int) bool { return rep.Items[i].Ref < rep.Items[j].Ref })
	if total := rep.Matching + rep.Divergent; total > 0 {
		rep.DivergenceRate = float64(rep.Divergent) / float64(total)
	}
	if len(rep.Items) > 500 {
		rep.Items = rep.Items[:500]
	}
	return rep, nil
}
