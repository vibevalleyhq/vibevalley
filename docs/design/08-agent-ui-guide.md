# 第八篇：AI Agent UI 开发与审查指南

本指南收敛工作台与原生壳的设计硬约束，供编写与评审界面代码的 Agent 直接核对。

## 8.1 开发前核对

1. **判定渲染载体**：工作台与外壳（`apps/mac/ui/{App.tsx,app,features,farm,workspace}/`）应使用 `nsh` Tailwind 令牌与 `apps/mac/ui/design/` 原子（外壳共享样式在 `apps/mac/ui/workspace/chrome.tsx`）；官网（`apps/site/`）应使用 Tailwind v4 读 `apps/site/src/ui/global.css` `@theme static`；原生 GPUI/纸雕/终端（`apps/mac/src/`）应使用 `theme.rs` 与 `diorama::DioramaScene`。
2. **复用共用原语**：新建跨模块帮手前应查 [primitives.md](docs/reference/primitives.md) 与 `apps/mac/ui/design/`，不应抄写重复按钮、标签、弹窗、分栏或复选框。
3. **两套图标边界**：工作台图标应仅用 `crates/rich/src/icon.rs`（`VvIcon`）与 `apps/mac/ui/design/icons.ts`（`IconName`）的 `reicon`（`<Icon name>`）；头像、引擎与品牌图应仅取 `vibevalley-assets` 同步至 `assets/{avatars,engines,brand,icons}/` 的产物；两者均不应以 emoji 替代或在页面用 `<Canvas>` 手绘路径。

## 8.2 样式、色彩与布局纪律

