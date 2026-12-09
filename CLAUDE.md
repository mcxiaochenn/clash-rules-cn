# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## 铁律

1. **必须使用中文** — 所有交流、回复、解释一律使用中文，代码注释也优先中文
2. **默认只 commit，绝对不要 push** — 完成修改后执行 `git commit` 即可，用户审查后决定是否推送。只有用户明确说了「推送」或「push」时才执行 `git push`
3. **不确定就问，不要猜** — 任何不确定的事情都要先问用户，不要自作主张

## Git 规范

- 使用 **Conventional Commits** 格式：`feat: 新增 xxx`、`fix: 修复 xxx`、`docs: 更新 xxx`
- 常用类型：`feat`（新功能）、`fix`（修复）、`docs`（文档）、`refactor`（重构）、`chore`（构建/工具变动）、`ci`（CI 配置）
- 构建产物（`rules/`、`geoip/`）不提交到 main 分支，通过 CI 推送到 `rules` 分支
- `.gitignore` 中 `/builder` 使用前缀 `/` 避免误匹配 `cmd/builder/` 目录

## Project Overview

Clash proxy rule aggregation system. Fetches routing rules from multiple upstream sources, parses/merges/deduplicates them, and outputs YAML rule-provider files for mihomo. A GitHub Actions CI workflow runs on push to main (ignoring .md/.gitignore/LICENSE files), daily schedule, and manual trigger. It builds rules, pushes artifacts to the `rules` branch, and creates a GitHub Release with auto-generated release notes from commit history.

## Commands

```bash
go build -o builder.exe ./cmd/builder   # Build the binary (Windows)
go build -o builder ./cmd/builder       # Build the binary (Linux/macOS)
go run ./cmd/builder                     # Run directly
go mod tidy                              # Generate go.sum after dependency changes
go test ./...                            # Run all tests
go test ./internal/parser/...            # Run tests for a single package
```

The compiled binary is `builder` (or `builder.exe` on Windows), output to project root.

**依赖：** 仅一个外部依赖 `gopkg.in/yaml.v3 v3.0.1`，Go 版本 1.22。已有 Loon 语法、IPv6、合并、Clash 字节兼容、固定模板及发布产物检查测试。

**分支策略：** `main` 分支存放源码，`rules` 分支存放构建产物（`.yaml` + `.list` + `.mmdb` + `loon/`），CI 在 main 构建后将产物 force push 到 rules 分支并打 `rules-<timestamp>` tag 创建 Release。

## Architecture

Data flows through a linear pipeline:

```
sources.yaml config
    → Fetcher (concurrent HTTP, 3x retry)
    → Parser (one of 8 format-specific parsers)
    → Merger (aggregate by output rule, filter by behavior, deduplicate, sort)
    → Writer (format as YAML rule-provider, bufio streaming)
```

**Entry point:** `cmd/builder/main.go` — orchestrates the pipeline.

**Shared type:** `internal/types/types.go` defines `Entry{Type, Payload}` where Type is one of: `DOMAIN`, `DOMAIN-SUFFIX`, `DOMAIN-KEYWORD`, `IP-CIDR`, `IP-CIDR6`.

### Internal packages

| Package | Responsibility |
|---------|---------------|
| `config` | Load and validate `sources.yaml` |
| `fetcher` | Concurrent HTTP downloads with retry logic |
| `parser` | 8 parsers (see below) |
| `merger` | Aggregate entries by output rule, filter by behavior (`domain`/`ipcidr`/`classical`), deduplicate, sort, apply `exclude` 上游纠错 |
| `writer` | Write YAML rule-provider files with `bufio.Writer` streaming |
| `types` | Shared `Entry` struct |

### Parser types and their output

| Parser | Input format | Entry.Type produced | Notes |
|--------|-------------|-------------------|-------|
| `cidr` | One CIDR per line | `IP-CIDR` / `IP-CIDR6` | |
| `dnsmasq` | `server=/domain/ip` | `DOMAIN-SUFFIX` | |
| `domain-list` | One domain per line | `DOMAIN-SUFFIX` | |
| `gfwlist` | Base64-encoded ABP rules | `DOMAIN-SUFFIX` | |
| `v2fly-dlc` | `domain:/full:/keyword:` + direct domains | `DOMAIN-SUFFIX` / `DOMAIN` / `DOMAIN-KEYWORD` | Supports `include:` recursive parsing with concurrent downloads and global cache. Strips `@cn`/`@geoip` suffixes from payloads. |
| `classical` | `TYPE,payload` format | preserved as-is | |
| `loyalsoldier` | YAML `payload:` list | auto-detected: `DOMAIN-SUFFIX` / `IP-CIDR` / `IP-CIDR6` | Handles `+.domain` format |
| `static` | Inline entries from config | auto-detected | |

