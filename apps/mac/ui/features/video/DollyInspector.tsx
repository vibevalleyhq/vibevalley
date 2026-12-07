import { computed, Scroll, signal, Text, View } from "nsh";
import { Editor } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostVideoProjectFile } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { encodeCompactJson } from "../../infra/base/json";
import { type DollyActivityLog, type DollyActivityLook, type DollyOutlineNode, findOutlineNode, flattenOutline } from "./dollyClient";
import { editorLanguageFor, isEditableSceneFile } from "./model";

export type DollyInspectorTab = "inspector" | "code" | "activity";

export interface DollyInspectorProps {
  readonly tab: DollyInspectorTab;
  readonly onTabChange: (tab: DollyInspectorTab) => void;
  readonly outlineNodes: readonly DollyOutlineNode[];
  readonly selectedNodeId: number | null;
  readonly onSelectNode: (id: number | null) => void;
  readonly files: readonly HostVideoProjectFile[];
  readonly activeFile: string | null;
  readonly draftSource: string;
  readonly dirty: boolean;
  readonly onSelectFile: (file: HostVideoProjectFile) => void;
  readonly onDraftChange: (value: string) => void;
  readonly onSave: () => void;
  readonly looks: readonly DollyActivityLook[];
  readonly logs: readonly DollyActivityLog[];
  readonly onSeekSeconds: (secs: number) => void;
  readonly onRefreshActivity: () => void;
}

function formatPropValue(value: unknown): string {
  if (value === null || value === undefined) return "null";
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") {
    return String(value);
  }
  try {
    return encodeCompactJson(value);
  } catch {
    return "[object]";
  }
}

