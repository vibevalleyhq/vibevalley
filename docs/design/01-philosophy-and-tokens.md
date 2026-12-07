# 第一篇：设计哲学与设计令牌体系

工作台采用**田间工作台**风格：工程工具面作骨架，农庄色调定品牌；3D 纸雕场景与官网采用 Papertrails 棉纸暖色盘与昼夜光影。

## 1.1 设计哲学与双皮视觉调性

- **字先于画**：正文与层级先行，图标作辅助。
- **静动分离**：侧栏与底面保持纯色或淡框，仅工作区与活跃节点用亮色或高对比。
- **一主四语义**：`accent`/`leaf` 表动作与正常，`wheat` 表等待或提醒，`berry`/`bad` 表故障或破坏，`water` 仅表「进行中」；链接、编号与实体引用不用蓝（见[色义与等宽字体](#色义与等宽字体)）。
- **嵌套圆角递减**：外框圆角减内边距应大于等于内框圆角（如 `lg` `8px` 内嵌 `md` `6px`，最小 `xs` `3px`）。
- **1px 边框与两档阴影**：默认用 `1px` `border-line` 分隔，仅抬起或悬浮用 `shadow-raise` / `shadow-float`。
- **容器防撑开**：列表行与网格项应带 `min-w-0` 与截断，双语标签弹性排布。
- **两套图标分工**：工作台用 `v/component/src/icon.rs` 原生 `VvIcon` 的 97 枚 `reicon`（TS 由 `apps/mac/ui/design/icons.ts` 声明 `IconName`，经 `<Icon>` 调用）；头像、引擎与品牌图取 `vibevalley-assets` 经 `design/sync-assets.sh` 同步至 `assets/{avatars,engines,brand,icons}/` 的 Papertrails 产物，不应以 emoji 替代。
- **键盘一等与双皮隔离**：核心导航、弹窗与时光切换均绑定快捷键；工作台与纸雕农场配色体系隔离。

## 1.2 表面体系与色彩阶梯

`design/tokens.json`（含 `primitives`、`semantic.{light,dark}`、`geometry`、`motion`）为唯一令牌源，`scripts/gen/tokens.ts` 同步四处产物，均以 `vpx scripts/gen/tokens.ts --check` 校验：

| 目标文件 | 产出内容 |
| --- | --- |
| `apps/mac/ui/design/theme.json` | 工作台与工作区外壳 `cssVars.theme` 固定色与 `cssVars.{light,dark}` 语义变量 |
| `apps/mac/ui/nsh.json` | `tailwind.{fontSize,radius,ease,fontFamily,shadow}` 静态配置 |
| `apps/mac/src/platform/theme/tokens.rs` | 原生壳 `DARK_*`/`LIGHT_*`、终端 16 色与语法 16 色常量 |
| `apps/site/src/ui/global.css` | `--ease-out` 曲线（`cubic-bezier(0.2, 0, 0, 1)`） |

`ward guard`（[ts_guard.rs](v/ward/src/ts_guard.rs) 与 [ward.toml](ward.toml)）扫描 `apps/mac/ui/{app,features,design}` 与 `apps/mac/ui/workspace`，拦截硬编码 hex/`rgb()` 与非语义色令牌。

### 工作台双主题令牌（`apps/mac/ui/design/theme.json`）

| 分类 | 令牌（`light` / `dark`） | 用途 |
| --- | --- | --- |
| 表面 | `page` (`#fcfcfb`/`#151413`)、`side` (`#f6f5f3`/`#1b1a18`)、`elevated` (`#fcfcfb`/`#21201d`) | 主区、次级面板/弹窗底、浮层抬起面 |
| 导航与交互 | `rail` (`#efeeeb`/`#121110`)、`on-rail` (`#1c1917`/`#ecebe8`)、`hover` (`#1c19170a`/`#ecebe80c`)、`selected` (`#1c191711`/`#ecebe814`) | 全局 Rail 底/前景色、悬停底、选中底 |
| 边框 | `line` (`#1c191714`/`#ecebe81a`)、`line-strong` (`#1c191724`/`#ecebe829`)、`focus` (`#74a046`/`#8dbb5c`) | `1px` 主框、强调分隔、键盘焦点环 |
| 字色 | `ink` (`#1c1917`/`#ecebe8`)、`muted` (`#5e5852`/`#a9a49e`)、`faint` (`#716a64`/`#8b867f`) | 主文、辅助说明、占位/禁用 |
| 主色 | `accent` (`#4d7a2a`/`#7fae4f`)、`accent-hover` (`#426a22`/`#8dbb5c`) | 主按钮与激活绿 |
| 四态语义 | `leaf` (`#74a046`/`#8dbb5c`)、`wheat` (`#e5a93c`/`#e5a93c`)、`berry` (`#a83a2c`/`#e47d6d`)、`water` (`#2c6aa3`/`#6aa6dc`) | 正常、警告/等待/导航胶囊、故障/危险、仅进行中 |
| 链接与辅助 | `link` (`#1c1917`/`#ecebe8`)、`bark` (`#5e5852`/`#a9a49e`)、`idle` (`#aca59e`/`#6f6a64`) | 配 `underline` 的文字链接、暖褐标签、离线/未激活点 |
| 软底与深墨 | `ok-ink`/`ok-soft` (`#3b6125`/`#e8f0de` \| `#b0d488`/`#26331c`)、`warn-ink`/`warn-soft` (`#94531f`/`#fbf0d9` \| `#e0a062`/`#332917`)、`bad-soft` (`#f8e4e0`/`#3e231e`) | 语义柔底与高对比文字 |
| 遮罩代码阴影 | `scrim` (`#1c191740`/`#00000080`)、`code-bg`/`code-ink` (`#1c1917`/`#e7e5e2` \| `#0e0d0c`/`#e7e5e2`)、`float`/`raise` (`#1c191724`/`#1c191714` \| `#00000066`/`#00000059`) | 模态蒙层、代码块色、动态阴影基准色 |

- **Papertrails 固定色（`cssVars.theme`，源于 `primitives.paper`）**：`paper` (`#fffaf0`)、`avatar-paper`/`avatar-soft-paper`/`avatar-leaf`/`avatar-sky`、`cream-50`..`cream-300`、`bark-400`..`bark-950`（`bark-600: #67482d`、`bark-900: #2f1f13`）；强调色 `leaf-300/500/700`、`wheat-hover`、`berry-500`、`water-500`；微场景 `lcd-panel`/`lcd-paper`/`lcd-light`/`lcd-dark`/`lcd-ink`/`lcd-pale`、`phone-failed`、`agent-stage-center/middle/edge`。
- **动态半透明**：`nsh` 不支持 `color-mix()`，应调 `apps/mac/ui/design/tone.ts` 的 `mix(name, weight)` 生成 `rgba(...)`，`tone(name)` 读当前主题色值。

### 其余四端色系

- **原生 GPUI（`apps/mac/src/platform/theme/mod.rs`、`apps/mac/src/platform/theme/tokens.rs`）**：含 `ansi[16]` 与 `syntax[16]`。`Palette::dark`：`bg #151413`, `surface #1b1a18`, `elevated #21201d`, `border #2d2b27`, `text #ecebe8`, `muted #a9a49e`, `faint #8b867f`, `accent #7fae4f`, `danger #e47d6d`, `warning #e5a93c`, `success #7fae4f`, `info #6aa6dc`, `added_bg 0x7fae4f@0.14`, `removed_bg 0xe47d6d@0.14`, `match_bg 0xe5a93c@0.30`, `selected 0x7fae4f@0.20`, `hover 0xecebe8@0.07`；`Palette::light`：`bg #fcfcfb`, `surface #f6f5f3`, `elevated #fcfcfb`, `border #e6e4e0`, `text #1c1917`, `muted #5e5852`, `faint #716a64`, `accent #4d7a2a`, `danger #a83a2c`, `warning #b45d0e`, `success #3f7329`, `info #2c6aa3`, `added_bg 0x4d7a2a@0.13`, `removed_bg 0xa83a2c@0.10`, `match_bg 0xe5a93c@0.34`, `selected 0x4d7a2a@0.14`, `hover 0x1c1917@0.055`。工作区外壳（`apps/mac/ui/workspace/`）共用 `theme.json` / `nsh.json` 与 `design/tone.ts` `mix()`。
- **官网（`apps/site/src/ui/global.css`）**：`@theme static` 清空默认色板（`--color-*: initial`），定义棉纸（`#F7F1E2`/`#EFE4CE`/`#FAF4E6`）、暖棕墨线（`#7C6447`/`#4E3B29`）、江南色阶与时段滤镜。
- **灵动岛（`apps/island/Sources/VibeValleyIsland/Island.swift`）**：手写同步暖棕常量，`cream` (`#eedcb2`)、`dim` (`#a89a7a`)、`working` (`#74a046`)、`waiting` (`#e5a93c`)、`stuck` (`#c84a3a`)。

## 1.3 控件尺寸、圆角、边框、阴影与层级

- **控件高度**：`24px` (`h-6`) 为 `Button size="compact"`、`Segmented`、窄胶囊；`28px` (`h-7`) 为默认 `Button size="control"`、`IconButton` (`size-7`)、紧凑输入框；`32px` (`h-8`) 为 `TextInput` 默认、`Select` 触发器（行内可覆写 `h-7`）。
- **圆角**：工作台与外壳（`apps/mac/ui/nsh.json`）为 `xs`/`sm`/`md`/`lg`/`xl`/`full`（`3`/`4`/`6`/`8`/`12`/`9999px`）；官网（`apps/site/src/ui/global.css`）为 `6`/`10`/`14px` 与 `rounded-full` 配暖棕投影（`rgb(91 67 43 / 0.18)`）；灵动岛（`apps/island`）为凹耳连续底角（`closed` `13` / `open` `20`，顶耳 `7`→`11`）。
- **边框与阴影**：卡片与表单用 `1px` `border-line`，焦点切 `border-focus` / `outline-focus`，内部分割用 `border-b border-line`。`nsh.json` 定义静态 `#rrggbbaa` 阴影：`shadow-raise` (`0 1px 2px #00000018`)、`shadow-float` (`0 8px 24px #0000002e`)、`shadow-toggle-thumb` (`0 1px 3px 0 #0000001a, 0 1px 2px -1px #0000001a`)；官网用暖棕投影 `rgb(91 67 43 / 0.14..0.24)`。
- **叠放层级**：`z-10` 回底按钮/固定顶栏/筛选栏；`z-20` `MoreMenu`/`Select`/补全浮层；`z-30` `Dialog`/`Lightbox` 蒙层；`z-40` `ToastHost`/`Tip`/`Bubble`。

## 1.4 字体排版、对比度与图标梯级

- **字体栈**：工作台（`apps/mac/ui/nsh.json`）`sans` 为 `"PingFang SC"`、`mono` 为 `"Menlo"`；原生与终端（`apps/mac/src/platform/theme/mod.rs`、`v/gpui/src/surfaces/terminal/element.rs`）基准 `ui_font_size = 13.0`，等宽默认 `"Maple Mono NF CN"`（回退 `SF Mono`、`JetBrains Maple Mono`、`JetBrainsMono Nerd Font`、`Menlo`、`Monaco` 及 Nerd Font / PingFang SC / Apple Color Emoji）；官网（`apps/site/src/ui/global.css`）标题用 `Songti SC`/`Georgia`，正文 `PingFang SC`/`-apple-system`，代码 `Maple Mono NF CN`/`Menlo`。
- **字号阶梯（`tailwind.fontSize`）**：`text-2xs` (`11/14px` 徽标/键帽)、`text-xs` (`12/16px` 辅列/时间戳/`hint`/标签)、`text-sm` (`13/20px` 正文/按钮)、`text-base` (`14/22px` 对话/工单标题)、`text-lg` (`16/24px` 弹窗头)、`text-xl` (`20/28px` 页主标题)、`text-2xl` (`24/32px` 详情大标题)、`text-3xl` (`30/36px` 空状态展示)。

### 色义与等宽字体

| 语义 | 应写 | 不应写 |
| --- | --- | --- |
| 进行中（运行/同步/检测） | `water`：`Tag tone="info"`、`Dot tone="water"`、`text-water` | 以 `water` 表其他含义 |
| 文字链接 | `text-link underline`（Markdown 与 `TextLink`）；动作入口用 `Button`/`ButtonLink` | 蓝字链接 |
| 编号、计数、实体引用（`#10`、`W-03`） | 中性胶囊：`Tag tone="neutral"`、`CountPill`、`AgentCodeBadge`；Markdown `#12` 与 `[[note:…]]` 走 `crates/rich/src/markdown_ext.rs` `entity_pill` | 蓝底或蓝字编号 |

- `font-mono` 仅用于代码、路径与 ID；数字、时间、计数与 KPI 应使用正文字体加 `tabular-nums`。长路径应使用 `design/PathText.tsx` `PathText`（家目录缩为 `~`，`textOverflow.ts` `middleEllipsis` 中间截断，悬停与复制用全路径）。
- **对比度与截断**：正文与操作入口应满足 WCAG AA；`bg-wheat` 上配 `text-bark-900` (`#2f1f13`，`apps/mac/ui/app/Shell.tsx` 未读角标双主题对比度高于 `7:1`)，`ok-ink`/`warn-ink` 配对应软底。单行文本应置于 `min-w-0` 容器内并加 `truncate`（必要时加 `style={{ numberOfLines: 1 }}`）。
- **图标（`apps/mac/ui/design/Icon.tsx`）**：`IconSize` 限定 7 档：`10`（微标/排序）、`12`（`sm` 按钮/勾号）、`14`（`md`/`lg` 按钮）、`16`（导航/表单）、`20`（副标题/卡片标）、`24`（大工具栏/弹窗）、`48`（`Empty`）。97 枚路径驻留 `v/component/src/icon.rs`（`VvIcon` 无锁 `OnceLock` 缓存），TS 仅留 `apps/mac/ui/design/icons.ts` `IconName` 与 `<Icon name>`。主题图标应传 `<Icon tone="on-rail" alpha={0.65}>`；不应把 `mix()`/`tone()` 结果传入 `color`（`color` 仅留给固定色）。

## 1.5 动效时长与缓动曲线

所有载体应遵循 `reduceMotion()`，工作台与外壳不应添加长动画或过度回弹：

| 载体 | 时长 | 缓动 | 用途 |
| --- | --- | --- | --- |
| 工作台与外壳（`apps/mac/ui/nsh.json`） | `120ms` (`duration-120`)、`180ms` (`duration-180`)、`280ms` (`duration-280`) | `ease-out` `cubic-bezier(0.2, 0.0, 0.0, 1.0)`、`ease-in` `cubic-bezier(0.4, 0.0, 1.0, 1.0)`、`ease-in-out` `cubic-bezier(0.4, 0.0, 0.2, 1.0)`、`ease-spring` `cubic-bezier(0.34, 1.4, 0.64, 1.0)` | `120ms` 按压/悬停/`Segmented`；`180ms` `Toggle`/焦点；`280ms` 折展 |
| 官网（`apps/site/src/ui/global.css`） | `0.15s`–`0.25s` | `--ease-out: cubic-bezier(0.2, 0, 0, 1)` | `@media (prefers-reduced-motion: reduce)` 与 `[data-off]` 关闭全部过渡 |
| 灵动岛（`Island.swift`，macOS 26+） | 展开 `0.42s`（bounce `0.24`）；收起 `0.28s`（bounce `0.08`）；悬停意图 `65ms`；离场宽限 `0.26s` | SwiftUI 120Hz 感知弹簧（`MeshGradient` 氛围光、`.blurReplace`、`.symbolEffect`） | 透明画布零窗口抖动、拖拽防误触、遵循 `accessibilityDisplayShouldReduceMotion` |
