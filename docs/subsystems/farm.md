# 赛博江南农场与游戏规则

农场与游戏子系统把研发交付单向映射为成长账本与 3D 庭院：`internal/game` 与 `internal/server/svc/game` 结算账本与小摊；`gui/engine` 在桌面端与移动端渲染 16×16 Low-Poly 赛博江南机房院落。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 账本落盘（`domain_kv` `game/ledger`）与纯函数折叠（金币、XP 等级、连胜、成就、每日任务与小摊） | 工单状态机、验收与 PR/MR 完成判定（[issue.md](issue.md)） |
| 交付事实到 `FarmFrame` 与 `GameEffect`（独立 `farm` 切片）的派生 | Git 仓库挂载与提交扫描（[repo.md](repo.md)） |
| `gui/engine` 等距 3D 引擎（正交投影、低模、Flat Shading 昼夜光照、画家深度排序、Grid A* 寻路与拾取） | 执行会话生命周期与队友档案（[session.md](session.md)） |
| 农场画布挂载、庭院 HUD、点击转交与 `pkg/audio` 程序化 WAV 音效合成 | 6 路 `StateFeed` 与窗口外壳路由（[core.md](core.md)、[app.md](app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/game/`、`internal/server/svc/game/` | 纯函数账本/等级/连胜/每日任务/小摊/`FarmFrame` 计算，仅依赖 `store.KVService` 与 `StateFeed` 的游戏服务 |
| `gui/engine/`（`math3d`、`mesh`、`render`、`input`） | 零 `internal/` 依赖的纯 Go 3D Low-Poly 引擎内核（`cmd/ward` 拦截反向依赖） |
| `gui/components/blocks/farm_canvas.go`、`gui/pages/farm/` | 只读切片到 `engine.World` 同步投影、MyGo GPU 矢量画布挂载、HUD 与交互路由 |
| `pkg/audio/` | 零外部音频文件依赖的实时程序化 WAV 合成器与 DSP 混音 |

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

- **单向只读订阅、业务零侵入**：`svc/game` 与 `gui/engine` 单向消费交付事实与只读切片；核心业务包不应导入 `game` 或泄漏种地隐喻。账本读写不阻塞工单、会话与频道主事务。
- **只奖真实交付、小摊不卖算力**：仅工单完成、PR 合入或父子工单完成才发金币、XP、连胜与收成计数；对话轮数、命令次数与 Token 消耗不计奖，任一轮 `failed` 连胜归零。田头小摊（`ShopCatalog`）仅售纸灯笼、竹凳、水畔茶亭等摆件与工单模板，不售并发上限或加速道具。
- **确定性账本与独立 `farm` 切片**：账本（金币、XP、最高连胜、已购项、计数与摆件坐标）存于 `domain_kv`（`game/ledger`）。`internal/game` 纯函数折算等级曲线、每日任务与作物阶段，经 `farm` 切片（`SliceMaskFarm`）增量推送，不触发业务切片重算。
- **一地一单拓扑与过桥寻路**：16×16 院落中央由水冷渠隔开、单座石拱桥连通，最多排 24 块机架地。活跃工单阶段映射为低模作物态（播种、生长、开花、缺水待答、草、故障虫害、待收）；帮工按会话状态经 Grid A* 过桥往返马头墙机房书屋、木构工坊与对应地块。
- **程序化低模、矢量直绘与只读交互**：`gui/engine/mesh` 解析 `.obj` 并内置江南机房低模。引擎每帧复用几何队列，经 `mygo/ui.Painter` 直绘硬件矢量面片（零 CPU 像素回拷，适配 Retina）。点击水冷渠触发正弦波纹、锦鲤惊散与水温浮标；点击地块、帮工或建筑仅播本地反馈或交外壳跳转工单与会话，不直改业务状态。

## 为什么这样

- **确定性账本加纯函数派生**：改奖励数值、等级阈值或摆件模型时不必写表迁移，开机重折账本即可对齐新规则。
- **独立 `gui/engine` 四子包矢量 3D 内核**：守住 `CGO_ENABLED=0` 与零 `internal/` 耦合，桌面农场、移动农场与笔记动态封面共用同一 3D 管线。

## 怎么验证

- `go test ./internal/game/... ./internal/server/svc/game/... ./gui/engine/... ./gui/pages/farm/... ./pkg/audio/...`
- `go run ./cmd/ward all`
