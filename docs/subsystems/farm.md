# 农场的皮

农场（`apps/mac/src/hosted/adapters/diorama`）在原生应用中按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染纯 Rust Pixelcore 2:1 等距像素江南院落，严格只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 2:1 等距像素庭院（纯 Rust `v-pixel` 延迟光照、Oklab Bayer 调色板、拾取、寻路）、程序化像素开场画、小人走位、农场手机与 `DioramaEvent` 分发 | 庄稼与账本规则（[游戏](docs/subsystems/game.md)）、工单/会话状态（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)）、像素渲染细则（[像素渲染与光影](docs/design/04-motion-and-pixel-rendering.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `v/pixel/`、`apps/mac/src/hosted/adapters/diorama/` | 纯 Rust Pixelcore 像素世界（480×270 艺术像素画布 + 最近邻放大）、16-bit 程序化 WAV 音效、五路切片合并与 `DioramaScene` / 农场手机 |
| `apps/mac/src/shell/overlays/opening.rs`、`v/audio/src/synth.rs` | 程序化像素开场画（`render_opening_bgra`）；32 kHz 实时程序化 WAV 音效合成器 |

## 渲染与交互主线

```mermaid
flowchart LR
  Slices["5 Slices (FarmFrame + board/sessions/inbox/collab)"] --> Scene["DioramaScene (16ms active / 66ms idle / 0 FPS hidden)"]
  Scene --> World["DioramaWorld + PixelRenderer (pure Rust 480x270)"]
  World -->|"frame_gen dedup"| Tex["GPUI DynamicTexture (nearest-neighbor BGRA)"]
  Tex -->|"click / right-click"| Evt["DioramaEvent -> Shell::on_diorama_event"]
```

## 模型和不变量

- **单向只读、一地一活跃工单**：业务真相每帧只读服务端切片；庭院按活跃数动态扩缩（6 → 最多 24 块，`MAX_RUNNING = 6` 不变）；工单阶段映射为作物状态（播种/生长/开花/缺水/除草/枯萎），像素小人按动作去书屋/工坊/电台/长椅/地边。
- **零外部二进制、同步渲染与帧去重**：`PixelRenderer` 缓存静态 GBuffer 与 Oklab `PaletteLut`，跳过重复帧并按 `frame_gen` 上传 `DynamicTexture`，失活窗口降为 0 FPS 并休眠释缓冲。
- **交互转交工作台**：点地块/小人/建筑/小摊经 `DioramaEvent` 交给外壳路由对应页面或终端，农场自身不改业务数据；`1..4` 切晨/昼/暮/夜，`Space` 开关江南细雨，`P` 开合农场手机小游戏（状态仅留当前会话）。

## 为什么这样

- **农场隐喻映射异步状态 + 纯 Rust 像素单轨**：零 `wgpu`/外部二进制包，开机即出帧且清晰区分多帮工并行进度，长交互交工作台。

## 怎么验证

- `cargo test -p v-pixel -p vibevalley-mac`；真机按 [应用验收](.agents/skills/vv-acceptance/references/app.md) 用 `diorama:farm` / `shot` 截图。
