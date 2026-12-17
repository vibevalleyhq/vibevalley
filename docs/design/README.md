# VibeValley 设计系统与界面架构全景

VibeValley 在同一套核心状态与协议上提供两张视觉皮肤，分布于三大原生渲染载体。工作台负责工程协作与配置；像素农场负责空间感知与轻交互；macOS 灵动岛负责系统级刘海速览。

## 双皮视觉定位与职责划分

| 皮肤 | 主场 | 职责 | 字体与色彩基准 |
| --- | --- | --- | --- |
| **田间工作台** | 主工作区、工单、频道、运行中心、设置、素材库、笔记 | 承载全部精细操作、状态检索、审阅与配置 | 系统界面体（PingFang SC）、等宽体（Maple Mono NF CN / Menlo），暖米纸浅色与深褐黑深色双主题 |
| **像素江南农场** | 2:1 等距像素江南院落、程序化开场画、农场手机 | 将核心状态、地块进展与来电映射为可点按、可切昼夜与细雨的像素场景 | 系统界面体（PingFang SC），策展江南像素色阶与 Oklab Bayer 昼夜光影 |

两套皮肤在状态与交互层严格解耦：核心状态经 6 路切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）单向推入各视图。农场地块与建筑点按转回通用路由跳转或服务端指令；工作台不渲染场景逻辑，农场绘制也不复用工作台业务组件。

## 三大界面渲染载体

| 载体 | 技术栈 | 代码位置 | 样式与令牌来源 |
| --- | --- | --- | --- |
| **MyGo 桌面工作台与外壳** | 纯 Go 1.27 + MyGo（`github.com/egoist/mygo`，`CGO_ENABLED=0`） | `gui/shell/desktop/、gui/desktop/`、`gui/mobile/`、`gui/design/`、`gui/components/rich/` | `design/tokens.json`、`gui/design/tokens.go` |
| **纯 Go 3D Low-Poly 农场** | 纯 Go 等距 3D Low-Poly 画家排序 + Flat Shading + MyGo GPU 绘制 | `gui/engine/`、`gui/pages/farm/farm.go` | `gui/engine/render/lighting.go`、`gui/engine/mesh/library.go` |
| **macOS 刘海灵动岛** | Swift `NSPanel` + AppKit / SwiftUI | `apps/island/Sources/VibeValleyIsland/`、`apps/island/Sources/IslandCore/` | 内部同步暖棕色与状态四色 |

## 章节总览

| 篇目 | 文档 | 覆盖范围 |
| --- | --- | --- |
| 总览 | [README.md](README.md) | 双皮职责、三大渲染载体与全篇索引 |
| 第一篇 | [01-philosophy-and-tokens.md](01-philosophy-and-tokens.md) | 设计哲学、表面色阶、语义四色、圆角矩阵、边框阴影、字体图标梯级与动效曲线 |
| 第二篇 | [02-atomic-components.md](02-atomic-components.md) | 按钮、表单、开关、状态标签、弹窗分栏、领域原子与 `gui/design` 组件对照 |
| 第三篇 | [03-conversation-and-work-streams.md](03-conversation-and-work-streams.md) | 频道消息流、斜杠指令 Composer、运行中心 `/runs` 与瀑布轨迹、工单看板、档案与额度 |
| 第四篇 | [04-motion-and-pixel-rendering.md](04-motion-and-pixel-rendering.md) | 工作台微交互、纯 Go Pixelcore 像素渲染、昼夜光影、细雨粒子与小人寻路 |
| 第五篇 | [05-audiovisual-and-artifacts.md](05-audiovisual-and-artifacts.md) | 音频独占租约与 PCM/语音通话、程序化音效合成、素材库与灯箱、分栏、Note 笔记、Diff/文件/终端链接 |
| 第六篇 | [06-desktop-architecture-and-topology.md](06-desktop-architecture-and-topology.md) | 原生桌面多载体拓扑、全量路由清单、单向状态与显式 FSM、响应式降级、键位上下文与容灾 |
| 第七篇 | [07-engineering-config-and-assets.md](07-engineering-config-and-assets.md) | MyGo 桥接与进程内服务端、资产同步管线、6 档密级场景与 VDP 验收管线 |
| 第八篇 | [08-agent-ui-guide.md](08-agent-ui-guide.md) | Agent 编写与评审 MyGo 工作台与原生界面的硬约束、反模式与提交前自查清单 |
| 第九篇 | [09-editing.md](09-editing.md) | 连续编辑与选择，排版、弹层、状态反馈及回归条件 |
