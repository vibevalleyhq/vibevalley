import { colorScheme, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { TrajectoryWaterfall } from "@vibevalley/protocol";

import { Bubble } from "../../../../design/Tip";
import { tone } from "../../../../design/tone";
import { createMemo } from "../../../../infra/solid";
import { EMPTY_TRAJECTORY, lanes, secondsText } from "../runs";
import { laneNames } from "./model";

export type SwimlaneScale = "duration" | "turns" | "calls";

const SCALES: readonly SwimlaneScale[] = ["duration", "turns", "calls"];

function scaleLabel(scale: SwimlaneScale): string {
  switch (scale) {
    case "duration":
      return t("web.session.trajectory.scale.duration");
    case "turns":
      return t("web.session.trajectory.scale.turns");
    case "calls":
      return t("web.session.trajectory.scale.calls");
  }
}

/**
 * 3-lane macroscopic Swimlane Minimap (`Input` / `Model` / `Tools`) supporting
 * proportional `Duration`, equal-turn `Turns`, and uniform-slot `Calls` scales.
 */
export function WaterfallView(props: {
  waterfall?: TrajectoryWaterfall | undefined;
  selectedSeq?: number | undefined;
  colorOf: (seq: number) => string;
  summaryOf: (seq: number) => string;
  onPick: (seq: number) => void;
}) {
  const width = signal(0);
  const scale = signal<SwimlaneScale>("duration");
  const lane = 10;
  const gap = 4;
  const between = 4;
  const fall = createMemo(() => props.waterfall ?? EMPTY_TRAJECTORY.waterfall);
  const shownLanes = createMemo(() => lanes.filter((l) => fall().spans.some((span) => span.lane === l)));
  const missingNotes = createMemo(() => {
    const shown = shownLanes();
    const notes: string[] = [];
    if (!shown.includes("model")) notes.push(t("web.session.trajectory.laneNoModel"));
    if (!shown.includes("tool")) notes.push(t("web.session.trajectory.laneNoTool"));
    return notes.join(" · ");
  });
  const trackHeight = () => lane * shownLanes().length + gap * Math.max(0, shownLanes().length - 1);
  const bars = createMemo(() => {
    colorScheme();
    const mode = scale();
    const runs = fall().runs;
    const spans = fall().spans;
    const w = width();
    if (w <= 0 || spans.length === 0) return [];
    const totalSpanMs = Math.max(
      1,
      spans.reduce((acc, s) => acc + Math.max(0, s.end - s.start), 0),
    );
    const rowOf = shownLanes();

    if (mode === "calls") {
      const n = spans.length;
      const slotW = w / n;
      const barW = Math.max(3, slotW - 1);
      return spans.map((span, idx) => {
        const left = Math.min(idx * slotW, Math.max(0, w - barW));
        const spanMs = Math.max(0, span.end - span.start);
        const critical = spanMs / totalSpanMs >= 0.25 && spanMs >= 1_000;
        const preview = props.summaryOf(span.seq);
        const head = `${laneNames[span.lane]} · ${secondsText(spanMs)}${critical ? " · ★" : ""}`;
        return {
          seq: span.seq,
          left,
          width: barW,
          top: Math.max(0, rowOf.indexOf(span.lane)) * (lane + gap),
          label: preview ? `${head}\n${preview}` : head,
          color: span.lane === "asked" ? tone("water") : span.lane === "tool" ? tone("wheat") : props.colorOf(span.seq),
          critical,
        };
      });
    }

    if (runs.length === 0) return [];
    const room = Math.max(0, w - between * (runs.length - 1));
    const shares = mode === "turns" ? runs.map(() => 1 / runs.length) : runs.map((r) => r.share);
    const lefts: number[] = [];
    let x = 0;
    for (const share of shares) {
      lefts.push(x);
      x += share * room + between;
    }
    const at = (r: number, ts: number) => {
      const run = runs.at(r);
      const share = shares[r] ?? 0;
      if (run === undefined) return 0;
      const runTook = run.end - run.start;
      return (lefts[r] ?? 0) + (runTook > 0 ? ((ts - run.start) / runTook) * share * room : 0);
    };
    const minTickWidth = 5;
    let r = 0;
    return spans.map((span) => {
      while (r + 1 < runs.length && span.start >= (runs[r + 1]?.start ?? 0)) r++;
      while (r > 0 && span.start < (runs[r]?.start ?? 0)) r--;
      const rawLeft = at(r, span.start);
      const barWidth = Math.max(minTickWidth, at(r, span.end) - rawLeft - 1);
      const left = Math.min(rawLeft, Math.max(0, w - barWidth));
      const spanMs = Math.max(0, span.end - span.start);
      const critical = spanMs / totalSpanMs >= 0.25 && spanMs >= 1_000;
      const preview = props.summaryOf(span.seq);
      const head = `${laneNames[span.lane]} · ${secondsText(spanMs)}${critical ? " · ★" : ""}`;
      return {
        seq: span.seq,
        left,
        width: barWidth,
        top: Math.max(0, rowOf.indexOf(span.lane)) * (lane + gap),
        label: preview ? `${head}\n${preview}` : head,
        color: span.lane === "asked" ? tone("water") : span.lane === "tool" ? tone("wheat") : props.colorOf(span.seq),
        critical,
      };
    });
  });

  return (
    <If when={shownLanes().length > 0}>
      <View testID="waterfall" class="gap-1.5 rounded-lg border border-line bg-page px-2.5 py-2">
        <View class="flex-row items-center justify-between gap-2">
          <View testID="waterfall-scales" class="flex-row items-center gap-0.5 rounded-md border border-line bg-side p-0.5">
            <Each of={SCALES} key={(s) => s}>
              {(s) => {
                const active = () => scale() === s();
                return (
                  <View
                    role="button"
                    testID={`waterfall-scale-${s()}`}
                    accessibilityState={{ selected: active() }}
                    onPress={() => scale.set(s())}
                    class={`h-5 flex-row items-center rounded-sm px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                      active() ? "bg-page shadow-raise" : "hover:bg-hover"
                    }`}
                  >
                    <Text class={`text-2xs ${active() ? "font-medium text-ink" : "text-muted"}`}>{scaleLabel(s())}</Text>
                  </View>
                );
              }}
            </Each>
          </View>
          <If when={missingNotes()}>
            {(note) => (
              <Text testID="waterfall-missing" class="truncate text-2xs text-faint">
                {note()}
              </Text>
            )}
          </If>
        </View>
        <View class="flex-row items-center">
          <View class="w-11 shrink-0 justify-between" style={{ height: trackHeight() }}>
            <Each of={shownLanes()} key={(l) => l}>
              {(l) => (
                <Text testID={`waterfall-lane-${l()}`} class="text-2xs font-medium text-faint" style={{ lineHeight: lane }}>
                  {laneNames[l()]}
                </Text>
              )}
            </Each>
          </View>
          <View onLayout={(e) => width.set(e.bounds.size.width)} class="min-w-0 flex-1 overflow-hidden" style={{ height: trackHeight() }}>
            <Each of={shownLanes()} key={(l) => l}>
              {(l, i) => <View class="absolute inset-x-0 h-0.5 rounded-full bg-line" style={{ top: i() * (lane + gap) + (lane - 2) / 2 }} />}
            </Each>
            <Each of={bars()} key="index">
              {(b) => {
                const active = () => props.selectedSeq === b().seq;
                return (
                  <View
                    role="button"
                    testID={`waterfall-bar-${String(b().seq)}`}
                    accessibilityLabel={b().label}
                    tooltip={<Bubble text={b().label} />}
                    onPress={() => props.onPick(b().seq)}
                    class="absolute h-2.5 min-w-1 rounded-xs focus-visible:outline-2 focus-visible:outline-focus"
                    style={{
                      left: b().left,
                      width: b().width,
                      top: b().top,
                      backgroundColor: active() ? tone("ink") : b().color,
                    }}
                    hoverStyle={{ backgroundColor: tone("ink") }}
                  />
                );
              }}
            </Each>
          </View>
        </View>
      </View>
    </If>
  );
}
