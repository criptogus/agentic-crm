package crm

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

type IdentityReport struct {
	Notes        int      `json:"notes"`
	WithoutID    int      `json:"without_id"`
	Assigned     int      `json:"assigned"`
	DuplicateIDs []string `json:"duplicate_ids"`
	Applied      bool     `json:"applied"`
	Files        []string `json:"files,omitempty"`
}

// AssignIDs gives every mapped note without an ID a stable one, so renaming a
// file no longer changes its identity. Owner-only. Dry run unless apply; an
// external brain also needs allowExternal, because the CRM otherwise never
// writes to it. Only the frontmatter line is inserted; nothing else changes.
func AssignIDs(c Config, apply, allowExternal bool) (IdentityReport, error) {
	r := IdentityReport{DuplicateIDs: []string{}, Applied: apply}
	if apply && c.Mode != "native" && !allowExternal {
		return r, errors.New("external brain: rerun with --allow-external to write IDs into its notes")
	}
	seen := map[string]bool{}
	for _, m := range c.effectiveMappings() {
		field := firstNonEmptyS(m.IDField, "id")
		dir := filepath.Join(c.Root, filepath.FromSlash(m.Folder))
		e := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && p != dir {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(p), ".md") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil || len(b) > 1<<20 {
				return nil
			}
			s := string(b)
			nl := "\n"
			if strings.HasPrefix(s, "---\r\n") {
				nl = "\r\n"
			} else if !strings.HasPrefix(s, "---\n") {
				return nil
			}
			body := strings.ReplaceAll(s, "\r\n", "\n")
			parts := strings.SplitN(body[4:], "\n---", 2)
			meta := map[string]any{}
			if len(parts) != 2 || yaml.Unmarshal([]byte(parts[0]), &meta) != nil {
				return nil
			}
			r.Notes++
			if id, _ := meta[field].(string); strings.TrimSpace(id) != "" {
				if seen[id] {
					r.DuplicateIDs = append(r.DuplicateIDs, id)
				}
				seen[id] = true
				return nil
			}
			r.WithoutID++
			rel, _ := filepath.Rel(c.Root, p)
			if len(r.Files) < 50 {
				r.Files = append(r.Files, filepath.ToSlash(rel))
			}
			if !apply {
				return nil
			}
			var buf [12]byte
			if _, err = rand.Read(buf[:]); err != nil {
				return err
			}
			id := hex.EncodeToString(buf[:])
			out := "---" + nl + field + ": " + id + nl + s[len("---"+nl):]
			info, _ := os.Stat(p)
			tmp := p + ".crm-id.tmp"
			if err = os.WriteFile(tmp, []byte(out), info.Mode().Perm()); err != nil {
				return err
			}
			if err = os.Rename(tmp, p); err != nil {
				os.Remove(tmp)
				return err
			}
			r.Assigned++
			return nil
		})
		if e != nil {
			return r, e
		}
	}
	return r, nil
}
