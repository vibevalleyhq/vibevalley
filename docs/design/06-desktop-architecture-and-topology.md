# 第六篇：系统级桌面架构、全页面清单与状态机拓扑

VibeValley 在 macOS 原生进程树中集成 GPUI 窗口外壳、`nsh` 工作台、Pixelcore 像素农场场景、托盘与刘海灵动岛。

## 6.1 macOS 多载体宿主拓扑

| 宿主模块 | 位置与职责 | 通信 / 渲染 |
| --- | --- | --- |
| 主窗口外壳 `Shell` | `apps/mac/src/shell/`：根视图、菜单、热键、分屏工作区、像素农场与 `OpeningView` | GPUI 根实体，托管最多 3 个 `HostedView`（`workbench`/`sidebar`/`inspector`）与 `Palette` |
| 进程内桥 `BridgeHub` | `apps/mac/src/hosted/`、`crates/server/src/gateway/bridge/`：`call`、`frame:state`、`live`、`subscribe` | 进程内直连 `vibevalley-server`，不经 loopback HTTP |
| 灵动岛 `apps/island` | `Island.swift`、`Geometry.swift`、`apps/mac/src/platform/island.rs`：刘海浮窗速览工单 | 管道推 `glance(&frame)`（最多 `12` 条）；无框 `NSPanel`（`.nonactivatingPanel`、`canJoinAllSpaces`、`mainMenuWindow + 3`，`wing: 72`、`tabWidth: 200`、`openWidth: 420`、`rowHeight: 28`、`maxRows = 6`）；`VIBEVALLEY_NO_ISLAND` 禁用；点击跳 `/issues/:id` |
| 系统托盘 `tray.rs` | `apps/mac/src/shell/tray.rs`：通道图标 `assets/brand/tray-{release,alpha,beta,dev}.png` 与活动摘要 | AppKit `NSStatusBar` + `flume` 唤醒主窗 |

## 6.2 外框、角色、像素场景与全量路由

- **全局 Rail（`Shell.tsx`）**：宽窗 `76px`（农场 `72px`），窄窗 `< 640px` 缩至 `68px`/`56px` 且隐藏文字；顶部锚定 `/farm` 头像槽（带 `frames.link` 状态灯），`globalShell` 挂载工作区与 6 项一级导航及底部设置/运行态；未读角标以 `text-bark-900` 压 `bg-wheat`（双主题对比度 `> 7:1`）。
- **三类角色**：用户（`Owner`）在工作台发需求/审批、在农场切视角与操控手机；助手（`Orchestrator`）置顶于 `/agents`/`/orchestrator`/频道、在农场以江南像素小人现身；帮工（`Worker`）在工作台执行工单并输出 `/runs` 轨迹、在农场化作像素小人穿梭于地块/书屋/工坊/信号塔。
- **原生场景（`apps/mac/src/hosted/adapters/diorama/`）**：`DioramaView`（`view/`，`/farm`、`/farm/:repo`）同步渲染动态 6..24 地块、4 档时光（`1..4`）、细雨（`Space`）与手机小游戏；`OpeningView`（`shell/overlays/opening.rs`）在未就绪时由 `v_pixel::render_opening_bgra` 生成像素开场画并叠盖进度条（`VIBEVALLEY_NO_OPENING=1` 可跳过）。

### 工作台全量路由（`App.tsx`、`places.ts`；未匹配走 `MissingPage`）

