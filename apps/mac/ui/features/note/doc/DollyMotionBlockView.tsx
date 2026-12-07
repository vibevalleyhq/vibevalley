import { colorScheme, computed, effect, ErrorBoundary, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { Toggle } from "../../../design/layout";
import { Slider } from "../../../design/Slider";
import { useInterval } from "../../../infra/base/timer";
import { inspectDolly, nativeMotionStageComponent } from "../../../infra/rich";
import { DOLLY_TEMPLATES } from "../dolly/templates";
import { BlockFrame } from "./BlockFrame";

type MotionSceneBlockData = Extract<DocBlock, { type: "motionScene" }>;

const PLAYBACK_RATES = [1, 2, 0.5] as const;
type PlaybackRate = (typeof PLAYBACK_RATES)[number];
const FRAME_INTERVAL_MS = 33;

function clampTime(value: number, durationSecs: number): number {
  return Math.max(0, Math.min(durationSecs, Number.isFinite(value) ? value : 0));
}

export interface DollyMotionBlockViewProps {
  readonly block: MotionSceneBlockData;
  readonly onUpdate: (next: MotionSceneBlockData) => void;
}

function DollyMotionErrorFallback(props: { readonly blockId: string; readonly error: unknown; readonly reset: () => void }) {
  const detail = () => (props.error instanceof Error ? props.error.message : String(props.error));
  return (
    <BlockFrame
      testID={`doc-dolly-error-${props.blockId}`}
      title={t("web.note.doc.slash.motionScene.label")}
      fault={{ title: t("web.note.fallback.title"), detail: detail() }}
      faultActions={
        <Button size="compact" tone="quiet" testID={`doc-dolly-retry-${props.blockId}`} onPress={props.reset}>
          {t("web.note.fallback.retry")}
        </Button>
      }
    />
  );
}

export function DollyMotionBlockView(props: DollyMotionBlockViewProps) {
  return (
    <ErrorBoundary fallback={(err, reset) => <DollyMotionErrorFallback blockId={props.block.id} error={err} reset={reset} />}>
      <DollyMotionBlockBody block={props.block} onUpdate={props.onUpdate} />
    </ErrorBoundary>
  );
}

function DollyMotionBlockBody(props: DollyMotionBlockViewProps) {
  const playing = signal(untracked(() => props.block.autoplay === true));
  const currentTime = signal(untracked(() => props.block.posterTimeSecs ?? 0));
  const rate = signal<PlaybackRate>(1);
  const editing = signal(false);

  const isDark = computed(() => colorScheme() === "dark");
  const looping = computed(() => props.block.loopPlayback ?? true);
  const frameHeight = computed(() => {
    const raw = props.block.height;
    return raw !== undefined ? Math.min(640, Math.max(160, raw)) : 240;
  });

  const inspection = computed(() => inspectDolly(props.block.source, untracked(currentTime), isDark()));

  const durationSecs = computed(() => {
    const explicit = props.block.durationSecs;
    if (explicit !== undefined && Number.isFinite(explicit) && explicit > 0) return explicit;
    const fromRust = inspection()?.durationSecs;
    return fromRust !== undefined && Number.isFinite(fromRust) && fromRust > 0 ? fromRust : 3;
  });

  let lastMs = Date.now();
  effect(() => {
    if (playing()) lastMs = Date.now();
  });
  useInterval(
    () => {
      const now = Date.now();
      const dt = Math.min(0.1, Math.max(0, (now - lastMs) / 1000));
      lastMs = now;
      const dur = untracked(durationSecs);
      let next = untracked(currentTime) + dt * untracked(rate);
      if (next >= dur) {
        if (untracked(looping)) {
          next = dur > 0 ? next % dur : 0;
        } else {
          next = dur;
          playing.set(false);
        }
      }
      currentTime.set(next);
    },
    FRAME_INTERVAL_MS,
    playing,
  );

  const formattedTime = computed(() =>
    t("web.note.dolly.timeReadout", {
      current: currentTime().toFixed(1),
      total: durationSecs().toFixed(1),
    }),
  );

  const togglePlay = () => {
    const dur = untracked(durationSecs);
    if (!untracked(playing) && untracked(currentTime) >= dur - 0.01) {
      currentTime.set(0);
    }
    playing.set(!untracked(playing));
  };

  const replay = () => {
    currentTime.set(0);
    playing.set(true);
  };

  const seekTo = (nextTime: number) => {
    currentTime.set(clampTime(nextTime, untracked(durationSecs)));
  };

  const cycleRate = () => {
    const idx = PLAYBACK_RATES.indexOf(untracked(rate));
    const next = PLAYBACK_RATES[(idx + 1) % PLAYBACK_RATES.length] ?? 1;
    rate.set(next);
  };

  const toggleLoop = () => {
    const next = !untracked(looping);
    props.onUpdate({ ...props.block, loopPlayback: next });
  };

  const titleLabel = computed(() => {
    const trimmed = props.block.title?.trim();
    return trimmed || "Dolly 2D Motion";
  });

  const sceneFault = computed(() => {
    const info = inspection();
    if (!info || info.ok || editing()) return undefined;
    return { title: t("web.note.dolly.invalidScene"), detail: info.error ?? undefined };
  });

  const NativeMotionStage = nativeMotionStageComponent();

  return (
    <BlockFrame
      testID={`doc-dolly-block-${props.block.id}`}
      icon="play"
      title={titleLabel()}
      source="dolly"
      flush
      fault={sceneFault()}
      faultTestID={`doc-dolly-invalid-${props.block.id}`}
      faultActions={
        <Button size="compact" tone="quiet" onPress={() => editing.set(true)}>
          {t("web.note.dolly.editScene")}
        </Button>
      }
      actions={
        <>
          <Button size="compact" tone="quiet" testID={`doc-dolly-rate-${props.block.id}`} onPress={cycleRate}>
            {`${rate()}x`}
          </Button>
          <Button size="compact" tone="quiet" testID={`doc-dolly-toggle-edit-${props.block.id}`} onPress={() => editing.set(!editing())}>
            {editing() ? t("web.note.dolly.done") : t("web.note.dolly.editScene")}
          </Button>
        </>
      }
    >
      <View class="min-w-0">
        <View
          testID={`doc-dolly-stage-${props.block.id}`}
          accessibilityLabel={titleLabel()}
          class="w-full items-center justify-center border-t border-line bg-page"
          style={{ height: frameHeight() }}
        >
          {NativeMotionStage ? (
            <NativeMotionStage source={props.block.source} timeSecs={currentTime()} height={frameHeight()} />
          ) : (
            <Text class="text-xs text-muted">{`${titleLabel()} · ${formattedTime()}`}</Text>
          )}
        </View>

        <View class="flex-row flex-wrap items-center gap-2 border-t border-line px-3 py-2">
          <View class="shrink-0">
            <Button size="compact" tone="plain" icon={playing() ? "stop" : "play"} testID={`doc-dolly-play-${props.block.id}`} onPress={togglePlay}>
              {playing() ? t("web.note.dolly.pause") : t("web.note.dolly.play")}
            </Button>
          </View>
          <Button size="compact" tone="quiet" icon="refresh" testID={`doc-dolly-replay-${props.block.id}`} onPress={replay}>
            {t("web.note.dolly.replay")}
          </Button>
          <View class="min-w-28 flex-1">
            <Slider
              testid={`doc-dolly-scrub-${props.block.id}`}
              label="Timeline"
              value={currentTime()}
              min={0}
              max={durationSecs()}
              step={0.05}
              onChange={seekTo}
              class="w-full"
            />
          </View>
          <View class="shrink-0 flex-row items-center gap-1.5">
            <Toggle bare ariaLabel={t("web.note.dolly.loop")} checked={looping()} onChange={toggleLoop} testid={`doc-dolly-loop-${props.block.id}`} />
            <Text class="text-2xs text-muted">{t("web.note.dolly.loop")}</Text>
          </View>
          <Text testID={`doc-dolly-time-${props.block.id}`} class="shrink-0 text-2xs text-muted tabular-nums">
            {formattedTime()}
          </Text>
        </View>

        <If when={editing()}>
          <View testID={`doc-dolly-editor-panel-${props.block.id}`} class="gap-2 border-t border-line px-3 py-2.5">
            <TextInput
              testID={`doc-dolly-title-${props.block.id}`}
              value={props.block.title ?? ""}
              placeholder={t("web.note.dolly.titlePlaceholder")}
              onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
            />
            <View class="flex-row flex-wrap items-center gap-1.5">
              <Each of={DOLLY_TEMPLATES} key={(tpl) => tpl.key}>
                {(tpl) => (
                  <Button
                    size="compact"
                    tone="quiet"
                    testID={`doc-dolly-template-${tpl().key}-${props.block.id}`}
                    onPress={() =>
                      props.onUpdate({
                        ...props.block,
                        source: tpl().source,
                        durationSecs: tpl().durationSecs,
                      })
                    }
                  >
                    {t(tpl().labelKey)}
                  </Button>
                )}
              </Each>
            </View>
            <Editor
              testID={`doc-dolly-editor-${props.block.id}`}
              value={props.block.source}
              language="json"
              minRows={6}
              maxRows={16}
              lineNumbers
              folding={false}
              scrollBeyondLastLine={false}
              softWrap
              onChange={(e) => props.onUpdate({ ...props.block, source: e.value })}
              class="w-full rounded-sm border border-line bg-page"
            />
          </View>
        </If>
      </View>
    </BlockFrame>
  );
}
