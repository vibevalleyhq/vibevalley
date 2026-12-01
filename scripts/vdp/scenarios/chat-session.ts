import { z } from "zod";

import { defineScenario } from "@vibevalley/vdp";

const WorkspaceSessionSchema = z.object({
  id: z.string().min(1),
});

export const chatSessionScenario = defineScenario({
  id: "chat-session",
  description: "Scripted workspace chat session covering streaming, tools, errors, and permissions in light and dark themes",
  async run(v) {
    const primaryTheme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);

    await v.nav("/workspace");
    await v.waitRoute("/workspace");

    const opened = await v.rpc(
      "session.openWorkspace",
      {
        runtime: "scripted",
        permissionMode: "ask",
        title: "Scripted Chat Session",
      },
      WorkspaceSessionSchema,
    );

    await v.rpc("session.send", {
      id: opened.id,
      text: "Run a quick check and report any errors or permission prompts.",
    });

    await v.wait("workspace-chat-pane");
    await v.assertClean(`chat-session-${primaryTheme}`);
    await v.assertLayoutChecks(`chat-session-${primaryTheme}`);
    await v.shot(`chat-session-${primaryTheme}`, { label: `Workspace Chat Session (${primaryTheme})`, settleMs: 120 });

    await v.theme("dark");
    await v.assertClean("chat-session-dark");
    await v.assertLayoutChecks("chat-session-dark");
    await v.shot("chat-session-dark", { label: "Workspace Chat Session (dark)", settleMs: 120 });
  },
});
