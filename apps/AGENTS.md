# AGENTS.md：客户端与界面规矩

仅放 `apps/` 专属且静态门禁未覆盖的约定；全局红线见 [AGENTS.md](AGENTS.md)，设计体系见 [设计系统](docs/design/README.md) 与 [Agent UI 指南](docs/design/08-agent-ui-guide.md)。

- **计算下沉 Rust，页面只做薄视图**：领域计算、Markdown/载荷解析与事件流折叠放 `crates/core` 与 `crates/rich`；TS 只做薄类型绑定、展示、本地化与局部 UI 交互态。
- **TS 边界与校验（Zod 4）**：服务端预期拒绝用 `VibeValleyApiError`（`@vibevalley/protocol`，按 `bizCode` 分支）；可预期分支返回判别联合；长操作透传 `signal?: AbortSignal` 并重抛 `AbortError`；可选字段用 `z.exactOptional(...)`（已开 `exactOptionalPropertyTypes`），辅助编解码写 `satisfies Codec<T.X>`；落盘 JSON 用 `jsonString(X)`；测试用 `vi.useFakeTimers()`。
- **NSH TSX 响应式与样式**：`<Text>` 不继承父 `<View>` 的字色与字号，文字必须包在 `<Text class="text-...">`；动态分支用 `<If>`，列表用带稳定 `key` 的 `<Each>`/`<List>`；不解构 `props`、不提前求值访问器、派生用 `computed()`（[NSH TSX 规范](docs/style/nsh-tsx.md)）。颜色/圆角/字号/阴影一律走 `design/tokens.json`（改完跑 `just gen-tokens`），半透明用 `mix(...)`。
- **两套图标与 UI 克制**：线条图标经 `<Icon name>` 走原生 `VvIcon`；角色头像、引擎、供应商与品牌图标用 `assets/` 纸雕产物，不用字符符号代替。克制无冗余框线，控件 hover/激活才浮现，高频交互节点经 `useVdpNode`/`<VdpAnchor>` 暴露 `testID`。
- **验收**：桌面 UI 跑 `just check --only mac` + `just vdp <场景...> --ui-only`；页面测试用 `nsh/test` 喂样例 `Transport`；官网跑 `just site-check && just site-build`。
