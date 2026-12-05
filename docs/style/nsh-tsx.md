# NSH TSX 编码与响应式规范

`apps/mac/ui` 与 `apps/mobile/src` 运行在 `nsh`（`0.7.1`）细粒度响应式模型上，非 React 整树重渲染。违背规范会导致子树重挂、滚动跳动、输入失焦、菜单误关与列表串态。格式、命名与样式另见 [code.md](docs/style/code.md)、[naming.md](docs/style/naming.md) 与 [08-agent-ui-guide.md](docs/design/08-agent-ui-guide.md)。

## 核心心智模型

`nsh` 将 TSX 编译为 `nsh:rt` 原语（`element`/`prop`/`bindProp`/`insert`/`cond`/`each`/`component`）：

1. **组件函数仅挂载时执行一次（`untracked`）**：后续更新只驱动 `bindProp`/`insert`/`cond`/`each`/`computed`/`effect`。
2. **props 经 getter 延迟求值**：应在 JSX、闭包、`computed` 或 `effect` 内读 `props.x`；顶层解构或提前赋值会冻结首帧。
3. **节点复用看 JS 对象身份**：`insert`/`bindProp` 重建元素会卸载重挂整棵子树，丢失 `<Scroll>` 偏移、`<Tree>` 态、`<Input>` 焦点、`<WebView>` 文档与局部 `signal`。

## 规则

1. **动态 JSX 分支用 `<If>`**：JSX 子节点、属性（`tooltip`/`right`/`else`）与渲染回调中的条件 JSX 应使用 `<If when={...} else={...}>`，不应使用裸三元或 `&&`（静态属性如 `class`/`style`/`disabled` 可用三元）。多分支应在 `else` 内嵌套 `<If>`，避免 `nsh` 双层 thunk 重挂（例：`apps/mac/ui/workspace/Sidebar.tsx`、`FileTree.tsx`、`features/agent/session/RunsPage.tsx`）。`<If>` 函数子节点内不应顶层解包 `const x = v()`。
2. **动态列表用 `<Each key>` 或 `<List keyExtractor>`**：不应在 JSX 用 `.map()` 或返回 JSX 数组的 IIFE。`<Each>` 应传稳定主键 `key={(x) => x.id}`（定序原地编辑可用 `key="index"`），否则对象按指针比较导致每次帧推整列重挂。`<List>` 复用单元格时，应以 `effect`/`createEffect` 监听主键重置局部 `signal`，或外提为按主键索引的 `Set`/`Map`（例：`features/channel/views/MessageList.tsx`、`features/agent/session/WorkLog.tsx`）。
3. **不解构 `props`，不提前读响应式值**：禁用参数解构与顶层 `const { a } = props`，透传拆分用 `split(props, [...])`。组件或回调顶层不应提前读 `props.x`/`signal()`/`item()`，需挂载快照时显式包 `untracked(() => ...)`。高频局部状态传给 `render prop` 时应传访问器 `() => T`（如 `tools?: (hovered: () => boolean) => JSX.Element`），避免移出鼠标卸载菜单。
4. **派生缓存、定时器与滚动容器**：多处读取、`O(N)` 建表（`byId`/`memberMap`/`detailFor`/`worktreeMetaMap`）或 `effect`/`<If>` 布尔条件应用 `computed()`。同一 `effect` 不应既读又写同一信号并返回 `clearTimeout`（自取消陷阱），短暂提示应拆独立 `effect` 或用 `infra/base/timer.ts` 的 `useTimeout()`。组件内不应直调 `setInterval`，应用 `useNow(ms)`（`infra/base/dom.tsx`）或 `useInterval(fn, ms)`。`<Tree>` 自带纵向 `<Scroll>`，不应外包同轴 `<Scroll>`；其余同轴嵌套内层应设最大高度（如 `max-h-40`）。
5. **高频输入、拖拽与持久化解耦**：
   - `onSelectionChange` 先比 `untracked(selection)`；`onChange` 与 `Splitter` 拖拽跳过等值写入（`Composer.tsx`、`design/Splitter.tsx`）。
   - 频道草稿经 `drafts.text` 内存缓冲 `250 ms`（`DRAFT_DEBOUNCE_MS`），在发送清空、`put` 及 `pagehide`/`beforeunload` 经 `flushDrafts()` 刷盘（`features/channel/model/composing.ts`）。
   - 持久化用按键合并队列：`createPersistentStorage`（`apps/mac/ui/infra/state/storage.ts`）与 `createCoalescedStorage`（`apps/mobile/src/infra/storage.ts`），退出与测试调 `flush()`。
   - `prefs`（`infra/state/prefs.ts`）用 `Object.is`/`===` 守卫写盘，消费侧用 `usePrefs(select)` / `usePaneWidth` 窄订阅。
   - `keymap.bind` 放进 `effect()` 并以 `computed()` 低频布尔条件守卫，不直接读原始文本信号。
