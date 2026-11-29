# nsh 0.7.1 的内存问题

给 [nsh](https://github.com/longbridge/nsh) 上游的五份缺陷报告，都在 `nsh-base`、`nsh-platform-gpui` 0.7.1 的源码里对过。行号指 crates.io 上 0.7.1 的源码。

| 编号 | 问题 | 位置 | 规模 | VibeValley 的绕法 |
|---|---|---|---|---|
| A | JS 节点视图让卸载后的编辑器活着 | `nsh-base` `src/rich_editor/js/node_views.rs:96`、`:222` | 测过：含约 20 个行内引用的文档，每进一次页面涨 44 MB | 行内引用不用 `addNodeView`，改用 `renderText` 原生画（[RichInlineField.tsx](apps/mac/ui/features/note/doc/RichInlineField.tsx)） |
| B | 插件回调和事件回调放在线程局部表里，是 JS 的 GC 根 | `nsh-base` `src/rich_editor/js/plugins.rs:101`、`src/rich_editor/js/mod.rs:78` | 每个泄漏的编辑器带着它所在的页面 | 交给编辑器的回调经可释放的转发器（[editorCallbacks.ts](apps/mac/ui/features/note/doc/editorCallbacks.ts)） |
| C | `canvas` 画文字时复制整个字体文件 | `nsh-platform-gpui` `src/canvas.rs:2408` | PingFang.ttc 是 78 MB，每个用到的字面各复制一份 | 没有 |
| D | 每个编辑器重新编译同一批正则 | `nsh-base` `src/rich_editor/extensions/starter.rs:812` | 入门套件的规则每个编辑器 28 个，带排版规则再加约 22 个 | 没有 |
| E | 每个引擎、每次注册字体都列出系统的全部字体 | `nsh-platform-gpui` `src/text.rs:291`、`:417` | 测过：启动后 CoreText 约 30 MB（3.2 万个 `XTFontRegistryProtocol` 代理） | 没有 |

## A：JS 节点视图让卸载后的编辑器活着

**现象。** 页面里的 `<RichEditor>` 用了带 `addNodeView` 的扩展。卸载页面后，`nsh_core` 的节点表和布局树表不回落；再进一次页面再涨一次。

**复现。**

1. 建一个扩展，`addNodeView` 返回一个组件，组件读 `props.node` 画一个行内原子节点。
2. 用这个扩展调 `createRichEditor`，文档里放 20 个这种节点，挂到 `<RichEditor editor={...} />`。
3. 挂载、卸载这个页面 10 次，每次卸载后触发一次 JS 垃圾回收。
4. 结果：进程的堆每轮都涨，`JsNodeView` 的 `Drop` 一次也不运行。

**根因。** 三处引用连成一个 JS 垃圾回收看不见的环：

- 会话拥有节点视图：`create_rich_editor` 把 `Arc<JsNodeView>` 放进 `editor.session.set_node_views(...)`（`src/rich_editor/js/mod.rs:1176`）。
- 节点视图的组件函数由线程局部表 `ENTRIES` 持有（`src/rich_editor/js/node_views.rs:96`），`JsNodeView` 被丢弃时才清掉（`:141`）。`ENTRIES` 里的 `Rc<dyn CallbackHandle>` 是 JS 的 GC 根。
- 每个节点视图元素的 `Shared` 强持有会话：`editor: Instance<RichEditorSession>` 和 `session: EditorSession`（`:222`–`:229`）。`Shared` 由 `NodeViewValue`、`RichNodeViewProps` 的 JS 对象、`create` 里的 `effect` 和 `cleanup` 闭包持有（`:176`–`:201`）。

组件函数的闭包够得到会话的 JS 句柄时（组件所在的页面作用域里有 `editor`，或者组件留着 `props`），环是：`ENTRIES` → 组件函数 → 页面作用域 → 会话 → `JsNodeView` → `ENTRIES` 的这一项。表项只在会话被回收后清掉，会话又从表项可达，所以两边都不释放，页面的元素跟着留在节点表里。

**建议的修法。**

- `<RichEditor>` 视图卸载时显式清掉会话的节点视图（`set_node_views(NodeViews::new())`），或者给会话加 `destroy()`，由视图的 `cleanup` 调用。表项的生命周期应跟视图，不跟会话的最后一个句柄。
- `Shared` 里的 `editor` 和 `session` 改成弱引用，`getPos`、`updateAttributes`、`deleteNode` 在会话已释放时什么也不做。

## B：插件回调和事件回调是 GC 根

**现象。** 传给 `createRichEditor` 的插件回调（`filterTransaction`、`appendTransaction`、`captureKeys`、`dispatchTransaction`、`transformPasted`、`handlePaste`）和 `on(...)` 的监听函数捕获了组件作用域时，卸载后组件、它的元素和编辑器都不释放。

**复现。**

1. 在组件里调 `createRichEditor`，传一个读组件 `props` 的 `handlePaste`。
2. 把 `editor` 留在同一个组件作用域里，挂到 `<RichEditor>`。
3. 挂载、卸载 10 次，每次触发垃圾回收。
4. 结果：`HOOKS` 表的项数每轮加一，不回落。

**根因。** 回调放在线程局部表里：`HOOKS: HashMap<u64, Hooks>`（`src/rich_editor/js/plugins.rs:101`）和 `EVENT_HOOKS: HashMap<u64, Callback<JsonValue>>`（`src/rich_editor/js/mod.rs:78`）。表项在最后一个 `HookRef`（`plugins.rs:148`）或 `EventHook`（`mod.rs:111`）被丢弃时才移除，而 `SessionParts` 把 `Arc<HookRef>` 分给这个编辑器的每个 `RichEditorSession` 句柄（`mod.rs:416`–`:441`），节点视图的 `Shared` 也拿一份。表是 GC 根，所以只要回调的闭包够得到任何一个会话句柄，回调和会话互相保活。

**建议的修法。**

- `<RichEditor>` 卸载或 `destroy()` 时清空这个编辑器的 `Hooks` 和事件监听，不等最后一个句柄。
- 回调改由会话的 JS 对象持有（JS 引擎能追踪的属性），线程局部表只留弱引用，让垃圾回收看得见这个环。

## C：`canvas` 画文字时复制整个字体文件

**现象。** 第一次在 `<Canvas>` 上用某个字体画文字后，堆里多出一份和字体文件一样大的缓冲区。中文界面的 PingFang.ttc 是 78 MB。

**复现。**

1. 在 macOS 上建一个 `<Canvas>`，`font` 设成 PingFang SC，调一次 `fillText("你好", 0, 20)`。
2. 用 `heap` 或 Instruments 看进程。
3. 结果：多出一个约 78 MB 的 `Arc<[u8]>`，来自 `find_font_file`；再用另一个字重，再多一份。

**根因。** `find_font_file`（`src/canvas.rs:2369`）经 `fontdb::Database::with_face_data` 拿到字体文件的字节（fontdb 给的是内存映射），再用 `data: Arc::from(data)`（`:2408`）整份复制进 `FontFile`（`:2178`）。`FontFile` 按 `FontId` 缓存在 `fonts.by_id` 里，进程存活期间不释放；同一个 `.ttc` 的每个字面、字重各有一个 `FontId`，各复制一份。

另一处：`Replay::before`（`:1774`）在后画的内容和待画文字重叠时，调 `try_pixmap(self.size.0, self.size.1)` 新开一张整个画布大小的 CPU 位图，图文交替的画布每交替一次多一层。

**建议的修法。**

- `FontFile` 持有内存映射或 `fontdb` 的共享数据（`Database::face_source` 给出路径，自己 `mmap`；或 `make_shared_face_data`），不复制；同一文件的各字面共用一份。
- 分层位图按这一层实际画到的范围（脏矩形）分配，不按整个画布。

## D：每个编辑器重新编译同一批正则

**现象。** 一篇文档每个块一个编辑器时，`create_rich_editor` 的耗时和内存里正则占大头。

**复现。**

1. 在一个页面里循环调 200 次 `createRichEditor()`（默认扩展）。
2. 结果：`Regex::new` 的调用次数随编辑器个数线性增长，每个编辑器各留一套编译结果。

**根因。** 输入规则和粘贴规则都经 `regex(pattern)`（`src/rich_editor/extensions/starter.rs:812`）现场 `Regex::new`，没有缓存：

- `type_rules`（`starter.rs:845`）经 `src/rich_editor/extensions/kit.rs:260`–`:421` 编译 21 个：引用、无序列表、有序列表、任务项各 1 个，代码块 2 个，标题 6 个，分割线 1 个，图片 1 个，粗体 2 个，斜体 2 个，删除线、高亮、行内代码各 1 个。
- `mark_paste_rules`（`kit.rs:445`）编译 7 个。
- `input_rule_list`（`starter.rs:839`）另加 `typography` 的约 22 个（`src/rich_editor/extensions/typography.rs:98`）。
- 行内代码规则的 `with_finder` 闭包里又调一次 `regex(...)`（`kit.rs:409`），这条规则每被试一次就编译一次。

`starter::plugins(&schema)`（`src/rich_editor/js/mod.rs:1152`）和 `manager.plugins()`（`:1142`）每个编辑器都走一遍。

**建议的修法。** 模式是常量或只依赖少数参数（标题级别、围栏符号）：用 `LazyLock<Regex>` 或按模式字符串键的进程级缓存，`Regex` 的克隆只加引用计数。`src/rich_editor/extensions/markdown.rs:363` 和 `src/rich_editor/extensions/link.rs:168` 已经这样写。

## E：每个引擎、每次注册字体都列出系统的全部字体

**现象。** 启动后 CoreText 一侧约 30 MB：3.2 万个 `XTFontRegistryProtocol` XPC 代理、3.7 万个 `URLParseInfo`，装的字体越多越大。

**复现。**

1. 在装了几百个字体家族的 Mac 上启动任意 nsh 应用，显示一行文字。
2. 用 `heap` 看进程里 `XTFontRegistryProtocol` 的个数。

**根因。** `ui_family_for`（`src/text.rs:284`）和每个文字引擎的 `fonts()`（`:411`）在字体代数变化后调 `system.all_font_names()`（`:291`、`:417`）。GPUI 在 macOS 上的实现对全部家族调 `CTFontCollectionCreateMatchingFontDescriptors`，给每个已装的字面建一个描述符。结果只用来在几张短名单里找已装的家族：`UI_FAMILIES`（`:117`）和 `TEXT_FALLBACKS`（`:132`）在 Linux 以外是空表，`TEXT_SYMBOLS`（`:140`）十来项。`ui_family_for` 在 macOS 上列完全部字体后一定返回系统字体。`register_font`（`:1609`）每注册一个字体把代数加一，全部引擎各重列一次。

`canvas`（`src/canvas.rs:2299`）和 `nsh-core` 的 SVG（`src/svg/mod.rs:218`）另外各建一个 `fontdb::Database` 并 `load_system_fonts()`，两份互不共用。

**建议的修法。**

- 名单为空的平台跳过 `all_font_names()`。
- 名单不空时按名字逐个问（`resolve_font` 或按家族名查描述符），不列全部；注册字体时把新家族名并进已有结果，不重列。
- `canvas` 和 SVG 共用一个 `fontdb::Database`。
