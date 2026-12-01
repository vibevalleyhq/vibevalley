import type { NoteId } from "@vibevalley/protocol";
import { defineScenario, type VdpScenarioContext } from "@vibevalley/vdp";

// #339: every transient surface is a layer on one stack. Real mouse presses (Input.dispatchMouse) outside each kind:
// an inline edit commits and lets the press through, a popover closes and swallows it, a selection clears, and one press
// dismisses one layer.

const SHEET = "s_layers";
const TITLE = "c_title";
const STAGE = "c_stage";

const baseDoc = {
  version: 1,
  sheets: [
    {
      id: SHEET,
      name: "Layer checks",
      columns: [
        { id: TITLE, name: "Item", kind: "text", width: 220, isPrimary: true },
        {
          id: STAGE,
          name: "Stage",
          kind: "select",
          width: 140,
          options: [
            { value: "todo", label: "To do", color: "amber" },
            { value: "done", label: "Done", color: "green" },
          ],
        },
      ],
      rows: ["Lock metrics", "Canary", "Page on-call"].map((title, i) => ({
        id: `r${i + 1}`,
        cells: { [TITLE]: { _tag: "text", value: title }, [STAGE]: { _tag: "text", value: "todo" } },
        createdAt: 0,
        updatedAt: 0,
      })),
      views: [{ id: "v_table", name: "Table", kind: "table" }],
    },
  ],
};

function assertThat(cond: boolean, message: string): void {
  if (!cond) throw new Error(`dismiss layers: ${message}`);
}

/**
 * The open layers, bottom first, as `kind:name` words (apps/mac/ui/app/Workbench.tsx registers `layer-stack`). The
 * stack says what is open: a cell editor, a popover and a picker are layers while they show.
 */
async function stackOf(v: VdpScenarioContext): Promise<string> {
  const node = (await v.query({ testId: "layer-stack" })).nodes[0];
  return (node?.text ?? "").trim();
}

async function waitStack(v: VdpScenarioContext, want: string): Promise<string> {
  let seen = await stackOf(v);
  for (let i = 0; i < 40 && seen !== want; i++) {
    await v.settle(25);
    seen = await stackOf(v);
  }
  return seen;
}

async function titleOf(v: VdpScenarioContext, noteId: NoteId, row: string): Promise<string> {
  const view = await v.rpc("note.base.view", { id: noteId, sheetId: SHEET, viewId: "v_table" });
  const value = view.rows.find((r) => r.id === row)?.cells[TITLE];
  return value?._tag === "text" ? value.value : "";
}

const cell = (row: string, col: string) => `base-cell-shell-${row}-${col}`;

