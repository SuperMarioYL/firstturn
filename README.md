[English](./README.en.md) | **简体中文**

<h1 align="center">FirstTurn</h1>

<p align="center"><b>一条命令，把新机器上已有的 Api Key 或本地模型写成 Deepseek Harness、Claude Code、Codex 能直接读取的配置，并用一次真实工具调用证明它能跑通。</b></p>

<p align="center">
  <a href="https://github.com/SuperMarioYL/firstturn/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/SuperMarioYL/firstturn/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="Go 1.24" src="https://img.shields.io/badge/Go-1.24-00ADD8">
  <img alt="版本 0.1.0" src="https://img.shields.io/badge/version-0.1.0-blue">
  <img alt="平台 linux / macOS" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS-4b5563">
  <a href="./LICENSE"><img alt="MIT" src="https://img.shields.io/badge/license-MIT-green"></a>
</p>

## 为什么需要它

装好一个编码智能体，离“能用”还有一段距离。它需要 provider 账号、计费方式、一个 Api Key，以及一个放在特定路径、特定格式里的配置文件。你复制 key、猜模型 id、发出第一条 prompt，然后得到一个不说明哪一层失败的 tool-call 错误：可能是 key 不对，可能是 base URL 写错，可能是模型 id 不存在，也可能是工具 schema 与端点不兼容。

| | 手工接入 | FirstTurn |
|---|---|---|
| 步骤 | 8 步：注册、计费、建 key、找配置、写 base URL、猜模型、启动、排错 | 1 条命令 |
| 时间 | 通常 30–60 分钟 | 2 分钟以内 |
| 验证 | 无，直到第一次真实任务失败 | 1 次实测工具调用，带延迟、模型与工具名 |

FirstTurn 做三件事：只读地发现机器上已有的凭据或本地端点；把配置写进 harness 自己的原生文件，并保留你不归它管的键；再发一次真实的 `read_file` 工具调用，把结果记录成一条可核对的回执。

它不创建账号、不生成 key、不代理模型流量，也不读取其他应用持有的订阅登录。`scan` 不发送任何凭据；`init --verify` 只把凭据发往它刚刚配置的那个端点。

## 安装

```console
$ go install github.com/SuperMarioYL/firstturn/cmd/firstturn@latest
$ firstturn version
firstturn 0.1.0 (dev)
```

也可以从源码构建：

```console
$ git clone https://github.com/SuperMarioYL/firstturn.git
$ cd firstturn
$ go build -o bin/firstturn ./cmd/firstturn
```

单个二进制，不依赖额外运行时，无守护进程，无遥测。支持 Linux 与 macOS（amd64 / arm64）。从源码构建需要 Go 1.24 或更高版本。Homebrew tap 与 Gitee 镜像在路线图中。

## 快速开始

在一条全新的机器上，先看它发现了什么，再让 FirstTurn 写入配置并验证：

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

上面的记录来自一台只有本地模型端点的机器：`scan` 找到了 `127.0.0.1:11434`，`init` 把该端点写进配置，并用它完成了一次真实的工具调用。接入云端 provider 时，延迟会包含网络往返。模型 id 来自端点自己公布的模型列表，FirstTurn 不会凭空猜一个。

`--verify` 是显式开关。不加它时，同样的命令只会写配置，并明确停下来：

```console
$ firstturn init --harness claude-code
detect   local: openai-compatible @ 127.0.0.1:11434
write    ~/.claude/settings.json  sha256:206eae002966  (backup settings.json.bak.20261202T053606)
verify   skipped — config written; run with --verify to prove a tool-call round-trip
result   config written; no round-trip measured
```

## 演示

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="./docs/demo-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="./docs/demo-light.svg">
  <img src="./docs/demo.svg" alt="FirstTurn 前后对比：手工接入需要 8 步且没有验证；FirstTurn 用 scan 与 init --harness claude-code --verify 完成配置并测量一次 read_file 工具调用。不加 --verify 时运行停在 verify skipped。">
</picture>

上半部分是手工接入的 8 个步骤和最终那个不说明失败层的 tool-call 错误。下半部分是实际运行记录：发现来源、实际写入的路径与备份、一次测得的工具调用。注意验证行只在 `--verify` 下出现。

## 用法

```console
$ firstturn scan
$ firstturn init --harness <claude-code|codex|deepseek> [--verify] [--dry-run] [--json] [--model ID] [--restore]
$ firstturn matrix
$ firstturn version
```

| 命令 / 参数 | 作用 |
|---|---|
| `scan` | 只读列出检测到的环境变量凭据、回环端点和每个 harness 会写入的配置路径；不写文件，不发送凭据 |
| `init --harness NAME` | 写入指定 harness 的原生配置；写入前为已有文件生成时间戳备份 |
| `--verify` | 写完后再发一次真实工具调用，记录延迟、模型、工具名与参数是否合法 |
| `--dry-run` | 只打印将要写入的配置，凭据值会被遮罩；不写文件，也不发送验证请求 |
| `--json` | 把回执输出为单个 JSON 文档，便于 CI 收集 |
| `--model ID` | 指定模型 id；默认使用端点公布的模型，或 provider 表中已声明的默认值 |
| `--restore` | 把最新的时间戳备份复制回配置文件；不能与 `--dry-run` / `--verify` 同时使用 |
| `matrix` | 只读打印“检测到的凭据 × harness 支持”表格，区分可写、无兼容凭据、未安装与本地协议未知 |

