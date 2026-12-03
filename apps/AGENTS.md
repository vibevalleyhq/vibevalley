# AGENTS.md：客户端与界面规矩

本文件只放 `apps/` 专属规矩；全局红线见根目录 [AGENTS.md](AGENTS.md)，设计体系见 [设计系统](docs/design/README.md) 与 [Agent UI 指南](docs/design/08-agent-ui-guide.md)。

- **计算下沉 Rust，页面只做薄视图**：领域计算、Markdown 与载荷解析、事件流折叠与切片投影放 `crates/core` 与 `crates/rich`；TS 只做薄类型绑定、展示、本地化与局部 UI 交互态（筛选、折叠、选中、草稿、拖拽预览）。页面在边界用 Zod 解码（`satisfies Codec<T.X>`）。
- **NSH TSX 响应式红线**：动态 JSX 分支用 `<If>`，列表用带稳定 `key` 的 `<Each>` 或 `<List>`；不解构 `props`、不提前求值访问器、多处派生用 `computed()`（见 [NSH TSX 规范](docs/style/nsh-tsx.md)）。
- **令牌与样式**：工作台、原生壳与移动端的颜色、圆角、字号、阴影和缓动一律走 `design/tokens.json`（改完跑 `just gen-tokens`），class 写法照 [vv-tailwind](.agents/skills/vv-tailwind/SKILL.md)。
- **两套图标**：工作台线条图标经 `<Icon name>` 走原生 `VvIcon`（移动端与无原生载体走 `iconPaths.gen.ts` 矢量回退）；角色头像、引擎、供应商与品牌图标使用从 `vibevalley-assets` 同步到 `assets/` 的 Papertrails 纸雕产物，不用字符符号代替（见 [图标与令牌](docs/design/01-philosophy-and-tokens.md)）。
- **UI 克制与 VDP 验收**：页面与编辑器遵循「克制、无冗余框线」原则——不画盒套盒与常驻装饰框、编辑/切换控件 hover 或激活才浮现、浮层不遮挡前序内容、`<Scroll horizontal>` 的 `contentClass` 显式带 `flex-row`、双主题下原生画布适配深色表面；高频交互节点经 `useVdpNode` / `<VdpAnchor>` 暴露 `testID`。UI 验收默认跑 `just vdp <场景...> --ui-only`（纯 UI 跳过 Cargo 重编），禁止每轮手搓一次性采图脚本；页面测试用 `nsh/test` 喂样例 `Transport`，`apps/site/` 改动跑 `just site-check && just site-build`。
