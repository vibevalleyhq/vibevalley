import { Overlay, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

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

/** Global floating MOSS Live trajectory HUD accessible from any page. */
export function GlobalVoiceTrajectory() {
  const now = useNow();
  const vp = useViewport();
  const busy = signal(false);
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

  // Fetch once on mount so an already-live call is picked up immediately, then poll ONLY while active or HUD is open (0 IPC/s while idle).
  pollOnce();

  const snap = () => voiceHudState();
  const active = () => snap().phase !== "idle";
  const hasSteps = () => voiceHudStepCount() > 0;

  useInterval(pollOnce, 400, () => voiceHudOpen() || active());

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

  return (
    <>
      <If when={voiceHudOpen()}>
        <FloatingLayer name="voice-trajectory" onDismiss={closeVoiceHud} />
        <Overlay style={{ right: 16, top: 56, bottom: 16, width: Math.min(420, Math.max(280, vp().width - 32)) }} onCancel={closeVoiceHud}>
          <View testID="global-voice-trajectory" class="h-full w-full overflow-hidden rounded-xl border border-line bg-side shadow-float">
            <View class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line px-3">
              <View class="min-w-0 flex-row items-center gap-2">
                <Dot
                  tone={snap().phase === "live" ? (snap().muted ? "berry" : "leaf") : snap().phase === "connecting" ? "wheat" : "idle"}
                  size={7}
                  ring={false}
                />
                <Text class="truncate text-xs font-semibold text-ink">{t("web.voice.moss.nativeCall")}</Text>
                <If when={snap().phase === "connecting"}>
                  <Text class="text-2xs font-medium text-warn-ink">{t("web.voice.moss.connecting")}</Text>
                </If>
                <If when={snap().phase === "live" && snap().muted}>
                  <Text class="text-2xs font-medium text-berry">{t("web.note.whiteboard.meeting.statusMuted")}</Text>
                </If>
                <If when={snap().phase === "live" && !snap().muted}>
                  <View class="h-2 w-10 overflow-hidden rounded-full bg-page">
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

            <If when={snap().heard || snap().said}>
              <View testID="global-voice-captions" class="shrink-0 gap-0.5 border-b border-line bg-page px-3 py-2">
                <If when={snap().heard}>{(heard) => <Text class="line-clamp-2 text-xs text-muted">{heard()}</Text>}</If>
                <If when={snap().said}>{(said) => <Text class="line-clamp-2 text-xs font-medium text-ink">{said()}</Text>}</If>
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
              <Dot tone={snap().phase === "connecting" ? "wheat" : snap().muted ? "berry" : "leaf"} size={7} ring={false} />
              <Icon name="realtime" size={12} tone="accent" />
              <Text class="text-xs font-semibold text-ink">{t("web.voice.moss.nativeCall")}</Text>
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
