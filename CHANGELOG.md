# 变更记录

## 2026-11-21

- 新增 13 个 classical 文本规则集 `rules/<base>.list`（与 YAML 同名），供 MiSub、SubConverter 等按 classical 消费的下游使用；内容复用 Loon 的转换结果，保留 `DOMAIN-KEYWORD`、剔除 `PROCESS-NAME`/`USER-AGENT`。
- 发布流程同步带上 `.list`：CI 暂存、`rules` 分支提交与 Release 资产均包含；`cmd/check` 增加文本规则集的非空、逐行合法与去重校验。
- `ai-domain` 补充 Gemini Code Assist、Vertex AI、Mistral 域名（`cloudaicompanion.googleapis.com`、`aiplatform.googleapis.com`、`mistral.ai`），避免 Gemini 编程类流量落到普通 Google 代理规则后被自动选择组带到不支持地区。
- 文档补充 classical 文本规则集说明：按 classical 消费时必须用 `.list`，用 `behavior: domain` 的 YAML 会逐条解析失败并静默变成空规则集。

## 2026-10-30

- 新增 18 个 Loon 原生规则及可莉自动配置的六项订阅换源版本。
- 原有 13 个 Clash YAML 保持字节兼容；Loon 单独恢复进程规则、清理行内注释并正确输出 IPv6。
- 新增格式、兼容、模板和产物回归测试，发布时包含 Loon 规则、配置与许可。
- 修正写出错误被忽略的问题；必需 Loon 组合源缺失、空产物及无效产物阻止发布。
- 已知边界：插件地址仍为原地址；Speedtest 等替代规则不承诺与可莉原规则逐条等价；尚未进行 iPhone 真机导入验证。

- Loon 的国家库、IP→ASN 库也换成本仓库地址；新增 `GeoLite2-ASN.mmdb`，保留既有国家库文件，发布校验新增数据库类型检查。

- 撤销 ghproxy 换源提交；配置拉取入口及 GitHub 资源仅改用 `cdn.jsdelivr.net/gh/作者/仓库@分支/路径`，同步校验和说明。
