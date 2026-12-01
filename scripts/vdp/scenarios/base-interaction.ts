import { defineScenario, type VdpScenarioContext } from "@vibevalley/vdp";

// #224 base regressions: selecting a cell is not editing it, the keyboard and an open popover agree on the cell,
// a column header offers its quick menu before its settings, and a new row is empty and ready to type in.

const SHEET = "s_rollout";
const TITLE = "c_title";
const STAGE = "c_stage";

const baseDoc = {
  version: 1,
  sheets: [
    {
      id: SHEET,
      name: "Rollout checklist",
      columns: [
        { id: TITLE, name: "Item", kind: "text", width: 200, isPrimary: true },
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
  if (!cond) throw new Error(`base interaction: ${message}`);
}

const present = async (v: VdpScenarioContext, testId: string) => (await v.query({ testId })).count > 0;
const optionOf = (row: string) => `base-cell-select-opt-${row}-${STAGE}-done`;

export const baseInteractionScenario = defineScenario({
  id: "base-interaction",
  description:
    "Base interaction regressions (#224 B1/B2): select vs edit, keyboard and popover in sync, column quick menu before config, new row focused without placeholder data",
  async run(v) {
    const theme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(theme);
    const note = await v.rpc("note.create", { title: "Base interaction regressions", noteType: "base", content: JSON.stringify(baseDoc, null, 2) });
    await v.nav(`/notes/${note.id}`);
    await v.waitRoute(`/notes/${note.id}`);
    await v.wait("base-table-view");
    await v.settle(200);

    // #267: the row height is saved on the view (the Fields popover writes this same update), so every device draws the same.
    await v.rpc("note.base.mutateView", {
      id: note.id,
      sheetId: SHEET,
      op: "update",
      viewId: "v_table",
      view: { id: "v_table", name: "Table", kind: "table", rowDensity: "compact" },
    });
    await v.settle(200);
    const dense = await v.rpc("note.base.view", { id: note.id, sheetId: SHEET, viewId: "v_table" });
    v.check("base-row-density-saved", dense.activeView.rowDensity === "compact", `view rowDensity: ${String(dense.activeView.rowDensity)}`);
    assertThat(dense.activeView.rowDensity === "compact", "the compact row height was not saved on the view");
    // Open the note again so the page reads the saved view.
    await v.nav("/notes");
    await v.nav(`/notes/${note.id}`);
    await v.wait("base-table-view");
    await v.settle(200);
    // The row number turns into the drag grip under the pointer: hover the number cell left of "Canary".
    const canary = (await v.query({ text: "Canary" })).nodes.find((n) => n.bounds != null)?.bounds;
    const hoverNumber = async () => {
      if (canary != null) await v.hover(Math.round(canary.x - 22), Math.round(canary.y + canary.height / 2));
      await v.settle(120);
    };
    await hoverNumber();
    await v.shot(`00-base-compact-rows-hover-${theme}`, { label: `Compact rows, hovered row (${theme})`, settleMs: 80 });
    const other = theme === "light" ? "dark" : "light";
    await v.theme(other);
    await hoverNumber();
    await v.shot(`00-base-compact-rows-hover-${other}`, { label: `Compact rows, hovered row (${other})`, settleMs: 80 });
    await v.theme(theme);

    await v.wait(`base-cell-r1-${TITLE}`);
    await v.settle(60);

    // B1.1: one click selects a text cell; Enter edits it, Escape leaves the editor.
    await v.press(`base-cell-r1-${TITLE}`);
    await v.settle(50);
    const editingOnClick = await present(v, `base-cell-input-r1-${TITLE}`);
    v.check("base-click-selects-not-edits", !editingOnClick, "a single click opened the cell editor");
    assertThat(!editingOnClick, "a single click on a text cell opened its editor");
    await v.key("enter");
    await v.wait(`base-cell-input-r1-${TITLE}`);
    await v.key("escape");
    await v.settle(50);
    assertThat(!(await present(v, `base-cell-input-r1-${TITLE}`)), "Escape left the text editor open");

    // B1.1 for a select cell: a click selects, Enter opens the options.
    await v.press(`base-cell-select-r1-${STAGE}`);
    await v.settle(50);
    const popoverOnClick = await present(v, optionOf("r1"));
    v.check("base-select-click-selects", !popoverOnClick, "a single click opened the select options");
    assertThat(!popoverOnClick, "a single click on a select cell opened its options");
    await v.key("enter");
    await v.wait(optionOf("r1"));

    // B1.2: ↓ with the options open either moves within them (the cell stays) or closes them (the cell moves);
    // never leaves them hanging on a cell that is no longer selected.
    await v.key("down");
    await v.settle(60);
    const stayed = await present(v, optionOf("r1"));
    if (stayed) {
      await v.key("escape");
      await v.settle(50);
    }
    assertThat(!(await present(v, optionOf("r2"))), "options opened on the next row without asking");
    await v.key("enter");
    await v.settle(60);
    const reopenedOn = (await present(v, optionOf("r1"))) ? "r1" : (await present(v, optionOf("r2"))) ? "r2" : "none";
    const inSync = stayed ? reopenedOn === "r1" : reopenedOn === "r2";
    v.check("base-keyboard-popover-in-sync", inSync, `options stayed open on ↓: ${stayed}; Enter then opened them on ${reopenedOn}`);
    assertThat(inSync, `selection and popover disagree: options stayed on ↓=${stayed}, Enter reopened on ${reopenedOn}`);
    await v.key("escape");
    await v.settle(50);

    // B2.1: a column header opens its quick menu (sort, filter, hide), not the field's settings.
    await v.press(`base-col-header-${STAGE}`);
    await v.wait(`base-col-menu-${STAGE}`);
    const configFirst = await present(v, `base-schema-popover-${STAGE}`);
    v.check("base-header-quick-menu-first", !configFirst, "the header opened the field settings directly");
    assertThat(!configFirst, "the column header opened the field settings before its quick menu");
    await v.shot(`01-base-interaction-header-menu-${theme}`, { label: `Column quick menu (${theme})`, settleMs: 60 });
    await v.key("escape");
    await v.settle(50);

    // B1.5: a new row has no placeholder title and its title cell takes the typing.
    const before = await v.rpc("note.base.view", { id: note.id, sheetId: SHEET, viewId: "v_table" });
    await v.press((await present(v, "base-add-row-inline")) ? "base-add-row-inline" : "base-add-row");
    await v.settle(120);
    const after = await v.rpc("note.base.view", { id: note.id, sheetId: SHEET, viewId: "v_table" });
    const added = after.rows.find((r) => !before.rows.some((b) => b.id === r.id));
    assertThat(added !== undefined, "adding a row added none");
    const title = added?.cells[TITLE];
    const titleValue = title?._tag === "text" ? title.value : undefined;
    const placeholder = typeof titleValue === "string" && titleValue.trim() !== "";
    v.check("base-new-row-has-no-placeholder", !placeholder, `new row title: ${JSON.stringify(title)}`);
    assertThat(!placeholder, `the new row was written with placeholder data: ${JSON.stringify(title)}`);
    const focused = await present(v, `base-cell-input-${added?.id ?? ""}-${TITLE}`);
    v.check("base-new-row-focused", focused, "the new row's title cell is not ready for typing");
    assertThat(focused, "the new row's title cell did not take focus");
    await v.type("Roll back plan");
    await v.key("enter");
    await v.settle(120);
    const typed = await v.rpc("note.base.view", { id: note.id, sheetId: SHEET, viewId: "v_table" });
    const saved = typed.rows.find((r) => r.id === added?.id)?.cells[TITLE];
    const savedValue = saved?._tag === "text" ? saved.value : undefined;
    assertThat(savedValue === "Roll back plan", `typing into the new row did not save it: ${JSON.stringify(saved)}`);
    await v.assertClean(`base-interaction-${theme}`);
    await v.shot(`02-base-interaction-new-row-${theme}`, { label: `New row typed in (${theme})`, settleMs: 60 });
  },
});
