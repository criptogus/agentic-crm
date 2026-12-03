package crm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

type restoreEntry struct {
	name string
	body []byte
	kind byte
}

func sealedRestoreFixture(t *testing.T, entries []restoreEntry, breakTrailer bool) (string, string) {
	t.Helper()
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		kind := entry.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		if err := tw.WriteHeader(&tar.Header{Name: entry.name, Mode: 0600, Size: int64(len(entry.body)), Typeflag: kind}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(entry.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	payload := compressed.Bytes()
	if breakTrailer {
		payload[len(payload)-8] ^= 1
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	enc, err := age.Encrypt(&sealed, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = enc.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err = enc.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "agentic-crm-20260101T000000Z.tar.gz.age")
	key := filepath.Join(dir, "owner.key")
	if err = os.WriteFile(file, sealed.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(key, []byte(id.String()), 0600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(sealed.Bytes())
	m := Manifest{File: filepath.Base(file), Created: "2026-01-01T00:00:00Z", SchemaVersion: SchemaVersion, Bytes: int64(sealed.Len()), SHA256: hex.EncodeToString(hash[:]), Encryption: "age X25519", Recipients: 1}
	raw, _ := json.Marshal(m)
	if err = os.WriteFile(file+".json", raw, 0600); err != nil {
		t.Fatal(err)
	}
	return file, key
}

func TestRestoreRejectsInvalidArchivesWithoutPublishing(t *testing.T) {
	for _, test := range []struct {
		name    string
		entries []restoreEntry
		trailer bool
	}{
		{name: "empty"},
		{name: "missing database", entries: []restoreEntry{{name: "config.json", body: []byte(`{}`)}}},
		{name: "unexpected file", entries: []restoreEntry{{name: "tokens/owner.token", body: []byte("synthetic")}}},
		{name: "traversal", entries: []restoreEntry{{name: "../outside.md"}}},
		{name: "duplicate", entries: []restoreEntry{{name: "config.json", body: []byte(`{}`)}, {name: "config.json", body: []byte(`{}`)}}},
		{name: "symlink", entries: []restoreEntry{{name: "brain/link.md", kind: tar.TypeSymlink}}},
		{name: "gzip trailer", trailer: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			file, key := sealedRestoreFixture(t, test.entries, test.trailer)
			for _, existing := range []bool{false, true} {
				target := filepath.Join(t.TempDir(), "restore")
				if existing {
					if err := os.Mkdir(target, 0700); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := Restore(file, key, target); err == nil {
					t.Fatal("invalid archive restored")
				} else if test.trailer && !strings.Contains(err.Error(), "checksum") {
					t.Fatalf("expected gzip trailer checksum error, got %v", err)
				}
				entries, err := os.ReadDir(target)
				if existing && (err != nil || len(entries) != 0) {
					t.Fatal("failed restore changed target", entries, err)
				}
				if !existing && !os.IsNotExist(err) {
					t.Fatal("failed restore published target", err)
				}
			}
		})
	}
}

func TestVerifyBackupRequiresValidManifest(t *testing.T) {
	_, s, c, key := backupWorkspace(t)
	m, err := Backup(s, c, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(c.Backup.Dir, m.File)
	original, err := os.ReadFile(file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"missing", "malformed", "empty hash", "wrong file", "wrong size", "wrong schema"} {
		t.Run(kind, func(t *testing.T) {
			changed := m
			switch kind {
			case "missing":
				os.Remove(file + ".json")
			case "malformed":
				os.WriteFile(file+".json", []byte("{"), 0600)
			default:
				switch kind {
				case "empty hash":
					changed.SHA256 = ""
				case "wrong file":
					changed.File = "other.tar.gz.age"
				case "wrong size":
					changed.Bytes++
				case "wrong schema":
					changed.SchemaVersion = SchemaVersion + 1
				}
				raw, _ := json.Marshal(changed)
				os.WriteFile(file+".json", raw, 0600)
			}
			if _, err := VerifyBackup(file, key); err == nil {
				t.Fatal("invalid manifest accepted")
			}
			if err := os.WriteFile(file+".json", original, 0600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRestoreNormalizesCustomNativeRoot(t *testing.T) {
	ws, s, c, key := backupWorkspace(t)
	custom := filepath.Join(t.TempDir(), "custom-brain")
	if err := os.Rename(c.Root, custom); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	json.Unmarshal(raw, &cfg)
	cfg["root"] = custom
	raw, _ = json.Marshal(cfg)
	if err = os.WriteFile(filepath.Join(ws, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	c, err = LoadConfig(filepath.Join(ws, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = CreateEntity(c, "organization", "Restored Native Organization"); err != nil {
		t.Fatal(err)
	}
	m, err := Backup(s, c, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "restore")
	if err = os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = Restore(filepath.Join(c.Backup.Dir, m.File), key, target); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadConfig(filepath.Join(target, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if restored.Root != filepath.Join(target, "brain") {
		t.Fatalf("restored root %s", restored.Root)
	}
	scan, err := ScanBrain(restored)
	if err != nil || len(scan.Entities) != 1 {
		t.Fatal(scan, err)
	}
}

func TestCheckDBRejectsMissingWrongSchemaAndMissingTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.db")
	if _, err := checkDB(path); err == nil {
		t.Fatal("missing db accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("check created missing db")
	}
	_, s, _, _ := backupWorkspace(t)
	if _, err := s.DB.Exec(fmt.Sprintf("PRAGMA user_version=%d", SchemaVersion+1)); err != nil {
		t.Fatal(err)
	}
	// VACUUM INTO gives a closed, WAL-independent fixture.
	snapshot := filepath.Join(t.TempDir(), "future.db")
	if _, err := s.DB.Exec("VACUUM INTO ?", snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := checkDB(snapshot); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(fmt.Sprintf("PRAGMA user_version=%d; DROP TABLE deals", SchemaVersion)); err != nil {
		t.Fatal(err)
	}
	snapshot = filepath.Join(t.TempDir(), "incomplete.db")
	if _, err := s.DB.Exec("VACUUM INTO ?", snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := checkDB(snapshot); err == nil || !strings.Contains(err.Error(), "missing required table") {
		t.Fatal(err)
	}
}

func TestRestoreEmptyNativeBrainCanCreateEntity(t *testing.T) {
	_, s, c, key := backupWorkspace(t)
	m, err := Backup(s, c, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, err = Restore(filepath.Join(c.Backup.Dir, m.File), key, target); err != nil {
		t.Fatal(err)
	}
	restored, err := LoadConfig(filepath.Join(target, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = CreateEntity(restored, "person", "Synthetic Person"); err != nil {
		t.Fatal(err)
	}
}

// The tar terminator can precede a later age authentication failure. A verifier
// must consume beyond tar EOF rather than accepting the extracted members alone.
func TestSealedArchiveAuthenticatesAfterTarEOF(t *testing.T) {
	file, key := sealedRestoreFixture(t, nil, false)
	keyBytes, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	id, err := age.ParseX25519Identity(string(keyBytes))
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	tw := tar.NewWriter(gz)
	if err = tw.Close(); err != nil {
		t.Fatal(err)
	}
	trailing := make([]byte, 256<<10)
	if _, err = rand.Read(trailing); err != nil {
		t.Fatal(err)
	}
	if _, err = gz.Write(trailing); err != nil {
		t.Fatal(err)
	}
	if err = gz.Close(); err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	enc, err := age.Encrypt(&sealed, id.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = enc.Write(compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = enc.Close(); err != nil {
		t.Fatal(err)
	}
	truncated := sealed.Bytes()[:sealed.Len()-16]
	if err = os.WriteFile(file, truncated, 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(truncated)
	m.SHA256 = hex.EncodeToString(hash[:])
	m.Bytes = int64(len(truncated))
	raw, _ = json.Marshal(m)
	if err = os.WriteFile(file+".json", raw, 0600); err != nil {
		t.Fatal(err)
	}
	archive, err := openSealed(file, key)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.close()
	if _, err = archive.tar.Next(); err != io.EOF {
		t.Fatalf("expected clean tar EOF before authentication failure, got %v", err)
	}
	if err = archive.finish(); err == nil {
		t.Fatal("accepted truncated authenticated stream after tar EOF")
	}
}
