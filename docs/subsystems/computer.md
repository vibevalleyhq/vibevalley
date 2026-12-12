# 桌面操控（`computer`）

`pkg/computer` 基于纯 Go + `purego` 动态库桥接（`CGO_ENABLED=0`）提供本机桌面观察与键鼠操控引擎。引擎经两工具网关（[插件](plugin.md)）暴露 `computer` 工具集与 `vivian.computer` 能力，并联动 macOS 灵动岛（[客户端](app.md) `apps/island`）呈现接管横幅与毫秒级急停。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 权限自检（屏幕录制与辅助功能）、多显示器/Retina 探测、窗口枚举与前台无障碍树快照（`computer_ax_snapshot`） | 浏览器内部 DOM / AXTree 与控制台/网络采集（[浏览器](browser.md)） |
| 按需缩放截图、`[0..1000]` 归一化坐标换算与 `purego` 鼠标/键盘/滚轮注入 | VibeValley 桌面端内建调试协议 VDP（[客户端](app.md)） |
| 应用围栏（App Scope Jail）、密码态熔断（Secure Input Fuse）、急停（Kill Switch）与 `InboxSlice.ComputerTakeover` | 网关 Schema 披露、调用者 RBAC 与跨 Agent 注入（[插件](plugin.md)、[核心状态](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/computer/` | 坐标换算、四道护栏（`Guard` + `KillSwitch`）、macOS `CoreGraphics`/`ApplicationServices`/`Carbon` 的 `purego` 驱动及非 Darwin 降级桩 |
| `pkg/agent/extensions/vivianplugin/`、`internal/server/computer_tracker.go` | `computer` 工具源、`computer:observe`/`computer:act` 绑定、`InboxSlice.ComputerTakeover` 追踪与 `computer.killSwitch` 端点 |
| `gui/host/island/`、`apps/island/` | 订阅 `InboxSlice.ComputerTakeover` 渲染灵动岛常驻接管行与单击急停/解除（见 [客户端](app.md)） |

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

- **零 CGO 桥接**：macOS 侧经 `github.com/ebitengine/purego` 加载 `CoreGraphics`、`ApplicationServices` 与 `Carbon`；非 Darwin 平台由编译标签返回 `ErrUnsupportedPlatform`，保持全仓 `CGO_ENABLED=0` 交叉编译。
- **AX 优先与 `[0..1000]` 坐标**：`computer_ax_snapshot` 提取前台原生无障碍树并预计算 `[0..1000]` 点击中心，视觉场景再按需调 `computer_screenshot`。点击、移动与滚动接收目标显示器 `displayId` 下的 `[0..1000, 0..1000]` 坐标。`pkg/computer` 按显示器逻辑原点与尺寸换算系统逻辑点，消除 Retina `backingScaleFactor` 与截图缩放差异偏移。
- **目标应用围栏**：设 `AllowedApps` 白名单后，`Guard` 在每次注入键鼠前实时核验前台焦点应用名或 Bundle ID；焦点切出白名单（如弹起终端、聊天软件或钥匙串）时立即 Fail-Closed 拒注入。
- **密码输入熔断**：执行键盘输入（`computer_type` / `computer_key`）前检测系统 `IsSecureEventInputEnabled()`；处于密码框或安全输入态时立即熔断，不向密码域注入字符。
- **原子急停与 `ComputerTakeover` 联动**：接管动作与 `KillSwitch` 经 `computerTakeoverTracker` 触发 `SliceMaskInbox` 投影出 `InboxSlice.ComputerTakeover`（[核心状态](core.md)），驱动灵动岛置顶显示横幅。用户点灵动岛急停（调仅限人工的 `computer.killSwitch`）或触发 `computer_kill_switch(trip)` 后，所有写动作立即原子失效，直至人工 `reset` 前任何会话都不可恢复注入；单测一律注入内存 `Driver` 假体，不应触碰宿主机真实键鼠。

## 为什么这样

- **归一化坐标替截图像素**：不同视觉模型会内部缩放图片，直接传像素在 Retina 多屏下易错位；`[0..1000]` 让截图缩放尺寸与点击坐标解耦。
- **驱动层硬护栏前置**：宿主机误点不可逆。驱动层把权限自检、前台围栏、安全输入熔断与急停设为不可绕过的前置闸门，不靠提示词软约束。

## 怎么验证

- `go test -race ./pkg/computer/... ./pkg/agent/extensions/vivianplugin/...`
- `go run ./cmd/ward all --strict`
