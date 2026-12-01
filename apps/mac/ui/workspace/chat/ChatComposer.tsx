import { computed, effect, keymap, signal, Text, untracked, View, type InputRef } from "nsh";
import { Input, MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { ChatTelemetry, TodoChecklist } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { Menu } from "../../design/Menu";
import { motionClass, popupTransition } from "../../design/motion";
import { Dot } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import type { DictateSlot } from "../../infra/dictation";
import type {
  ChatPhase,
  ComposerFile,
  RuntimeModelOption,
  SessionPermissionMode,
  SessionSlashCommand,
  SessionSwarmState,
  ThoughtLevel,
  WorkspaceRuntimeOption,
} from "../chatSession";
import { menuPopupClass, menuSeparatorClass, ShellIconButton } from "../chrome";
import { thoughtLabel, TodoProgressPanel } from "./ActivityWidgets";
import { AttachmentThumbs } from "./AttachmentThumbs";
import { BranchChip, type ComposerBranch } from "./BranchChip";
import { applyMention, classifyChatError, errorCategoryLabel, filterMentionFiles, mentionQuery, type MentionFileItem } from "./chatHelpers";
import { MentionMenu } from "./MentionMenu";
import { type SlashAction, type SlashItem, slashItems, slashQuery } from "./slash";
import { SlashMenu } from "./SlashMenu";
import { TelemetryPopover } from "./TelemetryPopover";

/** The modes the composer offers; the others (`acceptEdits`, `readOnly`) are set elsewhere. */
type ChatMode = "bypass" | "ask" | "plan";

const CHAT_MODES: readonly ChatMode[] = ["bypass", "ask", "plan"];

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

export function ChatComposer(props: {
  /** The mic control, when whoever mounts the pane provides one. */
  dictate?: DictateSlot | undefined;
  readonly errorText: string | undefined;
  readonly onClearError: () => void;
  readonly onRetryError?: (() => void) | undefined;
  readonly latestTodos: TodoChecklist | undefined;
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
  readonly sessionId: string;
  readonly runtime: string;
  readonly runtimes: readonly WorkspaceRuntimeOption[];
  readonly currentRuntime: WorkspaceRuntimeOption | undefined;
  readonly currentRuntimeLabel: string;
  readonly model: string;
  readonly currentModels: readonly RuntimeModelOption[];
  readonly modelTriggerLabel: string;
  readonly effortOptions: readonly ThoughtLevel[];
  readonly effectiveThoughtLevel: ThoughtLevel | undefined;
  readonly onSelectRuntime: (nextRt: string) => void;
  readonly onSelectModel: (nextModel: string) => void;
  readonly onSelectEffort: (next: ThoughtLevel) => void;
  readonly swarm: SessionSwarmState | undefined;
  readonly swarmOpen: boolean;
  readonly onToggleSwarm: () => void;
  readonly telemetry: ChatTelemetry;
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
  const modelMenuOpen = signal(false);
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

  const pickSlash = (item: SlashItem) => {
    if (item.action === undefined) {
      props.onDraftChange(`/${item.name} `);
      return;
    }
    props.onDraftChange("");
    if (item.action === "model") modelMenuOpen.set(true);
    else props.onSlashAction(item.action);
  };
  const pickMention = (item: MentionFileItem) => {
    props.onDraftChange(
      applyMention(
        untracked(() => props.draft),
        item.path,
      ),
    );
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
  effect(() => {
    if (!slashOpen()) return;
    return keymap.bind(
      {
        up: () => moveSlash(-1),
        down: () => moveSlash(1),
        tab: () => {
          const item = untracked(slashOptions).at(untracked(slashActive));
          if (item !== undefined) pickSlash(item);
        },
        escape: () => slashDismissed.set(true),
      },
      { when: "always" },
    );
  });
  effect(() => {
    if (!mentionOpen()) return;
    return keymap.bind(
      {
        up: () => moveMention(-1),
        down: () => moveMention(1),
        tab: () => {
          const item = untracked(mentionOptions).at(untracked(mentionActive));
          if (item !== undefined) pickMention(item);
        },
        escape: () => mentionDismissed.set(true),
      },
      { when: "always" },
    );
  });
  const isEmpty = computed(() => props.draft.length === 0);
  const canRecallUp = computed(() => props.composerFocused && isEmpty() && !slashOpen() && !mentionOpen() && props.onRecallLastMessage !== undefined);
  effect(() => {
    if (!canRecallUp()) return;
    return keymap.bind("up", () => props.onRecallLastMessage?.(), { when: "always" });
  });
  const canEscStop = computed(() => props.effectivePhase === "working" && !slashOpen() && !mentionOpen());
  effect(() => {
    if (!canEscStop()) return;
    return keymap.bind("escape", () => props.onStop(), { when: "always" });
  });
  effect(() => keymap.bind("cmd+l", () => inputRef?.focus(), { when: "always" }));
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
    props.onSend();
  };
  const sendTooltip = computed(() => {
    if (props.canSend) return props.effectivePhase === "working" ? t("web.shell.chat.steer") : t("web.shell.chat.send");
    return props.sending === true ? t("web.shell.chat.sendDisabledSending") : t("web.shell.chat.sendDisabledEmpty");
  });
  const runtimeOptions = computed((): readonly { value: string; label: string; disabled?: boolean }[] =>
    props.runtimes.map((r) => ({ value: r.id, label: r.name, disabled: !r.available })),
  );
  const modelOptions = computed(() => props.currentModels.map((m) => ({ value: m.id, label: m.label })));
  const composerMenuClass = `${menuPopupClass} ${motionClass("transition-opacity duration-120 ease-out")}`;
  const composerMenuItemClass = "h-7 flex-row items-center justify-between gap-2 rounded-md px-2 hover:bg-hover focus:bg-hover";

  return (
    <View class="shrink-0 gap-1.5 border-t border-line bg-page px-3 pt-2 pb-2.5">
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
          <Dot tone="water" size={6} ring={false} />
          <Text class="text-2xs font-medium text-water">{t("web.shell.chat.startingSession")}</Text>
        </View>
      </If>

      <If when={props.latestTodos}>{(todo) => <TodoProgressPanel checklist={todo()} working={props.effectivePhase === "working"} />}</If>

      <View testID="chat-composer-card" class={`rounded-xl border bg-page ${props.composerFocused ? "border-focus" : "border-line"}`}>
        <If when={slashOpen()}>
          <SlashMenu items={slashOptions()} active={slashActive()} onPick={pickSlash} />
        </If>
        <If when={mentionOpen()}>
          <MentionMenu items={mentionOptions()} active={mentionActive()} onPick={pickMention} />
        </If>
        <If when={props.attachedFiles.length > 0}>
          <View testID="chat-composer-attachments" class="flex-row flex-wrap items-center gap-1.5 border-b border-line px-3 pt-2.5 pb-2">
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
              ? t("web.shell.chat.steerPlaceholder")
              : t("web.shell.chat.composerPlaceholder", { runtime: props.currentRuntimeLabel })
          }
          value={props.draft}
          onChange={(e) => props.onDraftChange(e.value)}
          onSelectionChange={dictate?.select}
          onSubmit={submit}
          onPaste={(e) => props.onPasteFiles(e.files ?? [])}
          onFocus={() => props.onComposerFocusChange(true)}
          onBlur={() => props.onComposerFocusChange(false)}
          class="max-h-36 min-h-12 w-full px-3 pt-2.5 pb-1 text-sm text-ink placeholder:text-faint"
        />

        <View class="h-9 flex-row items-center gap-1 px-2 pb-1.5">
          <View class="min-w-0 flex-1 flex-row items-center gap-1 overflow-hidden">
            <View
              role="button"
              testID="chat-attach-file"
              accessibilityLabel={t("web.shell.chat.attachFile")}
              tooltip={<Bubble text={t("web.shell.chat.attachFile")} />}
              onPress={props.onPickAttachment}
              class={`h-7 w-7 shrink-0 items-center justify-center rounded-md hover:bg-hover ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px focus-visible:outline-2 focus-visible:outline-focus`}
            >
              <Icon name="attach" size={15} tone="muted" />
            </View>
            <Menu
              open={modelMenuOpen()}
              onOpenChange={(e) => modelMenuOpen.set(e.open)}
              placement="top"
              align="start"
              offset={6}
              popupClass={composerMenuClass}
              popupStartingClass={popupTransition("opacity-0")}
              popupEndingClass={popupTransition("opacity-0")}
              trigger={
                <View
                  testID="chat-model-select"
                  accessibilityLabel={t("web.shell.chat.chooseModel")}
                  tooltip={<Bubble text={t("web.shell.chat.chooseModel")} />}
                  class="h-7 min-w-0 max-w-44 shrink flex-row items-center gap-1 overflow-hidden rounded-md px-2 hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Text class="min-w-0 shrink truncate text-xs font-medium text-muted">{props.modelTriggerLabel}</Text>
                  <View class="shrink-0" style={{ transform: [{ rotate: "90deg" }] }}>
                    <Icon name="expand" size={9} tone="faint" />
                  </View>
                </View>
              }
            >
              <If when={props.sessionId.length === 0}>
                <Text class="px-2 pt-1 pb-0.5 text-2xs font-semibold text-faint">{t("web.shell.chat.runtime")}</Text>
                <Each of={runtimeOptions()} key={(opt) => opt.value}>
                  {(opt) => (
                    <MenuItem
                      testID={`chat-runtime-option-${opt().value}`}
                      disabled={opt().disabled === true}
                      onSelect={() => props.onSelectRuntime(opt().value)}
                      class={composerMenuItemClass}
                    >
                      <Text class="min-w-0 flex-1 truncate text-xs text-ink">{opt().label}</Text>
                      <If when={props.runtime === opt().value}>
                        <Icon name="check" size={12} tone="accent" />
                      </If>
                    </MenuItem>
                  )}
                </Each>
              </If>
              <If when={modelOptions().length > 0}>
                <If when={props.sessionId.length === 0}>
                  <MenuSeparator class={menuSeparatorClass} />
                </If>
                <Text class="px-2 pt-1 pb-0.5 text-2xs font-semibold text-faint">{t("web.shell.chat.model")}</Text>
                <Each of={modelOptions()} key={(opt) => opt.value}>
                  {(opt) => (
                    <MenuItem testID={`chat-model-option-${opt().value}`} onSelect={() => props.onSelectModel(opt().value)} class={composerMenuItemClass}>
                      <Text class="min-w-0 flex-1 truncate text-xs text-ink">{opt().label}</Text>
                      <If when={props.model === opt().value}>
                        <Icon name="check" size={12} tone="accent" />
                      </If>
                    </MenuItem>
                  )}
                </Each>
              </If>
            </Menu>

            <If when={props.effortOptions.length > 0}>
              <Menu
                placement="top"
                align="start"
                offset={6}
                popupClass={composerMenuClass}
                popupStartingClass={popupTransition("opacity-0")}
                popupEndingClass={popupTransition("opacity-0")}
                trigger={
                  <View
                    testID="chat-thought-level"
                    accessibilityLabel={t("web.shell.chat.thoughtLevel")}
                    tooltip={<Bubble text={t("web.shell.chat.thoughtLevel")} />}
                    class="h-7 shrink-0 flex-row items-center gap-1 rounded-md px-2 hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <Icon name="idea" size={12} tone="faint" />
                    <Text class="text-xs font-medium text-muted">{thoughtLabel(props.effectiveThoughtLevel ?? props.effortOptions[0] ?? "medium")}</Text>
                    <View class="shrink-0" style={{ transform: [{ rotate: "90deg" }] }}>
                      <Icon name="expand" size={9} tone="faint" />
                    </View>
                  </View>
                }
              >
                <Each of={props.effortOptions} key={(lvl) => lvl}>
                  {(lvl) => (
                    <MenuItem testID={`chat-thought-level-${lvl()}`} onSelect={() => props.onSelectEffort(lvl())} class={composerMenuItemClass}>
                      <Text class="text-xs text-ink">{thoughtLabel(lvl())}</Text>
                      <If when={props.effectiveThoughtLevel === lvl()}>
                        <Icon name="check" size={12} tone="accent" />
                      </If>
                    </MenuItem>
                  )}
                </Each>
              </Menu>
            </If>

            <Menu
              placement="top"
              align="start"
              offset={6}
              popupClass={composerMenuClass}
              popupStartingClass={popupTransition("opacity-0")}
              popupEndingClass={popupTransition("opacity-0")}
              trigger={
                <View
                  testID="chat-permission-mode"
                  accessibilityLabel={t("web.shell.chat.permissionMode")}
                  tooltip={<Bubble text={modeWords[chatMode()].hint()} />}
                  class="h-7 shrink-0 flex-row items-center gap-1 rounded-md px-2 hover:bg-hover aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus"
                >
                  <Icon name={modeWords[chatMode()].icon} size={12} tone="faint" />
                  <Text class="text-xs font-medium text-muted">{modeWords[chatMode()].label()}</Text>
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

            <If when={props.effectivePhase === "working"}>
              <View
                role="button"
                testID="chat-stop"
                accessibilityLabel={t("web.shell.chat.stop")}
                tooltip={<Bubble text={t("web.shell.chat.stop")} />}
                onPress={props.onStop}
                class={`h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line hover:bg-bad-soft ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px focus-visible:outline-2 focus-visible:outline-focus`}
              >
                <Icon name="stop" size={14} tone="berry" />
              </View>
            </If>

            <View
              role="button"
              testID="chat-send"
              accessibilityLabel={sendTooltip()}
              tooltip={<Bubble text={sendTooltip()} />}
              disabled={!props.canSend}
              onPress={props.onSend}
              class={`h-7 w-7 shrink-0 items-center justify-center rounded-md border ${
                props.canSend
                  ? `border-accent bg-accent hover:bg-accent-hover ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px`
                  : "border-transparent bg-hover opacity-50"
              } focus-visible:outline-2 focus-visible:outline-focus`}
            >
              <Icon name="send" size={14} tone={props.canSend ? "page" : "muted"} />
            </View>
          </View>
        </View>
      </View>

      <View testID="chat-composer-footer" class="flex-row items-center gap-2 px-1">
        <View class="min-w-0 flex-1 flex-row items-center gap-1">
          <TelemetryPopover
            telemetry={props.telemetry}
            currentRuntime={props.currentRuntime}
            open={props.telemetryOpen}
            onOpenChange={props.onTelemetryOpenChange}
          />
          <If when={props.branch}>{(b) => <BranchChip branch={b()} />}</If>
        </View>
        <Text testID="chat-composer-hints" class="min-w-0 shrink truncate text-right text-2xs text-faint">
          {props.effectivePhase === "working" ? t("web.shell.chat.steerHints") : t("web.shell.chat.composerHints")}
        </Text>
      </View>
    </View>
  );
}
