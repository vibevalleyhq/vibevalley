import { computed, effect, Image, signal, Text, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostLiveVoicePhase, NoteCanvasMeetingWrapUpResult, NoteId, ViewportRect } from "@vibevalley/protocol";

import { roleAvatarUrl } from "../../design/art";
import { Button } from "../../design/Button";
import { defaultWorkerAvatar } from "../../design/domain/avatar";
import { useDesignHost } from "../../design/host";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Dot } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api } from "../../infra/api";
import { useInterval } from "../../infra/base/timer";
import { reportIgnored } from "../../infra/uiLogger";
import { useVdpNode } from "../../infra/vdpProbe";
import type { PresenceBadgePeer } from "./PresenceBadges";

/** Structured viewport & selection snapshot matching Rust `VoiceViewportContext`. */
export interface MeetingViewportContext {
  readonly noteId: string;
  readonly title: string;
  readonly selectedIds: readonly string[];
  readonly selectedLabels: readonly string[];
  readonly viewportX?: number | undefined;
  readonly viewportY?: number | undefined;
  readonly viewportW?: number | undefined;
  readonly viewportH?: number | undefined;
  readonly zoom?: number | undefined;
  readonly activeAgents: readonly string[];
}

export function buildMeetingViewportContext(input: {
  readonly noteId: string;
  readonly title: string;
  readonly selectedIds: readonly string[];
  readonly selectedLabels: readonly string[];
  readonly viewport?: ViewportRect | undefined;
  readonly peers: readonly PresenceBadgePeer[];
}): MeetingViewportContext {
  return {
    noteId: input.noteId,
    title: input.title,
    selectedIds: [...input.selectedIds],
    selectedLabels: [...input.selectedLabels],
    ...(input.viewport !== undefined
      ? {
          viewportX: input.viewport.x,
          viewportY: input.viewport.y,
          viewportW: input.viewport.w,
          viewportH: input.viewport.h,
          zoom: input.viewport.zoom,
        }
      : {}),
    activeAgents: input.peers.map((p) => p.name),
  };
}

interface VoiceBadgeMeta {
  readonly dot: "leaf" | "wheat" | "berry" | "idle";
  readonly bgClass: string;
  readonly textClass: string;
  readonly label: string;
}

function voiceBadgeMeta(phase: HostLiveVoicePhase, muted: boolean, speaking: boolean): VoiceBadgeMeta {
  if (phase === "connecting" || phase === "stopping") {
    return { dot: "wheat", bgClass: "bg-warn-soft", textClass: "text-warn-ink", label: t("web.note.whiteboard.meeting.statusConnecting") };
  }
  if (phase === "live") {
    if (muted) {
      return { dot: "berry", bgClass: "bg-bad-soft", textClass: "text-berry", label: t("web.note.whiteboard.meeting.statusMuted") };
    }
    if (speaking) {
      return { dot: "leaf", bgClass: "bg-ok-soft", textClass: "text-ok-ink", label: t("web.note.whiteboard.meeting.statusSpeaking") };
    }
    return { dot: "leaf", bgClass: "bg-ok-soft", textClass: "text-ok-ink", label: t("web.note.whiteboard.meeting.statusListening") };
  }
  return { dot: "idle", bgClass: "bg-side", textClass: "text-muted", label: t("web.note.whiteboard.meeting.statusReady") };
}

export interface WhiteboardMeetingBarProps {
  readonly noteId: NoteId;
  readonly title: string;
  readonly active: boolean;
  readonly readOnly?: boolean | undefined;
  readonly peers: readonly PresenceBadgePeer[];
  readonly selectedIds: readonly string[];
  readonly selectedLabels: readonly string[];
  readonly viewport?: ViewportRect | undefined;
  readonly onToggle: () => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onViewportContextSync?: ((ctx: MeetingViewportContext) => void) | undefined;
  readonly onWrappedUp?: ((result: NoteCanvasMeetingWrapUpResult) => void) | undefined;
}

