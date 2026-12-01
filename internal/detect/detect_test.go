package detect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// clearProviderEnv removes every env credential and override the detector
// reads, so a test sees only the variables it sets itself.
func clearProviderEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"DEEPSEEK_API_KEY",
		"MOONSHOT_API_KEY",
		"KIMI_API_KEY",
		"ANTHROPIC_BASE_URL",
	} {
		t.Setenv(key, "")
	}
}

// TestM1EnvDetection covers m1's first half: a provider key in the environment
// is found, keeps its origin, and is stored only in redacted form for display.
func TestM1EnvDetection(t *testing.T) {
	clearProviderEnv(t)
	const raw = "sk-ant-api03-1234567890abcdef7123"
	t.Setenv("ANTHROPIC_API_KEY", raw)

	sources := Detect(context.Background())

	var env *AuthSource
	for i := range sources {
		if sources[i].Kind == KindEnv && sources[i].Origin == "ANTHROPIC_API_KEY" {
			env = &sources[i]
			break
		}
	}
	if env == nil {
		t.Fatalf("ANTHROPIC_API_KEY was set but Detect returned no env source: %+v", sources)
	}
	if env.Value != raw {
		t.Errorf("Value = %q, want the raw key for writing", env.Value)
	}
	if env.Redacted == raw || strings.Contains(env.Redacted, "1234567890") {
		t.Errorf("Redacted = %q exposes the secret", env.Redacted)
	}
	if !strings.Contains(env.Redacted, "****") {
		t.Errorf("Redacted = %q, want a masked middle", env.Redacted)
	}
}

// TestM1BaseForProtocols covers the provider table that detection, rendering and
// verification all resolve through: each key means exactly one base per wire.
func TestM1BaseForProtocols(t *testing.T) {
	clearProviderEnv(t)

	cases := []struct {
		name    string
		source  AuthSource
		proto   Protocol
		want    string
		wantErr bool
	}{
		{
			name:   "anthropic key speaks anthropic wire",
			source: AuthSource{Kind: KindEnv, Origin: "ANTHROPIC_API_KEY"},
			proto:  ProtocolAnthropic,
			want:   "https://api.anthropic.com",
		},
		{
			name:    "openai key has no anthropic endpoint",
			source:  AuthSource{Kind: KindEnv, Origin: "OPENAI_API_KEY"},
			proto:   ProtocolAnthropic,
			wantErr: true,
		},
		{
			name:   "deepseek serves both wires",
			source: AuthSource{Kind: KindEnv, Origin: "DEEPSEEK_API_KEY"},
			proto:  ProtocolOpenAI,
			want:   "https://api.deepseek.com/v1",
		},
		{
			name:   "deepseek anthropic path",
			source: AuthSource{Kind: KindEnv, Origin: "DEEPSEEK_API_KEY"},
			proto:  ProtocolAnthropic,
			want:   "https://api.deepseek.com/anthropic",
		},
		{
			name:   "local anthropic base has no v1 appended",
			source: AuthSource{Kind: KindLocal, Origin: "http://127.0.0.1:11434"},
			proto:  ProtocolAnthropic,
			want:   "http://127.0.0.1:11434",
		},
		{
			name:   "local openai base carries v1 for the harness",
			source: AuthSource{Kind: KindLocal, Origin: "http://127.0.0.1:11434"},
			proto:  ProtocolOpenAI,
			want:   "http://127.0.0.1:11434/v1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BaseFor(tc.source, tc.proto)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("BaseFor(%s, %s) = %q, want an error", tc.source.Origin, tc.proto, got)
				}
				if !strings.Contains(err.Error(), "no") {
					t.Errorf("error %q does not explain the missing protocol", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("BaseFor(%s, %s): %v", tc.source.Origin, tc.proto, err)
			}
			if got != tc.want {
				t.Errorf("BaseFor(%s, %s) = %q, want %q", tc.source.Origin, tc.proto, got, tc.want)
			}
		})
	}
}

// TestM1AnthropicBaseOverrideNormalisesV1 keeps ANTHROPIC_BASE_URL and the
// probe on the same URL: the harness appends /v1/messages itself.
func TestM1AnthropicBaseOverrideNormalisesV1(t *testing.T) {
	clearProviderEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-test")
	t.Setenv("ANTHROPIC_BASE_URL", "https://proxy.example.test/v1/")

	got, err := BaseFor(AuthSource{Kind: KindEnv, Origin: "ANTHROPIC_API_KEY"}, ProtocolAnthropic)
	if err != nil {
		t.Fatalf("BaseFor: %v", err)
	}
	if got != "https://proxy.example.test" {
		t.Errorf("BaseFor = %q, want the /v1 suffix trimmed", got)
	}
}

// TestM1AdvertisedModelReadsOnlyTheEndpoint covers m1's model discovery rule:
// the id comes from the endpoint's own model list, never from a guess.
func TestM1AdvertisedModelReadsOnlyTheEndpoint(t *testing.T) {
	var gotKey, gotVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-3-5-sonnet-latest"},{"id":"other"}]}`))
	}))
	defer srv.Close()

	got := AdvertisedModel(context.Background(), srv.URL, ProtocolAnthropic, "test-key")
	if got != "claude-3-5-sonnet-latest" {
		t.Errorf("AdvertisedModel = %q, want the first advertised id", got)
	}
	if gotKey != "test-key" {
		t.Errorf("x-api-key = %q, want the caller's credential", gotKey)
	}
	if gotVersion == "" {
		t.Error("anthropic-version header was not sent")
	}
}

// TestM3LocalServesWireProtocolHonesty covers the matrix label: a loopback
// server that answers the OpenAI model list is not evidence that it can serve
// the Anthropic wire, so the probe must tell them apart.
func TestM3LocalServesWireProtocolHonesty(t *testing.T) {
	openAIOnly := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer openAIOnly.Close()

	if !LocalServesWire(context.Background(), openAIOnly.URL, ProtocolOpenAI) {
		t.Error("OpenAI wire should be confirmed by the model-list probe")
	}
	if LocalServesWire(context.Background(), openAIOnly.URL, ProtocolAnthropic) {
		t.Error("an OpenAI-only server must not be claimed as Anthropic-capable")
	}

	bothWires := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.WriteHeader(http.StatusOK)
		case "/v1/messages":
			w.WriteHeader(http.StatusBadRequest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bothWires.Close()

	if !LocalServesWire(context.Background(), bothWires.URL, ProtocolAnthropic) {
		t.Error("a server answering /v1/messages must be reported as Anthropic-capable")
	}
}
