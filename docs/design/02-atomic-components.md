# 第二篇：基础原子组件与交互控件

工作台 UI 原语集中沉淀在 `kit/ui/components/`、`kit/ui/widgets/` 与 `kit/ui/surfaces/`，基于纯 Go + MyGo（`github.com/egoist/mygo`）声明式构建。业务页面位于 `gui/pages/`（由 `gui/desktop/views/registry.go` 装配），应复用原语而不各自重复造轮子。

## 2.1 按钮控件

- **基础按钮（`kit/ui/components/primitives.go`）**：统一焦点环与按压反馈，禁用态降透明度并屏蔽悬停与按压。
  - `tone`：`primary`（`accent` 填充与反白字，一屏最多一个）、`plain` 默认（`line` 框 + `page` 底）、`quiet`（透明底悬停 `hover`）、`danger`（`berry` 字与半透红框，悬停切 `bad-soft` 底）。
  - `size`：`compact` 为 `24px`（`12px` 图标）；`control` 默认为 `28px`（`14px` 图标）。
- **图标按钮与二次确认**：图标按钮固定 `28×28px`（`rounded-md`），必须附带无障碍名与悬停提示气泡；销毁动作使用就地二次确认，首次点击原地展开「确认文案 + 执行 + 取消」，支持 `busy` 锁定与异步复位。

## 2.2 分段、标签页与表单控件

- **分段控制（`Segmented`）**：互斥枚举切换，轨道 `1px line` + `side` 底，支持数字计数与语义色（`muted`/`water`/`wheat`），激活项以 `elevated` + `raise` 阴影高亮（`120ms ease-out`）。
- **标签页（`Tabs`）**：平级切换，带底线、可选计数与键盘左右焦点迁移。

| 组件类别 | 位置 | 行为与样式 |
| --- | --- | --- |
| 搜索与文本输入 | `kit/ui/components/primitives.go`、`kit/ui/widgets/editor.go` | 搜索框带前置图标与清除按钮（`28px`）；单行/多行输入用 `page` 底与 `focus` 框，多行支持 `Enter` 提交 |
| 选择器与表单项 | `kit/ui/components/primitives.go`、`kit/ui/widgets/overlay.go` | 下拉浮层 `z-20` + `float` 阴影并登记层栈；表单项绑定标签、提示与报错 |
| 复选框、开关与滑块 | `kit/ui/components/primitives.go` | 复选框 `16×16` `xs` 圆角支持 `Space`；开关 `180ms ease-out`；密钥输入支持显隐防误泄 |
| 虚拟化列表与代码框 | `kit/ui/widgets/{list,code,code_shiki}.go` | 长消息/日志列表虚拟化渲染；代码块经 `kit/shiki` 离线程高亮 |

## 2.3 状态指示、通知、空状态与布局原语

| 组件类别 | 位置 | 职责与外观 |
| --- | --- | --- |
| `Tag` / `CountPill` / `Dot` | `kit/ui/components/primitives.go` | 五态语义标签：`ok` (`ok-soft`/`ok-ink`)、`bad` (`bad-soft`/`berry`)、`wait` (`warn-soft`/`warn-ink`)、`info` (`water` 柔底，仅进行中)、`neutral` (`hover`/`muted`)；数字徽标用正文字体 `tabular-nums` |
| `Banner` / `Kbd` / 浮层提示 | `kit/ui/components/primitives.go`、`kit/ui/widgets/overlay.go` | 四态横幅提示、`Kbd` 键帽、全局 Toast（`z-40`）与 `500ms` 延迟气泡提示 |
| `Empty` / 布局骨架 | `kit/ui/components/primitives.go` | 空状态含 `48px` 图标与主动作（另有 `compact` 变体）；一级页统一 `44px` 顶栏、限宽正文列（`prose` / `manage`）与全宽工作区（`wide`）、侧栏折叠组与 `2px` 选中竖条 |

## 2.4 对话框、层栈与领域原子

- **单一可关闭层栈（`kit/ui/components/layer_stack.go`）**：对话框（`z-30`、`elevated` + `float` 阴影、四档宽 `480`/`640`/`820`/`1000`）、右键/更多菜单（`z-20`）、Popover 与快捷键速查表统一入栈，仅栈顶响应外部点击与 `Esc`（一次关一层）。
- **领域原子**：
  - `kit/ui/components/avatar.go` & `gui/shell/desktop/avatars.go`：渲染 `assets/avatars/` 头像，缺图退回首字母色块。
  - `kit/ui/components/engine_logo.go`：渲染 `assets/engines/` 环境徽标，缺图退回默认图标。
  - `kit/ui/components/papertrails.go` & `kit/ui/components/qr.go`：Papertrails 装饰元素与矢量二维码（配对远程门）。
  - `gui/components/biz/rich/`：流式 Markdown、文件链接、工单芯片（`issue_chip.go`）、GenUI 与安全沙箱小部件。
- **原生富表面（`kit/ui/surfaces/`）**：`viewer.go` 与 `hosts.go` 统一承接文件查看、Diff 审阅、Markdown 预览与嵌入式终端宿主。
