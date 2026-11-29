---
name: widget
description: QuickJS 强隔离沙箱交互块与跨载体 Widget 小程序（`BlockKind::Widget` & ```` ```widget ````）：声明式 `vv.ui`、Loro CRDT 状态同步 `vv.state`、只读上下文 `vv.context` 与受控宿主动作 `vv.action`。
tags: [note, widget, quickjs, miniapp]
---

# widget：QuickJS 强隔离交互块与跨载体小程序

`widget` 为 VibeValley 的文档（`BlockKind::Widget`）、工单（描述与交付凭据）与频道消息（```` ```widget ```` 围栏块）提供原生交互式微应用能力，由纯 Rust `vibevalley-rich` 中的 `VvWidget` 在隔离 QuickJS 沙箱内渲染为原生组件树（零 `WKWebView`）。

## 四条安全护栏

1. **独立 Realm 与 16 MiB OOM 上限**：每次求值与交互均创建独立 `rquickjs::Runtime` + `Context`，默认内存上限 `16 MiB`、调用栈上限 `256 KiB`。
2. **25 ms 中断看门狗**：`render(state, ctx)` 与每次 UI 事件回调默认限制在 `<= 25 ms`（`taskMode: true` 时放宽至 `<= 500 ms`），死循环与灾难性回溯立即中止。
3. **零环境权限（Zero Ambient Authority）**：不注入 `fs`、`fetch`、`process`、`require`、`window`、`document` 或模块加载器，仅暴露冻结的 `vv.{ui,state,context,action}`。
4. **结构化故障边界（WidgetFault）**：语法错误、运行时异常、超时或 OOM 会渲染温暖的 Papertrails 诊断故障卡，提供「重置状态」与「让 Agent 修复源码」按钮。

## 入口约定

导出 `render(state, ctx)`（ES Module 或全局函数），返回 `vv.ui.*` 节点树：

```js
export function render(state, ctx) {
  const count = state.get("count", 0);
  return vv.ui.Card({
    title: "QuickJS Counter",
    children: [
      vv.ui.Metric({ label: "Count", value: String(count) }),
      vv.ui.Row({
        children: [
          vv.ui.Button({ label: "+1", tone: "accent", onPress: () => state.set("count", count + 1) }),
          vv.ui.Button({ label: "Copy", onPress: () => vv.action.copy(String(count)) }),
        ],
      }),
    ],
  });
}
```

## 可用能力

- **`vv.ui`**：`Row`, `Col`, `Grid`, `Card`, `Tabs`, `Button`, `Slider`, `Switch`, `Select`, `Input`, `Table`, `Canvas2D`, `Svg`, `Markdown`, `Chart`, `Diagram`, `Code`, `Metric`, `Badge`, `Text`, `Divider`, `Progress`。
- **`vv.state`**：`get(key, fallback)`、`set(key, val)`、`update(key, fn)`、`delete(key)`；状态变更会生成可与 `CollabDoc` `"entries"`（`widget:<state_key>`）按属性合并的 Loro CRDT 增量补丁。
- **`vv.context`**：只读 `theme`（`dark`、`reduceMotion`、`tokens`）、`note`、`base`、`issue` 与 `props`。
- **`vv.action`**：`copy(text)`、`navigate(path)`、`suggest(payload)`、`askAgentFix(reason)`、`resetState()`、`emit(name, payload)`。

完整类型声明参考：`references/vv-widget.d.ts`。
