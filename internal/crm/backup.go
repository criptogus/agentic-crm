package crm

// Encrypted, consistent backups written to a local folder. The CRM never uploads:
// the folder can live inside the customer's Dropbox, OneDrive or Google Drive sync
// folder, or the host agent can upload the sealed files with its own connector and
// report the upload here. Backups are encrypted to the owner's age public keys, so
// this machine can create them but cannot read them back without the private key.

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
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"filippo.io/age"
)

type BackupPolicy struct {
	Dir           string   `json:"dir" jsonschema:"Local folder for sealed backups, e.g. inside a Dropbox/OneDrive/Google Drive sync folder"`
	Recipients    []string `json:"recipients" jsonschema:"age public keys (age1...) of the owner; the private key never lives on this machine"`
	IntervalHours int      `json:"interval_hours,omitempty" jsonschema:"Worker creates a backup when the last is older than this; 0 disables automatic backups"`
	KeepDaily     int      `json:"keep_daily,omitempty"`
	KeepWeekly    int      `json:"keep_weekly,omitempty"`
	KeepMonthly   int      `json:"keep_monthly,omitempty"`
}

func (b BackupPolicy) keep() (int, int, int) {
	d, w, m := b.KeepDaily, b.KeepWeekly, b.KeepMonthly
	if d == 0 {
		d = 7
	}
	if w == 0 {
		w = 4
	}
	if m == 0 {
		m = 12
	}
	return d, w, m
}

func validateBackup(b *BackupPolicy, base string) error {
	if b == nil {
		return nil
	}
	if b.Dir == "" || len(b.Recipients) == 0 || len(b.Recipients) > 10 {
		return errors.New("backup needs dir and 1..10 age recipients")
	}
	if !filepath.IsAbs(b.Dir) {
		b.Dir = filepath.Join(base, b.Dir)
	}
	for _, r := range b.Recipients {
		if _, e := age.ParseX25519Recipient(r); e != nil {
			return errors.New("backup recipient must be an age public key (age1...)")
		}
	}
	if b.IntervalHours < 0 || b.IntervalHours > 24*31 || b.KeepDaily < 0 || b.KeepWeekly < 0 || b.KeepMonthly < 0 || b.KeepDaily > 365 || b.KeepWeekly > 520 || b.KeepMonthly > 240 {
		return errors.New("backup interval 0..744 hours; keep values 0..365/520/240")
	}
	return nil
}

// Manifest is written next to each sealed file, unencrypted, without any customer
// data, so agents and humans can check uploads without the private key.
type Manifest struct {
	File          string `json:"file"`
	Created       string `json:"created_at"`
	SchemaVersion int    `json:"schema_version"`
	Bytes         int64  `json:"bytes"`
	SHA256        string `json:"sha256" jsonschema:"Checksum of the sealed .age file as stored"`
	Encryption    string `json:"encryption"`
	Recipients    int    `json:"recipients"`
	Contents      string `json:"contents"`
}

func Keygen() (identity, recipient string, err error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", err
	}
	return id.String(), id.Recipient().String(), nil
}

