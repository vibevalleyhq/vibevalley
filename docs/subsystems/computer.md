# 桌面操控（`computer`）

`pkg/computer` 基于纯 Go + `purego` 动态库桥接（`CGO_ENABLED=0`）提供本机桌面观察与键鼠操控引擎。引擎经两工具网关（[插件](plugin.md)）暴露 `computer` 工具集与 `vivian.computer` 能力，在主窗和灵动岛提供单击急停与人工确认解除（[客户端](app.md)）。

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
| `gui/shell/desktop/computer_control.go`、`gui/host/island/`、`apps/island/` | 主窗和灵动岛共享 `InboxSlice.ComputerTakeover`，独立处理查看详情、急停和确认解除 |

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
- **目标应用围栏与前台激活**：默认开放全桌面，配置 `AllowedApps` 白名单后，`Guard` 在每次注入键鼠前实时核验前台焦点应用名或 Bundle ID；焦点切出白名单时立即 Fail-Closed 拒注入。`computer_focus_app` 经 `purego/objc` 调用 `NSWorkspace` 激活目标运行中应用。
- **语音开口挂起与物理键鼠让位**：注入写操作前先过 `BeforeActionGate`（全双工语音检测到用户开口 `EffectSpeechStarted` 时自动挂起最多 3 秒，防止说话中途误点；放行后复检急停），并经 `CGEventSourceCreate(-1)` 私有源与 `HIDSystemState` 区分合成事件与真人硬件输入——检测到真人物理挪鼠或按下 `Esc` 时立即返回 `ErrUserInputYield` 让出控制权。
- **密码输入熔断**：执行键盘输入（`computer_type` / `computer_key`）前检测系统 `IsSecureEventInputEnabled()`；处于密码框或安全输入态时立即熔断，不向密码域注入字符。
- **原子急停**：`computer.killSwitch` 供人工执行 `trip`、`status`、`reset`。工具 `computer_kill_switch` 仅能急停和查询。急停阻止所有会话后续的桌面写操作。浏览器任务、会话和只读工具可继续运行。解除只允许再次请求输入，不重放先前操作。

## 控制权与反馈

- `gui/components/chat` 在会话工具行区分“桌面 · 读取窗口”“浏览器 · 检查页面”和键鼠操作。折叠行不呈现原始键值、坐标、输入内容或急停原因。工具结果按需展开。
- 桌面写操作通过检查后、实际执行前触发活动通知。主窗显示“最近有桌面操作”，不推断成功、操作者或目标。服务端托管定时器在最后一次请求满 15 秒时重新投影 `InboxSlice`。旧计时不能清除新活动，已急停持续到人工解除。
- 主窗控制行独立于侧栏和灵动岛。岛上为控制项保留第一行，不计入工作或待办。展开和查看详情与急停各有独立按钮。急停不聚焦主窗，解除需在主窗确认作用范围。取消、断线或收件箱更新使旧确认失效。
- 客户端只保存临时请求反馈。收到新切片确认后才显示“桌面操控已急停”。未知或超时保留查询与重试，断线时不得解除。

## 为什么这样

- **归一化坐标替截图像素**：不同视觉模型会内部缩放图片，直接传像素在 Retina 多屏下易错位；`[0..1000]` 让截图缩放尺寸与点击坐标解耦。
- **驱动层硬护栏前置**：宿主机误点不可逆。驱动层把权限自检、前台围栏、安全输入熔断与急停设为不可绕过的前置闸门，不靠提示词软约束。

## 怎么验证

- 使用内存驱动与虚拟时钟，避免触碰宿主机真实键鼠。
- `go test -race ./pkg/computer/... ./pkg/agent/extensions/vivianplugin/...`
- `go test ./internal/server ./gui/shell/desktop ./gui/host/island ./gui/components/chat -run 'Computer|DesktopControl|ControlTool'`
- `make island-test`
- `go run ./cmd/ward all --strict`
