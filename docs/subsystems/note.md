# Note

Note（`Note`）是 VibeValley 的知识、块级文档与多维数据子系统：以 3+1 原语（`doc`、`base`、`canvas`、`media`）、目录化存储、纯 Go CRDT（`kit/crdt`）实时协同与全局单向关联层 `entity_link` 为底座，连接文档、多维表 `Base`、工单验收表与知识图谱。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录存储、不可变快照、`PageTree` 与笔记表 + `entity_link` | 通用附件存储（[附件](attachment.md)）、6 路切片与 `Outbox`（[核心状态](core.md)） |
| `kit/crdt` 协同、纯内存 `PresenceHub`、按 `origin` 撤销与人机防覆盖 `note_suggestion` | 执行会话轨迹与 Git worktree（[帮工](session.md)、[仓库](repo.md)） |
| `Doc` 块投影/Markdown 往返、`Base` 四视图/公式/验收表与纯 Go HTML 导出 | 工单状态机（[工单](issue.md)）、桌面窗口外壳（[客户端](app.md)） |
| `entity_link` 三通道图谱、笔记技能与 MCP 笔记工具 | 媒体任务机（[媒体和素材库](media.md)）、频道投递（[频道](channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/protocol/note.go` | `NoteType`、块/Base 契约与 `note.*` / `entity.link.*` 端点（清单见 [capabilities.md](../reference/capabilities.md)） |
| `internal/note/`、`kit/crdt/`、`internal/core/rules_link.go` | 纯领域内核（`Doc`/`Base`/验收表/标注/公式/`CollabDoc`/`PresenceHub`/HTML 导出）与纯 Go CRDT |
| `internal/server/domains/note.go`、`internal/storesql/{note,link}.go` | 服务端笔记域编排与双后端持久化 |
| `gui/components/biz/blockeditor/` | 30 块全覆盖纯 UI 块编辑器内核（`DocContext`、`RenderBlockTree`、Option B 行内编辑器、34 项拼音 `SlashMenu`、`[[` `WikilinkMenu`、`BatchBar`、视觉审阅 `VisualReviewLightbox` 与 `/image` `AiImageCard`） |
| `gui/pages/notes/`、`gui/pages/mobile/notes/` | MyGo 桌面端 `/notes`（薄适配层、Base 视图、白板与 `/present` 幻灯片模式）与移动端只读 30 块文档阅读器（优先读 `structure/doc.json`，缺省降级 Markdown） |

## 核心架构与协同主线

```mermaid
flowchart LR
  User["User / Agent"] -->|write| Lock["note_lock + OriginWriteBatcher"]
  Lock -->|"human-touched path + non-human"| Sug["note_suggestion (Open)"]
  Sug -->|"user accept"| Apply["Atomic Dir + kit/crdt CollabDoc"]
  Lock -->|"normal write"| Apply
  Apply --> DB["note_* tables + entity_link (parsed)"]
  Apply -->|"note.follow"| Sub["SSE Subscribers"]
  User -.->|"cursor / viewport / CanvasGuidance (30s TTL)"| Pres["PresenceHub (NotePresence)"]
  Apply -->|"project_base_view"| Base["Base Views + Acceptance Progress"]
```

## 模型和不变量

- **3+1 原语与目录护栏**：`doc` / `base` / `canvas` / `media` 均存为托管目录（`manifest.json`、`structure/`、`asset/`）；写盘经临时文件原子 `rename`，`expected_hash` 冲突返 `NoteRefused`；`.` 开头派生缓存（`.preview.json`、`.cover-*`）不入 CRDT 与 `seq`。
- **人机防覆盖（`note_suggestion`）**：路径曾由人类编辑时，非人类文本写入自动分流为待审建议并锚定 CRDT 范围，用户采纳后原子合入，不静默覆盖人类内容。
- **按 `origin` 微批与撤销**：`OriginWriteBatcher` 绝不跨 `origin` 合并写入，确保 `undoOrigin` 可剥离单一来源改动并保留并发编辑。
- **纯 Go 投影与验收表锁**：`Doc` Markdown 往返、`Base` 公式/四视图投影与 HTML 导出全在 Go 完成；每张工单挂隐藏 `base` 验收表（`Issue.acceptanceNoteId`），派发后标准行经单门校验锁定，写入同事务同步工单进度。
- **无环树与单向图谱**：`PageTree` 事务内拒成环，删父笔记提升直接子笔记而不级联删；`entity_link` 同事务刷新 `parsed` 边并保留 `explicit` / `agent` 边。
- **统一 `NotePresence` 协同与画布导引**：`PresenceHub` 直接存储协议真源 `NotePresence`（30 秒 TTL，零镜像 DTO）；用户白板视口/多选集（`selected_ids`）与 Agent 镜头导引（`CanvasGuidance`：`focus` / `highlight`）共用同一协同流（`note.presence.update` / `note.presence.follow`）。
- **预览强沙箱**：HTML `preview` 块禁 `allow-same-origin` 且 `connect-src 'none'`。
- **共享 30 块编辑器与 Option B 行内编辑**：`gui/components/biz/blockeditor` 通过纯 Props+Callbacks 契约 `DocContext` 统一渲染全部 30 种 `BlockKindType`、递归 `children`、`toggle` 折叠、4 边拖拽分栏（`doc_ops_columns.go`）、表格排序/对齐/列宽与行列变更（`doc_ops_table.go`）及块级协同在线态；读态渲染富文本与 `[[note]]`/`[[issue]]`/`#num` 交互芯片，点击单块切入 Option B 行内 `TextAreaBase`（支持 `Cmd+B/I/E/K`、`Tab`/`Shift+Tab` 缩进、`/` 拼音命令菜单与 `[[` 双链选择器）。桌面端 `gui/pages/notes` 通过 `RenderBaseEmbed` 宿主钩子与 RPC 适配持久化、封面焦点偏移、`note.annotation.upsert` 审阅图钉、`/image` 生图及 `/present` 分页演示；移动端 `gui/pages/mobile/notes` 直接以 `ReadOnly: true, Compact: true` 复用 `RenderBlockTree` 渲染 `structure/doc.json`。

## 为什么这样

- **3+1 原语替代 12 类产物**：收敛渲染器与 Agent 技能，避免每加一种形态重写整套持久化。
- **目录 JSON + Go 投影替代动态 SQL DDL**：避免双后端 DDL 漂移与前后端计算分叉，天然契合 `kit/crdt`。
- **派生缓存隔离于 CRDT**：避免封面与预览重算污染协同历史与 `seq`。

## 还没做的

- `BaseRow.page_note_id`、`NoteRef`/`Formula` 外链收尾：`#32`、`#40`。
- `/notes`、`PageTree`、Base 四视图、频道晋升与块级 CRDT 树增量端点：`#31`、`#38`、`#39`、`#128`、`#131`。

## 怎么验证

- `go test ./kit/crdt/... ./internal/note/... ./internal/storesql/... ./internal/server/domains/... ./gui/components/biz/blockeditor/... ./gui/pages/notes/... ./gui/pages/mobile/notes/...`
