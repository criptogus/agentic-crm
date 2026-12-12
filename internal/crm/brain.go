package crm

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

type Mapping struct {
	Folder         string   `json:"folder"`
	Kind           string   `json:"kind"`
	NameField      string   `json:"name_field"`
	IDField        string   `json:"id_field"`
	IdentityFields []string `json:"identity_fields,omitempty"`
}

type Config struct {
	ProfileFields []string        `json:"profile_fields,omitempty" jsonschema:"Owner-approved native metadata keys, prefixed profile_; at most 30; values are bounded strings"`
	Automation    Limits          `json:"automation,omitempty"`
	Execution     ExecutionPolicy `json:"execution,omitempty"`
	Schema        *Schema         `json:"schema,omitempty"`
	Webhooks      []Webhook       `json:"webhooks,omitempty"`
	Wake          *WakePolicy     `json:"wake,omitempty"`
	Backup        *BackupPolicy   `json:"backup,omitempty"`
	Access        AccessPolicy    `json:"access,omitempty"`
	Modules       map[string]bool `json:"modules,omitempty" jsonschema:"Optional modules: intelligence, outbound, tasks, backups, reports (on unless set false); learning, revenue, marketing (off unless set true)"`
	Products      []Product       `json:"products,omitempty" jsonschema:"Product catalog used for opportunities, cross-sell and NPS"`
	NPS           NPSPolicy       `json:"nps,omitempty"`
	Revenue       RevenuePolicy   `json:"revenue,omitempty"`
	Marketing     MarketingPolicy `json:"marketing,omitempty"`
	Language      string          `json:"language,omitempty" jsonschema:"en (default) or pt-BR for agent-facing recovery guidance and the owner console"`
	Contact       *ContactPolicy  `json:"contact,omitempty"`
	Triage        *TriagePolicy   `json:"triage,omitempty" jsonschema:"Identity triage queue: sla_hours and default_owner"`
	Learning      LearningPolicy  `json:"learning,omitempty"`
	// View is set per caller by the agent layer: it hides or projects entities.
	View        func(Entity) (Entity, bool) `json:"-"`
	dir         string
	Tasks       TaskProvider `json:"tasks,omitempty"`
	RequireType bool         `json:"require_type"`
	Mode        string       `json:"mode"`
	Root        string       `json:"root"`
	Namespace   string       `json:"namespace"`
	Mappings    []Mapping    `json:"mappings"`
}

type Entity struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Name     string         `json:"name"`
	Source   string         `json:"source"`
	Revision string         `json:"revision"`
	Content  string         `json:"content"`
	Metadata map[string]any `json:"metadata"`
}

type Scan struct {
	Entities        []Entity         `json:"entities"`
	Issues          []string         `json:"issues"`
	ReadOnly        bool             `json:"read_only"`
	Mode            string           `json:"mode"`
	IdentitySources map[string]int   `json:"identity_sources"`
	Coverage        []FolderCoverage `json:"coverage" jsonschema:"Per mapped folder: how many notes exist and why some were not loaded"`
}

// FolderCoverage explains, per mapped folder, what the CRM loaded and what it
// left out. It answers "does the CRM see all of my old data?" without asking.
type FolderCoverage struct {
	Folder        string `json:"folder"`
	Kind          string `json:"kind"`
	Notes         int    `json:"markdown_notes"`
	Loaded        int    `json:"loaded"`
	Confidential  int    `json:"loaded_confidential" jsonschema:"Loaded, but visible only to agents with brain:read_confidential"`
	NoFrontmatter int    `json:"skipped_no_frontmatter"`
	OtherType     int    `json:"skipped_other_type" jsonschema:"Frontmatter type is not this kind (e.g. a meeting note inside the people folder)"`
	NoName        int    `json:"skipped_no_name"`
	Blocked       int    `json:"skipped_blocked" jsonschema:"confidentiality restricted/secret: never shown to agents"`
	HiddenStatus  int    `json:"skipped_hidden_status"`
	Duplicates    int    `json:"skipped_duplicate_id"`
	Unreadable    int    `json:"skipped_unreadable"`
	Missing       bool   `json:"folder_missing,omitempty"`
}

