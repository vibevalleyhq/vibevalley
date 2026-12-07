import { Overlay, signal, Text, untracked, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostLiveVoiceState, HostLiveVoiceTurnPhase } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { FloatingLayer } from "../../../design/Layer";
import { Quiet } from "../../../design/layout";
import { Dot } from "../../../design/Tag";
import { toast } from "../../../design/toasts";
import { api, reasonOf } from "../../../infra/api";
import { useNow } from "../../../infra/base/dom";
import { useInterval } from "../../../infra/base/timer";
import { useViewport } from "../../../infra/base/viewport";
import { closeVoiceHud, openVoiceHud, setVoiceHudState, voiceHudOpen, voiceHudState, voiceHudStepCount } from "../../../infra/state/voiceHud";
import { reportIgnored } from "../../../infra/uiLogger";
import { Trajectory } from "./Trajectory";

function turnLabelOf(turn: HostLiveVoiceTurnPhase): string | undefined {
  switch (turn) {
    case "userSpeaking":
      return t("web.voice.moss.turnUserSpeaking");
    case "thinking":
      return t("web.voice.moss.turnThinking");
    case "assistantSpeaking":
      return t("web.voice.moss.turnAssistantSpeaking");
    case "delegating":
      return t("web.voice.moss.turnDelegating");
    case "listening":
      return t("web.voice.moss.turnListening");
    case "idle":
      return undefined;
  }
}

function statusDotTone(snap: HostLiveVoiceState): "leaf" | "berry" | "wheat" | "water" | "idle" {
  if (snap.phase === "connecting" || snap.phase === "reconnecting") return "wheat";
  if (snap.phase !== "live") return "idle";
  if (snap.muted) return "berry";
  if (snap.turnPhase === "delegating" || snap.turnPhase === "thinking") return "water";
  return "leaf";
}

