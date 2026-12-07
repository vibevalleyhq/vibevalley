# 第四篇：动效物理学、像素农场渲染与光影系统

工作台微交互保持克制；原生像素农场采用纯 Rust Pixelcore 2:1 等距像素延迟光照、昼夜调色板与小人寻路引擎（零 `wgpu`、零外部二进制场景包）。

## 4.1 工作台微交互约束

- 工作台过渡属性应限于 `colors`、`opacity`、`transform` 及小部件尺寸，不应在大型表格或滚动列表使用 `transition-all`。
- 工作区外壳（`apps/mac/ui/workspace/`）与工作台共用 `nsh.json` 的 `transition duration-120 ease-out`，由 `nsh` 运行时统一遵循系统减弱动态设置；耗时读秒按 `100ms` 节拍刷新。

## 4.2 Rust Pixelcore 像素管线与程序化开场

- **纯 Rust 延迟光照与最近邻放大（`v/pixel/`、`apps/mac/src/hosted/adapters/diorama/`）**：场景在 `480 × 270` 艺术像素 `GBuffer`（albedo/depth/normal/occ/emissive/material/AO）上绘制江南马头墙书屋、木构工坊、电台塔、拱桥、河道乌篷船与动态地块（6..24 块）；经 2D 阴影步进、点光源、半分辨率辉光与 Oklab 32³ Bayer-4×4 抖动调色板收敛后，按最近邻整数倍放大为 BGRA8 并经 `FrameSurface::paint_bgra_frame` 按 `frame_gen` 去重上传；节流分交互 `16ms`、空闲 `66ms`、失活 `0 FPS` 并休眠释放缓冲；关闭动效时直达稳态。
- **四档时光与细雨**：`TimeOfDay` 四档（`Dawn`/`Noon`/`Dusk`/`Night`）默认取 `wall_clock_time_of_day()`，支持快捷键 `1..4` 或 `diorama_clock` 切换；按 `Space` 或点工具栏切换像素细雨。
- **程序化开场欢迎画（`apps/mac/src/shell/overlays/opening.rs`）**：`OpeningView` 按本机小时调用 `v_pixel::render_opening_bgra(tod, 960, 540)` 实时生成 2× 锐利像素开场画，经 GPUI `img(Arc<RenderImage>).object_fit(ObjectFit::Cover)` 全幅绘制，弱引用缓存在退出后立即回收内存，底部叠放像素描边进度条与阶段文案。

## 4.3 小人运动与农庄手机

- **寻路与像素小人（`v/pixel/src/world/sim.rs`、`apps/mac/src/hosted/adapters/diorama/scene.rs`）**：`DioramaWorld` 按切片动作 `place_of_action`（`read_file`/`search` 去书屋、`run_command`/`mcp` 去工坊、`web` 去信号塔、`wait` 去长椅，其余留地块旁）驱动小人沿等距格网与拱桥移动，带步态帧与到站停驻。
- **农庄手机（`apps/mac/src/hosted/adapters/diorama/phone.rs`、`apps/mac/ui/farm/FarmPhone.tsx`）**：左下手机管理实时来电（`20s` 响铃窗口、最多 `40` 条通话回溯），宽屏可展开频道与 5 款掌机小游戏（`blocks`/`sokoban`/`dino`/`bugs`/`merge`）。
