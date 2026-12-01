// Package report renders command output. Every credential it prints has
// already passed through the redactor; the raw Value field of a detected
// source is never serialized.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/SuperMarioYL/firstturn/internal/detect"
	"github.com/SuperMarioYL/firstturn/internal/harness"
	"github.com/SuperMarioYL/firstturn/internal/secret"
	"github.com/SuperMarioYL/firstturn/internal/verify"
)

// TargetInfo pairs a harness target with the config keys it manages.
type TargetInfo struct {
	Target   harness.Target
	AuthKeys []string
}

// View is everything one init run produced.
type View struct {
	Receipt  verify.Receipt
	Verified bool
	Backup   string // base name of the timestamped backup, when one was made
	DryRun   []byte // rendered config when nothing was written, else nil
	// Refused is set when init declined to write a config because the detected
	// source cannot serve the harness's protocol. Receipt.FailureAt names the
	// layer.
	Refused string
	// Note is a writer-specific warning about how the harness resolves the
	// credential later (DSH reads apiKeyEnv at launch).
	Note string
}

// Scan prints the read-only detection report: what was found, which harness
// config paths exist, and what to run next.
func Scan(w io.Writer, sources []detect.AuthSource, targets []TargetInfo) {
	fmt.Fprintln(w, "scan     read-only — no files are written")
	fmt.Fprintln(w)

	fmt.Fprintln(w, "detect")
	if len(sources) == 0 {
		fmt.Fprintln(w, "  none")
	} else {
		for _, s := range sources {
			fmt.Fprintf(w, "  %-6s %-44s %s\n", kindLabel(s.Kind), s.Origin, s.Redacted)
		}
	}
	fmt.Fprintln(w)

	fmt.Fprintln(w, "targets")
	nameWidth := len("harness")
	pathWidth := len("path")
	for _, t := range targets {
		nameWidth = max(nameWidth, len(t.Target.Name))
		pathWidth = max(pathWidth, len(t.Target.DisplayPath()))
	}
	for _, t := range targets {
		fmt.Fprintf(w, "  %-*s  %-*s  %-5s manages: %s\n",
			nameWidth, t.Target.Name, pathWidth, t.Target.DisplayPath(), t.Target.Format, strings.Join(t.AuthKeys, " "))
	}
	fmt.Fprintln(w)

	if len(sources) == 0 {
		fmt.Fprintln(w, "hint     set ANTHROPIC_API_KEY, OPENAI_API_KEY, DEEPSEEK_API_KEY, MOONSHOT_API_KEY or KIMI_API_KEY,")
		fmt.Fprintln(w, "         or start an OpenAI-compatible server on 127.0.0.1:11434 or 127.0.0.1:8000")
		fmt.Fprintln(w, "         scan writes nothing and transmits no credential")
		return
	}
	fmt.Fprintf(w, "next     firstturn init --harness %s --verify\n", defaultHarness(targets))
}

// Support labels used by Matrix.
const (
	// SupportWritable means a config can be written from that source and the
	// source answered the harness's own wire.
	SupportWritable = "writable"
	// SupportNoAuth means the source exists but cannot serve the harness.
	SupportNoAuth = "no compatible auth"
	// SupportNotInstalled means the harness is not present on the machine.
	SupportNotInstalled = "not installed"
	// SupportProtocolUnknown means the only candidate source is a local endpoint
	// that did not confirm the harness's wire, so support is not claimed.
	SupportProtocolUnknown = "local (protocol unknown)"
)

// MatrixRow is one harness's support across the detected sources.
type MatrixRow struct {
	Target    harness.Target
	Installed bool
	Cells     []string // one per source, a Support* label
}