// Backup snapshots the database (VACUUM INTO, consistent while writers run), adds
// config, policy and the native brain, seals the archive and rotates old backups.
func Backup(s *Store, c Config, now time.Time) (Manifest, error) {
	workspace := c.dir
	var m Manifest
	b := c.Backup
	if b == nil {
		return m, errors.New("no backup policy in config.json")
	}
	if e := os.MkdirAll(b.Dir, 0700); e != nil {
		return m, e
	}
	tmp, e := os.MkdirTemp("", "crm-backup-")
	if e != nil {
		return m, e
	}
	defer os.RemoveAll(tmp)
	snap := filepath.Join(tmp, "crm.db")
	if _, e = s.DB.Exec("VACUUM INTO ?", snap); e != nil {
		return m, fmt.Errorf("snapshot: %w", e)
	}
	if e = s.DB.QueryRow("PRAGMA user_version").Scan(&m.SchemaVersion); e != nil {
		return m, e
	}
	recipients := []age.Recipient{}
	for _, r := range b.Recipients {
		x, e := age.ParseX25519Recipient(r)
		if e != nil {
			return m, e
		}
		recipients = append(recipients, x)
	}
	name := "agentic-crm-" + now.UTC().Format("20060102T150405Z") + ".tar.gz.age"
	final := filepath.Join(b.Dir, name)
	part := final + ".partial"
	out, e := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return m, e
	}
	hash := sha256.New()
	enc, e := age.Encrypt(io.MultiWriter(out, hash), recipients...)
	if e != nil {
		out.Close()
		os.Remove(part)
		return m, e
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	add := func(src, as string) error {
		f, e := os.Open(src)
		if e != nil {
			return e
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil {
			return e
		}
		if e = tw.WriteHeader(&tar.Header{Name: as, Mode: 0600, Size: st.Size(), ModTime: st.ModTime()}); e != nil {
			return e
		}
		_, e = io.Copy(tw, f)
		return e
	}
	write := func() error {
		if e := add(snap, "crm.db"); e != nil {
			return e
		}
		for _, f := range []string{"config.json", "policy.json"} {
			if p := filepath.Join(workspace, f); fileExists(p) {
				if e := add(p, f); e != nil {
					return e
				}
			}
		}
		if c.Mode == "native" && c.Root != "" && fileExists(c.Root) {
			e := filepath.WalkDir(c.Root, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
					return err
				}
				rel, _ := filepath.Rel(c.Root, p)
				return add(p, "brain/"+filepath.ToSlash(rel))
			})
			if e != nil {
				return e
			}
		}
		if e := tw.Close(); e != nil {
			return e
		}
		if e := gz.Close(); e != nil {
			return e
		}
		return enc.Close()
	}
	if e = write(); e != nil {
		out.Close()
		os.Remove(part)
		return m, e
	}
	if e = out.Sync(); e == nil {
		e = out.Close()
	}
	if e != nil {
		os.Remove(part)
		return m, e
	}
	st, e := os.Stat(part)
	if e != nil {
		return m, e
	}
	if e = os.Rename(part, final); e != nil {
		return m, e
	}
	m.File, m.Created, m.Bytes, m.SHA256 = name, now.UTC().Format(time.RFC3339), st.Size(), hex.EncodeToString(hash.Sum(nil))
	m.Encryption, m.Recipients = "age X25519", len(recipients)
	m.Contents = "crm.db snapshot, config.json, policy.json (token digests only), native brain notes"
	raw, _ := json.MarshalIndent(m, "", "  ")
	if e = os.WriteFile(final+".json", raw, 0600); e != nil {
		return m, e
	}
	_, e = s.DB.Exec("INSERT INTO backups(file,created,bytes,sha256) VALUES(?,?,?,?)", m.File, m.Created, m.Bytes, m.SHA256)
	if e != nil {
		return m, e
	}
	return m, rotate(b, s)
}

func fileExists(p string) bool { _, e := os.Stat(p); return e == nil }

// rotate keeps the newest backup of each of the last N days, weeks and months.
func rotate(b *BackupPolicy, s *Store) error {
	list, e := ListBackups(b.Dir)
	if e != nil {
		return e
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created > list[j].Created })
	kd, kw, km := b.keep()
	keep := map[string]bool{}
	days, weeks, months := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range list {
		t, e := time.Parse(time.RFC3339, m.Created)
		if e != nil {
			keep[m.File] = true
			continue
		}
		d := t.Format("2006-01-02")
		y, w := t.ISOWeek()
		wk := fmt.Sprintf("%d-%02d", y, w)
		mo := t.Format("2006-01")
		if !days[d] && len(days) < kd {
			days[d], keep[m.File] = true, true
		}
		if !weeks[wk] && len(weeks) < kw {
			weeks[wk], keep[m.File] = true, true
		}
		if !months[mo] && len(months) < km {
			months[mo], keep[m.File] = true, true
		}
	}
	for _, m := range list {
		if !keep[m.File] {
			os.Remove(filepath.Join(b.Dir, m.File))
			os.Remove(filepath.Join(b.Dir, m.File+".json"))
			s.DB.Exec("UPDATE backups SET rotated=1 WHERE file=?", m.File)
		}
	}
	return nil
}

