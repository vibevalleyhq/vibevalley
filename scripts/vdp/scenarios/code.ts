import { defineScenario } from "@vibevalley/vdp";

export const codeScenario = defineScenario({
  id: "code",
  description: "Standalone Code page (/code) 3-zone layout with 4-slot top bar, Changes/History/Files left pane, and Light/Dark themes",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.nav("/issues");
      await v.waitRoute("/issues");

      await v.wait("place-code");
      await v.press("place-code");
      await v.waitRoute("/code");
      await v.wait("code-page");
      await v.assertClean(`code-page-${theme}`);
      await v.assertLayoutChecks(`code-page-${theme}`);
      await v.shot(`code-page-${theme}`, { label: `Code Page (${theme})`, settleMs: 600 });
    }

    // Verify /repos still works cleanly without regressions
    await v.nav("/repos");
    await v.waitRoute("/repos");
    await v.wait("repos-page");
    await v.assertClean("code-to-repos");
  },
});
