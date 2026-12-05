# 媒体与素材库

媒体子系统管生图、语音（Flash 流式 / Pro 异步）、对白、音色设计/克隆、转写与图文理解；素材库（`media_library_item`，页面 `/library`）统一汇总生成结果、上传文件与执行会话拉取的媒体。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 共用媒体任务机（去重、槽位、生成与下载分离、重启恢复）与本机输入暂存/配额 | 连接与密钥（[AI 服务](docs/subsystems/provider.md)、[设置](docs/subsystems/setting.md)） |
| 公网下载 SSRF 校验、PNG/音频容器校验与素材库首次来路索引 | 附件内容寻址存储（[附件](docs/subsystems/attachment.md)）、频道广播（[频道](docs/subsystems/channel.md)） |
| `/library` 浏览、详情栏、拖拽上传与生成弹窗 | 局部重绘、视频生成；录音/头像/代码改动不入素材库 |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/media/src/` | 共用任务机（`job.rs`）、音频/理解/远端清理、MOSS 厂商客户端、容器/PNG 校验与媒体库 |
| `crates/store-sql/src/service/media.rs`、`crates/server/src/gateway/http/media.rs`、`crates/server/src/storage/media_input.rs` | `media_job`/`media_library_item` 持久化、流式上传、Range 音频流与输入暂存配额回收 |
| `crates/server/src/agent/tool/content.rs`、`crates/server/src/fake/moss.rs` | 模型媒体工具与离线 MOSS 替身 |
| `crates/protocol/src/contract/media.rs`、`apps/mac/ui/features/media/` | 跨端契约与 `/library` 页面 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`media.*`、`library.*`）。生图与语音仅对 `user` 与承接用户输入的 `orchestrator` 当轮开放，执行会话无生成权限。

## 任务机与安全边界

```mermaid
flowchart LR
  Req["Create Job (idempotent id)"] --> Queue["media_job (DB first, cap 8)"]
  Queue --> Vendor["MOSS Vendor (no redirect)"]
  Vendor -->|"timeout / stream break"| Unk["unknown (never auto-retry POST)"]
  Vendor -->|"signed URL (private)"| Guard["SSRF Guard (HTTPS/443, deny private & 198.18/15)"]
  Guard --> Validate["PNG / Audio Container Validate"]
  Validate --> Att["CAS Attachment + media_library_item"]
  Att -->|"sendKey = media:<id>"| Chan["Optional Channel Auto-Publish"]
```

## 模型和不变量

- **幂等与共用任务机**：同 ID、同参数、同来源返回原任务，跨种类拒绝；总在途上限 8（生图槽位 1，其余 8），先落库再外呼，状态流只投影最近 100 条。
- **生成与下载分离、未知不重做**：签名 URL 仅存私有字段、入库附件后清除；超时或断流记 `unknown` 绝不重发 POST 计费；下载失败可单独重试；重启取消未发出的 `queued`，有远端 ID 恢复轮询，有 URL 恢复下载。
- **本机输入与事务保留**：流式写入 `0600` 暂存区并校验容器签名后原子转为附件；任务登记与输入保留同事务，未保留预留 24 h 回收；克隆与转写仅用户可发，理解授权限时 15 min。
- **强下载安全边界**：仅允 HTTPS 默认 443、不带认证头、不跟重定向；专用 socket lookup 校验全部 DNS IPv4，拒绝内网、元数据与 `198.18.0.0/15`（无域名例外）；不向用户暴露错误原文与签名 URL。
- **附件与来路解耦**：`media_library_item` 以附件 SHA-256 为主键，保留首次来路（`generated`/`uploaded`/`fetched`），删库条目不删附件字节。

## 为什么这样

- **单任务机承载全部种类**：去重、槽位、未知保护与独立下载只写一遍。
- **附件与来路分离**：同字节多处复用，移出素材库不破坏已发消息。
- **帮工传网址/路径而非 Base64**：避免 MCP 占满上下文与截断。

## 怎么验证

- `cargo test -p vibevalley-media`、`cargo test -p vibevalley-server --test media_jobs --test media_inputs --test library`；真实厂商验收见 [媒体验收](.agents/skills/vv-acceptance/references/media.md)。