type SaveEntityInput struct {
	ID               string            `json:"id,omitempty" jsonschema:"Opaque entity ID when updating an existing native entity; omit to create"`
	ExpectedRevision string            `json:"expected_revision,omitempty" jsonschema:"Required current SHA-256 revision when updating an existing native entity"`
	Kind             string            `json:"kind" jsonschema:"person, organization or playbook"`
	Name             string            `json:"name"`
	Body             string            `json:"body,omitempty" jsonschema:"Optional Markdown body text, max 200000 bytes"`
	Metadata         map[string]string `json:"metadata,omitempty" jsonschema:"Optional frontmatter string fields; owner-configured profile_fields are also allowed (email, phone, role, company, website, status, owner_approved_at, parent_id for an organization's parent organization)"`
}

type cachedNote struct {
	modNano  int64
	size     int64
	revision string
	body     string
	meta     map[string]any
	issue    string
	skip     bool
}

var (
	brainCacheMu sync.Mutex
	brainCache   = newNoteCache(128 << 20)
)

// The budget bounds retained note content and estimated metadata/container
// allocations, rather than permitting hundreds of thousands of 1 MiB notes.
// Callers hold brainCacheMu; tests can exercise a small independent cache.
type noteCacheEntry struct {
	key   string
	note  cachedNote
	bytes int64
}
type noteCache struct {
	budget, used int64
	order        *list.List
	entries      map[string]*list.Element
}

func newNoteCache(budget int64) *noteCache {
	return &noteCache{budget: budget, order: list.New(), entries: map[string]*list.Element{}}
}
func metadataBytes(value any) int64 {
	switch v := value.(type) {
	case string:
		return int64(16 + len(v))
	case map[string]any:
		n := int64(64)
		for key, value := range v {
			n += 64 + int64(len(key)) + metadataBytes(value)
		}
		return n
	case map[any]any:
		n := int64(64)
		for key, value := range v {
			n += 64 + metadataBytes(key) + metadataBytes(value)
		}
		return n
	case []any:
		n := int64(24 + cap(v)*16)
		for _, value := range v {
			n += metadataBytes(value)
		}
		return n
	default:
		return 16
	}
}
func (c *noteCache) get(key string, modNano, size int64) (cachedNote, bool) {
	element, ok := c.entries[key]
	if !ok {
		return cachedNote{}, false
	}
	entry := element.Value.(noteCacheEntry)
	if entry.note.modNano != modNano || entry.note.size != size {
		return cachedNote{}, false
	}
	c.order.MoveToFront(element)
	return entry.note, true
}
func (c *noteCache) remove(element *list.Element) {
	entry := element.Value.(noteCacheEntry)
	c.used -= entry.bytes
	delete(c.entries, entry.key)
	c.order.Remove(element)
}
func (c *noteCache) put(key string, note cachedNote) {
	if old, ok := c.entries[key]; ok {
		c.remove(old)
	}
	// body may be a substring retaining the complete decoded source string.
	size := max(note.size, int64(len(note.body))) + int64(len(key)+len(note.revision)+len(note.issue)+256) + metadataBytes(note.meta)
	if size > c.budget {
		return
	}
	for c.used+size > c.budget {
		c.remove(c.order.Back())
	}
	c.entries[key] = c.order.PushFront(noteCacheEntry{key: key, note: note, bytes: size})
	c.used += size
}

