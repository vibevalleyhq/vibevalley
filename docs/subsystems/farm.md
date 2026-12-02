# 农场的皮

农场（`apps/mac/src/diorama`）在原生应用中按独立切片（`FarmFrame` 与 `board`/`sessions`/`inbox`/`collab`）渲染 3D Papertrails 纸雕江南院落（`apps/mac/crates/diorama`，素材在 `assets/diorama/`），只读服务端状态。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3D 纸雕庭院（`vibevalley-diorama` `wgpu` + WGSL、光影、掀顶、拾取、寻路）、开场画（`OpeningView`）、偶人走位、农场手机与 `DioramaEvent` 分发 | 庄稼与木牌计算（[游戏](docs/subsystems/game.md)）、阶段流转（[帮工](docs/subsystems/session.md)、[工单](docs/subsystems/issue.md)）、收件箱（[收件箱](docs/subsystems/core.md#收件箱)）、渲染物理（[纸雕渲染与光影](docs/design/04-motion-and-pixel-rendering.md)）、窗口路由（[客户端](docs/subsystems/app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `apps/mac/crates/diorama/`、`apps/mac/src/diorama/{frame.rs,scene.rs,view/}` | `vibevalley-diorama`（VVM2/`.vvtex`/`DioramaWorld`/弹簧骨骼/过桥寻路/DoF）；`frame.rs` 合并五路切片；`DioramaScene` 映射 `YardSnapshotSync` 并节流（交互 `16ms`/空闲 `66ms`/失活 `0 FPS`）；`DioramaView` 经 `FrameSurface::paint_bgra_frame` 与 `frame_gen` 去重写入 GPUI `DynamicTexture` |
| `apps/mac/src/diorama/{phone.rs,opening.rs}`、`apps/mac/ui/farm/PhoneGames.tsx`、`apps/mac/src/{assets.rs,audio/}`、`apps/mac/ui/infra/sound.ts`、`design/{sync-assets.sh,diorama.sh}` | 农场手机与 5 款小游戏；`OpeningView`；32 kHz 实时 WAV 合成器（无音频文件，经 `host.playSound`）与从 `vibevalley-assets` 同步运行包至 `assets/diorama/` |

## 模型和不变量

- **单向只读，一地一活跃工单（`plot_key_of`）**：业务数据每帧取自五路切片，成就按需调 `game.achievement.list`。西岸村落默认 3×3（9 块），动态扩缩至最多 24 块（`MAX_FARM_STATIONS = 24`：3×3/3×5/4×6，均在 `LandZone::WestFarm`，不改 `MAX_RUNNING = 6`）。`plot_of` 经 `map_issue_to_plot_stage` 映射：

| `Issue.stage` | `Crop` | 木牌提示 |
|---|---|---|
| `working`（初到/未改/已改/跑命令） / 返工 | `seeded`/`sprout`/`leafy`/`flowering` / `weeds` | 重试中 / `除草中 N` |
| `asking` / `reviewing`（待验/已验） | `dry` / `flowering` 或成熟作物 | `等你回答` / `等你验收`·`可收获` |
| `stuck`（`conflict`/`failed`/`interrupted`/`quiet`） | `withered` / 原样 / `dry` | `有冲突` / `有虫` / `停在半路` / `没动静` |

- **偶人、视角、交互与手机**：`place_of_action` 驱动偶人去书屋（读/搜）、工坊（命令/MCP）、电台（联网）、长椅（等待）或地边。支持 `Village`/`Town`/`Overview` 与 `Dawn`/`Noon`/`Dusk`/`Night`（`1..4` 或 `diorama_clock`）；点建筑掀顶聚焦，点待验收地块跳 `/issues/:id`，其余开详情/浇水，点空地 `sow`，右击有工作目录地块开终端，点偶人开 `helper`，点小摊开 `shop`（已购摆件经 `FarmView.decorations` 入场）。按 P 开合手机（5 款小游戏，棋盘与最高分仅在当前页面会话保留）。
- **帧管线与素材**：`DioramaWorld::step` 经 `spawn_blocking` 离屏渲染并去重上传 `DynamicTexture`；`DioramaEvent` 交 `Shell::on_diorama_event`（`apps/mac/src/shell/host_bridge/mod.rs`）；源与成品目录由 `VIBEVALLEY_ASSETS_REPO`/`VIBEVALLEY_ASSETS` 指定。

## 为什么这样

- **农场隐喻映射异步状态 + 全原生 Papertrails 单轨**：业务真相留服务端、长交互交工作台，不再维护 2D Web 像素回退路径。
- **验证**：`cargo test -p vibevalley-mac -p vibevalley-diorama`；真机照 [验收的应用分册](.agents/skills/vv-acceptance/references/app.md) 用 `diorama:farm` / `diorama_clock` / `shot` 截图。
