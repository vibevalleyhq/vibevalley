// What every generation job's card says the same way: who asked, what the
// audio is, what the provider counted, the refusal, and the cancel / retry
// row. Read from VibeValley's ImagePanel, SpeechPanel and AudioPanel, which
// each wrote them out.
import { cleanup, signal, Text, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import type { MediaAudioFormat, MediaJob, MediaSource, MediaSpeechJob } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { ConfirmButton } from "../../design/ConfirmButton";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import type { IconName } from "../../design/icons";
import { Banner, type BannerTone as LayoutBannerTone } from "../../design/layout";
import { motionClass } from "../../design/motion";
import { CountPill, Dot, type DotTone } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import { mix } from "../../design/tone";
import { createAct, type Act } from "../../infra/act";
import type { RunnerAction } from "../../infra/action";
import { api, background } from "../../infra/api";
import { playAudio, saveFile, useAttachmentFile, useInputFile } from "../../infra/attachmentFile";
import { audioTimestamp } from "./audio";

type AnyPhase = MediaJob["phase"];

interface PhaseStyle {
  readonly bgClass: string;
  readonly bgStyle?: () => string;
  readonly text: string;
  readonly glyph: "check" | "cross" | "dot";
  readonly dot?: DotTone;
}

function phaseStyleOf(phase: AnyPhase): PhaseStyle {
  switch (phase) {
    case "ready":
      return { bgClass: "bg-ok-soft", text: "text-ok-ink", glyph: "check" };
    case "queued":
    case "uploading":
    case "generating":
    case "downloading":
      return { bgClass: "", bgStyle: () => mix("water", 0.14), text: "text-water", glyph: "dot", dot: "water" };
    case "authorized":
    case "incomplete":
    case "unknown":
      return { bgClass: "bg-warn-soft", text: "text-warn-ink", glyph: "dot", dot: "wheat" };
    case "failed":
    case "download_failed":
      return { bgClass: "bg-bad-soft", text: "text-berry", glyph: "cross" };
    case "canceled":
      return { bgClass: "bg-hover", text: "text-muted", glyph: "dot", dot: "muted" };
  }
}

export function PhasePill(props: { phase: AnyPhase; text: string }) {
  const style = () => phaseStyleOf(props.phase);
  const bgStyle = () => {
    const bg = style().bgStyle;
    return bg ? { backgroundColor: bg() } : undefined;
  };
  return (
    <View class={`shrink-0 flex-row items-center gap-1.5 rounded-sm px-2 py-0.5 ${style().bgClass}`} style={bgStyle()}>
      <If when={style().glyph === "check"}>
        <Icon name="check" size={12} />
      </If>
      <If when={style().glyph === "cross"}>
        <Icon name="cross" size={12} />
      </If>
      <If when={style().glyph === "dot"}>
        <Dot tone={style().dot ?? "muted"} size={6} ring={false} />
      </If>
      <Text class={`text-2xs font-medium ${style().text}`}>{props.text}</Text>
    </View>
  );
}

type BannerTone = "info" | "warn" | "error";

const bannerToneMap: Record<BannerTone, LayoutBannerTone> = {
  info: "info",
  warn: "warn",
  error: "bad",
};

export function NoticeBanner(props: { tone?: BannerTone; icon?: IconName; testid?: string; role?: "alert"; children: JSX.Element }) {
  return (
    <Banner
      tone={bannerToneMap[props.tone ?? "info"]}
      size="sm"
      icon={props.icon}
      testID={props.testid}
      role={props.role}
      textClass={props.tone === "error" ? "font-medium" : undefined}
    >
      {props.children}
    </Banner>
  );
}

export function FactGrid(props: { children: JSX.Element }) {
  return <View class="min-w-0 gap-1.5 rounded-md bg-side px-3 py-2">{props.children}</View>;
}

export function FactRow(props: { label: string; children: JSX.Element }) {
  return (
    <View class="flex-row items-baseline gap-2.5">
      <Text class="w-16 shrink-0 text-2xs text-faint">{props.label}</Text>
      <View class="min-w-0 flex-1">
        <If when={typeof props.children === "string"} else={props.children}>
          <Text class="truncate font-mono text-2xs text-muted tabular-nums">{props.children}</Text>
        </If>
      </View>
    </View>
  );
}

export function SectionHeading(props: { title: string; count?: number }) {
  return (
    <View class="flex-row items-center gap-2 pt-1">
      <Text role="header" class="text-base font-semibold text-ink">
        {props.title}
      </Text>
      <If when={props.count !== undefined && props.count > 0}>
        <CountPill count={props.count ?? 0} />
      </If>
    </View>
  );
}

export function Refusal(props: { error: string | undefined; testid?: string }) {
  return (
    <If when={props.error}>
      {(why) => (
        <NoticeBanner tone="error" role="alert" testid={props.testid}>
          {why()}
        </NoticeBanner>
      )}
    </If>
  );
}

export function SourceLine(props: { source: MediaSource; testid: string }) {
  return (
    <View class="flex-row items-center gap-1.5">
      <Icon name={props.source.kind === "user" ? "agents" : "chat"} size={12} tone="faint" />
      <Text testID={props.testid} class="min-w-0 flex-1 truncate text-xs text-muted">
        {props.source.kind === "user" ? t("web.media.sourceUser") : t("web.media.sourceAgent", { agent: props.source.agent, channel: props.source.channel })}
      </Text>
    </View>
  );
}

const present = (parts: readonly (string | undefined)[]) => parts.filter((part): part is string => part !== undefined).join(" · ");

export function AudioMetadataLine(props: { metadata: MediaSpeechJob["metadata"]; testid: string }) {
  return (
    <If when={props.metadata}>
      {(m) => (
        <Text testID={props.testid} class="text-2xs text-muted tabular-nums">
          {present([
            m().source === "file" ? t("web.audio.metadataFile") : t("web.audio.metadataProvider"),
            m().sampleRate !== undefined ? t("web.audio.metadataRate", { value: m().sampleRate ?? "" }) : undefined,
            m().duration !== undefined ? t("web.audio.metadataDuration", { value: m().duration?.toFixed(3) ?? "" }) : undefined,
            m().channels !== undefined ? t("web.audio.metadataChannels", { value: m().channels ?? "" }) : undefined,
            m().bitDepth !== undefined ? t("web.audio.metadataBits", { value: m().bitDepth ?? "" }) : undefined,
          ])}
        </Text>
      )}
    </If>
  );
}

export function AudioUsageLine(props: { usage: MediaSpeechJob["usage"]; testid: string }) {
  return (
    <If when={props.usage}>
      {(u) => (
        <Text testID={props.testid} class="text-2xs text-muted tabular-nums">
          {present([
            u().inputAudioSeconds !== undefined ? t("web.audio.usageAudioSeconds", { value: u().inputAudioSeconds ?? "" }) : undefined,
            u().inputCharacters !== undefined ? t("web.audio.usageCharacters", { value: u().inputCharacters ?? "" }) : undefined,
            u().promptTokens !== undefined ? t("web.audio.usagePrompt", { value: u().promptTokens ?? "" }) : undefined,
            u().completionTokens !== undefined ? t("web.audio.usageCompletion", { value: u().completionTokens ?? "" }) : undefined,
            u().totalTokens !== undefined ? t("web.audio.usageTotal", { value: u().totalTokens ?? "" }) : undefined,
          ])}
        </Text>
      )}
    </If>
  );
}

export function ResultAudio(props: {
  attachment: string | undefined;
  input?: string;
  pcm: boolean;
  prefix: string;
  save: string;
  duration?: number | undefined;
  format?: MediaAudioFormat;
}) {
  const attached = useAttachmentFile(() => props.attachment ?? "");
  const input = useInputFile(() => props.input ?? "");
  const disk = () => (props.attachment ? attached() : props.input ? input() : undefined);
  const playing = signal(false);
  const act = createAct();
  cleanup(() => {
    if (playing()) {
      playing.set(false);
      background(api.host.stopAudio());
    }
  });
  const togglePlay = (path: string) => {
    if (playing()) {
      playing.set(false);
      void act.run(() => api.host.stopAudio());
      return;
    }
    playing.set(true);
    void act.run(async () => {
      try {
        await playAudio(path);
      } catch (e) {
        playing.set(false);
        throw e;
      }
    });
  };
  return (
    <If when={disk()}>
      {(file) => (
        <View class="flex-row flex-wrap items-center gap-2.5 rounded-md border border-line bg-side px-2.5 py-2">
          <If when={props.pcm}>
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <Icon name="audio" size={14} tone="muted" />
              <Text class="min-w-0 flex-1 text-xs text-muted">{t("web.media.speech.downloadOnly")}</Text>
            </View>
          </If>
          <If when={!props.pcm}>
            <View
              role="button"
              testID={`${props.prefix}-play`}
              accessibilityLabel={playing() ? t("web.base.stop") : t("web.base.play")}
              tooltip={<Bubble text={playing() ? t("web.base.stop") : t("web.base.play")} />}
              disabled={act.busy()}
              onPress={() => togglePlay(file().path)}
              class={`size-7 shrink-0 items-center justify-center rounded-md border ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px ${
                playing() ? "border-accent bg-ok-soft" : "border-line bg-page hover:bg-hover"
              } ${act.busy() ? "opacity-50" : ""}`}
            >
              <Icon name={playing() ? "stop" : "play"} size={14} tone={playing() ? "ok-ink" : "ink"} />
            </View>
            <View class="min-w-0 flex-1 gap-1">
              <View class="flex-row items-center gap-2">
                <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{file().name || t("web.library.kind.audio")}</Text>
                <If when={props.format}>
                  {(fmt) => (
                    <View class="shrink-0 rounded-xs bg-hover px-1 py-px">
                      <Text class="font-mono text-2xs font-medium text-muted">{fmt().toUpperCase()}</Text>
                    </View>
                  )}
                </If>
                <If when={props.duration !== undefined}>
                  <Text class="shrink-0 text-2xs text-faint tabular-nums">{audioTimestamp(props.duration ?? 0)}</Text>
                </If>
              </View>
              <View class="h-1.5 w-full overflow-hidden rounded-full bg-hover">
                <View class={`h-full rounded-full ${playing() ? "w-full bg-accent" : "w-0 bg-accent"}`} />
              </View>
            </View>
          </If>
          <IconButton
            icon="download"
            label={props.save}
            testid={`${props.prefix}-save`}
            disabled={act.busy()}
            onClick={() => void act.run(() => saveFile(file().path, file().name))}
          />
        </View>
      )}
    </If>
  );
}

/** Stop waiting for it, or fetch its result again; `children` are the kind's own buttons in the same row. */
export function JobActions(props: {
  job: { id: string; canCancel: boolean; canRetryDownload: boolean };
  act: Act | RunnerAction;
  prefix: string;
  children?: JSX.Element;
}) {
  const busy = () => ("pending" in props.act ? props.act.pending() : props.act.busy());
  const runJob = <T,>(fn: (abortSignal?: AbortSignal) => Promise<T>) =>
    "pending" in props.act ? props.act.run((abortSignal) => fn(abortSignal)) : props.act.run(() => fn());
  return (
    <View class="flex-row flex-wrap items-center gap-2">
      <If when={props.job.canCancel}>
        <ConfirmButton
          testid={`${props.prefix}-cancel`}
          icon="close"
          tone="danger"
          label={t("web.media.cancel")}
          question={t("web.media.cancelAsk")}
          disabled={busy()}
          onConfirm={() => {
            const id = props.job.id;
            void runJob((abortSignal) => api.media.job.cancel({ id }, abortSignal ? { signal: abortSignal } : undefined));
          }}
        />
      </If>
      <If when={props.job.canRetryDownload}>
        <Button
          testID={`${props.prefix}-retry-download`}
          icon="retry"
          disabled={busy()}
          onPress={() => {
            const id = props.job.id;
            void runJob((abortSignal) => api.media.job.download({ id }, abortSignal ? { signal: abortSignal } : undefined));
          }}
        >
          {t("web.media.retry")}
        </Button>
      </If>
      {props.children}
    </View>
  );
}