| 路由 | 空间（`place`） | 页面与功能 |
| --- | --- | --- |
| `/` | 自动跳转 | 读 `prefsNow().start`：`"farm"` 跳 `/farm`，否则 `/chat` |
| `/chat`、`/chat/:id` | `chat` | 频道列表、无气泡消息流、斜杠 Composer、`@` 提及 |
| `/issues`、`/issues/:id` | `issues` | 四列看板、`issueSearch` 与全页详情、差异审查、关闭交付与终端入口 |
| `/runs` | `runs` | `?session=&scope=&agent=&issue=`、7 态徽标、`PendingApprovals`、`WaterfallView`、`240` 步日志与子线程 |
| `/library`、`/notes`、`/notes/*` | `content` | 内容中心（3+1 笔记与媒体灯箱）与 Note 工作台（`PageTree`、`doc`/`base`/`canvas`/`media`、目录视图与频道侧栏） |
| `/present` | 独立全屏 | `doc` 按 `pageBreak` 分页演讲者模式，脱离 Rail 与侧栏 |
| `/agents`、`/agents/:id`、`/orchestrator*` | `agents` | 助手置顶 + 帮工列表、`AgentConfig`、`OrchestratorProfile.tsx`、`OrchestratorPage.tsx`（`memory`/`voice` 及 `/orchestrator[/id]/trajectory` 重定向） |
| `/runtimes`、`/repos` | `runtimes`/`repos` | `RuntimesPage.tsx` 探针与精力瓶；仓库列表、`maxSessions` 与校验命令 |
| `/farm`、`/farm/:repo`、`/tree` | `skin: "farm"` / 重定向 | 农庄视角（GPUI 叠载 `DioramaView`）；`/tree` 重定向 `/settings/memory` |
| `/workspace`、`/settings`、`/settings/*` | `workspace`/`settings` | 原生文件树/Git/`DiffView`/`FileViewer`/终端；多分区可检索设置页 |

## 6.3 单向状态、显式状态机与响应式断点

- **单向切片与乐观意图**：`infra/frame.ts` 独立订阅 6 切片（`board`/`sessions`/`collab`/`inbox`/`ops`/`farm`）建 `O(1)` 索引，页面不应维护本地镜像；`state/intent.ts` `useIntents` 管理 `queued` → `sending` → `confirming`（待 `slice.seq >= reply.seq`）→ `failed`（`UiFault`），`sendReplacing` 替换同类未完成意图。
- **独立纯函数状态机**：`draftSubmit.ts`（`NewIssueDraft`/`isSubmittingDraft`/`canSubmitDraft`）、`closeFlow.ts`（`isCloseDialogWide`/`isCloseDiffEnabled`/`shouldSyncCloseDiff`/`sinceTreeOf`）、`runsView.ts`（`resolveSelectedRun`）、`libraryView.ts`（`LibraryScope`/`LibrarySelection` 消除非法组合态）。
- **响应式降级**：`< 640px`（`40rem`/`sm`）`Shell.tsx` Rail 缩至 `68px` 隐文字、`FarmPhone.tsx` 进 `chat_only`；`< 680px` `AgentsPage.tsx` 隐右侧列；`< 768px`（`48rem`/`md`）多栏详情退化单栏切换；`< 1040px` `shell/render.rs` 自动隐藏右检查器。

## 6.4 快捷键与容灾机制

- **快捷键**：`apps/mac/ui/design/shortcuts.ts` 覆盖 8 作用域（`everywhere`/`composer`/`lists`/`issues`/`pictures`/`library`/`farm`/`desktop`，含 `Cmd/Mod+J`、`?` 开 `ShortcutSheet`、`Esc`、`C`、`Up`/`Down`/`Enter`、`Space`/`Delete`、农场 `1…6`、`Alt` 透显姓名、`Alt+Shift+Space` 语音）；`apps/mac/src/shell/menus.rs` `bind_keys` 全局留 `Cmd+,`/`Cmd+K`/`Cmd+Shift+P`/`Cmd+±/0`，`"Workspace"` 独占 `Cmd+1..9`/`Cmd+B`/`Cmd+P`/`Cmd+Shift+F`/`Cmd+T`/`Cmd+W`/`Cmd+D`/`Cmd+Shift+D`，`"Terminal"` 独占 `Cmd+C`/`V`/`K`，`Escape` 由内向外关闭。
- **启服与容灾**：`apps/mac/src/hosted/late.rs` `LateServer` 后台启服并在 `OnceLock` 挂起请求，前台由 `OpeningView` 展示进度，失败切 `load_error`；`apps/mac/ui/infra/api.ts` 将错误归一为 `UiFault`（`tag`/`bizCode`/`reason`/`next`/`BIZ_CODE_META[bizCode].retryable`）；`infra/frame.ts` 监控 `Link`（`connecting`/`open`/`lost`），写操作用 `createRequestKey()`/`newSendKey()` 防重放，重连按 `seq`/`revision` 缝合最近 `240` 步日志，额度不足时三端同步告警。
