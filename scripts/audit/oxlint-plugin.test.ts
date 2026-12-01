import { existsSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

import { RuleTester } from "vite-plus/lint/plugins-dev";
import { describe, expect, it } from "vite-plus/test";

import { refused } from "../../vite.config.ts";
import plugin, { catalogOf, stringifyBoomerangAllowed } from "./oxlint-plugin.ts";

RuleTester.describe = describe;
RuleTester.it = it;

const tester = new RuleTester();
const rule = (name: string) => plugin.rules[name]!;

tester.run("no-test-sleep", rule("no-test-sleep"), {
  valid: ["until(() => done)", "vi.advanceTimersByTimeAsync(1000)", "clock.sleep(10)", "other.sleep(10)"],
  invalid: [
    { code: "import {setTimeout as pause} from 'node:timers/promises'; pause(1)", errors: [{ messageId: "sleep" }] },
    { code: "globalThis.setTimeout(f, 1)", errors: [{ messageId: "sleep" }] },
    { code: "page.waitForTimeout(500)", errors: [{ messageId: "sleep" }] },
    { code: "setTimeout(f, 10)", errors: [{ messageId: "sleep" }] },
  ],
});

tester.run("no-component-interval", rule("no-component-interval"), {
  valid: ["const clock = useNow();", "useInterval(() => tick(), 1000);", "obj.setInterval(f, 1000);"],
  invalid: [
    { code: "const t = setInterval(f, 1000);", errors: [{ messageId: "interval" }] },
    { code: "const t = globalThis.setInterval(f, 1000);", errors: [{ messageId: "interval" }] },
  ],
});

tester.run("no-comment-divider", rule("no-comment-divider"), {
  valid: ["// The lease outlives the request: a retry finds it.\nlet a = 1;", "/** Docs. */\nlet a = 1;"],
  invalid: [
    { code: "// ── Helpers ──\nlet a = 1;", errors: [{ messageId: "divider" }] },
    { code: "// ----------\nlet a = 1;", errors: [{ messageId: "divider" }] },
    { code: "// ---- Section ----\nlet a = 1;", errors: [{ messageId: "divider" }] },
    { code: "/* ======== */\nlet a = 1;", errors: [{ messageId: "divider" }] },
  ],
});

tester.run("no-cjk-literal", rule("no-cjk-literal"), {
  valid: ['t("web.issue.title")', "/[，。]/.test(s)", "const a = 'plain'", String.raw`const typed = ["[", "\u3010"]`],
  invalid: [
    { code: "const a = '工单'", errors: [{ messageId: "cjk" }] },
    { code: "const a = `${n} 个`", errors: [{ messageId: "cjk" }] },
    { code: "list.join('、')", errors: [{ messageId: "cjk" }] },
    { code: "const v = <b>你好</b>", filename: "a.tsx", errors: [{ messageId: "cjk" }] },
  ],
});

tester.run("style-attrs", rule("style-attrs"), {
  valid: [
    { code: "const v = <div class='flex gap-2' />", filename: "a.tsx" },
    { code: "const v = <div class={['flex', open() && 'bg-hover', props.class]} />", filename: "a.tsx" },
    { code: "const v = <div style={{ width: `${percent()}%` }} />", filename: "a.tsx" },
    { code: "const v = <div style={{ '--x': `${x}px`, display: 'grid' }} />", filename: "a.tsx" },
    { code: "const v = <div style={props.style} />", filename: "a.tsx" },
    { code: "const v = <Button style={{ 'margin-left': '12px' }} />", filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <div className='card' />", filename: "a.tsx", errors: [{ messageId: "classAttr" }] },
    { code: "const v = <div classList={{ open: true }} />", filename: "a.tsx", errors: [{ messageId: "classAttr" }] },
    { code: "const v = <div style={{ 'margin-left': '12px' }} />", filename: "a.tsx", errors: [{ messageId: "fixedStyle" }] },
    { code: "const v = <div style={{ height: 48, color: `red` }} />", filename: "a.tsx", errors: [{ messageId: "fixedStyle" }] },
    { code: "const v = <View style={{ flex: 1, gap: 8 }} />", filename: "a.tsx", errors: [{ messageId: "fixedStyle" }] },
    { code: "const v = <div style='display: grid' />", filename: "a.tsx", errors: [{ messageId: "fixedStyle" }] },
  ],
});

// Real paths: which package a file is in is read from the package.json files above it.
const inRepo = (path: string) => join(import.meta.dirname, "../..", path);

tester.run("no-cross-package-path", rule("no-cross-package-path"), {
  valid: [
    { code: "import { a } from './api-client.ts';", filename: inRepo("scripts/gen/capabilities.ts") },
    { code: "import { a } from '../base/links.ts';", filename: inRepo("apps/site/src/ui/x.ts") },
    { code: "import { a } from '@vibevalley/protocol/api';", filename: inRepo("scripts/gen/capabilities.ts") },
  ],
  invalid: [
    { code: "import { a } from '../../packages/protocol/src/api.ts';", filename: inRepo("scripts/gen/capabilities.ts"), errors: [{ messageId: "cross" }] },
    { code: "export * from '../../i18n/src/format.ts';", filename: inRepo("packages/protocol/src/x.ts"), errors: [{ messageId: "cross" }] },
    { code: "const m = import('../../../packages/i18n/src/format.ts');", filename: inRepo("apps/mac/ui/app/x.ts"), errors: [{ messageId: "cross" }] },
  ],
});

tester.run("no-base-popup", rule("no-base-popup"), {
  valid: ['import { Input, MenuItem } from "nsh/base";', 'import { Popover } from "../../design/Popover";', 'import { Menu } from "./design/Menu";'],
  invalid: [
    { code: 'import { Input, Popover } from "nsh/base";', errors: [{ messageId: "basePopup" }] },
    { code: 'import { Menu, MenuItem } from "nsh/base";', errors: [{ messageId: "basePopup" }] },
    { code: 'import { ContextMenu, Select } from "nsh/base";', errors: [{ messageId: "basePopup" }, { messageId: "basePopup" }] },
    { code: 'import { Combobox, DatePicker } from "nsh/base";', errors: [{ messageId: "basePopup" }, { messageId: "basePopup" }] },
  ],
});

tester.run("no-blur-dismiss", rule("no-blur-dismiss"), {
  valid: [
    { code: "const v = <Input onBlur={() => focused.set(false)} />", filename: "a.tsx" },
    { code: "const v = <Input onBlur={() => props.onComposerFocusChange(false)} />", filename: "a.tsx" },
    { code: "const v = <Input onBlur={() => props.onCommitFocusChange(false)} />", filename: "a.tsx" },
    { code: "const v = <Editor onBlur={callbacks.wrap(() => { focused.set(false); props.onBlur?.(); })} />", filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <Input onBlur={commitTitleRename} />", filename: "a.tsx", errors: [{ messageId: "blur" }] },
    { code: "const v = <Input onBlur={() => props.onSave()} />", filename: "a.tsx", errors: [{ messageId: "blur" }] },
    { code: "const v = <Input onBlur={() => props.onFinish(true)} />", filename: "a.tsx", errors: [{ messageId: "blur" }] },
    { code: "const v = <Input onBlur={() => editing.set(false)} />", filename: "a.tsx", errors: [{ messageId: "blur" }] },
  ],
});

tester.run("child-process-door", rule("child-process-door"), {
  valid: [{ code: 'import type { ChildProcess } from "node:child_process";', filename: "/repo/apps/site/test/a.ts" }, 'import { join } from "node:path";'],
  invalid: [
    { code: 'import { execFileSync } from "node:child_process";', errors: [{ messageId: "spawn" }] },
    { code: 'import * as cp from "child_process";', errors: [{ messageId: "spawn" }] },
  ],
});

tester.run("no-cargo-spawn", rule("no-cargo-spawn"), {
  valid: [
    'spawnSync("just", ["build-server-fake"]);',
    "spawnSync(sensor.cmd, sensor.args);",
    'execFileSync("git", ["status"]);',
    "execSync(`git log ${ref}`);",
  ],
  invalid: [
    { code: 'spawnSync("cargo", ["build", "-p", "vibevalley-server"]);', errors: [{ messageId: "cargo" }] },
    { code: 'cp.execFileSync("cargo", ["test"]);', errors: [{ messageId: "cargo" }] },
    { code: 'execSync("cargo build -q");', errors: [{ messageId: "cargo" }] },
    { code: "execSync(`cargo build -p ${pkg}`);", errors: [{ messageId: "cargo" }] },
    { code: 'runChecked("cargo", ["build"], { cwd: root });', errors: [{ messageId: "cargo" }] },
  ],
});

tester.run("one-absent", rule("one-absent"), {
  valid: [
    { code: "let a: string | undefined;", filename: "/repo/packages/protocol/src/a.ts" },
    { code: "let a: string | null;", filename: "/repo/packages/protocol/src/a.ts" },
  ],
  invalid: [{ code: "let a: string | null | undefined;", filename: "/repo/packages/protocol/src/a.ts", errors: [{ messageId: "both" }] }],
});

tester.run("global-doors", rule("global-doors"), {
  valid: [
    "window.vibevalleyHost?.notify",
    "globalThis.vibevalleyProbe = probe",
    { code: "const isOwn = (n: globalThis.Node) => n", filename: "a.ts" },
    "Object.assign(target, { a: 1 })",
    { code: "declare global { interface Window { x?: number } }\nexport {};", options: [{ door: true }], filename: "a.ts" },
  ],
  invalid: [
    { code: "(window as unknown as { ran?: number }).ran", filename: "a.ts", errors: [{ messageId: "cast" }] },
    { code: "const g = globalThis as Record<string, unknown>", filename: "a.ts", errors: [{ messageId: "cast" }] },
    { code: "Object.assign(globalThis, { vibevalleyNotices: notices })", errors: [{ messageId: "assign" }] },
    { code: "Object.defineProperty(window, 'x', { value: 1 })", errors: [{ messageId: "assign" }] },
    { code: "declare global { interface Window { x?: number } }\nexport {};", filename: "a.ts", errors: [{ messageId: "declare" }] },
  ],
});

tester.run("ui-layer-boundaries", rule("ui-layer-boundaries"), {
  valid: [
    { code: "import { x } from '../infra/query';", filename: "/repo/apps/mac/ui/design/Face.tsx" },
    { code: "import { Button } from '../../design/Button';", filename: "/repo/apps/mac/ui/features/issue/Board.tsx" },
    { code: "import { api } from '../../infra/api';", filename: "/repo/apps/mac/ui/features/issue/Board.tsx" },
    { code: "import { perform } from '../features/issue/acts';", filename: "/repo/apps/mac/ui/farm/FarmForm.tsx" },
    { code: "import { Root } from '../infra/Root';", filename: "/repo/apps/mac/ui/farm/FarmForm.tsx" },
    { code: "import { mix } from '../design/tone';", filename: "/repo/apps/mac/ui/workspace/Sidebar.tsx" },
    { code: "import { IssuesPage } from '../features/issue/IssuesPage';", filename: "/repo/apps/mac/ui/app/Workbench.tsx" },
    { code: "import { FarmForm } from './farm/FarmForm';\nimport { Sidebar } from './workspace/Sidebar';", filename: "/repo/apps/mac/ui/App.tsx" },
    { code: "import { Root } from '../infra/Root';", filename: "/repo/apps/mac/ui/app/components.story.tsx" },
    { code: "import { a } from '../../features/foo';", filename: "/repo/apps/mac/ui/design/Foo.test.tsx" },
  ],
  invalid: [
    { code: "import { richNative } from '../../design/rich/native';", filename: "/repo/apps/mac/ui/infra/base/search.ts", errors: [{ messageId: "layer" }] },
    {
      code: "import { orchestratorLooks } from '../../features/orchestrator/looks';",
      filename: "/repo/apps/mac/ui/design/domain/Face.tsx",
      errors: [{ messageId: "layer" }],
    },
    { code: "import { Shell } from '../../app/Shell';", filename: "/repo/apps/mac/ui/features/issue/Board.tsx", errors: [{ messageId: "layer" }] },
    { code: "import { Root } from '../app/Root';", filename: "/repo/apps/mac/ui/farm/FarmForm.tsx", errors: [{ messageId: "layer" }] },
    { code: "import { FarmPhone } from '../farm/FarmPhone';", filename: "/repo/apps/mac/ui/workspace/Sidebar.tsx", errors: [{ messageId: "layer" }] },
    { code: "import { FarmForm } from '../farm/FarmForm';", filename: "/repo/apps/mac/ui/app/Workbench.tsx", errors: [{ messageId: "layer" }] },
  ],
});

tester.run("nsh-no-jsx-conditional", rule("nsh-no-jsx-conditional"), {
  valid: [
    { code: "const v = <If when={ok()} else={<B />}><A /></If>;", filename: "a.tsx" },
    { code: "const v = <View class={ok() ? 'bg-page' : 'bg-side'}><Text>{ok() ? 'yes' : 'no'}</Text></View>;", filename: "a.tsx" },
    { code: "const v = <View tooltip={<If when={tip()}><Bubble text='hi' /></If>} />;", filename: "a.tsx" },
    { code: "const v = <If when={a()} else={<If when={b()}><B /></If>}><A /></If>;", filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <View>{ok() ? <A /> : null}</View>;", filename: "a.tsx", errors: [{ messageId: "conditional" }] },
    { code: "const v = <View>{ok() && <A />}</View>;", filename: "a.tsx", errors: [{ messageId: "conditional" }] },
    { code: "const v = <View tooltip={tip() ? <Bubble /> : undefined} />;", filename: "a.tsx", errors: [{ messageId: "conditional" }] },
    { code: "const v = <If when={a()} else={b() ? <B /> : null}><A /></If>;", filename: "a.tsx", errors: [{ messageId: "conditional" }] },
    { code: "const v = <If when={val()}>{(c) => (ok() ? <A x={c()} /> : <B x={c()} />)}</If>;", filename: "a.tsx", errors: [{ messageId: "conditional" }] },
  ],
});

tester.run("nsh-no-jsx-map", rule("nsh-no-jsx-map"), {
  valid: [
    { code: "const v = <Each of={items()} key={(x) => x.id}>{(x) => <Row item={x()} />}</Each>;", filename: "a.tsx" },
    { code: "const opts = items.map((x) => ({ value: x.id, label: x.name }));", filename: "a.tsx" },
    { code: "const v = <Text>{(() => { const x = m(); return x ? x.name : 'none'; })()}</Text>;", filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <View>{items().map((x) => <Row item={x} />)}</View>;", filename: "a.tsx", errors: [{ messageId: "map" }] },
    { code: "const v = <View>{items().flatMap((x) => { return <Row item={x} />; })}</View>;", filename: "a.tsx", errors: [{ messageId: "map" }] },
    { code: "const v = <View>{(() => <Row />)()}</View>;", filename: "a.tsx", errors: [{ messageId: "iife" }] },
  ],
});

tester.run("nsh-each-key", rule("nsh-each-key"), {
  valid: [
    { code: "const v = <Each of={items()} key={(x) => x.id}>{(x) => <Row item={x()} />}</Each>;", filename: "a.tsx" },
    { code: 'const v = <Each of={items()} key="index">{(x) => <Row item={x()} />}</Each>;', filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <Each of={items()}>{(x) => <Row item={x()} />}</Each>;", filename: "a.tsx", errors: [{ messageId: "missingKey" }] },
    { code: "const v = <Each of={items()} key={undefined}>{(x) => <Row item={x()} />}</Each>;", filename: "a.tsx", errors: [{ messageId: "missingKey" }] },
  ],
});

tester.run("nsh-no-props-destructure", rule("nsh-no-props-destructure"), {
  valid: [
    { code: "function Badge(props: { label: string }) { return <Text>{props.label}</Text>; }", filename: "a.tsx" },
    {
      code: "function Badge(props: { label: string; class?: string }) { const [own, rest] = split(props, ['class']); return <Text {...rest}>{own.label}</Text>; }",
      filename: "a.tsx",
    },
    { code: "function Editor(props: { m: { id: string } }) { const { id } = untracked(() => props.m); return <Text>{id}</Text>; }", filename: "a.tsx" },
    { code: "const renderItem = ({ id }: { id: string }) => <Text>{id}</Text>;", filename: "a.tsx" },
  ],
  invalid: [
    { code: "function Badge({ label }: { label: string }) { return <Text>{label}</Text>; }", filename: "a.tsx", errors: [{ messageId: "param" }] },
    { code: "const Badge = ({ label }: { label: string }) => <Text>{label}</Text>;", filename: "a.tsx", errors: [{ messageId: "param" }] },
    {
      code: "function Badge(props: { label: string }) { const { label } = props; return <Text>{label}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "body" }],
    },
  ],
});

tester.run("nsh-no-eager-accessor", rule("nsh-no-eager-accessor"), {
  valid: [
    { code: "function Row(props: { name: string }) { const upper = () => props.name.toUpperCase(); return <Text>{upper()}</Text>; }", filename: "a.tsx" },
    { code: "function Row(props: { id: string }) { const snap = untracked(() => props.id); return <Text>{snap}</Text>; }", filename: "a.tsx" },
    {
      code: "const v = <Each of={items()} key={(x) => x.id}>{(x) => { const label = () => x().name; return <Text>{label()}</Text>; }}</Each>;",
      filename: "a.tsx",
    },
    { code: "const v = <Each of={items()} key={(x) => x.id}>{(x) => row(x)}</Each>;", filename: "a.tsx" },
    {
      code: "function App(props: { fetchImpl?: unknown }) { const s = createRemoteSession(untracked(() => (props.fetchImpl ? { fetch: props.fetchImpl } : undefined))); return <View>{s}</View>; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "function App(props: { fetchImpl?: unknown }) { const s = createRemoteSession(props.fetchImpl ? { fetch: props.fetchImpl } : undefined); return <View>{s}</View>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "const v = <Each of={items()} key={(x) => x.id}>{(x) => { const item = x(); return <Text>{item.name}</Text>; }}</Each>;",
      filename: "a.tsx",
      errors: [{ messageId: "callbackAccessor" }],
    },
    { code: "const v = <Each of={items()} key={(x) => x.id}>{(c) => row(c())}</Each>;", filename: "a.tsx", errors: [{ messageId: "callbackAccessor" }] },
    {
      code: "const v = <If when={user()}>{(u) => { const name = u().name; return <Text>{name}</Text>; }}</If>;",
      filename: "a.tsx",
      errors: [{ messageId: "callbackAccessor" }],
    },
    {
      code: "function Approvals(props: { id: string }) { const id = props.id; return <Text>{id}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "function Chevron(props: { expandable: boolean }) { if (!props.expandable) return <View />; return <Icon />; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "function Counter() { const n = signal(0); const v = n(); return <Text>{v}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
  ],
});

tester.run("nsh-no-direct-storage-in-event", rule("nsh-no-direct-storage-in-event"), {
  valid: [
    { code: "const v = <Input onInput={(val) => draft.set(val)} />;", filename: "a.tsx" },
    {
      code: "const v = <Input onChange={(e) => { clearTimeout(t); t = setTimeout(() => localStorage.setItem('k', e.value), 250); }} />;",
      filename: "a.tsx",
    },
    { code: "const v = <Button onPress={() => localStorage.setItem('k', 'v')} />;", filename: "a.tsx" },
    { code: "const v = <View onClick={() => Storage.setItem('k', 'v')} />;", filename: "a.tsx" },
    { code: "const v = <Input onInput={(val) => stored.set(val)} />;", filename: "a.tsx" },
  ],
  invalid: [
    { code: "const v = <Input onChange={(e) => localStorage.setItem('k', e.value)} />;", filename: "a.tsx", errors: [{ messageId: "directWrite" }] },
    { code: "const v = <Input onInput={(val) => { Storage.setItem('draft', val); }} />;", filename: "a.tsx", errors: [{ messageId: "directWrite" }] },
    {
      code: "const v = <Input onSelectionChange={() => window.localStorage.setItem('sel', '1')} />;",
      filename: "a.tsx",
      errors: [{ messageId: "directWrite" }],
    },
    {
      code: "const v = <View onPanResponderMove={() => globalThis.localStorage.setItem('drag', '1')} />;",
      filename: "a.tsx",
      errors: [{ messageId: "directWrite" }],
    },
    { code: "const v = <Scroll onScroll={() => localStorage.setItem('y', '10')} />;", filename: "a.tsx", errors: [{ messageId: "directWrite" }] },
    { code: "const v = <Scroll onScrollBeginDrag={() => Storage.setItem('drag', '1')} />;", filename: "a.tsx", errors: [{ messageId: "directWrite" }] },
  ],
});

tester.run("nsh-keymap-no-text-signal", rule("nsh-keymap-no-text-signal"), {
  valid: [
    {
      code: "const isEmpty = computed(() => box.text() === ''); effect(() => { if (!focused()) return; if (isEmpty()) return keymap.bind('up', go); });",
      filename: "a.tsx",
    },
    {
      code: "effect(() => { if (!focused() || working() !== undefined) return; return keymap.bind('tab', accept); });",
      filename: "a.tsx",
    },
    {
      code: "effect(() => keymap.bind('up', () => { if (box.text() === '') go(); }));",
      filename: "a.tsx",
    },
    {
      code: "effect(() => { if (draft() === '') setHint(true); });",
      filename: "a.tsx",
    },
    {
      code: "effect(() => { if (untracked(() => box.text()) === '') return keymap.bind('up', go); });",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "effect(() => { if (!focused()) return; if (box.text() === '') return keymap.bind('up', go); });",
      filename: "a.tsx",
      errors: [{ messageId: "textSignal" }],
    },
    {
      code: "effect(() => { if (draft() !== '') return keymap.bind('escape', clear); });",
      filename: "a.tsx",
      errors: [{ messageId: "textSignal" }],
    },
    {
      code: "effect(() => { if ('' === box.text().trim()) return keymap.bind('up', go); });",
      filename: "a.tsx",
      errors: [{ messageId: "textSignal" }],
    },
    {
      code: "effect(() => { const offs = []; if (query() === 'all') offs.push(keymap.bind('enter', run)); return () => offs.forEach((f) => f()); });",
      filename: "a.tsx",
      errors: [{ messageId: "textSignal" }],
    },
  ],
});

tester.run("nsh-no-eager-accessor-extended", rule("nsh-no-eager-accessor"), {
  valid: [
    {
      code: "function ClockLabel() { const now = useNow(); return <Text>{now()}</Text>; }",
      filename: "a.tsx",
    },
    {
      code: "function SplitOk(props: { label: string; class?: string }) { const [local, rest] = split(props, ['label']); return <View {...rest}><Text>{local.label}</Text></View>; }",
      filename: "a.tsx",
    },
    {
      code: "function ListOk(props: { items: string[] }) { return <List each={props.items} keyExtractor={(x) => x} renderItem={(item) => <Text>{item()}</Text>} />; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "function ClockBad() { const now = useNow(); const ms = now(); return <Text>{ms}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "function ObjBad(props: { title: string }) { const opts = { title: props.title }; return <Text>{opts.title}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "function CallBad(props: { count: number }) { const label = String(props.count); return <Text>{label}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "componentRead" }],
    },
    {
      code: "function ListBad(props: { items: string[] }) { return <List each={props.items} keyExtractor={(x) => x} renderItem={(item) => { const v = item(); return <Text>{v}</Text>; }} />; }",
      filename: "a.tsx",
      errors: [{ messageId: "callbackAccessor" }],
    },
  ],
});

tester.run("nsh-no-props-spread", rule("nsh-no-props-spread"), {
  valid: [
    {
      code: "function Ok(props: { a: string }) { const [local, rest] = split(props, ['a']); return <View {...rest}><Text>{local.a}</Text></View>; }",
      filename: "a.tsx",
    },
    {
      code: "function OkUntracked(props: { a: string }) { const init = untracked(() => ({ ...props })); return <Text>{init.a}</Text>; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "function BadObj(props: { a: string }) { const copy = { ...props }; return <Text>{copy.a}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "spread" }],
    },
    {
      code: "function BadAssign(props: { a: string }) { const copy = Object.assign({}, props); return <Text>{copy.a}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "spread" }],
    },
  ],
});

tester.run("nsh-no-async-reactive", rule("nsh-no-async-reactive"), {
  valid: [
    {
      code: "function Ok() { effect(() => { void load(); }); return <Text>ok</Text>; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "async function BadComp() { return <Text>bad</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "asyncComponent" }],
    },
    {
      code: "effect(async () => { await fetch('/api'); });",
      filename: "a.ts",
      errors: [{ messageId: "asyncReactive" }],
    },
    {
      code: "const derived = computed(async () => await load());",
      filename: "a.tsx",
      errors: [{ messageId: "asyncReactive" }],
    },
  ],
});

tester.run("nsh-no-jsx-inline-reactive", rule("nsh-no-jsx-inline-reactive"), {
  valid: [
    {
      code: "function useCounter() { const c = signal(0); return c; }",
      filename: "a.tsx",
    },
    {
      code: "function Ok(props: { items: string[] }) { const label = computed(() => props.items.length); return <Each of={props.items} key={(x) => x}>{(item) => { const upper = computed(() => item().toUpperCase()); return <Text>{upper()}</Text>; }}</Each>; }",
      filename: "a.tsx",
    },
    {
      code: "function OkRenderHelper(props: { items: string[] }) { const renderRow = (item: () => string) => { const upper = computed(() => item().toUpperCase()); return <Text>{upper()}</Text>; }; return <Each of={props.items} key={(x) => x}>{renderRow}</Each>; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "function BadSlot(props: { n: number }) { return <Text>{computed(() => props.n + 1)()}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "inline" }],
    },
    {
      code: "function BadHandler() { return <Button onPress={() => { const s = signal(1); }} />; }",
      filename: "a.tsx",
      errors: [{ messageId: "inline" }],
    },
    {
      code: "function BadHelper() { const mk = () => computed(() => 1); return <Text>{mk()()}</Text>; }",
      filename: "a.tsx",
      errors: [{ messageId: "inline" }],
    },
  ],
});

tester.run("nsh-no-react-isms", rule("nsh-no-react-isms"), {
  valid: [
    {
      code: "import { signal } from 'nsh'; export function Ok(props: { list: string[]; id: string }) { return <Keyed key={props.id}>{() => <Each of={props.list} key={(x) => x}>{(item) => <Button onPress={() => item()} />}</Each>}</Keyed>; }",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "import React from 'react';",
      filename: "a.tsx",
      errors: [{ messageId: "reactImport" }],
    },
    {
      code: "effect(() => { go(); }, [dep]);",
      filename: "a.tsx",
      errors: [{ messageId: "depArray" }],
    },
    {
      code: "const v = <Button onClick={() => go()} />;",
      filename: "a.tsx",
      errors: [{ messageId: "reactAttr" }],
    },
    {
      code: "const v = <Input onChangeText={(t) => set(t)} />;",
      filename: "a.tsx",
      errors: [{ messageId: "reactAttr" }],
    },
    {
      code: "const v = <View key='row' />;",
      filename: "a.tsx",
      errors: [{ messageId: "reactKey" }],
    },
  ],
});

tester.run("nsh-selection-change-guard", rule("nsh-selection-change-guard"), {
  valid: [
    {
      code: "const v = <Input onSelectionChange={(next) => { const prev = untracked(sel); if (prev.start === next.start && prev.end === next.end) return; sel.set(next); }} />;",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "const v = <Input onSelectionChange={(next) => sel.set(next)} />;",
      filename: "a.tsx",
      errors: [{ messageId: "unguarded" }],
    },
    {
      code: "const v = <RichInlineField onSelectionChange={(next) => sel.set(next)} />;",
      filename: "a.tsx",
      errors: [{ messageId: "unguarded" }],
    },
  ],
});

tester.run("nsh-no-self-canceling-effect", rule("nsh-no-self-canceling-effect"), {
  valid: [
    {
      code: "effect(() => { const t = setTimeout(() => flash.set(false), 1200); return () => clearTimeout(t); });",
      filename: "a.tsx",
    },
    {
      code: "effect(() => { if (!untracked(flash)) return; const t = setTimeout(() => flash.set(false), 1200); return () => clearTimeout(t); });",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "effect(() => { if (!flash()) return; const t = setTimeout(() => done(), 100); flash.set(false); return () => clearTimeout(t); });",
      filename: "a.ts",
      errors: [{ messageId: "selfCancel" }],
    },
  ],
});

tester.run("nsh-no-view-text-class", rule("nsh-no-view-text-class"), {
  valid: [
    {
      code: "const v = <View class='bg-selected rounded-md'><Text class='text-accent font-medium'>ok</Text></View>;",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "const v = <View class={active() ? 'bg-selected text-accent' : ''} />;",
      filename: "a.tsx",
      errors: [{ messageId: "viewTextClass" }],
    },
    {
      code: "const v = <View class='font-semibold px-2' />;",
      filename: "a.tsx",
      errors: [{ messageId: "viewTextClass" }],
    },
  ],
});

tester.run("nsh-scroll-horizontal-flex-row", rule("nsh-scroll-horizontal-flex-row"), {
  valid: [
    {
      code: "const v = <Scroll horizontal contentClass='flex-row gap-2' />;",
      filename: "a.tsx",
    },
    {
      code: "const v = <Scroll horizontal={false} class='flex-col' />;",
      filename: "a.tsx",
    },
  ],
  invalid: [
    {
      code: "const v = <Scroll horizontal class='w-full' />;",
      filename: "a.tsx",
      errors: [{ messageId: "missingFlexRow" }],
    },
  ],
});

const root = resolve(import.meta.dirname, "../..");

tester.run("no-bridge-stringify-boomerang", rule("no-bridge-stringify-boomerang"), {
  valid: [
    "coreBridge()?.markdownToBlocks?.(markdown);",
    "coreBridge()?.waterfallWidths?.(durations, room);",
    "richNative()?.translate?.('en', 'k', { n: 1 });",
    "const key = JSON.stringify(path); cache.get(key);",
    "localStorage.setItem(key, JSON.stringify(value));",
    "let json = JSON.stringify(a); json = other; coreBridge()?.f?.(json);",
    "otherBridge()?.f?.(JSON.stringify(a));",
    { code: "const v = <VvGenUi spec={props.spec} state={props.state} />;", filename: "a.tsx" },
    { code: "const v = <Text>{JSON.stringify(entry)}</Text>;", filename: "a.tsx" },
    { code: "const v = <Viewer data={JSON.stringify(entry)} />;", filename: "a.tsx" },
    { code: "const v = <LinkedWidget stateJson={props.stateJson} />;", filename: "a.tsx" },
  ],
  invalid: [
    { code: "coreBridge()?.computeSchedule?.(JSON.stringify(issues), now);", errors: [{ messageId: "bridge" }] },
    { code: "coreBridge().readableInput(JSON.stringify(step));", errors: [{ messageId: "bridge" }] },
    { code: "coreBridge()!.formatToolDetails(JSON.stringify(step) as string);", filename: "a.ts", errors: [{ messageId: "bridge" }] },
    { code: "getDesignCoreBridge()?.formatCompareBlock?.(JSON.stringify(spec));", errors: [{ messageId: "bridge" }] },
    { code: "richNative()?.translate?.('en', 'k', JSON.stringify(params));", errors: [{ messageId: "bridge" }] },
    { code: "const native = richNative(); native?.inspectSvgStage?.(svg, JSON.stringify(state), 0, false);", errors: [{ messageId: "bridge" }] },
    { code: "const translate = richNative()?.translate; translate?.('en', 'k', JSON.stringify(params));", errors: [{ messageId: "bridge" }] },
    { code: "host.rich()?.inspectSvgStage?.(svg, JSON.stringify(state), 0, false);", errors: [{ messageId: "bridge" }] },
    {
      code: "coreBridge()?.projectChatSession?.(JSON.stringify(steps), tokens !== undefined ? JSON.stringify(tokens) : null, w);",
      errors: [{ messageId: "bridge" }, { messageId: "bridge" }],
    },
    { code: "const json = JSON.stringify(log); coreBridge()?.projectTrajectory?.(json, 0);", errors: [{ messageId: "bridge" }] },
    { code: "const bridge = coreBridge(); bridge?.projectTrajectory?.(JSON.stringify(log), 0);", errors: [{ messageId: "bridge" }] },
    { code: "const v = <VvSvgStage stateJson={JSON.stringify(state)} />;", filename: "a.tsx", errors: [{ messageId: "attr" }] },
    {
      code: "const json = computed(() => JSON.stringify(presences())); const v = <VvWhiteboard presencesJson={json()} />;",
      filename: "a.tsx",
      errors: [{ messageId: "attr" }],
    },
    {
      code: "const json = computed(() => { const s = state(); return JSON.stringify(s); }); const v = <VvGenUi stateJson={json()} />;",
      filename: "a.tsx",
      errors: [{ messageId: "attr" }],
    },
    {
      code: "const v = <LinkedGenUiWidget spec={spec} stateJson={JSON.stringify(state)} />;",
      filename: "a.tsx",
      errors: [{ messageId: "jsonAttr" }],
    },
    {
      code: "const stateJson = computed(() => JSON.stringify(widgetState())); const v = <LinkedGenUiWidget spec={spec} stateJson={stateJson()} />;",
      filename: "a.tsx",
      errors: [{ messageId: "jsonAttr" }],
    },
    {
      code: "const v = <VvWhiteboard entriesJson={JSON.stringify(e)} />;",
      filename: inRepo("apps/mac/ui/features/note/WhiteboardView.tsx"),
      errors: [{ messageId: "attr" }],
    },
  ],
});

tester.run("no-hardcoded-closed-statuses", rule("no-hardcoded-closed-statuses"), {
  valid: [
    "const open = ['todo', 'in_progress'];",
    "const finished = ['done'];",
    "const kinds = ['done', 'failed'];",
    "const open = stage.state !== 'done' && stage.state !== 'canceled';",
    "if (a.status === 'done' || b.status === 'canceled') close();",
    "if (status === 'done' && other === 'canceled') close();",
  ],
  invalid: [
    { code: "const closed = ['done', 'canceled'];", errors: [{ messageId: "closed" }] },
    { code: "const closed = new Set<IssueStatus>(['canceled', 'done']);", filename: "a.ts", errors: [{ messageId: "closed" }] },
    { code: "if (['done', 'cancelled'].includes(s)) close();", errors: [{ messageId: "closed" }] },
    { code: "if (status === 'done' || status === 'canceled') close();", errors: [{ messageId: "closed" }] },
    { code: "const open = i.status !== 'canceled' && i.status !== 'done';", errors: [{ messageId: "closed" }] },
    { code: "const live = b !== undefined && b.status !== 'done' && b.status !== 'canceled';", errors: [{ messageId: "closed" }] },
    { code: "const closed = (lane: Lane) => 'done' === lane || lane === 'canceled';", filename: "a.ts", errors: [{ messageId: "closed" }] },
    {
      code: "const order = ['backlog', 'todo', 'in_progress', 'in_review', 'done' as const, 'canceled' as const];",
      filename: "a.ts",
      errors: [{ messageId: "closed" }],
    },
  ],
});

tester.run("vdp-anchor-no-onpress", rule("vdp-anchor-no-onpress"), {
  valid: [{ code: "const v = <VdpAnchor testId='doc-embed-1' role='region' />;", filename: "a.tsx" }],
  invalid: [
    {
      code: "const v = <VdpAnchor testId='doc-cover-add' role='button' onPress={() => open()} />;",
      filename: "a.tsx",
      errors: [{ messageId: "noOnPress" }],
    },
  ],
});

tester.run("vdp-anchor-no-duplicate-testid", rule("vdp-anchor-no-duplicate-testid"), {
  valid: [{ code: "const v = <View testID='outer'><VdpAnchor testId='inner' role='region' /></View>;", filename: "a.tsx" }],
  invalid: [
    {
      code: "const v = <View testID='doc-cover-add'><VdpAnchor testId='doc-cover-add' role='button' /></View>;",
      filename: "a.tsx",
      errors: [{ messageId: "duplicate" }],
    },
    {
      code: "const v = <><VdpAnchor testId='base-table-view' role='region' /><Scroll testID='base-table-view' /></>;",
      filename: "a.tsx",
      errors: [{ messageId: "duplicate" }],
    },
  ],
});

describe("the stringify boomerang allowlist", () => {
  it("stays permanently empty (zero-ceiling ratchet)", () => {
    expect([...stringifyBoomerangAllowed]).toEqual([]);
  });
});

describe("what a rule says", () => {
  const messages = [
    ...Object.entries(plugin.rules).flatMap(([name, r]) => Object.entries(r.meta?.messages ?? {}).map(([id, text]) => ({ where: `${name}/${id}`, text }))),
    ...Object.entries(refused).map(([id, text]) => ({ where: `no-restricted-imports/${id}`, text })),
  ];

  it("says what is wrong, how to fix it, and a file here that shows it", () => {
    for (const { where, text } of messages) {
      const see = / See (\S+)$/u.exec(text)?.[1];
      expect(text, where).toMatch(/\. Fix: .+\. See \S+$/u);
      expect(existsSync(resolve(root, see ?? "")), `${where}: ${see}`).toBe(true);
    }
  });

  it("prescribes fixes and docs for responsiveness ratchets", () => {
    const storageMsg = rule("nsh-no-direct-storage-in-event").meta?.messages?.directWrite ?? "";
    expect(storageMsg).toContain("Fix:");
    expect(storageMsg).toContain("defineStored");
    expect(storageMsg).toContain("See docs/style/nsh-tsx.md");

    const keymapMsg = rule("nsh-keymap-no-text-signal").meta?.messages?.textSignal ?? "";
    expect(keymapMsg).toContain("Fix:");
    expect(keymapMsg).toContain("computed");
    expect(keymapMsg).toContain("See docs/style/nsh-tsx.md");
  });

  it("leaves no-restricted-imports no message of its own outside refused", () => {
    expect(readFileSync(resolve(root, "vite.config.ts"), "utf8")).not.toMatch(/message: ["'`]/u);
  });

  it("names the catalog the file's words belong in", () => {
    expect(catalogOf("/repo/apps/mac/ui/features/issue/views/Board.tsx")).toBe("web.issue");
    expect(catalogOf("/repo/apps/mac/ui/farm/phone/Panel.tsx")).toBe("web.farm.phone");
    expect(catalogOf("/repo/apps/mac/ui/design/Button.tsx")).toBe("web");
    expect(catalogOf("/repo/apps/mac/ui/app/Shell.tsx")).toBe("web");
    expect(catalogOf("/repo/apps/mac/ui/workspace/Sidebar.tsx")).toBe("web.shell");
    expect(catalogOf("/repo/packages/protocol/src/client.ts")).toBe("shared");
    expect(catalogOf("/repo/apps/site/src/sections/Hero.tsx")).toBe("shared");
  });
});

tester.run("tooltip-repeats-label", rule("tooltip-repeats-label"), {
  valid: [
    { code: "const v = <IconButton icon='x' tooltip={<Bubble text={t('a.close')} />} />;", filename: "a.tsx" },
    { code: "const v = <View tooltip={<Bubble text={t('a.full')} />}><Text>{t('a.short')}</Text></View>;", filename: "a.tsx" },
  ],
  invalid: [
    {
      code: "const v = <View tooltip={<Bubble text={t('a.filter')} />}><Icon /><Text class='x'>{t('a.filter')}</Text></View>;",
      filename: "a.tsx",
      errors: [{ messageId: "repeats" }],
    },
    {
      code: "const v = <Button tooltip={<Bubble text={t('a.hang')} />}>{t('a.hang')}</Button>;",
      filename: "a.tsx",
      errors: [{ messageId: "repeats" }],
    },
  ],
});

tester.run("icon-button-needs-tooltip", rule("icon-button-needs-tooltip"), {
  valid: [
    { code: "const v = <IconButton icon='x' label={t('a.close')} onClick={go} />;", filename: "a.tsx" },
    {
      code: "const v = <View role='button' accessibilityLabel={t('a.close')} tooltip={<Bubble text={t('a.close')} />} onPress={go}><Icon name='close' /></View>;",
      filename: "a.tsx",
    },
    { code: "const v = <View onPress={go}><Icon name='add' /><Text>{t('a.add')}</Text></View>;", filename: "a.tsx" },
    { code: "const v = <View><Icon name='info' /></View>;", filename: "a.tsx" },
    { code: "const v = <View {...rest} onPress={go}><Icon name='add' /></View>;", filename: "a.tsx" },
  ],
  invalid: [
    {
      code: "const v = <View role='button' onPress={go}><Icon name='close' /></View>;",
      filename: "a.tsx",
      errors: [{ messageId: "missing" }, { messageId: "missing" }],
    },
    {
      code: "const v = <View onPress={go} accessibilityLabel={t('a.close')}>\n  <Icon name='close' />\n</View>;",
      filename: "a.tsx",
      errors: [{ messageId: "missing" }],
    },
  ],
});