func ListBackups(dir string) ([]Manifest, error) {
	entries, e := os.ReadDir(dir)
	if errors.Is(e, fs.ErrNotExist) {
		return []Manifest{}, nil
	}
	if e != nil {
		return nil, e
	}
	out := []Manifest{}
	for _, en := range entries {
		if !strings.HasSuffix(en.Name(), ".tar.gz.age.json") {
			continue
		}
		raw, e := os.ReadFile(filepath.Join(dir, en.Name()))
		if e != nil {
			continue
		}
		var m Manifest
		if json.Unmarshal(raw, &m) == nil && fileExists(filepath.Join(dir, m.File)) {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out, nil
}

// ---------- Upload receipts reported by the host agent ----------

type UploadInput struct {
	File        string `json:"file" jsonschema:"Backup file name from crm_backup_status"`
	Destination string `json:"destination" jsonschema:"dropbox, onedrive, google_drive, s3 or other"`
	RemoteRef   string `json:"remote_ref" jsonschema:"Remote path or file ID returned by the provider"`
	RemoteBytes int64  `json:"remote_bytes" jsonschema:"Size the provider reports for the uploaded file"`
	RemoteHash  string `json:"remote_sha256,omitempty" jsonschema:"SHA-256 of the uploaded content if you computed or the provider returned it"`
}
type Upload struct {
	UploadInput
	Actor    string `json:"actor"`
	Verified string `json:"verification"`
	At       string `json:"recorded_at"`
}

func recordUpload(tx *sql.Tx, actor string, in UploadInput, now time.Time) (Upload, error) {
	var u Upload
	switch in.Destination {
	case "dropbox", "onedrive", "google_drive", "s3", "other":
	default:
		return u, errors.New("destination must be dropbox, onedrive, google_drive, s3 or other")
	}
	if strings.TrimSpace(in.RemoteRef) == "" || len(in.RemoteRef) > 1000 || len(in.RemoteHash) > 64 {
		return u, errors.New("remote_ref required (max 1000)")
	}
	var bytesWant int64
	var hashWant string
	if e := tx.QueryRow("SELECT bytes,sha256 FROM backups WHERE file=?", in.File).Scan(&bytesWant, &hashWant); e != nil {
		return u, errors.New("unknown backup file; read crm_backup_status")
	}
	if in.RemoteBytes != bytesWant {
		return u, fmt.Errorf("size mismatch: remote %d bytes, local %d; upload again", in.RemoteBytes, bytesWant)
	}
	u = Upload{UploadInput: in, Actor: actor, Verified: "size_matches", At: now.UTC().Format(time.RFC3339Nano)}
	if in.RemoteHash != "" {
		if !strings.EqualFold(in.RemoteHash, hashWant) {
			return u, errors.New("checksum mismatch; upload again")
		}
		u.Verified = "size_and_sha256_match"
	}
	raw, _ := json.Marshal(u)
	_, e := tx.Exec("INSERT INTO backup_uploads(file,destination,payload) VALUES(?,?,?)", in.File, in.Destination, raw)
	return u, e
}

type BackupStatus struct {
	Configured     bool                `json:"configured"`
	Dir            string              `json:"dir,omitempty"`
	IntervalHours  int                 `json:"interval_hours"`
	Last           *Manifest           `json:"last,omitempty"`
	NextDue        string              `json:"next_due,omitempty"`
	Backups        []Manifest          `json:"backups"`
	Uploads        map[string][]Upload `json:"uploads_by_file"`
	PendingUploads []string            `json:"pending_uploads" jsonschema:"Present local backups with no recorded upload"`
}

func (s *Store) BackupStatus(c Config) (BackupStatus, error) {
	st := BackupStatus{Backups: []Manifest{}, Uploads: map[string][]Upload{}, PendingUploads: []string{}}
	if c.Backup == nil {
		return st, nil
	}
	st.Configured, st.Dir, st.IntervalHours = true, c.Backup.Dir, c.Backup.IntervalHours
	list, e := ListBackups(c.Backup.Dir)
	if e != nil {
		return st, e
	}
	st.Backups = list
	rows, e := s.DB.Query("SELECT file,payload FROM backup_uploads ORDER BY rowid")
	if e != nil {
		return st, e
	}
	defer rows.Close()
	for rows.Next() {
		var f string
		var raw []byte
		if e = rows.Scan(&f, &raw); e != nil {
			return st, e
		}
		var u Upload
		json.Unmarshal(raw, &u)
		st.Uploads[f] = append(st.Uploads[f], u)
	}
	for _, m := range list {
		if len(st.Uploads[m.File]) == 0 {
			st.PendingUploads = append(st.PendingUploads, m.File)
		}
	}
	if len(list) > 0 {
		st.Last = &list[0]
		if c.Backup.IntervalHours > 0 {
			t, _ := time.Parse(time.RFC3339, list[0].Created)
			st.NextDue = t.Add(time.Duration(c.Backup.IntervalHours) * time.Hour).Format(time.RFC3339)
		}
	}
	return st, rows.Err()
}

// DueBackup runs a backup when the policy interval has elapsed.
func DueBackup(s *Store, c Config, now time.Time) (*Manifest, error) {
	if c.Backup == nil || c.Backup.IntervalHours == 0 {
		return nil, nil
	}
	list, e := ListBackups(c.Backup.Dir)
	if e != nil {
		return nil, e
	}
	if len(list) > 0 {
		t, e := time.Parse(time.RFC3339, list[0].Created)
		if e == nil && now.Sub(t) < time.Duration(c.Backup.IntervalHours)*time.Hour {
			return nil, nil
		}
	}
	m, e := Backup(s, c, now)
	return &m, e
}

// ---------- Verify and restore (need the owner's private key) ----------

func openSealed(file, identityFile string) (*tar.Reader, func(), error) {
	keys, e := os.ReadFile(identityFile)
	if e != nil {
		return nil, nil, e
	}
	ids, e := age.ParseIdentities(bytes.NewReader(keys))
	if e != nil {
		return nil, nil, e
	}
	f, e := os.Open(file)
	if e != nil {
		return nil, nil, e
	}
	if side, err := os.ReadFile(file + ".json"); err == nil {
		var m Manifest
		if json.Unmarshal(side, &m) == nil && m.SHA256 != "" {
			h := sha256.New()
			io.Copy(h, f)
			if hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
				f.Close()
				return nil, nil, errors.New("sealed file does not match its manifest checksum")
			}
			f.Seek(0, io.SeekStart)
		}
	}
	r, e := age.Decrypt(f, ids...)
	if e != nil {
		f.Close()
		return nil, nil, fmt.Errorf("decrypt: %w", e)
	}
	gz, e := gzip.NewReader(r)
	if e != nil {
		f.Close()
		return nil, nil, e
	}
	return tar.NewReader(gz), func() { gz.Close(); f.Close() }, nil
}

// Restore extracts a sealed backup into a new, empty workspace and checks the
// database integrity. It never overwrites an existing workspace.
func Restore(file, identityFile, target string) (map[string]any, error) {
	if entries, e := os.ReadDir(target); e == nil && len(entries) > 0 {
		return nil, errors.New("target workspace must be new or empty; restore never overwrites")
	}
	tr, done, e := openSealed(file, identityFile)
	if e != nil {
		return nil, e
	}
	defer done()
	if e = os.MkdirAll(target, 0700); e != nil {
		return nil, e
	}
	files := 0
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		clean := filepath.Clean(h.Name)
		if h.Typeflag != tar.TypeReg || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return nil, errors.New("unsafe entry in backup: " + h.Name)
		}
		dest := filepath.Join(target, clean)
		if strings.HasPrefix(clean, "brain"+string(filepath.Separator)) {
			dest = filepath.Join(target, clean)
		}
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return nil, e
		}
		out, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		_, e = io.Copy(out, io.LimitReader(tr, 4<<30))
		out.Close()
		if e != nil {
			return nil, e
		}
		files++
	}
	report, e := checkDB(filepath.Join(target, "crm.db"))
	if e != nil {
		return nil, e
	}
	report["files"] = files
	report["workspace"] = target
	report["next"] = "Point crm at this workspace; update backup.dir and paths in config.json if the machine changed."
	return report, nil
}

// VerifyBackup decrypts into a temporary folder, checks integrity and discards it.
func VerifyBackup(file, identityFile string) (map[string]any, error) {
	tmp, e := os.MkdirTemp("", "crm-verify-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(tmp)
	r, e := Restore(file, identityFile, filepath.Join(tmp, "ws"))
	if e != nil {
		return nil, e
	}
	delete(r, "workspace")
	delete(r, "next")
	r["verified"] = true
	return r, nil
}

func checkDB(path string) (map[string]any, error) {
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	defer db.Close()
	var ok string
	if e = db.QueryRow("PRAGMA integrity_check").Scan(&ok); e != nil || ok != "ok" {
		return nil, fmt.Errorf("integrity check failed: %v %s", e, ok)
	}
	var v, deals int
	db.QueryRow("PRAGMA user_version").Scan(&v)
	db.QueryRow("SELECT count(*) FROM deals").Scan(&deals)
	return map[string]any{"integrity": "ok", "schema_version": v, "opportunities": deals}, nil
}
