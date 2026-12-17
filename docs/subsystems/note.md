# 笔记、多维表与无限白板

笔记子系统（`Note`）基于 3+1 原语（`doc`、`base`、`canvas`、`media`）、目录存储、Loro 兼容 `pkg/crdt`、行内文字划线评论 `note_comment`、无头白板 `pkg/canvas` 与图谱 `entity_link`，提供块文档、多维表与白板协同。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录存储、不可变快照、无环 `PageTree`、`note_comment` 与 `entity_link` 图谱 | SHA-256 附件与媒体任务机（[media.md](media.md)） |
| `pkg/crdt` 协同、内存 `PresenceHub`、按 `origin` 撤销、行内评论锚点与 `note_suggestion` | 6 路切片与 `Outbox` 总线（[core.md](core.md)） |
| `Doc` 块树与 Markdown 往返、`Base` 四视图/公式/验收表与 HTML 导出 | 轨迹、工单与仓库（[session.md](session.md)、[issue.md](issue.md)、[repo.md](repo.md)） |
| `pkg/canvas` 白板、`pkg/canvas/paint` 手绘渲染与 `gui/components/blockeditor`（含 `CommentRail`） | `/mcp`（[plugin.md](plugin.md)）、频道（[channel.md](channel.md)）、外壳（[app.md](app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/note/`（`internal/note/exporthtml/`） | `Doc`/`Base`/验收表/标注/评论锚点 `comments.go`/`CollabDoc`/`PresenceHub` 与 HTML 导出（`pkg/shiki`、`pkg/chart`、公式） |
| `pkg/crdt/` | 纯 Go OpLog CRDT（`OpTextInsert`/`OpTextDelete`/`OpTreeMove`/`OpMap`、`AnchorTextRange`、Lamport 时钟、`Frontiers`、`fracindex`） |
| `pkg/canvas/`（`pkg/canvas/paint/`） | JSON Canvas 编解码、空间索引、吸附排布、墨迹、贴纸/图表/模板、交互器及矢量/PNG/SVG 渲染 |
| `internal/server/svc/note/`、`internal/store/{note,note_comments,link}.go` | 笔记/评论/在线协作/多维表/导出服务与持久化 |
| `gui/components/blockeditor/`、`gui/pages/{notes,board,mobile}/` | 30 种块共享编辑器与右侧 `CommentRail` 审阅栏，桌面 `/notes`、`/board` 工单正文与移动端阅读器 |

## 协同与投影主线

```mermaid
flowchart LR
  Actor["User / Agent"] -->|write| Gate["note_lock + OriginWriteBatcher"]
  Gate -->|"human-touched + non-human"| Sug["note_suggestion (Open)"]
  Sug -->|"user accept"| Apply["Atomic Dir + pkg/crdt CollabDoc"]
  Gate -->|"direct write"| Apply
  Actor -->|"note.comment.*"| Cmt["note_comment (CRDT TextRangeAnchor)"]
  Cmt -.->|"ResolveTextRange"| Apply
  Apply --> Index["note_* tables + entity_link (parsed)"]
  Apply --> Proj["Doc Blocks · Base Views · pkg/canvas · Self-Contained HTML"]
  Actor -.->|"cursor / selection / viewport / CanvasGuidance (30s TTL)"| Pres["PresenceHub (NotePresence)"]
```

## 模型和不变量

- 回车拆块、失焦与自动保存按提交顺序写入，以前一次成功提交为差异基线。块间距取相邻类型。选区工具、块菜单与提示浮在正文外。多维表按布尔值写入勾选，白板按控制器批次持久化。见[编辑规范](../design/09-editing.md)。

- 搜索前结束正文编辑，搜索框独立持有输入。Markdown 预览直接读取当前文档块。插入本地媒体与素材库附件共用导入流程，选定前不创建媒体块。图片写入笔记附件后，编辑器单独提交插块操作，重新打开时按文件摘要解析本地图片。
- 历史预览核对笔记 ID、版本前沿和入口文件。文档按 Markdown、多维表按字段与可见值比较。读取不到可预览内容时隐藏恢复操作。
- 新表从空记录集开始。新增行列避开现有 ID，未填写的字段保持空值。单元格在回车、换格或失焦时提交，Esc 放弃草稿。数字与日期通过校验后写入，写入失败保留原值与草稿。筛选按显示值匹配，切换页面清空视图条件。看板从所选分组列取值，在列内新增时只预填分组字段。
- **表格宽度**　表头和记录共享列宽，宽表横向滚动时保持列对齐。纵向滚动保留表头，超过 24 行时按可见范围渲染。

- **编辑与回看**　协作光标只显示本文实际在线成员。接受建议失败保留原文和建议，附件载入失败不插入正文，导出成功以写盘结果为准。最近页按实际类型筛选。分享卡预览和导出共用排版。会议视频无源时标示示例，关联本地视频后按播放位置更新画面与转写提示。动效按播放时钟推进，暂停时可按 0.25 秒单步推进。

- 工作区宽度不足 980 时，打开审阅栏会暂时收起页面树，切换侧栏保留正文编辑状态。历史与文件抽屉互斥，打开时暂时收起审阅栏。建议操作区在正文下方单独占位。动效预览的说明按可用宽度换行。
- 多维表看板横向浏览各列，卡片在列内独立滚动，列头与视图工具栏保持可见。画廊按行对齐卡片。
- 分享卡片取当前文档的非空段落，空文档、多维表与白板使用当前标题。预览与 2 倍 PNG 导出共用画布和固定行高，预览仅等比缩放。图片与页脚先占位，超高正文按剩余完整行数省略。
- **3+1 原语与目录护栏**：`doc`、`base`、`canvas`、`media` 存为托管目录（`manifest.json`、`structure/`、`asset/`），经临时文件原子 `rename` 提交，`expected_hash` 冲突返 `NoteRefused`。`.` 开头缓存（`.preview.json`、`.cover-*`）不进 CRDT 与 `seq`。
- **行内文字划线评论（`note_comment`）**：评论独立存于 `note_comment` 表，不污染文档修订号或误触 `note_suggestion` 分流；经 `pkg/crdt` `AnchorTextRange`（`cursor_start`/`cursor_end`）锚定块内区间，并发增删正文时偏移自动跟随，原文整段删除时标 `orphaned = true` 并保留 `quote` 快照与回复讨论串。
- **防覆盖、内联词级 Diff 与按 `origin` 撤销**：人类编辑过的路径收到非人类改写时，分流为锚定 CRDT 区间的 `note_suggestion`，桌面端渲染红删绿增词级对比并与 `CommentRail` 联动采纳/拒绝。`OriginWriteBatcher` 不跨 `origin` 合并，`undoOrigin` 仅剥离单一来源改动。
- **树文一体与无头白板**：`pkg/crdt` 在单份 OpLog 内维护防环块树移动、属性 LWW 与富文本。`pkg/canvas` 解耦几何、命中、排布与 `pkg/canvas/paint` 绘制，兼顾 GPU 交互、Agent 操控与 SVG/PNG 导出。
- **纯 Go 投影、表锁与沙箱 HTML**：Markdown 无损往返（含 `$math$`、图片描述、`#issue` 与 `[[wikilink]]`）、`Base` 公式与四视图、单文件 `exporthtml` 全在 Go 完成。工单隐藏 `Base` 验收表派活后锁标准行，勾选同事务同步进度；HTML `preview` 块禁 `allow-same-origin` 并设 `connect-src 'none'`。
- **无环树、三通道图谱与 `NotePresence`**：`PageTree` 事务内拒成环，删父项提升直接子项；保存同事务刷 `entity_link` 的 `parsed` 边并留 `explicit`/`agent` 边。`PresenceHub` 持 `NotePresence`（30 秒 TTL，支持 `note.presence.{list,update,follow}`），承载字符级光标/选区、视口与 `CanvasGuidance`。
- **单内核跨端编辑器与右侧审阅栏**：`gui/components/blockeditor` 经 `DocContext` 渲染 30 种块、中西文混排间距与等宽数字，挂载独立右侧三栏 `CommentRail`（评论 / 修改建议 / 目录），桌面 `/notes`、`/board` 与移动端共用渲染器。

## 为什么这样

- **3+1 原语加目录 JSON 与 `pkg/crdt`**：扩新形态不必改表结构，前后端零重复公式计算。
- **评论表独立于文档快照加 CRDT 锚点投影**：兼顾高频多人评论不放大文档历史与并发编辑下划线位置零漂移。
- **无头 `pkg/canvas` 与纯 Go `exporthtml`**：零浏览器与 CGo 依赖即可完成白板协同与离线单文件分享。

## 还没做的

- `#32`、`#40`、`#128`、`#131`。

## 怎么验证

- `go test ./pkg/crdt/... ./pkg/canvas/... ./internal/note/... ./internal/store/... ./internal/server/svc/note/... ./gui/components/rich/... ./gui/components/blockeditor/... ./gui/pages/notes/... ./gui/pages/board/...`
