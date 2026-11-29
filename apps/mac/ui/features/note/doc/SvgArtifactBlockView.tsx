import { computed, ErrorBoundary, Image, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import type { DocBlock, SvgNodeAnnotation } from "@vibevalley/protocol";
import { jsonString } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { GenUi } from "../../../design/code/GenUi";
import { TextInput } from "../../../design/Field";
import { followDesignHref, useDesignHost, type DesignGenUiActionEvent, type DesignSvgNodeSelectEvent } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { VdpAnchor } from "../../../infra/vdpProbe";

type SvgArtifactBlockData = Extract<DocBlock, { type: "svgArtifact" }>;

const StateRecordSchema = jsonString(z.record(z.string(), z.unknown()));

function parseStateRecord(raw: string | undefined): Record<string, unknown> {
  if (!raw || raw.trim() === "") return {};
  const parsed = StateRecordSchema.safeParse(raw);
  return parsed.success ? parsed.data : {};
}

function parseGenUiFallbackPatch(payload: string): Record<string, unknown> {
  const eqIdx = payload.indexOf("=");
  if (eqIdx <= 0) return {};
  const key = payload.slice(0, eqIdx).trim();
  const rawVal = payload.slice(eqIdx + 1).trim();
  if (!key) return {};
  if (rawVal === "true") return { [key]: true };
  if (rawVal === "false") return { [key]: false };
  const num = Number(rawVal);
  if (rawVal !== "" && Number.isFinite(num)) return { [key]: num };
  return { [key]: rawVal };
}

function mergeFallbackSpecState(spec: string, state: Record<string, unknown>): string {
  if (Object.keys(state).length === 0) return spec;
  const trimmed = spec.trim();
  if (!trimmed || (trimmed.startsWith("{") && !trimmed.includes("\n"))) return spec;
  const stateLine = JSON.stringify({ op: "state_init", state, overwrite: true });
  return `${spec.trimEnd()}\n${stateLine}`;
}

function LinkedGenUiWidget(props: {
  readonly spec: string;
  readonly stateJson: string;
  readonly fallbackSpec: string;
  readonly onAction: (ev: DesignGenUiActionEvent) => void;
}) {
  const native = useDesignHost().rich();
  if (native) {
    const VvGenUi = native.VvGenUi;
    return <VvGenUi spec={props.spec} stateJson={props.stateJson} onAction={props.onAction} />;
  }
  return <GenUi spec={props.fallbackSpec} onAction={props.onAction} />;
}

export interface SvgArtifactBlockViewProps {
  readonly block: SvgArtifactBlockData;
  readonly onUpdate: (next: SvgArtifactBlockData) => void;
  readonly initialEditing?: boolean;
}

function SvgArtifactErrorFallback(props: { readonly blockId: string; readonly error: unknown; readonly reset: () => void }) {
  const detail = () => (props.error instanceof Error ? props.error.message : String(props.error));
  return (
    <View testID={`doc-svg-error-${props.blockId}`} class="min-w-0 gap-2 rounded-lg border border-berry bg-bad-soft p-3">
      <View class="flex-row items-center gap-2">
        <View class="size-2 shrink-0 rounded-full bg-berry" />
        <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-ink">{t("web.note.fallback.title")}</Text>
        <Button size="compact" tone="primary" testID={`doc-svg-retry-${props.blockId}`} onPress={props.reset}>
          {t("web.note.fallback.retry")}
        </Button>
      </View>
      <Text class="font-mono text-2xs text-berry">{detail()}</Text>
    </View>
  );
}

export function SvgArtifactBlockView(props: SvgArtifactBlockViewProps) {
  return (
    <ErrorBoundary fallback={(err, reset) => <SvgArtifactErrorFallback blockId={props.block.id} error={err} reset={reset} />}>
      <SvgArtifactBlockBody block={props.block} onUpdate={props.onUpdate} initialEditing={props.initialEditing} />
    </ErrorBoundary>
  );
}

function SvgArtifactBlockBody(props: SvgArtifactBlockViewProps) {
  const host = useDesignHost();
  const activeStep = signal(0);
  const selectedNodeId = signal<string | undefined>(undefined);
  const widgetState = signal<Record<string, unknown>>({});
  const editing = signal(untracked(() => props.initialEditing === true));

  const steps = () => props.block.steps ?? [];
  const annotations = () => props.block.annotations ?? [];
  const widgetSpec = () => props.block.widgetSpec?.trim() ?? "";

  const activeStepInfo = computed(() => {
    const stepNum = activeStep();
    return stepNum > 0 ? steps().find((s) => s.step === stepNum) : undefined;
  });

  const activeNodeId = computed(() => selectedNodeId() ?? activeStepInfo()?.focusNodes?.[0]);

  const activeAnnotation = computed((): SvgNodeAnnotation | undefined => {
    const id = activeNodeId();
    if (!id) return undefined;
    return annotations().find((a) => a.nodeId === id);
  });

  const widgetStateJson = computed(() => JSON.stringify(widgetState()));

  const applyNodeSelection = (nodeId: string, stepNum?: number) => {
    selectedNodeId.set(nodeId);
    if (stepNum !== undefined && stepNum > 0 && untracked(activeStep) === 0) {
      activeStep.set(stepNum);
    }
    const ann = annotations().find((a) => a.nodeId === nodeId);
    const patch = parseStateRecord(ann?.statePatchJson);
    widgetState.update((prev) => ({ ...prev, ...patch, selectedNode: nodeId }));
  };

  const handleSelectStep = (stepNum: number) => {
    activeStep.set(stepNum);
    if (stepNum === 0) {
      selectedNodeId.set(undefined);
      return;
    }
    const info = steps().find((s) => s.step === stepNum);
    const focus = info?.focusNodes?.[0];
    if (focus) {
      selectedNodeId.set(focus);
      const ann = annotations().find((a) => a.nodeId === focus);
      const patch = parseStateRecord(ann?.statePatchJson);
      widgetState.update((prev) => ({ ...prev, ...patch, selectedNode: focus }));
    }
  };

  const handleNativeNodeSelect = (ev: DesignSvgNodeSelectEvent) => {
    applyNodeSelection(ev.nodeId, ev.step);
  };

  const handleGenUiAction = (ev: DesignGenUiActionEvent) => {
    const snapshot = parseStateRecord(ev.stateJson);
    if (Object.keys(snapshot).length > 0) {
      widgetState.set(snapshot);
      return;
    }
    if (ev.action === "state_change") {
      const patch = parseGenUiFallbackPatch(ev.payload);
      if (Object.keys(patch).length > 0) {
        widgetState.update((prev) => ({ ...prev, ...patch }));
      }
    }
  };

  const renderStage = () => {
    const native = host.rich();
    if (native?.VvSvgStage) {
      const VvSvgStage = native.VvSvgStage;
      return <VvSvgStage svgMarkup={props.block.svgMarkup} stateJson={widgetStateJson()} activeStep={activeStep()} onNodeSelect={handleNativeNodeSelect} />;
    }
    const svgUri = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(props.block.svgMarkup)}`;
    return (
      <View class="min-w-0 gap-2 rounded-md border border-line bg-page p-2">
        <Image
          testID={`doc-svg-stage-fallback-${props.block.id}`}
          src={svgUri}
          accessibilityLabel={props.block.title || t("web.note.svgStage.svgLabel")}
          class="max-h-96 w-full object-contain"
        />
        <If when={annotations().length > 0}>
          <View class="flex-row flex-wrap items-center gap-1.5 pt-1">
            <Each of={annotations()} key={(ann) => ann.nodeId}>
              {(ann) => {
                const selected = () => activeNodeId() === ann().nodeId;
                return (
                  <View
                    role="button"
                    testID={`doc-svg-node-chip-${props.block.id}-${ann().nodeId}`}
                    onPress={() => applyNodeSelection(ann().nodeId)}
                    class={`rounded-sm border px-2 py-0.5 ${selected() ? "border-accent bg-selected" : "border-line bg-side hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${selected() ? "text-ink" : "text-muted"}`}>{ann().title}</Text>
                  </View>
                );
              }}
            </Each>
          </View>
        </If>
      </View>
    );
  };

  const renderLinkedWidget = () => {
    const spec = widgetSpec();
    if (!spec) return null;
    return (
      <View testID={`doc-svg-widget-${props.block.id}`} class="min-w-0 gap-1.5 rounded-md border border-line bg-page p-2.5">
        <Text class="text-2xs font-semibold text-muted">{t("web.note.svgStage.linkedControl")}</Text>
        <LinkedGenUiWidget spec={spec} stateJson={widgetStateJson()} fallbackSpec={mergeFallbackSpecState(spec, widgetState())} onAction={handleGenUiAction} />
      </View>
    );
  };

  return (
    <View testID={`doc-svg-stage-${props.block.id}`} class="group relative min-w-0 gap-2.5 rounded-lg border border-line bg-side p-3">
      <VdpAnchor testId={`doc-svg-stage-${props.block.id}`} role="figure" />

      <View class="min-w-0 flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Icon name="understand" size={14} tone="accent" />
          <If when={props.block.title} else={<Text class="text-xs font-medium text-muted">{t("web.note.svgStage.svgLabel")}</Text>}>
            {(title) => <Text class="truncate text-sm font-semibold text-ink">{title()}</Text>}
          </If>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <Button size="compact" tone="quiet" testID={`doc-svg-toggle-edit-${props.block.id}`} onPress={() => editing.set(!editing())}>
            {editing() ? t("web.note.svgStage.done") : t("web.note.svgStage.editSource")}
          </Button>
          <IconButton
            icon={editing() ? "check" : "edit"}
            size={14}
            label={editing() ? t("web.note.svgStage.done") : t("web.note.svgStage.editSource")}
            onClick={() => editing.set(!editing())}
            testid={`doc-svg-edit-icon-${props.block.id}`}
          />
        </View>
      </View>

      <If when={steps().length > 0}>
        <View class="flex-row flex-wrap items-center gap-1.5">
          <View
            role="button"
            testID={`doc-svg-step-${props.block.id}-0`}
            onPress={() => handleSelectStep(0)}
            class={`rounded-md border px-2.5 py-1 ${activeStep() === 0 ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
          >
            <VdpAnchor testId={`doc-svg-step-${props.block.id}-0`} role="button" onPress={() => handleSelectStep(0)} />
            <Text class={`text-2xs font-medium ${activeStep() === 0 ? "text-ink" : "text-muted"}`}>{t("web.note.svgStage.allSteps")}</Text>
          </View>
          <Each of={steps()} key={(s) => String(s.step)}>
            {(s) => {
              const isSelected = () => activeStep() === s().step;
              return (
                <View
                  role="button"
                  testID={`doc-svg-step-${props.block.id}-${s().step}`}
                  onPress={() => handleSelectStep(s().step)}
                  class={`rounded-md border px-2.5 py-1 ${isSelected() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"}`}
                >
                  <VdpAnchor testId={`doc-svg-step-${props.block.id}-${s().step}`} role="button" onPress={() => handleSelectStep(s().step)} />
                  <Text class={`text-2xs font-medium ${isSelected() ? "text-ink" : "text-muted"}`}>
                    {s().title.trim()
                      ? t("web.note.svgStage.stepPrefix", { step: s().step, title: s().title })
                      : t("web.note.svgStage.stepLabel", { step: s().step })}
                  </Text>
                </View>
              );
            }}
          </Each>
        </View>
      </If>

      {renderStage()}

      <View testID={`doc-svg-annotation-${props.block.id}`} class="min-w-0 gap-1 rounded-md border border-line bg-page px-3 py-2">
        <VdpAnchor testId={`doc-svg-annotation-${props.block.id}`} role="region" />
        <If
          when={activeAnnotation()}
          else={
            <View class="gap-0.5">
              <If when={activeStepInfo()?.summary} else={<Text class="text-xs text-muted">{t("web.note.svgStage.selectNodeHint")}</Text>}>
                {(summary) => <Text class="text-xs text-ink">{summary()}</Text>}
              </If>
            </View>
          }
        >
          {(ann) => (
            <View class="min-w-0 gap-1">
              <View class="flex-row items-center justify-between gap-2">
                <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                  <Text class="truncate text-xs font-semibold text-ink">{ann().title}</Text>
                  <If when={ann().badge}>
                    {(badge) => (
                      <View class="rounded-sm bg-ok-soft px-1.5 py-0.5">
                        <Text class="font-mono text-2xs font-medium text-ok-ink">{badge()}</Text>
                      </View>
                    )}
                  </If>
                </View>
                <If when={ann().link}>
                  {(link) => (
                    <View
                      role="button"
                      testID={`doc-svg-annotation-link-${props.block.id}`}
                      onPress={() => followDesignHref(host, link())}
                      class="flex-row items-center gap-1 rounded-sm px-1.5 py-0.5 hover:bg-hover"
                    >
                      <Icon name="open" size={11} tone="water" />
                      <Text class="font-mono text-2xs text-water">{link()}</Text>
                    </View>
                  )}
                </If>
              </View>
              <Text class="text-xs leading-5 text-muted">{ann().detail}</Text>
            </View>
          )}
        </If>
      </View>

      {renderLinkedWidget()}

      <If when={editing()}>
        <View testID={`doc-svg-editor-${props.block.id}`} class="gap-2 border-t border-line pt-2.5">
          <TextInput
            testID={`doc-svg-title-input-${props.block.id}`}
            value={props.block.title ?? ""}
            placeholder={t("web.note.svgStage.titlePlaceholder")}
            onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
          />
          <View class="gap-1">
            <Text class="text-2xs font-semibold text-muted">{t("web.note.svgStage.svgLabel")}</Text>
            <Editor
              testID={`doc-svg-source-input-${props.block.id}`}
              value={props.block.svgMarkup}
              language="xml"
              minRows={5}
              maxRows={16}
              lineNumbers
              folding={false}
              scrollBeyondLastLine={false}
              softWrap
              onChange={(e) => props.onUpdate({ ...props.block, svgMarkup: e.value })}
              class="w-full rounded-sm border border-line bg-page"
            />
          </View>
          <View class="gap-1">
            <Text class="text-2xs font-semibold text-muted">{t("web.note.svgStage.widgetLabel")}</Text>
            <Editor
              testID={`doc-svg-widget-input-${props.block.id}`}
              value={props.block.widgetSpec ?? ""}
              language="json"
              minRows={3}
              maxRows={12}
              lineNumbers={false}
              folding={false}
              scrollBeyondLastLine={false}
              softWrap
              onChange={(e) => props.onUpdate({ ...props.block, widgetSpec: e.value || undefined })}
              class="w-full rounded-sm border border-line bg-page"
            />
          </View>
        </View>
      </If>
    </View>
  );
}
