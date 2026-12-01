package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuperMarioYL/firstturn/internal/harness"
)

// TestM3WriteConfigCreatesTimestampedBackup covers the guard the m3 restore
// path depends on: the pre-change file is copied, byte for byte, before the new
// bytes replace it, and the new file is private.
func TestM3WriteConfigCreatesTimestampedBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := []byte("{\"env\":{\"ANTHROPIC_API_KEY\":\"old\"}}\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	target := harness.Target{Name: "claude-code", ConfigPath: path, Format: "json"}

	updated := []byte("{\"env\":{\"ANTHROPIC_API_KEY\":\"new\"}}\n")
	backup, err := writeConfig(target, updated)
	if err != nil {
		t.Fatalf("writeConfig: %v", err)
	}
	if !strings.HasPrefix(backup, "settings.json.bak.") {
		t.Fatalf("backup name = %q, want settings.json.bak.<timestamp>", backup)
	}

	backupPath := filepath.Join(dir, backup)
	saved, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("backup was not written: %v", err)
	}
	if !bytes.Equal(saved, original) {
		t.Errorf("backup content = %q, want the pre-change file %q", saved, original)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %o, want the original 0600", info.Mode().Perm())
	}

	now, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(now, updated) {
		t.Errorf("config content = %q, want the new bytes", now)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %o, want 0600", info.Mode().Perm())
	}
}

// TestM3WriteConfigWithoutExistingFileSkipsBackup makes sure a first run does
// not invent a backup of a file that was never there.
func TestM3WriteConfigWithoutExistingFileSkipsBackup(t *testing.T) {
	dir := t.TempDir()
	target := harness.Target{Name: "claude-code", ConfigPath: filepath.Join(dir, "settings.json"), Format: "json"}

	backup, err := writeConfig(target, []byte("{}\n"))
	if err != nil {
		t.Fatalf("writeConfig: %v", err)
	}
	if backup != "" {
		t.Errorf("backup = %q, want none on a first run", backup)
	}
}

// TestVersionCommandOutput ties the command to the ldflags-injectable version
// pair, so a build reports the tag and commit the release workflow set.
func TestVersionCommandOutput(t *testing.T) {
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"version"})
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("version: %v", err)
	}
	want := "firstturn " + version + " (" + commit + ")\n"
	if got := out.String(); got != want {
		t.Errorf("version output = %q, want %q", got, want)
	}
}
