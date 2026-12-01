// Package harness owns per-harness config knowledge: where a harness reads
// its config, in which format, and how to render it. Adding a harness is a
// new file that registers one Writer; no detection logic changes.
package harness

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

// Target describes one harness config file.
type Target struct {
	Name       string
	ConfigPath string // display path; a leading ~ is resolved at write time
	Format     string // json, toml or yaml
	// HomeEnv is an environment variable that relocates the config home. When
	// it is set, ConfigPath's directory is replaced by its value and the file
	// name is kept.
	HomeEnv string
	// DirMode is the mode used when the config directory has to be created. A
	// zero value means 0755.
	DirMode os.FileMode
	// Binaries are executable names that indicate the harness is installed.
	Binaries []string
}

// Writer renders a harness-native config for a detected auth source.
type Writer interface {
	Target() Target
	// Protocol is the wire protocol this harness sends. Verification must
	// exercise exactly this protocol against the base URL written into the
	// config; it is never inferred from the endpoint string.
	Protocol() detect.Protocol
	// Accepts reports whether this harness can be configured from src at all.
	// It is the registry's per-harness knowledge of supported auth kinds: init
	// refuses and matrix reports "no compatible auth" when it returns an error.
	Accepts(src detect.AuthSource) error
	// Render returns the complete config document to write. base is the
	// endpoint resolved for Protocol from the provider table, and model the id
	// to configure. When the harness has an existing config file the writer
	// must merge into it and preserve every key it does not own.
	Render(src detect.AuthSource, base, model string) ([]byte, error)
	// AuthKeys lists the config keys this writer manages.
	AuthKeys() []string
}

var (
	registry = map[string]Writer{}
	// aliasIndex maps an accepted alternate name to its canonical name, so a
	// harness keeps working under a name users already type. Names lists
	// canonical names only: one harness is one row in scan and matrix.
	aliasIndex = map[string]string{}
)

// register is called from a harness file's init so that all knowledge about
// one harness, including how it is found by name, lives in that file.
func register(w Writer, aliases ...string) {
	name := canonical(w.Target().Name)
	registry[name] = w
	for _, alias := range aliases {
		alias = canonical(alias)
		if alias != "" && alias != name {
			aliasIndex[alias] = name
		}
	}
}

// canonical is the one spelling used for registry keys and lookups.
func canonical(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// Lookup returns the writer registered for name or for one of its aliases.
func Lookup(name string) (Writer, bool) {
	key := canonical(name)
	if w, ok := registry[key]; ok {
		return w, true
	}
	if target, ok := aliasIndex[key]; ok {
		w, ok := registry[target]
		return w, ok
	}
	return nil, false
}

// Names returns the registered harness names in sorted order.
func Names() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ResolvePath expands a leading ~ to the user's home directory. When HomeEnv
// names an environment variable that is set, its value replaces the directory
// part of ConfigPath so the file keeps its name under the relocated home.
func (t Target) ResolvePath() (string, error) {
	path := t.ConfigPath
	if t.HomeEnv != "" {
		if home := strings.TrimSpace(os.Getenv(t.HomeEnv)); home != "" {
			return filepath.Join(home, filepath.Base(path)), nil
		}
	}
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

// DisplayPath is the path to show the user: the relocated form when HomeEnv is
// in use, otherwise the literal ConfigPath.
func (t Target) DisplayPath() string {
	if t.HomeEnv != "" {
		return "$" + t.HomeEnv + "/" + filepath.Base(t.ConfigPath)
	}
	return t.ConfigPath
}

// ConfigDirMode is the mode for creating the config directory.
func (t Target) ConfigDirMode() os.FileMode {
	if t.DirMode == 0 {
		return 0o755
	}
	return t.DirMode
}

// Installed reports whether the harness appears to be on this machine: its
// config directory exists or one of its executables is on PATH.
func (t Target) Installed() bool {
	if path, err := t.ResolvePath(); err == nil {
		if _, err := os.Stat(filepath.Dir(path)); err == nil {
			return true
		}
	}
	for _, bin := range t.Binaries {
		if _, err := exec.LookPath(bin); err == nil {
			return true
		}
	}
	return false
}

// ErrNoModel marks a refusal caused by a model id the writer cannot resolve for
// the provider it is switching to. init reports it as the model failure layer
// instead of a malformed config.
var ErrNoModel = errors.New("no model id can be resolved for this provider")

// modelInConfig is the provider and model an existing config selects.
type modelInConfig struct {
	Provider string
	Model    string
}

// resolveModel returns the model id to pair with provider. supplied is the id
// the caller or the endpoint named and always wins. Otherwise the model already
// in the file is kept when the file selects that same provider, and the
// provider table's declared default is the last resort. When none applies the
// writer refuses with ErrNoModel rather than pairing a provider with another
// provider's model id, which would fail at the model layer after it was written.
func resolveModel(src detect.AuthSource, provider string, current modelInConfig, supplied string) (string, error) {
	if supplied != "" {
		return supplied, nil
	}
	if current.Provider == provider && current.Model != "" {
		return current.Model, nil
	}
	if def := detect.DefaultModelFor(src.Origin); def != "" {
		return def, nil
	}
	return "", fmt.Errorf("%w: provider %q has no known default (pass --model, or use an endpoint that advertises one)",
		ErrNoModel, provider)
}

// providerID derives the stable provider id a config entry uses for a source:
// an env var name without its _API_KEY suffix, lowercased and hyphenated. A
// local endpoint is "local". Both harness writers name their provider entry
// this way, so one source maps to the same id in every config.
func providerID(src detect.AuthSource) string {
	if src.Kind == detect.KindLocal {
		return "local"
	}
	id := strings.ToLower(src.Origin)
	id = strings.TrimSuffix(id, "_api_key")
	id = strings.ReplaceAll(id, "_", "-")
	if id == "" {
		return "firstturn"
	}
	return id
}

// childMap returns the table stored at key, creating an empty one when absent.
// An existing non-table value is an error: overwriting it would silently drop
// the user's data, which is exactly what the backup guard is meant to prevent.
func childMap(parent map[string]any, key string) (map[string]any, error) {
	raw, exists := parent[key]
	if !exists {
		child := map[string]any{}
		parent[key] = child
		return child, nil
	}
	child, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("existing config has a non-table %q key", key)
	}
	return child, nil
}