// Matrix prints the auth × harness support table. Every cell and every row is
// computed by the caller from the registry, so the table cannot drift from what
// init would actually do.
func Matrix(w io.Writer, sources []detect.AuthSource, rows []MatrixRow) {
	fmt.Fprintln(w, "matrix   detected auth × harness support (read-only — nothing is written)")
	fmt.Fprintln(w)

	fmt.Fprintln(w, "sources")
	if len(sources) == 0 {
		fmt.Fprintln(w, "  none detected")
	} else {
		for i, s := range sources {
			fmt.Fprintf(w, "  s%-2d %-5s %-34s %s\n", i+1, kindLabel(s.Kind), s.Origin, s.Redacted)
		}
	}
	fmt.Fprintln(w)

	nameWidth := len("harness")
	pathWidth := len("path")
	for _, row := range rows {
		nameWidth = max(nameWidth, len(row.Target.Name))
		pathWidth = max(pathWidth, len(row.Target.DisplayPath()))
	}
	cellWidth := len(SupportNoAuth)
	if n := len(SupportProtocolUnknown); n > cellWidth {
		cellWidth = n
	}
	cellWidth += 2

	fmt.Fprintf(w, "%-*s  %-*s  %-9s", nameWidth, "harness", pathWidth, "path", "installed")
	for i := range sources {
		fmt.Fprintf(w, "  %-*s", cellWidth, fmt.Sprintf("s%d", i+1))
	}
	fmt.Fprintln(w)

	for _, row := range rows {
		fmt.Fprintf(w, "%-*s  %-*s  %-9s", nameWidth, row.Target.Name, pathWidth, row.Target.DisplayPath(), yesNo(row.Installed))
		for i := range sources {
			cell := SupportNoAuth
			if i < len(row.Cells) {
				cell = row.Cells[i]
			}
			fmt.Fprintf(w, "  %-*s", cellWidth, cell)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "cells    writable = a config can be written from that source")
	fmt.Fprintln(w, "         no compatible auth = the source cannot serve this harness")
	fmt.Fprintln(w, "         not installed = no config directory or executable found")
	fmt.Fprintln(w, "         local (protocol unknown) = a loopback endpoint did not confirm this harness's wire")
	fmt.Fprintln(w)

	if name := firstWritable(rows); name != "" {
		fmt.Fprintf(w, "next     firstturn init --harness %s --verify\n", name)
	} else if len(sources) == 0 {
		fmt.Fprintln(w, "next     export a provider key or start an OpenAI-compatible server on 127.0.0.1:11434 or 127.0.0.1:8000")
	} else {
		fmt.Fprintln(w, "next     install a harness, or point a source with a compatible protocol at it")
	}
}

// firstWritable picks the target to recommend. Only a writable cell qualifies,
// and a local endpoint earns that label only after its wire was confirmed, so an
// unconfirmed source can never drive the recommendation. Sources are ordered
// env-first, which is also the order init prefers when it picks one, so a row
// writable from the earliest source wins; ties keep registry (alphabetical)
// order.
func firstWritable(rows []MatrixRow) string {
	best := ""
	bestSource := -1
	for _, row := range rows {
		for i, cell := range row.Cells {
			if cell != SupportWritable {
				continue
			}
			if bestSource < 0 || i < bestSource {
				best, bestSource = row.Target.Name, i
			}
			break
		}
	}
	return best
}

func yesNo(ok bool) string {
	if ok {
		return "yes"
	}
	return "no"
}

// Receipt renders the turn transcript as the §1 table, or the would-be config
// for a dry run.
func Receipt(w io.Writer, v View) error {
	r := v.Receipt
	fmt.Fprintf(w, "%-8s %s\n", "detect", detectLine(r.Detected))

	note := backupNote(v.Backup)
	if v.Refused != "" {
		fmt.Fprintf(w, "%-8s skipped — %s\n", "write", v.Refused)
		fmt.Fprintf(w, "%-8s %s\n", "result", "not verified — failing layer: "+r.FailureAt)
		return nil
	}
	if v.DryRun != nil {
		note = "  (dry run — nothing written)"
	}
	fmt.Fprintf(w, "%-8s %s  sha256:%s%s\n", "write", r.Target.DisplayPath(), shortHash(r.ConfigHash), note)

	if v.DryRun != nil {
		fmt.Fprintln(w)
		config := displayConfig(v.DryRun)
		if _, err := w.Write(config); err != nil {
			return err
		}
		if len(config) > 0 && config[len(config)-1] != '\n' {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w)
		result := "dry run only — nothing written (credential values masked in this preview)"
		if len(r.Detected) == 0 {
			result = "dry run only — nothing written (no auth source detected, so nothing would change)"
		}
		fmt.Fprintf(w, "%-8s %s\n", "result", result)
		printNote(w, v.Note)
		return nil
	}

	if !v.Verified {
		fmt.Fprintf(w, "%-8s %s\n", "verify", "skipped — config written; run with --verify to prove a tool-call round-trip")
		fmt.Fprintf(w, "%-8s %s\n", "result", "config written; no round-trip measured")
		printNote(w, v.Note)
		return nil
	}

	if r.ToolCallOK {
		fmt.Fprintf(w, "%-8s tool-call round-trip  OK  %d ms  model=%s  tool=%s  args-valid\n",
			"verify", r.LatencyMS, orUnknown(r.Model), r.ToolName)
		fmt.Fprintf(w, "%-8s %s\n", "result", "first turn verified — start your harness and type your prompt")
		printNote(w, v.Note)
		return nil
	}

	fmt.Fprintf(w, "%-8s tool-call round-trip  FAILED  %d ms  layer=%s  model=%s  tool=%s\n",
		"verify", r.LatencyMS, r.FailureAt, orUnknown(r.Model), r.ToolName)
	fmt.Fprintf(w, "%-8s %s\n", "result", "not verified — failing layer: "+r.FailureAt)
	printNote(w, v.Note)
	return nil
}

func printNote(w io.Writer, note string) {
	if note != "" {
		fmt.Fprintf(w, "%-8s %s\n", "note", note)
	}
}

// ReceiptJSON renders the receipt as a single JSON document. The raw secret
// is never included.
func ReceiptJSON(w io.Writer, v View) error {
	r := v.Receipt
	doc := receiptJSON{
		DryRun:     v.DryRun != nil,
		Detected:   make([]sourceJSON, 0, len(r.Detected)),
		Target:     targetJSON{Name: r.Target.Name, ConfigPath: r.Target.DisplayPath(), Format: r.Target.Format},
		ConfigHash: r.ConfigHash,
		Endpoint:   r.Endpoint,
		Model:      r.Model,
		ToolName:   r.ToolName,
		ToolCallOK: r.ToolCallOK,
		FailureAt:  r.FailureAt,
		LatencyMS:  r.LatencyMS,
		Verified:   v.Verified,
		Backup:     v.Backup,
		Refused:    v.Refused,
		Note:       v.Note,
	}
	for _, s := range r.Detected {
		doc.Detected = append(doc.Detected, sourceJSON{Kind: s.Kind, Origin: s.Origin, Redacted: s.Redacted})
	}
	if v.DryRun != nil {
		doc.Config = rawJSON(displayConfig(v.DryRun))
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", out)
	return err
}

type sourceJSON struct {
	Kind     string `json:"kind"`
	Origin   string `json:"origin"`
	Redacted string `json:"redacted"`
}

type targetJSON struct {
	Name       string `json:"name"`
	ConfigPath string `json:"configPath"`
	Format     string `json:"format"`
}

type receiptJSON struct {
	DryRun     bool            `json:"dryRun"`
	Detected   []sourceJSON    `json:"detected"`
	Target     targetJSON      `json:"target"`
	ConfigHash string          `json:"configHash"`
	Endpoint   string          `json:"endpoint"`
	Model      string          `json:"model"`
	ToolName   string          `json:"toolName"`
	ToolCallOK bool            `json:"toolCallOk"`
	FailureAt  string          `json:"failureAt"`
	LatencyMS  int             `json:"latencyMs"`
	Verified   bool            `json:"verified"`
	Backup     string          `json:"backup,omitempty"`
	Refused    string          `json:"refused,omitempty"`
	Note       string          `json:"note,omitempty"`
	Config     json.RawMessage `json:"config,omitempty"`
}

func detectLine(sources []detect.AuthSource) string {
	if len(sources) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(sources))
	for _, s := range sources {
		parts = append(parts, sourceLine(s))
	}
	return strings.Join(parts, "   ")
}

func sourceLine(s detect.AuthSource) string {
	if s.Kind == detect.KindLocal {
		return "local: " + s.Redacted
	}
	return "env: " + s.Origin + " (" + s.Redacted + ")"
}

func kindLabel(kind string) string {
	if kind == detect.KindLocal {
		return "local"
	}
	return "env"
}

func backupNote(backup string) string {
	if backup == "" {
		return ""
	}
	return "  (backup " + backup + ")"
}

func shortHash(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12]
}

