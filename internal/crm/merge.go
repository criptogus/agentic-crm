package crm

// Duplicates, explicit merges and account hierarchy.
//
// Duplicate detection only reports candidates; nothing is merged silently. A
// merge is an explicit, audited command (merge_entities) that keeps the brain
// notes untouched (external brains stay read-only) and repoints this CRM's own
// references from the duplicate to the survivor. Later reads of the duplicate
// resolve to the survivor.
//
// Organizations may name a parent organization in metadata parent_id
// (headquarters and branches); context reads roll up the family.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

var ErrAlreadyMerged = errors.New("entity was already merged; use the survivor instead")

type MergeInput struct {
	SurvivorID  string `json:"survivor_id" jsonschema:"Entity that stays"`
	DuplicateID string `json:"duplicate_id" jsonschema:"Entity merged into the survivor; its CRM references move to the survivor"`
	Reason      string `json:"reason" jsonschema:"Why they are the same (for example the duplicates group reason), max 500 bytes"`
}

type MergeResult struct {
	SurvivorID             string `json:"survivor_id"`
	DuplicateID            string `json:"duplicate_id"`
	Kind                   string `json:"kind"`
	Reason                 string `json:"reason"`
	OpportunitiesRepointed int    `json:"opportunities_repointed"`
	SourcesRepointed       int    `json:"sources_repointed"`
	OtherRecordsRepointed  int    `json:"other_records_repointed"`
	Actor                  string `json:"actor"`
	At                     string `json:"at"`
	Note                   string `json:"note"`
}

// ValidateMerge checks both entities through the caller's brain view.
func ValidateMerge(c Config, in MergeInput) (string, error) {
	in.SurvivorID, in.DuplicateID = strings.TrimSpace(in.SurvivorID), strings.TrimSpace(in.DuplicateID)
	if in.SurvivorID == "" || in.DuplicateID == "" || in.SurvivorID == in.DuplicateID {
		return "", errors.New("survivor_id and duplicate_id are required and must differ")
	}
	if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 {
		return "", errors.New("reason required, max 500 bytes")
	}
	scan, e := ScanBrain(c)
	if e != nil {
		return "", e
	}
	kinds := map[string]string{}
	for _, x := range scan.Entities {
		kinds[x.ID] = x.Kind
	}
	ks, kd := kinds[in.SurvivorID], kinds[in.DuplicateID]
	if ks == "" || kd == "" {
		return "", errors.New("entity reference unavailable")
	}
	if ks != kd || (ks != "person" && ks != "organization") {
		return "", errors.New("only two people or two organizations can be merged")
	}
	return ks, nil
}

