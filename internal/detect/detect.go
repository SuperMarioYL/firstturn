// Package detect finds credentials and local model endpoints already present
// on the machine and owns the single provider table that says what each
// credential means. Detection writes no files. It reads environment variables
// and probes loopback ports; AdvertisedModel additionally reads the model list
// from the provider the credential belongs to, sending that credential only
// there.
package detect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SuperMarioYL/firstturn/internal/secret"
)

const (
	// KindEnv is a credential read from an environment variable.
	KindEnv = "env"
	// KindLocal is a model server listening on the loopback interface. It is
	// probed over the OpenAI-compatible model list; whether it can serve a
	// particular harness is decided by the probe, not by its name.
	KindLocal = "local-endpoint"

	// probeTimeout bounds a single detection probe. Detection has to finish
	// quickly even when nothing is listening.
	probeTimeout = 700 * time.Millisecond
	// modelTimeout bounds the model-list request; a cold local server can be
	// slower than an empty TCP port.
	modelTimeout = 2 * time.Second
)

// Protocol names a wire protocol: how a request is shaped and where it is
// sent. A harness speaks one; a provider serves one or more.
type Protocol string

const (
	// ProtocolAnthropic is the Anthropic Messages API: POST <base>/v1/messages
	// with x-api-key and anthropic-version.
	ProtocolAnthropic Protocol = "anthropic-messages"
	// ProtocolOpenAI is the OpenAI chat-completions API: POST
	// <base>/chat/completions with the key in an Authorization header.
	ProtocolOpenAI Protocol = "openai-chat"
)

// anthropicDefaultBase is Anthropic's own API.
const anthropicDefaultBase = "https://api.anthropic.com"

// Provider records what one env-var credential means: the base URL it implies
// for each wire protocol its provider serves. A protocol missing from the map
// is one the provider does not serve, so a harness that speaks only that
// protocol cannot be configured from this credential.
//
// This table is the single source of truth for detection, config rendering and
// verification. All three resolve a base through BaseFor, so they cannot
// disagree about what an env key means.
type Provider struct {
	EnvKey    string
	Protocols map[Protocol]string
	// DefaultModel is the model id a harness writes when neither the caller nor
	// the endpoint names one. It is empty where no single id is unambiguous, so
	// a writer refuses with a model failure instead of inventing one.
	DefaultModel string
}

// providers is the detection order: the first usable source wins during init,
// so the most specific provider is listed first.
var providers = []Provider{
	{EnvKey: "ANTHROPIC_API_KEY", Protocols: map[Protocol]string{
		ProtocolAnthropic: anthropicDefaultBase,
	}},
	// OpenAI serves only its native chat-completions wire. It has no Anthropic
	// Messages endpoint, so claude-code cannot consume it.
	{EnvKey: "OPENAI_API_KEY", Protocols: map[Protocol]string{
		ProtocolOpenAI: "https://api.openai.com/v1",
	}},
	// DeepSeek and Moonshot expose their Anthropic-compatible API under
	// /anthropic; their own OpenAI-compatible API lives under /v1.
	{EnvKey: "DEEPSEEK_API_KEY", Protocols: map[Protocol]string{
		ProtocolOpenAI:    "https://api.deepseek.com/v1",
		ProtocolAnthropic: "https://api.deepseek.com/anthropic",
	}, DefaultModel: "deepseek-chat"},
	{EnvKey: "MOONSHOT_API_KEY", Protocols: map[Protocol]string{
		ProtocolOpenAI:    "https://api.moonshot.cn/v1",
		ProtocolAnthropic: "https://api.moonshot.cn/anthropic",
	}},
	{EnvKey: "KIMI_API_KEY", Protocols: map[Protocol]string{
		ProtocolOpenAI:    "https://api.moonshot.cn/v1",
		ProtocolAnthropic: "https://api.moonshot.cn/anthropic",
	}},
}

// AuthSource is one credential or endpoint found on the machine.
//
// For KindEnv, Origin is the environment variable name and Value the raw
// secret. For KindLocal, Origin is the base URL and Value is empty. Redacted
// is the only form that may be printed; Value must never be.
type AuthSource struct {
	Kind     string
	Origin   string
	Redacted string
	Value    string
}

// localProbes are the loopback roots worth checking for an OpenAI-compatible
// model server. The base is the root the user would give a harness, never the
// /v1 path: a harness appends its own protocol path.
var localProbes = []string{
	"http://127.0.0.1:11434",
	"http://127.0.0.1:8000",
}

var probeClient = &http.Client{Timeout: probeTimeout}
var modelClient = &http.Client{Timeout: modelTimeout}
var wireClient = &http.Client{Timeout: modelTimeout}

// Detect returns every auth source visible from the environment and the
// loopback interface, in a stable order: env keys first, then local
// endpoints. It never returns an invented credential.
func Detect(ctx context.Context) []AuthSource {
	sources := make([]AuthSource, 0, len(providers)+len(localProbes))
	for _, p := range providers {
		value := strings.TrimSpace(os.Getenv(p.EnvKey))
		if value == "" {
			continue
		}
		sources = append(sources, AuthSource{
			Kind:     KindEnv,
			Origin:   p.EnvKey,
			Redacted: secret.RedactKey(value),
			Value:    value,
		})
	}
	for _, base := range localProbes {
		if !probeModels(ctx, base) {
			continue
		}
		sources = append(sources, AuthSource{
			Kind:     KindLocal,
			Origin:   base,
			Redacted: "openai-compatible @ " + hostOf(base),
		})
	}
	return sources
}

