package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

const codexFixture = `model = "gpt-5-codex"
model_context_window = 200000

[mcp_servers.x]
command = "npx"
args = ["-y", "server-x"]

[projects."/a"]
trust_level = "trusted"

[features]
web_search = true
`

// decodeTOML is a small helper for asserting on a rendered Codex config.
func decodeTOML(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	doc := map[string]any{}
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		t.Fatalf("rendered config is not TOML: %v\n%s", err, raw)
	}
	return doc
}

func writeCodexFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(codexFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestM2CodexProviderTableCoherence covers m2's Codex rule from Appendix A:
// provider selection is the nested model_provider + [model_providers.<id>]
// pair, and the model that is written must belong to that provider.
func TestM2CodexProviderTableCoherence(t *testing.T) {
	writeCodexFixture(t)

	w, ok := Lookup("codex")
	if !ok {
		t.Fatal("codex is not registered")
	}
	src := detect.AuthSource{Kind: detect.KindEnv, Origin: "DEEPSEEK_API_KEY", Value: "sk-canary", Redacted: "sk-****ary"}
	out, err := w.Render(src, "https://api.deepseek.com/v1", "")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	doc := decodeTOML(t, out)

	if doc["model_provider"] != "deepseek" {
		t.Errorf("model_provider = %v, want deepseek", doc["model_provider"])
	}
	// The fixture's gpt-5-codex belongs to openai, so switching providers must
	// not keep it; the DeepSeek default is the only coherent id available.
	if doc["model"] != "deepseek-chat" {
		t.Errorf("model = %v, want deepseek-chat for the deepseek provider", doc["model"])
	}
	providers, ok := doc["model_providers"].(map[string]any)
	if !ok {
		t.Fatalf("model_providers is not a table: %#v", doc["model_providers"])
	}
	entry, ok := providers["deepseek"].(map[string]any)
	if !ok {
		t.Fatalf("model_providers.deepseek missing: %#v", providers)
	}
	if entry["base_url"] != "https://api.deepseek.com/v1" {
		t.Errorf("base_url = %v, want the resolved base", entry["base_url"])
	}
	if entry["env_key"] != "DEEPSEEK_API_KEY" {
		t.Errorf("env_key = %v, want the env var the harness resolves", entry["env_key"])
	}
	if entry["wire_api"] != "chat" {
		t.Errorf("wire_api = %v, want chat", entry["wire_api"])
	}
	if _, ok := doc["mcp_servers"]; !ok {
		t.Error("Render dropped mcp_servers")
	}
	if _, ok := doc["projects"]; !ok {
		t.Error("Render dropped projects")
	}
	if _, ok := doc["features"]; !ok {
		t.Error("Render dropped features")
	}
	if doc["model_context_window"] != int64(200000) {
		t.Errorf("model_context_window = %v, want the user's value", doc["model_context_window"])
	}
}

// TestM2CodexLocalOmitsEnvKey covers the keyless path: an env_key left over
// from an earlier run would make Codex demand a variable the endpoint does not
// need, so it is removed.
func TestM2CodexLocalOmitsEnvKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(codexFixture+`
[model_providers.local]
name = "local"
base_url = "http://127.0.0.1:9999/v1"
env_key = "OLD_KEY"
wire_api = "chat"
`), 0o600); err != nil {
		t.Fatal(err)
	}

	w, _ := Lookup("codex")
	src := detect.AuthSource{Kind: detect.KindLocal, Origin: "http://127.0.0.1:11434", Redacted: "openai-compatible @ 127.0.0.1:11434"}
	out, err := w.Render(src, "http://127.0.0.1:11434/v1", "local-model")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	doc := decodeTOML(t, out)
	providers := doc["model_providers"].(map[string]any)
	entry, ok := providers["local"].(map[string]any)
	if !ok {
		t.Fatalf("model_providers.local missing: %#v", providers)
	}
	if _, exists := entry["env_key"]; exists {
		t.Errorf("local provider kept env_key = %v; a keyless endpoint must not require it", entry["env_key"])
	}
	if entry["base_url"] != "http://127.0.0.1:11434/v1" {
		t.Errorf("base_url = %v, want the local base", entry["base_url"])
	}
	if doc["model_provider"] != "local" {
		t.Errorf("model_provider = %v, want local", doc["model_provider"])
	}
}
