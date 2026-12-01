**English** | [简体中文](./README.md)

<h1 align="center">FirstTurn</h1>

<p align="center"><b>One command turns an Api Key or local model already on a new machine into config that Deepseek Harness, Claude Code and Codex can read — and proves it with one real tool call.</b></p>

<p align="center">
  <a href="https://github.com/SuperMarioYL/firstturn/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/SuperMarioYL/firstturn/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="Go 1.24" src="https://img.shields.io/badge/Go-1.24-00ADD8">
  <img alt="version 0.1.0" src="https://img.shields.io/badge/version-0.1.0-blue">
  <img alt="platform linux / macOS" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS-4b5563">
  <a href="./LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-green"></a>
</p>

## Why

Installing a coding agent is not the same as making it work. It still needs a provider account, billing, an Api Key, and a config file at a harness-specific path in a harness-specific format. You paste the key, guess a model id, send the first prompt, and get a tool-call error that does not say which layer failed: a bad key, a wrong base URL, an unknown model id, or a tool schema the endpoint does not accept.

| | Manual setup | FirstTurn |
|---|---|---|
| Steps | 8: sign up, add billing, mint a key, find the config, write the base URL, guess the model, launch, debug | 1 command |
| Time | Usually 30–60 minutes | Under 2 minutes |
| Verification | None until the first real task fails | One measured tool call with latency, model and tool name |

FirstTurn does three things: it finds credentials or local endpoints already present, read-only; it writes the harness's own native config while preserving the keys it does not own; then it sends one real `read_file` tool call and records the result as a receipt you can check.

It does not create accounts, mint keys, proxy model traffic, or read a subscription login held by another application. `scan` transmits no credential; `init --verify` sends the credential only to the endpoint it just configured.

## Install

```console
$ go install github.com/SuperMarioYL/firstturn/cmd/firstturn@latest
$ firstturn version
firstturn 0.1.0 (dev)
```

Or build from source:

```console
$ git clone https://github.com/SuperMarioYL/firstturn.git
$ cd firstturn
$ go build -o bin/firstturn ./cmd/firstturn
```

One self-contained binary, no extra runtime, no daemon, no telemetry. Linux and macOS on amd64 and arm64. Building from source needs Go 1.24 or newer. A Homebrew tap and a Gitee mirror are on the roadmap.

## Quickstart

On a fresh machine, look at what is there, then write the config and verify it:

```console
$ firstturn scan
scan     read-only — no files are written

detect
  local  http://127.0.0.1:11434    openai-compatible @ 127.0.0.1:11434

targets
  claude-code  ~/.claude/settings.json  json  manages: ANTHROPIC_API_KEY ANTHROPIC_BASE_URL ANTHROPIC_MODEL
  codex        ~/.codex/config.toml     toml  manages: model model_provider model_providers.<id>.{name,base_url,env_key,wire_api}
  deepseek     $DSH_HOME/settings.yaml  yaml  manages: llm-pi-ai.providers.<id> agent-default-model.provider agent-default-model.model

next     firstturn init --harness claude-code --verify

$ firstturn init --harness claude-code --verify
detect   local: openai-compatible @ 127.0.0.1:11434
write    ~/.claude/settings.json  sha256:206eae002966  (backup settings.json.bak.20261202T053602)
verify   tool-call round-trip  OK  0 ms  model=qwen3-coder-30b  tool=read_file  args-valid
result   first turn verified — start your harness and type your prompt
```

That transcript comes from a machine with only a local model endpoint: `scan` found `127.0.0.1:11434`, and `init` wrote it into the config and completed one real tool call against it. A hosted provider adds network time to the measurement. The model id comes from the model list the endpoint itself publishes; FirstTurn does not invent one.

`--verify` is an explicit switch. Without it, the same command only writes the config and says so:

```console
$ firstturn init --harness claude-code
detect   local: openai-compatible @ 127.0.0.1:11434
write    ~/.claude/settings.json  sha256:206eae002966  (backup settings.json.bak.20261202T053606)
verify   skipped — config written; run with --verify to prove a tool-call round-trip
result   config written; no round-trip measured
```

## Demo

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/demo-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./docs/demo-light.svg">
  <img src="./docs/demo.svg" alt="FirstTurn before and after: eight manual steps with no verification, versus scan and init --harness claude-code --verify, which writes the config and measures one read_file tool call. Without --verify the run stops at verify skipped.">
</picture>

The top panel is the eight-step manual path and the opaque tool-call error it ends with. The bottom panel is the actual run: the detected source, the path and backup that were written, and one measured tool call. The verification line appears only with `--verify`.

## Usage

```console
$ firstturn scan
$ firstturn init --harness <claude-code|codex|deepseek> [--verify] [--dry-run] [--json] [--model ID] [--restore]
$ firstturn matrix
$ firstturn version
```

