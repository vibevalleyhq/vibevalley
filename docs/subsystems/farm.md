# 农场的皮

农场（`gui/desktop/views/farm.go`、`gui/components/biz/blocks/farm_canvas.go` + `gui/engine/`）在 MyGo GPU 桌面端与移动端按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染纯 Go `gui/engine` 3D Low-Poly 赛博江南机房院落，严格只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3D Low-Poly 等距庭院（`gui/engine/{math3d,mesh,render,input}`：正交等距投影、`.obj` 解析与程序化低模资产、画家深度排序与 Flat Shading 四档昼夜光照、动态水冷渠波纹与锦鲤交互、Grid A* 过桥寻路、等距拾取）与场景事件分发 | 庄稼与账本规则（[游戏](game.md)）、工单/会话状态（[工单](issue.md)、[帮工](session.md)）、动效与光影细则（[动效与渲染](../design/04-motion-and-pixel-rendering.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `gui/engine/math3d/` | 3D 向量、变换、包围盒与等距正交相机（`Project` / `ScreenToWorld`） |
| `gui/engine/mesh/` | Low-Poly 面片网格、Wavefront `.obj` 解析器与缓存的程序化江南机房低模套件（马头墙机房书屋、木构工坊、石拱桥、机架地块、多语言多阶段作物、低模小人与庭院装饰） |
| `gui/engine/render/` | 背面剔除、Flat Shading 四档昼夜/点光源光照、分层画家算法深度排序、`mygo/ui.Painter` 硬件矢量绘制与动态水冷渠（正弦波、点击波纹、锦鲤惊散） |
| `gui/engine/input/` | 屏幕到世界坐标反投影与多目标优先级等距拾取 |
| `gui/engine/` | `World`（16×16 网格、Grid A* 过石拱桥寻路、小人状态机、细雨与浮标）与 `Surface`（统一 MyGo 绘制与点击入口） |
| `gui/components/biz/blocks/farm_canvas.go`、`gui/desktop/views/farm.go` | `FarmFrame` 切片投影到 `engine.World`、MyGo 画布挂载、桌面/移动 HUD 与点击事件路由 |
| `kit/audio/` | 实时程序化 WAV 音效合成器与 DSP 混音 |

## 渲染与交互主线

```mermaid
flowchart LR
  Slices["5 Slices (FarmFrame + board/sessions/inbox/collab)"] --> Sync["blocks.SyncFarmFrame -> engine.World (16x16 + A*)"]
  Sync --> Engine["gui/engine (math3d -> mesh -> render.Flush)"]
  Engine -->|"mygo/ui.Painter FillPath"| GPU["MyGo Native GPU Surface (Desktop & Mobile)"]
  GPU -->|"OnPointer -> input.Picker"| Interact["Water Ripple/Koi · Plot Tend · Building/Helper"]
```

## 模型和不变量

- **单向只读、一地一活跃工单**：业务真相只读服务端切片；16×16 院落中央水冷渠由石拱桥唯一连通两岸，支持动态扩缩至最多 24 块机架地块；工单阶段映射为低模作物状态（播种/生长/开花/干枯缺水/杂草/故障虫害/收获），小人经 Grid A* 过桥往返书屋、工坊、拱桥与地块。
- **零外部二进制依赖、矢量原生渲染**：`gui/engine/mesh` 支持加载 `.obj` 模型并内置完整程序化低模库，直接经 `mygo/ui.Painter` 矢量面片硬件绘制（复用每帧队列与路径缓冲），消除 CPU 像素缓冲拷贝并保证 Retina 锐利度。
- **交互转交工作台**：点击水渠触发波纹、锦鲤惊散与水冷温度浮标；点击地块/小人/建筑触发选中照料或交由外壳路由，农场自身不改业务持久化状态。

## 为什么这样

- **统一收敛到 `gui/engine`**：以清晰的 `math3d / mesh / render / input` 四子包隔离 3D 引擎内核与业务外壳，零 `internal/` 依赖（`cmd/ward` 静态强拦），桌面端 Farm、移动端 Farm 与 Notes 封面共享同一套 3D Low-Poly 管线。

## 怎么验证

- `go test ./gui/engine/... ./internal/core/... ./internal/client/... ./gui/desktop/views/...`；实机按 [应用验收](../../.agents/skills/vv-acceptance/references/app.md) 截图验收。
