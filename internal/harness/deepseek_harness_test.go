package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

const deepseekFixture = `llm-pi-ai:
  providers:
    deepseek:
      displayName: DeepSeek (mine)
      apiKeyEnv: DEEPSEEK_API_KEY
      api: anthropic-messages
      baseURL: https://api.deepseek.com/anthropic
      models:
        - id: deepseek-reasoner
          name: DeepSeek Reasoner
          contextWindow: 131072
          maxTokens: 8192
agent-default-model:
  provider: deepseek
  model: deepseek-reasoner
`

// loadYAMLFile decodes the rendered settings.yaml into the generic shape the
// writer itself uses.
func loadYAMLFile(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := loadYAML(Target{ConfigPath: path})
	if err != nil {
		t.Fatalf("rendered config is not YAML: %v\n%s", err, raw)
	}
	return doc
}

func nested(t *testing.T, doc map[string]any, keys ...string) map[string]any {
	t.Helper()
	cur := doc
	for _, key := range keys {
		next, ok := cur[key].(map[string]any)
		if !ok {
			t.Fatalf("%v is not a mapping: %#v", keys, cur[key])
		}
		cur = next
	}
	return cur
}

// TestM2DeepseekCoherentDefaultAndModels covers the dsh rule from Appendix A:
// agent-default-model names the provider entry and a model that entry lists, so
// a fresh provider always carries models[].
func TestM2DeepseekCoherentDefaultAndModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", "")

	w, ok := Lookup("deepseek")
	if !ok {
		t.Fatal("deepseek is not registered")
	}
	path, _ := w.Target().ResolvePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	src := detect.AuthSource{Kind: detect.KindEnv, Origin: "DEEPSEEK_API_KEY", Value: "sk-canary", Redacted: "sk-****ary"}
	out, err := w.Render(src, "https://api.deepseek.com/anthropic", "deepseek-chat")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}

	doc := loadYAMLFile(t, path)
	entry := nested(t, doc, "llm-pi-ai", "providers", "deepseek")
	if entry["apiKeyEnv"] != "DEEPSEEK_API_KEY" {
		t.Errorf("apiKeyEnv = %v, want the env var the harness resolves", entry["apiKeyEnv"])
	}
	if entry["api"] != string(detect.ProtocolAnthropic) {
		t.Errorf("api = %v, want anthropic-messages", entry["api"])
	}
	if entry["baseURL"] != "https://api.deepseek.com/anthropic" {
		t.Errorf("baseURL = %v, want the resolved base", entry["baseURL"])
	}

	models, ok := entry["models"].([]any)
	if !ok || len(models) == 0 {
		t.Fatalf("models = %#v, want at least the configured id", entry["models"])
	}
	found := false
	for _, item := range models {
		if m, ok := item.(map[string]any); ok && m["id"] == "deepseek-chat" {
			found = true
		}
	}
	if !found {
		t.Errorf("models does not list deepseek-chat: %#v", models)
	}

	def := nested(t, doc, "agent-default-model")
	if def["provider"] != "deepseek" {
		t.Errorf("agent-default-model.provider = %v, want deepseek", def["provider"])
	}
	if def["model"] != "deepseek-chat" {
		t.Errorf("agent-default-model.model = %v, want the same id listed under models[]", def["model"])
	}
}

// TestM2DeepseekKeepsExistingModelEntry covers the merge rule: a model entry
// the user already tuned keeps its limits, and the same-provider default is not
// silently replaced.
func TestM2DeepseekKeepsExistingModelEntry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_HOME", "")

	w, _ := Lookup("deepseek")
	path, _ := w.Target().ResolvePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(deepseekFixture), 0o600); err != nil {
		t.Fatal(err)
	}

	src := detect.AuthSource{Kind: detect.KindEnv, Origin: "DEEPSEEK_API_KEY", Value: "sk-canary", Redacted: "sk-****ary"}
	out, err := w.Render(src, "https://api.deepseek.com/anthropic", "")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}

	doc := loadYAMLFile(t, path)
	def := nested(t, doc, "agent-default-model")
	if def["model"] != "deepseek-reasoner" {
		t.Errorf("agent-default-model.model = %v, want the existing same-provider id", def["model"])
	}
	entry := nested(t, doc, "llm-pi-ai", "providers", "deepseek")
	if entry["displayName"] != "DeepSeek (mine)" {
		t.Errorf("displayName = %v, want the user's name preserved", entry["displayName"])
	}
	models := entry["models"].([]any)
	if len(models) != 1 {
		t.Fatalf("models = %#v, want the existing single entry without a duplicate", models)
	}
	m := models[0].(map[string]any)
	if m["contextWindow"] != 131072 {
		t.Errorf("contextWindow = %v, want the user's limit preserved", m["contextWindow"])
	}
	if m["maxTokens"] != 8192 {
		t.Errorf("maxTokens = %v, want the user's limit preserved", m["maxTokens"])
	}
}

// TestM2DeepseekRefusesKeylessLocal covers the harness boundary: a dsh provider
// entry must reference an env credential, so a keyless local endpoint is
// refused instead of writing an apiKeyEnv that resolves to nothing.
func TestM2DeepseekRefusesKeylessLocal(t *testing.T) {
	w, _ := Lookup("deepseek")
	src := detect.AuthSource{Kind: detect.KindLocal, Origin: "http://127.0.0.1:11434"}
	if err := w.Accepts(src); err == nil {
		t.Fatal("deepseek Accepts accepted a keyless local endpoint")
	}
	if _, err := w.Render(src, "http://127.0.0.1:11434", "local-model"); err == nil {
		t.Fatal("deepseek Render accepted a keyless local endpoint")
	}
}
