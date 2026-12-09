# 第四篇：动效物理学、像素农场渲染与光影系统

工作台微交互保持克制；原生像素农场采用纯 Go Pixelcore 2:1 等距像素延迟光照、昼夜调色板与小人寻路引擎（零 CGO、零外部二进制场景包）。

## 4.1 工作台微交互约束

- 工作台过渡属性限于颜色、透明度、位移及小部件尺寸，不在大型表格或滚动列表上做全属性动画。
- 外壳与工作台共用 `120ms`/`180ms`/`280ms` 缓动曲线，统一遵循系统减弱动态设置与 `VIBEVALLEY_NO_ANIMATION=1`；耗时读秒按 `100ms` 节拍刷新。

## 4.2 纯 Go Pixelcore 像素管线与程序化开场

- **纯 Go 3D Low-Poly 渲染管线（`gui/engine/`、`gui/desktop/views/farm.go`）**：16×16 等距江南赛博机房庭院在 `gui/engine/{math3d,mesh,render,input}` 上直接经 `mygo/ui.Painter` 绘制马头墙机房书屋、木构工坊、石拱桥、动态水冷渠、乌篷船与动态机架地块（6..24 块）；经背面剔除、Flat Shading 昼夜与点光源光照及分层画家算法排序输出矢量面片；支持 `.obj` 模型加载与程序化低模库，关闭动效时直达稳态。
- **四档时光与细雨（`gui/engine/render/lighting.go`、`gui/engine/world.go`）**：四档时光（`Dawn`/`Noon`/`Dusk`/`Night`）支持工具栏切换；可开关江南细雨与水冷渠点击波纹/锦鲤交互。
- **程序化开场画**：启动就绪前按本机时段实时生成 2× 锐利像素开场画并叠放进度条与阶段文案，退出后立即回收缓冲。

## 4.3 小人运动与农庄手机

- **寻路与低模小人（`gui/engine/pathfind.go`、`gui/engine/world.go`）**：按切片动作（`read_file`/`search` 去书屋、`run_command`/`mcp` 去工坊、`wait` 去石拱桥休息，其余留地块旁）驱动小人经 Grid A* 过石拱桥往返移动。
- **农庄手机（`gui/desktop/views/farm.go`）**：左下手机管理实时来电（`20s` 响铃窗口、最多 `40` 条通话回溯），宽屏可展开频道与内置掌机小游戏（状态仅留当前会话）。
