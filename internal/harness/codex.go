package harness

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/BurntSushi/toml"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

func init() {
	register(codex{})
}

// codex writes ~/.codex/config.toml. The file is shared with the user's MCP
// servers, trusted projects, plugins, features, desktop settings and model
// limits, so Render decodes the whole document, replaces only the keys it
// owns, and encodes every other table and value back.
//
// Provider selection lives in the nested model_provider /
// [model_providers.<id>] pair, never in a top-level base_url.
type codex struct{}

func (codex) Target() Target {
	return Target{
		Name:       "codex",
		ConfigPath: "~/.codex/config.toml",
		Format:     "toml",
		Binaries:   []string{"codex"},
	}
}

// AuthKeys lists the config keys this writer manages. The provider entry's
// keys are the four Codex reads to select an endpoint.
func (codex) AuthKeys() []string {
	return []string{"model", "model_provider", "model_providers.<id>.{name,base_url,env_key,wire_api}"}
}

// Protocol reports that Codex speaks the OpenAI chat-completions wire, which is
// what Render writes as wire_api = "chat" and what verification exercises.
func (codex) Protocol() detect.Protocol {
	return detect.ProtocolOpenAI
}

// Accepts reports that Codex can be configured from an env key or a keyless
// local endpoint; the local path omits env_key.
func (codex) Accepts(detect.AuthSource) error {
	return nil
}

// codexDefaultProvider is the provider Codex uses when config.toml names none, so
// a model set without model_provider already belongs to it.
const codexDefaultProvider = "openai"

func (w codex) Render(src detect.AuthSource, base, model string) ([]byte, error) {
	if base == "" {
		return nil, errors.New("no endpoint resolved for codex")
	}

	doc, err := loadTOML(w.Target())
	if err != nil {
		return nil, err
	}

	providers, err := childMap(doc, "model_providers")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}
	id := providerID(src)
	entry, err := childMap(providers, id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}
	previousProvider, _ := doc["model_provider"].(string)
	previousModel, _ := doc["model"].(string)

	entry["name"] = id
	entry["base_url"] = base
	entry["wire_api"] = "chat"
	if src.Kind == detect.KindEnv {
		entry["env_key"] = src.Origin
	} else {
		// A keyless local endpoint must not inherit an env_key left by an
		// earlier run, or Codex would refuse to start without that variable.
		delete(entry, "env_key")
	}

	doc["model_provider"] = id

	// A model id only travels with the provider that serves it. When the
	// selection changes and the endpoint named nothing, the existing id would be
	// sent to a provider that does not know it, so a coherent id is resolved or
	// the writer refuses. An unset model is left unset: Codex falls back to its
	// own default.
	if model == "" && previousModel != "" {
		current := modelInConfig{Provider: previousProvider, Model: previousModel}
		if current.Provider == "" {
			current.Provider = codexDefaultProvider
		}
		resolved, err := resolveModel(src, id, current, "")
		if err != nil {
			return nil, err
		}
		model = resolved
	}
	if model != "" {
		doc["model"] = model
	}

	return encodeTOML(doc)
}

func loadTOML(t Target) (map[string]any, error) {
	path, err := t.ResolvePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.DisplayPath(), err)
	}
	doc := map[string]any{}
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return nil, fmt.Errorf("%s is not valid TOML: %w", t.DisplayPath(), err)
	}
	return doc, nil
}

func encodeTOML(doc map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(doc); err != nil {
		return nil, fmt.Errorf("encode TOML: %w", err)
	}
	return buf.Bytes(), nil
}