export const dismissLayersScenario = defineScenario({
  id: "dismiss-layers",
  description:
    "Dismissable layers (#339): a real press outside an inline edit commits it and goes through, outside a popover closes it and is swallowed, outside a selection clears it; one press, one layer",
  async run(v) {
    const theme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(theme);
    const note = await v.rpc("note.create", { title: "Layer checks", noteType: "base", content: JSON.stringify(baseDoc, null, 2) });
    await v.nav(`/notes/${note.id}`);
    await v.waitRoute(`/notes/${note.id}`);
    await v.wait("base-table-view");
    await v.wait(cell("r1", TITLE));
    await v.settle(80);
    const stack0 = await stackOf(v);
    v.check("layers-start-empty", stack0 === "", `layers before any press: "${stack0}"`);

    const EDIT = "selection:base-cells edit:base-cell-edit";
    const SELECTED = "selection:base-cells";

    // A click selects a cell: a selection layer, no editor.
    await v.clickTestId(cell("r1", TITLE));
    const selected = await waitStack(v, SELECTED);
    v.check("click-selects-cell", selected === SELECTED, `layers after the click: "${selected}"`);
    await v.shot(`01-dismiss-selected-${theme}`, { label: `Selected cell: one quiet frame (${theme})`, settleMs: 60 });

    // Enter edits it in place, the caret after the text.
    await v.key("enter");
    const editing = await waitStack(v, EDIT);
    v.check("enter-edits-on-selection", editing === EDIT, `layers while editing: "${editing}"`);
    assertThat(editing === EDIT, `Enter did not open the editor over the selection: "${editing}"`);
    await v.type(" v2");
    await v.shot(`02-dismiss-editing-${theme}`, { label: `Editing in place (${theme})`, settleMs: 60 });

    // A press on another cell (it takes no focus, so the input never blurs) commits the edit and goes on to that cell.
    await v.clickTestId(cell("r2", TITLE));
    const afterCommit = await waitStack(v, SELECTED);
    v.check("one-press-one-layer", afterCommit === SELECTED, `layers after the press: "${afterCommit}"`);
    let r1 = await titleOf(v, note.id, "r1");
    for (let i = 0; i < 40 && r1 !== "Lock metrics v2"; i++) {
      await v.settle(50);
      r1 = await titleOf(v, note.id, "r1");
    }
    v.check("outside-press-commits-edit", r1 === "Lock metrics v2", `r1 title after the press: ${JSON.stringify(r1)}`);
    assertThat(r1 === "Lock metrics v2", `the outside press did not commit the edit: ${JSON.stringify(r1)}`);
    // The press went through: the second row's cell is the selected one now, so Enter edits it and Escape leaves it as it was.
    await v.key("enter");
    await waitStack(v, EDIT);
    await v.type(" (not kept)");
    await v.key("escape");
    const afterEsc1 = await waitStack(v, SELECTED);
    const r2 = await titleOf(v, note.id, "r2");
    v.check(
      "edit-press-goes-through",
      r2 === "Canary" && afterEsc1 === SELECTED,
      `r2 after Enter, typing, Escape: ${JSON.stringify(r2)}; layers "${afterEsc1}"`,
    );
    await v.key("enter");
    await waitStack(v, EDIT);
    await v.key("escape");
    await waitStack(v, SELECTED);
    await v.key("escape");
    const afterEsc2 = await waitStack(v, "");
    v.check("escape-one-layer-at-a-time", afterEsc2 === "", `after Escape on the selection: "${afterEsc2}"`);

    // A column header popover: a press on a cell closes it and does not select the cell (swallowed).
    // The header row is not a VDP node: press its label one row pitch (32pt) above the first row's cell.
    await v.clickTestId(cell("r1", STAGE), { offsetY: -32 });
    const popoverOpen = await waitStack(v, "floating:base-column");
    v.check("popover-is-floating-layer", popoverOpen === "floating:base-column", `layers with the column menu open: "${popoverOpen}"`);
    await v.shot(`03-dismiss-popover-${theme}`, { label: `Column popover open (${theme})`, settleMs: 60 });
    await v.clickTestId(cell("r3", TITLE));
    await v.settle(200);
    const afterPopover = await stackOf(v);
    v.check("popover-press-swallowed", afterPopover === "", `layers after the press: "${afterPopover}" (a selection here means the press reached the cell)`);
    assertThat(afterPopover === "", `the press outside the popover did not close it, or also reached the cell: "${afterPopover}"`);
    await v.shot(`04-dismiss-popover-closed-${theme}`, { label: `Popover closed, cell untouched (${theme})`, settleMs: 60 });

    // A picker over a selection: one press closes the picker only; the selection stays where it was.
    await v.clickTestId(cell("r1", STAGE));
    await waitStack(v, SELECTED);
    await v.key("enter");
    const PICKER = "selection:base-cells floating:cell-picker";
    const stacked = await waitStack(v, PICKER);
    v.check("picker-over-selection", stacked === PICKER, `layers with the picker open: "${stacked}"`);
    await v.clickTestId(cell("r2", TITLE));
    await v.settle(200);
    const afterPicker = await stackOf(v);
    v.check("stacked-press-closes-top-only", afterPicker === SELECTED, `layers after the press: "${afterPicker}"`);
    // Swallowed: the selection did not move to r2's title, so Enter opens the stage picker again, not a text editor.
    await v.key("enter");
    const reopened = await waitStack(v, PICKER);
    v.check("stacked-press-swallowed", reopened === PICKER, `Enter after the press opened: "${reopened}"`);
    await v.key("escape");
    await waitStack(v, SELECTED);
    await v.key("escape");
    await waitStack(v, "");

    // A press outside the grid (the empty middle of the toolbar row, above the header) lets the selection go.
    await v.clickTestId(cell("r1", TITLE));
    await waitStack(v, SELECTED);
    await v.clickTestId(cell("r1", STAGE), { offsetX: 350, offsetY: -67 });
    await v.settle(200);
    const afterOutside = await stackOf(v);
    v.check("outside-grid-clears-selection", afterOutside === "", `layers after a press outside the grid: "${afterOutside}"`);

    const failed = v.checks.filter((c) => !c.passed).map((c) => c.name);
    assertThat(failed.length === 0, `failed checks: ${failed.join(", ")}`);
    await v.assertClean(`dismiss-layers-${theme}`);
  },
});
