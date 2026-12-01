package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RestoreLatest copies the newest timestamped backup of harnessName's config
// back over the config file and returns the path that was restored.
//
// Backups are named <file>.bak.<timestamp> by writeConfig, so the newest one is
// the last name in lexical order; mtime is not consulted because copying or
// syncing a file can change it.
func RestoreLatest(harnessName string) (string, error) {
	w, ok := Lookup(harnessName)
	if !ok {
		return "", fmt.Errorf("harness %q is not supported in this build (supported: %s)",
			harnessName, strings.Join(Names(), ", "))
	}
	target := w.Target()
	path, err := target.ResolvePath()
	if err != nil {
		return "", err
	}

	matches, err := filepath.Glob(path + ".bak.*")
	if err != nil {
		return "", fmt.Errorf("find backups for %s: %w", target.DisplayPath(), err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))

	for _, backup := range matches {
		info, err := os.Stat(backup)
		if err != nil || info.IsDir() {
			continue
		}
		raw, err := os.ReadFile(backup)
		if err != nil {
			return "", fmt.Errorf("read backup %s: %w", filepath.Base(backup), err)
		}
		mode := info.Mode().Perm()
		if err := os.WriteFile(path, raw, mode); err != nil {
			return "", fmt.Errorf("restore %s: %w", target.DisplayPath(), err)
		}
		// WriteFile keeps an existing file's mode, so set the backup's mode
		// explicitly: it is the user's original file and may have been 0644.
		if err := os.Chmod(path, mode); err != nil {
			return "", fmt.Errorf("set mode on %s: %w", target.DisplayPath(), err)
		}
		return path, nil
	}

	return "", fmt.Errorf("no backup found for %s (%s.bak.*)", harnessName, target.DisplayPath())
}
