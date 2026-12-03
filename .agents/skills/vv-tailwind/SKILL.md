---
name: vv-tailwind
description: 在 VibeValley 的工作台（apps/mac/ui）、移动端（apps/mobile）与官网（apps/site）写、改或评审 Tailwind 样式、设计令牌与变体组件。
---

# Tailwind 与令牌样式

三处载体共用 `design/tokens.json` 单源令牌（改完跑 `just gen-tokens` 同步，**不手改生成物**）：

| 载体 | 渲染与令牌生成物 | 检查命令 |
|---|---|---|
| 桌面工作台 `apps/mac/ui` | `nsh`（无 CSS 文件）→ `apps/mac/ui/design/theme.json`、`apps/mac/ui/nsh.json` | `just check --only mac` |
| 移动端 `apps/mobile` | `nsh/mobile` → `apps/mobile/design/theme.json`、`apps/mobile/nsh.json` | `just check --only mobile` |
| 官网 `apps/site` | Tailwind v4 `@theme static` → `apps/site/src/ui/global.css` | `vp check`（`vibevalley/style-attrs`） |

令牌取值与视觉层次查 `design/tokens.json`、[哲学与令牌](docs/design/01-philosophy-and-tokens.md) 与 [Agent UI 指南](docs/design/08-agent-ui-guide.md)；组件范例看 [Button](apps/mac/ui/design/Button.tsx)、[Tag](apps/mac/ui/design/Tag.tsx)、[Icon](apps/mac/ui/design/Icon.tsx)。

## `nsh`（桌面与移动端）

- **字样式挂在 `<Text>`**：`nsh` 不从父 `View` 继承字色与字号，文字必须包在 `<Text class="text-...">` 里。
- **只用令牌名**：新增语义色须同时写 `light` / `dark` 进 `design/tokens.json` 后跑 `just gen-tokens`。
- **半透明与动态值**：半透明色用 `mix("wheat", 0.25)`、按名取色用 `tone("leaf")`（`apps/mac/ui/design/tone.ts`）；按数据计算的尺寸/坐标写对象 `style`。
- **变体与 `class` 透传**：多变体用 `Record<Variant, string>`；组件收 `class?: string` 仅用于调用方补布局/外边距，修改颜色、高度或内边距应加 `tone`/`size` 属性，不靠 class 顺序覆盖。

## 官网（Tailwind v4）

- `@theme static` 已清空默认色板与尺度，未登记的默认类名不生效；任意值仅用于几何布局，引用变量写 `p-(--gutter)`。
- 静态内联 `style` 会被 `vibevalley/style-attrs` 拦截；同属性条件样式写互斥三元，不拼动态 class 字符串。

## 验证与排障

- 桌面 UI 改动跑 `just check --only mac` + `just vdp <场景...> --ui-only`（浅/深双主题核图）；官网跑 `just site-check && just site-build`。

| 现象 | 先查 |
|---|---|
| class 不生效 | `design/tokens.json` 是否存在该令牌并已 `just gen-tokens` |
| 字色/字号无效 | class 是否误挂在 `View` 而非 `Text` |
| 深色主题颜色错 | 是否漏配 `dark` 或误用了不随主题切换的固定色 |
| 调用方 class 未生效 | 同属性冲突，改给组件增开变体属性 |
