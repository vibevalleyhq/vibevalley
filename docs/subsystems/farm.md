# 赛博江南农场与游戏规则

农场与游戏子系统将真实研发交付单向映射为确定性成长账本与 3D 庭院反馈：`internal/game` 与 `internal/server/svc/game` 结算金币、经验等级、连胜、每日任务、成就与田头小摊，纯 Go 引擎 `gui/engine` 在 MyGo GPU 桌面端与移动端原生渲染 16×16 Low-Poly 赛博江南机房院落。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 游戏账本持久化（`domain_kv` `game/ledger`）与纯函数折叠（金币、XP 等级、连胜、成就计数、每日任务与田头小摊购买） | 工单状态机、验收评审与 PR/MR 结清判定（[工单、定时与 PR 交付](issue.md)） |
| 工作台事实到 `FarmFrame` 与 `GameEffect`（独立 `farm` 切片）的确定性派生 | 物理 Git 仓库挂载与提交活动扫描（[项目与代码仓库](repo.md)） |
| `gui/engine` 纯 Go 3D Low-Poly 等距引擎（正交投影、`.obj` 与程序化江南机房低模、Flat Shading 昼夜光照、画家深度排序、水冷渠波纹/锦鲤、Grid A* 过桥寻路与等距拾取） | 执行会话生命周期与队友档案配置（[会话、队友与运行机](session.md)） |
| 桌面/移动端农场画布挂载、庭院 HUD、点击事件转交与 `pkg/audio` 实时程序化 WAV 音效合成 | 6 路 `StateFeed` 推流底座与窗口外壳路由（[核心状态](core.md)、[客户端外壳](app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/game/`、`internal/server/svc/game/` | 纯函数账本/等级/连胜/每日任务/小摊目录/`FarmFrame` 计算，以及仅依赖 `store.KVService` 与 `StateFeed` 的隔离游戏服务 |
| `gui/engine/`（`math3d`、`mesh`、`render`、`input`） | 零 `internal/` 依赖的纯 Go 3D Low-Poly 引擎内核（由 `cmd/ward` 静态强拦反向依赖） |
| `gui/components/blocks/farm_canvas.go`、`gui/pages/farm/` | 多路只读切片到 `engine.World` 的同步投影、MyGo 原生 GPU 矢量画布挂载、HUD 与交互路由 |
| `pkg/audio/` | 零外部音频素材依赖的实时程序化 WAV 合成器与 DSP 混音 |

## 结算与渲染主线

```mermaid
flowchart LR
  Facts["Real Delivery Facts (Issue Done / PR Merged / Commits)"] --> Game["svc/game (domain_kv game/ledger) + internal/game"]
  Game -->|"SliceMaskFarm"| Slices["FarmFrame + board/sessions/inbox/collab slices"]
  Slices --> Sync["SyncFarmFrame -> gui/engine.World (16x16 + Grid A*)"]
  Sync --> Render["math3d -> mesh -> render.Flush (mygo/ui.Painter FillPath)"]
  Render --> Pick["input.Picker (Water Ripple/Koi · Plot/Helper -> Workbench Route)"]
```

## 模型和不变量

- **单向只读订阅、核心业务零侵入**：`svc/game` 与 `gui/engine` 严格单向消费业务交付事实与只读切片，核心业务包严禁导入 `game` 或泄漏种地隐喻（代码与协议层始终保持真实研发概念）；游戏账本读写绝不阻塞工单、会话或频道主事务。
- **只奖真实交付，小摊绝不售卖算力特权**：金币、XP、连胜与收成计数仅在工单真实完成、PR 合入或父子任务结清时发放，对话轮数、命令执行次数与 Token 消耗一律不计奖（任一执行轮次 `failed` 连胜立即归零）；田头小摊（`ShopCatalog`）仅售江南纸灯笼、竹凳、水畔茶亭等庭院摆件与工单模板，不售并发槽位或加速道具。
- **确定性账本与独立 `farm` 切片隔离**：账本（金币、XP、最高连胜、已购清单、计数与庭院摆件坐标）事务性存储于 `domain_kv`（`game/ledger`），等级曲线、每日任务进度与地块作物阶段全由 `internal/game` 纯函数确定性折算，并经独立 `farm` 切片（`SliceMaskFarm`）增量推送，不触发高频业务切片重算。
- **一地一单庭院拓扑与过桥寻路**：16×16 院落中央由水冷渠分隔两岸、仅由石拱桥连通，最多动态排布 24 块机架地块；活跃工单阶段一一映射为低模作物生长态（播种、生长、开花、缺水待答、杂草、故障虫害、待收），队友小人按会话状态经 Grid A* 过石拱桥往返马头墙机房书屋、木构工坊与对应地块。
- **零外部二进制重资产、硬件矢量直绘与安全交互边界**：`gui/engine/mesh` 同时支持 `.obj` 解析与内置程序化江南机房低模库，每帧复用几何队列直接经 `mygo/ui.Painter` 硬件矢量面片绘制（零 CPU 像素缓冲回拷，原生适配高分 Retina）；点击水冷渠触发正弦波纹、锦鲤惊散与水温浮标，点击地块、小人或建筑仅执行本地照料反馈或交外壳跳转对应工单/会话，农场视图自身不直接改写业务库状态。

## 为什么这样

- **确定性账本 + 纯函数派生视图**：调整奖励数值、等级阈值或摆件模型时无需编写破坏性表迁移，开机按账本重折即可无损对齐新规则。
- **独立 `gui/engine` 四子包矢量 3D 内核**：严守 `CGO_ENABLED=0` 与零 `internal/` 耦合，让桌面端农场、移动端农场与笔记动态封面复用同一套轻量 3D Low-Poly 渲染管线。

## 怎么验证

- `go test ./internal/game/... ./internal/server/svc/game/... ./gui/engine/... ./gui/pages/farm/... ./pkg/audio/...`
- `go run ./cmd/ward all`
