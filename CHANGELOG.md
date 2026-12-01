# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-02

First public release. One binary, no daemon, no telemetry.

### m1 — verified first turn

- `firstturn scan` reports every env credential and loopback endpoint it can
  see, plus the harness config paths it would touch; it writes nothing.
- `firstturn init --harness claude-code --verify` detects an env key or a local
  endpoint, merges the native `~/.claude/settings.json` without dropping unknown
  keys, writes a timestamped backup, and proves one `read_file` tool-call
  round-trip in the Anthropic Messages wire.
- Model ids come from the endpoint's own model list, never from a guess.
- Exit codes: `0` verified/written, `2` refused or failed verification, `1` usage.

### m2 — harness coverage

- `firstturn init --harness codex` writes `~/.codex/config.toml`, including the
  nested `model_provider` + `[model_providers.<id>]` pair, and preserves MCP
  servers, projects and other unrelated tables.
- `firstturn init --harness deepseek` writes `~/.dsh/settings.yaml` (or
  `$DSH_HOME/settings.yaml`) with a coherent `agent-default-model` and a
  `models[]` entry; credentials are referenced through `apiKeyEnv`, never copied.
- `firstturn matrix` prints detected auth × harness support, so writable
  targets and missing sources are visible before anything is written.

### m3 — named failure layer

- Failures are classified as `auth`, `config`, `endpoint`, `model` or
  `tool-schema` instead of surfacing an opaque tool-call error.
- `--dry-run` prints the config that would be written, with credential values
  masked; `--restore` copies the newest timestamped backup back.
- All printed credentials pass through one redactor; the receipt never contains
  a raw secret.
- Static terminal demo (`docs/demo.svg`) of the before/after transcript.

### Notes

- Reads only what is already on the machine. No account creation, key minting,
  proxy routing, telemetry, or model download.
- Reading a subscription login held by another application is out of scope.
