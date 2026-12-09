# 第七篇：工程架构、跨平台接口与资产管线

桌面端与原生界面依托三大基座：纯 Go + MyGo 进程内桥接、静态资产同步链与多密级视觉验收管线（VDP）。

## 7.1 MyGo 运行时与桌面桥接

| 模块 | 位置 | 机制 |
| --- | --- | --- |
| 桌面入口与窗口外壳 | `cmd/vibevalley/`、`internal/desktop/shell/` | 单一 `CGO_ENABLED=0` Go 二进制启动 MyGo GPU 窗口、挂载全局 Rail、快捷键、语音与 VDP 调试钩子 |
| 进程内与远程桥 | `internal/client/bridge/`、`internal/server/gateway/{inproc,remote}.go` | 默认进程内直调 `App`/`Router` 零网络开销；远程模式走 Bearer + SSE；按 6 路切片推送不可变快照并由 `bridge/optimistic.go` 收敛乐观意图 |
| 宿主能力分发 | `internal/desktop/shell/host_op.go`、`internal/desktop/platform/` | 封闭强类型 `HostOp` 统一承接剪贴板、打开外链/编辑器、系统通知、灵动岛同步、音频设备与自更新 |

## 7.2 资产同步管线

原始高分辨率素材位于同级仓，仅轻量成品同步进本仓 `assets/`：

| 门类 | 源与实现 | 产出与消费 |
| --- | --- | --- |
| 像素农场与开场画 | 纯 Go 程序化 `kit/pixel/`（无外部二进制资产） | `kit/pixel` 实时绘制 480×270 艺术像素延迟光照与开场画，零磁盘资产包 |
| 品牌与托盘图标 | `assets/icons/`、`assets/brand/` | 应用图标与通道托盘图标，由 `internal/desktop/platform/appicon*.go` 加载 |
| 头像与引擎徽标 | `assets/avatars/`、`assets/engines/` | 角色/助手头像与环境徽标，由 `kit/ui/components/{avatar,engine_logo}.go` 渲染 |
| 工作台线条图标 | `kit/ui/components/{icons,icons_data}.go` | 编译期内置矢量路径数据，零磁盘 I/O |
| 设计令牌与静态护栏 | `design/tokens.json`、`kit/ui/components/tokens.go`、`cmd/ward/` | 语义色阶、圆角与字号常量；`go run ./cmd/ward guard` 守卫桌面视图与包边界 |

## 7.3 多密级测试场景与自动化验收管线

- **6 档密级生成器（`internal/core/scenario/scenario.go`）**：用真实核心投影构造 6 档密级（`Empty`/`Minimal`/`Typical`/`Dense`/`Extreme`/`Edge`），产出与生产同源的工单阶段、收件箱与农场视图数据，直接驱动单测与 UI 压测。
- **单测与 VDP 截图验收**：
  - 单元测试：`go test ./kit/ui/... ./kit/pixel/... ./internal/core/... ./internal/client/... ./internal/desktop/... ./internal/mobile/...` 与 `just island-test`。
  - 实机视觉验收：启动隔离实例开启 `VIBEVALLEY_DEBUG_PORT`，经 `internal/client/vdp/` 采集双主题（浅/深）与窄窗真实截图及视图树状态（流程见 [应用验收](../../.agents/skills/vv-acceptance/references/app.md)）。
