// Package verify proves that a written config actually works by sending one
// minimal tool-call request and recording what came back.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/SuperMarioYL/firstturn/internal/classify"
	"github.com/SuperMarioYL/firstturn/internal/detect"
	"github.com/SuperMarioYL/firstturn/internal/harness"
)

// Failure layers. A receipt names the layer that failed instead of surfacing
// an opaque tool-call error. The values are owned by classify, which also
// decides which layer an HTTP failure belongs to.
const (
	FailAuth       = classify.Auth
	FailConfig     = classify.Config
	FailEndpoint   = classify.Endpoint
	FailModel      = classify.Model
	FailToolSchema = classify.ToolSchema
)

// Receipt is the record that makes "configured" falsifiable: what auth was
// found and where, what bytes went to which path, and what a real tool call
// returned.
type Receipt struct {
	Detected   []detect.AuthSource
	Target     harness.Target
	ConfigHash string
	Endpoint   string
	Model      string
	ToolName   string
	ToolCallOK bool
	FailureAt  string
	LatencyMS  int
}

const (
	// toolName is the one tool the round-trip asks for.
	toolName = "read_file"
	// requestTimeout bounds the single request; it is not a streaming client.
	requestTimeout = 20 * time.Second
	// anthropicVersion is required by the messages API.
	anthropicVersion = "2023-06-01"
)

// RoundTrip sends exactly one request in the harness's own wire protocol,
// carrying the read_file tool schema, and records the outcome. It fills the
// endpoint, model, tool, latency and failure fields; the caller adds Detected,
// Target and ConfigHash.
func RoundTrip(ctx context.Context, proto detect.Protocol, endpoint, apiKey, model string) Receipt {
	r := Receipt{Endpoint: endpoint, Model: model, ToolName: toolName}

	req, err := newTurnRequest(ctx, proto, endpoint, apiKey, model)
	if err != nil {
		r.FailureAt = FailEndpoint
		return r
	}

	client := &http.Client{Timeout: requestTimeout}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		r.LatencyMS = int(time.Since(start).Milliseconds())
		r.FailureAt = FailEndpoint
		return r
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	r.LatencyMS = int(time.Since(start).Milliseconds())
	if err != nil {
		r.FailureAt = FailEndpoint
		return r
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		r.FailureAt = classify.HTTP(resp.StatusCode, body)
		return r
	}

	ok, failure := toolCallFromResponse(proto, body)
	if failure != "" {
		r.FailureAt = failure
		return r
	}
	r.ToolCallOK = ok
	return r
}

// newTurnRequest builds the single round-trip request for the protocol the
// harness speaks. The URL is the one the harness itself will call: for
// claude-code that is <ANTHROPIC_BASE_URL>/v1/messages, never an
// OpenAI-style path derived from the endpoint string.
func newTurnRequest(ctx context.Context, proto detect.Protocol, endpoint, apiKey, model string) (*http.Request, error) {
	base := strings.TrimRight(endpoint, "/")
	if base == "" {
		return nil, errors.New("no endpoint")
	}

	var (
		url  string
		body map[string]any
	)
	switch proto {
	case detect.ProtocolAnthropic:
		url = messagesURL(base)
		body = anthropicBody(model)
	case detect.ProtocolOpenAI:
		url = base + "/chat/completions"
		body = openAIBody(model)
	default:
		return nil, fmt.Errorf("unsupported wire protocol %q", proto)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if proto == detect.ProtocolAnthropic {
		req.Header.Set("anthropic-version", anthropicVersion)
		if apiKey != "" {
			req.Header.Set("x-api-key", apiKey)
		}
	} else if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return req, nil
}

// messagesURL is the path Claude Code calls on ANTHROPIC_BASE_URL. The base is
// already normalised to have no /v1 suffix, so this is one fixed append.
func messagesURL(base string) string {
	return base + "/v1/messages"
}

func toolParameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path of the file to read.",
			},
		},
		"required": []string{"path"},
	}
}

func turnPrompt() string {
	return "Use the read_file tool to read README.md, then stop. Do not answer in prose."
}

func openAIBody(model string) map[string]any {
	return map[string]any{
		"model": model,
		"messages": []any{
			map[string]any{"role": "user", "content": turnPrompt()},
		},
		"tools": []any{
			map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        toolName,
					"description": "Read a text file from disk.",
					"parameters":  toolParameters(),
				},
			},
		},
		"max_tokens": 256,
		"stream":     false,
	}
}

func anthropicBody(model string) map[string]any {
	return map[string]any{
		"model":      model,
		"max_tokens": 256,
		"messages": []any{
			map[string]any{"role": "user", "content": turnPrompt()},
		},
		"tools": []any{
			map[string]any{
				"name":         toolName,
				"description":  "Read a text file from disk.",
				"input_schema": toolParameters(),
			},
		},
	}
}

// toolCallFromResponse reports whether a valid read_file call came back, or
// which failure layer the response belongs to, parsing the body with the same
// protocol the request used.
func toolCallFromResponse(proto detect.Protocol, body []byte) (bool, string) {
	if proto == detect.ProtocolAnthropic {
		return anthropicToolCall(body)
	}
	return openAIToolCall(body)
}

func openAIToolCall(body []byte) (bool, string) {
	var doc struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return false, FailEndpoint
	}
	for _, choice := range doc.Choices {
		for _, call := range choice.Message.ToolCalls {
			if call.Function.Name != toolName {
				continue
			}
			if validPathArgument(call.Function.Arguments) {
				return true, ""
			}
			return false, FailToolSchema
		}
	}
	return false, FailToolSchema
}

func anthropicToolCall(body []byte) (bool, string) {
	var doc struct {
		Content []struct {
			Type  string          `json:"type"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return false, FailEndpoint
	}
	for _, block := range doc.Content {
		if block.Type != "tool_use" || block.Name != toolName {
			continue
		}
		if validPathArgument(block.Input) {
			return true, ""
		}
		return false, FailToolSchema
	}
	return false, FailToolSchema
}

// validPathArgument accepts either a JSON object with a non-empty string
// "path" or the string form some OpenAI-compatible servers return for
// function arguments.
func validPathArgument(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	if raw[0] == '"' {
		var encoded string
		if json.Unmarshal(raw, &encoded) != nil {
			return false
		}
		raw = json.RawMessage(encoded)
	}
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		return false
	}
	path, ok := args["path"].(string)
	return ok && strings.TrimSpace(path) != ""
}