| Command / flag | What it does |
|---|---|
| `scan` | Read-only list of detected env credentials, loopback endpoints and the config path each harness would write; writes nothing and transmits no credential |
| `init --harness NAME` | Writes the harness-native config; backs up an existing file with a timestamp first |
| `--verify` | After writing, sends one real tool call and records latency, model, tool name and whether the arguments were valid |
| `--dry-run` | Prints the config that would be written, with credential values masked; writes nothing and sends no verification request |
| `--json` | Prints the receipt as one JSON document, easy to collect in CI |
| `--model ID` | Sets the model id; by default the endpoint's advertised model or the provider table's declared default is used |
| `--restore` | Copies the newest timestamped backup back over the config; cannot be combined with `--dry-run` or `--verify` |
| `matrix` | Read-only table of detected credentials × harness support: writable, no compatible auth, not installed, or local protocol unknown |

Exit codes:

| Code | Meaning |
|---|---|
| `0` | Config written; with `--verify`, the tool call also passed |
| `2` | No usable auth source, a refused write, or a failed verification (the receipt names the failing layer) |
| `1` | Usage error: unknown command, missing `--harness`, or mutually exclusive flags |

`matrix` stays conservative about local endpoints: a loopback server is labelled `writable` only after a probe confirms the wire the target harness speaks. A server that implements only the OpenAI protocol is labelled `local (protocol unknown)`, not passed off as Anthropic-capable.

## Configuration

Every harness's path, format and rendering live in one registry; adding a harness does not change detection logic.

| Harness | Config file | Format | Protocol | Accepted sources | What is preserved |
|---|---|---|---|---|---|
| `claude-code` | `~/.claude/settings.json` | JSON | Anthropic Messages | env key, local endpoint | `permissions`, `additionalDirectories`, `hooks`, `enabledPlugins`, `effortLevel` and every unknown top-level key |
| `codex` | `~/.codex/config.toml` | TOML | OpenAI chat completions | env key, local endpoint | `[mcp_servers.*]`, `[projects.*]`, `[features]`, context-window settings and other unrelated tables |
| `deepseek` | `~/.dsh/settings.yaml` or `$DSH_HOME/settings.yaml` | YAML | Anthropic Messages | env key only | Other pi-ai providers, user-edited `displayName` and `models[]` limits, onboarding state |

Writes touch only the keys FirstTurn manages, and all three config files are written `0600`. Secret handling differs by harness: `claude-code`'s native format has no env-reference field, so the key value goes into its `env` block; `codex` writes `model_providers.<id>.env_key` and `deepseek` writes `apiKeyEnv` — both store only the variable name, never copy the secret, and the harness resolves it at launch. If `.credentials.yaml` has no matching ref, the receipt tells you to export it where DSH starts.

**Backup and restore.** Before writing, an existing config is copied to `<file>.bak.<YYYYMMDDTHHMMSS>` in the same directory. To undo the most recent write:

```console
$ firstturn init --harness claude-code --restore
restore  /home/you/.claude/settings.json  (newest backup copied back)
```

**Boundaries.** Verification covers one minimal tool call, not long sessions, streaming output or domain-specific tools. It proves that the config, endpoint, model id and tool schema can complete one round-trip together; it is not a full functional test. A local endpoint must implement the protocol the target harness speaks; an OpenAI-only server cannot serve `claude-code`, and FirstTurn reports that at the `endpoint` layer instead of faking success.

## Pricing

The v0.1 command-line tool is open source under MIT. The paid product for teams is the **Team Pack**, shipping in v0.2 on the same config writer, not in v0.1:

- **Who buys it:** DevEx and platform teams building agent base images for 20–200 person organisations, for whom "works on my laptop" is the bug.
- **What they buy:** `firstturn pack` emits a pinned, checksummed config bundle plus a compatibility manifest per harness version, reproducible in CI.
- **Price:** ¥99 per seat per month in China, five-seat minimum, annual prepay (about ¥5,940 per year); $19 per seat per month overseas, same minimum.
- **First teams:** the first three teams get 10 free seats for 90 days in exchange for a publishable case study.
- **Licensing:** an offline signed licence, with no online check and no phone-home, because a CI image cannot depend on an external service.

The CLI does not become a trial that needs online activation; what you pay for is determinism, version pinning and the compatibility manifest. If you want to put this flow into an image, open an issue with `Team Pack` in the title and describe your team size, target harness and base image.

## Roadmap

- **v0.1 (current):** `scan`, `init --harness claude-code|codex|deepseek`, `--verify`, `matrix`, `--dry-run`, `--restore`, failure-layer classification, redaction audit.
- **v0.2:** `firstturn pack`, a compatibility manifest published per harness version, offline signed licences.
- **Later:** more harnesses behind the same registry; a Homebrew tap and a Gitee mirror; turning `matrix` output into a continuously updated compatibility table.
- **Not planned:** reading a subscription login held by another application (deferred until the terms are clear), account creation, billing, key minting, proxying or gateways, a web UI, telemetry.

## License

[MIT](./LICENSE)

<p align="center"><sub><a href="./LICENSE">MIT</a> © 2026 SuperMarioYL</sub></p>
