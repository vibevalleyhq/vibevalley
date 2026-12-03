# 第四篇：动效物理学、3D 纸雕渲染与光影系统

工作台微交互保持克制；原生 Papertrails 纸雕农场采用纯 Rust `wgpu` + WGSL 立体纸雕渲染、昼夜光影与偶人物理引擎。

## 4.1 工作台微交互约束

- 工作台过渡属性应限于 `colors`、`opacity`、`transform` 及小部件尺寸，不应在大型表格或滚动列表使用 `transition-all`。
- 工作区外壳（`apps/mac/ui/workspace/`）与工作台共用 `nsh.json` 的 `transition duration-120 ease-out`，由 `nsh` 运行时统一遵循系统减弱动态设置；耗时读秒按 `100ms` 节拍刷新。

## 4.2 Rust 3D 纸雕管线与光影开场

- **编译产物与离屏渲染（`apps/mac/crates/diorama/`、`apps/mac/src/diorama/scene.rs`、`apps/mac/src/diorama/view/`）**：`vibevalley-assets` 经 `design/diorama.sh` 编译并同步 `manifest.json`、`meshes.bin`（VVM2 网格）、`lights.json`、`foley.json` 与 `print/`、`stock/` 贴图至 `assets/diorama/`。`DioramaScene` 在 `spawn_blocking` 后台线程执行 `wgpu` + WGSL 阴影、主体着色与移轴景深，输出 BGRA 像素并经 `FrameSurface::paint_bgra_frame` 按帧号去重上传；镜头运动上限 `1280 × 832 px`，停稳 `300 ms` 后按窗口密度重绘（上限 `2048 × 1312 px`）；节流分交互 `16ms`、空闲 `66ms`、失活 `0 FPS`；关闭动效时镜头、合页与光照直达目标态。
- **昼夜时光与掀顶（`assets/diorama/lights.json`）**：`TimeOfDay` 四档（`Dawn`/`Noon`/`Dusk`/`Night`）默认取 `wall_clock_time_of_day()`，支持快捷键 `1..4` 或 `diorama_clock` 切换；点建筑或按 `Space` 平滑掀顶聚焦，`Esc` 退出。
- **开场欢迎画（`apps/mac/src/diorama/opening.rs`）**：`OpeningView` 按本机小时加载 `assets/brand/opening-{morning,day,night}.webp`（`05..09` 清晨、`10..17` 白日、其余夜晚），经 GPUI `img(Arc<RenderImage>).object_fit(ObjectFit::Cover)` 全幅绘制，弱引用缓存在退出后立即回收显存，底部叠放暖纸进度条与阶段文案。

## 4.3 偶人运动与农庄手机

- **寻路与弹簧偶人（`apps/mac/src/diorama/frame.rs`、`scene.rs`）**：`DioramaWorld` 按切片动作 `place_of_action`（`read_file`/`search` 去书屋、`run_command`/`mcp` 去工坊、`web` 去信号塔、`wait` 去长椅，其余留地块旁）驱动偶人沿石径与拱桥移动，带弹簧摇摆与到站停驻。
- **农庄手机（`apps/mac/src/diorama/phone.rs`、`apps/mac/ui/farm/FarmPhone.tsx`）**：左下手机管理实时来电（`20s` 响铃窗口、最多 `40` 条通话回溯），宽屏可展开频道与 5 款掌机小游戏（`blocks`/`sokoban`/`dino`/`bugs`/`merge`）。
