# 第四篇：动效物理学、像素农场渲染与光影系统

工作台微交互保持克制；原生像素农场采用纯 Go Pixelcore 2:1 等距像素延迟光照、昼夜调色板与小人寻路引擎（零 CGO、零外部二进制场景包）。

## 4.1 工作台微交互约束

- 工作台过渡属性限于颜色、透明度、位移及小部件尺寸，不在大型表格或滚动列表上做全属性动画。
- 外壳与工作台共用 `120ms`/`180ms`/`280ms` 缓动曲线，统一遵循系统减弱动态设置与 `VIBEVALLEY_NO_ANIMATION=1`；耗时读秒按 `100ms` 节拍刷新。

## 4.2 纯 Go Pixelcore 像素管线与程序化开场

- **纯 Go 延迟光照与最近邻放大（`kit/pixel/`、`internal/desktop/views/farm.go`）**：场景在 `480 × 270` 艺术像素 `GBuffer`（`gbuf.go`：albedo/depth/normal/occ/emissive/material/AO）上绘制江南马头墙书屋、木构工坊、电台塔、拱桥、河道乌篷船与动态地块（6..24 块）；经 2D 阴影步进、点光源（`light.go`）、辉光与 Oklab Bayer 抖动调色板（`palette.go`）收敛后，按最近邻整数倍放大为 RGBA 帧并按 `frame_gen` 去重上传至 MyGo GPU 纹理；节流分交互 `16ms`、空闲 `66ms`、失活 `0 FPS` 并休眠释放缓冲；关闭动效时直达稳态。
- **四档时光与细雨（`kit/pixel/mood.go`）**：四档时光（`Dawn`/`Noon`/`Dusk`/`Night`）默认取本机时间，支持快捷键 `1..4` 切换；按 `Space` 或点工具栏切换像素细雨。
- **程序化开场画**：启动就绪前按本机时段实时生成 2× 锐利像素开场画并叠放进度条与阶段文案，退出后立即回收缓冲。

## 4.3 小人运动与农庄手机

- **寻路与像素小人（`kit/pixel/world.go`、`kit/pixel/scene.go`）**：按切片动作（`read_file`/`search` 去书屋、`run_command`/`mcp` 去工坊、`web` 去信号塔、`wait` 去长椅，其余留地块旁）驱动小人沿等距格网与拱桥移动，带步态帧、拟音（`foley.go`）与到站停驻。
- **农庄手机（`internal/desktop/views/farm.go`）**：左下手机管理实时来电（`20s` 响铃窗口、最多 `40` 条通话回溯），宽屏可展开频道与内置掌机小游戏（状态仅留当前会话）。
