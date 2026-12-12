# 浏览器操控（`browser`）

`pkg/browser` 提供零外部重依赖、纯 Go（`CGO_ENABLED=0`）的 Chrome DevTools Protocol（CDP）浏览器自动化引擎，通过渐进式两工具网关（[插件与网关](plugin.md)）暴露 `browser` 命名空间工具与 `vivian.browser` 插件能力，支撑网页检索交互、本地前端实机走查与端到端验收。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 本机 Chromium 系浏览器发现/隔离 Profile 拉起、纯 Go WebSocket CDP 会话复用、多标签页生命周期与控制台/网络错误环形缓冲 | 静态无渲染网页抓取与三层联网搜索（[自研 Vivian](vivian.md) `web_search`/`web_fetch`） |
| 无障碍树（AXTree）蒸馏、单调短引用（`[e1]`、`[e2]`）映射、代数校验（`snapshotId`）、条件等待（`browser_wait`）与按需截图 | 浏览器窗口之外的原生桌面应用与系统级键鼠操控（[桌面操控](computer.md)） |
| 导航协议白名单、公网 SSRF 拦截、本机开发端口显式放行与宿主管理端口自打穿封禁 | 工具发现门禁、会话 Schema 披露与跨 Agent 暴露（[插件与网关](plugin.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/browser/` | URL 安全策略（`Policy`）、CDP JSON-RPC 客户端与浏览器进程托管、AXTree 快照蒸馏器（`Snapshot` + `Ref` 映射）及核心操控 `Engine` |
| `pkg/net/` | 底层 WebSocket 拨号（`DialWS`）与公网/私网 IP SSRF 判定（`IsForbiddenIP`，详见 [地基](foundation.md)） |
| `pkg/agent/extensions/vivianplugin/`、`internal/server/` | `browser` 网关工具源装配、`browser:read`/`browser:act` 插件能力绑定与服务端生命周期托管 |

## 快照代数与动作闭环

```mermaid
flowchart LR
  Nav["browser_navigate (Policy 校验)"] -->|"epoch++"| Page["CDP Page / Target"]
  Page -->|"Accessibility.getFullAXTree"| Snap["browser_snapshot (生成 snapshotId + [e1..eN])"]
  Snap --> Act["browser_click / browser_type (携带 snapshotId + ref)"]
  Act -->|"snapshotId != currentEpoch"| Stale["Fail-Closed 拒执行并提示重采快照"]
  Act -->|"代数匹配"| DOM["DOM 定位 + Input 事件注入"]
```

## 模型和不变量

- **AX 语义快照优先，视觉截图按需兜底**：常规网页交互默认走 `browser_snapshot` 输出紧凑无障碍角色、名称、值与 `[eN]` 短引用（单次控制在网关截断预算内），避免每步发送高分辨率截图消耗海量视觉 Token；仅在 Canvas/WebGL/视觉排版验收时按需调用 `browser_screenshot`。
- **快照代数防误点与多标签页协同**：每次主框架导航、新建或切换标签页（`browser_tab_open` / `browser_tab_switch` / `browser_tab_close`），`Engine` 立即递增页面代数（`snapshotId`）；任何 `browser_click` / `browser_type` / `browser_select` 必须携带当前有效的 `snapshotId` 与 `ref`，过期引用一律 Fail-Closed 拒执行；异步渲染通过 `browser_wait` 轮询 AXTree 文本出现或消失（`gone=true`）并返回新鲜快照，消除盲猜休眠。
- **防自打穿与 SSRF 默认封禁**：导航策略强制禁止 `file://`、`javascript:`、云内网 Metadata 与未授权私网地址；**无条件封禁 VibeValley 自身监听的 loopback API / MCP 端口**（防止恶意网页通过间接提示词注入反向调用本机工作台接口），仅允许显式登记的本机前端开发端口通行。
- **Profile 隔离与零僵尸进程**：默认使用独立沙箱目录 `<home>/browser-profiles/default` 启动受控实例，也可显式附着外部 CDP WebSocket 端点；进程与后台读协程统一归口 `pkg/core.TaskGroup` 托管，`Engine.Close` 确保连接与子进程同步回收。
- **读写权限分层与网络诊断**：`browser_snapshot`、`browser_screenshot`、`browser_tabs`、`browser_console`、`browser_network`（环形缓冲采集 `HTTP >= 400` 与传输层失败）及 `browser_wait` 均标注为 `readOnly: true`（对应插件 `browser:read`）；导航、点击/输入/选择/滚动/按键与标签页增切关归属修改类动作（对应 `browser:act`）。

## 为什么这样

- **直连本机浏览器 CDP 替代捆绑 Playwright/Node**：省去数百 MB 浏览器运行时分发体积与 Node 侧车进程管理复杂度，纯 Go 单二进制即可驱动用户机器上现成的 Chrome/Edge/Brave/Arc。
- **短 `ref` 替代 CSS Selector 生成**：现代前端混淆类名极易失效且诱导模型编造不存在的选择器；直接把可交互节点映射为后端 `BackendDOMNodeID` 的短编号既省 Token 又抗 DOM 样式抖动。

## 怎么验证

- `go test -race ./pkg/browser/... ./pkg/agent/extensions/vivianplugin/...`
- `go run ./cmd/ward all --strict`
