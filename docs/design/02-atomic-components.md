# 第二篇：基础原子组件与交互控件

工作台 UI 原语位于 `apps/mac/ui/design/`，应遵循 `nsh` 规范：`Text` 单独声明字色字号，写 `class` 不写 `className`，调用方 `class?: string` 仅补间距与对齐。工作区外壳（`apps/mac/ui/workspace/`）复用 `design/` 原语（`Button`、`Icon`、`ActiveBar`、`Bubble`、`mix()`），专用组合位于 `workspace/chrome.tsx`。

## 2.1 按钮控件

- **`Button` / `ButtonLink`（`apps/mac/ui/design/Button.tsx`）**：共用 `buttonClass`、`ButtonContent`、`focus-visible:outline-focus` 与 `active:translate-y-px`（`ButtonLink` 包装路由 `<Link>`）；`disabled?: boolean` 呈 `opacity-50` 并禁用悬停与按压。
  - `tone`：`primary`（`border-accent bg-accent`、`hover:border-accent-hover hover:bg-accent-hover`、`text-page`，一屏最多一个）、`plain` 默认（`border-line bg-page`、`hover:border-faint hover:bg-hover`）、`quiet`（`border-transparent bg-transparent`、`hover:bg-hover`）、`danger`（`bg-page text-berry` + `mix("berry", 0.35)` 框，悬停 `tone("berry")` 框与 `tone("bad-soft")` 底）。
  - `size`：`compact` 为 `24px`（`h-6 px-2 text-xs` + `12px` 图标）；`control` 默认为 `28px`（`h-7 px-2.5 text-sm` + `14px` 图标）。
- **`IconButton` / `OutLink` / `IconLink`（`apps/mac/ui/design/IconButton.tsx`）**：`IconButton` 固定 `size-7`（`28×28px` `rounded-md`），`size?: IconSize` 默认 `16`，应传 `label` 提供无障碍名与 `Bubble`，支持 `tone?: "danger"` 与 `pressed`；`OutLink`（走 `external.ts`）与 `IconLink` 提供轻量外链/路由链。
- **`ConfirmButton`（`apps/mac/ui/design/ConfirmButton.tsx`）**：销毁动作就地二次确认，首次点击原地展开「确认文案 + 执行 + 取消」，支持 `busy` 锁定与异步自动复位。

## 2.2 分段、标签页与表单控件

- **`Segmented`（`apps/mac/ui/design/Segmented.tsx`）**：互斥枚举切换，轨道 `rounded-md border border-line bg-side p-0.5`，支持 `count` 与 `countTone`（`muted`/`water`/`wheat`），激活项以 `border-line bg-elevated shadow-raise transition duration-120 ease-out` 高亮。
- **`Tabs`（`apps/mac/ui/design/Tabs.tsx`）**：平级切换，带底线、可选 `Count`、左右键焦点迁移与受控 `value`/`onChange`。

| 组件 | 源文件 | 行为与样式 |
| --- | --- | --- |
| `SearchField` | `apps/mac/ui/design/Field.tsx` | 前置 `search` 图标、清除按钮（`focus-visible:outline-focus`）、`h-7`（`size="control"`） |
| `TextInput` / `TextArea` | `apps/mac/ui/design/Field.tsx` | `bg-page border-line focus:border-focus`；`TextInput` 高 `28px`/`32px` 支持前后缀；`TextArea` 支持 `Enter` 提交 |
| `Select` / `Field` / `Form` | `Field.tsx`、`Form.tsx` | `Select` 浮层 `z-20` `shadow-float`；`Field`/`Form` 绑定 label、`hint`、`error`、`accessibilityLabel` |
| `Checkbox` / `Toggle` | `Checkbox.tsx`、`layout.tsx` | `Checkbox` 为 `16×16` `rounded-xs` 支持 `Space`；`Toggle` 为 `h-4 w-7` `duration-180 ease-out` 支持 `bare` |
| `SecretInput` / `Slider` | `layout.tsx`、`Slider.tsx` | 密钥显隐防误泄；连续值拖拽滑块带进度与数值回显 |
| `ChipsInput` / `KeyValueEditor` | `apps/mac/ui/design/Chips.tsx` | 回车成片/Backspace 退删多值条与键值编辑表 |
| `KeyMark` / `KeyField` / `SaveBar` | `apps/mac/ui/design/KeyField.tsx` | 快捷键录入栏与未保存变更浮现保存撤回条 |

## 2.3 状态指示、通知、空状态与布局原语

