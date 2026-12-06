import { Clipboard, computed, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { SessionInteractionRequest, SessionPermissionDecision, SessionPermissionRequest } from "@vibevalley/protocol";

import { FieldInput, PillButton, SectionCard, StatusTag, useTimeout } from "../design/ui";
import { hapticImpact } from "../infra/session";

/** Keyed draft map signal with an equality-guarded setter. */
export function createDraftMap() {
  const drafts = signal<Readonly<Record<string, string>>>({});
  const setDraft = (key: string, value: string) => {
    if ((untracked(drafts)[key] ?? "") === value) return;
    drafts.update((prev) => ({ ...prev, [key]: value }));
  };
  return { drafts, setDraft };
}

/** Shared approval card for pending session permission requests (used by InboxTab & SessionsTab). */
export function PermissionRequestCard(props: {
  readonly testIDPrefix: "inbox" | "session";
  readonly title: string;
  readonly titleClass?: string | undefined;
  readonly request: SessionPermissionRequest;
  readonly showInput?: boolean | undefined;
  readonly busy: boolean;
  readonly onRespond: (decision: SessionPermissionDecision) => void;
}) {
  return (
    <SectionCard testID={`${props.testIDPrefix}-permission-${props.request.requestId}`} class={props.testIDPrefix === "inbox" ? "gap-3" : "gap-2.5"}>
      <View class="flex-row items-center justify-between gap-2">
        <Text class={props.titleClass ?? "min-w-0 flex-1 truncate text-sm font-semibold text-ink"}>{props.title}</Text>
        <StatusTag label={props.request.tool} tone="wait" icon="lock" />
      </View>
      <Text class="text-sm text-ink">{props.request.summary}</Text>
      <If when={props.showInput === true ? props.request.input : undefined}>
        {(inputText) => (
          <View testID={`${props.testIDPrefix}-permission-input-${props.request.requestId}`} class="rounded-md bg-code-bg px-2.5 py-2">
            <Text class="font-mono text-xs text-code-ink">{inputText()}</Text>
          </View>
        )}
      </If>
      <If when={props.request.plan}>
        {(planText) => (
          <View testID={`${props.testIDPrefix}-permission-plan-${props.request.requestId}`} class="rounded-md border border-line bg-side px-2.5 py-2">
            <Text class="text-xs leading-relaxed text-ink">{planText()}</Text>
          </View>
        )}
      </If>
      <View class="flex-row flex-wrap items-center gap-2">
        <PillButton
          testID={`${props.testIDPrefix}-approve-${props.request.requestId}`}
          tone="ok"
          size="sm"
          icon="check"
          label={t("web.remote.inbox.approve")}
          disabled={props.busy}
          onPress={() => props.onRespond("allowOnce")}
          class="flex-1"
        />
        <If when={!props.request.plan}>
          <PillButton
            testID={`${props.testIDPrefix}-allow-always-${props.request.requestId}`}
            tone="plain"
            size="sm"
            icon="check"
            label={t("web.remote.inbox.allowAlways")}
            disabled={props.busy}
            onPress={() => props.onRespond("allowAlways")}
          />
        </If>
        <PillButton
          testID={`${props.testIDPrefix}-deny-${props.request.requestId}`}
          tone="danger"
          size="sm"
          icon="cross"
          label={t("web.remote.inbox.deny")}
          disabled={props.busy}
          onPress={() => props.onRespond("deny")}
          class="flex-1"
        />
      </View>
    </SectionCard>
  );
}

/** Shared question/option/custom-answer card for pending session interactions (used by InboxTab & SessionsTab). */
export function InteractionRequestCard(props: {
  readonly testIDPrefix: "inbox" | "session";
  readonly inputTestID: string;
  readonly submitTestID: string;
  readonly headerTitle?: string | undefined;
  readonly request: SessionInteractionRequest;
  readonly draft: string;
  readonly busy: boolean;
  readonly onDraft: (value: string) => void;
  readonly onRespond: (payload: { readonly optionId?: string; readonly optionIds?: readonly string[]; readonly text?: string }) => void;
}) {
  const canSubmit = computed(() => !props.busy && props.draft.trim() !== "");
  const selectedIds = signal<ReadonlySet<string>>(new Set());
  const toggleMulti = (id: string) => {
    const next = new Set(untracked(selectedIds));
    if (next.has(id)) next.delete(id);
    else next.add(id);
    selectedIds.set(next);
  };
  return (
    <SectionCard testID={`${props.testIDPrefix}-interaction-${props.request.requestId}`} class={props.headerTitle !== undefined ? "gap-3" : "gap-2.5"}>
      <If when={props.headerTitle}>
        {(title) => (
          <View class="flex-row items-center justify-between gap-2">
            <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{title()}</Text>
            <StatusTag label={props.request.header ?? t("web.remote.inbox.answer")} tone="info" icon="chat" />
          </View>
        )}
      </If>
      <If when={!props.headerTitle ? props.request.header : undefined}>{(hdr) => <StatusTag label={hdr()} tone="info" icon="chat" />}</If>
      <Text class={props.headerTitle !== undefined ? "text-sm text-ink" : "text-sm font-medium text-ink"}>{props.request.question}</Text>
      <If when={props.request.options.length > 0}>
        <View class="gap-2">
          <Each of={props.request.options} key={(opt) => opt.id}>
            {(opt) => {
              const picked = () => props.request.multiSelect === true && selectedIds().has(opt().id);
              return (
                <View class="gap-1">
                  <PillButton
                    testID={`${props.testIDPrefix}-option-${props.request.requestId}-${opt().id}`}
                    tone={picked() ? "primary" : "plain"}
                    size="sm"
                    label={opt().label}
                    disabled={props.busy}
                    onPress={() => {
                      if (props.request.multiSelect === true) toggleMulti(opt().id);
                      else props.onRespond({ optionId: opt().id });
                    }}
                  />
                  <If when={opt().description}>{(desc) => <Text class="px-1 text-xs text-muted">{desc()}</Text>}</If>
                  <If when={opt().warning}>{(warn) => <Text class="px-1 text-xs font-medium text-warn-ink">{warn()}</Text>}</If>
                </View>
              );
            }}
          </Each>
          <If when={props.request.multiSelect === true}>
            <PillButton
              testID={`${props.testIDPrefix}-option-submit-${props.request.requestId}`}
              tone="primary"
              size="sm"
              label={t("web.remote.inbox.answer")}
              disabled={props.busy || selectedIds().size === 0}
              onPress={() => {
                const ids = [...untracked(selectedIds)];
                selectedIds.set(new Set());
                props.onRespond({ optionIds: ids });
              }}
            />
          </If>
        </View>
      </If>
      <If when={props.request.allowCustom}>
        <View class="flex-row items-center gap-2">
          <FieldInput
            testID={props.inputTestID}
            placeholder={t("web.remote.inbox.answer")}
            value={props.draft}
            onInput={(v) => props.onDraft(v)}
            disabled={props.busy}
            class="min-w-0 flex-1"
          />
          <PillButton
            testID={props.submitTestID}
            tone="primary"
            size="sm"
            label={t("web.remote.inbox.answer")}
            disabled={!canSubmit()}
            onPress={() => props.onRespond({ text: props.draft.trim() })}
          />
        </View>
      </If>
    </SectionCard>
  );
}

/** Shared clipboard copy pill button with transient 1.5s "Copied" confirmation and light haptic feedback. */
export function CopyPillButton(props: {
  readonly testID: string;
  readonly copyKey: string | undefined;
  readonly text: string | undefined;
  readonly label: string;
}) {
  const copiedKey = signal<string | undefined>(undefined);
  const resetCopied = useTimeout();
  const isCopied = computed(() => props.copyKey !== undefined && copiedKey() === props.copyKey);

  return (
    <PillButton
      testID={props.testID}
      size="sm"
      tone={isCopied() ? "ok" : "plain"}
      icon={isCopied() ? "check" : "copy"}
      label={isCopied() ? t("web.base.rich.copied") : props.label}
      onPress={() => {
        const key = props.copyKey;
        const raw = props.text;
        if (key === undefined || raw === undefined) return;
        void Clipboard.writeText(raw).then(
          () => {
            hapticImpact("light");
            copiedKey.set(key);
            resetCopied(() => {
              if (untracked(copiedKey) === key) copiedKey.set(undefined);
            }, 1500);
          },
          () => undefined,
        );
      }}
    />
  );
}

/** Shared bottom composer bar (FieldInput + primary send PillButton) for mobile detail panes. */
export function MobileComposerBar(props: {
  readonly inputTestID: string;
  readonly sendTestID: string;
  readonly placeholder: string;
  readonly sendLabel: string;
  readonly value: string;
  readonly canSend: boolean;
  readonly onInput: (value: string) => void;
  readonly onSend: () => void;
}) {
  return (
    <View class="flex-row items-center gap-2 border-t border-line bg-side px-3.5 py-2.5">
      <FieldInput
        testID={props.inputTestID}
        placeholder={props.placeholder}
        value={props.value}
        onInput={props.onInput}
        onSubmit={props.onSend}
        class="min-w-0 flex-1"
      />
      <PillButton testID={props.sendTestID} tone="primary" size="sm" icon="send" label={props.sendLabel} disabled={!props.canSend} onPress={props.onSend} />
    </View>
  );
}
