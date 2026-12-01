import { z } from "zod";

import { defineScenario, type VdpScenarioContext, type VdpUiBounds } from "../dsl.ts";

// #330 the block tree on the real app: nested bulleted and numbered lists, a todo with sub-todos, a toggle with
// children and two columns, each child one indent step in, in both themes.

const CreatedNoteSchema = z.object({ id: z.string().min(1), seq: z.number().int().min(0) });

const TREE_DOC = {
  version: 1,
  blocks: [
    {
      id: "tr_b1",
      type: "bulleted",
      text: "Desktop build",
      children: [
        { id: "tr_b1a", type: "bulleted", text: "Sign the app", children: [{ id: "tr_b1a1", type: "bulleted", text: "Notarize" }] },
        { id: "tr_b1b", type: "bulleted", text: "Upload the dmg" },
      ],
    },
    { id: "tr_b2", type: "bulleted", text: "Mobile build" },
    { id: "tr_n1", type: "numbered", text: "Freeze main" },
    {
      id: "tr_n2",
      type: "numbered",
      text: "Run the release checks",
      children: [
        { id: "tr_n2a", type: "numbered", text: "just pr" },
        { id: "tr_n2b", type: "numbered", text: "just vdp all" },
      ],
    },
    { id: "tr_n3", type: "numbered", text: "Tag the release" },
    {
      id: "tr_t1",
      type: "todo",
      checked: false,
      text: "Write the changelog",
      children: [
        { id: "tr_t1a", type: "todo", checked: true, text: "Collect merged PRs" },
        { id: "tr_t1b", type: "todo", checked: false, text: "Group by area" },
      ],
    },
    {
      id: "tr_g1",
      type: "toggle",
      title: "If the release goes wrong",
      children: [
        { id: "tr_g1p", type: "prose", text: "Re-point the update feed to the previous build." },
        { id: "tr_g1b", type: "bulleted", text: "Keep the old dmg for a week" },
      ],
    },
    {
      id: "tr_c1",
      type: "columns",
      children: [
        {
          id: "tr_c1l",
          type: "column",
          children: [
            { id: "tr_c1l_h", type: "heading", level: 3, text: "Owners" },
            { id: "tr_c1l_b", type: "bulleted", text: "Desktop: Lucas" },
          ],
        },
        {
          id: "tr_c1r",
          type: "column",
          children: [
            { id: "tr_c1r_h", type: "heading", level: 3, text: "Dates" },
            { id: "tr_c1r_n", type: "numbered", text: "Code freeze Monday" },
          ],
        },
      ],
    },
  ],
};

function assertThat(cond: boolean, message: string): void {
  if (!cond) throw new Error(`doc tree: ${message}`);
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
  return nodes
    .map((n) => `${n.text ?? ""} ${textIn(n.children ?? [])}`)
    .join(" ")
    .trim();
}

/** A child's marker, checkbox or first text sits on its parent's text edge. */
async function checkOnParentEdge(v: VdpScenarioContext, theme: string, name: string, parentText: string, child: string): Promise<void> {
  const parent = await boundsOf(v, parentText);
  const kid = await boundsOf(v, child);
  const ok = Math.abs(kid.x - parent.x) <= 1;
  v.check(`doc-tree-${name}-${theme}`, ok, `parent text x=${parent.x}, child x=${kid.x}`);
  assertThat(ok, `${name}: child x=${kid.x} is not on parent text x=${parent.x}`);
}

export const docTreeScenario = defineScenario({
  id: "doc-tree",
  description:
    "Doc block tree (#330): nested bulleted and numbered lists, todo with sub-todos, toggle with children and two columns, one indent step per level, numbers from Rust",
  async run(v) {
    const note = await v.rpc("note.create", { title: "Release checklist", noteType: "doc", content: JSON.stringify(TREE_DOC, null, 2) }, CreatedNoteSchema);
    await v.resize(1180, 960);

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.nav(`/notes/${note.id}`);
      await v.wait("note-block-doc-view");
      await v.wait("doc-children-tr_b1");
      await v.settle(120);

      await checkOnParentEdge(v, theme, "bulleted-child", "doc-block-input-tr_b1", "doc-list-item-tr_b1a");
      await checkOnParentEdge(v, theme, "bulleted-grandchild", "doc-block-input-tr_b1a", "doc-list-item-tr_b1a1");
      await checkOnParentEdge(v, theme, "numbered-child", "doc-block-input-tr_n2", "doc-list-item-tr_n2a");
      await checkOnParentEdge(v, theme, "todo-child", "doc-block-input-tr_t1", "doc-todo-tr_t1a");
      await checkOnParentEdge(v, theme, "toggle-child", "doc-toggle-title-tr_g1", "doc-block-tr_g1p");

      const numbers = await Promise.all(
        ["tr_n1", "tr_n2", "tr_n3", "tr_n2a", "tr_n2b", "tr_c1r_n"].map(async (id) => textIn((await v.query({ testId: `doc-list-marker-${id}` })).nodes)),
      );
      const numbersOk = numbers.join(",") === "1.,2.,3.,1.,2.,1.";
      v.check(`doc-tree-numbers-${theme}`, numbersOk, `markers: ${numbers.join(" ")}`);
      assertThat(numbersOk, `numbered markers read ${numbers.join(" ")}`);

      const first = await boundsOf(v, "doc-block-tr_n1");
      const second = await boundsOf(v, "doc-block-tr_n2");
      const flush = Math.abs(second.y - (first.y + first.height)) <= 1;
      v.check(`doc-tree-list-grouped-${theme}`, flush, `item 1 bottom=${first.y + first.height}, item 2 top=${second.y}`);
      assertThat(flush, "adjacent numbered items should sit flush");

      const left = await boundsOf(v, "doc-column-pane-tr_c1-0");
      const right = await boundsOf(v, "doc-column-pane-tr_c1-1");
      const sideBySide = left.x + left.width <= right.x + 1 && Math.abs(left.y - right.y) <= 1;
      v.check(`doc-tree-columns-${theme}`, sideBySide, `left=${JSON.stringify(left)} right=${JSON.stringify(right)}`);
      assertThat(sideBySide, "the two columns should sit side by side");

      await v.assertClean(`doc-tree-${theme}`);
      await v.shot(`01-doc-tree-${theme}`, { label: `Block tree: lists, todo, toggle, columns (${theme})`, settleMs: 80 });
    }
  },
});
