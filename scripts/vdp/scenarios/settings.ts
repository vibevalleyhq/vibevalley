import { defineScenario } from "@vibevalley/vdp";

// Two-level settings: every nav entry is one page (docs/subsystems/setting.md).
const SETTING_SECTIONS = [
  { id: "profile", label: "Profile" },
  { id: "general", label: "General" },
  { id: "appearance", label: "Appearance" },
  { id: "providers", label: "Model Providers" },
  { id: "models", label: "Model routing" },
  { id: "voice", label: "Voice" },
  { id: "memory", label: "Memory" },
  { id: "skills", label: "Skills" },
  { id: "mcp", label: "MCP" },
  { id: "github", label: "GitHub" },
  { id: "chat", label: "Chat channels" },
  { id: "remote", label: "Remote access" },
  { id: "about", label: "Data & About" },
] as const;

export const settingsScenario = defineScenario({
  id: "settings",
  description: "Settings navigation via left rail button and every two-level nav entry, with dark General and Providers samples",
  async run(v) {
    const primaryTheme = v.defaultThemes[0] ?? "light";
    const includeDarkSample = v.defaultThemes.length > 1 && v.defaultThemes.includes("dark");

    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);
    await v.nav("/issues");
    await v.waitRoute("/issues");
    await v.wait("place-settings");
    await v.press("place-settings");
    await v.waitRoute("/settings");

    for (const sec of SETTING_SECTIONS) {
      const route = `/settings/${sec.id}`;
      await v.wait(`settings-section-${sec.id}`);
      await v.press(`settings-section-${sec.id}`);
      await v.waitRoute(route);
      await v.wait("settings-nav");
      await v.assertClean(`settings-${sec.id}-${primaryTheme}`);
      await v.assertLayoutChecks(`settings-${sec.id}-${primaryTheme}`);
      await v.shot(`settings-${sec.id}-${primaryTheme}`, { label: `${sec.label} (${primaryTheme})`, settleMs: 60 });

      if (sec.id === "general" && includeDarkSample) {
        await v.theme("dark");
        await v.assertClean("settings-general-dark");
        await v.assertLayoutChecks("settings-general-dark");
        await v.shot("settings-general-dark", { label: `${sec.label} (dark)`, settleMs: 80 });
        await v.theme(primaryTheme);
      }
    }

    if (includeDarkSample) {
      await v.nav("/settings/providers");
      await v.waitRoute("/settings/providers");
      await v.wait("settings-providers-page");
      await v.theme("dark");
      await v.assertClean("settings-providers-dark");
      await v.assertLayoutChecks("settings-providers-dark");
      await v.shot("settings-providers-dark", { label: "Model Providers (dark)", settleMs: 80 });
      await v.theme(primaryTheme);
    }
  },
});
