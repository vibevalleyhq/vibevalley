import "../../../infra/polyfill";
import { mount, signal, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { MathBlockView, type MathCheck } from "./MathBlockView";

setLocale("en");

type MathBlockData = Extract<DocBlock, { type: "math" }>;

const checkMath: MathCheck = (source) => (source.includes("\\frac{1}{") ? JSON.stringify({ ok: false, error: "Expected '}'" }) : JSON.stringify({ ok: true }));

function MathBench() {
  const ok = signal<MathBlockData>({ id: "m_ok", type: "math", expression: "\\text{Gateway}_{p99} = 6.4\\,\\text{ms} \\le 12.0\\,\\text{ms}", display: true });
  const bad = signal<MathBlockData>({ id: "m_bad", type: "math", expression: "\\frac{1}{", display: true });
  const empty = signal<MathBlockData>({ id: "m_empty", type: "math", expression: "", display: true });
  return (
    <View class="w-160 gap-4 bg-page p-4">
      <MathBlockView block={ok()} onUpdate={(next) => ok.set(next)} checkMath={checkMath} />
      <MathBlockView block={bad()} onUpdate={(next) => bad.set(next)} checkMath={checkMath} />
      <MathBlockView block={empty()} onUpdate={(next) => empty.set(next)} checkMath={checkMath} />
    </View>
  );
}

mount(() => <MathBench />);
