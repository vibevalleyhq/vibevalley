import { z } from "zod";

import { defineScenario, type VdpScenarioContext, type VdpUiBounds } from "@vibevalley/vdp";

// #224 doc regressions: what loading shows, which keys a pending suggestion takes, and which way its diff reads.

const CreatedNoteSchema = z.object({ id: z.string().min(1), seq: z.number().int().min(0) });
const SuggestionSchema = z.object({ id: z.string().min(1), status: z.string() });
const SuggestionListSchema = z.array(SuggestionSchema);

const BEFORE = "Rotate the refresh token before the rollout window opens.";
const AFTER = "Rotate the refresh token after the canary passes.";

function docOf(prose: string) {
  return {
    version: 1,
    blocks: [
      { id: "di_h1", type: "heading", level: 1, text: "Refresh token rollout" },
      { id: "di_p1", type: "prose", text: prose },
      { id: "di_list", type: "bulleted", text: "Check the lock metrics" },
      { id: "di_list_2", type: "bulleted", text: "Page the on-call" },
    ],
  };
}

function assertThat(cond: boolean, message: string): void {
  if (!cond) throw new Error(`doc interaction: ${message}`);
}

async function boundsOf(v: VdpScenarioContext, testId: string): Promise<VdpUiBounds> {
  const res = await v.query({ testId });
  const node = res.nodes.find((n) => n.bounds !== undefined && n.bounds !== null);
  if (!node?.bounds) throw new Error(`no bounds for "${testId}"`);
  return node.bounds;
}

interface TextNode {
  readonly text?: string | undefined;
  readonly children?: readonly TextNode[] | undefined;
}

function textIn(nodes: readonly TextNode[]): string {
  return nodes.map((n) => `${n.text ?? ""} ${textIn(n.children ?? [])}`).join(" ");
}

async function textOf(v: VdpScenarioContext, testId: string): Promise<string> {
  return textIn((await v.query({ testId })).nodes);
}

async function openSuggestions(v: VdpScenarioContext, noteId: string): Promise<number> {
  const list = await v.rpc("note.suggestion.list", { id: noteId }, SuggestionListSchema);
  return list.filter((s) => s.status === "open").length;
}

export const docInteractionScenario = defineScenario({
  id: "doc-interaction",
  description:
    "Doc interaction regressions (#224 D1/D2): no blank-doc CTA while loading, Esc/Tab stay with editing while a suggestion waits, suggestion diff reads before → after",
  async run(v) {
    const theme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(theme);

    const note = await v.rpc(
      "note.create",
      { title: "Doc interaction regressions", noteType: "doc", content: JSON.stringify(docOf(BEFORE), null, 2) },
      CreatedNoteSchema,
    );
    const suggestion = await v.rpc(
      "note.suggestion.create",
      {
        id: note.id,
        path: "structure/doc.json",
        baseRev: note.seq,
        change: { content: JSON.stringify(docOf(AFTER), null, 2), summary: "Wait for the canary before rotating" },
      },
      SuggestionSchema,
    );

    // D1.1: until the structure arrives the page shows a skeleton, never the blank-doc "add a block" button.
    await v.nav(`/notes/${note.id}`);
    let sawCta = false;
    for (let i = 0; i < 40; i++) {
      if ((await v.query({ testId: "doc-empty-add-btn" })).count > 0) sawCta = true;
      if ((await v.query({ testId: "doc-block-di_p1" })).count > 0 || (await v.query({ testId: "doc-prose-rich-di_p1" })).count > 0) break;
      await v.settle(25);
    }
    v.check("doc-loading-has-no-empty-cta", !sawCta, "the blank-doc add button showed while a non-empty doc was loading");
    assertThat(!sawCta, "the blank-doc add button showed while a non-empty doc was loading");
    await v.wait("note-block-doc-view");
    await v.wait(`doc-block-suggestion-${suggestion.id}`);
    await v.settle(60);

    // D2.3: the red line is the current text with what goes, the green line the suggested text with what comes, red first.
    const del = await textOf(v, `doc-suggestion-del-${suggestion.id}`);
    const add = await textOf(v, `doc-suggestion-add-${suggestion.id}`);
    assertThat(del.includes("before") && !del.includes("canary"), `removed line should be the current text, got "${del}"`);
    assertThat(add.includes("canary") && !add.includes("rollout window"), `added line should be the suggested text, got "${add}"`);
    const delBox = await boundsOf(v, `doc-suggestion-del-${suggestion.id}`);
    const addBox = await boundsOf(v, `doc-suggestion-add-${suggestion.id}`);
    assertThat(delBox.y < addBox.y, `removed line should read above the added one (del.y=${delBox.y}, add.y=${addBox.y})`);
    v.check("doc-suggestion-diff-direction", true, "before → after, removed above added");
    await v.shot(`01-doc-interaction-suggestion-${theme}`, { label: `Suggestion diff before → after (${theme})`, settleMs: 60 });

    // D2.1: Esc leaves editing and Tab indents; neither answers the waiting suggestion, while editing or not.
    const p1 = await boundsOf(v, (await v.query({ testId: "doc-block-input-di_p1" })).count > 0 ? "doc-block-input-di_p1" : "doc-prose-rich-di_p1");
    await v.click(Math.round(p1.x + 40), Math.round(p1.y + 10));
    await v.settle(50);
    await v.key("escape");
    await v.settle(50);
    await v.key("escape");
    await v.settle(50);
    const list0 = await boundsOf(v, "doc-list-item-di_list_2");
    await v.click(Math.round(list0.x + 40), Math.round(list0.y + 10));
    await v.settle(50);
    await v.key("tab");
    await v.settle(50);
    await v.key("escape");
    await v.settle(50);
    await v.key("tab");
    await v.settle(80);
    const stillOpen = await openSuggestions(v, note.id);
    v.check("doc-esc-tab-leave-suggestion-alone", stillOpen === 1, `open suggestions after Esc/Tab: ${stillOpen}`);
    assertThat(stillOpen === 1, `Esc/Tab answered the suggestion (open suggestions: ${stillOpen})`);
    await v.assertPresent(`doc-block-suggestion-${suggestion.id}`);
    await v.assertClean(`doc-interaction-${theme}`);
    await v.shot(`02-doc-interaction-after-keys-${theme}`, { label: `Suggestion still waiting after Esc/Tab (${theme})`, settleMs: 60 });
  },
});
