# 农场的皮

农场（`internal/desktop/views/farm.go` + `kit/pixel/`）在 MyGo GPU 桌面端按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染纯 Go Pixelcore 2:1 等距像素江南院落，严格只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 2:1 等距像素庭院（纯 Go `kit/pixel` 延迟光照、Oklab Bayer 调色板、拾取、寻路）、程序化像素开场画、小人走位、农场手机与场景事件分发 | 庄稼与账本规则（[游戏](game.md)）、工单/会话状态（[工单](issue.md)、[帮工](session.md)）、像素渲染细则（[像素渲染与光影](../design/04-motion-and-pixel-rendering.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `kit/pixel/` | 纯 Go Pixelcore 像素世界（480×270 艺术像素画布 + 最近邻放大）、延迟光照、GBuffer 与 16-bit 拟音 |
| `internal/desktop/views/farm.go`、`internal/core/farm_frame.go` | 五路切片合并、MyGo 帧上传与点击路由分发 |
| `kit/audio/` | 实时程序化 WAV 音效合成器与 DSP 混音 |

## 渲染与交互主线

```mermaid
flowchart LR
  Slices["5 Slices (FarmFrame + board/sessions/inbox/collab)"] --> View["views/farm.go (active / idle / 0 FPS hidden)"]
  View --> World["kit/pixel World + Renderer (pure Go 480x270)"]
  World -->|"frame_gen dedup"| Tex["MyGo GPU Texture (nearest-neighbor RGBA)"]
  Tex -->|"click / right-click"| Evt["FarmEvent -> Shell Navigation"]
```

## 模型和不变量

- **单向只读、一地一活跃工单**：业务真相每帧只读服务端切片；庭院按活跃数动态扩缩（6 → 最多 24 块，`MAX_RUNNING = 6` 不变）；工单阶段映射为作物状态（播种/生长/开花/缺水/除草/枯萎），像素小人按动作去书屋/工坊/电台/长椅/地边。
- **零外部二进制、同步渲染与帧去重**：`kit/pixel` 缓存静态 GBuffer 与 Oklab 调色板 LUT，跳过重复帧并按 `frame_gen` 上传纹理，失活窗口降为 0 FPS 并休眠释缓冲。
- **交互转交工作台**：点地块/小人/建筑/小摊经事件交给外壳路由对应页面或终端，农场自身不改业务数据；`1..4` 切晨/昼/暮/夜，`Space` 开关江南细雨，`P` 开合农场手机小游戏（状态仅留当前会话）。

## 为什么这样

- **农场隐喻映射异步状态 + 纯 Go 像素单轨**：零外部渲染引擎依赖，开机即出帧且清晰区分多帮工并行进度，长交互交工作台。

## 怎么验证

- `go test ./kit/pixel/... ./internal/core/... ./internal/desktop/views/...`；实机按 [应用验收](../../.agents/skills/vv-acceptance/references/app.md) 截图验收。
