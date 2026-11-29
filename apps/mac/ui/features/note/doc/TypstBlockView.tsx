import { colorScheme, computed, effect, Image, nativeModule, signal, Text, untracked, View } from "nsh";
import { Editor } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { VdpAnchor } from "../../../infra/vdpProbe";

type TypstBlockData = Extract<DocBlock, { type: "typst" }>;

const TypstDiagnosticSchema = z.object({
  line: z.number().int().min(1),
  column: z.number().int().min(1),
  message: z.string(),
  hints: z.array(z.string()).optional(),
});

const TypstRenderResultSchema = z.object({
  ok: z.boolean(),
  svg: z.string().optional(),
  width: z.number().optional(),
  height: z.number().optional(),
  pageCount: z.number().optional(),
  pngDataUrl: z.string().nullable().optional(),
  diagnostics: z.array(TypstDiagnosticSchema).optional(),
});

export type TypstDiagnosticItem = z.infer<typeof TypstDiagnosticSchema>;
export type TypstRenderResult = z.infer<typeof TypstRenderResultSchema>;

export interface RichTypstNative {
  readonly renderTypstSvg?: ((source: string, noteDir: string | null, dark: boolean, maxWidth: number | null) => string) | undefined;
}

let cachedTypstNative: RichTypstNative | undefined;
let typstNativeLoaded = false;

function getRichTypstNative(): RichTypstNative | undefined {
  if (typstNativeLoaded) return cachedTypstNative;
  typstNativeLoaded = true;
  try {
    cachedTypstNative = nativeModule<RichTypstNative>("vibevalley/rich");
  } catch {
    cachedTypstNative = undefined;
  }
  return cachedTypstNative;
}

export const TYPST_SNIPPETS = [
  {
    key: "math",
    labelKey: "web.note.typst.snippetMath",
    code: "$ cal(L)(theta) = -1 / N sum_(i=1)^N [ y_i log hat(y)_i + (1 - y_i) log(1 - hat(y)_i) ] $",
  },
  {
    key: "table",
    labelKey: "web.note.typst.snippetTable",
    code: "#table(\n  columns: (auto, 1fr, auto),\n  stroke: (x: none, y: 0.5pt),\n  table.header([*Metric*], [*Target*], [*Actual*]),\n  [Latency], [< 20ms], [14.2ms],\n  [Throughput], [10k/s], [12.8k/s],\n)",
  },
  {
    key: "algo",
    labelKey: "web.note.typst.snippetAlgo",
    code: "#block(width: 100%, inset: 10pt, stroke: 0.7pt, radius: 4pt)[\n  *Algorithm 1:* CRDT Merge\n  + Receive remote frontiers $F_r$\n  + Replay delta operations since $F_l inter F_r$\n  + Emit updated snapshot\n]",
  },
  {
    key: "plot",
    labelKey: "web.note.typst.snippetPlot",
    code: "#rect(width: 100%, height: 48pt, radius: 6pt, stroke: 1pt)[\n  #align(center + horizon)[Input $arrow.r$ Typst Engine $arrow.r$ Vector PDF]\n]",
  },
] as const;

export function renderTypstSnippet(
  source: string,
  dark: boolean,
  customRenderer?: (source: string, noteDir: string | null, dark: boolean, maxWidth: number | null) => string,
): TypstRenderResult | undefined {
  const fn = customRenderer ?? getRichTypstNative()?.renderTypstSvg;
  if (!fn) return undefined;
  try {
    const raw = fn(source, null, dark, 560);
    const parsed = TypstRenderResultSchema.safeParse(JSON.parse(raw));
    return parsed.success ? parsed.data : undefined;
  } catch {
    return undefined;
  }
}

