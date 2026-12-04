import "../infra/polyfill";
import { mount, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { SessionEvent, SessionTrajectoryProjection } from "@vibevalley/protocol";

import { Button } from "../design/Button";
import { Checkbox } from "../design/Checkbox";
import { ChipsInput } from "../design/Chips";
import { CodeBlock } from "../design/code/CodeBlock";
import { ConfirmButton } from "../design/ConfirmButton";
import { Dialog } from "../design/Dialog";
import { AgentFace, OrchestratorFace } from "../design/domain/Face";
import { RuntimeBadge } from "../design/domain/RuntimeBadge";
import { RuntimeIcon } from "../design/domain/RuntimeIcon";
import { Field, TextInput } from "../design/Field";
import { IconButton } from "../design/IconButton";
import { KeyField } from "../design/KeyField";
import { ListCard, ListRow, PageBody, Toggle } from "../design/layout";
import { Markdown } from "../design/Markdown";
import { MoreMenu } from "../design/MoreMenu";
import { PathText } from "../design/PathText";
import { Segmented } from "../design/Segmented";
import { labelWithKeys } from "../design/shortcuts";
import { openShortcutSheet, ShortcutSheet } from "../design/ShortcutSheet";
import { Slider } from "../design/Slider";
import { Tabs } from "../design/Tabs";
import { Tag } from "../design/Tag";
import { ToastHost } from "../design/ToastHost";
import { toast } from "../design/toasts";
import { SubagentProgress } from "../features/agent/session/SubagentProgress";
import { Trajectory } from "../features/agent/session/Trajectory";
import { WorkLog } from "../features/agent/session/WorkLog";
import { SCENARIO_NOW, scenarios } from "../fixtures/scenarios";
import { createSettled, useNow } from "../infra/base/dom";
import { ago, shortMomentText } from "../infra/base/format";
import { fixtureTransport } from "../infra/fixtures";
import { Root } from "../infra/Root";
import { setLink } from "../infra/transport";
import { WorkbenchDesignHost } from "./DesignHost";

setLink(fixtureTransport(scenarios.typical));

const sampleLongCode = Array.from({ length: 20 }, (_, i) => `export const line${i + 1} = ${i + 1};`).join("\n");

const finishedAndLiveToolCall3: Extract<SessionEvent, { type: "tool/call" }> = {
  seq: 3,
  revision: 1,
  time: SCENARIO_NOW - 115_000,
  type: "tool/call",
  run: "r1",
  action: "read_file",
  tool: "read",
  input: "auth.ts",
  actionText: "auth.ts",
  text: "",
};

const finishedAndLiveSteps: SessionEvent[] = [
  { seq: 1, revision: 1, time: SCENARIO_NOW - 120_000, type: "run/start", run: "r1", text: "" },
  { seq: 2, revision: 1, time: SCENARIO_NOW - 119_000, type: "user/message", run: "r1", text: "检查登录过期处理" },
  finishedAndLiveToolCall3,
  { seq: 4, revision: 1, time: SCENARIO_NOW - 114_000, type: "tool/result", run: "r1", call: 3, output: "ok", ok: true, text: "" },
  { seq: 5, revision: 1, time: SCENARIO_NOW - 100_000, type: "assistant/message", run: "r1", text: "完成登录检查。" },
  { seq: 6, revision: 1, time: SCENARIO_NOW - 99_000, type: "run/end", run: "r1", text: "" },
  { seq: 7, revision: 1, time: SCENARIO_NOW - 10_000, type: "run/start", run: "r2", text: "" },
  {
    seq: 8,
    revision: 1,
    time: SCENARIO_NOW - 9_000,
    type: "tool/call",
    run: "r2",
    action: "run_command",
    tool: "bash",
    input: "cargo test",
    actionText: "cargo test",
    text: "",
  },
];

const liveOnlySteps: SessionEvent[] = [
  { seq: 10, revision: 1, time: SCENARIO_NOW - 10_000, type: "run/start", run: "r-live", text: "" },
  { seq: 11, revision: 1, time: SCENARIO_NOW - 9_000, type: "user/message", run: "r-live", text: "运行单测" },
  {
    seq: 12,
    revision: 1,
    time: SCENARIO_NOW - 8_000,
    type: "tool/call",
    run: "r-live",
    action: "run_command",
    tool: "bash",
    input: "vp test run",
    actionText: "vp test run",
    text: "",
  },
];

const failedOnlySteps: SessionEvent[] = [
  { seq: 20, revision: 1, time: SCENARIO_NOW - 50_000, type: "run/start", run: "r-fail", text: "" },
  { seq: 21, revision: 1, time: SCENARIO_NOW - 45_000, type: "run/error", run: "r-fail", text: "模型钥匙未配置" },
];

const emptyStoryTelemetry = { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 };

const liveOnlyTrajectory: SessionTrajectoryProjection = {
  shown: [liveOnlySteps[1], liveOnlySteps[2]],
  runs: [
    {
      run: "r-live",
      asked: liveOnlySteps[1],
      steps: [liveOnlySteps[2]],
      summary: { runs: 1, steps: 2, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
    },
  ],
  waterfall: { runs: [{ start: SCENARIO_NOW - 9_000, end: SCENARIO_NOW - 8_000, share: 1 }], spans: [] },
  summary: { runs: 1, steps: 2, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
  stepDurations: [
    { seq: 11, durationMs: 1_000 },
    { seq: 12, durationMs: 0 },
  ],
  stepMeta: [
    { seq: 11, durationMs: 1_000, collapsedSummary: "运行单测" },
    { seq: 12, durationMs: 0, readableInput: "vp test run" },
  ],
  telemetry: emptyStoryTelemetry,
};

const failedOnlyTrajectory: SessionTrajectoryProjection = {
  shown: [failedOnlySteps[1]],
  runs: [{ run: "r-fail", steps: [failedOnlySteps[1]], summary: { runs: 1, steps: 1, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 } }],
  waterfall: { runs: [], spans: [] },
  summary: { runs: 1, steps: 1, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
  stepDurations: [],
  stepMeta: [{ seq: 21, durationMs: 0 }],
  telemetry: { ...emptyStoryTelemetry, runErrors: 1 },
};

const finishedAndLiveMerged3: SessionEvent = { ...finishedAndLiveToolCall3, output: "ok", ok: true };
const finishedAndLiveTrajectory: SessionTrajectoryProjection = {
  shown: [finishedAndLiveSteps[1], finishedAndLiveMerged3, finishedAndLiveSteps[4], finishedAndLiveSteps[7]],
  runs: [
    {
      run: "r1",
      asked: finishedAndLiveSteps[1],
      steps: [finishedAndLiveMerged3, finishedAndLiveSteps[4]],
      summary: { runs: 1, steps: 3, modelMs: 19_000, toolMs: 1_000, input: 0, cacheRead: 0, output: 0 },
    },
    { run: "r2", steps: [finishedAndLiveSteps[7]], summary: { runs: 1, steps: 1, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 } },
  ],
  waterfall: {
    runs: [
      { start: SCENARIO_NOW - 119_000, end: SCENARIO_NOW - 100_000, share: 1 },
      { start: SCENARIO_NOW - 9_000, end: SCENARIO_NOW - 9_000, share: 0 },
    ],
    spans: [],
  },
  summary: { runs: 2, steps: 4, modelMs: 19_000, toolMs: 1_000, input: 0, cacheRead: 0, output: 0 },
  stepDurations: [
    { seq: 2, durationMs: 4_000 },
    { seq: 3, durationMs: 1_000 },
    { seq: 5, durationMs: 0 },
    { seq: 8, durationMs: 0 },
  ],
  stepMeta: [
    { seq: 2, durationMs: 4_000, collapsedSummary: "检查登录过期处理" },
    { seq: 3, durationMs: 1_000, readableInput: "auth.ts" },
    { seq: 5, durationMs: 0 },
    { seq: 8, durationMs: 0, readableInput: "cargo test" },
  ],
  telemetry: emptyStoryTelemetry,
};

function ComponentBench() {
  const clicks = signal(0);
  const confirmed = signal(0);
  const escConfirmed = signal(0);
  const undoneStatus = signal("todo");
  const deleted = signal(0);
  const checked = signal(false);
  const toggleOn = signal(false);
  const bareToggleOn = signal(true);
  const seg = signal<"a" | "b" | "c">("a");
  const tab = signal<"t1" | "t2">("t1");
  const chips = signal<readonly string[]>(["rust"]);
  const sliderVal = signal(40);
  const textVal = signal("initial");
  const keyVal = signal("sk-test-key");
  const removingKey = signal(false);
  const dialogOpen = signal(false);
  const pickedMenu = signal("none");
  const look = signal<"farmer" | "foreman">("farmer");
  const settledInput = signal("alpha");
  const settledVal = createSettled(settledInput, 250);
  const now = useNow(30_000);

  const subagentData = scenarios.typical.state.sessions.sessions.find((s) => s.subagents)?.subagents;

  return (
    <Scroll testID="component-bench" class="flex-1 bg-page" contentClass="gap-4 p-4">
      <View testID="comp-controls" class="gap-2 rounded-lg border border-line bg-side p-3">
        <View class="flex-row flex-wrap items-center gap-2">
          <Button testID="btn-plain" onPress={() => clicks.set(clicks() + 1)}>
            普通按钮
          </Button>
          <Button testID="btn-primary" tone="primary" onPress={() => clicks.set(clicks() + 1)}>
            主按钮
          </Button>
          <Button testID="btn-danger" tone="danger" onPress={() => clicks.set(clicks() + 1)}>
            危险按钮
          </Button>
          <Button testID="btn-disabled" disabled onPress={() => clicks.set(clicks() + 1)}>
            禁用按钮
          </Button>
          <IconButton testid="icon-btn" icon="add" label="加一" onClick={() => clicks.set(clicks() + 1)} />
          <Text testID="btn-count">{`clicks:${clicks()}`}</Text>
        </View>

        <View class="flex-row flex-wrap items-center gap-2">
          <ConfirmButton testid="confirm-btn" label="删除项" question="确定删除？" onConfirm={() => confirmed.set(confirmed() + 1)} />
          <Text testID="confirm-count">{`confirmed:${confirmed()}`}</Text>
          <ConfirmButton testid="confirm-esc" label="撤销测试" question="确认撤销？" onConfirm={() => escConfirmed.set(escConfirmed() + 1)} />
          <Text testID="confirm-esc-count">{`escConfirmed:${escConfirmed()}`}</Text>
          <ConfirmButton
            testid="confirm-delete"
            tone="danger"
            label="删除"
            question="删除 #5？"
            consequences={["3 个子工单将解除父子关系", "1 个附件一并删除"]}
            onConfirm={() => deleted.set(deleted() + 1)}
          />
          <Text testID="confirm-delete-count">{`deleted:${deleted()}`}</Text>
        </View>

        <View class="flex-row flex-wrap items-center gap-3">
          <Checkbox testid="chk-toggle" label="启用缓存" checked={checked()} onChange={(v) => checked.set(v)} />
          <Checkbox testid="chk-disabled" label="只读开关" checked={false} disabled onChange={() => {}} />
          <Text testID="chk-state">{`checked:${String(checked())}`}</Text>
          <Segmented
            testid="seg-mode"
            label="视图模式"
            value={seg()}
            onChange={(v) => seg.set(v)}
            options={[
              { value: "a", label: "选项A", count: 3, countTone: "water" },
              { value: "b", label: "选项B", count: 0, countTone: "wheat" },
              { value: "c", label: "选项C", disabled: true },
            ]}
          />
          <Text testID="seg-state">{`seg:${seg()}`}</Text>
          <Toggle testid="comp-toggle-labeled" label="自动合并" checked={toggleOn()} onChange={(v) => toggleOn.set(v)} />
          <Toggle bare testid="comp-toggle-bare" ariaLabel="行开关" checked={bareToggleOn()} onChange={(v) => bareToggleOn.set(v)} />
          <Text testID="toggle-states">{`toggles:${String(toggleOn())}/${String(bareToggleOn())}`}</Text>
        </View>

        <View class="gap-1.5">
          <Tabs
            label="组件页签"
            value={tab()}
            onChange={(v) => tab.set(v)}
            items={[
              { value: "t1", label: "页签一" },
              { value: "t2", label: "页签二" },
            ]}
          />
          <Text testID="tab-state">{`tab:${tab()}`}</Text>
        </View>

        <View class="flex-row flex-wrap items-center gap-2">
          <Tag tone="ok" label="已就绪" />
          <Tag tone="bad" label="已失败" />
          <Tag tone="wait" label="等待确认" />
          <Tag tone="info" label="同步中" />
          <Tag tone="neutral" label="已归档" />
        </View>

        <PageBody width="prose" testid="comp-page-body">
          <ListCard title="行列表" testid="comp-list">
            <ListRow to="/row-a" item="row-a" active title="选中条目" line="左侧含主题色竖线标记" />
            <ListRow to="/row-b" item="row-b" title="普通条目" line="透明边框保持对齐" />
          </ListCard>
        </PageBody>

        <View class="w-48">
          <PathText testid="comp-path" path="/Users/someone/projects/vibevalley/crates/server" />
        </View>

        <View class="gap-2">
          <Field label="名称输入" hint="用于验证受控输入">
            <TextInput testID="field-input" value={textVal()} onInput={(v) => textVal.set(v)} placeholder="输入名称" />
          </Field>
          <Text testID="field-state">{`field:${textVal()}`}</Text>
          <ChipsInput label="标签输入" value={chips()} onChange={(next) => chips.set(next)} placeholder="加标签" />
          <Text testID="chips-state">{`chips:${chips().join(",")}`}</Text>
          <View class="flex-row items-center gap-3">
            <View class="w-48">
              <Slider testid="slider-ctrl" label="并发度" min={0} max={100} step={10} value={sliderVal()} onChange={(v) => sliderVal.set(v)} />
            </View>
            <Button testID="slider-bump" onPress={() => sliderVal.set(Math.min(100, sliderVal() + 10))}>
              +10
            </Button>
            <Text testID="slider-state">{`slider:${sliderVal()}`}</Text>
          </View>
          <KeyField label="DeepSeek Key" status={{ source: "settings", hint: "…3f9a" }} removing={removingKey()} onRemove={(r) => removingKey.set(r)}>
            <TextInput testID="key-input" masked value={keyVal()} onInput={(v) => keyVal.set(v)} />
          </KeyField>
          <Text testID="key-removing">{`removing:${String(removingKey())}`}</Text>
        </View>
      </View>

      <View testID="comp-overlays" class="gap-2 rounded-lg border border-line bg-side p-3">
        <View class="flex-row flex-wrap items-center gap-2">
          <Button testID="open-dialog" onPress={() => dialogOpen.set(true)}>
            打开弹窗
          </Button>
          <MoreMenu
            testid="comp-more"
            label="更多操作"
            items={[
              { key: "rename", label: "重命名条", onSelect: () => pickedMenu.set("rename") },
              { key: "archive", label: "归档项", danger: true, onSelect: () => pickedMenu.set("archive") },
            ]}
          />
          <Text testID="menu-picked">{`menu:${pickedMenu()}`}</Text>
          <Button testID="fire-toast" onPress={() => toast("保存组件配置成功")}>
            弹出轻提示
          </Button>
          <Button
            testID="fire-undo-toast"
            onPress={() => {
              undoneStatus.set("done");
              toast("已改为 已完成", "info", { undo: () => undoneStatus.set("todo") });
            }}
          >
            改为已完成
          </Button>
          <Text testID="undo-status">{`status:${undoneStatus()}`}</Text>
          <Button testID="open-shortcuts" onPress={openShortcutSheet}>
            {labelWithKeys("快捷键", ["?"])}
          </Button>
        </View>
        <Dialog open={dialogOpen()} onClose={() => dialogOpen.set(false)} title="组件弹窗" testid="comp-dialog">
          <View class="gap-2">
            <Text>弹窗内部内容展示正常</Text>
            <Button testID="close-dialog" onPress={() => dialogOpen.set(false)}>
              关闭弹窗
            </Button>
          </View>
        </Dialog>
      </View>

      <View testID="comp-rich" class="gap-2 rounded-lg border border-line bg-side p-3">
        <View testID="md-section">
          <Markdown text={"# 组件 Markdown\n\n查看 #18 进度，@laozhou\n\n```ts\nexport const hello = 'world';\n```"} mentions />
        </View>
        <View testID="long-code-section">
          <CodeBlock language="ts" code={sampleLongCode} />
        </View>
      </View>

      <View testID="comp-clocks" class="gap-1 rounded-lg border border-line bg-side p-3">
        <Text testID="clock-ago">{`ago:${ago(SCENARIO_NOW, now())}`}</Text>
        <Text testID="clock-moment">{`moment:${shortMomentText(SCENARIO_NOW, now())}`}</Text>
        <View class="flex-row items-center gap-2">
          <Button testID="bump-settled" onPress={() => settledInput.set("beta")}>
            触发防抖
          </Button>
          <Text testID="settled-val">{`settled:${settledVal()}`}</Text>
        </View>
      </View>

      <View testID="comp-domain" class="gap-3 rounded-lg border border-line bg-side p-3">
        <View class="flex-row items-center gap-3">
          <View class="relative">
            <AgentFace agentId="laozhou" name="老周" runtime="claude" size={28} />
            <RuntimeBadge runtime="claude" size={14} />
          </View>
          <OrchestratorFace size={32} look={look()} />
          <RuntimeIcon runtime="claude" size={28} />
          <Button testID="toggle-look" onPress={() => look.set(look() === "farmer" ? "foreman" : "farmer")}>
            {`look:${look()}`}
          </Button>
        </View>
        <View testID="domain-worklog-live">
          <WorkLog steps={liveOnlySteps} trajectory={liveOnlyTrajectory} now={now()} working asked={t("web.session.log.heard")} />
        </View>
        <View testID="domain-worklog-failed">
          <WorkLog steps={failedOnlySteps} trajectory={failedOnlyTrajectory} now={SCENARIO_NOW} />
        </View>
        <View testID="domain-worklog-empty">
          <WorkLog steps={[]} now={SCENARIO_NOW} />
        </View>
        <View testID="domain-trajectory">
          <Trajectory trajectory={finishedAndLiveTrajectory} now={SCENARIO_NOW} working />
        </View>
        {subagentData ? <SubagentProgress session="w1" progress={subagentData} now={SCENARIO_NOW} /> : null}
      </View>
    </Scroll>
  );
}

mount(() => (
  <Root>
    <WorkbenchDesignHost>
      <View class="flex-1">
        <ComponentBench />
        <ToastHost />
        <ShortcutSheet />
      </View>
    </WorkbenchDesignHost>
  </Root>
));
