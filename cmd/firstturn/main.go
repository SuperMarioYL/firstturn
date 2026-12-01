// Command firstturn writes a harness-native config for credentials already on
// the machine and proves the result with one real tool-call round-trip.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/SuperMarioYL/firstturn/internal/detect"
	"github.com/SuperMarioYL/firstturn/internal/harness"
	"github.com/SuperMarioYL/firstturn/internal/report"
	"github.com/SuperMarioYL/firstturn/internal/verify"
)

// version and commit describe the build. They match the repo-root VERSION file
// by default and are overridden at release time with
// -ldflags "-X main.version=<tag> -X main.commit=<sha>"; a source checkout
// reports the dev commit marker.
var (
	version = "0.1.0"
	commit  = "dev"
)

// exitError carries the process exit code for a runtime failure: 2 for
// verification or config failure, 1 for usage.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func main() {
	root := newRootCmd()
	root.SilenceErrors = true

	code := 0
	if err := root.ExecuteContext(context.Background()); err != nil {
		code = 1
		var ee *exitError
		if errors.As(err, &ee) {
			code = ee.code
		}
		fmt.Fprintln(os.Stderr, "firstturn: "+err.Error())
	}
	os.Exit(code)
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "firstturn",
		Short: "Configure a coding agent and prove one tool-call round-trip",
		Long: "firstturn finds an API key or a local model endpoint already on this machine,\n" +
			"writes the config a coding harness reads, and verifies the result with one\n" +
			"real tool call. It never mints a credential and never routes model traffic.",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.AddCommand(newScanCmd(), newInitCmd(), newMatrixCmd(), newVersionCmd())
	return root
}

func newScanCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "scan",
		Short: "Report detected auth sources and harness config targets (read-only)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			sources := detect.Detect(ctx)
			targets := make([]report.TargetInfo, 0, len(harness.Names()))
			for _, name := range harness.Names() {
				writer, ok := harness.Lookup(name)
				if !ok {
					continue
				}
				targets = append(targets, report.TargetInfo{Target: writer.Target(), AuthKeys: writer.AuthKeys()})
			}
			report.Scan(cmd.OutOrStdout(), sources, targets)
			if len(sources) == 0 {
				return &exitError{code: 2, err: errors.New("no auth source detected")}
			}
			return nil
		},
	}
}

func newInitCmd() *cobra.Command {
	var (
		harnessName string
		verifyTurn  bool
		dryRun      bool
		asJSON      bool
		model       string
		restore     bool
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a harness config and optionally verify a tool-call round-trip",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			return runInit(cmd, harnessName, verifyTurn, dryRun, asJSON, model, restore)
		},
	}
	cmd.Flags().StringVar(&harnessName, "harness", "", fmt.Sprintf("harness to configure (%s)", strings.Join(harness.Names(), ", ")))
	cmd.Flags().BoolVar(&verifyTurn, "verify", false, "send one tool-call round-trip after writing")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the config without writing anything")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the receipt as JSON")
	cmd.Flags().StringVar(&model, "model", "", "model id to configure (default: the model the endpoint advertises)")
	cmd.Flags().BoolVar(&restore, "restore", false, "copy the newest timestamped backup back over the config")
	_ = cmd.MarkFlagRequired("harness")
	return cmd
}

