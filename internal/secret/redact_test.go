package secret

import (
	"strings"
	"testing"
)

// TestM3RedactionNeverPrintsTheKey covers m3's redaction audit: the raw value
// must not survive any display form, and the middle must be gone.
func TestM3RedactionNeverPrintsTheKey(t *testing.T) {
	const raw = "sk-ant-api03-secretvalue0123456789"
	got := Redact(raw)

	if got == raw {
		t.Fatal("Redact returned the raw secret")
	}
	if strings.Contains(got, "secretvalue") {
		t.Errorf("Redact = %q still contains the hidden middle", got)
	}
	if !strings.HasPrefix(got, raw[:4]) || !strings.HasSuffix(got, raw[len(raw)-4:]) {
		t.Errorf("Redact = %q, want at most first and last four characters", got)
	}
	if !strings.Contains(got, mask) {
		t.Errorf("Redact = %q, want the fixed mask", got)
	}
	if RedactKey(raw) != got {
		t.Error("RedactKey and Redact disagree on the same value")
	}
}

// TestM3RedactShortAndEmptyValues makes sure a short value is not partially
// revealed and an absent value stays absent.
func TestM3RedactShortAndEmptyValues(t *testing.T) {
	if got := Redact(""); got != "" {
		t.Errorf("Redact(\"\") = %q, want empty", got)
	}
	if got := Redact("abc123"); got != "******" {
		t.Errorf("Redact(short) = %q, want the whole value masked", got)
	}
	if strings.Contains(Redact("abc123"), "abc") {
		t.Error("a short secret must not reveal its prefix")
	}
}
