---
name: widget
description: 纯 Go `moejs` 强隔离沙箱智能界面与跨载体交互块（ChatUI ```` ```ui ```` & 文档 `BlockWidget`）：统一经 `pkg/genui`（`"vv:ui"` TypeScript/TSX ES Module）编译、流式自动闭合与原生 GPU 渲染。
tags: [note, widget, genui, moejs, tsx]
---

# widget：`pkg/genui` 统一 TypeScript/TSX 智能交互块

VibeValley 中所有交互式微应用（ChatUI ```` ```ui ```` 围栏、文档 `BlockWidget`、工单与频道消息）统一收口于纯 Go `pkg/genui`（`moejs.CompileTS` + `"vv:ui"` 虚拟 ES 模块）与 `gui/components/rich.Render` 原生 MyGo 渲染器（零 WebView）。

## 四条安全护栏

1. **独立 Realm 与 16 MiB OOM 上限**：每次求值与事件分发均运行在独立 `pkg/js`（`moejs`）沙箱 Realm，默认内存上限 `16 MiB`、调用栈上限 `256`。
2. **25 ms 抢占式超时**：渲染与事件回调默认限制在 `<= 25 ms`（`TaskLimits` 放宽至 `<= 500 ms`），死循环立即抢占中止。
3. **零环境权限（Zero Ambient Authority）**：剥离 `fs`、`fetch`、`process`、`WebSocket`、`require`、`window`、`document`；`moejs.Link` 仅允许导入预编译 `"vv:ui"` 模块。
4. **结构化故障边界**：语法、链接、运行时、超时或 OOM 故障统一渲染 Papertrails 故障卡，支持一键「重置状态」与「让 Agent 修复源码」。

## 统一 TSX 入口约定

使用现代 TypeScript/TSX 导出默认组件函数（`export default function ...`）：

```tsx
import { useState, useProps, actions, Card, Row, Metric, Button } from "vv:ui";

export default function CounterWidget() {
  const { step = 1 } = useProps<{ step?: number }>();
  const [count, setCount] = useState(0);

  return (
    <Card title="TSX Counter">
      <Metric label="Count" value={String(count)} delta={`+${step}`} tone="positive" />
      <Row gap={8}>
        <Button label={`+${step}`} tone="accent" onPress={() => setCount((c) => c + step)} />
        <Button label="Copy" onPress={() => actions.copy(String(count))} />
      </Row>
    </Card>
  );
}
```

## `"vv:ui"` 可用能力

- **Hooks**：`useState<T>(initial)`、`useMemo<T>(factory, deps)`、`useTheme()`、`useProps<T>()`、`useContext()`。
- **组件**：`Card`, `Row`, `Col`, `Grid`, `Tabs`, `Tab`, `Metric`, `Badge`, `Chart`（支持 `selectedIndex` 与 `onSelect={(hit) => ...}` 原生 GPU 选点）, `Segmented`, `Select`, `Slider`, `Switch`, `Diff`, `Button`, `Input`, `Table`, `Progress`, `Callout`, `Text`, `Divider`, `Code`, `Diagram`, `Markdown`, `Canvas2D`, `Svg`。
- **宿主动作 `actions`**：`copy(text)`、`navigate(path)`、`suggest(payload)`、`askAgentFix(reason)`、`resetState()`、`emit(name, payload)`。

完整类型声明参考：`references/vv-widget.d.ts`。
