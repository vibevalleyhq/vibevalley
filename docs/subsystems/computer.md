# 桌面操控（`computer`）

`pkg/computer` 基于纯 Go + `purego` 系统动态库桥接（坚守 `CGO_ENABLED=0`）提供本机桌面级观察与键鼠操控引擎，通过渐进式两工具网关（[插件与网关](plugin.md)）暴露 `computer` 命名空间工具与 `vivian.computer` 插件能力，并与 macOS 灵动岛（[客户端](app.md) `apps/island`）联动提供接管可视化与毫秒级物理急停。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 系统权限自检（屏幕录制与辅助功能）、多显示器几何/Retina 缩放探测、窗口枚举与前台应用识别 | 浏览器内部 DOM / AXTree 交互与网页控制台采集（[浏览器操控](browser.md)） |
| 桌面按需缩放截图、归一化坐标 `[0..1000]` 到物理逻辑点换算、纯 `purego` 鼠标/键盘/滚轮事件注入 | VibeValley 自身桌面端的内建确定性调试协议 VDP（[客户端](app.md)） |
| 目标应用作用域围栏（App Scope Jail）、密码输入态硬熔断（Secure Input Fuse）与原子急停开关（Kill Switch） | 工具网关 Schema 披露、调用者 RBAC 与跨 Agent 会话注入（[插件与网关](plugin.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/computer/` | 归一化坐标换算、四道安全护栏（`Guard` + `KillSwitch`）、macOS `CoreGraphics`/`ApplicationServices`/`Carbon` 的 `purego` 零 CGO 驱动与跨平台非 Darwin 降级桩 |
| `pkg/agent/extensions/vivianplugin/`、`internal/server/` | `computer` 网关工具源装配、`computer:observe`/`computer:act` 插件能力绑定与服务端托管 |
| `apps/island/` | 桌面接管态常驻提醒与用户物理急停状态展示 |

## 坐标换算与四道安全护栏

```mermaid
flowchart LR
  Call["computer_click / type / key"] --> Kill{"1. KillSwitch 未触发?"}
  Kill -->|"已触发"| Deny1["拒绝执行 (需人工 Reset)"]
  Kill -->|"正常"| Perm{"2. TCC 权限已授?"}
  Perm -->|"缺失"| Deny2["返回结构化授权指引"]
  Perm -->|"已授"| Scope{"3. 前台应用在 AllowedApps 围栏内 & 非密码态?"}
  Scope -->|"越界或 SecureInput"| Deny3["Fail-Closed 熔断"]
  Scope -->|"通过"| Map["4. [0..1000] 归一化坐标 -> Display 逻辑点 -> purego CGEvent 注入"]
```

## 模型和不变量

- **零 CGO 系统桥接**：macOS 侧一律经 `github.com/ebitengine/purego` 动态加载系统框架（`CoreGraphics`、`ApplicationServices`、`Carbon`），非支持平台通过编译标签提供显式 `ErrUnsupportedPlatform` 降级实现，确保全仓 `CGO_ENABLED=0` 交叉编译零退化。
- **统一 `[0..1000]` 归一化坐标**：所有点击、移动与滚动动作接收相对于目标显示器（`displayId`，默认主屏）的 `[0..1000, 0..1000]` 归一化整数/浮点坐标，由 `pkg/computer` 统一结合显示器逻辑原点（`OriginX`/`OriginY`）与逻辑尺寸（`Width`/`Height`）换算为系统事件逻辑点，彻底消除 Retina `backingScaleFactor`（2x/3x）与截图压缩比例不一致导致的坐标偏移。
- **目标应用围栏（App Scope Jail）**：配置 `AllowedApps` 白名单后，每次注入键鼠事件前实时核验当前前台焦点应用名或 Bundle ID；一旦焦点切出白名单（如弹起终端、聊天软件或系统钥匙串），立刻 Fail-Closed 拒绝注入。
- **密码输入态硬熔断（Secure Input Fuse）**：执行任何键盘输入（`computer_type` / `computer_key`）前强制检测系统 `IsSecureEventInputEnabled()`；处于密码框或安全输入态时无条件熔断，绝不向密码域注入字符。
- **原子物理急停（Kill Switch）**：`KillSwitch` 一旦被触发（用户急停指令、热键或 `computer_kill_switch`），所有写动作立即原子失效并通知接管监听器（`OnTakeoverChange`），直至显式重置前任何会话均无法恢复键鼠注入；单测一律注入内存 `Driver` 假体，严禁自动化测试触碰宿主机真实鼠标键盘。

## 为什么这样

- **归一化坐标替代原始截图像素坐标**：不同视觉模型会对输入图片做内部缩放，直接传像素坐标在 Retina 双屏环境下极易错位；归一化到 `[0..1000]` 让截图缩放尺寸与点击坐标完全解耦。
- **先过硬护栏再进 OS 事件队列**：桌面操控一旦误点宿主机窗口后果不可逆，因此把权限自检、前台应用围栏、安全输入熔断与急停开关做成驱动层不可绕过的前置闸门，而非依赖提示词软约束。

## 怎么验证

- `go test -race ./pkg/computer/... ./pkg/agent/extensions/vivianplugin/...`
- `go run ./cmd/ward all --strict`