退出码：

| 退出码 | 含义 |
|---|---|
| `0` | 配置已写入；若加 `--verify`，工具调用已通过 |
| `2` | 没有可用的凭据来源、拒绝写入，或验证失败（回执里会给出失败层） |
| `1` | 用法错误：未知命令、缺少 `--harness`、互斥参数同时出现 |

`matrix` 对本地端点保持谨慎：只有端点在探测中确认了目标 harness 使用的协议，才会标为 `writable`；仅实现 OpenAI 协议的本地服务会标为 `local (protocol unknown)`，而不是被冒充成支持 Anthropic 协议。

## 配置

FirstTurn 把每个 harness 的路径、格式和写法都放在同一个注册表里，新增一个 harness 不需要改检测逻辑。

| Harness | 配置文件 | 格式 | 协议 | 可用来源 | 保留的内容 |
|---|---|---|---|---|---|
| `claude-code` | `~/.claude/settings.json` | JSON | Anthropic Messages | 环境变量、本地端点 | `permissions`、`additionalDirectories`、`hooks`、`enabledPlugins`、`effortLevel` 及所有未知顶层键 |
| `codex` | `~/.codex/config.toml` | TOML | OpenAI chat completions | 环境变量、本地端点 | `[mcp_servers.*]`、`[projects.*]`、`[features]`、上下文窗口等无关配置 |
| `deepseek` | `~/.dsh/settings.yaml` 或 `$DSH_HOME/settings.yaml` | YAML | Anthropic Messages | 仅环境变量 | 其他 pi-ai provider、用户改过的 `displayName` 与 `models[]` 限额、引导状态 |

写配置时只改自己管理的键，其余内容原样保留，三个配置文件都以 `0600` 权限写入。密钥的处理方式不同：`claude-code` 的原生格式没有环境变量引用字段，key 值会写入它的 `env` 块；`codex` 写 `model_providers.<id>.env_key`，`deepseek` 写 `apiKeyEnv`，这两者只写变量名、从不复制密钥，由 harness 启动时解析。若 `.credentials.yaml` 中没有对应引用，回执会提示你在 DSH 启动的环境中导出它。

**备份与恢复。** 写入前，已有配置会被复制为同目录下的 `<文件名>.bak.<YYYYMMDDTHHMMSS>`。想撤销最近一次写入，执行：

```console
$ firstturn init --harness claude-code --restore
restore  /Users/you/.claude/settings.json  (newest backup copied back)
```

**边界。** 验证覆盖一次最小的工具调用，不覆盖长会话、流式输出或具体业务工具。它证明的是“配置、端点、模型 id 和工具 schema 能协同完成一次往返”，不是完整功能测试。本地端点必须实现目标 harness 所需的协议；只实现 OpenAI 协议的端点不能用于 `claude-code`，FirstTurn 会在 `endpoint` 层报告失败，而不是伪造成功。

## 付费

v0.1 的命令行工具以 MIT 协议开源。面向团队的付费产品是 **Team Pack**，将于 v0.2 在同一个配置写入器上发布，而不是在 v0.1 里：

- **卖给谁：** 为 20–200 人团队构建智能体基础镜像的 DevEx / 平台工程团队。对他们来说，“在我机器上能跑”本身就是 bug。
- **买什么：** `firstturn pack` 输出一份锁定版本、带校验和的配置包，以及按 harness 版本号管理的兼容性清单，可在 CI 中复现。
- **价格：** 人民币 ¥99 / 席位 / 月，5 席起，按年预付（约 ¥5,940 / 年）；海外 $19 / 席位 / 月，同样 5 席起。
- **首批团队：** 前三个团队可获 10 个免费席位、90 天使用期，条件是提供一份可公开的案例。
- **许可方式：** 离线签名许可证，不联网校验、不 phone-home，因为 CI 镜像里不能依赖外部服务。

CLI 本身不会因为 Team Pack 而变成需要联网激活的试用版；付费买的是确定性、版本锁定与兼容性清单。如果你想先把这套流程接进镜像，请在仓库开一个标题含 `Team Pack` 的 issue，说明团队规模、目标 harness 与基础镜像类型。

## 路线图

- **v0.1（当前）**：`scan`、`init --harness claude-code|codex|deepseek`、`--verify`、`matrix`、`--dry-run`、`--restore`、失败层分类、脱敏审计。
- **v0.2**：`firstturn pack`、按 harness 版本发布的兼容性清单、离线签名许可证。
- **之后**：更多 harness 接入同一注册表；Homebrew tap 与 Gitee 镜像；把 `matrix` 的结果整理成可持续更新的兼容性表。
- **暂不计划**：读取其他应用持有的订阅登录（条款明确前不做）、账号创建、计费、key 生成、代理或网关、Web UI、遥测。

## 许可证

[MIT](./LICENSE)

<p align="center"><sub><a href="./LICENSE">MIT</a> © 2026 SuperMarioYL</sub></p>
