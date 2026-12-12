# 浏览器操控（`browser`）

`pkg/browser` 提供纯 Go（`CGO_ENABLED=0`）Chrome DevTools Protocol（CDP）自动化引擎。引擎经两工具网关（[插件](plugin.md)）暴露 `browser` 工具集与 `vivian.browser` 能力，支撑网页交互、本地前端走查与端到端验收。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 本机 Chromium 发现/隔离 Profile 拉起、WebSocket CDP 会话复用、多标签页与控制台/网络错误环形缓冲 | 静态网页抓取与三层联网搜索（[Vivian](vivian.md) `web_search`/`web_fetch`） |
| 无障碍树（AXTree）蒸馏、短引用（`[e1]`、`[e2]`）映射、代数校验（`snapshotId`）、等待（`browser_wait`）与按需截图 | 浏览器外的原生桌面应用与系统键鼠操控（[桌面](computer.md)） |
| 导航协议白名单、公网 SSRF 拦截、本机开发端口放行与宿主管理端口自打穿封禁 | 工具发现门禁、Schema 披露与跨 Agent 暴露（[插件](plugin.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/browser/` | URL 策略（`Policy`）、CDP 客户端与进程托管、AXTree 蒸馏器（`Snapshot` + `Ref`）及核心 `Engine` |
| `pkg/net/` | WebSocket 拨号（`DialWS`）与公网/私网 IP SSRF 判定（`IsForbiddenIP`，见 [地基](foundation.md)） |
| `pkg/agent/extensions/vivianplugin/`、`internal/server/` | `browser` 网关工具源、`browser:read`/`browser:act` 插件能力绑定与服务端生命周期托管 |

## 快照代数与动作流

```mermaid
flowchart LR
  Nav["browser_navigate (Policy 校验)"] -->|"epoch++"| Page["CDP Page / Target"]
  Page -->|"Accessibility.getFullAXTree"| Snap["browser_snapshot (生成 snapshotId + [e1..eN])"]
  Snap --> Act["browser_click / browser_type (携带 snapshotId + ref)"]
  Act -->|"snapshotId != currentEpoch"| Stale["Fail-Closed 拒执行并提示重采快照"]
  Act -->|"代数匹配"| DOM["DOM 定位 + Input 事件注入"]
```

## 模型和不变量

- **AX 快照优先，截图兜底**：常规交互默认调 `browser_snapshot` 输出无障碍角色、名称、值与 `[eN]` 短引用，单次控制在网关截断预算内。仅在 Canvas/WebGL 或视觉排版验收时按需调 `browser_screenshot`，省去每步截图的视觉 Token。
- **代数防误点与多标签协同**：每次主框架导航或标签页增切关（`browser_tab_open` / `browser_tab_switch` / `browser_tab_close`），`Engine` 递增页面代数 `snapshotId`。`browser_click` / `browser_type` / `browser_select` 应携带当前有效的 `snapshotId` 与 `ref`，过期引用一律 Fail-Closed 拒执行。异步渲染用 `browser_wait` 轮询 AXTree 文本出现或消失（`gone=true`）并返新快照，不靠休眠盲等。
- **防自打穿与 SSRF 封禁**：`Policy` 禁止 `file://`、`javascript:`、云内网 Metadata 与未授权私网地址。引擎无条件封禁 VibeValley 自身监听的 loopback API 与 MCP 端口以防网页提示词注入反调，仅放行显式登记的本机前端开发端口。
- **Profile 隔离与托管回收**：`Engine` 默认用独立目录 `<home>/browser-profiles/default` 拉起受控实例，也可附着外部 CDP WebSocket 端点；子进程与读协程归 `pkg/core.TaskGroup` 托管，由 `Engine.Close` 同步回收。
- **读写权限分层**：`browser_snapshot`、`browser_screenshot`、`browser_tabs`、`browser_console`、`browser_network`（环形缓冲采 `HTTP >= 400` 与传输失败）及 `browser_wait` 标 `readOnly: true`（对应 `browser:read`）；导航、点击/输入/选择/滚动/按键与标签页增切关归修改动作（对应 `browser:act`）。

## 为什么这样

- **直连本机 CDP 替捆绑 Playwright/Node**：省去数百 MB 浏览器分发体积与 Node 侧车进程，纯 Go 单二进制直接驱动本机 Chrome/Edge/Brave/Arc。
- **短 `ref` 替 CSS Selector**：前端混淆类名易失效且易诱发模型编造选择器；把可交互节点映射为 `BackendDOMNodeID` 短编号既省 Token 又抗样式抖动。

## 怎么验证

- `go test -race ./pkg/browser/... ./pkg/agent/extensions/vivianplugin/...`
- `go run ./cmd/ward all --strict`
