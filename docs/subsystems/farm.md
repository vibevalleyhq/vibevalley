# 农场的皮

农场（`apps/mac/src/diorama`）在原生应用中按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染 3D Papertrails 纸雕江南院落，严格只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3D 纸雕庭院（`wgpu` + WGSL、光影、掀顶、拾取、寻路）、开场画、偶人走位、农场手机与 `DioramaEvent` 分发 | 庄稼与账本规则（[游戏](docs/subsystems/game.md)）、工单/会话状态（[工单](docs/subsystems/issue.md)、[帮工](docs/subsystems/session.md)）、渲染物理细则（[纸雕渲染与光影](docs/design/04-motion-and-pixel-rendering.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `apps/mac/crates/diorama/`、`apps/mac/src/diorama/` | `wgpu` 纸雕世界、五路切片合并、`DioramaScene` 节流渲染与 `OpeningView` / 农场手机 |
| `apps/mac/src/audio/`、`design/{sync-assets.sh,diorama.sh}` | 32 kHz 实时程序化 WAV 音效合成器；从 `vibevalley-assets` 同步运行包至 `assets/diorama/` |

## 渲染与交互主线

```mermaid
flowchart LR
  Slices["5 Slices (FarmFrame + board/sessions/inbox/collab)"] --> Scene["DioramaScene (16ms active / 66ms idle / 0 FPS hidden)"]
  Scene -->|"spawn_blocking"| World["DioramaWorld (wgpu offscreen)"]
  World -->|"frame_gen dedup"| Tex["GPUI DynamicTexture"]
  Tex -->|"click / right-click"| Evt["DioramaEvent -> Shell::on_diorama_event"]
```

## 模型和不变量

- **单向只读、一地一活跃工单**：业务真相每帧只读服务端切片；西岸村落按活跃数动态扩缩（3×3 → 最多 24 块，`MAX_RUNNING = 6` 不变）；工单阶段映射为作物状态（播种/生长/开花/缺水/除草/枯萎），偶人按动作去书屋/工坊/电台/长椅/地边。
- **离屏渲染与帧去重**：`DioramaWorld::step` 经 `spawn_blocking` 离屏绘制并按 `frame_gen` 去重上传 `DynamicTexture`，失活窗口降为 0 FPS。
- **交互转交工作台**：点地块/偶人/建筑/小摊经 `DioramaEvent` 交给外壳路由对应页面或终端，农场自身不改业务数据；按 P 开合农场手机小游戏（状态仅留当前会话）。

## 为什么这样

- **农场隐喻映射异步状态 + 全原生单轨**：一眼看清多帮工并行进度，长交互交工作台，不再维护 2D Web 回退路径。

## 怎么验证

- `cargo test -p vibevalley-mac -p vibevalley-diorama`；真机按 [应用验收](.agents/skills/vv-acceptance/references/app.md) 用 `diorama:farm` / `shot` 截图。