func cloneMeta(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func validMappingKind(kind string) bool {
	return kind == "person" || kind == "organization" || kind == "playbook"
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, e := os.ReadFile(path)
	if e != nil {
		return c, e
	}
	e = json.Unmarshal(b, &c)
	if e != nil {
		return c, e
	}
	if c.Mode != "native" && c.Mode != "markdown" && c.Mode != "json" {
		return c, errors.New("mode must be native, markdown or json")
	}
	if c.Mode == "json" && (len(c.Mappings) != 0 || !projectionKey.MatchString(c.Namespace) || c.RequireType) {
		return c, errors.New("json brain requires a stable namespace and no markdown options")
	}
	if c.Namespace == "" || (c.Mode != "json" && len(c.Mappings) == 0) {
		return c, errors.New("namespace and mappings required")
	}
	if !filepath.IsAbs(c.Root) {
		c.Root = filepath.Join(filepath.Dir(path), c.Root)
	}
	c.Root, e = filepath.Abs(c.Root)
	if e != nil {
		return c, e
	}
	if err := c.ValidateRoot(); err != nil {
		return c, err
	}
	for _, m := range c.Mappings {
		if !fs.ValidPath(m.Folder) || m.Folder == "." || strings.HasPrefix(m.Folder, ".") || strings.Contains(m.Folder, "SECRETS") || !validMappingKind(m.Kind) {
			return c, errors.New("invalid mapping")
		}
	}
	if c.Tasks.Mode != "" && c.Tasks.Mode != "native" && c.Tasks.Mode != "json" && c.Tasks.Mode != "disabled" {
		return c, errors.New("invalid task provider")
	}
	if c.Tasks.Mode != "json" && (c.Tasks.Path != "" || c.Tasks.Namespace != "" || c.Tasks.MaxAgeSeconds != 0) {
		return c, errors.New("task path, namespace and freshness require explicit json mode")
	}
	if c.Tasks.Mode == "json" {
		if c.Tasks.Path == "" || c.Tasks.Namespace == "" || c.Tasks.Namespace == "native-tasks" || c.Tasks.MaxAgeSeconds < 0 || c.Tasks.MaxAgeSeconds > 300 {
			return c, errors.New("json tasks require path, namespace and max_age_seconds 0..300")
		}
		if !filepath.IsAbs(c.Tasks.Path) {
			c.Tasks.Path = filepath.Join(filepath.Dir(path), c.Tasks.Path)
		}
	}
	for _, n := range []int64{c.Automation.DailyRuns, c.Automation.DailyTokens, c.Automation.DailyCostMicros, c.Automation.DailyJobs, c.Automation.DailySignals} {
		if n < 0 || n > 1000000000 {
			return c, errors.New("automation limits must be 0 (default) or 1..1000000000")
		}
	}
	if e = ValidateSchema(c.Effective()); e != nil {
		return c, e
	}
	if e = validateWebhooks(c.Webhooks); e != nil {
		return c, e
	}
	if e = validateWake(c.Wake); e != nil {
		return c, e
	}
	if e = validateAccess(c.Access); e != nil {
		return c, e
	}
	if e = validateModules(c.Modules); e != nil {
		return c, e
	}
	if e = validateExecution(c.Execution); e != nil {
		return c, e
	}
	if e = validateProfileFields(c.ProfileFields); e != nil {
		return c, e
	}
	if e = validateProducts(c.Products); e != nil {
		return c, e
	}
	if c.Language != "" && c.Language != "en" && c.Language != "pt-BR" {
		return c, errors.New("language must be en or pt-BR")
	}
	if e = validateTriage(c.Triage); e != nil {
		return c, e
	}
	if e = validateContact(c.Contact); e != nil {
		return c, e
	}
	if e = validateLearning(c.Learning); e != nil {
		return c, e
	}
	c.dir = filepath.Dir(path)
	if e = validateBackup(c.Backup, c.dir); e != nil {
		return c, e
	}
	return c, nil
}

func NativeConfig(root string) Config {
	return Config{
		Mode:      "native",
		Root:      root,
		Namespace: "native",
		Mappings: []Mapping{
			{Folder: "people", Kind: "person", NameField: "title", IDField: "id"},
			{Folder: "organizations", Kind: "organization", NameField: "title", IDField: "id"},
			{Folder: "playbooks", Kind: "playbook", NameField: "title", IDField: "id"},
		},
	}
}

func (c Config) effectiveMappings() []Mapping {
	if c.Mode != "native" {
		return c.Mappings
	}
	for _, m := range c.Mappings {
		if m.Kind == "playbook" {
			return c.Mappings
		}
	}
	if st, err := os.Stat(filepath.Join(c.Root, "playbooks")); err == nil && st.IsDir() {
		return append(append([]Mapping{}, c.Mappings...), Mapping{Folder: "playbooks", Kind: "playbook", NameField: "title", IDField: "id"})
	}
	return c.Mappings
}

func Init(dir string) error {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	p := filepath.Join(dir, "config.json")
	if _, e := os.Stat(p); e == nil {
		return errors.New("workspace already initialized")
	}
	c := NativeConfig("brain")
	for _, m := range c.Mappings {
		if e := os.MkdirAll(filepath.Join(dir, "brain", m.Folder), 0700); e != nil {
			return e
		}
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(p, b, 0600)
}

func readCachedNote(root *os.Root, rootKey, relPath string, info fs.FileInfo) cachedNote {
	cacheKey := rootKey + "\x00" + relPath
	modNano := info.ModTime().UnixNano()
	size := info.Size()
	brainCacheMu.Lock()
	if hit, ok := brainCache.get(cacheKey, modNano, size); ok {
		hit.meta = cloneMeta(hit.meta)
		brainCacheMu.Unlock()
		return hit
	}
	brainCacheMu.Unlock()

	var entry cachedNote
	entry.modNano = modNano
	entry.size = size
	b, err := root.ReadFile(relPath)
	if err != nil {
		entry.issue = relPath + ": read failed"
		return entry
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		entry.skip = true
	} else {
		parts := strings.SplitN(s[4:], "\n---", 2)
		if len(parts) != 2 {
			entry.issue = relPath + ": invalid frontmatter"
		} else {
			meta := map[string]any{}
			if yaml.Unmarshal([]byte(parts[0]), &meta) != nil {
				entry.issue = relPath + ": invalid YAML"
			} else {
				entry.revision = digest(string(b))
				entry.body = strings.TrimSpace(parts[1])
				entry.meta = meta
			}
		}
	}
	brainCacheMu.Lock()
	stored := entry
	stored.meta = cloneMeta(entry.meta)
	brainCache.put(cacheKey, stored)
	brainCacheMu.Unlock()
	return entry
}

// noteIdentity derives a stable entity ID: id_field, then the first non-empty
// identity field (hashed, never the raw value), then the note path.
func noteIdentity(c Config, m Mapping, meta map[string]any, path string) (string, string) {
	id, _ := meta[m.IDField].(string)
	if id != "" {
		return c.Namespace + ":" + id, "id_field"
	}
	for _, field := range m.IdentityFields {
		value, _ := meta[field].(string)
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" {
			return c.Namespace + ":" + field + ":" + digest(value)[:24], "identity_fields"
		}
	}
	return c.Namespace + ":path:" + path, "path"
}

// ScanBrain reads only explicit mappings. Symlinks are never followed.
// Unchanged files reuse parsed metadata/revisions keyed by (mtime, size).
// Notes sharing an ID are all excluded and reported, never merged.
func ScanBrain(c Config) (Scan, error) {
	out := Scan{Entities: []Entity{}, Issues: []string{}, ReadOnly: c.Mode != "native", Mode: c.Mode, IdentitySources: map[string]int{"id_field": 0, "identity_fields": 0, "path": 0}}
	root, e := os.OpenRoot(c.Root)
	if e != nil {
		return out, e
	}
	defer root.Close()
	if c.Mode == "json" {
		if err := readProjection(root, c, &out); err != nil {
			return Scan{}, err
		}
		return filterBrain(c, out), nil
	}
	seen := map[string]int{}
	duplicates := map[string]bool{}
	cov := []*FolderCoverage{}
	folderOf := map[string]*FolderCoverage{}
	for _, m := range c.effectiveMappings() {
		fc := &FolderCoverage{Folder: m.Folder, Kind: m.Kind}
		cov = append(cov, fc)
		out.Coverage = append(out.Coverage, FolderCoverage{})
		if _, statErr := root.Stat(m.Folder); statErr != nil {
			if c.Mode == "native" && m.Kind == "playbook" && errors.Is(statErr, fs.ErrNotExist) {
				continue
			}
			fc.Missing = true
		}
		e = fs.WalkDir(root.FS(), m.Folder, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				out.Issues = append(out.Issues, p+": unavailable")
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(p), ".md") {
				return nil
			}
			fc.Notes++
			info, err := d.Info()
			if err != nil || info.Size() > 1024*1024 {
				out.Issues = append(out.Issues, p+": unreadable or larger than 1 MiB")
				fc.Unreadable++
				return nil
			}
			parsed := readCachedNote(root, c.Root, p, info)
			if parsed.issue != "" {
				out.Issues = append(out.Issues, parsed.issue)
				fc.Unreadable++
				return nil
			}
			if parsed.skip {
				fc.NoFrontmatter++
				return nil
			}
			meta := parsed.meta
			if status, _ := meta["status"].(string); c.Access.hidden(status) {
				fc.HiddenStatus++
				return nil
			}
			if class, _ := meta["confidentiality"].(string); c.Access.blocked(class) {
				fc.Blocked++
				return nil
			}
			typ, _ := meta["type"].(string)
			typ = strings.Trim(strings.TrimSpace(typ), `"'`)
			validType := typ == m.Kind || (m.Kind == "organization" && typ == "company") || (m.Kind == "playbook" && (typ == "guardrails" || typ == "voice"))
			if (typ != "" || c.RequireType) && !validType {
				fc.OtherType++
				return nil
			}
			name, _ := meta[m.NameField].(string)
			if name == "" {
				name, _ = meta["name"].(string)
			}
			if name == "" {
				name, _ = meta["title"].(string)
			}
			if strings.TrimSpace(name) == "" {
				fc.NoName++
				return nil
			}
			id, source := noteIdentity(c, m, meta, p)
			out.IdentitySources[source]++
			if index, ok := seen[id]; ok {
				if !duplicates[id] {
					out.Issues = append(out.Issues, out.Entities[index].Source+": duplicate source ID")
					duplicates[id] = true
				}
				out.Issues = append(out.Issues, p+": duplicate source ID")
				fc.Duplicates++
				return nil
			}
			seen[id] = len(out.Entities)
			folderOf[id] = fc
			out.Entities = append(out.Entities, Entity{id, m.Kind, name, p, parsed.revision, parsed.body, meta})
			return nil
		})
		if e != nil {
			return out, e
		}
	}
	keptUnique := out.Entities[:0]
	for _, entity := range out.Entities {
		fc := folderOf[entity.ID]
		if !duplicates[entity.ID] {
			keptUnique = append(keptUnique, entity)
			if fc != nil {
				fc.Loaded++
				if c.Access.Confidential(entity.Metadata) {
					fc.Confidential++
				}
			}
		} else if fc != nil {
			fc.Duplicates++
		}
	}
	for i := range cov {
		out.Coverage[i] = *cov[i]
	}
	out.Entities = keptUnique
	return filterBrain(c, out), nil
}

