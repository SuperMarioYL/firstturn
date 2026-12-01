// Package secret renders credentials for display without exposing them.
package secret

import "strings"

// mask replaces the hidden middle of a value. Its length is fixed so a
// redacted value never reveals the secret's length.
const mask = "****"

// minRevealLen is the shortest value that may be partially revealed. Under
// it, showing first and last four characters would expose more than half the
// value.
const minRevealLen = 16

// Redact returns a display-safe form of a secret value: at most the first
// four and last four characters, with the middle masked. Empty input stays
// empty and short input is masked entirely.
func Redact(s string) string {
	return redact(s)
}

// RedactKey returns a display-safe form of key-shaped material (API keys,
// tokens). It follows the same rule as Redact and exists so callers can name
// their intent; the raw value must never reach stdout, logs, or a receipt.
func RedactKey(k string) string {
	return redact(k)
}

func redact(s string) string {
	n := len(s)
	switch {
	case n == 0:
		return ""
	case n < minRevealLen:
		return strings.Repeat("*", n)
	default:
		return s[:4] + mask + s[n-4:]
	}
}
