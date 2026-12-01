package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

func init() {
	register(claudeCode{})
}

// localEndpointKey is written when a local endpoint needs no credential but
// the harness still refuses to start without a token value. It authenticates
// nothing and grants no access.
const localEndpointKey = "local"

// claudeCode writes ~/.claude/settings.json. The file is JSON shared with the
// user's permissions, hooks, plugins and effort level, so Render merges into
// the existing document and only touches the env keys it owns.
type claudeCode struct{}

func (claudeCode) Target() Target {
	return Target{
		Name:       "claude-code",
		ConfigPath: "~/.claude/settings.json",
		Format:     "json",
		Binaries:   []string{"claude"},
	}
}

func (claudeCode) AuthKeys() []string {
	return []string{"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"}
}

// Protocol reports that Claude Code speaks the Anthropic Messages API: it
// calls <ANTHROPIC_BASE_URL>/v1/messages. Verification uses this, not a guess
// from the endpoint.
func (claudeCode) Protocol() detect.Protocol {
	return detect.ProtocolAnthropic
}

// Accepts reports that Claude Code can be configured from an env key or a
// keyless local endpoint; the local path writes a placeholder token only when
// the file has none.
func (claudeCode) Accepts(detect.AuthSource) error {
	return nil
}

func (w claudeCode) Render(src detect.AuthSource, base, model string) ([]byte, error) {
	settings, err := loadSettingsJSON(w.Target())
	if err != nil {
		return nil, err
	}

	env := map[string]any{}
	if raw, exists := settings["env"]; exists {
		existing, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("existing %s has a non-object \"env\" field", w.Target().ConfigPath)
		}
		env = existing
	}

	switch {
	case src.Value != "":
		env["ANTHROPIC_API_KEY"] = src.Value
	case src.Kind == detect.KindLocal:
		// Keep a real key already present; only supply the placeholder when
		// the file has none, so a local endpoint does not erase a working key.
		if current, ok := env["ANTHROPIC_API_KEY"].(string); !ok || current == "" {
			env["ANTHROPIC_API_KEY"] = localEndpointKey
		}
	}
	if base != "" {
		env["ANTHROPIC_BASE_URL"] = base
	}
	if model != "" {
		env["ANTHROPIC_MODEL"] = model
	}
	settings["env"] = env

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", w.Target().ConfigPath, err)
	}
	return append(out, '\n'), nil
}

func loadSettingsJSON(t Target) (map[string]any, error) {
	path, err := t.ResolvePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.ConfigPath, err)
	}
	doc := map[string]any{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", t.ConfigPath, err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}