func filterBrain(c Config, out Scan) Scan {
	sort.Slice(out.Entities, func(i, j int) bool { return out.Entities[i].Name < out.Entities[j].Name })
	if c.View != nil {
		// Global ingestion diagnostics belong only to the owner view.
		out.Coverage = nil
		kept := out.Entities[:0]
		for _, x := range out.Entities {
			if v, ok := c.View(x); ok {
				kept = append(kept, v)
			}
		}
		out.Entities = kept
	}
	return out
}

var allowedEntityMeta = map[string]bool{
	"email": true, "phone": true, "role": true, "company": true, "website": true,
	"linkedin": true, "x": true, "telegram": true, "status": true, "parent_id": true, "tier": true,
	"owner_approved_at": true, "version": true, "doc_kind": true,
}

func CreateEntity(c Config, kind, name string) (Entity, error) {
	return SaveEntity(c, SaveEntityInput{Kind: kind, Name: name})
}

// ValidateRoot never initializes storage. Runtime reads and writes must not
// silently turn an unavailable brain into a new empty instance.
func (c Config) ValidateRoot() error {
	if strings.TrimSpace(c.Root) == "" {
		return errors.New("brain root unavailable: configure an existing directory")
	}
	info, err := os.Stat(c.Root)
	if err != nil || !info.IsDir() {
		return errors.New("brain root unavailable: restore the configured directory; setup is explicit")
	}
	return nil
}

