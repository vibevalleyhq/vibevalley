# 赛博江南农场与游戏规则

农场与游戏子系统把研发交付单向映射为成长账本与 3D 庭院：`internal/game` 与 `internal/server/svc/game` 结算账本与小摊；`gui/engine` 在桌面与移动端渲染 16×16 机房院落。桌面农场还展示两岸茶山、河埠和沿江码头。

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
  Sync --> Render["mesh -> helper pose / crop wind -> render.Flush (GPU instances / paths)"]
  Render --> Pick["input.Picker (Water Ripple/Koi · Plot/Helper -> Workbench Route)"]
```

## 模型和不变量

- **场景与工单**　桌面最多展示两个真实工单入口。待答地块的投影标签优先占一个位置，须在农场和看板切片中匹配同一工单 ID。底部 HUD 从看板补充执行中、待答复、待验收或受阻的其他工单。点击入口跳至对应详情，返回复用原场景。无地块数据时，演示标签只选中地块，不占工单位置。
- **桌面控制栏**　左上显示金币、今日任务和小摊入口，中间切换视角或重置相机，右上切换时段与雨天，右下保留仓库与手机入口。农场面板变窄时，视角组移至左下，次要标签收为带提示的图标。
- **小摊与进度**　小摊打开时隐藏工单入口，只查询商店。目录独立滚动，购买后保留浏览位置。同步失败时显示错误并保留上次成功查询的商品。金币和任务计数取自 `Progress`，真实零值显示 0。缺少进度时金币显示「—」，缺少每日任务时收起任务计数。
- **单向只读订阅、业务零侵入**：`svc/game` 与 `gui/engine` 单向消费交付事实与只读切片；核心业务包不应导入 `game` 或泄漏种地隐喻。账本读写不阻塞工单、会话与频道主事务。
- **只奖真实交付、小摊不卖算力**：仅工单完成、PR 合入或父子工单完成才发金币、XP、连胜与收成计数；对话轮数、命令次数与 Token 消耗不计奖，任一轮 `failed` 连胜归零。田头小摊（`ShopCatalog`）仅售纸灯笼、竹凳、水畔茶亭等摆件与工单模板，不售并发上限或加速道具。
- **确定性账本与独立 `farm` 切片**：账本（金币、XP、最高连胜、已购项、计数与摆件坐标）存于 `domain_kv`（`game/ledger`）。`internal/game` 纯函数折算等级曲线、每日任务与作物阶段，经 `farm` 切片（`SliceMaskFarm`）增量推送，不触发业务切片重算。
- **地块和通道**。16×16 院落的两岸由一座石拱桥连接，初始 6 块机架地，最多 24 块。井和果车只在空地出现，地块和摆件优先占位。Grid A* 按机架、建筑与摆件的占地选择落脚点，等成本时优先少转弯。过桥分向，停靠点错开，窄道相遇时退至岔路再恢复原任务。相同 ID 的帮工在任务与布局不变时保留行程。
- **角色与道具**。桌面和移动端按实际帧间隔推进，重绘同一帧不重复计时。步相跟随行走距离，腿部双段逆运动学让双脚分别踩上桥阶，桥栏与角色按深度排序。书、包裹、茶杯、终端和水壶跟随手部。浇水需要抵达、朝向地块且距离足够近。当前服务端快照未提供地块时，庭院沿用演示角色与作物，真实工单入口来自看板。
- **程序化低模和分层缓存**。各视图共享静态网格。GPU 按深度排序后分批绘制凸面，软件绘制和非凸面沿用路径填充。远山、河岸倒影、地形、建筑、机架、土壤和静止作物绘入底图，建筑与树木的投影跟随时段光向。水车、水花、锦鲤、船、随风摆动的作物与帮工按帧绘制，靠近作物的柳枝参与前景深度排序。紫花豆、水稻、荷花、金桔和山茶按顶点高度弯曲，根部、水面与竹架保持固定。静止画面第二帧起可复用整帧。底图和整帧按物理像素缓存，倍率最高 2 倍，单张不超过 3840×2160 像素总量和 4096 像素边长。描边、雨丝和浮签保持窗口逻辑尺寸。MyGo 在同一帧扩容路径遮罩并重绘时，引擎重新录制该帧内生成的画布，避免首帧地面缺失。
- **视角和交互**。桌面全景展示山谷，点击茶山梯田或河埠楼阁可看近景，村落对准书屋与月洞门，工坊对准机架地。外景仅供浏览，耕作和寻路仍限院内。移动端与笔记封面沿用小院视图。绘制、拾取和桌面待答标签共用相机投影。点击帮工可短暂查看剩余路线。点击水渠会触发双层水纹、锦鲤避让与水温提示，桥船遮挡波纹。点击花叶按当前风动轮廓选中地块，照料与收获特效只改变本地展示。

## 为什么这样

- **确定性账本加纯函数派生**：改奖励数值、等级阈值或摆件模型时不必写表迁移，开机重折账本即可对齐新规则。
- **独立 `gui/engine` 四子包矢量 3D 内核**：守住 `CGO_ENABLED=0` 与零 `internal/` 耦合，桌面农场、移动农场与笔记动态封面共用同一 3D 管线。

## 怎么验证

- `go test ./internal/game/... ./internal/server/svc/game/... ./gui/engine/... ./gui/pages/farm/... ./pkg/audio/...`
- `go run ./cmd/ward all`