export function TypstBlockView(props: {
  readonly block: TypstBlockData;
  readonly onUpdate: (next: TypstBlockData) => void;
  readonly initialEditing?: boolean | undefined;
  readonly renderTypst?: ((source: string, noteDir: string | null, dark: boolean, maxWidth: number | null) => string) | undefined;
}) {
  const editing = signal(untracked(() => props.initialEditing === true));
  const rendering = signal(false);
  const rendered = signal<TypstRenderResult | undefined>(undefined);
  const lastValidImageSrc = signal<string | undefined>(undefined);
  const diagnostics = signal<readonly TypstDiagnosticItem[]>([]);

  const isDark = computed(() => colorScheme() === "dark");
  const titleText = computed(() => {
    const raw = props.block.title?.trim();
    return raw ? raw : undefined;
  });

  effect(() => {
    const src = props.block.source;
    const darkMode = isDark();
    const customFn = props.renderTypst;
    rendering.set(true);
    const result = renderTypstSnippet(src, darkMode, customFn);
    rendering.set(false);
    if (!result) {
      rendered.set(undefined);
      diagnostics.set([]);
      return;
    }
    rendered.set(result);
    if (result.ok) {
      diagnostics.set([]);
      const imgUri = result.pngDataUrl || (result.svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(result.svg)}` : undefined);
      if (imgUri) {
        lastValidImageSrc.set(imgUri);
      }
    } else {
      diagnostics.set(result.diagnostics ?? []);
    }
  });

  const activeImageSrc = computed(() => {
    const cur = rendered();
    if (cur?.ok === true) {
      return cur.pngDataUrl || (cur.svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(cur.svg)}` : undefined);
    }
    return lastValidImageSrc();
  });

  const hasDiagnostics = computed(() => diagnostics().length > 0);
  const showSplit = computed(() => editing() || hasDiagnostics());

  const insertSnippet = (snippetCode: string) => {
    const current = props.block.source.trimEnd();
    const nextSource = current ? `${current}\n\n${snippetCode}` : snippetCode;
    props.onUpdate({ ...props.block, source: nextSource });
  };

  const renderPreviewSurface = () => (
    <View
      testID={`doc-typst-preview-${props.block.id}`}
      class={`min-w-0 flex-1 rounded-md border border-line bg-page p-2.5 ${hasDiagnostics() ? "opacity-60" : "opacity-100"}`}
    >
      <If when={rendering()}>
        <Text class="text-2xs text-muted">{t("web.note.typst.rendering")}</Text>
      </If>
      <If
        when={activeImageSrc()}
        else={
          <View class="gap-1">
            <Text class="font-mono text-xs text-ink">{props.block.source}</Text>
          </View>
        }
      >
        {(src) => (
          <>
            <VdpAnchor testId={`doc-typst-image-${props.block.id}`} role="img" />
            <Image
              testID={`doc-typst-image-${props.block.id}`}
              src={src()}
              accessibilityLabel={titleText() ?? "Typst"}
              class="max-h-96 w-full object-contain"
            />
          </>
        )}
      </If>
    </View>
  );

  return (
    <View testID={`doc-typst-block-${props.block.id}`} class="group relative min-w-0 gap-1.5 rounded-lg border border-line bg-side p-2.5">
      <VdpAnchor testId={`doc-typst-block-${props.block.id}`} role="figure" />

      <View class="min-w-0 flex-row items-center justify-between gap-2">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Icon name="pdf" size={13} tone="accent" />
          <If when={titleText()} else={<Text class="text-2xs font-medium text-muted">Typst</Text>}>
            {(title) => <Text class="truncate text-xs font-semibold text-ink">{title()}</Text>}
          </If>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <Button size="compact" tone="quiet" testID={`doc-typst-toggle-${props.block.id}`} onPress={() => editing.set(!editing())}>
            {editing() ? t("web.note.typst.done") : t("web.note.typst.editSource")}
          </Button>
          <IconButton
            icon={editing() ? "check" : "edit"}
            size={14}
            label={editing() ? t("web.note.typst.done") : t("web.note.typst.editSource")}
            onClick={() => editing.set(!editing())}
            testid={`doc-typst-icon-toggle-${props.block.id}`}
          />
        </View>
      </View>

      <If when={showSplit()} else={<View testID={`doc-typst-collapsed-${props.block.id}`}>{renderPreviewSurface()}</View>}>
        <View testID={`doc-typst-split-${props.block.id}`} class="gap-2 border-t border-line pt-2">
          <VdpAnchor testId={`doc-typst-split-${props.block.id}`} role="region" />
          <TextInput
            testID={`doc-typst-title-${props.block.id}`}
            value={props.block.title ?? ""}
            placeholder={t("web.note.typst.titlePlaceholder")}
            onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
          />
          <View class="flex-row flex-wrap items-center gap-1.5">
            <Each of={TYPST_SNIPPETS} key={(item) => item.key}>
              {(item) => (
                <Button size="compact" tone="quiet" testID={`doc-typst-snippet-${item().key}-${props.block.id}`} onPress={() => insertSnippet(item().code)}>
                  {t(item().labelKey)}
                </Button>
              )}
            </Each>
          </View>
          <View class="flex-row flex-wrap gap-2.5">
            <View class="min-w-64 flex-1 gap-1.5">
              <Editor
                testID={`doc-typst-editor-${props.block.id}`}
                value={props.block.source}
                language="markdown"
                placeholder="= Typst"
                minRows={6}
                maxRows={18}
                lineNumbers
                folding={false}
                scrollBeyondLastLine={false}
                softWrap
                onChange={(e) => props.onUpdate({ ...props.block, source: e.value })}
                class="w-full rounded-sm border border-line bg-page"
              />
              <If when={hasDiagnostics()}>
                <View testID={`doc-typst-diagnostics-${props.block.id}`} class="gap-0.5 rounded-sm bg-bad-soft px-2 py-1.5">
                  <Each of={diagnostics()} key={(d, i) => `${d.line}:${d.column}:${i}`}>
                    {(d) => (
                      <Text class="font-mono text-2xs text-berry">
                        {t("web.note.typst.diagnostics", { line: d().line, col: d().column, message: d().message })}
                      </Text>
                    )}
                  </Each>
                </View>
              </If>
            </View>
            {renderPreviewSurface()}
          </View>
        </View>
      </If>
    </View>
  );
}
