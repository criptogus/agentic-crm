package crm

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func backupWorkspace(t *testing.T) (string, *Store, Config, string) {
	ws := t.TempDir()
	if e := Init(ws); e != nil {
		t.Fatal(e)
	}
	id, recipient, e := Keygen()
	if e != nil {
		t.Fatal(e)
	}
	keyFile := filepath.Join(t.TempDir(), "owner.key")
	os.WriteFile(keyFile, []byte(id+"\n"), 0600)
	raw, _ := os.ReadFile(filepath.Join(ws, "config.json"))
	var cfg map[string]any
	json.Unmarshal(raw, &cfg)
	cfg["backup"] = map[string]any{"dir": t.TempDir(), "recipients": []string{recipient}, "interval_hours": 24, "keep_daily": 2, "keep_weekly": 1, "keep_monthly": 1}
	raw, _ = json.Marshal(cfg)
	os.WriteFile(filepath.Join(ws, "config.json"), raw, 0600)
	c, e := LoadConfig(filepath.Join(ws, "config.json"))
	if e != nil {
		t.Fatal(e)
	}
	s, e := Open(filepath.Join(ws, "crm.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return ws, s, c, keyFile
}

func TestBackupRoundTripWhileWritingAndWrongKey(t *testing.T) {
	ws, s, c, key := backupWorkspace(t)
	if _, e := CreateEntity(c, "organization", "Acme"); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 20; i++ {
		s.Save(Deal{Title: "Deal", Stage: "lead", Currency: "BRL"})
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // concurrent writer during the snapshot
		defer wg.Done()
		for i := 0; i < 30; i++ {
			s.Save(Deal{Title: "Live", Stage: "lead", Currency: "BRL"})
		}
	}()
	m, e := Backup(s, c, time.Now())
	wg.Wait()
	if e != nil || m.SHA256 == "" || !strings.HasSuffix(m.File, ".tar.gz.age") {
		t.Fatal(m, e)
	}
	sealed := filepath.Join(c.Backup.Dir, m.File)
	if body, _ := os.ReadFile(sealed); strings.Contains(string(body), "Deal") || strings.Contains(string(body), "Acme") {
		t.Fatal("backup is not encrypted")
	}
	v, e := VerifyBackup(sealed, key)
	if e != nil || v["integrity"] != "ok" || v["opportunities"].(int) < 20 {
		t.Fatal(v, e)
	}
	_, other, _ := Keygen()
	_ = other
	wrongID, _, _ := Keygen()
	wrong := filepath.Join(t.TempDir(), "wrong.key")
	os.WriteFile(wrong, []byte(wrongID), 0600)
	if _, e = VerifyBackup(sealed, wrong); e == nil {
		t.Fatal("decrypted with the wrong key")
	}
	target := filepath.Join(t.TempDir(), "restored")
	r, e := Restore(sealed, key, target)
	if e != nil || r["integrity"] != "ok" {
		t.Fatal(r, e)
	}
	brain, _ := os.ReadDir(filepath.Join(target, "brain", "organizations"))
	if len(brain) != 1 || !fileExists(filepath.Join(target, "config.json")) {
		t.Fatal("native brain or config missing from restore")
	}
	if _, e = Restore(sealed, key, target); e == nil {
		t.Fatal("restore overwrote a workspace")
	}
	_ = ws
}

func TestTamperRotationDueAndUploadReceipts(t *testing.T) {
	_, s, c, key := backupWorkspace(t)
	base := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	var files []Manifest
	for i := 0; i < 40; i++ { // 40 days of daily backups
		m, e := Backup(s, c, base.AddDate(0, 0, i))
		if e != nil {
			t.Fatal(e)
		}
		files = append(files, m)
	}
	list, _ := ListBackups(c.Backup.Dir)
	if len(list) > 4 || len(list) < 2 || list[0].File != files[39].File {
		t.Fatal("rotation should keep newest daily/weekly/monthly only", len(list))
	}
	if m, e := DueBackup(s, c, base.AddDate(0, 0, 39).Add(time.Hour)); e != nil || m != nil {
		t.Fatal("backup not due yet", m, e)
	}
	if m, e := DueBackup(s, c, base.AddDate(0, 0, 41)); e != nil || m == nil {
		t.Fatal("backup due", e)
	}
	latest, _ := ListBackups(c.Backup.Dir)
	sealed := filepath.Join(c.Backup.Dir, latest[0].File)
	raw, _ := os.ReadFile(sealed)
	raw[len(raw)-10] ^= 0xff
	os.WriteFile(sealed, raw, 0600)
	if _, e := VerifyBackup(sealed, key); e == nil {
		t.Fatal("tampered backup accepted")
	}
	good := latest[1]
	up := func(key string, in UploadInput) error {
		_, e := s.Execute("ops", c, Command{Key: key, Operation: "record_backup_upload", Upload: &in})
		return e
	}
	if e := up("bad", UploadInput{File: good.File, Destination: "dropbox", RemoteRef: "/Apps/crm/x", RemoteBytes: good.Bytes - 1}); e == nil {
		t.Fatal("size mismatch accepted")
	}
	if e := up("hash", UploadInput{File: good.File, Destination: "onedrive", RemoteRef: "x", RemoteBytes: good.Bytes, RemoteHash: strings.Repeat("0", 64)}); e == nil {
		t.Fatal("hash mismatch accepted")
	}
	if e := up("ok", UploadInput{File: good.File, Destination: "google_drive", RemoteRef: "fileId123", RemoteBytes: good.Bytes, RemoteHash: good.SHA256}); e != nil {
		t.Fatal(e)
	}
	st, e := s.BackupStatus(c)
	if e != nil || len(st.Uploads[good.File]) != 1 || st.Uploads[good.File][0].Verified != "size_and_sha256_match" {
		t.Fatal(st, e)
	}
	for _, f := range st.PendingUploads {
		if f == good.File {
			t.Fatal("uploaded file still pending")
		}
	}
	if validateBackup(&BackupPolicy{Dir: "x", Recipients: []string{"not-a-key"}}, "/") == nil {
		t.Fatal("invalid recipient accepted")
	}
	if !errors.Is(nil, nil) {
		t.Fatal()
	}
}
