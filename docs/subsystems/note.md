# 笔记、多维表与无限白板

Note（`Note`）是 VibeValley 的知识、块级文档与可视化协同子系统：以 3+1 原语（`doc`、`base`、`canvas`、`media`）、原子目录化存储、Loro 兼容纯 Go CRDT（`pkg/crdt`）、无头无限白板（`pkg/canvas`）与单向图谱 `entity_link` 为底座，连接文档、多维表、白板与工单验收表。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语托管目录存储、不可变快照、无环 `PageTree` 与 `entity_link` 三通道关联图谱 | SHA-256 内容寻址附件与媒体任务机（[媒体、动效与实时语音](media.md)） |
| `pkg/crdt` Loro 兼容实时协同、纯内存 `PresenceHub`、按 `origin` 撤销与人机防覆盖 `note_suggestion` | 6 路不可变切片与 `Outbox` 事件总线（[核心状态](core.md)） |
| `Doc` 块树投影与 Markdown 往返、`Base` 四视图/公式/隐藏验收表与自包含单文件 HTML 导出 | 会话轨迹、工单状态机与仓库挂载（[会话、队友与运行机](session.md)、[工单、定时与 PR 交付](issue.md)、[项目与代码仓库](repo.md)） |
| `pkg/canvas` 无头无限白板与 `pkg/canvas/paint` 手绘风渲染、30 块共享编辑器 `gui/components/blockeditor` | 渐进式 `/mcp` 网关（[插件与网关](plugin.md)）、群聊投递（[频道与外部连接器](channel.md)）、窗口外壳（[客户端外壳](app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/note/`（含 `internal/note/exporthtml/`） | 3+1 原语内核（`Doc`/`Base`/验收表/标注/`CollabDoc`/`PresenceHub`）与自包含 HTML 导出（`pkg/shiki` 高亮、`pkg/chart` 图表与公式） |
| `pkg/crdt/` | Loro 兼容纯 Go OpLog CRDT（`OpTextInsert`/`OpTextDelete`/`OpTreeMove`/`OpMap`、Lamport 时钟、`Frontiers` 与 `fracindex`） |
| `pkg/canvas/`（含 `pkg/canvas/paint/`） | 无头无限白板内核（JSON Canvas 编解码、空间索引、吸附排布、墨迹、贴纸/图表/工坊模板与交互器）及矢量/PNG/SVG 渲染 |
| `internal/server/svc/note/`、`internal/store/{note,link}.go` | 隔离笔记/多维表/导出域服务与双后端持久化 |
| `gui/components/blockeditor/`、`gui/pages/{notes,mobile}/` | 30 种块共享 UI 编辑器内核，桌面 `/notes`（含白板、Base、`/present`）与移动端只读阅读器 |

## 协同与投影主线

```mermaid
flowchart LR
  Actor["User / Agent"] -->|write| Gate["note_lock + OriginWriteBatcher"]
  Gate -->|"human-touched + non-human"| Sug["note_suggestion (Open)"]
  Sug -->|"user accept"| Apply["Atomic Dir + pkg/crdt CollabDoc"]
  Gate -->|"direct write"| Apply
  Apply --> Index["note_* tables + entity_link (parsed)"]
  Apply --> Proj["Doc Blocks · Base Views · pkg/canvas · Self-Contained HTML"]
  Actor -.->|"cursor / viewport / CanvasGuidance (30s TTL)"| Pres["PresenceHub (NotePresence)"]
```

## 模型和不变量

- **3+1 原语与目录护栏**：`doc`、`base`、`canvas`、`media` 均存为托管目录（`manifest.json`、`structure/`、`asset/`）；经临时文件原子 `rename` 提交，`expected_hash` 冲突返 `NoteRefused`；`.` 开头派生缓存（`.preview.json`、`.cover-*`）不入 CRDT 与 `seq`。
- **人机防覆盖与按 `origin` 独立撤销**：路径曾被人类编辑后，非人类文本改写自动分流为锚定 CRDT 区间的 `note_suggestion`，用户采纳后原子合入；`OriginWriteBatcher` 绝不跨 `origin` 合并，确保 `undoOrigin` 只剥离单一来源改动并保留并发编辑。
- **Loro 兼容树文一体协同与无头白板**：`pkg/crdt` 在单份 OpLog 内维护块树移动（防成环）、属性 LWW 映射与富文本；`pkg/canvas` 将白板几何、空间命中、自动布局与 `pkg/canvas/paint` 绘制解耦，兼顾 GPU 实时交互、Agent 结构化操控与离线 SVG/PNG 导出。
- **纯 Go 投影、验收表锁与自包含 HTML**：Markdown 往返、`Base` 公式/四视图投影与单文件 HTML 导出全在 Go 完成；工单隐藏 `Base` 验收表派发后锁定标准行，勾选同事务同步工单进度；HTML `preview` 块禁 `allow-same-origin` 且 `connect-src 'none'`。
- **无环树、三通道图谱与共享 `NotePresence`**：`PageTree` 事务内拒成环，删父节点提升直接子节点；保存同事务刷新 `entity_link` 的 `parsed` 边并保留 `explicit`/`agent` 边；`PresenceHub` 持有协议真源 `NotePresence`（30s TTL），统一承载光标、选集与 `CanvasGuidance`（`focus`/`highlight`）。
- **单内核跨端块编辑器**：`gui/components/blockeditor` 通过 `DocContext` 渲染全部 30 种块、4 边分栏与表格操作；点击单块切入 Option B 行内编辑（支持快捷键、`/` 拼音菜单与 `[[` 双链），桌面与移动端共用同一块树渲染器。

## 为什么这样

- **3+1 原语 + 目录 JSON + `pkg/crdt`**：避免每扩一种形态重写表结构与双后端 DDL 漂移，前后端零重复公式计算。
- **无头 `pkg/canvas` 与纯 Go `exporthtml`**：零浏览器依赖与零 CGo 即可完成无限白板协同与高保真离线单页分享。

## 还没做的

- `#31`、`#32`、`#38`、`#39`、`#40`、`#128`、`#131`。

## 怎么验证

- `go test ./pkg/crdt/... ./pkg/canvas/... ./internal/note/... ./internal/store/... ./internal/server/svc/note/... ./gui/components/blockeditor/... ./gui/pages/notes/...`
