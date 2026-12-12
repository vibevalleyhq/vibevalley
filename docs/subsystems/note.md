# 笔记、多维表与无限白板

笔记子系统（`Note`）基于 3+1 原语（`doc`、`base`、`canvas`、`media`）、目录存储、Loro 兼容 `pkg/crdt`、无头白板 `pkg/canvas` 与图谱 `entity_link`，提供块文档、多维表与白板协同。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录存储、不可变快照、无环 `PageTree` 与 `entity_link` 图谱 | SHA-256 附件与媒体任务机（[media.md](media.md)） |
| `pkg/crdt` 协同、内存 `PresenceHub`、按 `origin` 撤销与 `note_suggestion` | 6 路切片与 `Outbox` 总线（[core.md](core.md)） |
| `Doc` 块树与 Markdown 往返、`Base` 四视图/公式/验收表与 HTML 导出 | 轨迹、工单与仓库（[session.md](session.md)、[issue.md](issue.md)、[repo.md](repo.md)） |
| `pkg/canvas` 白板、`pkg/canvas/paint` 手绘渲染与 `gui/components/blockeditor` | `/mcp`（[plugin.md](plugin.md)）、频道（[channel.md](channel.md)）、外壳（[app.md](app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/note/`（`internal/note/exporthtml/`） | `Doc`/`Base`/验收表/标注/`CollabDoc`/`PresenceHub` 与 HTML 导出（`pkg/shiki`、`pkg/chart`、公式） |
| `pkg/crdt/` | 纯 Go OpLog CRDT（`OpTextInsert`/`OpTextDelete`/`OpTreeMove`/`OpMap`、Lamport 时钟、`Frontiers`、`fracindex`） |
| `pkg/canvas/`（`pkg/canvas/paint/`） | JSON Canvas 编解码、空间索引、吸附排布、墨迹、贴纸/图表/模板、交互器及矢量/PNG/SVG 渲染 |
| `internal/server/svc/note/`、`internal/store/{note,link}.go` | 笔记/多维表/导出服务与持久化 |
| `gui/components/blockeditor/`、`gui/pages/{notes,mobile}/` | 30 种块共享编辑器，桌面 `/notes`（白板、Base、`/present`）与移动端阅读器 |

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

- **3+1 原语与目录护栏**：`doc`、`base`、`canvas`、`media` 存为托管目录（`manifest.json`、`structure/`、`asset/`），经临时文件原子 `rename` 提交，`expected_hash` 冲突返 `NoteRefused`。`.` 开头缓存（`.preview.json`、`.cover-*`）不进 CRDT 与 `seq`。
- **防覆盖与按 `origin` 撤销**：人类编辑过的路径收到非人类改写时，分流为锚定 CRDT 区间的 `note_suggestion`，采纳后原子合入。`OriginWriteBatcher` 不跨 `origin` 合并，`undoOrigin` 仅剥离单一来源改动并保留并发编辑。
- **树文一体与无头白板**：`pkg/crdt` 在单份 OpLog 内维护防环块树移动、属性 LWW 与富文本。`pkg/canvas` 解耦几何、命中、排布与 `pkg/canvas/paint` 绘制，兼顾 GPU 交互、Agent 操控与 SVG/PNG 导出。
- **纯 Go 投影、表锁与沙箱 HTML**：Markdown 往返、`Base` 公式与四视图、单文件 `exporthtml` 全在 Go 完成。工单隐藏 `Base` 验收表派活后锁标准行，勾选同事务同步进度；HTML `preview` 块禁 `allow-same-origin` 并设 `connect-src 'none'`。
- **无环树、三通道图谱与 `NotePresence`**：`PageTree` 事务内拒成环，删父项提升直接子项；保存同事务刷 `entity_link` 的 `parsed` 边并留 `explicit`/`agent` 边。`PresenceHub` 持 `NotePresence`（30 秒 TTL），承载光标、选集与 `CanvasGuidance`（`focus`/`highlight`）。
- **单内核跨端编辑器**：`gui/components/blockeditor` 经 `DocContext` 渲染 30 种块、4 边分栏与表格。点单块进 Option B 行内编辑（快捷键、`/` 拼音菜单、`[[` 双链），桌面与移动端共用渲染器。

## 为什么这样

- **3+1 原语加目录 JSON 与 `pkg/crdt`**：扩新形态不必改表结构，前后端零重复公式计算。
- **无头 `pkg/canvas` 与纯 Go `exporthtml`**：零浏览器与 CGo 依赖即可完成白板协同与离线单文件分享。

## 还没做的

- `#31`、`#32`、`#38`、`#39`、`#40`、`#128`、`#131`。

## 怎么验证

- `go test ./pkg/crdt/... ./pkg/canvas/... ./internal/note/... ./internal/store/... ./internal/server/svc/note/... ./gui/components/blockeditor/... ./gui/pages/notes/...`
