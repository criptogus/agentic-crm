package crm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go.yaml.in/yaml/v3"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Mapping struct {
	Folder    string `json:"folder"`
	Kind      string `json:"kind"`
	NameField string `json:"name_field"`
	IDField   string `json:"id_field"`
}
type Config struct {
	Automation  Limits          `json:"automation,omitempty"`
	Execution   ExecutionPolicy `json:"execution,omitempty"`
	Schema      *Schema         `json:"schema,omitempty"`
	Webhooks    []Webhook       `json:"webhooks,omitempty"`
	Backup      *BackupPolicy   `json:"backup,omitempty"`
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
	Entities []Entity `json:"entities"`
	Issues   []string `json:"issues"`
	ReadOnly bool     `json:"read_only"`
	Mode     string   `json:"mode"`
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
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
	if c.Mode != "native" && c.Mode != "markdown" {
		return c, errors.New("mode must be native or markdown")
	}
	if c.Namespace == "" || len(c.Mappings) == 0 {
		return c, errors.New("namespace and mappings required")
	}
	if !filepath.IsAbs(c.Root) {
		c.Root = filepath.Join(filepath.Dir(path), c.Root)
	}
	c.Root, e = filepath.Abs(c.Root)
	if e != nil {
		return c, e
	}
	for _, m := range c.Mappings {
		if !fs.ValidPath(m.Folder) || m.Folder == "." || strings.HasPrefix(m.Folder, ".") || strings.Contains(m.Folder, "SECRETS") || (m.Kind != "person" && m.Kind != "organization") {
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
	c.dir = filepath.Dir(path)
	if e = validateBackup(c.Backup, c.dir); e != nil {
		return c, e
	}
	return c, nil
}
func NativeConfig(root string) Config {
	return Config{Mode: "native", Root: root, Namespace: "native", Mappings: []Mapping{{"people", "person", "title", "id"}, {"organizations", "organization", "title", "id"}}}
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

// ScanBrain reads only explicit mappings. Symlinks are never followed. No cache of external contents is persisted.
func ScanBrain(c Config) (Scan, error) {
	out := Scan{Entities: []Entity{}, Issues: []string{}, ReadOnly: c.Mode != "native", Mode: c.Mode}
	root, e := os.OpenRoot(c.Root)
	if e != nil {
		return out, e
	}
	defer root.Close()
	seen := map[string]bool{}
	for _, m := range c.Mappings {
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
			info, err := d.Info()
			if err != nil || info.Size() > 1024*1024 {
				out.Issues = append(out.Issues, p+": unreadable or larger than 1 MiB")
				return nil
			}
			b, err := root.ReadFile(p)
			if err != nil {
				out.Issues = append(out.Issues, p+": read failed")
				return nil
			}
			s := strings.ReplaceAll(string(b), "\r\n", "\n")
			if !strings.HasPrefix(s, "---\n") {
				return nil
			}
			parts := strings.SplitN(s[4:], "\n---", 2)
			if len(parts) != 2 {
				out.Issues = append(out.Issues, p+": invalid frontmatter")
				return nil
			}
			meta := map[string]any{}
			if yaml.Unmarshal([]byte(parts[0]), &meta) != nil {
				out.Issues = append(out.Issues, p+": invalid YAML")
				return nil
			}
			if status, _ := meta["status"].(string); status == "archived" || status == "superseded" {
				return nil
			}
			if class, _ := meta["confidentiality"].(string); class == "restricted" || class == "secret" {
				return nil
			}
			if typ, _ := meta["type"].(string); (typ != "" || c.RequireType) && typ != m.Kind && !(m.Kind == "organization" && typ == "company") {
				return nil // A meeting/report inside a company folder is not a company entity.
			}
			name, _ := meta[m.NameField].(string)
			if name == "" {
				name, _ = meta["name"].(string)
			}
			if name == "" {
				name, _ = meta["title"].(string)
			}
			if strings.TrimSpace(name) == "" {
				return nil
			}
			id, _ := meta[m.IDField].(string)
			if id == "" {
				id = "path:" + p
			}
			id = c.Namespace + ":" + id
			if seen[id] {
				out.Issues = append(out.Issues, p+": duplicate source ID")
				return nil
			}
			seen[id] = true
			out.Entities = append(out.Entities, Entity{id, m.Kind, name, p, digest(string(b)), strings.TrimSpace(parts[1]), meta})
			return nil
		})
		if e != nil {
			return out, e
		}
	}
	sort.Slice(out.Entities, func(i, j int) bool { return out.Entities[i].Name < out.Entities[j].Name })
	return out, nil
}
func CreateEntity(c Config, kind, name string) (Entity, error) {
	if c.Mode != "native" {
		return Entity{}, errors.New("read_only: external brains cannot be modified")
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Entity{}, errors.New("name required, max 200 characters")
	}
	var folder string
	for _, m := range c.Mappings {
		if m.Kind == kind {
			folder = m.Folder
		}
	}
	if folder == "" {
		return Entity{}, errors.New("invalid kind")
	}
	id := newID()
	meta := map[string]any{"id": id, "type": kind, "title": name, "status": "active"}
	b, e := yaml.Marshal(meta)
	if e != nil {
		return Entity{}, e
	}
	content := "---\n" + string(b) + "---\n\n# " + name + "\n"
	root, e := os.OpenRoot(c.Root)
	if e != nil {
		return Entity{}, e
	}
	defer root.Close()
	path := folder + "/" + id + ".md"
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
	return Entity{c.Namespace + ":" + id, kind, name, path, digest(content), fmt.Sprintf("# %s", name), meta}, nil
}

// Workspace is the folder that holds config.json (and normally crm.db).
func (c Config) Workspace() string { return c.dir }
