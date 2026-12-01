package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

func init() {
	// deepseek is the canonical name; deepseek-harness stays accepted because
	// it names the app the file belongs to.
	register(deepseekHarness{}, "deepseek-harness")
}

// deepseekHarness writes the DeepSeek Harness (Electron app) settings.yaml. The
// file is shared with permissions, onboarding state, its native DeepSeek
// provider and any other pi-ai providers the user added, so Render decodes the
// whole document, replaces only the provider entry and default model it owns,
// and encodes every other key back.
//
// Credentials are referenced, never copied: the provider entry names the env
// var in apiKeyEnv, and the harness resolves it at launch. firstturn does not
// write .credentials.yaml.
type deepseekHarness struct{}

func (deepseekHarness) Target() Target {
	return Target{
		Name:       "deepseek",
		ConfigPath: "~/.dsh/settings.yaml",
		Format:     "yaml",
		HomeEnv:    "DSH_HOME",
		DirMode:    0o700,
		Binaries:   []string{"dsh"},
	}
}

func (deepseekHarness) AuthKeys() []string {
	return []string{
		"llm-pi-ai.providers.<id>",
		"agent-default-model.provider",
		"agent-default-model.model",
	}
}

// Protocol reports that DSH's provider entry is an Anthropic Messages
// endpoint; the written entry uses api: anthropic-messages and verification
// exercises the same wire.
func (deepseekHarness) Protocol() detect.Protocol {
	return detect.ProtocolAnthropic
}

// Accepts reports that DSH can be configured from an env key only. Its provider
// entry must name a credential in apiKeyEnv, and a keyless local endpoint has
// none to reference.
func (w deepseekHarness) Accepts(src detect.AuthSource) error {
	if src.Kind != detect.KindEnv {
		return fmt.Errorf("%s provider entries reference an env credential (apiKeyEnv); a keyless local endpoint cannot be configured", w.Target().Name)
	}
	return nil
}

func (w deepseekHarness) Render(src detect.AuthSource, base, model string) ([]byte, error) {
	if err := w.Accepts(src); err != nil {
		return nil, err
	}
	if base == "" {
		return nil, fmt.Errorf("no endpoint resolved for %s", w.Target().Name)
	}

	doc, err := loadYAML(w.Target())
	if err != nil {
		return nil, err
	}

	llm, err := childMap(doc, "llm-pi-ai")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}
	providers, err := childMap(llm, "providers")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}
	id := providerID(src)
	entry, err := childMap(providers, id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}
	defaults, err := childMap(doc, "agent-default-model")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.Target().DisplayPath(), err)
	}

	// The default model and the provider entry are written from one resolved id,
	// so agent-default-model can never name a provider that does not list it.
	// DSH has no built-in provider of its own, so an existing model only counts
	// when the file already selects this provider.
	previousProvider, _ := defaults["provider"].(string)
	previousModel, _ := defaults["model"].(string)
	resolved, err := resolveModel(src, id, modelInConfig{Provider: previousProvider, Model: previousModel}, model)
	if err != nil {
		return nil, err
	}

	// A friendly name the user set is theirs to keep; only a new entry gets the
	// provider id as its display name.
	if name, ok := entry["displayName"].(string); !ok || strings.TrimSpace(name) == "" {
		entry["displayName"] = id
	}
	entry["apiKeyEnv"] = src.Origin
	entry["api"] = string(detect.ProtocolAnthropic)
	entry["baseURL"] = base
	entry["models"] = mergeModel(entry["models"], resolved)

	defaults["provider"] = id
	defaults["model"] = resolved

	return encodeYAML(doc)
}

// CredentialNote explains what has to supply apiKeyEnv. DSH resolves the
// variable at launch and firstturn never copies the secret into
// .credentials.yaml, so a GUI launch that does not inherit the shell
// environment needs a matching ref in the credential store.
func (w deepseekHarness) CredentialNote(src detect.AuthSource) string {
	if src.Kind != detect.KindEnv {
		return ""
	}
	path, err := w.Target().ResolvePath()
	if err != nil {
		return ""
	}
	refs, err := credentialRefs(filepath.Join(filepath.Dir(path), ".credentials.yaml"))
	if err != nil {
		return fmt.Sprintf("apiKeyEnv=%s; export it where DSH starts — firstturn never copies secrets", src.Origin)
	}
	if _, ok := refs[src.Origin]; ok {
		return fmt.Sprintf("apiKeyEnv=%s is backed by a .credentials.yaml ref", src.Origin)
	}
	return fmt.Sprintf("apiKeyEnv=%s has no .credentials.yaml ref; export it where DSH starts or add a ref", src.Origin)
}

// mergeModel returns the model list with the configured id present, keeping
// every other entry and the limits of an entry that already exists. Limits are
// not advertised by the endpoint, so a new entry carries only what is known.
// Render always calls it, so a fresh provider entry still carries models[].
func mergeModel(existing any, model string) []any {
	models, _ := existing.([]any)
	for _, item := range models {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := entry["id"].(string); id == model {
			if name, _ := entry["name"].(string); name == "" {
				entry["name"] = model
			}
			return models
		}
	}
	return append(models, map[string]any{"id": model, "name": model})
}

// credentialRefs reads only the ref names from DSH's credential store; the
// values are secrets and never leave the file.
func credentialRefs(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Refs map[string]any `yaml:"refs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Refs == nil {
		return map[string]any{}, nil
	}
	return doc.Refs, nil
}

func loadYAML(t Target) (map[string]any, error) {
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
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s is not valid YAML: %w", t.DisplayPath(), err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

func encodeYAML(doc map[string]any) ([]byte, error) {
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode YAML: %w", err)
	}
	return out, nil
}
