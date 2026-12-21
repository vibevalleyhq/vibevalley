# 第六篇：系统级桌面架构、全页面清单与状态机拓扑

VibeValley 在原生桌面进程（`cmd/vibevalley`）中集成 MyGo GPU 窗口外壳、工作台视图、纯 Go Pixelcore 像素农场、嵌入式终端，并联动 macOS Swift 刘海灵动岛（`apps/island`）。

## 6.1 桌面多载体宿主拓扑

| 宿主模块 | 位置与职责 | 通信 / 渲染 |
| --- | --- | --- |
| 主窗口外壳 `Shell` | `gui/desktop/`：根视图、菜单、热键、分屏工作区、像素农场、语音与 VDP 挂点 | MyGo GPU 根窗口，托管工作台与多窗格视图 |
| 进程内桥 `Bridge` | `internal/client/bridge/`、`internal/server/gateway/inproc.go`：命令调用、6 路切片订阅与实时流 | 进程内直连服务端，零 loopback HTTP 序列化；远程模式切 `bridge/remote.go`（Bearer + SSE） |
| 灵动岛 `apps/island` | `apps/island/Sources/{VibeValleyIsland,IslandCore}/`、`gui/host/island/` | 管道同步活跃状态；无框 `NSPanel`（`.nonactivatingPanel`、`canJoinAllSpaces`、`openWidth: 420`、`maxRows = 6`）；`VIBEVALLEY_NO_ISLAND` 禁用；点击跳工单 |
| 平台集成 `platform` | `gui/host/platform/`：应用图标、音频设备、外部编辑器、系统观察者、轻应用与自更新 | 纯 Go + `purego` 零 CGO 桥接 |

## 6.2 外框、角色、像素场景与全量路由

- **全局 Rail** 由 `gui/desktop/` 控制。头像进入总览，收件箱、频道、工单、项目、运行、笔记、素材、农场与运行环境、队友全部直接常驻左侧栏，设置在底部，无折叠「更多」菜单或固定/取消固定开关。调试入口按调试配置显示。
- **对象跳转与返回** 由 `gui/desktop/navigation.go` 绑定各页选择器。跨页链接通过 `OpenTarget` 定位实际对象，失效目标提示用户。每个窗口各自记录来源页、子路由和选中对象。详情或页顶返回键恢复来源，筛选、草稿和滚动位置由原页保存。主动切换一级入口会重置返回路径。
- **三类角色**：用户（`Owner`）在工作台发需求/审批、在农场切视角与操控手机；助手（`Orchestrator`）置顶于档案与频道、在农场以江南像素小人现身；帮工（`Worker`）执行工单并输出轨迹、在农场化作像素小人穿梭于地块/书屋/工坊/信号塔。
- **原生 3D Low-Poly 场景（`gui/pages/farm/farm.go`、`gui/engine/`）**：同步渲染动态 6..24 机架地块、4 档时光、细雨、动态水冷渠点击交互与小人过桥寻路。

### 工作台全量视图（`gui/desktop/registry.go`）

| 路由 | 视图目录（`gui/pages/` 下） | 页面与功能 |
| --- | --- | --- |
| `/dashboard`、`/dashboard/retro`、`/dashboard/runs` | `dashboard` | 总览、复盘与运行记录 |
| `/inbox` | `inbox` | 工单提醒、频道提及与待批事项 |
| `/channels`、`/channels/:id` | `channels` | 频道列表、消息流、斜杠命令与提及 |
| `/board`、`/board/:id` | `board` | 工单视图、详情、差异审查与交付 |
| `/projects`、`/projects/:id` | `projects` | 仓库、对话、Git 差异与嵌入式终端 |
| `/sessions`、`/sessions/:id` | `sessions` | 运行轨迹、待批审批、时间线与子线程 |
| `/media` | `media` | 素材库与灯箱 |
| `/notes`、`/notes/:id` | `notes` | 文档、表格、白板与媒体 |
| `/agents`、`/runtimes` | `agents`、`runtimes` | 档案配置与环境探针 |
| `/story` | `story` | 组件目录与交互工作台 |
| `/farm` | `farm` | 农场场景与农庄手机 |
| `/settings`、`/dev` | `settings`、`dev` | 分区设置与调试工具 |

## 6.3 单向状态、显式状态机与响应式断点

- **单向切片与幂等写入**：`internal/client/bridge/bridge.go` 独立订阅 6 切片（`board`/`sessions`/`collab`/`inbox`/`ops`/`farm`），经 `gui/state.Store`（`SyncSignalsFromBridge`）驱动 Solid-2 细粒度信号，视图直读不可变切片不维护本地业务影子库；写操作统一经 `CallOp`/`CallOpVoid` 与 `requestKey`/`sendKey` 幂等提交，待 `slice.seq >= reply.seq` 收敛防回弹。
- **显式状态机**：看板拖拽与选择收敛在 `gui/pages/board/fsm.go`；会话折叠、工单阶段与收件箱由 `internal/core/` 纯函数计算，消除非法组合态。
- **响应式降级**：窗口宽度低于 `1080px` 收起右分屏，低于 `860px` 时 Rail 从 `76px` 缩至 `52px` 并隐藏文字；`< 680px` 档案页隐藏右侧次要列；`< 768px` 多栏详情退化单栏切换；项目区按缩放后的可用宽度布局，低于 `1100px` 时检查器按需以抽屉打开，宽窗可停靠。新会话默认收起检查器。

## 6.4 快捷键与容灾机制

- **全局快捷键** 用 `⌘0…9` 依次进入总览、频道、工单、项目、运行、笔记、素材、农场、运行环境和队友。`⌘I` 进入收件箱，`⌘,` 进入设置，`?` 打开速查表。农场用 `1…4` 切时光、`Space` 开关细雨。
- **查找与切换** 用 `⌘K` 检索命令与对象（可输入 `#工单号`），`⌘J` 在原页快切频道与会话。确认后才打开目标，只有显式选择私聊才创建私聊。`Esc` 逐层关闭弹层并恢复输入焦点。
- **新建** 在笔记页按 `⌘N` 新建笔记，其他页新建对话。原生菜单随页面更新。笔记编辑器用 `⌘⇧K` 插入链接。
- **启服与容灾**：后台异步起内置服务端，前台展示开场进度，失败切明确错误页；写操作带 `requestKey`/`sendKey` 防重放；断线重连按序号缝合最近 `240` 步日志，额度不足同步告警。
