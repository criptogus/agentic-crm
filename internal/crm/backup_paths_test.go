package crm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupDirectorySeparation(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(workspace, alias); err != nil {
		t.Fatal(err)
	}
	_, recipient, err := Keygen()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, workspace, filepath.Join(workspace, "backups"), filepath.Join(alias, "new", "backup")} {
		b := BackupPolicy{Dir: dir, Recipients: []string{recipient}}
		if validateBackup(&b, workspace) == nil {
			t.Fatalf("unsafe directory allowed: %s", dir)
		}
	}
	b := BackupPolicy{Dir: filepath.Join(root, "outside", "backup"), Recipients: []string{recipient}}
	if err := validateBackup(&b, workspace); err != nil {
		t.Fatal(err)
	}
}
