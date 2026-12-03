import { computed, effect, Image, signal, Text, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type {
  HostLiveVoicePhase,
  NoteCanvasApplyTemplateResult,
  NoteCanvasMeetingWrapUpResult,
  NoteId,
  ViewportRect,
  WhiteboardMeetingTemplateId,
  WhiteboardTemplateMode,
} from "@vibevalley/protocol";

import { roleAvatarUrl } from "../../design/art";
import { Button } from "../../design/Button";
import { defaultWorkerAvatar } from "../../design/domain/avatar";
import { useDesignHost } from "../../design/host";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Popover } from "../../design/Popover";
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

export interface MeetingTemplateItem {
  readonly id: WhiteboardMeetingTemplateId;
  readonly dot: "water" | "leaf" | "wheat" | "berry";
}

export const MEETING_TEMPLATES: readonly MeetingTemplateItem[] = [
  { id: "architecture", dot: "water" },
  { id: "kickoff", dot: "berry" },
  { id: "brainstorm", dot: "wheat" },
  { id: "retro", dot: "leaf" },
];

export function templateCopy(id: WhiteboardMeetingTemplateId): { readonly name: string; readonly desc: string } {
  switch (id) {
    case "architecture":
      return {
        name: t("web.note.whiteboard.meeting.templates.architecture.name"),
        desc: t("web.note.whiteboard.meeting.templates.architecture.desc"),
      };
    case "kickoff":
      return {
        name: t("web.note.whiteboard.meeting.templates.kickoff.name"),
        desc: t("web.note.whiteboard.meeting.templates.kickoff.desc"),
      };
    case "brainstorm":
      return {
        name: t("web.note.whiteboard.meeting.templates.brainstorm.name"),
        desc: t("web.note.whiteboard.meeting.templates.brainstorm.desc"),
      };
    case "retro":
      return {
        name: t("web.note.whiteboard.meeting.templates.retro.name"),
        desc: t("web.note.whiteboard.meeting.templates.retro.desc"),
      };
  }
}

export interface WhiteboardMeetingBarProps {
  readonly noteId: NoteId;
  readonly title: string;
  readonly active: boolean;
  readonly readOnly?: boolean | undefined;
  readonly elementCount?: number | undefined;
  readonly peers: readonly PresenceBadgePeer[];
  readonly selectedIds: readonly string[];
  readonly selectedLabels: readonly string[];
  readonly viewport?: ViewportRect | undefined;
  readonly onToggle: () => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onViewportContextSync?: ((ctx: MeetingViewportContext) => void) | undefined;
  readonly onWrappedUp?: ((result: NoteCanvasMeetingWrapUpResult) => void) | undefined;
  readonly onTemplateApplied?: ((result: NoteCanvasApplyTemplateResult) => void) | undefined;
}

export function WhiteboardMeetingBar(props: WhiteboardMeetingBarProps) {
  const designHost = useDesignHost();
  const assetsDir = designHost.useAssetsDir();
  const act = createAct();
  const voicePhase = signal<HostLiveVoicePhase>("idle");
  const voiceMuted = signal(false);
  const voiceSpeaking = signal(false);
  const templatesOpen = signal(false);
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

  const runTemplate = (template: WhiteboardMeetingTemplateId, mode: WhiteboardTemplateMode) => {
    if (props.readOnly === true || act.busy()) return;
    templatesOpen.set(false);
    void act.run(async () => {
      const res = await api.note.canvas.applyTemplate({
        id: props.noteId,
        template,
        mode,
      });
      const copy = templateCopy(template);
      const msg =
        mode === "organize"
          ? t("web.note.whiteboard.meeting.templates.organizedToast", { name: copy.name, n: res.movedIds.length })
          : t("web.note.whiteboard.meeting.templates.appliedToast", { name: copy.name, n: res.frameIds.length });
      toast(msg, "info");
      props.onTemplateApplied?.(res);
    });
  };

  const hasElements = () => (props.elementCount ?? 0) > 0;

  const renderTemplatePopover = () => (
    <Popover
      open={templatesOpen()}
      onOpenChange={(e) => templatesOpen.set(e.open)}
      layer="wb-meeting-templates"
      triggerTestId="wb-meeting-templates-trigger"
      placement="bottom"
      align="start"
      offset={6}
      popupClass="w-84 rounded-xl border border-line bg-elevated p-3 shadow-float"
      trigger={
        <Button
          size="compact"
          tone="plain"
          icon="catalog"
          testID="wb-meeting-templates-trigger"
          disabled={props.readOnly === true || act.busy()}
          onPress={() => templatesOpen.set(!templatesOpen())}
        >
          {t("web.note.whiteboard.meeting.templates.button")}
        </Button>
      }
    >
      <View
        ref={(el) => {
          templatesMenuRef = el;
        }}
        testID="wb-meeting-templates-menu"
        class="gap-2.5"
      >
        <View class="gap-0.5">
          <Text class="text-xs font-semibold text-ink">{t("web.note.whiteboard.meeting.templates.title")}</Text>
          <Text class="text-2xs text-muted">{t("web.note.whiteboard.meeting.templates.subtitle")}</Text>
        </View>
        <View class="gap-1.5">
          <Each of={MEETING_TEMPLATES} key={(item) => item.id}>
            {(item) => {
              const copy = () => templateCopy(item().id);
              return (
                <View testID={`wb-tpl-card-${item().id}`} class="gap-1.5 rounded-lg border border-line bg-page px-2.5 py-2">
                  <View class="flex-row items-center gap-1.5">
                    <Dot tone={item().dot} size={6} ring={false} />
                    <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{copy().name}</Text>
                  </View>
                  <Text class="text-2xs text-muted">{copy().desc}</Text>
                  <View class="flex-row items-center gap-1.5 pt-0.5">
                    <Button
                      size="compact"
                      tone="plain"
                      icon="add"
                      testID={`wb-tpl-apply-${item().id}`}
                      disabled={props.readOnly === true || act.busy()}
                      onPress={() => runTemplate(item().id, "apply")}
                    >
                      {t("web.note.whiteboard.meeting.templates.apply")}
                    </Button>
                    <Button
                      size="compact"
                      tone="primary"
                      icon="shuffle"
                      testID={`wb-tpl-organize-${item().id}`}
                      disabled={props.readOnly === true || act.busy() || !hasElements()}
                      onPress={() => runTemplate(item().id, "organize")}
                    >
                      {t("web.note.whiteboard.meeting.templates.organize")}
                    </Button>
                  </View>
                </View>
              );
            }}
          </Each>
        </View>
      </View>
    </Popover>
  );

  let toggleRef: ViewRef | undefined;
  let barRef: ViewRef | undefined;
  let selectionRef: ViewRef | undefined;
  let wrapUpRef: ViewRef | undefined;
  let templatesMenuRef: ViewRef | undefined;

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
  useVdpNode({
    testId: "wb-meeting-templates-menu",
    role: "dialog",
    getRef: () => templatesMenuRef,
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
        <View class="pointer-events-auto flex-row items-center gap-1.5">
          <View
            ref={(el) => {
              toggleRef = el;
            }}
          >
            <Button size="compact" tone="plain" icon="call" testID="wb-meeting-toggle" disabled={props.readOnly === true} onPress={() => props.onToggle()}>
              {t("web.note.whiteboard.meeting.toggle")}
            </Button>
          </View>
          {renderTemplatePopover()}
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

        {renderTemplatePopover()}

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