func SaveEntity(c Config, in SaveEntityInput) (Entity, error) {
	if err := c.ValidateRoot(); err != nil {
		return Entity{}, err
	}
	if c.Mode != "native" {
		return Entity{}, errors.New("read_only: external brains cannot be modified")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 200 {
		return Entity{}, errors.New("name required, max 200 characters")
	}
	if len(in.Body) > 200000 {
		return Entity{}, errors.New("body max 200000 bytes")
	}
	var mapping *Mapping
	for _, m := range c.effectiveMappings() {
		if m.Kind == in.Kind {
			cp := m
			mapping = &cp
			break
		}
	}
	if mapping == nil {
		return Entity{}, errors.New("invalid kind; expected person, organization or playbook")
	}
	for k, v := range in.Metadata {
		if !allowedEntityMeta[k] && !c.profileFieldAllowed(k) || len(v) > 500 {
			return Entity{}, fmt.Errorf("unsupported or oversized metadata field %q", k)
		}
		if k == "status" && v != "active" && v != "draft" && v != "archived" {
			return Entity{}, errors.New("metadata status must be active, draft or archived")
		}
	}

	if e := validateParent(c, in.ID, in.Kind, strings.TrimSpace(in.Metadata["parent_id"])); e != nil {
		return Entity{}, e
	}
	if in.ID == "" {
		if in.ExpectedRevision != "" {
			return Entity{}, errors.New("new entity must omit expected_revision")
		}
		rawID := newID()
		meta := map[string]any{"id": rawID, "type": in.Kind, "title": name, "status": "active"}
		for k, v := range in.Metadata {
			if strings.TrimSpace(v) != "" {
				meta[k] = strings.TrimSpace(v)
			}
		}
		b, e := yaml.Marshal(meta)
		if e != nil {
			return Entity{}, e
		}
		bodyText := "# " + name
		if strings.TrimSpace(in.Body) != "" {
			bodyText = strings.TrimSpace(in.Body)
		}
		content := "---\n" + string(b) + "---\n\n" + bodyText + "\n"
		root, e := os.OpenRoot(c.Root)
		if e != nil {
			return Entity{}, e
		}
		defer root.Close()
		if e = root.MkdirAll(mapping.Folder, 0700); e != nil {
			return Entity{}, e
		}
		path := mapping.Folder + "/" + rawID + ".md"
		f, e := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return Entity{}, e
		}
		_, e = f.WriteString(content)
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e != nil {
			return Entity{}, e
		}
		if ce != nil {
			return Entity{}, ce
		}
		return Entity{c.Namespace + ":" + rawID, in.Kind, name, path, digest(content), bodyText, meta}, nil
	}

	if strings.TrimSpace(in.ExpectedRevision) == "" {
		return Entity{}, errors.New("expected_revision required when updating an entity")
	}
	scan, e := ScanBrain(c)
	if e != nil {
		return Entity{}, e
	}
	var current *Entity
	for i := range scan.Entities {
		if scan.Entities[i].ID == in.ID {
			current = &scan.Entities[i]
			break
		}
	}
	if current == nil {
		return Entity{}, ErrNotVisible
	}
	if current.Kind != in.Kind {
		return Entity{}, errors.New("entity kind cannot be changed")
	}
	if current.Revision != in.ExpectedRevision {
		return Entity{}, ErrConflict
	}
	meta := cloneMeta(current.Metadata)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["title"] = name
	meta["type"] = in.Kind
	for k, v := range in.Metadata {
		if strings.TrimSpace(v) == "" {
			delete(meta, k)
		} else {
			meta[k] = strings.TrimSpace(v)
		}
	}
	b, e := yaml.Marshal(meta)
	if e != nil {
		return Entity{}, e
	}
	bodyText := current.Content
	if strings.TrimSpace(in.Body) != "" {
		bodyText = strings.TrimSpace(in.Body)
	}
	content := "---\n" + string(b) + "---\n\n" + bodyText + "\n"
	root, e := os.OpenRoot(c.Root)
	if e != nil {
		return Entity{}, e
	}
	defer root.Close()
	tmpPath := current.Source + ".tmp." + newID()
	f, e := root.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return Entity{}, e
	}
	_, e = f.WriteString(content)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil || ce != nil {
		_ = root.Remove(tmpPath)
		if e != nil {
			return Entity{}, e
		}
		return Entity{}, ce
	}
	if e = root.Rename(tmpPath, current.Source); e != nil {
		_ = root.Remove(tmpPath)
		return Entity{}, e
	}
	return Entity{current.ID, current.Kind, name, current.Source, digest(content), bodyText, meta}, nil
}

// Workspace is the folder that holds config.json (and normally crm.db).
func (c Config) Workspace() string { return c.dir }
