import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { mathMarkdown, mathRenderError } from "./MathBlockView";

setLocale("en");

const GATEWAY = "\\text{Gateway}_{p99} = 6.4\\,\\text{ms} \\le 12.0\\,\\text{ms}";

test("mathMarkdown wraps display and inline formulas in the delimiters the native renderer typesets", () => {
  expect(mathMarkdown(` ${GATEWAY} `, true)).toBe(`$$\n${GATEWAY}\n$$`);
  expect(mathMarkdown("E = mc^2", false)).toBe("$E = mc^2$");
});

test("mathRenderError reports the native error and stays silent when the formula renders or no checker exists", () => {
  expect(mathRenderError(GATEWAY, true, () => JSON.stringify({ ok: true }))).toBeUndefined();
  expect(mathRenderError("\\frac{1}{", true, () => JSON.stringify({ ok: false, error: "Expected '}'" }))).toBe("Expected '}'");
  expect(mathRenderError("x", true, () => "not json")).toBeUndefined();
  expect(mathRenderError("x", true)).toBeUndefined();
});

test("regression: a math block shows the formula, not a raw LaTeX source box; errors show a line plus the source", async () => {
  const app = await open("./mathBlock.story.tsx", { width: 800, height: 600, colorScheme: "light", platform: "macos" });

  expect(app.count("id:doc-math-preview-m_ok")).toBe(1);
  expect(app.count("id:doc-math-error-m_ok")).toBe(0);
  expect(app.count("id:doc-math-input-m_ok")).toBe(0);

  expect(app.count("id:doc-math-error-m_bad")).toBe(1);
  expect(app.texts()).toContain(t("web.note.doc.mathRenderError", { error: "Expected '}'" }));
  expect(app.texts()).toContain("\\frac{1}{");

  expect(app.texts()).toContain(t("web.note.doc.mathEmpty"));

  await app.press("id:doc-math-preview-m_ok");
  await app.waitFor("id:doc-math-input-m_ok");
});
