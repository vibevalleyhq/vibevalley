import { computed, Scroll, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostVideoAudioTrack, HostVideoSceneEntry } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Toggle } from "../../design/layout";
import { Slider } from "../../design/Slider";
import { formatTimecode, type PlaybackRate } from "./model";

export interface VideoTimelineProps {
  readonly currentTime: number;
  readonly durationSecs: number;
  readonly fps: number;
  readonly playing: boolean;
  readonly looping: boolean;
  readonly rate: PlaybackRate;
  readonly activeFile: string | null;
  readonly continuousTimeline?: boolean;
  readonly scenes: readonly HostVideoSceneEntry[];
  readonly audioTracks: readonly HostVideoAudioTrack[];
  readonly onTogglePlay: () => void;
  readonly onReplay: () => void;
  readonly onStepFrame: (delta: number) => void;
  readonly onSeek: (nextSecs: number) => void;
  readonly onCycleRate: () => void;
  readonly onToggleLoop: () => void;
  readonly onSelectScene: (scene: HostVideoSceneEntry) => void;
}

export function VideoTimeline(props: VideoTimelineProps) {
  const safeDuration = computed(() => (Number.isFinite(props.durationSecs) && props.durationSecs > 0 ? props.durationSecs : 3));
  const currentFrame = computed(() => Math.round(props.currentTime * Math.max(1, props.fps)));
  const totalFrames = computed(() => Math.max(1, Math.round(safeDuration() * Math.max(1, props.fps))));

  return (
    <View testID="video-timeline" class="shrink-0 border-t border-line bg-elevated">
      <View class="flex-row flex-wrap items-center gap-2 border-b border-line px-3 py-2">
        <View class="shrink-0 flex-row items-center gap-1">
          <Button size="compact" tone="plain" icon={props.playing ? "stop" : "play"} testID="video-play-btn" onPress={props.onTogglePlay}>
            {props.playing ? t("web.video.timeline.pause") : t("web.video.timeline.play")}
          </Button>
          <IconButton testid="video-replay-btn" icon="refresh" label={t("web.video.timeline.replay")} size={14} onClick={props.onReplay} />
          <IconButton testid="video-step-back-btn" icon="moveUp" label={t("web.video.timeline.stepBack")} size={14} onClick={() => props.onStepFrame(-1)} />
          <IconButton testid="video-step-fwd-btn" icon="moveDown" label={t("web.video.timeline.stepForward")} size={14} onClick={() => props.onStepFrame(1)} />
        </View>

        <View class="min-w-40 flex-1">
          <Slider
            testid="video-scrub-slider"
            label="Timeline"
            value={props.currentTime}
            min={0}
            max={safeDuration()}
            step={1 / Math.max(1, Math.round(props.fps))}
            onChange={props.onSeek}
            class="w-full"
          />
        </View>

        <View class="shrink-0 flex-row items-center gap-2">
          <Button size="compact" tone="quiet" testID="video-rate-btn" onPress={props.onCycleRate}>
            {`${props.rate}x`}
          </Button>
          <View class="flex-row items-center gap-1.5">
            <Toggle bare ariaLabel={t("web.video.timeline.loop")} checked={props.looping} onChange={props.onToggleLoop} testid="video-loop-toggle" />
            <Text class="text-2xs text-muted">{t("web.video.timeline.loop")}</Text>
          </View>
          <Text testID="video-timecode" class="font-mono text-xs font-medium text-ink tabular-nums">
            {`${formatTimecode(props.currentTime, props.fps)} / ${formatTimecode(safeDuration(), props.fps)}`}
          </Text>
          <Text class="font-mono text-2xs text-faint tabular-nums">{`F${currentFrame()}/${totalFrames()}`}</Text>
        </View>
      </View>

      <View class="gap-1.5 px-3 py-2.5">
        <View class="flex-row items-center gap-2">
          <Text class="w-16 shrink-0 text-2xs font-medium text-faint">{t("web.video.timeline.sceneTrack")}</Text>
          <Scroll horizontal class="min-w-0 flex-1">
            <View class="flex-row items-center gap-1.5">
              <Each of={props.scenes} key={(sc) => sc.id}>
                {(sc) => {
                  const active = () => {
                    if (props.continuousTimeline === true) {
                      const s = sc();
                      return props.currentTime >= s.startSecs - 0.01 && props.currentTime < s.startSecs + Math.max(0.05, s.durationSecs);
                    }
                    return props.activeFile === sc().file;
                  };
                  return (
                    <View
                      role="button"
                      testID={`video-track-scene-${sc().id}`}
                      onPress={() => props.onSelectScene(sc())}
                      class={`cursor-pointer flex-row items-center gap-1.5 rounded-md border px-2.5 py-1 ${
                        active() ? "border-accent bg-ok-soft" : "border-line bg-surface hover:bg-hover"
                      }`}
                    >
                      <Icon name="play" size={11} tone={active() ? "accent" : "muted"} />
                      <Text class="text-xs font-medium text-ink">{sc().label}</Text>
                      <Text class="font-mono text-2xs text-muted tabular-nums">{`${sc().durationSecs.toFixed(1)}s`}</Text>
                    </View>
                  );
                }}
              </Each>
            </View>
          </Scroll>
        </View>

        <View class="flex-row items-center gap-2">
          <Text class="w-16 shrink-0 text-2xs font-medium text-faint">{t("web.video.timeline.audioTrack")}</Text>
          <If when={props.audioTracks.length > 0} else={<Text class="text-2xs text-faint">{t("web.video.timeline.noAudio")}</Text>}>
            <Scroll horizontal class="min-w-0 flex-1">
              <View class="flex-row items-center gap-1.5">
                <Each of={props.audioTracks} key={(a) => a.id}>
                  {(track) => (
                    <View testID={`video-track-audio-${track().id}`} class="flex-row items-center gap-1.5 rounded-md border border-line bg-side px-2.5 py-1">
                      <Icon name="audio" size={11} tone="muted" />
                      <Text class="text-xs text-ink">{track().label}</Text>
                      <Text class="font-mono text-2xs text-faint tabular-nums">{`${Math.round(track().gain * 100)}%`}</Text>
                    </View>
                  )}
                </Each>
              </View>
            </Scroll>
          </If>
        </View>
      </View>
    </View>
  );
}