/** Global floating MOSS Live trajectory HUD accessible from any page. */
export function GlobalVoiceTrajectory() {
  const now = useNow();
  const vp = useViewport();
  const busy = signal(false);
  const sayDraft = signal("");
  const lastProblem = signal<string | undefined>(undefined);
  let polling = false;
  let wasLive = false;
  let mutationSeq = 0;

  const pollOnce = () => {
    if (polling) return;
    polling = true;
    const pollSeq = mutationSeq;
    void api.host
      .voiceState({})
      .then((snap) => {
        if (mutationSeq !== pollSeq) return;
        setVoiceHudState(snap);
        const isLive = snap.phase !== "idle";
        if (isLive && !wasLive) {
          openVoiceHud();
        }
        wasLive = isLive;
        const problem = snap.problem ?? undefined;
        if (problem && problem !== lastProblem()) {
          lastProblem.set(problem);
          toast(problem, "bad");
        } else if (!problem && lastProblem() !== undefined) {
          lastProblem.set(undefined);
        }
      })
      .catch((err) => reportIgnored("global-voice-hud-poll", err))
      .finally(() => {
        polling = false;
      });
  };

  // Single global active-only poll (0 IPC/s while idle; 250ms while active or HUD is open).
  pollOnce();

  const snap = () => voiceHudState();
  const active = () => snap().phase !== "idle";
  const hasSteps = () => voiceHudStepCount() > 0;

  useInterval(pollOnce, 250, () => voiceHudOpen() || active());

  const toggleMute = () => {
    if (busy() || snap().phase !== "live") return;
    busy.set(true);
    const seq = ++mutationSeq;
    void api.host
      .voiceMute({ muted: !snap().muted })
      .then((next) => {
        if (seq === mutationSeq) setVoiceHudState(next);
      })
      .catch((err) => toast(reasonOf(err), "bad"))
      .finally(() => busy.set(false));
  };

  const stopCall = () => {
    if (busy() || !active()) return;
    busy.set(true);
    const seq = ++mutationSeq;
    void api.host
      .voiceStop({})
      .then((next) => {
        if (seq === mutationSeq) setVoiceHudState(next);
      })
      .catch((err) => toast(reasonOf(err), "bad"))
      .finally(() => busy.set(false));
  };

  const sendTypedNote = () => {
    const text = untracked(sayDraft).trim();
    if (!text || snap().phase !== "live") return;
    sayDraft.set("");
    void api.host
      .voiceSay({ text })
      .then((next) => setVoiceHudState(next))
      .catch((err) => toast(reasonOf(err), "bad"));
  };

  const statusText = () => {
    const s = snap();
    if (s.phase === "connecting") return t("web.voice.moss.connecting");
    if (s.phase === "reconnecting") {
      return s.reconnectAttempt > 0 ? t("web.voice.moss.reconnectingAttempt", { n: s.reconnectAttempt }) : t("web.voice.moss.reconnecting");
    }
    if (s.phase === "live") {
      if (s.muted) return t("web.note.whiteboard.meeting.statusMuted");
      return turnLabelOf(s.turnPhase);
    }
    return undefined;
  };

  return (
    <>
      <If when={voiceHudOpen()}>
        <FloatingLayer name="voice-trajectory" onDismiss={closeVoiceHud} />
        <Overlay style={{ right: 16, top: 56, bottom: 16, width: Math.min(420, Math.max(280, vp().width - 32)) }} onCancel={closeVoiceHud}>
          <View testID="global-voice-trajectory" class="h-full w-full overflow-hidden rounded-xl border border-line bg-side shadow-float">
            <View class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line px-3">
              <View class="min-w-0 flex-row items-center gap-2">
                <Dot tone={statusDotTone(snap())} size={7} ring={false} />
                <Text class="truncate text-xs font-semibold text-ink">{t("web.voice.moss.nativeCall")}</Text>
                <If when={statusText()}>
                  {(label) => (
                    <Text class={`truncate text-2xs font-medium ${snap().muted ? "text-berry" : snap().phase === "live" ? "text-muted" : "text-warn-ink"}`}>
                      {label()}
                    </Text>
                  )}
                </If>
                <If when={snap().phase === "live" && !snap().muted}>
                  <View class="h-2 w-10 shrink-0 overflow-hidden rounded-full bg-page">
                    <View class="h-full rounded-full bg-ok-ink" style={{ width: `${Math.min(100, Math.round(snap().micLevel * 400))}%` }} />
                  </View>
                </If>
              </View>
              <View class="flex-row items-center gap-1">
                <If when={snap().phase === "live"}>
                  <IconButton
                    icon={snap().muted ? "minus" : "realtime"}
                    size={14}
                    pressed={snap().muted}
                    label={snap().muted ? t("web.note.whiteboard.meeting.statusMuted") : t("web.note.whiteboard.meeting.statusListening")}
                    testid="global-voice-mute"
                    disabled={busy()}
                    onClick={toggleMute}
                  />
                </If>
                <If when={active()}>
                  <IconButton icon="stop" size={14} label={t("web.farm.phone.hangUp")} testid="global-voice-stop" disabled={busy()} onClick={stopCall} />
                </If>
                <IconButton icon="close" size={14} label={t("web.base.lightbox.close")} testid="global-voice-close" onClick={closeVoiceHud} />
              </View>
            </View>
            <If when={snap().problem}>
              {(problem) => (
                <View testID="global-voice-problem" class="shrink-0 border-b border-line bg-bad-soft px-3 py-1.5">
                  <Text class="text-2xs text-berry">{problem()}</Text>
                </View>
              )}
            </If>
            <If when={snap().phase === "live" && snap().micSilentWarning && !snap().muted}>
              <View testID="global-voice-mic-warning" class="shrink-0 border-b border-line bg-warn-soft px-3 py-1.5">
                <Text class="text-2xs text-warn-ink">{t("web.voice.moss.micSilentHint")}</Text>
              </View>
            </If>

            <View class="min-h-0 flex-1 px-3 pt-2.5 pb-2">
              <If
                when={hasSteps()}
                else={
                  <View class="items-center justify-center rounded-lg border border-line bg-page px-4 py-8">
                    <Quiet>{t("web.note.whiteboard.meeting.trajectoryEmpty")}</Quiet>
                  </View>
                }
              >
                <Trajectory trajectory={snap().trajectory} now={now()} working={snap().phase === "live"} />
              </If>
            </View>

            <If when={snap().phase === "live"}>
              <View class="shrink-0 flex-row items-center gap-1.5 border-t border-line bg-page px-2.5 py-2">
                <Input
                  testID="global-voice-say-input"
                  value={sayDraft()}
                  placeholder={t("web.voice.moss.sayPlaceholder")}
                  onChange={(e) => sayDraft.set(e.value)}
                  onSubmit={sendTypedNote}
                  class="min-w-0 flex-1 bg-transparent px-1.5 py-1 text-xs text-ink placeholder:text-faint"
                />
                <IconButton
                  icon="send"
                  size={14}
                  label={t("web.channel.composer.send")}
                  testid="global-voice-say-send"
                  disabled={!sayDraft().trim()}
                  onClick={sendTypedNote}
                />
              </View>
            </If>
          </View>
        </Overlay>
      </If>

      <If when={!voiceHudOpen() && active()}>
        <Overlay style={{ right: 16, bottom: 16, pointerEvents: "box-none" }}>
          <View class="flex-row items-center gap-1 rounded-full border border-line bg-elevated px-2 py-1 shadow-float">
            <View
              role="button"
              testID="global-voice-pill"
              onPress={openVoiceHud}
              class="h-6 flex-row items-center gap-1.5 rounded-full px-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Dot tone={statusDotTone(snap())} size={7} ring={false} />
              <Icon name="realtime" size={12} tone="accent" />
              <Text class="text-xs font-semibold text-ink">{statusText() ?? t("web.voice.moss.nativeCall")}</Text>
              <If when={hasSteps()}>
                <Text class="text-2xs text-faint tabular-nums">{voiceHudStepCount()}</Text>
              </If>
            </View>
            <If when={snap().phase === "live"}>
              <IconButton
                icon={snap().muted ? "minus" : "realtime"}
                size={12}
                pressed={snap().muted}
                label={snap().muted ? t("web.note.whiteboard.meeting.statusMuted") : t("web.note.whiteboard.meeting.statusListening")}
                testid="global-voice-pill-mute"
                disabled={busy()}
                onClick={toggleMute}
              />
            </If>
            <IconButton icon="stop" size={12} label={t("web.farm.phone.hangUp")} testid="global-voice-pill-stop" disabled={busy()} onClick={stopCall} />
          </View>
        </Overlay>
      </If>
    </>
  );
}
