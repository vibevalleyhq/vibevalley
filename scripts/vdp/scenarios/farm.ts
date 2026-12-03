import { writeFileSync } from "node:fs";
import { join } from "node:path";

import { z } from "zod";

import { defineScenario } from "../dsl.ts";
import { seedWorkspaceCore } from "../fixtures/workspace.ts";

const farmState = z.object({
  diorama: z.object({
    frames_seen: z.number(),
    scene: z.looseObject({ renderer: z.literal("diorama-wgpu"), plots: z.number(), helpers: z.number() }),
  }),
});

export const farmScenario = defineScenario({
  id: "farm",
  description: "Native farm material preview at fixed daylight and dusk, with narrow-window coverage",
  async run(v) {
    await seedWorkspaceCore(v);
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme("light");
    await v.nav("/farm");
    const deadline = Date.now() + 30_000;
    let ready = false;
    while (Date.now() < deadline) {
      await v.transport.call("Page.draw", {});
      const parsed = farmState.safeParse(await v.state());
      if (parsed.success && parsed.data.diorama.frames_seen > 1) {
        ready = true;
        break;
      }
      await v.settle(100);
    }
    v.check("farm-renderer-ready", ready, "Native farm renderer produced multiple frames");
    if (!ready) throw new Error("Farm did not render before the deadline");
    for (const [name, seconds] of [
      ["day", 0.5],
      ["dusk", 0.7],
    ] as const) {
      await v.transport.call("Shell.setDioramaClock", { seconds });
      await v.assertClean(`farm-${name}-clean`);
      await v.shot(`farm-${name}`, { label: `Farm ${name}`, settleMs: 600 });
    }
    await v.resize(1024, 768);
    await v.transport.call("Shell.setDioramaClock", { seconds: 0.5 });
    await v.shot("farm-narrow", { label: "Farm narrow window", settleMs: 600 });
    const state = farmState.parse(await v.state());
    v.check("farm-plots-present", state.diorama.scene.plots >= 9, "Farm retains its active plot grid");
    writeFileSync(join(v.outDir, "farm-state.json"), JSON.stringify(state, null, 2));
    await v.assertClean("farm-narrow-clean");
  },
});
