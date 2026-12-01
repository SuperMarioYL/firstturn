package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

// settingsFixture is a realistic Claude Code settings.json: the file carries
// permissions, hooks, plugins and effort level that the writer does not own.
const settingsFixture = `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "additionalDirectories": ["../shared"],
  "hooks": {"Stop": [{"matcher": "", "hooks": [{"type": "command", "command": "echo done"}]}]},
  "enabledPlugins": {"example@market": true},
  "effortLevel": "high",
  "env": {"KEEP_ME": "1", "ANTHROPIC_API_KEY": "old-key"},
  "unknownTopLevel": {"a": 1}
}
`

// TestM1ClaudeCodeMergePreservesUnknownKeys covers the m1 write rule from
// Appendix A: never replace the whole file, only the env keys the writer owns.
func TestM1ClaudeCodeMergePreservesUnknownKeys(t *testing.T) {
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
	if err := os.WriteFile(path, []byte(settingsFixture), 0o600); err != nil {
		t.Fatal(err)
	}

	src := detect.AuthSource{Kind: detect.KindEnv, Origin: "ANTHROPIC_API_KEY", Value: "sk-ant-new", Redacted: "sk-****new"}
	out, err := w.Render(src, "https://proxy.example.test", "claude-3-5-sonnet-latest")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("rendered config is not JSON: %v\n%s", err, out)
	}

	for _, key := range []string{"permissions", "additionalDirectories", "hooks", "enabledPlugins", "effortLevel", "unknownTopLevel"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("Render dropped the unrelated key %q", key)
		}
	}
	env, ok := doc["env"].(map[string]any)
	if !ok {
		t.Fatalf("env is not an object: %#v", doc["env"])
	}
	if env["KEEP_ME"] != "1" {
		t.Errorf("env.KEEP_ME = %v, want the user's value preserved", env["KEEP_ME"])
	}
	if env["ANTHROPIC_API_KEY"] != "sk-ant-new" {
		t.Errorf("env.ANTHROPIC_API_KEY = %v, want the detected key", env["ANTHROPIC_API_KEY"])
	}
	if env["ANTHROPIC_BASE_URL"] != "https://proxy.example.test" {
		t.Errorf("env.ANTHROPIC_BASE_URL = %v, want the resolved base", env["ANTHROPIC_BASE_URL"])
	}
	if env["ANTHROPIC_MODEL"] != "claude-3-5-sonnet-latest" {
		t.Errorf("env.ANTHROPIC_MODEL = %v, want the resolved model", env["ANTHROPIC_MODEL"])
	}
}

// TestM1ClaudeCodeLocalEndpointKeepsRealKey covers the keyless path: the
// placeholder token is written only when the file has no real key.
func TestM1ClaudeCodeLocalEndpointKeepsRealKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	w, _ := Lookup("claude-code")
	path, _ := w.Target().ResolvePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"env":{"ANTHROPIC_API_KEY":"sk-ant-real"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	src := detect.AuthSource{Kind: detect.KindLocal, Origin: "http://127.0.0.1:11434", Redacted: "openai-compatible @ 127.0.0.1:11434"}
	out, err := w.Render(src, "http://127.0.0.1:11434", "local-model")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	env := doc["env"].(map[string]any)
	if env["ANTHROPIC_API_KEY"] != "sk-ant-real" {
		t.Errorf("a local endpoint erased the real key: %v", env["ANTHROPIC_API_KEY"])
	}
	if env["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:11434" {
		t.Errorf("base = %v, want the local root", env["ANTHROPIC_BASE_URL"])
	}
}
