# Note

Note（`Note`）是 VibeValley 的知识、块级文档与多维数据子系统：以 3+1 原语（`doc`、`base`、`canvas`、`media`）、目录化存储、纯 Go CRDT（`pkg/crdt`）实时协同、行内文字划线评论 `note_comment` 与全局单向关联层 `entity_link` 为底座，连接文档、多维表 `Base`、工单正文/验收表与知识图谱。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录存储、不可变快照、`PageTree` 与笔记表 + `note_comment` + `entity_link` | 通用附件存储（[附件](attachment.md)）、6 路切片与 `Outbox`（[核心状态](core.md)） |
| `pkg/crdt` 协同、纯内存 `PresenceHub`、按 `origin` 撤销、行内评论锚点与人机防覆盖 `note_suggestion` | 执行会话轨迹与 Git worktree（[帮工](session.md)、[仓库](repo.md)） |
| `Doc` 块投影/Markdown 往返、`Base` 四视图/公式/验收表与纯 Go HTML 导出 | 工单状态机（[工单](issue.md)）、桌面窗口外壳（[客户端](app.md)） |
| `entity_link` 三通道图谱、笔记技能与 MCP 笔记工具 | 媒体任务机（[媒体和素材库](media.md)）、频道投递（[频道](channel.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/protocol/{note,note_comments,note_collab}.go` | `NoteType`、块/Base/行内评论契约与 `note.*` / `entity.link.*` 端点（清单见 [capabilities.md](../reference/capabilities.md)） |
| `internal/note/`、`pkg/crdt/`、`internal/core/rules_link.go` | 纯领域内核（`Doc`/`Base`/验收表/标注/评论锚点 `comments.go`/公式/`CollabDoc`/`PresenceHub`/HTML 导出）与纯 Go CRDT |
| `internal/server/svc/note/`、`internal/store/{note,note_comments,link}.go` | 服务端笔记/评论/在线协作编排与 SQLite 持久化 |
| `gui/components/blockeditor/` | 30 块全覆盖同构块编辑器与协同审阅组件（`DocContext`、`RenderBlockTree`、原生 `ui/richtext` 同构行内编辑、文字划线高亮与内联词级 Diff、右侧 `CommentRail` 审阅栏、`SlashMenu`、`WikilinkMenu`、`BatchBar`、`VisualReviewLightbox`） |
| `gui/pages/notes/`、`gui/pages/board/detail_body*.go`、`gui/pages/mobile/notes/` | 桌面端 `/notes` 与实体化工单正文共享块编辑 + 右侧评论/建议/大纲审阅栏；移动端复用只读 30 块阅读器 |

## 核心架构与协同主线

```mermaid
flowchart LR
  User["User / Agent"] -->|write| Lock["note_lock + OriginWriteBatcher"]
  Lock -->|"human-touched path + non-human"| Sug["note_suggestion (Open)"]
  Sug -->|"user accept"| Apply["Atomic Dir + pkg/crdt CollabDoc"]
  Lock -->|"normal write"| Apply
  User -->|"note.comment.*"| Cmt["note_comment (CRDT TextRangeAnchor)"]
  Cmt -.->|"ResolveTextRange"| Apply
  Apply --> DB["note_* tables + entity_link (parsed)"]
  Apply -->|"note.follow"| Sub["SSE Subscribers"]
  User -.->|"cursor / selection / viewport (30s TTL)"| Pres["PresenceHub (NotePresence)"]
  Apply -->|"project_base_view"| Base["Base Views + Acceptance Progress"]
```

## 模型和不变量

- **3+1 原语与目录护栏**：`doc` / `base` / `canvas` / `media` 均存为托管目录（`manifest.json`、`structure/`、`asset/`）；写盘经临时文件原子 `rename`，`expected_hash` 冲突返 `NoteRefused`；`.` 开头派生缓存（`.preview.json`、`.cover-*`）不入 CRDT 与 `seq`。
- **行内文字划线评论（`note_comment`）**：评论独立存于 `note_comment` 表（避免审阅讨论触发文档修订号膨胀或误触 `note_suggestion` 分流），通过 `pkg/crdt` FugueMax `AnchorTextRange`（`cursor_start` / `cursor_end`）锚定块内字符区间；并发增删正文时偏移自动跟随漂移，原句被整段删空时标记 `orphaned = true` 并保留 `quote` 快照不丢讨论串。支持多轮线程回复、解决/重开与 `@agent` / `@user` 提及解析。
- **人机防覆盖（`note_suggestion`）与内联词级 Diff**：路径曾由人类编辑时，非人类文本写入自动分流为待审建议并锚定 CRDT 范围；桌面端在目标块原地渲染红删绿增词级对比卡片，并与右侧 `CommentRail` 审阅栏联动采纳/拒绝。
- **按 `origin` 微批与撤销**：`OriginWriteBatcher` 绝不跨 `origin` 合并写入，确保 `undoOrigin` 可剥离单一来源改动并保留并发编辑。
- **纯 Go 投影与验收表锁**：`Doc` Markdown 往返（含 `$math$`、图片、`#issue` 与 `[[wikilink]]` 无损编解码）、`Base` 公式/四视图投影与 HTML 导出全在 Go 完成；工单验收表（`Issue.acceptanceNoteId`）写入同事务同步工单进度。
- **无环树与单向图谱**：`PageTree` 事务内拒成环，删父笔记提升直接子笔记而不级联删；`entity_link` 同事务刷新 `parsed` 边并保留 `explicit` / `agent` 边。
- **统一 `NotePresence` 字符级选区与画布导引**：`PresenceHub` 直接存储协议真源 `NotePresence`（30 秒 TTL，支持 `note.presence.{list,update,follow}`）；文档字符级光标/选区（`nodeId` + `offset` + `endOffset`）、白板视口与 Agent `CanvasGuidance` 共用同一协同流。
- **预览强沙箱**：HTML `preview` 块禁 `allow-same-origin` 且 `connect-src 'none'`。
- **同构 30 块排版与非遮挡右侧审阅栏**：`gui/components/blockeditor` 以原生 `ui/richtext.Editor` 实现读写同构排版（上下文块间距矩阵、OpenType `"chws"` 中西文混排与 `tnum` 等宽数字、点击落点定位光标、选区浮动工具栏一键划线评论 `Cmd+Alt+M`），并通过独立 Flex 分栏挂载 `CommentRail`（评论 / 建议 / 已解决 / 大纲 + 在线协作者头像条），彻底消除浮层遮挡正文。

## 为什么这样

- **3+1 原语替代 12 类产物**：收敛渲染器与 Agent 技能，避免每加一种形态重写整套持久化。
- **评论表独立于文档快照 + CRDT 锚点投影**：兼顾高频多人评论不污染文档历史与并发编辑下划线位置零漂移。
- **目录 JSON + Go 投影替代动态 SQL DDL**：避免双后端 DDL 漂移与前后端计算分叉，天然契合 `pkg/crdt`。

## 还没做的

- `BaseRow.page_note_id`、`NoteRef`/`Formula` 外链收尾：`#32`、`#40`。
- 频道晋升与块级 CRDT 树增量端点：`#128`、`#131`。

## 怎么验证

- `go test ./pkg/crdt/... ./internal/note/... ./internal/store/... ./internal/server/svc/note/... ./gui/components/rich/... ./gui/components/blockeditor/... ./gui/pages/notes/... ./gui/pages/board/... ./gui/pages/mobile/notes/...`