6. **乐观交互先行与失败回滚**：
   - **发送即清空并插占位**：Workspace Chat（`workspace/ChatPane.tsx`，负 `seq` + `inFlightOptimistic` + `"starting"`）、Channel Chat（`composing.ts` `chatSay` + `pendingLines` `"sending"`/`"failed"`）、FarmPhone（`farm/FarmPhone.tsx`）与 Mobile（`ChannelsTab.tsx`）提交时立即清空草稿并插占位，不阻塞输入。
   - **防空 `history` 擦除**：`WorkspaceChatPane` 收到慢启动初始空 `history` 时保留未匹配回显的在途负 `seq` 占位。
   - **安全回滚与幂等**：失败回填原草稿前应校验当前输入与附件为空（`untracked(draft) === ""`），不应覆盖用户新输入；发送与重试复用同一 `sendKey`（`newSendKey()`）。

## 静态检查清单

`nsh check` 编译器与 `ward guard`（[ts_guard.rs](v/ward/src/ts_guard.rs) 与 [ward.toml](ward.toml)）覆盖以下响应式与样式纪律：

| 规则 | 拦截对象 | 改法 |
|---|---|---|
| `vibevalley/nsh-no-jsx-conditional` | JSX 或渲染回调中裸三元 / `&&` / `\|\|` 产出 JSX | 改用 `<If when={...} else={...}>`（多分支嵌套） |
| `vibevalley/nsh-no-jsx-map` | 产出 JSX 的 `.map()` 或返回 JSX 的 IIFE | 改用 `<Each of={...} key={...}>` 或 `<List keyExtractor={...}>` |
| `vibevalley/nsh-each-key` | 缺 `key` 的 `<Each>` | 补稳定主键 `key={(x) => x.id}` 或 `key="index"` |
| `vibevalley/nsh-no-props-destructure` | 参数解构或顶层 `const { a } = props` | 直接读 `props.a`，透传用 `split(props, [...])` |
| `vibevalley/nsh-no-props-spread` | `{ ...props }` 或 `Object.assign(..., props)` | 用 `split(props, [...])` 或按字段读取 |
| `vibevalley/nsh-no-eager-accessor` | 组件或渲染回调顶层提前读 `props.x`/访问器/`use*()` | 移入 JSX、闭包、`computed`、`effect` 或 `untracked` |
| `vibevalley/nsh-no-async-reactive` | `async` 组件或 `async` 的 `effect`/`computed` 回调 | 保持同步，用信号/事件驱动异步 |
| `vibevalley/nsh-no-jsx-inline-reactive` | JSX 槽位或内嵌回调中创建 `signal`/`computed`/`effect` | 上提至组件顶层、渲染回调顶层或 hook |
| `vibevalley/nsh-no-react-isms` | 引入 `react`、传依赖数组、`onClick`/`onChangeText`/`htmlFor`、非 `<Each>` 的 `key` | 改用 `nsh` 信号与 `onPress`/`onChange`/`<Each key>` |
| `vibevalley/nsh-selection-change-guard` | `onSelectionChange` 未对比直接 `.set(...)` | 用 `untracked` 比较 `.start`/`.end` 后再写 |
| `vibevalley/nsh-no-self-canceling-effect` | `effect` 同步读又写同一信号且返回 `clearTimeout` | 写入移入定时/事件回调或拆独立 `effect` |
| `vibevalley/nsh-no-view-text-class` | `<View>` 上写不被 GPUI 继承的文本/截断类 | 移到内层 `<Text>` |
| `vibevalley/nsh-scroll-horizontal-flex-row` | `<Scroll horizontal>` 缺 `flex-row` | 为 `contentClass` 或 `class` 加 `flex-row` |
| `vibevalley/no-component-interval` | 组件内直调 `setInterval` | 改用 `useNow(ms)` 或 `useInterval` |
| `vibevalley/nsh-no-direct-storage-in-event` | 输入/拖拽回调内直写 `localStorage`/`Storage` | 用 `drafts.text`、`createPersistentStorage` 或 `prefs` |
| `vibevalley/nsh-keymap-no-text-signal` | `keymap.bind` 的 `effect` 直接读原始文本信号 | 抽为 `computed()` 布尔守卫 |
| `vibevalley/no-base-popup` | `design/` 外从 `nsh/base` 引入弹出类组件 | 从 `design/{Popover,Menu,Field,Combobox,DatePicker}.tsx` 引入（[层栈](docs/subsystems/app.md#页面状态与数据流)） |
| `vibevalley/no-blur-dismiss` | `design/` 外在 `onBlur` 中提交/保存/关闭 | 用 `design/Layer.tsx` `<EditSession>` 或 `TextInput` `onCommit` |
