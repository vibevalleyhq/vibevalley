import { computed, effect, keymap, Scroll, signal, Text, untracked, View, type InputRef } from "nsh";
import { Input, MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { ChatTelemetry } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { hasOpenModal } from "../../design/Dialog";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { layers } from "../../design/layerStack";
import { Menu } from "../../design/Menu";
import { motionClass, popupTransition } from "../../design/motion";
import { Popover } from "../../design/Popover";
import { labelWithKeys } from "../../design/shortcuts";
import { Dot } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import { bindReadlineKeys, inferCaretAfterEdit } from "../../infra/base/readline";
import type { DictateSlot } from "../../infra/dictation";
import {
  groupRuntimeModels,
  type ChatPhase,
  type ComposerFile,
  type RuntimeModelOption,
  type SessionPermissionMode,
  type SessionSlashCommand,
  type SessionSwarmState,
  type ThoughtLevel,
  type WorkspaceAgentOption,
  type WorkspaceRuntimeOption,
} from "../chatSession";
import { menuPopupClass, ShellIconButton } from "../chrome";
import { AttachmentThumbs } from "./AttachmentThumbs";
import { BranchChip, type ComposerBranch } from "./BranchChip";
import {
  applyHashReference,
  applyMention,
  classifyChatError,
  errorCategoryLabel,
  extractDraftParts,
  filterHashRefs,
  filterMentionFiles,
  hashQuery,
  mentionQuery,
  removeDraftPart,
  type HashRefItem,
  type MentionFileItem,
} from "./chatHelpers";
import { thoughtLabel, WorkingSpinner } from "./ChatPrimitives";
import { HashRefMenu } from "./HashRefMenu";
import { MentionMenu } from "./MentionMenu";
import { skillIconFor, type SlashAction, type SlashItem, slashItems, slashQuery } from "./slash";
import { SlashMenu } from "./SlashMenu";
import { TelemetryPopover } from "./TelemetryPopover";

/** The modes the composer offers; the others (`acceptEdits`, `readOnly`) are set elsewhere. */
type ChatMode = "bypass" | "ask" | "plan";

const CHAT_MODES: readonly ChatMode[] = ["ask", "bypass", "plan"];

const modeWords: Record<ChatMode, { label: () => string; hint: () => string; icon: IconName }> = {
  bypass: { label: () => t("web.shell.chat.modeBypass"), hint: () => t("web.shell.chat.modeBypassHint"), icon: "bolt" },
  ask: { label: () => t("web.shell.chat.modeAsk"), hint: () => t("web.shell.chat.modeAskHint"), icon: "lock" },
  plan: { label: () => t("web.shell.chat.modePlan"), hint: () => t("web.shell.chat.modePlanHint"), icon: "log" },
};

function chatModeOf(mode: SessionPermissionMode): ChatMode {
  switch (mode) {
    case "bypass":
      return "bypass";
    case "plan":
    case "readOnly":
      return "plan";
    case "ask":
    case "acceptEdits":
      return "ask";
  }
}

function nextChatMode(mode: SessionPermissionMode): ChatMode {
  const cur = chatModeOf(mode);
  const idx = CHAT_MODES.indexOf(cur);
  return CHAT_MODES[(idx + 1) % CHAT_MODES.length] ?? "ask";
}

function nextThoughtLevel(options: readonly ThoughtLevel[], current: ThoughtLevel | undefined): ThoughtLevel | undefined {
  if (options.length === 0) return undefined;
  const idx = current !== undefined ? options.indexOf(current) : -1;
  return options[(idx + 1) % options.length] ?? options[0];
}

function permissionModeLabel(mode: SessionPermissionMode): string {
  switch (mode) {
    case "acceptEdits":
      return t("web.shell.chat.modeAcceptEdits");
    case "readOnly":
      return t("web.shell.chat.modeReadOnly");
    default:
      return modeWords[chatModeOf(mode)].label();
  }
}

export function ChatComposer(props: {
  /** The mic control, when whoever mounts the pane provides one. */
  dictate?: DictateSlot | undefined;
  readonly errorText: string | undefined;
  readonly onClearError: () => void;
  readonly onRetryError?: (() => void) | undefined;
  readonly effectivePhase: ChatPhase;
  readonly sending?: boolean | undefined;
  readonly composerFocused: boolean;
  readonly focusSeq?: number | undefined;
  readonly onComposerFocusChange: (focused: boolean) => void;
  readonly attachedFiles: readonly ComposerFile[];
  readonly onRemoveAttachment: (path: string) => void;
  readonly onPickAttachment: () => void;
  /** Files pasted into the box (images are kept and sent along). */
  readonly onPasteFiles: (files: readonly File[]) => void;
  readonly draft: string;
  readonly onDraftChange: (value: string) => void;
  readonly canSend: boolean;
  readonly onSend: () => void;
  readonly onStop: () => void;
  readonly onRecallLastMessage?: (() => void) | undefined;
  readonly mentionFiles?: readonly MentionFileItem[] | undefined;
  readonly hashRefs?: readonly HashRefItem[] | undefined;
  readonly onHashOpen?: (() => void) | undefined;
  readonly sessionId: string;
  readonly runtime: string;
  readonly runtimes: readonly WorkspaceRuntimeOption[];
  readonly agents?: readonly WorkspaceAgentOption[] | undefined;
  readonly currentAgent?: WorkspaceAgentOption | undefined;
  readonly currentRuntime: WorkspaceRuntimeOption | undefined;
  readonly currentRuntimeLabel: string;
  readonly supportsSteer?: boolean | undefined;
  readonly model: string;
  readonly currentModels: readonly RuntimeModelOption[];
  readonly modelsLoading?: boolean | undefined;
  readonly modelTriggerLabel: string;
  readonly effortOptions: readonly ThoughtLevel[];
  readonly effectiveThoughtLevel: ThoughtLevel | undefined;
  readonly onSelectAgent?: ((nextAgentId: string) => void) | undefined;
  readonly onSelectRuntime: (nextRt: string) => void;
  readonly onSelectModel: (nextModel: string) => void;
  readonly onSelectEffort: (next: ThoughtLevel) => void;
  readonly onRefreshModels?: (() => void) | undefined;
  readonly swarm: SessionSwarmState | undefined;
  readonly swarmOpen: boolean;
  readonly onToggleSwarm: () => void;
  readonly telemetry: ChatTelemetry;
  readonly lastTurnDurationMs?: number | undefined;
  /** The branch and worktree the chat works in, shown at the bottom left. */
  readonly branch?: ComposerBranch | undefined;
  readonly telemetryOpen: boolean;
  readonly onTelemetryOpenChange: (open: boolean) => void;
  readonly permissionMode: SessionPermissionMode;
  readonly onSelectPermissionMode: (mode: SessionPermissionMode) => void;
  readonly commands: readonly SessionSlashCommand[];
  readonly onSlashAction: (action: SlashAction) => void;
}) {
  let inputRef: InputRef | undefined;
  let modelSearchRef: InputRef | undefined;
  const selection = signal({ start: 0, end: 0 });
  const placed = signal<{ start: number; end?: number } | undefined>(undefined);
  const place = (caret: number) => {
    selection.set({ start: caret, end: caret });
    placed.set({ start: caret });
  };
  const put = (next: string, caret: number) => {
    props.onDraftChange(next);
    place(caret);
  };
  const modelMenuOpen = signal(false);
  const modelSearch = signal("");
  effect(() => {
    if (!modelMenuOpen()) modelSearch.set("");
    else queueMicrotask(() => modelSearchRef?.focus());
  });
  // The slot is fixed for the pane's life; reading it once at mount is intended.
  const dictate = untracked(() => props.dictate)?.(
    () => props.draft,
    (next) => props.onDraftChange(next),
    "chat-dictate",
  );
  const chatMode = computed(() => chatModeOf(props.permissionMode));
  const slashText = computed(() => slashQuery(props.draft));
  const slashDismissed = signal(false);
  const slashOptions = computed((): readonly SlashItem[] => {
    const query = slashText();
    return query === undefined ? [] : slashItems(props.commands, query);
  });
  const slashOpen = computed(() => props.composerFocused && !slashDismissed() && slashText() !== undefined);
  const slashActive = signal(0);
  effect(() => {
    slashText();
    slashDismissed.set(false);
    slashActive.set(0);
  });

  const mentionText = computed(() => mentionQuery(props.draft));
  const mentionDismissed = signal(false);
  const mentionOptions = computed((): readonly MentionFileItem[] => {
    const query = mentionText();
    return query === undefined ? [] : filterMentionFiles(props.mentionFiles ?? [], query);
  });
  const mentionOpen = computed(() => props.composerFocused && !slashOpen() && !mentionDismissed() && mentionText() !== undefined);
  const mentionActive = signal(0);
  effect(() => {
    mentionText();
    mentionDismissed.set(false);
    mentionActive.set(0);
  });

  const hashText = computed(() => hashQuery(props.draft));
  const hashDismissed = signal(false);
  const hashOptions = computed((): readonly HashRefItem[] => {
    const query = hashText();
    return query === undefined ? [] : filterHashRefs(props.hashRefs ?? [], query);
  });
  const hashOpen = computed(() => props.composerFocused && !slashOpen() && !mentionOpen() && !hashDismissed() && hashText() !== undefined);
  const hashActive = signal(0);
  effect(() => {
    const q = hashText();
    hashDismissed.set(false);
    hashActive.set(0);
    if (q !== undefined) props.onHashOpen?.();
  });

  const pickSlash = (item: SlashItem) => {
    if (item.action === undefined) {
      const next = `/${item.name} `;
      put(next, next.length);
      return;
    }
    put("", 0);
    if (item.action === "model") modelMenuOpen.set(true);
    else props.onSlashAction(item.action);
  };
  const draftParts = computed(() => extractDraftParts(props.draft));
  const hasComposerParts = computed(() => props.attachedFiles.length > 0 || draftParts().length > 0);
  const pickMention = (item: MentionFileItem) => {
    const next = applyMention(
      untracked(() => props.draft),
      item.path,
    );
    put(next, next.length);
    queueMicrotask(() => inputRef?.focus());
  };
  const pickHash = (item: HashRefItem) => {
    const next = applyHashReference(
      untracked(() => props.draft),
      item.token,
    );
    put(next, next.length);
    queueMicrotask(() => inputRef?.focus());
  };
  const moveSlash = (step: number) => {
    const count = untracked(slashOptions).length;
    if (count === 0) return;
    slashActive.set((untracked(slashActive) + step + count) % count);
  };
  const moveMention = (step: number) => {
    const count = untracked(mentionOptions).length;
    if (count === 0) return;
    mentionActive.set((untracked(mentionActive) + step + count) % count);
  };
  const moveHash = (step: number) => {
    const count = untracked(hashOptions).length;
    if (count === 0) return;
    hashActive.set((untracked(hashActive) + step + count) % count);
  };
  effect(() => {
    if (!slashOpen()) return;
    return keymap.bind(
      {
        up: () => moveSlash(-1),
        down: () => moveSlash(1),
        "ctrl+p": () => moveSlash(-1),
        "ctrl+n": () => moveSlash(1),
        tab: () => {
          const item = untracked(slashOptions).at(untracked(slashActive));
          if (item !== undefined) pickSlash(item);
        },
        escape: () => slashDismissed.set(true),
      },
      { when: "always", overFocused: true },
    );
  });
  effect(() => {
    if (!mentionOpen()) return;
    return keymap.bind(
      {
        up: () => moveMention(-1),
        down: () => moveMention(1),
        "ctrl+p": () => moveMention(-1),
        "ctrl+n": () => moveMention(1),
        tab: () => {
          const item = untracked(mentionOptions).at(untracked(mentionActive));
          if (item !== undefined) pickMention(item);
        },
        escape: () => mentionDismissed.set(true),
      },
      { when: "always", overFocused: true },
    );
  });
  effect(() => {
    if (!hashOpen()) return;
    return keymap.bind(
      {
        up: () => moveHash(-1),
        down: () => moveHash(1),
        "ctrl+p": () => moveHash(-1),
        "ctrl+n": () => moveHash(1),
        tab: () => {
          const item = untracked(hashOptions).at(untracked(hashActive));
          if (item !== undefined) pickHash(item);
        },
        escape: () => hashDismissed.set(true),
      },
      { when: "always", overFocused: true },
    );
  });
  const isEmpty = computed(() => props.draft.length === 0);
  const hasBlockingLayer = computed(() => layers.entries().some((l) => l.kind !== "pane"));
  const canRecallUp = computed(
    () =>
      props.composerFocused &&
      isEmpty() &&
      !slashOpen() &&
      !mentionOpen() &&
      !hashOpen() &&
      !hasOpenModal() &&
      !hasBlockingLayer() &&
      props.onRecallLastMessage !== undefined,
  );
  effect(() => {
    if (!canRecallUp()) return;
    return keymap.bind("up", () => props.onRecallLastMessage?.(), { when: "always", overFocused: true });
  });
  const canEscStop = computed(
    () => props.effectivePhase === "working" && !slashOpen() && !mentionOpen() && !hashOpen() && !hasOpenModal() && layers.entries().length === 0,
  );
  effect(() => {
    if (!canEscStop()) return;
    return keymap.bind("escape", () => props.onStop(), { when: "always" });
  });
  const canCycleMode = computed(() => props.composerFocused && !slashOpen() && !mentionOpen() && !hashOpen() && !hasOpenModal() && !hasBlockingLayer());
  effect(() => {
    if (!canCycleMode()) return;
    return keymap.bind("shift+tab", () => props.onSelectPermissionMode(nextChatMode(untracked(() => props.permissionMode))), { when: "always" });
  });
  const canSubmitWithMod = computed(() => props.composerFocused && !hasOpenModal() && !hasBlockingLayer());
  effect(() => {
    if (!canSubmitWithMod()) return;
    return keymap.bind("mod+enter", () => submit(), { when: "always" });
  });
  const canToggleModelPicker = computed(() => modelMenuOpen() || (!hasOpenModal() && !hasBlockingLayer()));
  effect(() => {
    if (!canToggleModelPicker()) return;
    return keymap.bind(
      "mod+/",
      () => {
        const next = !untracked(modelMenuOpen);
        modelMenuOpen.set(next);
        if (!next) queueMicrotask(() => inputRef?.focus());
      },
      { when: "always", overFocused: true },
    );
  });
  const canCycleEffort = computed(() => props.effortOptions.length > 1 && !hasOpenModal() && !hasBlockingLayer());
  effect(() => {
    if (!canCycleEffort()) return;
    return keymap.bind(
      "mod+shift+e",
      () => {
        const next = nextThoughtLevel(
          untracked(() => props.effortOptions),
          untracked(() => props.effectiveThoughtLevel),
        );
        if (next !== undefined) props.onSelectEffort(next);
      },
      { when: "always" },
    );
  });
  const canAttachWithKey = computed(() => props.composerFocused && !hasOpenModal() && !hasBlockingLayer());
  effect(() => {
    if (!canAttachWithKey()) return;
    return keymap.bind("mod+u", () => props.onPickAttachment(), { when: "always" });
  });
  const canEditWithReadline = computed(() => props.composerFocused && !slashOpen() && !mentionOpen() && !hashOpen() && !hasOpenModal() && !hasBlockingLayer());
  bindReadlineKeys({
    enabled: canEditWithReadline,
    getText: () => props.draft,
    getSelection: () => selection(),
    setTextAndCaret: put,
    setCaret: place,
    onEmptyUp: props.onRecallLastMessage,
  });
  effect(() => {
    if (hasOpenModal() || hasBlockingLayer()) return;
    return keymap.bind("mod+l", () => inputRef?.focus(), { when: "always" });
  });
  const initialFocusSeq = untracked(() => props.focusSeq ?? 0);
  effect(() => {
    const seq = props.focusSeq ?? 0;
    if (seq > initialFocusSeq) {
      queueMicrotask(() => inputRef?.focus());
    }
  });
  /** Enter picks the highlighted command or file mention while a menu is open, else sends. */
  const submit = () => {
    if (untracked(slashOpen)) {
      const item = untracked(slashOptions).at(untracked(slashActive));
      if (item !== undefined) {
        pickSlash(item);
        return;
      }
    }
    if (untracked(mentionOpen)) {
      const item = untracked(mentionOptions).at(untracked(mentionActive));
      if (item !== undefined) {
        pickMention(item);
        return;
      }
    }
    if (untracked(hashOpen)) {
      const item = untracked(hashOptions).at(untracked(hashActive));
      if (item !== undefined) {
        pickHash(item);
        return;
      }
    }
    props.onSend();
  };
  const showStop = computed(() => (props.effectivePhase === "working" || props.sending === true) && !props.canSend);
  const sendTooltip = computed(() => {
    if (props.canSend) return props.effectivePhase === "working" ? t("web.shell.chat.steer") : t("web.shell.chat.send");
    return props.sending === true ? t("web.shell.chat.sendDisabledSending") : t("web.shell.chat.sendDisabledEmpty");
  });
  const composerMenuClass = `${menuPopupClass} ${motionClass("transition-opacity duration-120 ease-out")}`;

  return (
    <View class="relative shrink-0 gap-1.5 border-t border-line bg-page px-3 pt-2 pb-2.5">
      <If when={props.errorText}>
        {(err) => (
          <View testID="chat-error" class="flex-row items-center gap-1.5 rounded-md bg-bad-soft px-2.5 py-1">
            <Icon name="cross" size={12} tone="berry" />
            <View class="rounded-sm bg-page px-1.5 py-px">
              <Text class="text-2xs font-semibold text-berry">{errorCategoryLabel(classifyChatError(err()))}</Text>
            </View>
            <Text class="min-w-0 flex-1 text-xs text-berry">{err()}</Text>
            <If when={props.onRetryError !== undefined}>
              <Button size="compact" testID="chat-composer-error-retry" onPress={() => props.onRetryError?.()}>
                {t("web.shell.chat.retryMessage")}
              </Button>
            </If>
            <ShellIconButton compact icon="close" size={10} label={t("web.shell.palette.footer.close")} onPress={props.onClearError} />
          </View>
        )}
      </If>

      <If when={props.effectivePhase === "starting"}>
        <View testID="chat-starting-badge" class="flex-row items-center gap-1.5 px-1">
          <WorkingSpinner size={11} />
          <Text class="text-2xs font-medium text-water">{t("web.shell.chat.startingSession")}</Text>
        </View>
      </If>

      <View testID="chat-composer-card" class={`relative overflow-hidden rounded-xl border bg-page ${props.composerFocused ? "border-focus" : "border-line"}`}>
        <If when={slashOpen()}>
          <SlashMenu items={slashOptions()} active={slashActive()} onPick={pickSlash} />
        </If>
        <If when={mentionOpen()}>
          <MentionMenu items={mentionOptions()} active={mentionActive()} onPick={pickMention} />
        </If>
        <If when={hashOpen()}>
          <HashRefMenu items={hashOptions()} active={hashActive()} onPick={pickHash} />
        </If>

        <If when={hasComposerParts()}>
          <View testID="chat-composer-attachments" class="flex-row flex-wrap items-center gap-1.5 border-b border-line bg-side/40 px-2.5 py-1.5">
            <Each of={draftParts()} key={(p) => p.key}>
              {(part) => {
                const filePath = () => {
                  const p = part();
                  return p.kind === "file" ? p.path : undefined;
                };
                const pillStyle = () => {
                  const p = part();
                  switch (p.kind) {
                    case "skill":
                      return { box: "border-accent/40 bg-selected", text: "font-medium text-accent", icon: skillIconFor(p.label), tone: "accent" as const };
                    case "issue":
                      return { box: "border-line bg-warn-soft", text: "font-medium text-warn-ink", icon: "issues" as const, tone: "warn-ink" as const };
                    case "note":
                      return { box: "border-line bg-ok-soft", text: "font-medium text-ok-ink", icon: "notes" as const, tone: "ok-ink" as const };
                    case "file":
                      return {
                        box: "border-line bg-side",
                        text: "text-ink",
                        icon: p.isImage ? ("media" as const) : ("file" as const),
                        tone: "muted" as const,
                      };
                  }
                };
                return (
                  <View
                    testID={`chat-part-${part().kind}-${part().label}`}
                    tooltip={filePath() !== undefined ? <Bubble text={filePath() ?? ""} /> : undefined}
                    class={`h-6 max-w-48 flex-row items-center gap-1.5 rounded-md border pr-1 pl-2 ${pillStyle().box}`}
                  >
                    <Icon name={pillStyle().icon} size={12} tone={pillStyle().tone} />
                    <Text class={`min-w-0 shrink truncate font-mono text-2xs ${pillStyle().text}`}>{part().label}</Text>
                    <View
                      role="button"
                      testID={`chat-part-remove-${part().label}`}
                      accessibilityLabel={t("web.shell.chat.removeFile", { name: part().label })}
                      onPress={() => {
                        const next = removeDraftPart(props.draft, part().token);
                        put(next, Math.min(untracked(selection).start, next.length));
                      }}
                      class="size-4 shrink-0 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                    >
                      <Icon name="close" size={10} tone="muted" />
                    </View>
                  </View>
                );
              }}
            </Each>
            <Each of={props.attachedFiles} key={(f) => f.path}>
              {(file) => (
                <View
                  testID={`chat-attachment-${file().name}`}
                  tooltip={<Bubble text={file().path} />}
                  class="h-6 max-w-44 flex-row items-center gap-1.5 rounded-md border border-line bg-side pr-1 pl-2"
                >
                  <If
                    when={file().attachmentId}
                    else={
                      <View class="shrink-0">
                        <Icon name={file().mime.startsWith("image/") ? "media" : "file"} size={12} tone="muted" />
                      </View>
                    }
                  >
                    {(id) => <AttachmentThumbs ids={[id()]} size={18} />}
                  </If>
                  <Text class="min-w-0 shrink truncate font-mono text-2xs text-ink">{file().name}</Text>
                  <View
                    role="button"
                    testID={`chat-attachment-remove-${file().name}`}
                    accessibilityLabel={t("web.shell.chat.removeFile", { name: file().name })}
                    tooltip={<Bubble text={t("web.shell.chat.removeFile", { name: file().name })} />}
                    onPress={() => props.onRemoveAttachment(file().path)}
                    class="size-4 shrink-0 items-center justify-center rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <Icon name="close" size={10} tone="muted" />
                  </View>
                </View>
              )}
            </Each>
          </View>
        </If>

        <Input
          ref={(r) => (inputRef = r)}
          multiline
          submitBehavior="submit"
          pasteBehavior="insert"
          testID="chat-composer-input"
          accessibilityLabel={t("web.shell.chat.title")}
          placeholder={
            props.effectivePhase === "working"
              ? props.supportsSteer === false
                ? t("web.shell.chat.queuePlaceholder")
                : t("web.shell.chat.steerPlaceholder")
              : t("web.shell.chat.composerPlaceholder", { runtime: props.currentRuntimeLabel })
          }
          value={props.draft}
          selectedRange={placed()}
          onChange={(e) => {
            if (untracked(placed) !== undefined) placed.set(undefined);
            const caret = inferCaretAfterEdit(
              untracked(() => props.draft),
              e.value,
            );
            selection.set({ start: caret, end: caret });
            props.onDraftChange(e.value);
          }}
          onSelectionChange={(e) => {
            if (untracked(placed) !== undefined) placed.set(undefined);
            const cur = untracked(selection);
            if (cur.start !== e.start || cur.end !== e.end) {
              selection.set({ start: e.start, end: e.end });
            }
            dictate?.select(e);
          }}
          onSubmit={submit}
          onPaste={(e) => props.onPasteFiles(e.files ?? [])}
          onFocus={() => props.onComposerFocusChange(true)}
          onBlur={() => props.onComposerFocusChange(false)}
          class="max-h-52 min-h-12 w-full px-3 pt-2.5 pb-1 text-sm text-ink placeholder:text-faint"
        />

        <View class="h-9 flex-row items-center gap-1 px-2 pb-1.5">
          <View class="min-w-0 flex-1 flex-row items-center gap-1 overflow-hidden">
            <View
              role="button"
              testID="chat-attach-file"
              accessibilityLabel={t("web.shell.chat.attachFile")}
              tooltip={<Bubble text={labelWithKeys(t("web.shell.chat.attachFile"), ["mod", "U"])} />}
              onPress={props.onPickAttachment}
              class={`h-7 w-7 shrink-0 items-center justify-center rounded-md hover:bg-hover ${motionClass("transition-transform duration-120 ease-out")} active:scale-95 focus-visible:outline-2 focus-visible:outline-focus`}
            >
              <Icon name="attach" size={15} tone="muted" />
            </View>
            <Popover
              open={modelMenuOpen()}
              onOpenChange={(e) => modelMenuOpen.set(e.open)}
              placement="top"
              align="start"
              offset={6}
              popupClass={`rounded-lg border border-line bg-elevated p-0 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`}
              popupStartingClass={popupTransition("opacity-0 scale-95")}
              popupEndingClass={popupTransition("opacity-0 scale-95")}
              trigger={
                <View
                  role="button"
                  testID="chat-model-select"
                  accessibilityLabel={t("web.shell.chat.chooseModel")}
                  tooltip={<Bubble text={labelWithKeys(t("web.shell.chat.chooseModel"), ["mod", "/"])} />}
                  class="h-7 min-w-0 max-w-64 shrink flex-row items-center gap-1.5 overflow-hidden rounded-md px-2 hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Text class="min-w-0 shrink truncate text-xs font-medium text-muted">{props.modelTriggerLabel}</Text>
                  <If when={props.effortOptions.length > 0}>
                    <View
                      testID="chat-thought-level"
                      tooltip={
                        props.effortOptions.length > 1 ? <Bubble text={labelWithKeys(t("web.shell.chat.thoughtLevel"), ["mod", "shift", "E"])} /> : undefined
                      }
                      class="shrink-0 flex-row items-center gap-0.5 rounded bg-hover px-1 py-0.5"
                    >
                      <Icon name="idea" size={10} tone="faint" />
                      <Text class="text-2xs font-medium text-muted">{thoughtLabel(props.effectiveThoughtLevel ?? props.effortOptions[0] ?? "medium")}</Text>
                    </View>
                  </If>
                  <View class="shrink-0" style={{ transform: [{ rotate: "90deg" }] }}>
                    <Icon name="expand" size={9} tone="faint" />
                  </View>
                </View>
              }
            >
              {() => {
                const agentList = computed((): readonly WorkspaceAgentOption[] => {
                  if (props.agents && props.agents.length > 0) return props.agents;
                  return props.runtimes.map((rt) => ({
                    id: `runtime-${rt.id}`,
                    profileId: undefined,
                    name: rt.name,
                    runtime: rt.id,
                    runtimeName: rt.name,
                    model: rt.defaultModel,
                    effort: undefined,
                    isDefaultRuntime: true,
                    available: rt.available,
                  }));
                });
                const filteredModels = computed((): readonly RuntimeModelOption[] => {
                  const q = modelSearch().trim().toLowerCase();
                  if (q.length === 0) return props.currentModels;
                  return props.currentModels.filter((m) => m.label.toLowerCase().includes(q) || m.id.toLowerCase().includes(q));
                });
                const grouped = computed(() => groupRuntimeModels(filteredModels()));
                const showModelSearch = computed(() => props.currentModels.length > 4);
                const showAgentCol = computed(() => props.sessionId.length === 0 && agentList().length > 0);
                const pickAgent = (agent: WorkspaceAgentOption) => {
                  if (!agent.available) return;
                  if (props.onSelectAgent) props.onSelectAgent(agent.id);
                  else props.onSelectRuntime(agent.runtime);
                };
                return (
                  <View testID="chat-model-popover" class="flex-row">
                    <If when={showAgentCol()}>
                      <View class="w-44 shrink-0 border-r border-line p-1.5">
                        <Text class="px-2 pt-0.5 pb-1 text-2xs font-semibold text-faint">{t("web.shell.chat.agent")}</Text>
                        <Scroll class="max-h-64" contentClass="gap-0.5">
                          <Each of={agentList()} key={(a) => a.id}>
                            {(a) => {
                              const active = computed(() =>
                                props.currentAgent !== undefined ? props.currentAgent.id === a().id : props.runtime === a().runtime,
                              );
                              return (
                                <View
                                  role="button"
                                  testID={`chat-agent-option-${a().id}`}
                                  accessibilityState={{ selected: active() }}
                                  disabled={!a().available}
                                  onPress={() => pickAgent(a())}
                                  class={`flex-row items-center justify-between gap-1.5 rounded-md px-2 py-1.5 focus-visible:outline-2 focus-visible:outline-focus ${
                                    !a().available ? "opacity-45" : active() ? "bg-selected" : "hover:bg-hover"
                                  }`}
                                >
                                  <View class="min-w-0 flex-1">
                                    <Text class="truncate text-xs text-ink">{a().name}</Text>
                                    <If when={!a().available}>
                                      <Text class="truncate text-2xs text-faint">{t("web.shell.chat.notInstalled")}</Text>
                                    </If>
                                    <If when={a().available && !a().isDefaultRuntime}>
                                      <Text class="truncate text-2xs text-faint">{a().runtimeName}</Text>
                                    </If>
                                  </View>
                                  <If when={active()}>
                                    <Icon name="check" size={12} tone="accent" />
                                  </If>
                                </View>
                              );
                            }}
                          </Each>
                        </Scroll>
                      </View>
                    </If>

                    <View class="w-56 shrink-0 p-1.5">
                      <If when={showModelSearch()}>
                        <View class="mb-1.5 flex-row items-center gap-1.5 rounded-md border border-line bg-page px-2 py-1">
                          <Icon name="search" size={12} tone="faint" />
                          <Input
                            ref={(r) => (modelSearchRef = r)}
                            testID="chat-model-search"
                            accessibilityLabel={t("web.shell.chat.searchModels")}
                            placeholder={t("web.shell.chat.searchModels")}
                            value={modelSearch()}
                            onChange={(e) => modelSearch.set(e.value)}
                            onSubmit={() => {
                              const first = grouped().direct[0] ?? grouped().orchestrators[0]?.model;
                              if (first === undefined) return;
                              props.onSelectModel(first.id);
                              if (first.effortLevels.length === 0) modelMenuOpen.set(false);
                            }}
                            class="min-w-0 flex-1 text-xs text-ink placeholder:text-faint"
                          />
                        </View>
                      </If>
                      <If when={grouped().direct.length === 0 && grouped().orchestrators.length === 0}>
                        <View testID="chat-models-empty" class="gap-2 px-2 py-3">
                          <Text class="text-xs text-muted">
                            {modelSearch().trim().length > 0
                              ? t("web.runtime.library.noMatch")
                              : props.modelsLoading === true
                                ? t("web.shell.chat.loadingModels")
                                : t("web.shell.chat.noModels")}
                          </Text>
                          <If
                            when={
                              modelSearch().trim().length === 0 &&
                              props.modelsLoading !== true &&
                              props.currentRuntime?.available === true &&
                              props.onRefreshModels !== undefined
                            }
                          >
                            <Button size="compact" tone="quiet" testID="chat-models-refresh" onPress={() => props.onRefreshModels?.()}>
                              {t("web.shell.chat.refreshModels")}
                            </Button>
                          </If>
                        </View>
                      </If>
                      <Scroll class="max-h-64" contentClass="gap-0.5">
                        <If when={grouped().direct.length > 0}>
                          <Text class="px-2 pt-0.5 pb-1 text-2xs font-semibold text-faint">{t("web.shell.chat.model")}</Text>
                          <Each of={grouped().direct} key={(m) => m.id}>
                            {(m) => {
                              const active = computed(() => props.model === m().id);
                              return (
                                <View
                                  role="button"
                                  testID={`chat-model-option-${m().id}`}
                                  accessibilityState={{ selected: active() }}
                                  onPress={() => {
                                    props.onSelectModel(m().id);
                                    if (m().effortLevels.length === 0) modelMenuOpen.set(false);
                                  }}
                                  class={`flex-row items-center justify-between gap-2 rounded-md px-2 py-1.5 focus-visible:outline-2 focus-visible:outline-focus ${active() ? "bg-selected" : "hover:bg-hover"}`}
                                >
                                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{m().label}</Text>
                                  <If when={active()}>
                                    <Icon name="check" size={12} tone="accent" />
                                  </If>
                                </View>
                              );
                            }}
                          </Each>
                        </If>

                        <If when={grouped().orchestrators.length > 0}>
                          <If when={grouped().direct.length > 0}>
                            <View class="my-1 h-px bg-line" />
                          </If>
                          <Text class="px-2 pt-0.5 pb-1 text-2xs font-semibold text-faint">{t("web.shell.chat.orchestrator")}</Text>
                          <Each of={grouped().orchestrators} key={(item) => item.model.id}>
                            {(item) => {
                              const active = computed(() => props.model === item().model.id);
                              return (
                                <View
                                  role="button"
                                  testID={`chat-model-option-${item().model.id}`}
                                  accessibilityState={{ selected: active() }}
                                  onPress={() => {
                                    props.onSelectModel(item().model.id);
                                    if (item().model.effortLevels.length === 0) modelMenuOpen.set(false);
                                  }}
                                  class={`flex-row items-center justify-between gap-2 rounded-md px-2 py-1.5 focus-visible:outline-2 focus-visible:outline-focus ${active() ? "bg-selected" : "hover:bg-hover"}`}
                                >
                                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{item().variantLabel}</Text>
                                  <If when={active()}>
                                    <Icon name="check" size={12} tone="accent" />
                                  </If>
                                </View>
                              );
                            }}
                          </Each>
                        </If>
                      </Scroll>

                      <If when={props.effortOptions.length > 0}>
                        <View class="mt-1.5 border-t border-line pt-1.5">
                          <Text class="px-2 pb-1 text-2xs font-semibold text-faint">{t("web.shell.chat.thoughtLevel")}</Text>
                          <View class="flex-row flex-wrap gap-1 px-1">
                            <Each of={props.effortOptions} key={(lvl) => lvl}>
                              {(lvl) => {
                                const active = computed(() => props.effectiveThoughtLevel === lvl());
                                return (
                                  <View
                                    role="button"
                                    testID={`chat-thought-level-${lvl()}`}
                                    accessibilityState={{ selected: active() }}
                                    onPress={() => {
                                      props.onSelectEffort(lvl());
                                      modelMenuOpen.set(false);
                                    }}
                                    class={`flex-1 items-center justify-center rounded-md px-2 py-1 focus-visible:outline-2 focus-visible:outline-focus ${active() ? "bg-selected" : "bg-side hover:bg-hover"}`}
                                  >
                                    <Text class={`text-2xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{thoughtLabel(lvl())}</Text>
                                  </View>
                                );
                              }}
                            </Each>
                          </View>
                        </View>
                      </If>
                    </View>
                  </View>
                );
              }}
            </Popover>

            <Menu
              placement="top"
              align="start"
              offset={6}
              popupClass={composerMenuClass}
              popupStartingClass={popupTransition("opacity-0 scale-95")}
              popupEndingClass={popupTransition("opacity-0 scale-95")}
              trigger={
                <View
                  testID="chat-permission-mode"
                  accessibilityLabel={t("web.shell.chat.permissionMode")}
                  tooltip={<Bubble text={`${modeWords[chatMode()].hint()} · ${t("web.shell.chat.modeCycleHint")}`} />}
                  class="h-7 shrink-0 flex-row items-center gap-1 rounded-md px-2 hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Icon name={modeWords[chatMode()].icon} size={12} tone="faint" />
                  <Text class="text-xs font-medium text-muted">{permissionModeLabel(props.permissionMode)}</Text>
                  <View class="shrink-0" style={{ transform: [{ rotate: "90deg" }] }}>
                    <Icon name="expand" size={9} tone="faint" />
                  </View>
                </View>
              }
            >
              <Each of={CHAT_MODES} key={(mode) => mode}>
                {(mode) => (
                  <MenuItem
                    testID={`chat-permission-mode-${mode()}`}
                    onSelect={() => props.onSelectPermissionMode(mode())}
                    class="flex-row items-start gap-2 rounded-md px-2 py-1.5 hover:bg-hover focus:bg-hover"
                  >
                    <View class="min-w-0 flex-1 gap-0.5">
                      <Text class="text-xs text-ink">{modeWords[mode()].label()}</Text>
                      <Text class="text-2xs text-muted">{modeWords[mode()].hint()}</Text>
                    </View>
                    <If when={chatMode() === mode()}>
                      <Icon name="check" size={12} tone="accent" />
                    </If>
                  </MenuItem>
                )}
              </Each>
            </Menu>
          </View>

          <View class="shrink-0 flex-row items-center gap-1">
            <If when={props.swarm}>
              {(sw) => (
                <View
                  role="button"
                  testID="chat-swarm-pill"
                  accessibilityLabel={props.swarmOpen ? t("web.shell.swarm.closeDrawer") : t("web.shell.swarm.openDrawer")}
                  accessibilityState={{ expanded: props.swarmOpen }}
                  tooltip={<Bubble text={sw().title ?? t("web.shell.swarm.openDrawer")} />}
                  onPress={props.onToggleSwarm}
                  class={`h-6 shrink-0 flex-row items-center gap-1 rounded-md border border-line px-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${
                    props.swarmOpen ? "bg-selected" : "bg-side"
                  }`}
                >
                  <Dot tone={sw().workingCount > 0 ? "leaf" : "idle"} size={6} ring={false} />
                  <Text class="text-2xs font-medium text-ink tabular-nums">
                    {t("web.shell.swarm.pill", { working: sw().workingCount, active: sw().activeCount })}
                  </Text>
                </View>
              )}
            </If>

            {dictate?.control()}

            <If
              when={showStop()}
              else={
                <View
                  role="button"
                  testID="chat-send"
                  accessibilityLabel={sendTooltip()}
                  tooltip={<Bubble text={props.canSend ? labelWithKeys(sendTooltip(), ["enter"]) : sendTooltip()} />}
                  disabled={!props.canSend}
                  onPress={props.onSend}
                  class={`h-7 w-7 shrink-0 items-center justify-center rounded-md border ${
                    props.canSend
                      ? `border-accent bg-accent hover:bg-accent-hover ${motionClass("transition-transform duration-120 ease-out")} active:scale-95`
                      : "border-transparent bg-hover opacity-50"
                  } focus-visible:outline-2 focus-visible:outline-focus`}
                >
                  <Icon name="send" size={14} tone={props.canSend ? "page" : "muted"} />
                </View>
              }
            >
              <View
                role="button"
                testID="chat-stop"
                accessibilityLabel={t("web.shell.chat.stop")}
                tooltip={<Bubble text={labelWithKeys(t("web.shell.chat.stop"), ["esc"])} />}
                onPress={props.onStop}
                class={`h-7 w-7 shrink-0 items-center justify-center rounded-md border border-berry bg-berry hover:opacity-90 ${motionClass("transition-transform duration-120 ease-out")} active:scale-95 focus-visible:outline-2 focus-visible:outline-focus`}
              >
                <Icon name="stop" size={12} tone="page" />
              </View>
            </If>
          </View>
        </View>
      </View>

      <View testID="chat-composer-footer" class="flex-row items-center justify-between gap-2 overflow-hidden px-1">
        <View class="min-w-0 flex-1 flex-row items-center gap-1 overflow-hidden">
          <If when={props.branch}>{(b) => <BranchChip branch={b()} />}</If>
        </View>
        <View class="min-w-0 shrink flex-row items-center gap-1.5">
          <If when={props.effectivePhase !== "working"}>
            <Text testID="chat-composer-hints" class="min-w-0 shrink truncate text-right text-2xs text-faint">
              {t("web.shell.chat.composerHints")}
            </Text>
          </If>
          <TelemetryPopover
            telemetry={props.telemetry}
            currentRuntime={props.currentRuntime}
            lastTurnDurationMs={props.lastTurnDurationMs}
            open={props.telemetryOpen}
            onOpenChange={props.onTelemetryOpenChange}
          />
        </View>
      </View>
    </View>
  );
}
