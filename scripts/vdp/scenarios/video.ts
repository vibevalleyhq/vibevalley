import { defineScenario } from "@vibevalley/vdp";

export const videoScenario = defineScenario({
  id: "video",
  description: "Video Workbench (/video) single-row gallery topbar & decluttered studio view in Light/Dark themes",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.nav("/video");
      await v.waitRoute("/video");
      await v.wait("video-page");
      await v.wait("video-empty-new-btn");
      await v.assertClean(`video-gallery-${theme}`);
      await v.assertLayoutChecks(`video-gallery-${theme}`);
      await v.shot(`video-gallery-${theme}`, { label: `Video Gallery (${theme})`, settleMs: 600 });
    }

    // Open a Dolly TSX project if available in catalog and capture Studio view in Light & Dark themes.
    const found = await v.query({ testId: "video-card-P001-basic" });
    if (found.nodes.length > 0) {
      await v.theme("light");
      await v.press("video-card-P001-basic");
      await v.wait("video-gallery-btn");
      await v.assertClean("video-studio-light");
      await v.assertLayoutChecks("video-studio-light");
      await v.shot("video-studio-light", { label: "Video Studio (light)", settleMs: 1200 });

      await v.theme("dark");
      await v.assertClean("video-studio-dark");
      await v.assertLayoutChecks("video-studio-dark");
      await v.shot("video-studio-dark", { label: "Video Studio (dark)", settleMs: 600 });

      await v.press("video-gallery-btn");
      await v.wait("video-empty-new-btn");
    }
  },
});