func mergeEntities(tx *sql.Tx, actor, kind string, in MergeInput, now time.Time) (MergeResult, error) {
	r := MergeResult{SurvivorID: in.SurvivorID, DuplicateID: in.DuplicateID, Kind: kind, Reason: strings.TrimSpace(in.Reason), Actor: actor, At: now.Format(time.RFC3339Nano),
		Note: "Brain notes were not changed. Archive or edit the duplicate note at its source if you want it gone there too."}
	var existing string
	for _, id := range []string{in.SurvivorID, in.DuplicateID} {
		e := tx.QueryRow("SELECT survivor_id FROM entity_merges WHERE duplicate_id=?", id).Scan(&existing)
		if e == nil {
			return r, ErrAlreadyMerged
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return r, e
		}
	}
	swap := func(list []string) ([]string, bool) {
		out, seen, changed := []string{}, map[string]bool{}, false
		for _, v := range list {
			if v == in.DuplicateID {
				v, changed = in.SurvivorID, true
			}
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
		return out, changed
	}
	type upd struct{ id, payload string }
	rows, e := tx.Query("SELECT id,payload FROM deals")
	if e != nil {
		return r, e
	}
	var deals []Deal
	for rows.Next() {
		var id string
		var raw []byte
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return r, e
		}
		var d Deal
		if e = json.Unmarshal(raw, &d); e != nil {
			rows.Close()
			return r, e
		}
		deals = append(deals, d)
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return r, e
	}
	rows.Close()
	for _, d := range deals {
		changed := false
		if d.EntityID == in.DuplicateID {
			d.EntityID, changed = in.SurvivorID, true
		}
		var c bool
		if d.ContactIDs, c = swap(d.ContactIDs); c {
			changed = true
		}
		if !changed {
			continue
		}
		d.Version++
		d.Updated = r.At
		b, _ := json.Marshal(d)
		if _, e = tx.Exec("UPDATE deals SET payload=?,version=? WHERE id=?", string(b), d.Version, d.ID); e != nil {
			return r, e
		}
		r.OpportunitiesRepointed++
	}
	rows, e = tx.Query("SELECT id,payload FROM sources")
	if e != nil {
		return r, e
	}
	srcUpd := []upd{}
	for rows.Next() {
		var id string
		var raw []byte
		if e = rows.Scan(&id, &raw); e != nil {
			rows.Close()
			return r, e
		}
		full := map[string]any{}
		if e = json.Unmarshal(raw, &full); e != nil {
			rows.Close()
			return r, e
		}
		list, _ := full["entity_ids"].([]any)
		ids := []string{}
		for _, v := range list {
			if s, ok := v.(string); ok {
				ids = append(ids, s)
			}
		}
		if out, c := swap(ids); c {
			full["entity_ids"] = out
			b, _ := json.Marshal(full)
			srcUpd = append(srcUpd, upd{id, string(b)})
		}
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return r, e
	}
	rows.Close()
	for _, u := range srcUpd {
		if _, e = tx.Exec("UPDATE sources SET payload=? WHERE id=?", u.payload, u.id); e != nil {
			return r, e
		}
		r.SourcesRepointed++
	}
	for _, table := range []string{"nps", "touches", "enrollments"} {
		res, e := tx.Exec("UPDATE "+table+" SET entity_id=? WHERE entity_id=?", in.SurvivorID, in.DuplicateID)
		if e != nil {
			return r, e
		}
		n, _ := res.RowsAffected()
		r.OtherRecordsRepointed += int(n)
	}
	// Repoint mutable query indexes only. Immutable observation/event payloads and
	// content-addressed IDs retain their original identity provenance.
	for _, table := range []struct{ name, column string }{{"relationship_observations", "subject_id"}, {"commercial_events", "customer"}} {
		result, e := tx.Exec("UPDATE "+table.name+" SET "+table.column+"=? WHERE "+table.column+"=?", in.SurvivorID, in.DuplicateID)
		if e != nil {
			return r, e
		}
		count, _ := result.RowsAffected()
		r.OtherRecordsRepointed += int(count)
	}
	// Earlier merges into the duplicate now point at the survivor.
	if _, e = tx.Exec("UPDATE entity_merges SET survivor_id=? WHERE survivor_id=?", in.SurvivorID, in.DuplicateID); e != nil {
		return r, e
	}
	b, _ := json.Marshal(r)
	if _, e = tx.Exec("INSERT INTO entity_merges(duplicate_id,survivor_id,payload,at) VALUES(?,?,?,?)", in.DuplicateID, in.SurvivorID, string(b), r.At); e != nil {
		return r, e
	}
	return r, nil
}

// Merges returns duplicate ID → survivor ID for every recorded merge.
func (s *Store) Merges() (map[string]string, error) {
	rows, e := s.DB.Query("SELECT duplicate_id,survivor_id FROM entity_merges")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var d, sv string
		if e = rows.Scan(&d, &sv); e != nil {
			return nil, e
		}
		out[d] = sv
	}
	return out, rows.Err()
}

// MergeLog lists recorded merges, newest first.
func (s *Store) MergeLog(limit int) ([]MergeResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, e := s.DB.Query("SELECT payload FROM entity_merges ORDER BY at DESC LIMIT ?", limit)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []MergeResult{}
	for rows.Next() {
		var raw []byte
		var m MergeResult
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &m); e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type DuplicateMember struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Company string `json:"company,omitempty"`
}

