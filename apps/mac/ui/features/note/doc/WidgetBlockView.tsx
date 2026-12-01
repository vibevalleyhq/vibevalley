import { Clipboard, computed, effect, ErrorBoundary, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { followDesignHref, useDesignHost, type DesignJsonObject, type DesignWidgetActionEvent, type DesignWidgetStateEvent } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { api } from "../../../infra/api";
import { parseJsonValueObject } from "../../../infra/base/json";
import { VdpAnchor } from "../../../infra/vdpProbe";
import { activeNoteViewContext } from "../store";

export type WidgetBlockData = Extract<DocBlock, { readonly type: "widget" }>;
export type WidgetMode = "preview" | "source" | "state";

const WIDGET_MODES: readonly WidgetMode[] = ["preview", "source", "state"];

function parseRecord(raw: string | undefined): DesignJsonObject {
  return parseJsonValueObject(raw);
}

function modeLabel(mode: WidgetMode): string {
  switch (mode) {
    case "preview":
      return t("web.note.widget.modePreview");
    case "source":
      return t("web.note.widget.modeSource");
    case "state":
      return t("web.note.widget.modeState");
  }
}

export interface WidgetBlockViewProps {
  readonly block: WidgetBlockData;
  readonly onUpdate: (next: WidgetBlockData) => void;
  readonly initialMode?: WidgetMode | undefined;
  readonly initialState?: DesignJsonObject | undefined;
  readonly onWidgetAction?: ((event: DesignWidgetActionEvent) => void) | undefined;
  readonly onStateSync?: ((stateKey: string, state: DesignJsonObject, patchJson: string) => void) | undefined;
}

function WidgetErrorFallback(props: { readonly blockId: string; readonly error: unknown; readonly reset: () => void }) {
  const detail = () => (props.error instanceof Error ? props.error.message : String(props.error));
  return (
    <View testID={`doc-widget-error-${props.blockId}`} class="min-w-0 gap-2 rounded-lg border border-berry bg-bad-soft p-3">
      <View class="flex-row items-center gap-2">
        <View class="size-2 shrink-0 rounded-full bg-berry" />
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{t("web.note.widget.faultTitle")}</Text>
        <Button size="compact" tone="primary" testID={`doc-widget-retry-${props.blockId}`} onPress={props.reset}>
          {t("web.note.fallback.retry")}
        </Button>
      </View>
      <Text class="font-mono text-2xs text-berry">{detail()}</Text>
    </View>
  );
}

export function WidgetBlockView(props: WidgetBlockViewProps) {
  return (
    <ErrorBoundary fallback={(err, reset) => <WidgetErrorFallback blockId={props.block.id} error={err} reset={reset} />}>
      <WidgetBlockBody
        block={props.block}
        onUpdate={props.onUpdate}
        initialMode={props.initialMode}
        initialState={props.initialState}
        onWidgetAction={props.onWidgetAction}
        onStateSync={props.onStateSync}
      />
    </ErrorBoundary>
  );
}

function WidgetBlockBody(props: WidgetBlockViewProps) {
  const host = useDesignHost();
  const mode = signal<WidgetMode>(untracked(() => props.initialMode ?? "preview"));
  const draftTitle = signal(untracked(() => props.block.title ?? ""));
  const draftSource = signal(untracked(() => props.block.source ?? ""));
  const widgetState = signal<DesignJsonObject>(untracked(() => props.initialState ?? {}));
  const lastPatchJson = signal("[]");

  effect(() => {
    const src = props.block.source ?? "";
    const ttl = props.block.title ?? "";
    draftSource.set(src);
    draftTitle.set(ttl);
  });

  const resolvedStateKey = computed(() => props.block.stateKey?.trim() || props.block.widgetId);
  const loroEntryKey = computed(() => `widget:${resolvedStateKey()}`);
  const stateJson = computed(() => JSON.stringify(widgetState()));
  const stateEntries = computed(() => Object.entries(widgetState()));
  const hasSource = computed(() => (props.block.source ?? "").trim() !== "");

  const persistState = (nextState: DesignJsonObject, patchJson: string) => {
    const key = untracked(resolvedStateKey);
    props.onStateSync?.(key, nextState, patchJson);
    const noteId = untracked(activeNoteViewContext)?.noteId;
    if (!noteId) return;
    void api.note.file
      .write({
        id: noteId,
        files: [
          {
            path: `structure/widget-${key}.json`,
            content: `${JSON.stringify(nextState, null, 2)}\n`,
            mime: "application/json",
          },
        ],
        summary: `Update widget:${key} state`,
      })
      .catch(() => {});
  };

  const resetState = () => {
    widgetState.set({});
    lastPatchJson.set("[]");
    persistState({}, "[]");
  };

  const handleStateChange = (ev: DesignWidgetStateEvent) => {
    const parsed = parseRecord(ev.stateJson);
    widgetState.set(parsed);
    lastPatchJson.set(ev.patchJson);
    persistState(parsed, ev.patchJson);
  };

  const dispatchAction = (ev: DesignWidgetActionEvent) => {
    props.onWidgetAction?.(ev);
    if (ev.action === "resetState") {
      resetState();
      return;
    }
    const payload = ev.payload;
    if (ev.action === "copy") {
      if (typeof payload.text === "string") {
        void Clipboard.writeText(payload.text);
        host.toast(t("web.base.rich.copied"), "info");
      }
      return;
    }
    if (ev.action === "navigate") {
      const target = payload.path ?? payload.href ?? undefined;
      if (target) followDesignHref(host, target);
      return;
    }
    if (ev.action === "suggest") {
      const noteId = untracked(activeNoteViewContext)?.noteId;
      if (noteId && (payload.content || payload.patch)) {
        void api.note.suggestion
          .create({
            id: noteId,
            path: payload.path ?? "structure/doc.json",
            baseRev: 0,
            change: {
              ...(payload.content != null ? { content: payload.content } : {}),
              ...(payload.patch != null ? { patch: payload.patch } : {}),
              ...(payload.summary != null ? { summary: payload.summary } : {}),
            },
          })
          .catch(() => {});
      }
      return;
    }
    if (ev.action === "askAgentFix") {
      const noteId = untracked(activeNoteViewContext)?.noteId;
      const summary =
        payload.kind != null || payload.message != null
          ? `Fix QuickJS widget (${payload.kind ?? "fault"}): ${payload.message ?? ""}`
          : t("web.note.widget.askAgentFix");
      if (noteId) {
        void api.note.suggestion
          .create({
            id: noteId,
            path: "structure/doc.json",
            baseRev: 0,
            change: { summary, target: props.block.id },
          })
          .catch(() => {});
      }
      host.toast(summary, "bad");
    }
  };

  const applySourceEdit = () => {
    const nextTitle = untracked(draftTitle).trim();
    const nextSource = untracked(draftSource);
    props.onUpdate({
      ...props.block,
      title: nextTitle || undefined,
      source: nextSource,
    });
    mode.set("preview");
  };

  const renderPreview = () => {
    const native = host.rich();
    if (native?.VvWidget) {
      const VvWidget = native.VvWidget;
      return (
        <VvWidget
          widgetId={props.block.widgetId}
          title={props.block.title ?? null}
          source={props.block.source ?? ""}
          propsJson={props.block.propsJson ?? null}
          state={widgetState()}
          stateKey={resolvedStateKey()}
          height={props.block.height ?? null}
          onStateChange={handleStateChange}
          onAction={dispatchAction}
        />
      );
    }

    return (
      <View testID={`doc-widget-fallback-${props.block.id}`} class="gap-2 rounded-md border border-line bg-page p-3">
        <If
          when={hasSource()}
          else={
            <View class="gap-1.5 py-1">
              <Text class="text-xs text-muted">{t("web.note.widget.emptySource")}</Text>
            </View>
          }
        >
          <View class="flex-row items-center justify-between gap-2">
            <Text class="font-mono text-2xs text-muted">{loroEntryKey()}</Text>
            <Text class="font-mono text-2xs text-faint">{`${String(stateEntries().length)} keys`}</Text>
          </View>
          <Text class="line-clamp-4 font-mono text-xs text-ink">{props.block.source ?? ""}</Text>
        </If>
      </View>
    );
  };

  return (
    <View testID={`doc-widget-${props.block.id}`} class="group relative min-w-0 gap-2 rounded-lg border border-line bg-side p-3">
      <VdpAnchor testId={`doc-widget-${props.block.id}`} role="region" />

      <View class="min-w-0 flex-row flex-wrap items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Icon name="command" size={14} tone="accent" />
          <Text class="truncate text-xs font-semibold text-ink">{props.block.title || t("web.note.doc.slash.widget.label")}</Text>
        </View>

        <View class="flex-row items-center gap-1">
          <View class="flex-row items-center gap-0.5 rounded-md border border-line bg-page p-0.5">
            <Each of={WIDGET_MODES} key={(m) => m}>
              {(m) => {
                const active = () => mode() === m();
                return (
                  <View
                    role="button"
                    testID={`doc-widget-mode-${m()}-${props.block.id}`}
                    onPress={() => mode.set(m())}
                    class={`rounded-sm px-2 py-0.5 ${active() ? "bg-selected" : "hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{modeLabel(m())}</Text>
                  </View>
                );
              }}
            </Each>
          </View>

          <Button size="compact" tone="quiet" testID={`doc-widget-reset-${props.block.id}`} onPress={resetState}>
            {t("web.note.widget.resetState")}
          </Button>
        </View>
      </View>

      <If when={mode() === "preview"}>{renderPreview()}</If>

      <If when={mode() === "source"}>
        <View testID={`doc-widget-source-${props.block.id}`} class="gap-2 border-t border-line pt-2">
          <TextInput
            testID={`doc-widget-title-input-${props.block.id}`}
            value={draftTitle()}
            placeholder={t("web.note.doc.titleOptional")}
            onInput={(v) => draftTitle.set(v)}
          />
          <Editor
            testID={`doc-widget-source-editor-${props.block.id}`}
            value={draftSource()}
            language="javascript"
            minRows={6}
            maxRows={18}
            lineNumbers
            folding={false}
            scrollBeyondLastLine={false}
            softWrap
            onChange={(e) => draftSource.set(e.value)}
            class="w-full rounded-sm border border-line bg-page"
          />
          <View class="flex-row items-center justify-end gap-2">
            <Button size="compact" tone="primary" testID={`doc-widget-save-source-${props.block.id}`} onPress={applySourceEdit}>
              {t("web.note.widget.saveSource")}
            </Button>
          </View>
        </View>
      </If>

      <If when={mode() === "state"}>
        <View testID={`doc-widget-state-${props.block.id}`} class="gap-2 border-t border-line pt-2">
          <View class="flex-row items-center justify-between gap-2">
            <Text class="font-mono text-2xs font-semibold text-accent">{loroEntryKey()}</Text>
            <Button size="compact" tone="quiet" testID={`doc-widget-state-reset-${props.block.id}`} onPress={resetState}>
              {t("web.note.widget.resetState")}
            </Button>
          </View>
          <If when={stateEntries().length > 0} else={<Text class="text-xs text-muted">{t("web.note.widget.stateEmpty")}</Text>}>
            <View class="gap-1 rounded-md border border-line bg-page p-2">
              <Each of={stateEntries()} key={([k]) => k}>
                {(entry) => (
                  <View class="flex-row items-center justify-between gap-2 border-b border-line py-1 last:border-b-0">
                    <Text class="font-mono text-2xs font-medium text-ink">{entry()[0]}</Text>
                    <Text class="font-mono text-2xs text-muted">{JSON.stringify(entry()[1])}</Text>
                  </View>
                )}
              </Each>
            </View>
          </If>
          <View class="rounded-md border border-line bg-page px-2.5 py-2">
            <Text testID={`doc-widget-state-json-${props.block.id}`} class="font-mono text-2xs text-muted">
              {stateJson()}
            </Text>
          </View>
          <If when={lastPatchJson() !== "[]"}>
            <Text class="font-mono text-2xs text-faint">{lastPatchJson()}</Text>
          </If>
        </View>
      </If>
    </View>
  );
}