export function DollyInspector(props: DollyInspectorProps) {
  const nodeQuery = signal("");

  const rows = computed(() => flattenOutline(props.outlineNodes, nodeQuery()));
  const selectedNode = computed(() => findOutlineNode(props.outlineNodes, props.selectedNodeId));
  const editableFiles = computed(() => props.files.filter(isEditableSceneFile));

  return (
    <View testID="video-editor-pane" class="h-full w-96 shrink-0 flex-col border-l border-line bg-elevated">
      <View class="h-10 shrink-0 flex-row items-center gap-1 border-b border-line px-2">
        <Button size="compact" tone={props.tab === "inspector" ? "plain" : "quiet"} testID="video-tab-inspector" onPress={() => props.onTabChange("inspector")}>
          {t("web.video.studio.tabInspector")}
        </Button>
        <Button size="compact" tone={props.tab === "code" ? "plain" : "quiet"} testID="video-tab-code" onPress={() => props.onTabChange("code")}>
          {t("web.video.studio.tabCode")}
        </Button>
        <Button
          size="compact"
          tone={props.tab === "activity" ? "plain" : "quiet"}
          testID="video-tab-activity"
          onPress={() => {
            props.onTabChange("activity");
            props.onRefreshActivity();
          }}
        >
          {t("web.video.studio.tabActivity")}
        </Button>
      </View>

      <If when={props.tab === "inspector"}>
        <View testID="video-inspector-tab" class="min-h-0 flex-1 flex-col">
          <View class="shrink-0 border-b border-line p-2">
            <TextInput
              testID="video-outline-search"
              value={nodeQuery()}
              placeholder={t("web.video.studio.outlinePlaceholder")}
              onInput={(v) => nodeQuery.set(v)}
            />
          </View>

          <Scroll class="min-h-0 flex-1">
            <View class="gap-0.5 p-2">
              <If
                when={rows().length > 0}
                else={
                  <View class="py-6">
                    <Text class="text-center text-xs text-faint">{t("web.video.studio.emptyOutline")}</Text>
                  </View>
                }
              >
                <Each of={rows()} key={(row) => String(row.node.id)}>
                  {(row) => {
                    const isSelected = () => props.selectedNodeId === row().node.id;
                    const indent = () => "  ".repeat(Math.min(row().depth, 6));
                    return (
                      <View
                        role="button"
                        testID={`video-outline-node-${row().node.id}`}
                        onPress={() => props.onSelectNode(row().node.id)}
                        class={`cursor-pointer flex-row items-center justify-between gap-2 rounded px-2 py-1 hover:bg-hover ${isSelected() ? "bg-selected" : ""}`}
                      >
                        <Text class="min-w-0 flex-1 truncate font-mono text-xs text-ink">
                          {`${indent()}${row().node.kind}${row().node.key ? ` · ${row().node.key}` : ""}`}
                        </Text>
                        <Text class="shrink-0 font-mono text-2xs text-faint tabular-nums">{`#${row().node.id}`}</Text>
                      </View>
                    );
                  }}
                </Each>
              </If>
            </View>
          </Scroll>

          <If when={selectedNode()}>
            {(node) => (
              <View testID="video-selected-node-card" class="max-h-60 shrink-0 gap-2 border-t border-line bg-page p-3">
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="truncate font-mono text-xs font-semibold text-ink">{`${node().kind}${node().key ? ` (${node().key})` : ""} #${node().id}`}</Text>
                  <Button size="compact" tone="quiet" onPress={() => props.onSelectNode(null)}>
                    {t("web.video.studio.clearSelection")}
                  </Button>
                </View>
                <If when={node().bounds}>
                  {(b) => (
                    <Text class="font-mono text-2xs text-muted tabular-nums">
                      {`x:${Math.round(b().x)} y:${Math.round(b().y)} w:${Math.round(b().w)} h:${Math.round(b().h)}`}
                    </Text>
                  )}
                </If>
                <If when={(node().props ?? []).length > 0}>
                  <Scroll class="max-h-36">
                    <View class="gap-1">
                      <Each of={node().props ?? []} key={(p) => p.name}>
                        {(prop) => (
                          <View class="flex-row items-center justify-between gap-2 rounded bg-side px-2 py-1">
                            <Text class="truncate font-mono text-2xs font-medium text-muted">{prop().name}</Text>
                            <Text class="max-w-44 truncate font-mono text-2xs text-ink">{formatPropValue(prop().value)}</Text>
                          </View>
                        )}
                      </Each>
                    </View>
                  </Scroll>
                </If>
              </View>
            )}
          </If>
        </View>
      </If>

      <If when={props.tab === "code"}>
        <View testID="video-code-tab" class="min-h-0 flex-1 flex-col">
          <View class="shrink-0 gap-1.5 border-b border-line p-2">
            <Scroll horizontal class="w-full">
              <View class="flex-row items-center gap-1">
                <Each of={editableFiles()} key={(f) => f.path}>
                  {(file) => (
                    <Button
                      size="compact"
                      tone={props.activeFile === file().path ? "plain" : "quiet"}
                      testID={`video-code-file-${file().name}`}
                      onPress={() => props.onSelectFile(file())}
                    >
                      {file().name}
                    </Button>
                  )}
                </Each>
              </View>
            </Scroll>
            <View class="flex-row items-center justify-between px-1">
              <Text class="truncate font-mono text-2xs text-faint">{props.activeFile ?? ""}</Text>
              <Button size="compact" tone={props.dirty ? "plain" : "quiet"} disabled={!props.dirty} onPress={props.onSave}>
                {props.dirty ? t("web.video.topBar.save") : t("web.video.topBar.saved")}
              </Button>
            </View>
          </View>
          <View class="min-h-0 flex-1">
            <Editor
              testID="video-source-editor"
              value={props.draftSource}
              language={editorLanguageFor(props.activeFile)}
              lineNumbers
              softWrap
              class="h-full w-full"
              onChange={(e) => props.onDraftChange(e.value)}
            />
          </View>
        </View>
      </If>

      <If when={props.tab === "activity"}>
        <View testID="video-activity-tab" class="min-h-0 flex-1 flex-col">
          <View class="shrink-0 flex-row items-center justify-between border-b border-line px-3 py-2">
            <Text class="text-xs font-medium text-muted">{t("web.video.studio.activityHeading")}</Text>
            <Button size="compact" tone="quiet" icon="refresh" onPress={props.onRefreshActivity}>
              {t("web.video.topBar.refresh")}
            </Button>
          </View>
          <Scroll class="min-h-0 flex-1">
            <View class="gap-1.5 p-2.5">
              <If
                when={props.logs.length > 0 || props.looks.length > 0}
                else={
                  <View class="py-8">
                    <Text class="text-center text-xs text-faint">{t("web.video.studio.emptyActivity")}</Text>
                  </View>
                }
              >
                <Each of={props.logs} key={(item) => `${item.seq ?? 0}-${item.message ?? ""}`}>
                  {(log) => (
                    <View
                      role="button"
                      onPress={() => {
                        const at = log().t;
                        if (at !== undefined && Number.isFinite(at)) props.onSeekSeconds(at);
                      }}
                      class="cursor-pointer flex-row items-start gap-2 rounded-md border border-line bg-page p-2 hover:bg-hover"
                    >
                      <Icon
                        name={log().level === "error" ? "cross" : log().level === "warn" ? "warn" : "info"}
                        size={12}
                        tone={log().level === "error" ? "berry" : log().level === "warn" ? "wheat" : "muted"}
                      />
                      <View class="min-w-0 flex-1">
                        <Text class="text-xs text-ink">{log().message ?? ""}</Text>
                        <If when={log().t !== undefined}>
                          <Text class="font-mono text-2xs text-faint tabular-nums">{`t=${(log().t ?? 0).toFixed(2)}s`}</Text>
                        </If>
                      </View>
                    </View>
                  )}
                </Each>
                <Each of={props.looks} key={(item) => String(item.id)}>
                  {(look) => (
                    <View
                      role="button"
                      onPress={() => {
                        const at = look().at;
                        if (at !== undefined && Number.isFinite(at)) props.onSeekSeconds(at);
                      }}
                      class="cursor-pointer flex-row items-center justify-between gap-2 rounded-md border border-line bg-page px-2.5 py-1.5 hover:bg-hover"
                    >
                      <Text class="truncate font-mono text-2xs text-ink">{look().tool ?? "preview"}</Text>
                      <Text class="font-mono text-2xs text-faint tabular-nums">{`t=${(look().at ?? 0).toFixed(2)}s`}</Text>
                    </View>
                  )}
                </Each>
              </If>
            </View>
          </Scroll>
        </View>
      </If>
    </View>
  );
}
