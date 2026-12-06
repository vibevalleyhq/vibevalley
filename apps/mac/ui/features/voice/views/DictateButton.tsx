import { effect, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostAsrPhase } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { motionClass } from "../../../design/motion";
import { Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { createDictation, type DictateSlot, type Dictation } from "../../../infra/dictation";
import { MicWaveform } from "./VoiceVisuals";

export type DictateInto = Dictation & {
  /** Hand to the box's `onSelectionChange`, so the words land at the caret. */
  readonly select: (e: { start: number; end: number }) => void;
};

/**
 * Dictation into a plain text box owned elsewhere: problems become toasts, and clearing the box (it was sent) stops dictating
 * and drops what it would still write.
 */
export function useDictateInto(text: () => string, set: (next: string) => void): DictateInto {
  // Until the box reports a selection, the words go at the end.
  const selection = signal<{ start: number; end: number } | undefined>(undefined);
  let lastProblem: string | undefined;
  const dictation = createDictation({
    getText: text,
    getSelection: () => {
      const len = text().length;
      return selection() ?? { start: len, end: len };
    },
    apply: (next, caret) => {
      set(next);
      selection.set({ start: caret, end: caret });
    },
    onProblem: (message, refused) => {
      if (refused || message !== lastProblem) toast(message, "bad");
      lastProblem = message;
    },
  });
  effect(() => {
    const value = text();
    if (dictation.applying()) return;
    untracked(() => {
      dictation.edited();
      if (value === "" && dictation.active()) void dictation.stop(true);
    });
  });
  return {
    ...dictation,
    toggle: async () => {
      if (!dictation.active()) lastProblem = undefined;
      await dictation.toggle();
    },
    select: (e) => selection.set({ start: e.start, end: e.end }),
  };
}

const phaseLabel = (phase: HostAsrPhase): string => {
  switch (phase) {
    case "idle":
      return t("web.voice.voice.dictate.start");
    case "connecting":
      return t("web.voice.voice.dictate.connecting");
    case "listening":
      return t("web.voice.voice.dictate.listening");
    case "finishing":
      return t("web.voice.voice.dictate.finishing");
    case "polishing":
      return t("web.voice.voice.dictate.polishing");
  }
};

/** A microphone button for a text box: idle it starts dictating; while dictating it shows time and level and stops on press. */
export function DictateButton(props: { dictate: Dictation; testid: string; disabled?: boolean; class?: string }) {
  const isPolishing = () => props.dictate.phase() === "polishing";
  return (
    <View class="flex-row items-center gap-1">
      <If when={!props.dictate.active() && props.dictate.raw() !== undefined}>
        <View
          role="button"
          testID={`${props.testid}-revert`}
          accessibilityLabel={t("web.channel.composer.dictateRevertRaw")}
          tooltip={<Bubble text={t("web.channel.composer.dictateRevertRaw")} />}
          onPress={() => props.dictate.revert()}
          class="h-6 shrink-0 flex-row items-center gap-1 rounded-full bg-hover px-2 hover:bg-selected focus-visible:outline-2 focus-visible:outline-focus active:translate-y-px"
        >
          <Icon name="undo" size={12} tone="muted" />
          <Text class="text-2xs font-medium text-muted">{t("web.channel.composer.dictateRevertRaw")}</Text>
        </View>
      </If>
      <If
        when={props.dictate.active()}
        else={
          <View
            role="button"
            testID={props.testid}
            accessibilityLabel={t("web.voice.voice.dictate.start")}
            tooltip={<Bubble text={t("web.voice.voice.dictate.start")} />}
            disabled={props.disabled}
            onPress={() => {
              if (props.disabled !== true) void props.dictate.toggle();
            }}
            class={`h-7 w-7 shrink-0 items-center justify-center rounded-md hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${
              props.disabled === true ? "opacity-50" : "active:translate-y-px"
            } ${props.class ?? ""}`}
          >
            <Icon name="record" size={14} tone="muted" />
          </View>
        }
      >
        <View
          role="button"
          testID={props.testid}
          accessibilityLabel={`${t("web.voice.voice.dictate.stop")} · ${phaseLabel(props.dictate.phase())}`}
          tooltip={<Bubble text={t("web.voice.voice.dictate.stop")} />}
          onPress={() => void props.dictate.toggle()}
          class={`h-7 shrink-0 flex-row items-center gap-1.5 rounded-full bg-hover pr-1 pl-2.5 hover:bg-selected focus-visible:outline-2 focus-visible:outline-focus ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px ${props.class ?? ""}`}
        >
          <If
            when={props.dictate.phase() === "listening"}
            else={
              <>
                <Dot tone={isPolishing() ? "wheat" : "water"} size={6} ring={false} class={motionClass("animate-pulse")} />
                <Text class={`text-2xs font-medium ${isPolishing() ? "text-warn-ink" : "text-muted"}`}>{phaseLabel(props.dictate.phase())}</Text>
              </>
            }
          >
            <Dot tone="berry" size={6} ring={false} class={motionClass("animate-pulse")} />
            <Text testID={`${props.testid}-timer`} class="text-2xs font-medium text-ink tabular-nums">
              {props.dictate.elapsed()}
            </Text>
            <MicWaveform
              testid={`${props.testid}-waveform`}
              variant="compact"
              bars={8}
              tone="ink"
              active={true}
              level={props.dictate.level()}
              label={t("web.voice.voice.dictate.listening")}
            />
          </If>
          <View class="size-5 items-center justify-center rounded-full bg-ink">
            <Icon name="stop" size={10} tone="page" />
          </View>
        </View>
      </If>
    </View>
  );
}

/** The mic control as a slot, for the workspace chat box (see `DictateSlot`). */
export const dictateSlot: DictateSlot = (text, set, testid) => {
  const dictate = useDictateInto(text, set);
  return { control: () => <DictateButton dictate={dictate} testid={testid} />, select: dictate.select };
};