type DuplicateGroup struct {
	Kind       string            `json:"kind"`
	Reasons    []string          `json:"reasons"`
	Confidence string            `json:"confidence" jsonschema:"likely (same email, phone or website) or possible (same name only)"`
	Members    []DuplicateMember `json:"members"`
}

var accentFold = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")

var orgSuffixes = map[string]bool{"ltda": true, "sa": true, "s/a": true, "inc": true, "llc": true, "ltd": true, "me": true, "eireli": true, "epp": true, "gmbh": true, "corp": true, "co": true}

func normName(s string, org bool) string {
	s = accentFold.Replace(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '/':
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	words := []string{}
	for _, w := range strings.Fields(b.String()) {
		if org && orgSuffixes[w] {
			continue
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func metaString(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func normDomain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://", "http://", "www."} {
		s = strings.TrimPrefix(s, p)
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	return s
}

func normPhone(s string) string {
	d := []rune{}
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d = append(d, r)
		}
	}
	if len(d) < 8 {
		return ""
	}
	if len(d) > 10 {
		d = d[len(d)-10:]
	}
	return string(d)
}

// DuplicateGroups finds likely and possible duplicates among people and
// organizations. merged lists entities already merged (they are skipped).
func DuplicateGroups(scan Scan, merged map[string]string) []DuplicateGroup {
	ents := []Entity{}
	for _, x := range scan.Entities {
		if (x.Kind == "person" || x.Kind == "organization") && merged[x.ID] == "" {
			ents = append(ents, x)
		}
	}
	parent := make([]int, len(ents))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	reasons := map[[2]int]map[string]bool{}
	link := func(a, b int, reason string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
		key := [2]int{a, b}
		if reasons[key] == nil {
			reasons[key] = map[string]bool{}
		}
		reasons[key][reason] = true
	}
	index := map[string]int{}
	for i, x := range ents {
		org := x.Kind == "organization"
		keys := map[string]string{}
		if v := strings.ToLower(metaString(x.Metadata, "email")); strings.Contains(v, "@") {
			keys["same_email"] = v
		}
		if v := normPhone(metaString(x.Metadata, "phone")); v != "" {
			keys["same_phone"] = v
		}
		if v := normDomain(metaString(x.Metadata, "website")); org && strings.Contains(v, ".") {
			keys["same_website"] = v
		}
		if v := normName(x.Name, org); v != "" {
			company := ""
			if !org {
				company = normName(metaString(x.Metadata, "company"), true)
			}
			keys["same_name"] = v + "|" + company
		}
		for reason, v := range keys {
			k := x.Kind + "|" + reason + "|" + v
			if j, ok := index[k]; ok {
				link(j, i, reason)
			} else {
				index[k] = i
			}
		}
	}
	groups := map[int][]int{}
	for i := range ents {
		r := find(i)
		groups[r] = append(groups[r], i)
	}
	out := []DuplicateGroup{}
	for _, members := range groups {
		if len(members) < 2 {
			continue
		}
		in := map[int]bool{}
		for _, m := range members {
			in[m] = true
		}
		why := map[string]bool{}
		for k, rs := range reasons {
			if in[k[0]] && in[k[1]] {
				for r := range rs {
					why[r] = true
				}
			}
		}
		g := DuplicateGroup{Kind: ents[members[0]].Kind, Confidence: "possible"}
		for r := range why {
			g.Reasons = append(g.Reasons, r)
			if r != "same_name" {
				g.Confidence = "likely"
			}
		}
		sort.Strings(g.Reasons)
		for _, m := range members {
			x := ents[m]
			g.Members = append(g.Members, DuplicateMember{ID: x.ID, Kind: x.Kind, Name: x.Name, Company: metaString(x.Metadata, "company")})
		}
		sort.Slice(g.Members, func(i, j int) bool { return g.Members[i].ID < g.Members[j].ID })
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence == "likely"
		}
		return out[i].Members[0].ID < out[j].Members[0].ID
	})
	return out
}

type AccountRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AccountTree struct {
	Parent       *AccountRef  `json:"parent,omitempty"`
	Ancestors    []AccountRef `json:"ancestors,omitempty"`
	Subsidiaries []AccountRef `json:"subsidiaries"`
	Family       []string     `json:"-"`
}

// Account returns the parent chain and every descendant of an organization
// (branches of branches included), using metadata parent_id.
func Account(scan Scan, id string) AccountTree {
	names, parents := map[string]string{}, map[string]string{}
	children := map[string][]string{}
	for _, x := range scan.Entities {
		if x.Kind != "organization" {
			continue
		}
		names[x.ID] = x.Name
		if p := metaString(x.Metadata, "parent_id"); p != "" {
			parents[x.ID] = p
			children[p] = append(children[p], x.ID)
		}
	}
	t := AccountTree{Subsidiaries: []AccountRef{}, Family: []string{id}}
	seen := map[string]bool{id: true}
	for p, steps := parents[id], 0; p != "" && steps < 50 && !seen[p]; p, steps = parents[p], steps+1 {
		if names[p] == "" {
			break
		}
		seen[p] = true
		ref := AccountRef{p, names[p]}
		if t.Parent == nil {
			t.Parent = &ref
		}
		t.Ancestors = append(t.Ancestors, ref)
	}
	queue := []string{id}
	for len(queue) > 0 && len(t.Family) < 1000 {
		cur := queue[0]
		queue = queue[1:]
		kids := append([]string(nil), children[cur]...)
		sort.Strings(kids)
		for _, k := range kids {
			if seen[k] {
				continue
			}
			seen[k] = true
			t.Subsidiaries = append(t.Subsidiaries, AccountRef{k, names[k]})
			t.Family = append(t.Family, k)
			queue = append(queue, k)
		}
	}
	return t
}

// validateParent rejects a parent that is missing, not an organization, the
// entity itself or one of its descendants.
func validateParent(c Config, selfID, kind, parentID string) error {
	if parentID == "" {
		return nil
	}
	if kind != "organization" {
		return errors.New("parent_id is only for organizations")
	}
	scan, e := ScanBrain(c)
	if e != nil {
		return e
	}
	found := false
	for _, x := range scan.Entities {
		if x.ID == parentID && x.Kind == "organization" {
			found = true
		}
	}
	if !found {
		return errors.New("parent_id must be an existing organization")
	}
	if selfID != "" {
		if parentID == selfID {
			return errors.New("an organization cannot be its own parent")
		}
		for _, d := range Account(scan, selfID).Family {
			if d == parentID {
				return errors.New("parent_id would create a cycle")
			}
		}
	}
	return nil
}

// canonicalEntity follows explicit owner-authorized merges. The merge transaction
// flattens older aliases; historical payloads themselves are never rewritten.
func canonicalEntity(q snapshotQuery, id string) string {
	if id == "" {
		return ""
	}
	var survivor string
	err := q.QueryRow("SELECT survivor_id FROM entity_merges WHERE duplicate_id=?", id).Scan(&survivor)
	if errors.Is(err, sql.ErrNoRows) {
		return id
	}
	if err != nil {
		return ""
	}
	return survivor
}

func validateHistoricalLinks(q snapshotQuery, c Config, d Deal) error {
	resolve := func(id string) (string, error) {
		if id == "" {
			return "", nil
		}
		resolved := canonicalEntity(q, id)
		if resolved == "" {
			return "", ErrNotVisible
		}
		return resolved, nil
	}
	var err error
	d.EntityID, err = resolve(d.EntityID)
	if err != nil {
		return err
	}
	ids := make([]string, len(d.ContactIDs))
	for i, id := range d.ContactIDs {
		ids[i], err = resolve(id)
		if err != nil {
			return err
		}
	}
	d.ContactIDs = ids
	if err = ValidateLink(c, d); err != nil {
		return ErrNotVisible
	}
	return nil
}