### Writer formatting rules

- `behavior: domain` → DOMAIN-SUFFIX outputs `.domain`, DOMAIN outputs `domain`, DOMAIN-KEYWORD is **skipped** (incompatible)
- `behavior: ipcidr` → outputs CIDR string directly
- `behavior: classical` → outputs `TYPE,payload`
- `.list`（`WriteClashList`）→ 输出 `TYPE,payload` 行，供 classical 消费；只保留 DOMAIN / DOMAIN-SUFFIX / DOMAIN-KEYWORD / IP-CIDR / IP-CIDR6，`PROCESS-NAME`/`USER-AGENT` 必须剔除，否则 mihomo 逐条解析失败后静默得到空规则集

## Configuration

`sources.yaml` defines three sections:
- **`upstream`**: source name → URL, parser type, optional inline entries
- **`output`**: rule name → filename, description, behavior type, list of source names, optional `exclude` 上游纠错清单
- **`geoip`**: 国家库来自 `Loyalsoldier/geoip`，IP→ASN 库来自 `P3TERX/GeoLite.mmdb`

### exclude 上游纠错

`output.<rule>.exclude` 剔除上游误分类的条目（只做减法，无优先级/覆盖语义），匹配语义同 `DOMAIN-SUFFIX`：条目与 payload 相等，或 payload 以 `.条目` 结尾；写 `.example.com` / `example.com` 均可。实现见 `internal/merger.ApplyExclude`，在 `cmd/builder/main.go` 的三处合并调用点（Clash YAML、逐规则 Loon、Loon 组合输出）统一应用。

注意：`alt1-mtalk.google.com` 不是 `mtalk.google.com` 的子域（差 `alt1-` 前缀），要剔除必须显式列出。只匹配域名类条目（`DOMAIN`/`DOMAIN-SUFFIX`/`DOMAIN-KEYWORD`），`IP-CIDR`、`PROCESS-NAME` 等原样保留。当前生效清单见 `sources.yaml` 各输出规则下的 `exclude` 段，每条都注明误判原因与来源上游。

## Output

13 YAML rule files in `rules/` (10 domain-type, 3 IP-CIDR-type)，同时为每个输出生成一份同名 classical 文本规则集 `rules/<base>.list`（供 MiSub/SubConverter 等按 classical 消费），外加 GeoIP MMDB/ASN 文件在 `geoip/`。规则发布到 `rules` 分支，通过以下地址访问：
- `https://raw.githubusercontent.com/mcxiaochenn/clash-rules-cn/rules/{filename}`
- `https://cdn.jsdelivr.net/gh/mcxiaochenn/clash-rules-cn@rules/{filename}`

## Design Notes

- `v2fly/domain-list-community` `include:` directives ARE recursively resolved (concurrent downloads, global cache across parsers)
- `LoyalsoldierParser` auto-detects CIDR vs domain entries; handles `+.domain` format
- DOMAIN-KEYWORD entries are dropped when writing `behavior: domain` output
- GeoIP files use MMDB+ASN format only (no legacy .dat)
- License: AGPL v3
- Primary design document is `记录.md` (Chinese) — consult it for upstream source details and original design rationale. Note: some details in that document are outdated (e.g., it says include is not recursively resolved, but the code does); trust the actual code over the design doc for implementation details.


## Loon 输出约定

- 13 个既有 YAML 原样兼容；新增 18 个原生规则位于 `rules/loon/`，发布分支路径为 `loon/`。
- `sources.yaml` 的 `loon_output` 仅用于五个 Loon 组合输出，复用 OutputRule，使用 classical 行为。
- Loon 写出前恢复 applications 进程规则并清理域名行内注释，保留关键词和 IPv6 类型；Clash 用兼容路径保持旧输出字节。
- 固定可莉模板在 `templates/loon/`，替换六项分流及两项数据库 URL，并将配置中的 GitHub 资源统一转换为 cdn.jsdelivr.net；不能修改其他配置或自动追随上游；独立 CC BY-NC-SA 4.0 许可。
- `go run ./cmd/check` 校验发布产物；CI 暂存后发布根目录 YAML/`.list`/MMDB 和 `loon/`，Release 同步附带新文件。
- 测试通过不等于真机验收；首次发布后需核验 Raw 地址和 Release 内容。
