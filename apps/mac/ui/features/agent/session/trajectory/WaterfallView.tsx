import { colorScheme, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { TrajectoryWaterfall } from "@vibevalley/protocol";

import { Bubble } from "../../../../design/Tip";
import { tone } from "../../../../design/tone";
import { createMemo } from "../../../../infra/solid";
import { lanes, EMPTY_TRAJECTORY, secondsText } from "../runs";
import { laneNames } from "./model";

/** Runs side by side, each as wide as the server's share for it; the idle time between them is a fixed gap. */
export function WaterfallView(props: {
  waterfall?: TrajectoryWaterfall | undefined;
  selectedSeq?: number | undefined;
  colorOf: (seq: number) => string;
  summaryOf: (seq: number) => string;
  onPick: (seq: number) => void;
}) {
  const width = signal(0);
  const lane = 12;
  const gap = 3;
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
    const runs = fall().runs;
    if (width() <= 0 || runs.length === 0) return [];
    const room = Math.max(0, width() - between * (runs.length - 1));
    const lefts: number[] = [];
    let x = 0;
    for (const run of runs) {
      lefts.push(x);
      x += run.share * room + between;
    }
    const at = (r: number, t: number) => {
      const run = runs.at(r);
      if (run === undefined) return 0;
      const runTook = run.end - run.start;
      return (lefts[r] ?? 0) + (runTook > 0 ? ((t - run.start) / runTook) * run.share * room : 0);
    };
    const minTickWidth = 6;
    const totalSpanMs = Math.max(
      1,
      fall().spans.reduce((acc, s) => acc + Math.max(0, s.end - s.start), 0),
    );
    let r = 0;
    const rowOf = shownLanes();
    return fall().spans.map((span) => {
      while (r + 1 < runs.length && span.start >= (runs[r + 1]?.start ?? 0)) r++;
      while (r > 0 && span.start < (runs[r]?.start ?? 0)) r--;
      const rawLeft = at(r, span.start);
      const barWidth = Math.max(minTickWidth, at(r, span.end) - rawLeft - 1);
      const left = Math.min(rawLeft, Math.max(0, width() - barWidth));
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
        color: span.lane === "asked" ? tone("wheat") : props.colorOf(span.seq),
        critical,
      };
    });
  });
  return (
    <If when={shownLanes().length > 0}>
      <View testID="waterfall" class="gap-1.5 rounded-lg border border-line bg-side px-3 py-2">
        <View class="flex-row items-center">
          <View class="w-12 shrink-0 justify-between" style={{ height: trackHeight() }}>
            <Each of={shownLanes()} key={(l) => l}>
              {(l) => (
                <Text testID={`waterfall-lane-${l()}`} class="text-2xs font-medium text-muted" style={{ lineHeight: lane }}>
                  {laneNames[l()]}
                </Text>
              )}
            </Each>
          </View>
          <View onLayout={(e) => width.set(e.bounds.size.width)} class="min-w-0 flex-1 overflow-hidden" style={{ height: trackHeight() }}>
            <Each of={shownLanes()} key={(l) => l}>
              {(l, i) => <View class="absolute inset-x-0 h-1 rounded-full bg-line" style={{ top: i() * (lane + gap) + (lane - 4) / 2 }} />}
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
                    class="absolute h-3 min-w-1.5 rounded-full focus-visible:outline-2 focus-visible:outline-focus"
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
        <If when={missingNotes()}>
          {(note) => (
            <Text testID="waterfall-missing" class="pl-12 text-2xs text-faint">
              {note()}
            </Text>
          )}
        </If>
      </View>
    </If>
  );
}