// BaseFor returns the base URL src implies for proto. When the source has no
// endpoint for that protocol it returns an error naming the reason, so the
// caller can refuse instead of writing a config the harness cannot use.
//
// A local endpoint is accepted for every protocol: only a probe can tell what
// it serves, so its failure is classified as endpoint when the round-trip runs.
// Its openai base carries the /v1 prefix that the probe used, because an
// OpenAI wire appends /chat/completions to the base a harness is given.
func BaseFor(src AuthSource, proto Protocol) (string, error) {
	if src.Kind == KindLocal {
		base := strings.TrimRight(src.Origin, "/")
		if proto == ProtocolOpenAI {
			base += "/v1"
		}
		return base, nil
	}
	p, ok := providerFor(src.Origin)
	if !ok {
		return "", fmt.Errorf("%s is not a provider firstturn knows", src.Origin)
	}
	base := p.Protocols[proto]
	if base == "" {
		return "", fmt.Errorf("%s has no %s endpoint; use %s, or set ANTHROPIC_API_KEY plus ANTHROPIC_BASE_URL for a server that does",
			p.EnvKey, proto, strings.Join(providersFor(proto, p.EnvKey), ", "))
	}
	if proto == ProtocolAnthropic {
		if override := strings.TrimSpace(os.Getenv("ANTHROPIC_BASE_URL")); override != "" && p.EnvKey == "ANTHROPIC_API_KEY" {
			base = override
		}
		// The harness appends /v1/messages to ANTHROPIC_BASE_URL itself, so a
		// trailing /v1 would be doubled. Normalising here keeps the written
		// config and the probe on exactly the same URL.
		base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")
	}
	return strings.TrimRight(base, "/"), nil
}

// AdvertisedModel asks the endpoint for its model list and returns the first id
// it announces. It reports only what the endpoint itself publishes, never a
// guessed model id, and returns "" when the endpoint lists nothing. It uses the
// same protocol the harness will use.
func AdvertisedModel(ctx context.Context, base string, proto Protocol, apiKey string) string {
	base = strings.TrimRight(base, "/")
	if base == "" {
		return ""
	}
	url := base + "/models"
	headers := map[string]string{}
	if proto == ProtocolAnthropic {
		url = base + "/v1/models"
		headers["anthropic-version"] = "2023-06-01"
		if apiKey != "" {
			headers["x-api-key"] = apiKey
		}
	} else if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := modelClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var doc struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return ""
	}
	for _, m := range doc.Data {
		if m.ID != "" {
			return m.ID
		}
	}
	return ""
}

func providerFor(envKey string) (Provider, bool) {
	for _, p := range providers {
		if p.EnvKey == envKey {
			return p, true
		}
	}
	return Provider{}, false
}

// DefaultModelFor returns the model id the provider table declares for envKey,
// or "" when the provider has no unambiguous default.
func DefaultModelFor(envKey string) string {
	p, ok := providerFor(envKey)
	if !ok {
		return ""
	}
	return p.DefaultModel
}

// providersFor lists the env keys that serve proto, excluding skip.
func providersFor(proto Protocol, skip string) []string {
	keys := make([]string, 0, len(providers))
	for _, p := range providers {
		if p.Protocols[proto] != "" && p.EnvKey != skip {
			keys = append(keys, p.EnvKey)
		}
	}
	return keys
}

// probeModels reports whether a loopback root serves an OpenAI-compatible
// model list. It runs without a credential.
func probeModels(ctx context.Context, base string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/models", nil)
	if err != nil {
		return false
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode == http.StatusOK
}

func hostOf(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return base
	}
	return u.Host
}

// LocalServesWire reports whether a loopback endpoint answers proto's request
// path. detect proved the OpenAI wire when it read the model list; the Anthropic
// wire has no read-only route, so it is probed with a minimal messages request.
// Only a definitive answer counts as evidence: a timeout, a transport error or a
// missing route returns false, so callers label the source "protocol unknown"
// instead of claiming a harness it cannot serve.
func LocalServesWire(ctx context.Context, base string, proto Protocol) bool {
	switch proto {
	case ProtocolOpenAI:
		// probeModels already proved GET <base>/v1/models answers here.
		return true
	case ProtocolAnthropic:
		return probeMessages(ctx, base)
	default:
		return false
	}
}

// probeMessages posts a minimal, credential-free Anthropic Messages request to
// the path a claude-code-style harness calls. An OpenAI-only server answers
// 404/405 for that route; any other status proves the route exists even when it
// rejects the probe model or credential, so it is treated as support.
func probeMessages(ctx context.Context, base string) bool {
	const body = `{"model":"probe","max_tokens":1,"messages":[{"role":"user","content":"probe"}]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(base, "/")+"/v1/messages", strings.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := wireClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return false
	}
	return resp.StatusCode < 500
}
