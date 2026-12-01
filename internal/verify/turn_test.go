package verify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SuperMarioYL/firstturn/internal/detect"
)

// TestM1AnthropicRoundTripSuccess covers m1's proof step: one Anthropic
// Messages request carrying read_file, answered with a valid tool_use call.
func TestM1AnthropicRoundTripSuccess(t *testing.T) {
	var seenKey, seenVersion, seenModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		seenKey = r.Header.Get("x-api-key")
		seenVersion = r.Header.Get("anthropic-version")
		var body struct {
			Model string `json:"model"`
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		seenModel = body.Model
		if len(body.Tools) != 1 || body.Tools[0].Name != toolName {
			t.Errorf("request tools = %+v, want the read_file schema", body.Tools)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"tool_use","name":"read_file","input":{"path":"README.md"}}]}`))
	}))
	defer srv.Close()

	r := RoundTrip(context.Background(), detect.ProtocolAnthropic, srv.URL, "test-key", "claude-3-5-sonnet-latest")

	if !r.ToolCallOK {
		t.Fatalf("ToolCallOK = false, FailureAt = %q", r.FailureAt)
	}
	if r.FailureAt != "" {
		t.Errorf("FailureAt = %q, want empty on success", r.FailureAt)
	}
	if r.ToolName != toolName {
		t.Errorf("ToolName = %q, want %q", r.ToolName, toolName)
	}
	if r.Model != "claude-3-5-sonnet-latest" {
		t.Errorf("Model = %q, want the configured id", r.Model)
	}
	if seenKey != "test-key" || seenVersion == "" || seenModel != "claude-3-5-sonnet-latest" {
		t.Errorf("request carried key=%q version=%q model=%q", seenKey, seenVersion, seenModel)
	}
}

// TestM2OpenAIRoundTripSuccess covers the OpenAI wire the same receipt has to
// prove for codex: a chat-completions tool_call with valid arguments.
func TestM2OpenAIRoundTripSuccess(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"read_file","arguments":"{\"path\":\"README.md\"}"}}]}}]}`))
	}))
	defer srv.Close()

	r := RoundTrip(context.Background(), detect.ProtocolOpenAI, srv.URL, "test-key", "deepseek-chat")

	if !r.ToolCallOK || r.FailureAt != "" {
		t.Fatalf("ToolCallOK = %v, FailureAt = %q", r.ToolCallOK, r.FailureAt)
	}
	if seenAuth != "Bearer test-key" {
		t.Errorf("Authorization = %q, want the bearer token", seenAuth)
	}
}

// TestM3ProtocolHonestyOpenAIOnlyEndpoint is the honesty check: an endpoint
// that only serves the OpenAI wire cannot be claimed as a successful Anthropic
// round-trip. The failure is classified as an endpoint layer, not a tool error.
func TestM3ProtocolHonestyOpenAIOnlyEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"function":{"name":"read_file","arguments":"{\"path\":\"README.md\"}"}}]}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	r := RoundTrip(context.Background(), detect.ProtocolAnthropic, srv.URL, "", "local-model")

	if r.ToolCallOK {
		t.Fatal("an OpenAI-only endpoint was reported as an Anthropic success")
	}
	if r.FailureAt != FailEndpoint {
		t.Errorf("FailureAt = %q, want %q", r.FailureAt, FailEndpoint)
	}
}

// TestM3ToolSchemaFailure is the m3 acceptance case: the request reached the
// model, but the returned tool arguments do not match the schema.
func TestM3ToolSchemaFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"tool_use","name":"read_file","input":{"file":"README.md"}}]}`))
	}))
	defer srv.Close()

	r := RoundTrip(context.Background(), detect.ProtocolAnthropic, srv.URL, "", "local-model")

	if r.ToolCallOK {
		t.Fatal("invalid tool arguments were accepted")
	}
	if r.FailureAt != FailToolSchema {
		t.Errorf("FailureAt = %q, want %q", r.FailureAt, FailToolSchema)
	}
}

// TestM3AuthFailureClassification keeps a rejected credential in the auth layer.
func TestM3AuthFailureClassification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid x-api-key"}}`))
	}))
	defer srv.Close()

	r := RoundTrip(context.Background(), detect.ProtocolAnthropic, srv.URL, "bad-key", "model")

	if r.ToolCallOK {
		t.Fatal("a 401 was reported as success")
	}
	if r.FailureAt != FailAuth {
		t.Errorf("FailureAt = %q, want %q", r.FailureAt, FailAuth)
	}
}
