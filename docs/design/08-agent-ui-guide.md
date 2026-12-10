# 第八篇：AI Agent UI 开发与审查指南

本指南收敛 MyGo 桌面工作台与原生界面的设计硬约束，供编写与评审界面代码的 Agent 直接核对。

## 8.1 开发前核对

1. **判定渲染载体**：工作台与外壳（`gui/shell/desktop/、gui/desktop/`、`gui/`、`gui/design/`）使用纯 Go + MyGo（`CGO_ENABLED=0`）与 `gui/design/tokens.go` 语义令牌；赛博江南农场（`gui/engine/`、`gui/pages/farm/farm.go`）使用纯 Go 3D Low-Poly 渲染管线；刘海灵动岛（`apps/island/`）使用 Swift AppKit/SwiftUI。
2. **复用共用原语**：新建跨视图组件前先查 `gui/design/`、`gui/widgets/` 与 `gui/widgets/`，不重复实现按钮、标签、弹窗、分栏、列表或复选框。
3. **两套图标边界**：工作台图标仅用 `gui/design/icons.go` 内置矢量图标；头像、引擎与品牌图仅取 `assets/{avatars,engines,brand,icons}/` 产物；两者均不以 emoji 替代。

## 8.2 样式、色彩与布局纪律

1. **令牌与色义**：工作台仅用源自 `design/tokens.json` 与 `gui/design/tokens.go` 的语义色阶、圆角与字号，不散落硬编码 hex。色义必须单义：`water` 仅表进行中，链接用 `link` 配下划线，编号与实体用中性胶囊，等宽字体仅给代码/路径/ID，数字用正文字体加等宽数字对齐（[色义与等宽字体](01-philosophy-and-tokens.md#色义与等宽字体)）。
2. **MyGo 1.0 Run-Once 组件与信号纪律**：遵循 [mygo-maintenance](../../.agents/skills/mygo-maintenance/SKILL.md) 规范，组件函数只运行一次，不以 React 式静态 `Props` 快照叠加粗粒度 `myui.Dynamic` + `.Bump()` 整块重建。基础原语（`gui/design`、`gui/widgets`）将静态几何样式提升为包级驻留 `style.Of(...)`，经 `.BaseStyle(...)` 挂载并返回 `myui.Element` 支持调用方 `.Style(...)` 组合；条件切换与列表优先用 `myui.Show`、`myui.For` / `myui.ForStore`、`myui.NewSelector` 与直接信号绑定（如 `.Disabled(sig)`），正确管理线程边界，不绕过 `CGO_ENABLED=0`。
3. **截断、页面布局与控件复用**：弹性行文字容器约束收缩并单行截断。页面仅两种宽度：全宽工作区（`wide`）与阅读/管理居中限宽（`prose` / `manage`）。一级页统一 `44px` 顶栏；外框 `8px` (`lg`) 内嵌 `6px` (`md`) 或 `4px` (`sm`)。
4. **选中零位移与视觉统一**：选中/聚焦不改变边框宽度、内边距或横排字重；保持恒定 `1px` 边框（无框用透明框），侧栏单选用 `selected` 底 + `2px` 选中竖条；聚焦环仅留给键盘聚焦态。
5. **四级表面抬升与防错**：表面严格按 `rail → side → page → elevated` 递增；携带 `float` 阴影的浮层与 `side` 内抬起件使用 `elevated`；不盒套盒、不常驻编辑 chrome；所有弹层必须登记至 `gui/design/layer_stack.go`，确保 `Esc` 一次关一层。
6. **按钮、提示与危险操作**：带字按钮不挂重复文案 tooltip；纯图标按钮必须配无障碍标签与 tooltip（`500ms` 延迟）；每区最多 1 主 + 2 次按钮，危险操作收进更多菜单并配就地二次确认。

## 8.3 状态、键盘与多语言

- **状态只读与显式模型**：`gui/pages/` 与 `gui/desktop/` 禁止直接导入 `internal/server/domains` 或 `internal/store`（由 `cmd/ward guard` 拦截），不推算工单阶段、作物状态或排队位置；缺字段在 `internal/protocol/` 与 `internal/core/` 补齐。复杂交互抽为纯状态机（如 `gui/pages/board/fsm.go`），写操作带 `requestKey`/`sendKey` 防重放，不硬编码 `time.Sleep`。
- **键盘与词典**：可点击元素配键盘焦点与快捷键；用户可见文案录入 `locales/{zh,en}/` 并经 `internal/core/i18n.go` 调用，视图禁硬编码业务文案。

## 8.4 提交前自查清单

- [ ] **静态护栏与测试**：跑 `make check`（覆盖 `go vet`、`mygo vet`、`ward all --strict`、`go test ./...`）与受影响包窄测试 `go test ./gui/design/... ./gui/desktop/...`。
- [ ] **构建与灵动岛**：跑 `make build`；改灵动岛同步跑 `make island-build` 与 `make island-test`。
- [ ] **文档核对**：行为或视觉规则变更同步更新 `docs/subsystems/` 与 `docs/design/`，跑 `go run ./cmd/ward docs`。
- [ ] **双主题 VDP 截图**：按 [应用验收](../../.agents/skills/vv-acceptance/references/app.md) 在隔离实例跑 VDP 截图，核验浅/深双主题与窄窗无截断、遮挡或表面失真。
