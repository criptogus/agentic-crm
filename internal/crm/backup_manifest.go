package crm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The sidecar is untrusted input (including in a synchronized folder). Its file
// field must name exactly the adjacent regular archive, never another path.
func readBackupManifest(file string) (Manifest, error) {
	return parseBackupManifest(file, false)
}

func supportedRecoverySchema(version int, offline bool) bool {
	return version == SchemaVersion || offline && (version == 20 || version == 21)
}

func parseBackupManifest(file string, offline bool) (Manifest, error) {
	var m Manifest
	name := filepath.Base(file)
	if !strings.HasPrefix(name, "agentic-crm-") || !strings.HasSuffix(name, ".tar.gz.age") || strings.ContainsAny(name, "/\\") {
		return m, errors.New("invalid backup filename")
	}
	archive, e := os.Lstat(file)
	if e != nil {
		return m, e
	}
	if !archive.Mode().IsRegular() {
		return m, errors.New("backup must be a regular file")
	}
	side, e := os.Lstat(file + ".json")
	if e != nil {
		return m, e
	}
	if !side.Mode().IsRegular() || side.Size() > 64<<10 {
		return m, errors.New("invalid manifest file")
	}
	raw, e := os.ReadFile(file + ".json")
	if e != nil {
		return m, e
	}
	if e = json.Unmarshal(raw, &m); e != nil {
		return m, e
	}
	hash, e := hex.DecodeString(m.SHA256)
	if e != nil || len(hash) != sha256.Size || m.File != name || m.Bytes <= 0 || m.Bytes != archive.Size() || !supportedRecoverySchema(m.SchemaVersion, offline) || m.Encryption != "age X25519" || m.Recipients < 1 || m.Recipients > 10 {
		return m, errors.New("invalid backup manifest metadata")
	}
	if _, e = time.Parse(time.RFC3339Nano, m.Created); e != nil {
		return m, e
	}
	return m, nil
}
func publishManifest(path string, raw []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".manifest-*.partial")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(raw); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Link(f.Name(), path)
}

// Only files tied to this workspace's ledger may influence retention or scheduling.
// Foreign, stale or forged sidecars never authorize deletion or defer a backup.
// Serialize manifest inspection with retention across processes. A reader must
// not validate a ledger row and then lose its archive to another rotator.
func (s *Store) recordedBackups(dir string) ([]Manifest, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE backups SET rotated=rotated WHERE 0"); err != nil {
		return nil, err
	}
	list, err := recordedBackups(tx, dir)
	if err != nil {
		return nil, err
	}
	return list, tx.Commit()
}

func recordedBackups(q snapshotQuery, dir string) ([]Manifest, error) {
	list, e := ListBackups(dir)
	if e != nil {
		return nil, e
	}
	out := []Manifest{}
	for _, m := range list {
		var count int
		e = q.QueryRow("SELECT count(*) FROM backups WHERE file=? AND created=? AND bytes=? AND sha256=? AND rotated=0", m.File, m.Created, m.Bytes, m.SHA256).Scan(&count)
		if e != nil {
			return nil, e
		}
		if count == 0 {
			continue
		}
		f, e := os.Open(filepath.Join(dir, m.File))
		if e != nil {
			return nil, e
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		ce := f.Close()
		if e != nil {
			return nil, e
		}
		if ce != nil {
			return nil, ce
		}
		if hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

// Resolve symlinks through the nearest existing parent without requiring a new
// backup directory to exist yet.
func resolvedBackupPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	current := absolute
	parts := []string{}
	for {
		_, err = os.Lstat(current)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		parts = append(parts, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", err
	}
	for i := len(parts) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, parts[i])
	}
	return resolved, nil
}
