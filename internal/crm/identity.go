package crm

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return r, err
	}
	defer root.Close()
	seen := map[string]bool{}
	canonical := map[string]string{}
	for _, m := range c.effectiveMappings() {
		field := firstNonEmptyS(m.IDField, "id")
		dir := filepath.Join(c.Root, filepath.FromSlash(m.Folder))
		e := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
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
			rel, err := filepath.Rel(c.Root, p)
			if err != nil {
				return err
			}
			b, err := root.ReadFile(rel)
			if err != nil {
				return err
			}
			if len(b) > 1<<20 {
				return fmt.Errorf("%s: note exceeds 1 MiB", rel)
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
			if len(parts) != 2 {
				return fmt.Errorf("%s: unterminated frontmatter", rel)
			}
			if err := yaml.Unmarshal([]byte(parts[0]), &meta); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
			r.Notes++
			derived, source := noteIdentity(c, m, meta, filepath.ToSlash(rel))
			if previous, ok := canonical[derived]; ok && (source == "identity_fields" || previous == "identity_fields") {
				r.DuplicateIDs = append(r.DuplicateIDs, derived)
			}
			if source != "path" {
				canonical[derived] = source
			}
			if id, _ := meta[field].(string); strings.TrimSpace(id) != "" {
				if seen[id] {
					r.DuplicateIDs = append(r.DuplicateIDs, id)
				}
				seen[id] = true
				return nil
			}
			if _, exists := meta[field]; exists {
				return fmt.Errorf("%s: existing %s must be a nonempty string; refusing to overwrite it", rel, field)
			}
			r.WithoutID++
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
			key := field
			if !regexpIdentityKey.MatchString(key) {
				key = strconv.Quote(key)
			}
			out := "---" + nl + key + ": " + strconv.Quote(id) + nl + s[len("---"+nl):]
			info, err := root.Stat(rel)
			if err != nil {
				return err
			}
			tmp := rel + ".crm-id-" + id + ".tmp"
			file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
			if err != nil {
				return err
			}
			_, writeErr := file.WriteString(out)
			closeErr := file.Close()
			if writeErr != nil {
				root.Remove(tmp)
				return writeErr
			}
			if closeErr != nil {
				root.Remove(tmp)
				return closeErr
			}
			// Do not overwrite a source edit made while assigning the ID.
			current, err := root.ReadFile(rel)
			if err != nil || string(current) != string(b) {
				root.Remove(tmp)
				return fmt.Errorf("%s changed during ID assignment", rel)
			}
			if err = root.Rename(tmp, rel); err != nil {
				root.Remove(tmp)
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

var regexpIdentityKey = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
