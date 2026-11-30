# 第八篇：AI Agent UI 开发与审查指南

本指南面向在 VibeValley 仓库编写或评审界面代码的 Agent，将工作台与原生壳的设计规矩收敛为可直接核对的施工与验收清单。

## 8.1 开发前核对：先查概念归属与现有原语

1. **先分清改动归属哪个渲染载体**：
   - 工作台与工作区外壳页面（`apps/mac/ui/{App.tsx,app,features,farm,workspace}/`）：统一用 `nsh` Tailwind 令牌 class + `apps/mac/ui/design/` 原子；工作区外壳共享节头与菜单样式集中在 `apps/mac/ui/workspace/chrome.tsx`。
   - 官网站点（`apps/site/`）：用 Tailwind CSS v4 读 `apps/site/src/ui/global.css` 的 `@theme static`。
   - 原生 GPUI/纸雕/终端（`apps/mac/src/`）：用 Rust `theme.rs` 与 `diorama::DioramaScene`。
2. **复用已有的共用原语**：新建跨模块帮手或状态原语前，先查 [primitives.md](docs/reference/primitives.md) 与 `apps/mac/ui/design/` 目录，禁止抄写第二份功能重叠的按钮、标签、弹窗、分栏或复选框。
3. **严守两套图标边界**：工作台按钮、导航与表单操作只能使用 `crates/rich/src/icon.rs`（原生 `VvIcon`）承载、`apps/mac/ui/design/icons.ts` 声明 `IconName` 的 `reicon` 图标（`<Icon name>`）；角色头像、引擎徽标与品牌图只能取从 `vibevalley-assets` 同步的 `assets/{avatars,engines,brand,icons}/`；两者均严禁使用 emoji 替代，也不在页面局部用 `<Canvas>` 手绘新图标路径。

## 8.2 样式、色彩与布局纪律