func orUnknown(model string) string {
	if model == "" {
		return "(unknown)"
	}
	return model
}

func defaultHarness(targets []TargetInfo) string {
	if len(targets) > 0 {
		return targets[0].Target.Name
	}
	return "claude-code"
}

func rawJSON(b []byte) json.RawMessage {
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	encoded, err := json.Marshal(string(b))
	if err != nil {
		return nil
	}
	return encoded
}

// displayConfig returns the config bytes for a dry-run preview with
// credential-shaped JSON values masked. The file that a real run writes is
// untouched; only this preview is redacted, because it lands in terminals and
// CI logs. Non-JSON documents are returned as-is.
func displayConfig(cfg []byte) []byte {
	var doc any
	if err := json.Unmarshal(cfg, &doc); err != nil {
		return cfg
	}
	maskSecretValues(doc)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return cfg
	}
	return append(out, '\n')
}

func maskSecretValues(node any) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			if text, ok := child.(string); ok && isSecretName(key) {
				value[key] = secret.Redact(text)
				continue
			}
			maskSecretValues(child)
		}
	case []any:
		for _, child := range value {
			maskSecretValues(child)
		}
	}
}

func isSecretName(key string) bool {
	name := strings.ToLower(key)
	for _, fragment := range []string{"api_key", "apikey", "token", "secret", "password"} {
		if strings.Contains(name, fragment) {
			return true
		}
	}
	return false
}
