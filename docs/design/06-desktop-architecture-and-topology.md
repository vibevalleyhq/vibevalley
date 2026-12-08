# 第六篇：系统级桌面架构、全页面清单与状态机拓扑

VibeValley 在原生桌面进程（`cmd/vibevalley`）中集成 MyGo GPU 窗口外壳、工作台视图、纯 Go Pixelcore 像素农场、嵌入式终端，并联动 macOS Swift 刘海灵动岛（`apps/island`）。

## 6.1 桌面多载体宿主拓扑

| 宿主模块 | 位置与职责 | 通信 / 渲染 |
| --- | --- | --- |
| 主窗口外壳 `Shell` | `internal/desktop/shell/`：根视图、菜单、热键、分屏工作区、像素农场、语音与 VDP 挂点 | MyGo GPU 根窗口，托管工作台与多窗格视图 |
| 进程内桥 `Bridge` | `internal/desktop/bridge/`、`internal/server/gateway/inproc.go`：命令调用、6 路切片订阅与实时流 | 进程内直连服务端，零 loopback HTTP 序列化；远程模式切 `bridge/remote.go`（Bearer + SSE） |
| 灵动岛 `apps/island` | `apps/island/Sources/{VibeValleyIsland,IslandCore}/`、`internal/desktop/platform/island*.go` | 管道同步活跃状态；无框 `NSPanel`（`.nonactivatingPanel`、`canJoinAllSpaces`、`openWidth: 420`、`maxRows = 6`）；`VIBEVALLEY_NO_ISLAND` 禁用；点击跳工单 |
| 平台集成 `platform` | `internal/desktop/platform/`：应用图标、音频设备、外部编辑器、系统观察者、轻应用与自更新 | 纯 Go + `purego` 零 CGO 桥接 |

## 6.2 外框、角色、像素场景与全量路由

- **全局 Rail（`internal/desktop/shell/shell.go`）**：宽窗 `76px`（农场 `72px`），窄窗 `< 640px` 缩至 `68px`/`56px` 且隐藏文字；顶部锚定 `/farm` 头像槽（带连接状态灯），挂载工作区与一级导航及底部设置/运行态；未读角标以 `bark-900` 压 `wheat`（双主题对比度 `> 7:1`）。
- **三类角色**：用户（`Owner`）在工作台发需求/审批、在农场切视角与操控手机；助手（`Orchestrator`）置顶于档案与频道、在农场以江南像素小人现身；帮工（`Worker`）执行工单并输出轨迹、在农场化作像素小人穿梭于地块/书屋/工坊/信号塔。
- **原生像素场景（`internal/desktop/views/farm.go`、`kit/pixel/`）**：同步渲染动态 6..24 地块、4 档时光（`1..4`）、细雨（`Space`）与手机小游戏；启动就绪前展示程序化开场画（`VIBEVALLEY_NO_OPENING=1` 可跳过）。

### 工作台全量视图（`internal/desktop/views/registry.go`）

| 路由 | 视图文件 | 页面与功能 |
| --- | --- | --- |
| `/` | `dashboard.go` / 自动跳转 | 按用户偏好进入 `/farm` 或 `/chat` |
| `/chat`、`/chat/:id` | `channels.go`、`chat_*.go` | 频道列表、无气泡消息流、斜杠 Composer、`@` 提及 |
| `/issues`、`/issues/:id` | `board.go`、`board_*.go` | 四列看板、搜索、全页详情、差异审查、关闭交付与终端入口 |
| `/runs` | `sessions.go`、`chat_swarm.go` | 运行中心、7 态徽标、待批审批、瀑布时间线、`240` 步日志与子线程 |
| `/inbox` | `inbox.go` | 收件箱汇总（工单提醒、频道提及、待批定时任务） |
| `/library`、`/notes`、`/notes/*` | `media.go`、`video.go`、`notes*.go` | 素材库灯箱与 Note 工作台（`PageTree`、`doc`/`base`/`canvas`/`media`） |
| `/agents`、`/runtimes`、`/repos` | `agents.go`、`runtimes.go`、`projects*.go` | 档案配置、环境探针与精力瓶、仓库列表、Git Diff 与嵌入式终端 |
| `/farm` | `farm.go` | 像素江南院落与农庄手机 |
| `/settings`、`/devtools` | `settings.go`、`devtools.go` | 多分区可检索设置页；`VIBEVALLEY_DEBUG=1` 启用 DevTools |

## 6.3 单向状态、显式状态机与响应式断点

- **单向切片与乐观意图**：`internal/desktop/bridge/bridge.go` 独立订阅 6 切片（`board`/`sessions`/`collab`/`inbox`/`ops`/`farm`），视图直读不可变切片不维护本地业务影子库；`bridge/optimistic.go` 管理乐观意图生命周期，待 `slice.seq >= reply.seq` 结算防回弹。
- **显式状态机**：看板拖拽与选择收敛在 `board_fsm.go`；会话折叠、工单阶段与收件箱由 `internal/core/` 纯函数计算，消除非法组合态。
- **响应式降级**：`< 640px` Rail 缩放并隐藏文字；`< 680px` 档案页隐藏右侧次要列；`< 768px` 多栏详情退化单栏切换；`< 1040px` 工作区自动隐藏右检查器。

## 6.4 快捷键与容灾机制

- **快捷键**：覆盖全局导航、`?` 呼出快捷键速查表、`Esc` 逐层关闭（由 `layer_stack.go` 托管）、工作区与终端专属热键、农场 `1..4` 切时光与 `Space` 开关细雨。
- **启服与容灾**：后台异步起内置服务端，前台展示开场进度，失败切明确错误页；写操作带 `requestKey`/`sendKey` 防重放；断线重连按序号缝合最近 `240` 步日志，额度不足同步告警。