1. **令牌与色义**：工作台应仅用源自 `design/tokens.json` 生成至 `apps/mac/ui/design/theme.json`（`bg-page`/`bg-side`/`bg-rail`/`text-ink`/`text-muted`/`border-line`/`bg-accent`/`leaf`/`wheat`/`berry`/`water` 等）与 `apps/mac/ui/nsh.json`（`fontSize`/`radius`/`ease`/`shadow`）的令牌，不应写死 hex 或直改生成产物（新增色应改 `tokens.json` 后跑 `vpx scripts/gen/tokens.ts`）。色义应单义：`water` 仅表进行中，链接用 `text-link underline`，编号与实体用中性胶囊，`font-mono` 仅给代码/路径/ID，数字用正文字体加 `tabular-nums`（[色义与等宽字体](docs/design/01-philosophy-and-tokens.md#色义与等宽字体)）。动态半透明应调 `apps/mac/ui/design/tone.ts` `mix(name, weight)`；状态标签宜用 `bg-ok-soft text-ok-ink`、`bg-warn-soft text-warn-ink`、`bg-bad-soft text-berry`、`bg-hover text-muted`，不应以 Papertrails 固定色或手写 `mix("wheat", 0.22)` 充当双主题徽标。
2. **`nsh` 样式与响应式（[vv-tailwind](.agents/skills/vv-tailwind/SKILL.md)、[nsh-tsx.md](docs/style/nsh-tsx.md)）**：字色与字号应直接挂在 `<Text>`；模板应写 `class`，不应写 `className` 与 `classList`（官网由 `vibevalley/style-attrs` 拦截）。分支应用 `<If when={...} else={...}>`，列表应用带稳定 `key` 的 `<Each>`/`<List keyExtractor={...}>`，不应解构 `props` 或提前读访问器，派生应用 `computed()`。变体应用 `Record<Variant, string>`，调用方 `class?: string` 仅补布局与外边距，覆写外观应增开 `tone`/`size`。
3. **截断、页面布局与控件复用**：弹性行文字父容器应带 `min-w-0 flex-1`、文字带 `truncate`。页面仅两种宽度：全宽工作区（`width="wide"`）与阅读型居中限宽（`prose` `max-w-3xl` / `manage` `max-w-5xl`，正文用 `<PageBody width>`，`Scroll` `contentClass` 用 `apps/mac/ui/design/layout.tsx` `pageColumn[width]` 加 `px-6`）。一级页顶栏应仅用 `PageHeader`（`44pt`/`h-11`，控件放 `right`，阅读页传同 `width`）。控件应复用 `SearchField`/`ButtonLink`/`CountPill`/`Banner`/`Kbd`/`SidebarSection`/`Empty` (`compact`)/`Toggle`/`Checkbox`/`Segmented`；外框 `rounded-lg` (`8px`) 内嵌 `rounded-md` (`6px`) 或 `rounded-sm` (`4px`)。
4. **选中零位移与视觉统一**：选中/聚焦不应改变 `borderWidth`（`border`↔`border-2`、`1`↔`0`/`2`）、条件 `padding`、横排控件与侧栏字重（`font-normal`↔`font-medium`/`font-semibold`）或插入流内元素；应保持恒定 `border`（无框用 `border-transparent`）并叠放 `pointer-events-none absolute inset-0`（GPUI `.absolute()`），横排胶囊恒定 `font-medium`（由 `scripts/audit/ui-tokens.ts` `selection-layout-shift` 检查）。侧栏单选用 `bg-selected` + `<ActiveBar />`（`2px`）+ `font-medium`；选中框用 `border-accent bg-selected`，`border-focus`/`outline-focus` 仅留给 `focus-visible`/`focus-within`；按压反馈工作台用 `active:translate-y-px`、外壳用 `active:opacity-80`（不应 `active:scale-*`）；气泡用 `Bubble`。
5. **四级表面抬升与防错**：表面严格按 `rail → side → page → elevated` 递增；携带 `shadow-float` 的 `Dialog`/`MoreMenu`/`Select`/`Popover`/`DisplayMenu` 与 `bg-side` 内抬起件（`Segmented`、`Board`、`Palette`）应使用 `bg-elevated`，`ToggleSwitch`/`Slider` 圆钮双主题用 `bg-paper`，不应写死 `rgba(...)`。不应盒套盒或常驻编辑 chrome；浮动工具条不应遮正文；`<Scroll horizontal>` `contentClass` 应显式含 `flex-row`；`Canvas`/白板深色模式不应渲染 `#ffffff`；表格引用格仅留单一主入口，窄容器应加 `truncate`/`line-clamp-*`；核心锚点宜用 `Button`/`Segmented` 或 `apps/mac/ui/infra/vdpProbe.ts` `useVdpNode`/`<VdpAnchor>` 零开销接入。
6. **按钮、提示与 hover 显隐（#232）**：带字按钮不应挂同文 tooltip（`vibevalley/tooltip-repeats-label`）；纯图标按钮应配 `accessibilityLabel` 与 `tooltip`（首选 `IconButton`，`vibevalley/icon-button-needs-tooltip`）。`design/Tip.tsx` `Bubble` 统一 `TOOLTIP_DELAY_MS = 500`、相邻 300 ms 切换、拖拽调 `holdTooltips(true)`（`Splitter` 已接）。仅次要操作可 hover 显隐，且应对键盘可见（`group-focus-within:opacity-100`/`focus-visible:opacity-100`，`hover-reveal-needs-focus` 查），工具条最多 3 动作加「···」。每区最多 1 主 + 2 次按钮，危险操作进「···」配 `ConfirmButton tone="danger"`/`ConfirmDialog`。动词取 `design/verbs.ts`，可撤销修改用 `toast(text, "info", { undo })` 给 5 秒撤销与 ⌘Z。

## 8.3 状态、键盘与多语言

- **状态只读与显式模型**：TS 组件不应推算工单阶段、作物状态或排队位置；缺字段应改 `crates/protocol/src/contract/` 与 Rust `reduce` 后跑 `just gen-protocol`。复杂交互应抽入纯函数模型（`closeFlow.ts`/`draftSubmit.ts`/`libraryView.ts`），销毁用 `ConfirmButton`，发消息与建单用 `createAct`/`newSendKey` 防重放，不应硬编码睡眠等待。
- **键盘与词典**：可点击 `<View>` 应配 `role="button"`、`accessibilityLabel` 与 `focus-visible:outline-2 focus-visible:outline-focus`；新快捷键应登记 `apps/mac/ui/design/shortcuts.ts`（入 `ShortcutSheet`）。用户可见文案应录入 `crates/i18n/locales/{zh,en}/` 并以 `t("key")` 调用。

## 8.4 提交前自查清单

- [ ] **令牌与静态护栏**：跑 `vpx scripts/gen/tokens.ts --check` 与 `vpx scripts/audit/ui-tokens.ts`（改 `design/tokens.json` 后先跑 `vpx scripts/gen/tokens.ts`）。
- [ ] **页面与协议检查**：工作台跑 `just check --only mac`；官网跑 `just site-check`；改协议先跑 `just gen-protocol`。
- [ ] **词典与生成物**：跑 `just gen-i18n-check`（改词典先跑 `just gen-i18n`）与 `vpx scripts/gen/primitives.ts --check`（改原语先跑 `vpx scripts/gen/primitives.ts`）。
- [ ] **文档核对**：跑 `vpx scripts/docs/doc-links.ts`、`vpx scripts/docs/glossary.ts`、`vpx scripts/docs/stale-names.ts`。
- [ ] **双主题 VDP 截图**：按 [vv-acceptance 的应用分册](.agents/skills/vv-acceptance/references/app.md) 跑 `vp run vdp <场景...> --ui-only --out /tmp/vv-vdp`，核验 `index.html`/`manifest.json` 与浅/深 PNG 无截断、遮挡或表面失真；新流程沉淀进 `scripts/vdp/scenarios/`。
