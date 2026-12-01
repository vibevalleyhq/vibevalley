import { defineScenario, type VdpScenarioContext } from "@vibevalley/vdp";

import { buildWalkthroughMockupPngDataUri } from "../fixtures/note.ts";

// #340: an issue's acceptance table from creation to review. A UI review issue gets its table, before/after shots are
// attached by row, a worker's verdict lands by row id, and the reviewer walks the rows in all four modes and writes
// P/F, with the difference mask drawn by the native module.

const pngBase64 = (variant: "before" | "after") => buildWalkthroughMockupPngDataUri(variant).replace(/^data:image\/png;base64,/u, "");

function assertThat(cond: boolean, message: string): void {
  if (!cond) throw new Error(`acceptance: ${message}`);
}

const centerOf = async (v: VdpScenarioContext, testId: string) => {
  const node = await v.wait(testId);
  const b = node.bounds;
  assertThat(b !== undefined, `${testId} has no bounds`);
  return { x: b!.x + b!.width / 2, y: b!.y + b!.height / 2 };
};

const MODES = [
  ["1", "compare-review-side"],
  ["2", "compare-review-slider"],
  ["3", "compare-review-toggle"],
  ["4", "compare-review-diff"],
] as const;

export const acceptanceScenario = defineScenario({
  id: "acceptance",
  description:
    "Issue acceptance table (#340): UI review issue with standards, before/after evidence by row, worker verdict by row id, reviewer in four modes with P/F and the native difference mask, light and dark",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    const issue = await v.rpc("issue.create", {
      title: "首页卡片间距走查",
      description: "卡片挤在一起，深色模式下边框看不见。",
      acceptance: ["卡片之间留 16px 间距", "深色模式下卡片边框可见", "窄屏下标题不换行"],
      acceptancePreset: "ui_review",
    });
    const table = issue.acceptanceNoteId;
    assertThat(table !== undefined, "the issue has an acceptance table");
    assertThat(issue.acceptance?.total === 3, `three standards, got ${JSON.stringify(issue.acceptance)}`);

    const before = await v.rpc("attachment.create", { name: "before.png", type: "image/png", data: pngBase64("before") });
    const after = await v.rpc("attachment.create", { name: "after.png", type: "image/png", data: pngBase64("after") });
    for (const [row, label] of [
      ["r1", "浅色"],
      ["r1", "深色"],
      ["r2", "浅色"],
    ] as const) {
      await v.rpc("issue.evidence.attach", { id: issue.id, row, side: "before", label, attachmentId: before.id });
      await v.rpc("issue.evidence.attach", { id: issue.id, row, side: "after", label, attachmentId: after.id });
    }

    // The worker's write-back: issue_report is an MCP tool of a running session, so the scenario writes the same row
    // through the Base endpoint, as an agent.
    await v.rpc("note.base.upsertRow", {
      id: table!,
      rowId: "r1",
      cells: { c_result: { _tag: "text", value: "pass" }, c_proof: { _tag: "text", value: "just vdp acceptance：间距 16px" } },
      origin: "agent:worker",
    });
    const reported = await v.rpc("issue.get", { id: issue.id });
    assertThat(reported.acceptance?.passed === 1 && reported.acceptance.pending === 2, `after the report: ${JSON.stringify(reported.acceptance)}`);

    let firstPass = true;
    for (const theme of v.defaultThemes) {
      await v.theme(theme);
      await v.nav(`/issues/${issue.id}`);
      await v.waitRoute(`/issues/${issue.id}`);
      await v.wait("issue-acceptance");
      await v.wait("issue-acceptance-table");
      await v.settle(200);
      await v.shot(`acceptance-section-${theme}`, { label: `Issue acceptance section, gallery view (${theme})`, settleMs: 200 });

      // Gallery: the after shot, the before while held.
      await v.wait("base-gallery-card-r1");
      await v.shot(`acceptance-gallery-${theme}`, { label: `Acceptance gallery card (${theme})`, settleMs: 120 });

      // Table: the compare cell, larger on hover.
      await v.press("base-view-switcher-table");
      await v.wait("base-cell-compare-r1-c_compare");
      const cell = await centerOf(v, "base-cell-compare-r1-c_compare");
      await v.hover(cell.x, cell.y);
      await v.settle(900);
      await v.shot(`acceptance-compare-hover-${theme}`, { label: `Compare cell hover (${theme})`, settleMs: 200 });

      await v.press("issue-acceptance-review");
      await v.wait("compare-reviewer");
      for (const [key, testId] of MODES) {
        await v.key(key);
        await v.wait(testId);
        if (testId === "compare-review-diff") {
          await v.wait({ testId: "compare-review-diff-mask", timeoutMs: 8_000 });
          await v.wait("compare-review-diff-stats");
        }
        await v.shot(`acceptance-reviewer-${testId.replace("compare-review-", "")}-${theme}`, {
          label: `Reviewer ${testId.replace("compare-review-", "")} (${theme})`,
          settleMs: 250,
        });
      }

      if (firstPass) {
        // The reviewer opens at the first pending row with shots (r2): P passes it, then J to r1 and F fails it.
        await v.key("p");
        await v.settle(300);
        await v.key("j");
        await v.settle(150);
        await v.key("f");
        await v.settle(300);
        firstPass = false;
      }
      await v.key("escape");
      await v.settle(200);
    }

    const tallied = await v.rpc("issue.get", { id: issue.id });
    const p = tallied.acceptance;
    assertThat(p?.passed === 1 && p.failed === 1 && p.pending === 1 && p.total === 3, `tally after review: ${JSON.stringify(p)}`);
    v.check("acceptance-tally", true, JSON.stringify(p));
  },
});
