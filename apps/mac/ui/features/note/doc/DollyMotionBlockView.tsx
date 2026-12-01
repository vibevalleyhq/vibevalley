import { colorScheme, computed, ErrorBoundary, signal, Text, untracked, View, WebView, type WebViewRef } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { Region, Toggle } from "../../../design/layout";
import { Slider } from "../../../design/Slider";
import { jsonBool, jsonNum, jsonStr, parseJsonObject } from "../../../infra/base/json";
import { useVdpNode } from "../../../infra/vdpProbe";
import { buildDollyWebViewHtml, DOLLY_TEMPLATES } from "../dolly/dollyWebRuntime";

type MotionSceneBlockData = Extract<DocBlock, { type: "motionScene" }>;

const PLAYBACK_RATES = [1, 2, 0.5] as const;
type PlaybackRate = (typeof PLAYBACK_RATES)[number];

interface DollyTimeMessage {
  readonly time: number;
  readonly playing: boolean;
  readonly duration?: number | undefined;
}

function parseDollyTimeMessage(raw: string): DollyTimeMessage | undefined {
  const data = parseJsonObject(raw);
  if (!data || jsonStr(data, "type") !== "dolly:time") return undefined;
  const time = jsonNum(data, "time");
  const playing = jsonBool(data, "playing");
  if (time === undefined || playing === undefined) return undefined;
  const rawDuration = jsonNum(data, "duration");
  const duration = rawDuration !== undefined && rawDuration > 0 ? rawDuration : undefined;
  return { time, playing, duration };
}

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
    <View testID={`doc-dolly-error-${props.blockId}`} class="min-w-0 gap-2 rounded-lg border border-berry bg-bad-soft p-3">
      <View class="flex-row items-center gap-2">
        <View class="size-2 shrink-0 rounded-full bg-berry" />
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{t("web.note.fallback.title")}</Text>
        <Button size="compact" tone="primary" testID={`doc-dolly-retry-${props.blockId}`} onPress={props.reset}>
          {t("web.note.fallback.retry")}
        </Button>
      </View>
      <Text class="font-mono text-2xs text-berry">{detail()}</Text>
    </View>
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
  let webViewRef: WebViewRef | undefined;
  useVdpNode({
    testId: untracked(() => `doc-dolly-webview-${props.block.id}`),
    role: "region",
    getRef: () => webViewRef,
  });

  const isDark = computed(() => colorScheme() === "dark");
  const looping = computed(() => props.block.loopPlayback ?? true);
  const frameHeight = computed(() => {
    const raw = props.block.height;
    return raw !== undefined ? Math.min(640, Math.max(160, raw)) : 240;
  });

  const runtime = computed(() =>
    buildDollyWebViewHtml({
      source: props.block.source,
      title: props.block.title,
      durationSecs: props.block.durationSecs,
      initialTimeSecs: untracked(currentTime),
      autoplay: untracked(playing),
      loop: looping(),
      dark: isDark(),
    }),
  );

  const durationSecs = computed(() => runtime().durationSecs);
  const formattedTime = computed(() =>
    t("web.note.dolly.timeReadout", {
      current: currentTime().toFixed(1),
      total: durationSecs().toFixed(1),
    }),
  );

  const injectControl = (script: string) => {
    if (!webViewRef) return;
    try {
      webViewRef.injectJavaScript(script);
    } catch {
      // Headless test harnesses may omit native WebView bridge methods.
    }
  };

  const togglePlay = () => {
    const next = !untracked(playing);
    playing.set(next);
    injectControl(`window.__dollyControl?.setPlaying(${next ? "true" : "false"})`);
  };

  const replay = () => {
    currentTime.set(0);
    playing.set(true);
    injectControl("window.__dollyControl?.replay()");
  };

  const seekTo = (nextTime: number) => {
    const clamped = clampTime(nextTime, untracked(durationSecs));
    currentTime.set(clamped);
    injectControl(`window.__dollyControl?.seek(${clamped.toFixed(4)})`);
  };

  const cycleRate = () => {
    const idx = PLAYBACK_RATES.indexOf(untracked(rate));
    const next = PLAYBACK_RATES[(idx + 1) % PLAYBACK_RATES.length] ?? 1;
    rate.set(next);
    injectControl(`window.__dollyControl?.setRate(${next})`);
  };

  const toggleLoop = () => {
    const next = !untracked(looping);
    injectControl(`window.__dollyControl?.setLoop(${next ? "true" : "false"})`);
    props.onUpdate({ ...props.block, loopPlayback: next });
  };

  const handleWebViewMessage = (event: { data: string }) => {
    const parsed = parseDollyTimeMessage(event.data);
    if (!parsed) return;
    currentTime.set(clampTime(parsed.time, parsed.duration ?? untracked(durationSecs)));
    playing.set(parsed.playing);
  };

  const titleLabel = computed(() => {
    const trimmed = props.block.title?.trim();
    return trimmed || "Dolly 2D Motion";
  });

  return (
    <Region testID={`doc-dolly-block-${props.block.id}`} class="min-w-0 gap-2 overflow-hidden rounded-lg border border-line bg-side p-2.5">
      <View class="min-w-0 flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Icon name="play" size={14} tone="accent" />
          <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{titleLabel()}</Text>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <Button size="compact" tone="quiet" testID={`doc-dolly-rate-${props.block.id}`} onPress={cycleRate}>
            {`${rate()}x`}
          </Button>
          <Button size="compact" tone="quiet" testID={`doc-dolly-toggle-edit-${props.block.id}`} onPress={() => editing.set(!editing())}>
            {editing() ? t("web.note.dolly.done") : t("web.note.dolly.editScene")}
          </Button>
        </View>
      </View>

      <If when={!runtime().valid}>
        <View testID={`doc-dolly-invalid-${props.block.id}`} class="gap-0.5 rounded-md border border-berry bg-bad-soft px-3 py-2">
          <Text class="text-xs font-semibold text-berry">{t("web.note.dolly.invalidScene")}</Text>
          <If when={runtime().error}>{(err) => <Text class="font-mono text-2xs text-berry">{err()}</Text>}</If>
        </View>
      </If>

      <View class="overflow-hidden rounded-md border border-line bg-page">
        <WebView
          ref={(el) => {
            webViewRef = el;
          }}
          testID={`doc-dolly-webview-${props.block.id}`}
          accessibilityLabel={titleLabel()}
          html={runtime().html}
          incognito
          onMessage={handleWebViewMessage}
          class="w-full bg-page"
          style={{ height: frameHeight() }}
        />
      </View>

      <View class="flex-row flex-wrap items-center gap-2 px-0.5">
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
        <View testID={`doc-dolly-editor-panel-${props.block.id}`} class="gap-2 border-t border-line pt-2">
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
    </Region>
  );
}
