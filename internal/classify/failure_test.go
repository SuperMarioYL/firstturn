package classify

import "testing"

// TestM3FailureLayerMapping pins the m3 taxonomy: a failed first turn names the
// one layer that actually failed instead of surfacing an opaque tool error.
func TestM3FailureLayerMapping(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"401 is a rejected key", 401, `{"error":{"message":"invalid x-api-key"}}`, Auth},
		{"403 is a rejected key", 403, `{"error":{"message":"permission denied"}}`, Auth},
		{"400 unknown model", 400, `{"error":{"message":"model gpt-9 does not exist"}}`, Model},
		{"400 bad tool schema", 400, `{"error":{"message":"tools[0].function.parameters is invalid"}}`, ToolSchema},
		{"400 bad tool argument", 400, `{"error":{"message":"unexpected parameter path"}}`, ToolSchema},
		{"404 route missing", 404, `{"error":"not found"}`, Endpoint},
		{"429 quota is auth", 429, `{"error":{"message":"insufficient quota for this key"}}`, Auth},
		{"429 rate limit is endpoint", 429, `{"error":{"message":"rate limit exceeded"}}`, Endpoint},
		{"500 is endpoint", 500, `{"error":"internal"}`, Endpoint},
		{"422 unparsable request is config", 422, `{"error":"bad request"}`, Config},
		{"unclassified 400 is config", 400, `{"error":"bad request"}`, Config},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HTTP(tc.status, []byte(tc.body)); got != tc.want {
				t.Errorf("HTTP(%d, %q) = %q, want %q", tc.status, tc.body, got, tc.want)
			}
		})
	}
}