func runInit(cmd *cobra.Command, name string, doVerify, dryRun, asJSON bool, model string, restore bool) error {
	if restore {
		if dryRun || doVerify {
			return &exitError{code: 1, err: errors.New("--restore cannot be combined with --dry-run or --verify")}
		}
		restored, err := harness.RestoreLatest(name)
		if err != nil {
			return &exitError{code: 2, err: err}
		}
		fmt.Fprintf(cmd.OutOrStdout(), "restore  %s  (newest backup copied back)\n", restored)
		return nil
	}

	if dryRun && doVerify {
		return &exitError{code: 1, err: errors.New("--dry-run and --verify cannot be combined")}
	}

	writer, ok := harness.Lookup(name)
	if !ok {
		return &exitError{code: 2, err: fmt.Errorf(
			"harness %q is not supported in this build (supported: %s)",
			name, strings.Join(harness.Names(), ", "))}
	}
	target := writer.Target()
	proto := writer.Protocol()
	ctx := cmd.Context()

	sources := detect.Detect(ctx)
	src, found := pickSource(sources, proto)
	if !found && !dryRun {
		return &exitError{code: 2, err: errors.New(
			"no auth source detected: set ANTHROPIC_API_KEY, OPENAI_API_KEY, DEEPSEEK_API_KEY, " +
				"MOONSHOT_API_KEY or KIMI_API_KEY, or start an OpenAI-compatible server on " +
				"127.0.0.1:11434 or 127.0.0.1:8000")}
	}

	// Resolve the endpoint and confirm the harness accepts this kind of source.
	// If either check fails the config is not touched: writing it would produce
	// a file the harness cannot use, and any later check would be verifying a
	// wire the harness never sends.
	base := ""
	apiKey := src.Value
	if found {
		resolved, err := resolveBase(writer, src)
		if err != nil {
			v := report.View{
				Receipt: verify.Receipt{
					Detected:  sources,
					Target:    target,
					Model:     model,
					FailureAt: verify.FailConfig,
				},
				Refused: err.Error(),
			}
			if emitErr := emit(cmd, v, asJSON); emitErr != nil {
				return emitErr
			}
			return &exitError{code: 2, err: fmt.Errorf(
				"refusing to write %s config (layer=%s): %w", target.Name, verify.FailConfig, err)}
		}
		base = resolved
	}

	if model == "" && found {
		model = detect.AdvertisedModel(ctx, base, proto, apiKey)
	}

	cfg, err := writer.Render(src, base, model)
	if err != nil {
		layer := verify.FailConfig
		if errors.Is(err, harness.ErrNoModel) {
			layer = verify.FailModel
		}
		v := report.View{
			Receipt: verify.Receipt{
				Detected:  sources,
				Target:    target,
				Model:     model,
				FailureAt: layer,
			},
			Refused: err.Error(),
		}
		if emitErr := emit(cmd, v, asJSON); emitErr != nil {
			return emitErr
		}
		return &exitError{code: 2, err: fmt.Errorf(
			"refusing to write %s config (layer=%s): %w", target.Name, layer, err)}
	}

	v := report.View{Receipt: verify.Receipt{
		Detected:   sources,
		Target:     target,
		ConfigHash: hashBytes(cfg),
		Endpoint:   base,
		Model:      model,
	}}
	if found {
		if np, ok := writer.(interface {
			CredentialNote(detect.AuthSource) string
		}); ok {
			v.Note = np.CredentialNote(src)
		}
	}

	if dryRun {
		v.DryRun = cfg
		return emit(cmd, v, asJSON)
	}

	backup, err := writeConfig(target, cfg)
	if err != nil {
		return &exitError{code: 2, err: err}
	}
	v.Backup = backup

	if !doVerify {
		v.Receipt.ToolName = ""
		return emit(cmd, v, asJSON)
	}

	// Verify over the same protocol and the same base that were written, so a
	// success means the harness's own call would succeed.
	receipt := verify.RoundTrip(ctx, proto, base, apiKey, model)
	receipt.Detected = sources
	receipt.Target = target
	receipt.ConfigHash = v.Receipt.ConfigHash
	v.Receipt = receipt
	v.Verified = true

	if err := emit(cmd, v, asJSON); err != nil {
		return err
	}
	if !receipt.ToolCallOK {
		return &exitError{code: 2, err: fmt.Errorf("tool-call round-trip failed at %s", receipt.FailureAt)}
	}
	return nil
}

// resolveBase returns the endpoint src implies for the writer's protocol and
// refuses when the harness does not accept that kind of source. Detection,
// rendering and verification all go through this one decision.
func resolveBase(w harness.Writer, src detect.AuthSource) (string, error) {
	if err := w.Accepts(src); err != nil {
		return "", err
	}
	return detect.BaseFor(src, w.Protocol())
}

func newMatrixCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "matrix",
		Short: "Show detected auth sources × harness support (read-only)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			sources := detect.Detect(ctx)
			rows := make([]report.MatrixRow, 0, len(harness.Names()))
			for _, name := range harness.Names() {
				writer, ok := harness.Lookup(name)
				if !ok {
					continue
				}
				target := writer.Target()
				installed := target.Installed()
				cells := make([]string, len(sources))
				for i, src := range sources {
					switch {
					case !installed:
						cells[i] = report.SupportNotInstalled
					case configureBlock(writer, src) != nil:
						cells[i] = report.SupportNoAuth
					case src.Kind == detect.KindLocal && !detect.LocalServesWire(ctx, src.Origin, writer.Protocol()):
						// An OpenAI-compatible endpoint is not evidence that a
						// harness speaking another wire can be configured: the
						// written config would fail at the endpoint layer.
						cells[i] = report.SupportProtocolUnknown
					default:
						cells[i] = report.SupportWritable
					}
				}
				rows = append(rows, report.MatrixRow{Target: target, Installed: installed, Cells: cells})
			}
			report.Matrix(cmd.OutOrStdout(), sources, rows)
			if len(sources) == 0 {
				return &exitError{code: 2, err: errors.New("no auth source detected")}
			}
			return nil
		},
	}
}

// configureBlock is resolveBase without needing the base value, used by matrix
// to label a source × harness cell exactly as init would decide it.
func configureBlock(w harness.Writer, src detect.AuthSource) error {
	_, err := resolveBase(w, src)
	return err
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fmt.Fprintf(cmd.OutOrStdout(), "firstturn %s (%s)\n", version, commit)
			return nil
		},
	}
}

// pickSource prefers an env credential and falls back to a local endpoint. A
// source that can serve proto wins over one that cannot, so an unusable key
// sitting next to a usable one does not abort the run; the first unusable env
// key is kept as a fallback so the caller can name why it refused.
func pickSource(sources []detect.AuthSource, proto detect.Protocol) (detect.AuthSource, bool) {
	var fallback, local *detect.AuthSource
	for i := range sources {
		switch sources[i].Kind {
		case detect.KindEnv:
			if _, err := detect.BaseFor(sources[i], proto); err == nil {
				return sources[i], true
			}
			if fallback == nil {
				fallback = &sources[i]
			}
		case detect.KindLocal:
			if local == nil {
				local = &sources[i]
			}
		}
	}
	if local != nil {
		return *local, true
	}
	if fallback != nil {
		return *fallback, true
	}
	return detect.AuthSource{}, false
}

// writeConfig backs up an existing file, then writes the rendered config. The
// file holds a credential, so it is always chmod 0600; the backup keeps the
// original mode because it is the user's untouched file.
func writeConfig(target harness.Target, cfg []byte) (string, error) {
	path, err := target.ResolvePath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), target.ConfigDirMode()); err != nil {
		return "", fmt.Errorf("create config directory: %w", err)
	}

	backup := ""
	existing, readErr := os.ReadFile(path)
	switch {
	case readErr == nil:
		mode := os.FileMode(0o600)
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
		backupPath := unusedBackupPath(path)
		if err := os.WriteFile(backupPath, existing, mode); err != nil {
			return "", fmt.Errorf("write backup: %w", err)
		}
		backup = filepath.Base(backupPath)
	case !errors.Is(readErr, os.ErrNotExist):
		return "", fmt.Errorf("read existing %s: %w", target.ConfigPath, readErr)
	}

	if err := os.WriteFile(path, cfg, 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", target.ConfigPath, err)
	}
	// WriteFile only applies the mode when it creates the file; an existing
	// file keeps its old mode, so a credential written into a world-readable
	// settings.json would stay world-readable.
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("set mode on %s: %w", target.ConfigPath, err)
	}
	return backup, nil
}

// unusedBackupPath returns a timestamped path next to path that does not exist
// yet, so a second run in the same second cannot overwrite the first run's
// backup of the pre-change file.
func unusedBackupPath(path string) string {
	name := filepath.Base(path) + ".bak." + time.Now().Format("20060102T150405")
	backupPath := filepath.Join(filepath.Dir(path), name)
	if _, err := os.Stat(backupPath); err == nil {
		name = filepath.Base(path) + ".bak." + time.Now().Format("20060102T150405.000")
		backupPath = filepath.Join(filepath.Dir(path), name)
	}
	return backupPath
}

func emit(cmd *cobra.Command, v report.View, asJSON bool) error {
	if asJSON {
		return report.ReceiptJSON(cmd.OutOrStdout(), v)
	}
	return report.Receipt(cmd.OutOrStdout(), v)
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
