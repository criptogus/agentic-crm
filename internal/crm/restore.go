package crm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
)

const maxRestoreBytes int64 = 8 << 30
const maxRestoreFileBytes int64 = 4 << 30
const maxRestoreFiles = 100000

type sealedArchive struct {
	tar      *tar.Reader
	manifest Manifest
	finish   func() error
	close    func()
}

// openSealed requires the sidecar and checks the complete ciphertext before
// extracting anything. finish must also be called: tar EOF alone does not verify
// the gzip trailer or the final authenticated age stream chunk.
func openSealed(file, identityFile string) (*sealedArchive, error) {
	return openRecoveryArchive(file, identityFile, nil)
}

func openRecoveryArchive(file, identityFile string, offlineKey io.Reader) (*sealedArchive, error) {
	m, err := parseBackupManifest(file, offlineKey != nil)
	if err != nil {
		return nil, err
	}
	var keys []byte
	if offlineKey != nil {
		keys, err = io.ReadAll(io.LimitReader(offlineKey, 65537))
		if len(keys) > 65536 {
			return nil, errors.New("identity exceeds limit")
		}
	} else {
		keys, err = os.ReadFile(identityFile)
	}
	if err != nil {
		return nil, err
	}
	ids, err := age.ParseIdentities(bytes.NewReader(keys))
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*sealedArchive, error) { f.Close(); return nil, err }
	hash := sha256.New()
	n, err := io.Copy(hash, f)
	if err != nil {
		return fail(err)
	}
	if n != m.Bytes || hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {
		return fail(errors.New("sealed file does not match its manifest checksum or size"))
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	decrypted, err := age.Decrypt(f, ids...)
	if err != nil {
		return fail(fmt.Errorf("decrypt: %w", err))
	}
	gz, err := gzip.NewReader(decrypted)
	if err != nil {
		return fail(err)
	}
	bounded := &io.LimitedReader{R: gz, N: maxRestoreBytes + 1}
	return &sealedArchive{tar: tar.NewReader(bounded), manifest: m,
		close: func() { gz.Close(); f.Close() },
		finish: func() error {
			if _, err := io.Copy(io.Discard, bounded); err != nil {
				return err
			}
			if bounded.N == 0 {
				return errors.New("backup exceeds extraction size limit")
			}
			// gzip may stop before the underlying encrypted reader reaches its EOF.
			if _, err := io.Copy(io.Discard, decrypted); err != nil {
				return err
			}
			return nil
		},
	}, nil
}

func restoreTargetEmpty(target string) error {
	st, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("target workspace must be a new or empty real directory")
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return errors.New("target workspace must be new or empty; restore never overwrites")
	}
	return nil
}

// Restore validates in a private staging directory and publishes only a complete
// workspace. Failures leave an existing empty target untouched.
func Restore(file, identityFile, target string) (map[string]any, error) {
	return restoreArchive(file, identityFile, target, nil)
}

// VerifyRecovery decrypts and checks a disposable extraction on the key holder's
// machine. Never publish this staging directory or consult external brain paths.
func VerifyRecovery(file string, key io.Reader) (map[string]any, error) {
	if key == nil {
		return nil, errors.New("identity required")
	}
	tmp, err := os.MkdirTemp("", "crm-recovery-")
	if err != nil {
		return nil, err
	}
	report, err := restoreArchive(file, "", filepath.Join(tmp, "ws"), key)
	if cleanup := os.RemoveAll(tmp); cleanup != nil {
		return nil, errors.New("private recovery cleanup failed")
	}
	if err != nil {
		return nil, errors.New("offline recovery failed: check archive, manifest, identity and database")
	}
	return report, nil
}