export function WhiteboardMeetingBar(props: WhiteboardMeetingBarProps) {
  const designHost = useDesignHost();
  const assetsDir = designHost.useAssetsDir();
  const act = createAct();
  const voicePhase = signal<HostLiveVoicePhase>("idle");
  const voiceMuted = signal(false);
  const voiceSpeaking = signal(false);
  const voiceSessionId = () => `wb-meeting-${String(props.noteId)}`;
  let polling = false;

  useInterval(() => {
    if (!props.active || polling) return;
    polling = true;
    void api.host
      .voiceState({ id: voiceSessionId() })
      .then((snap) => {
        voicePhase.set(snap.phase);
        voiceMuted.set(snap.muted);
        voiceSpeaking.set(snap.said.trim().length > 0 && snap.phase === "live");
      })
      .catch((err: unknown) => {
        reportIgnored("whiteboard-meeting-voice-state", err);
      })
      .finally(() => {
        polling = false;
      });
  }, 600);

  const viewportContext = computed(() =>
    buildMeetingViewportContext({
      noteId: String(props.noteId),
      title: props.title,
      selectedIds: props.selectedIds,
      selectedLabels: props.selectedLabels,
      viewport: props.viewport,
      peers: props.peers,
    }),
  );

  effect(() => {
    if (!props.active) return;
    props.onViewportContextSync?.(viewportContext());
  });

  const voiceBadge = computed(() => voiceBadgeMeta(voicePhase(), voiceMuted(), voiceSpeaking()));
  const visiblePeers = computed(() => props.peers.slice(0, 3));
  const selectionLabel = computed(() =>
    props.selectedIds.length > 0
      ? t("web.note.whiteboard.meeting.selectedCount", { n: props.selectedIds.length })
      : t("web.note.whiteboard.meeting.viewportSynced"),
  );

  const runWrapUp = () => {
    if (props.readOnly === true || act.busy()) return;
    void act.run(async () => {
      const res = await api.note.canvas.meetingWrapUp({
        id: props.noteId,
        createIssues: true,
      });
      const msg =
        res.createdIssues.length > 0
          ? t("web.note.whiteboard.meeting.wrapUpDoneWithIssues", { title: res.docTitle, n: res.createdIssues.length })
          : t("web.note.whiteboard.meeting.wrapUpDone", { title: res.docTitle });
      toast(msg, "info", {
        action: {
          label: t("web.note.whiteboard.meeting.openMinutes"),
          run: () => props.onOpenNote?.(res.docId),
        },
      });
      props.onWrappedUp?.(res);
    });
  };

  let toggleRef: ViewRef | undefined;
  let barRef: ViewRef | undefined;
  let selectionRef: ViewRef | undefined;
  let wrapUpRef: ViewRef | undefined;

  useVdpNode({
    testId: "wb-meeting-toggle",
    role: "button",
    text: () => t("web.note.whiteboard.meeting.toggle"),
    getRef: () => toggleRef,
    onPress: () => props.onToggle(),
  });
  useVdpNode({
    testId: "wb-meeting-bar",
    role: "region",
    getRef: () => barRef,
  });
  useVdpNode({
    testId: "wb-meeting-selection",
    role: "status",
    text: () => selectionLabel(),
    getRef: () => selectionRef,
  });
  useVdpNode({
    testId: "wb-meeting-wrap-up",
    role: "button",
    text: () => t("web.note.whiteboard.meeting.wrapUp"),
    getRef: () => wrapUpRef,
    onPress: () => runWrapUp(),
  });

  const peerAvatarSrc = (peer: PresenceBadgePeer) => {
    const dir = assetsDir();
    if (dir === undefined) return undefined;
    return roleAvatarUrl(dir, peer.avatar) ?? roleAvatarUrl(dir, defaultWorkerAvatar(peer.id, peer.name));
  };

  return (
    <If
      when={props.active}
      else={
        <View
          ref={(el) => {
            toggleRef = el;
          }}
          class="pointer-events-auto"
        >
          <Button size="compact" tone="plain" icon="call" testID="wb-meeting-toggle" disabled={props.readOnly === true} onPress={() => props.onToggle()}>
            {t("web.note.whiteboard.meeting.toggle")}
          </Button>
        </View>
      }
    >
      <View
        ref={(el) => {
          barRef = el;
        }}
        testID="wb-meeting-bar"
        class="pointer-events-auto flex-row items-center gap-2 rounded-full border border-line bg-elevated py-1 pr-1.5 pl-2.5 shadow-float"
      >
        <View testID="wb-meeting-voice-status" class={`h-6 flex-row items-center gap-1.5 rounded-full px-2 ${voiceBadge().bgClass}`}>
          <Dot tone={voiceBadge().dot} size={6} ring={false} />
          <Text class={`text-2xs font-semibold ${voiceBadge().textClass}`}>{voiceBadge().label}</Text>
        </View>

        <If when={props.peers.length > 0}>
          <View testID="wb-meeting-agents" class="flex-row items-center gap-1.5">
            <View class="flex-row items-center gap-0.5">
              <Each of={visiblePeers()} key={(p) => p.id}>
                {(peer) => (
                  <If
                    when={peerAvatarSrc(peer())}
                    else={
                      <View class="size-5 items-center justify-center rounded-full border border-line bg-side">
                        <Icon name="agents" size={11} tone="muted" />
                      </View>
                    }
                  >
                    {(src) => <Image src={src()} class="size-5 shrink-0 rounded-full border border-line bg-avatar-paper" />}
                  </If>
                )}
              </Each>
            </View>
            <Text class="text-2xs font-medium text-ink tabular-nums">{t("web.note.whiteboard.meeting.agentsCount", { n: props.peers.length })}</Text>
          </View>
        </If>

        <View class="h-3.5 w-px bg-line" />

        <View
          ref={(el) => {
            selectionRef = el;
          }}
          testID="wb-meeting-selection"
          class={`h-6 flex-row items-center gap-1 rounded-full px-2 ${props.selectedIds.length > 0 ? "bg-selected" : "bg-side"}`}
        >
          <Icon name="realtime" size={11} tone={props.selectedIds.length > 0 ? "accent" : "muted"} />
          <Text class={`text-2xs font-medium tabular-nums ${props.selectedIds.length > 0 ? "text-ink" : "text-muted"}`}>{selectionLabel()}</Text>
        </View>

        <View
          ref={(el) => {
            wrapUpRef = el;
          }}
        >
          <Button size="compact" tone="primary" icon="check" testID="wb-meeting-wrap-up" disabled={props.readOnly === true || act.busy()} onPress={runWrapUp}>
            {act.busy() ? t("web.note.whiteboard.meeting.wrappingUp") : t("web.note.whiteboard.meeting.wrapUp")}
          </Button>
        </View>

        <IconButton icon="close" size={14} label={t("web.note.whiteboard.meeting.exit")} testid="wb-meeting-exit" onClick={() => props.onToggle()} />
      </View>
    </If>
  );
}
