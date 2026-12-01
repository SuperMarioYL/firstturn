package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestM3RestoreLatestBackup covers m3's backup/restore guard: restore copies the
// newest timestamped backup back over the config, byte for byte.
func TestM3RestoreLatestBackup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	w, ok := Lookup("claude-code")
	if !ok {
		t.Fatal("claude-code is not registered")
	}
	path, err := w.Target().ResolvePath()
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"env":{"ANTHROPIC_API_KEY":"new"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := `{"env":{"ANTHROPIC_API_KEY":"old"},"permissions":{"allow":[]}}`
	if err := os.WriteFile(path+".bak.20260101T000000", []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	newer := `{"env":{"ANTHROPIC_API_KEY":"newer"}}`
	if err := os.WriteFile(path+".bak.20261202T041200", []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}

	restored, err := RestoreLatest("claude-code")
	if err != nil {
		t.Fatalf("RestoreLatest: %v", err)
	}
	if restored != path {
		t.Errorf("RestoreLatest returned %q, want %q", restored, path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != newer {
		t.Errorf("restored content = %q, want the newest backup %q", got, newer)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("restored mode = %o, want the backup's 0600", info.Mode().Perm())
	}
}

// TestM3RestoreWithoutBackupFails makes sure restore never invents a file.
func TestM3RestoreWithoutBackupFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	_, err := RestoreLatest("codex")
	if err == nil {
		t.Fatal("RestoreLatest succeeded with no backup present")
	}
	if !strings.Contains(err.Error(), "no backup") {
		t.Errorf("error = %q, want it to name the missing backup", err)
	}
}
