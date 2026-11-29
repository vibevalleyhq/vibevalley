import { computed, nativeModule, signal, Text, View } from "nsh";
import { Editor, Popover } from "nsh/base";
import { z } from "zod";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Markdown } from "../../../design/Markdown";

type MathBlockData = Extract<DocBlock, { type: "math" }>;

/** Native `VvRichExport::check_math`: `{ ok }` or `{ ok: false, error }` JSON for one formula. */
export type MathCheck = (source: string, display: boolean) => string;

const MathCheckSchema = z.object({
  ok: z.boolean(),
  error: z.string().optional(),
});

interface RichMathNative {
  readonly checkMath?: MathCheck | undefined;
}

let cachedMathNative: RichMathNative | undefined;
let mathNativeLoaded = false;

function getRichMathNative(): RichMathNative | undefined {
  if (mathNativeLoaded) return cachedMathNative;
  mathNativeLoaded = true;
  try {
    cachedMathNative = nativeModule<RichMathNative>("vibevalley/rich");
  } catch {
    cachedMathNative = undefined;
  }
  return cachedMathNative;
}

/** Wraps a LaTeX expression in the Markdown math delimiters the native `ratex` renderer typesets. */
export function mathMarkdown(expression: string, display: boolean): string {
  const tex = expression.trim();
  return display ? `$$\n${tex}\n$$` : `$${tex}$`;
}

/** Why the native renderer cannot typeset `expression`; undefined when it renders or no checker is loaded. */
export function mathRenderError(expression: string, display: boolean, check?: MathCheck): string | undefined {
  const fn = check ?? getRichMathNative()?.checkMath;
  if (!fn) return undefined;
  try {
    const parsed = MathCheckSchema.safeParse(JSON.parse(fn(expression, display)));
    if (!parsed.success || parsed.data.ok) return undefined;
    return parsed.data.error ?? "";
  } catch {
    return undefined;
  }
}

export function MathBlockView(props: {
  readonly block: MathBlockData;
  readonly onUpdate: (next: MathBlockData) => void;
  readonly checkMath?: MathCheck | undefined;
}) {
  const editing = signal(false);
  const isDisplay = () => props.block.display !== false;
  const hasExpression = computed(() => props.block.expression.trim().length > 0);
  const renderError = computed(() => (hasExpression() ? mathRenderError(props.block.expression, isDisplay(), props.checkMath) : undefined));
  const rendered = computed(() => mathMarkdown(props.block.expression, isDisplay()));

  return (
    <View testID={`doc-math-${props.block.id}`} class="group relative min-w-0 py-1">
      <View
        role="button"
        testID={`doc-math-preview-${props.block.id}`}
        onPress={() => editing.set(true)}
        class={`min-w-0 overflow-hidden rounded-md px-3 py-1 hover:bg-hover ${isDisplay() ? "items-center" : "items-start"}`}
      >
        <If when={hasExpression()} else={<Text class="py-1 text-sm text-faint">{t("web.note.doc.mathEmpty")}</Text>}>
          <If when={renderError() !== undefined} else={<Markdown text={rendered()} size="doc" selectable={false} class="min-w-0 max-w-full" />}>
            <View testID={`doc-math-error-${props.block.id}`} class="min-w-0 max-w-full gap-1 self-stretch py-1">
              <Text class="text-xs text-berry">{t("web.note.doc.mathRenderError", { error: renderError() ?? "" })}</Text>
              <Text class="font-mono text-xs text-muted">{props.block.expression}</Text>
            </View>
          </If>
        </If>
      </View>

      <View class="absolute top-1 right-1 z-10 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        <Popover
          open={editing()}
          onOpenChange={(e) => editing.set(e.open)}
          placement="bottom"
          align="end"
          offset={6}
          popupClass="w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
          trigger={
            <View
              role="button"
              testID={`doc-math-edit-${props.block.id}`}
              class="rounded-md border border-line bg-elevated px-1.5 py-0.5 shadow-float hover:bg-hover"
            >
              <Text class="font-mono text-2xs text-muted">{isDisplay() ? "LaTeX $$" : "LaTeX $"}</Text>
            </View>
          }
        >
          <View class="flex-row items-center justify-between gap-2">
            <Text class="text-2xs font-semibold text-muted">{isDisplay() ? "LaTeX $$...$$" : "LaTeX $...$"}</Text>
            <Button
              size="compact"
              tone="quiet"
              testID={`doc-math-display-${props.block.id}`}
              onPress={() => props.onUpdate({ ...props.block, display: !isDisplay() })}
            >
              {isDisplay() ? t("web.note.doc.mathDisplay") : t("web.note.doc.mathInline")}
            </Button>
          </View>
          <Editor
            testID={`doc-math-input-${props.block.id}`}
            value={props.block.expression}
            language="markdown"
            placeholder="E = mc^2"
            minRows={2}
            maxRows={8}
            lineNumbers={false}
            folding={false}
            scrollBeyondLastLine={false}
            softWrap
            onChange={(e) => props.onUpdate({ ...props.block, expression: e.value })}
            class="w-full rounded-sm border border-line bg-page"
          />
          <If when={renderError() !== undefined}>
            <Text class="text-2xs text-berry">{t("web.note.doc.mathRenderError", { error: renderError() ?? "" })}</Text>
          </If>
        </Popover>
      </View>
    </View>
  );
}