| 组件 | 源文件 | 职责与外观 |
| --- | --- | --- |
| `Tag` / `CountPill` / `Dot` | `apps/mac/ui/design/Tag.tsx` | `Tag` 五态 `TagTone`（`text-xs`）：`ok` (`bg-ok-soft text-ok-ink`)、`bad` (`bg-bad-soft text-berry`)、`wait` (`bg-warn-soft text-warn-ink`)、`info` (`mix("water", 0.14)` + `text-water`，仅进行中)、`neutral` (`bg-hover text-muted`)；`CountPill` 用正文字体 `tabular-nums`（`neutral`/`bad`、`active`/`quiet`/`hoverBright`）；`Dot` 支持 `ring` |
| `Banner` / `Kbd` | `apps/mac/ui/design/layout.tsx` | `Banner` 四态（`bad`/`warn`/`ok`/`info`，`mix(..., 0.25)` 或 `border-line`，`size="sm" \| "md"`、`edge`）；`Kbd` 分 `sm` (`bg-hover`) 与 `md` (`shadow-raise`) |
| `Count` / `PhaseGlyph` / `ThinkingDots` | `apps/mac/ui/features/channel/views/presence.tsx` | 纯数字小徽标、帮工运行阶段图标与呼吸点阵 |
| `ToastHost` / `Bubble` / `Tip` / `Hint` | `ToastHost.tsx`、`Tip.tsx` | `ToastHost`（`z-40`）承接 `apps/mac/ui/design/toasts.ts` 与 `UiFault`；`Bubble` 供 `tooltip`，`Hint` 为问号浮解 |
| `Empty` / `Quiet` | `apps/mac/ui/design/layout.tsx` | `Empty` 含 `48px` 图标与动作，另有 `compact` 变体（`24px`、`rounded-lg border border-line bg-side px-6 py-8`）；`Quiet` 为无框占位 |
| `PageHeader` / `PageBody` / `Card` / `ListCard` / `ListRow` / `Split` / `SidebarSection` / `ActiveBar` | `apps/mac/ui/design/layout.tsx` | `PageHeader` 为一级页唯一 `44pt` 顶栏（`right` 居中，`width` 对齐内容）；`PageBody`/`pageColumn` 管限宽（`prose` `max-w-3xl`、`manage` `max-w-5xl`）与全宽（`wide` `w-full`）配 `gap-5`；`SidebarSection` 统一侧栏折叠组（`h-7`、`10px` 箭头、`CountPill`、`collapsedBadge`）；`ActiveBar` 画 `2px` 绝对定位选中竖条 |

## 2.4 对话框、菜单、分栏与领域原子

- **浮层与分栏**：`Dialog`（`apps/mac/ui/design/Dialog.tsx`，`bg-scrim` `z-30`，`rounded-lg border border-line bg-elevated shadow-float`，四档宽 `sm` `480`/`md` `640`/`lg` `820`/`xl` `1000`，`auto`/`fixed` 配 `maxHeight`、稳定 `marginTop`、`toolbar`/`footer`、`scroll={false}`；轻操作宜用 `Popover` 或 `ConfirmButton`）；`MoreMenu`（`MoreMenu.tsx`，`z-20`，`min-w-44 max-w-72 max-h-80`）；`Splitter` 与 `usePaneWidth`（`Splitter.tsx`，`1px` 扩宽热区，按 `side` 计算并持久化）；`ShortcutSheet`（`ShortcutSheet.tsx`，`?` 呼出，按 `shortcutPlaces` 分组）。
- **领域原子（`apps/mac/ui/design/domain/` 与 `apps/mac/ui/design/art.ts`）**：`AttachmentTile`（`AttachmentTile.tsx` 附件图标/缩略图磁贴）；`AgentFace`/`OrchestratorFace`/`UserFace`（`Face.tsx` 读 `cast.ts` 渲染纸雕头像，缺图退回首字母色块）；`RuntimeBadge`/`RuntimeIcon`（`RuntimeBadge.tsx`/`RuntimeIcon.tsx` 读 `assets/engines/*.png`，缺图退 `<Icon name="runtimes" />`）；`OpenTerminal`（`OpenTerminal.tsx` 拉起嵌入式终端）；`Qr`（`Qr.tsx` 矢量二维码）；`SettingsPage`/`SettingsGroup`/`SettingRow`/`KeyRow`（`settings.tsx` 配 `SettingsSearch` 与 `mix("wheat", 0.15)` 高亮）；`useAssetsDir`/`roleAvatarUrl`/`engineLogoUrl`（`art.ts` 经 `host.assetsDir` 拼 `assets/` 的 `file://` URL）。
- **工作区外壳共享原语（`apps/mac/ui/workspace/chrome.tsx`）**：`apps/mac/ui/workspace/`（`Sidebar.tsx`、`FileTree.tsx`、`GitPanel.tsx`、`Palette.tsx`、`ChatPane.tsx`、`BridgeProbe.tsx`）共用 `theme.json`/`nsh.json`、`<Icon name>`、`<ActiveBar />`、`Button` 与 `Bubble`，并在 `chrome.tsx` 集中 `SectionHead`、`ShellIconButton`、`PanelEmpty` 与右键菜单类。Markdown 预览由纯 GPUI `apps/mac/src/hosted/adapters/markdown_pane.rs` 承载 `vibevalley-rich`（零额外 QuickJS VM）。
