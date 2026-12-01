// Package classify maps a failed first turn onto the one layer that actually
// failed. The receipt names that layer instead of surfacing an opaque
// tool-call error, which is the difference between "it broke" and "the model
// id is wrong".
package classify

import "strings"

// The five layers a first turn can fail at.
const (
	// Auth is a rejected credential.
	Auth = "auth"
	// Config is a malformed, partial or unparsable local config.
	Config = "config"
	// Endpoint is an unreachable or broken server: refused connection, DNS
	// failure, missing route (404) or a 5xx.
	Endpoint = "endpoint"
	// Model is a request rejected because the configured model id is unknown or
	// unusable.
	Model = "model"
	// ToolSchema is a request rejected because the tool definition or the
	// arguments do not match what the endpoint accepts.
	ToolSchema = "tool-schema"
)

// HTTP classifies a non-2xx response by status and body.
//
// A 429 is ambiguous: it is a rejected credential when the provider says the
// key, credit, quota or account is the problem, and an endpoint failure when it
// is just rate limiting. Everything that never reached an HTTP response (a
// refused connection or DNS failure) is the endpoint layer; callers set that
// before calling HTTP.
func HTTP(status int, body []byte) string {
	text := strings.ToLower(string(body))
	switch {
	case status == 401 || status == 403:
		return Auth
	case status == 429:
		if mentionsAny(text, "key", "credit", "quota", "suspend") {
			return Auth
		}
		return Endpoint
	case status == 404 || status >= 500:
		return Endpoint
	case status == 400 || status == 422:
		// A 400 is a request the endpoint understood enough to reject. The body
		// is the only place that says whether the model id or the tool schema
		// was the offending part.
		if mentionsAny(text, "model") {
			return Model
		}
		if mentionsAny(text, "tool", "schema", "argument", "parameter") {
			return ToolSchema
		}
		return Config
	default:
		return Config
	}
}

func mentionsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
