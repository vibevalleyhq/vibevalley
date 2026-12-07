# Note

Note（`Note`）是 VibeValley 的知识、块级文档与多维数据子系统：以 3+1 原语（`doc`、`base`、`canvas`、`media`）、目录化存储、Loro CRDT 实时协同与全局单向关联层 `entity_link` 为底座，连接文档、多维表 `Base`、工单验收表与知识图谱。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录存储、不可变快照、`PageTree` 与 5 张笔记表 + `entity_link` | 通用附件存储（[附件](docs/subsystems/attachment.md)）、6 路切片与 `Outbox`（[核心状态](docs/subsystems/core.md)） |
| Loro CRDT 协同、纯内存 `PresenceHub`、按 `origin` 撤销与人机防覆盖 `note_suggestion` | 执行会话轨迹与 Git worktree（[帮工](docs/subsystems/session.md)、[仓库](docs/subsystems/repo.md)） |
| `Doc` 块投影/Markdown 往返、`Base` 四视图/公式/验收表与纯 Rust HTML 导出 | 工单状态机（[工单](docs/subsystems/issue.md)）、桌面窗口外壳（[客户端](docs/subsystems/app.md)） |
| `entity_link` 三通道图谱、SEP-2640 技能（`skill://note/*`）与 MCP 笔记工具 | 媒体任务机（[媒体和素材库](docs/subsystems/media.md)）、频道投递（[频道](docs/subsystems/channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/protocol/src/contract/note.rs` | `NoteType`、块/Base 契约与 `note.*` / `entity.link.*` 端点（清单见 [capabilities.md](docs/reference/capabilities.md)） |
| `crates/note/`、`crates/core/src/rules/link.rs` | 纯领域内核（`Doc`/`Base`/验收表/标注/公式/Loro `CollabDoc`/`PresenceHub`）与 `NoteManager`（零 SQL 实体） |
| `crates/server/src/note/`、`crates/server/src/orchestration/note.rs` | `ServerNoteHost`、HTML 导出、嵌入技能与跨域编排（`Base` 派工、频道 `NoteCard`） |
| `crates/store-sql/src/service/`、`apps/mac/ui/features/note/` | 持久化服务（`ctx.service.note` / `ctx.service.link`）；工作台 `/notes`、`/library` 与编辑器 |

## 核心架构与协同主线

```mermaid
flowchart LR
  User["User / Agent"] -->|write| Lock["note_lock + OriginWriteBatcher"]
  Lock -->|"human-touched path + non-human"| Sug["note_suggestion (Open)"]
  Sug -->|"user accept"| Apply["Atomic Dir + Loro CollabDoc"]
  Lock -->|"normal write"| Apply
  Apply --> DB["note_* tables + entity_link (parsed)"]
  Apply -->|"note.follow"| Sub["SSE Subscribers"]
  User -.->|"cursor / viewport / CanvasGuidance (30s TTL)"| Pres["PresenceHub (NotePresence)"]
  Apply -->|"project_base_view"| Base["Base Views + Acceptance Progress"]
```

## 模型和不变量

- **3+1 原语与目录护栏**：`doc` / `base` / `canvas` / `media` 均存为托管目录（`manifest.json`、`structure/`、`asset/`）；写盘经临时文件原子 `rename`，`expected_hash` 冲突返 `BizCode::NoteRefused`；`.` 开头派生缓存（`.preview.json`、`.cover-*`）不入 CRDT 与 `seq`。
- **人机防覆盖（`note_suggestion`）**：路径曾由人类编辑时，非人类文本写入自动分流为待审建议并锚定 Loro 范围，用户采纳后原子合入，不静默覆盖人类内容。
- **按 `origin` 微批与撤销**：`OriginWriteBatcher` 绝不跨 `origin` 合并写入，确保 `undoOrigin` 可剥离单一来源改动并保留并发编辑。
- **纯 Rust 投影与验收表锁**：`Doc` Markdown 往返、`Base` 公式/四视图投影全在 Rust 完成；每张工单挂隐藏 `base` 验收表（`Issue.acceptanceNoteId`），派发后标准行经单门校验锁定，写入同事务同步工单进度。
- **无环树与单向图谱**：`PageTree` 事务内拒成环，删父笔记提升直接子笔记而不级联删；`entity_link` 同事务刷新 `parsed` 边并保留 `explicit` / `agent` 边。
- **统一 `NotePresence` 协同与画布导引**：`PresenceHub` 直接存储协议真源 `NotePresence`（30 秒 TTL，零镜像 DTO）；用户白板视口/多选集（`selected_ids`）与 Agent 镜头导引（`CanvasGuidance`：`focus` / `highlight`）共用同一协同流（`note.presence.update` / `note.presence.follow`）。
- **预览强沙箱**：HTML `preview` 块禁 `allow-same-origin` 且 `connect-src 'none'`。

## 为什么这样

- **3+1 原语替代 12 类产物**：收敛渲染器与 Agent 技能，避免每加一种形态重写整套持久化。
- **目录 JSON + Rust 投影替代动态 SQL DDL / WASM SQLite**：避免双后端 DDL 漂移与前后端计算分叉，天然契合 Loro CRDT。
- **派生缓存隔离于 CRDT**：避免封面与预览重算污染协同历史与 `seq`。

## 还没做的

- `BaseRow.page_note_id`、`NoteRef`/`Formula` 外链收尾：`#32`、`#40`。
- `/notes`、`PageTree`、Base 四视图、频道晋升与块级 `LoroTree` 增量端点：`#31`、`#38`、`#39`、`#128`、`#131`。

## 怎么验证

- `cargo test -p vibevalley-note`、`cargo test -p vibevalley-server --test note --test mcp`、`just vdp note --ui-only`。
