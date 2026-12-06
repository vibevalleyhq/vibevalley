# 农场的皮

农场（`apps/mac/src/diorama`）在原生应用中按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染纯 Rust 2:1 等距像素风江南庭院，严格只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 2:1 等距像素庭院（`PixelRenderer` 静态 G-buffer 缓存 + 延迟 2D 光照 + 紧凑泛光、掀顶内景、拾取、寻路）、开场画、小人走位、农场手机与 `DioramaEvent` 分发 | 庄稼与账本规则（[游戏](docs/subsystems/game.md)）、工单/会话状态（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)）、渲染色彩细则（[纸雕渲染与光影](docs/design/04-motion-and-pixel-rendering.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `v/pixel/`、`v/diorama/` | 零依赖纯 Rust 2:1 等距像素引擎（`v-pixel`：G-buffer / 接触 AO 与方向投射阴影 / 延迟 2D 光照 / ACES / 泛光 / 粒子与镜头震动 `FxSystem` / 天气系统 `WeatherKind`）与江南水乡场景、动物队友（雨天油纸伞）、动态地块、导航寻路与彩蛋互动（`v-diorama`） |
| `apps/mac/src/diorama/`、`apps/mac/src/audio/` | 五路切片合并、`DioramaScene` 首帧零空白渲染、可点击跳转小地图、天气切换、拍照模式、WASD/快捷键控制与 `OpeningView` / 农场手机；32 kHz 程序化 WAV 音效合成器 |

## 渲染与交互主线

```mermaid
flowchart LR
  Slices["5 Slices (FarmFrame + board/sessions/inbox/collab)"] --> Scene["DioramaScene (16ms active / 66ms idle / 0 FPS hidden)"]
  Scene -->|"spawn_blocking"| World["PixelRenderer (pure-Rust 2:1 iso deferred 2D)"]
  World -->|"frame_gen dedup"| Tex["GPUI DynamicTexture"]
  Tex -->|"click / right-click"| Evt["DioramaEvent -> Shell::on_diorama_event"]
```

## 模型和不变量

- **单向只读、一地一活跃工单**：业务真相每帧只读服务端切片；西岸村落按活跃数动态扩缩（3×3 → 最多 24 块，`MAX_RUNNING = 6` 不变）；工单阶段映射为作物状态（播种/生长/开花/缺水/除草/枯萎），像素帮工按动作去书房/工坊/电台/市集/地边。
- **零外部包依赖与帧去重**：场景几何与像素材质完全由 `v-diorama` 程序化生成（不依赖 `wgpu` 或磁盘模型包）；`PixelRenderer` 缓存静态庭院 G-buffer，静止帧按 `frame_fingerprint` 零渲染，失活窗口休眠释放缓冲。
- **交互转交工作台**：点地块/小人/建筑/小摊经统一 2:1 等距投影拾取并经 `DioramaEvent` 交给外壳路由对应页面或终端，农场自身不改业务数据；支持点击三花猫/水井/运河乌篷船/水车/凉亭触发即时像素特效，以及 `E` 切晴/樱/雨（天空云层与雨势渐进过渡）、`T` 开启昼夜流光延时、`M` 小地图点选跳转、`F` 拍照模式、`Space` 掀顶、`WASD`/方向键漫游、`P` 开合农场手机；6 位动物队友按真实行进方向呈现四向（正/背/左/右）侧身跨步动画。

## 为什么这样

- **精致像素风 + 零 GPU 开销单轨**：纯 Rust 延迟 2D 光照兼顾晨/午/暮/夜光影氛围与毫秒级 CPU 帧时、极低内存占用，告别 3D `wgpu` 与外置大体积资源包负担。

## 怎么验证

- `cargo test -p v-diorama -p vibevalley-mac diorama`；真机按 [应用验收](.agents/skills/vv-acceptance/references/app.md) 用 `shot` 实机截图验收。