1. **颜色与字号全部走令牌，写死 hex 必拒**：
   - 工作台只使用源自 `design/tokens.json` 并生成到 `apps/mac/ui/design/theme.json` 的颜色类名（`bg-page` / `bg-side` / `bg-rail` / `text-ink` / `text-muted` / `border-line` / `bg-accent` / `leaf` / `wheat` / `berry` / `water` 等）和 `apps/mac/ui/nsh.json` 定义的 `fontSize` / `radius` / `ease` / `shadow`。
   - 颜色单义：`water` 只表示进行中，文字链接用 `text-link underline`，编号与实体引用用中性胶囊；`font-mono` 只给代码、路径和 ID，数字用正文字体加 `tabular-nums`（[色义与等宽字体](docs/design/01-philosophy-and-tokens.md#色义与等宽字体)）。
   - 需要随主题自适应的半透明底色一律调用 `apps/mac/ui/design/tone.ts` 的 `mix(name, weight)`；状态标签与提醒优先使用语义类组合（`bg-ok-soft text-ok-ink`、`bg-warn-soft text-warn-ink`、`bg-bad-soft text-berry`、`bg-hover text-muted`），工作台 UI 禁止拿不随主题切换的 Papertrails 固定色或手写 `mix("wheat", 0.22)` 当浅/深双主题状态徽标。
   - 新增语义色用途必须同步写入 `design/tokens.json` 后执行 `vpx scripts/gen/tokens.ts` 重生成，不直接手改生成产物。
2. **遵循 `nsh` 样式与响应式规范（[vv-tailwind](.agents/skills/vv-tailwind/SKILL.md)、[nsh-tsx.md](docs/style/nsh-tsx.md)）**：
   - 文字颜色与字号不会从父级 `<View>` 继承，所有字体样式直接挂在 `<Text>` 上。
   - `nsh` 模板统一写 `class`，禁用 `className` 与 `classList`（官网由 `vp check` 中 `vibevalley/style-attrs` 自动拦截）。
   - 动态 JSX 分支统一用 `<If when={...} else={...}>`（多分支嵌套 `<If>`），动态列表统一用带稳定 `key` 的 `<Each>` 或 `<List keyExtractor={...}>`，不解构 `props`、不提前读取访问器，多处读取与索引派生用 `computed()`（完整规则与静态检查见 [nsh-tsx.md](docs/style/nsh-tsx.md)）。
   - 多状态/变体样式表使用 `Record<Variant, string>` 映射每行写一档；调用方传入的 `class?: string` 仅补位置、外边距或弹性拉伸，需要覆盖组件内置背景/高度/圆角时显式给组件增开变体参数（`tone` / `size`）。
3. **单行防撑破、控件复用与圆角降档**：
   - 任何列表行、卡片标题或带徽标的水平行，弹性文字父容器必须带 `min-w-0 flex-1`，文字节点带 `truncate`。
   - **页面只有两种布局**：全宽工作区（看板、表格、画布、终端，`width="wide"`）和阅读型居中限宽（设置、环境详情、总览、队友、项目详情，`prose` `max-w-3xl` 或 `manage` `max-w-5xl`，水平居中）。阅读型正文用 `<PageBody width>`，在 `Scroll` 的 `contentClass` 里用 `apps/mac/ui/design/layout.tsx` 的 `pageColumn[width]` 加 `px-6`，不写左对齐限宽。
   - **一级页顶栏只用 `PageHeader`**：固定 `44pt`（`h-11`）加底线，页面级控件放右槽 `right`、垂直居中；阅读型页面给 `PageHeader` 同一个 `width`，标题和右槽控件对齐下方内容栏的左右缘。不手写第二种高度的顶栏。
   - 控件一律优先复用共用原语：检索框用 `SearchField`，动作链接用 `ButtonLink`，数量徽标用 `CountPill`，行内报错/通知用 `Banner`，键帽提示用 `Kbd`，侧栏折叠组用 `SidebarSection`，空搜索用 `Empty` (`compact`)，开关与复选框用 `Toggle` / `Checkbox`，分段切换用 `Segmented`，禁止在业务页手搓第二份。
   - 外框 `rounded-lg` (`8px`) 内层嵌 `rounded-md` (`6px`) 或 `rounded-sm` (`4px`)，内层圆角始终小于等于外框减内边距。
4. **选中态与聚焦态零位移原则**：
   - 选中、聚焦或激活状态严禁改变元素外盒尺寸或挤动兄弟元素：禁止在选中态切换不同的 `borderWidth`（如 `border` 与 `border-2` 互切、`borderWidth: 1` 与 `0`/`2` 互切）、条件 `padding`、横排自适应宽度控件与侧栏行上的字重跳变（`font-normal` ↔ `font-medium`/`font-semibold`），以及向水平布局内插入流内占宽元素。
   - 需要更强描边、左竖条或聚焦条时，保持外框恒定 `border`（无框态配 `border-transparent`），并在容器内叠放 `pointer-events-none absolute inset-0`（或 GPUI `.absolute()`）的非占位指示层；横排选项卡/胶囊统一保持 `font-medium`（静态规则由 `scripts/audit/ui-tokens.ts` 的 `selection-layout-shift` 检查）。
5. **跨端视觉语法与按压反馈统一**：
   - 侧栏单选列表统一采用 `bg-selected` + 左侧 `2px` 竖条 `<ActiveBar />` + 恒定 `font-medium`（未读消息等语义徽标除外）。
   - 选中态边框统一用 `border-accent bg-selected`；`border-focus` 与 `outline-focus` 严格保留给键盘 `focus-visible` 与输入框 `focus-within`。
   - 按压反馈不改变几何尺寸（工作台用 `active:translate-y-px`，工作区外壳紧凑控件用 `active:opacity-80`，禁止 `active:scale-*` 缩框）；提示气泡统一采用深墨水底色与 `14%` 反色边界（`Bubble`）。
6. **双主题四级表面抬升规则（Light / Dark Parity）**：
   - 背景严格遵守 `rail → side → page → elevated` 四级递增，确保深色模式下浮层始终比主底更亮而不出现「深色沉底倒挂」：
     - 所有携带 `shadow-float` 的弹窗（`Dialog`）、菜单（`MoreMenu` / 工作区右键菜单）、下拉列表（`Select`）、弹层（`Popover` / `DisplayMenu`）、浮动操作条以及在 `bg-side` 容器内抬起的控件（`Segmented` 滑块、看板卡片 `Board`、命令面板 `Palette`）统一使用 `bg-elevated`。
     - 开关与滑块的圆钮（`ToggleSwitch`、`Slider`）在浅/深双主题下统一使用暖纸白 `bg-paper` 保持实体触感。
     - 工作台与工作区外壳禁止写死 `rgba(...)` 或亮/暗手工特例。
7. **编辑态克制与高频布局防错（实测避坑）**：
   - **去装饰框与按需显露**：拒绝盒套盒（外框套内框再套微标）与常驻编辑 chrome（如恒亮块级标签、双重导航栏或重复预览条）；操作工具条与切换按钮只在 hover 或块/行激活时浮现。
   - **浮动工具条零遮挡**：激活块上方的行内格式化条或悬浮菜单必须预留安全间距或置于安全侧，禁止盖住前一条卡片、标题或正文文字。
   - **横向滚动必须显式 `flex-row`**：在 `nsh` 中使用 `<Scroll horizontal>` 时，`contentClass` 必须显式包含 `flex-row`（如 `flex-row items-start gap-3 p-3`），否则多列看板或画廊会退化成垂直堆叠。
   - **原生自绘表面必须双主题对齐**：`Canvas` / 白板等基于底图或自定义画布的控件在深色模式下不得继续渲染刺眼 `#ffffff` 亮白背景，必须随主题切换暗色表面。
   - **密排表格与侧栏防截断**：表格中的引用单元格只保留单一主交互入口（不要把链接胶囊与选择下拉并排挤成双重省略号）；右栏大纲与窄标题容器必须显式加 `truncate` 或 `line-clamp-*`，禁止在容器右缘硬切掉半个汉字。
   - **零开销挂接 VDP 探针**：核心页面根容器、视图切换控件与高频交互锚点优先使用 `Button` / `Segmented` 或在 `apps/mac/ui/infra/vdpProbe.ts` 中通过零开销 `useVdpNode` / `<VdpAnchor>` 登记（未开启 VDP 时即时返回，零运行时损耗），供 `scripts/vdp/` 场景脚本稳定点击与等待。

8. **按钮、提示与 hover 显隐的取舍（#232）**：
   - **tooltip 只给纯图标按钮**：带可见文字的按钮不挂同文 tooltip（`vibevalley/tooltip-repeats-label`）；纯图标按钮必须同时有 `accessibilityLabel` 与 `tooltip`，写名称加快捷键，首选 `IconButton`（`vibevalley/icon-button-needs-tooltip`，先在 `design/`、`app/` 生效）。必要信息（日期、完整标题）直接显示，tooltip 只放补充信息。
   - **统一时机**：`design/Tip.tsx` 的 `Bubble` 统一 `TOOLTIP_DELAY_MS = 500`，相邻元素间 300 ms 内移动立即切换；拖拽期间调 `holdTooltips(true)` 压住提示（`Splitter` 已接）。
   - **hover 显隐**：高频操作常驻但弱化（浅色图标）；只有行内次要操作才 hover 显示，而且必须对键盘同样可见（`group-focus-within:opacity-100` 或 `focus-visible:opacity-100`，`ui-tokens` 的 `hover-reveal-needs-focus` 查），并有右键菜单或快捷键等价路径；hover 工具条最多 3 个动作加「···」，不遮正文。
   - **数量**：每个区域最多 1 个主按钮加 2 个次按钮，其余进「···」；危险操作进「···」并用 `ConfirmButton tone="danger"` 或 `ConfirmDialog` 二次确认。
   - **动词表**：确认与取消按钮的字取自 `design/verbs.ts`（创建、保存、删除、取消，忽略只用于建议）；可撤销的即时修改用 `toast(text, "info", { undo })` 给 5 秒撤销与 ⌘Z。

## 8.3 状态、并发与键盘可达性

1. **核心状态只读不折**：禁止在 TS 组件内部自行推算工单阶段文案、农田作物状态或帮工排队位置；缺字段时到 `crates/protocol/src/contract/` 补契约与 Rust `reduce` 后执行 `just gen-protocol` 重生成协议。
2. **显式状态机与幂等保护**：多步弹窗、提交锁与复杂视图选择必须抽离至独立纯函数模型文件（如 `closeFlow.ts`、`draftSubmit.ts`、`libraryView.ts`），销毁动作使用 `ConfirmButton`，发消息与建单使用 `createAct` / `newSendKey` 防重放，绝不引入硬编码睡眠等待。
3. **键盘一等可达与无障碍完备**：可点击 `<View>` 须附带 `role="button"`（或对应语义角色）、`accessibilityLabel` 与明确焦点环样式（`focus-visible:outline-2 focus-visible:outline-focus`）；新快捷键登记入 `apps/mac/ui/design/shortcuts.ts` 以便 `ShortcutSheet` 自动收录，不与全局或 `Workspace` 热键冲突。
4. **多语言不漏键**：面向用户的全部文案必须录入 `crates/i18n/locales/{zh,en}/` 词典并以 `t("key")` 调用，同时在页面中核验中英文双语长度不会挤乱排版。

## 8.4 提交前强制自查清单

改完代码准备交付前依次确认并运行对应校验命令：

- [ ] **令牌与静态护栏检查**：运行 `vpx scripts/gen/tokens.ts --check` 与 `vpx scripts/audit/ui-tokens.ts` 确认零漂移与零违规（改动 `design/tokens.json` 后先跑 `vpx scripts/gen/tokens.ts`）。
- [ ] **页面级静态检查**：工作台修改执行 `just check --only mac`；官网修改执行 `just site-check`；协议修改先跑 `just gen-protocol` 再验证。
- [ ] **词典漏翻与多余检查**：运行 `just gen-i18n-check` 确认无缺失或未用键（若改动词典则先运行 `just gen-i18n`）。
- [ ] **生成产物一致性检查**：运行 `vpx scripts/gen/primitives.ts --check`（若有导出原语增删先运行 `vpx scripts/gen/primitives.ts` 刷新）。
- [ ] **文档与术语核对**：涉及文档或规范更新时运行 `vpx scripts/docs/doc-links.ts`、`vpx scripts/docs/glossary.ts` 与 `vpx scripts/docs/stale-names.ts`。
- [ ] **双主题真实截图比对（两层脚本化 VDP）**：按 [vv-acceptance 的应用分册](.agents/skills/vv-acceptance/references/app.md)优先运行内置 TS 场景脚本 `vp run vdp <场景...> --ui-only --out /tmp/vv-vdp`（纯改 `apps/mac/ui` 时只重打 JS 包，跳过 Cargo 重编），打开产出的 `index.html` / `manifest.json` 与浅色/深色 PNG 集中核验无截断、无遮挡重叠、无深浅主题表面失真；新增页面流程直接沉淀进 `scripts/vdp/scenarios/`。