func restoreArchive(file, identityFile, target string, offlineKey io.Reader) (map[string]any, error) {
	target, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if err = restoreTargetEmpty(target); err != nil {
		return nil, err
	}
	archive, err := openRecoveryArchive(file, identityFile, offlineKey)
	if err != nil {
		return nil, err
	}
	defer archive.close()
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(target), ".crm-restore-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	seen := map[string]bool{}
	var total int64
	for {
		h, err := archive.tar.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := h.Name
		allowed := name == "crm.db" || name == "config.json" || name == "policy.json" || strings.HasPrefix(name, "brain/") && strings.HasSuffix(name, ".md")
		if h.Typeflag != tar.TypeReg || !fs.ValidPath(name) || strings.Contains(name, "\\") || !allowed || seen[name] {
			return nil, fmt.Errorf("unsafe, duplicate or unexpected entry in backup: %s", name)
		}
		if h.Size < 0 || h.Size > maxRestoreFileBytes || h.Size > maxRestoreBytes-total || len(seen) >= maxRestoreFiles {
			return nil, errors.New("backup exceeds extraction size or file count limit")
		}
		dest := filepath.Join(stage, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return nil, err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		n, copyErr := io.CopyN(out, archive.tar, h.Size)
		closeErr := out.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		total += n
		seen[name] = true
	}
	if err = archive.finish(); err != nil {
		return nil, err
	}
	if !seen["crm.db"] || !seen["config.json"] {
		return nil, errors.New("backup must contain crm.db and config.json")
	}
	report, err := checkRecoveryDB(filepath.Join(stage, "crm.db"), offlineKey != nil)
	if err != nil {
		return nil, err
	}
	if report["schema_version"] != archive.manifest.SchemaVersion {
		return nil, errors.New("database schema does not match manifest")
	}
	// Native notes are archived under brain/ regardless of the original location.
	configPath := filepath.Join(stage, "config.json")
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	var config map[string]json.RawMessage
	if err = json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	var mode string
	if err = json.Unmarshal(config["mode"], &mode); err != nil {
		return nil, err
	}
	if offlineKey != nil {
		var cfg Config
		if err = json.Unmarshal(raw, &cfg); err != nil || (mode != "native" && mode != "markdown" && mode != "json") || cfg.Namespace == "" || cfg.Root == "" {
			return nil, errors.New("invalid archived configuration")
		}
		return map[string]any{"archive_verified": true, "sha256": archive.manifest.SHA256, "schema_version": archive.manifest.SchemaVersion, "integrity": report["integrity"], "runtime_verified": false, "external_sources_checked": false}, nil
	}
	if mode == "native" {
		config["root"] = json.RawMessage(`"brain"`)
		raw, err = json.MarshalIndent(config, "", "  ")
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(configPath, raw, 0600); err != nil {
			return nil, err
		}
		if err = os.MkdirAll(filepath.Join(stage, "brain"), 0700); err != nil {
			return nil, err
		}
	}
	restoredConfig, err := LoadConfig(configPath)
	if err != nil {
		return nil, fmt.Errorf("invalid restored config: %w", err)
	}
	if restoredConfig.Mode == "native" {
		for _, mapping := range restoredConfig.Mappings {
			if err = os.MkdirAll(filepath.Join(stage, "brain", filepath.FromSlash(mapping.Folder)), 0700); err != nil {
				return nil, err
			}
		}
	}
	if err = restoreTargetEmpty(target); err != nil {
		return nil, err
	}
	// Go does not replace an existing directory with Rename on every platform.
	// Remove only an empty target after validation; Remove fails if files appeared.
	existing, statErr := os.Lstat(target)
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return nil, statErr
	}
	if statErr == nil {
		if err = os.Remove(target); err != nil {
			return nil, err
		}
	}
	if err = os.Rename(stage, target); err != nil {
		if statErr == nil {
			_ = os.Mkdir(target, existing.Mode().Perm())
		}
		return nil, err
	}
	report["files"] = len(seen)
	report["workspace"] = target
	report["next"] = "Point crm at this workspace; update backup.dir and external paths in config.json if the machine changed."
	return report, nil
}

func VerifyBackup(file, identityFile string) (map[string]any, error) {
	tmp, err := os.MkdirTemp("", "crm-verify-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	report, err := Restore(file, identityFile, filepath.Join(tmp, "ws"))
	if err != nil {
		return nil, err
	}
	delete(report, "workspace")
	delete(report, "next")
	report["verified"] = true
	return report, nil
}

func checkDB(path string) (map[string]any, error) {
	return checkRecoveryDB(path, false)
}

func checkRecoveryDB(path string, offline bool) (map[string]any, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, errors.New("backup crm.db must be a nonempty regular file")
	}
	uri := &url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var ok string
	if err = db.QueryRow("PRAGMA integrity_check").Scan(&ok); err != nil || ok != "ok" {
		return nil, fmt.Errorf("integrity check failed: %v %s", err, ok)
	}
	if offline {
		rows, err := db.Query("PRAGMA foreign_key_check")
		if err != nil {
			return nil, err
		}
		bad := rows.Next()
		rows.Close()
		if bad || rows.Err() != nil {
			return nil, errors.New("foreign key check failed")
		}
	}
	var version, deals int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return nil, err
	}
	if !supportedRecoverySchema(version, offline) {
		return nil, fmt.Errorf("unsupported backup database schema %d", version)
	}
	for _, table := range []string{"deals", "commands", "command_events", "task_source_heads", "tasks", "budgets", "reasoning_runs", "insights", "signals", "worker_status", "sources", "commitments", "actions", "stage_history", "webhook_cursors", "owner_history", "backups", "backup_uploads", "wake_state"} {
		var count int
		if err = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name=?", table).Scan(&count); err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, fmt.Errorf("backup database is missing required table %s", table)
		}
	}
	if err = db.QueryRow("SELECT count(*) FROM deals").Scan(&deals); err != nil {
		return nil, err
	}
	return map[string]any{"integrity": "ok", "schema_version": version, "opportunities": deals}, nil
}
