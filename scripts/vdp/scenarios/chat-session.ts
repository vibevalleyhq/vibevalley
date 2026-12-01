import { defineScenario } from "@vibevalley/vdp";

export const chatSessionScenario = defineScenario({
  id: "chat-session",
  description: "Workspace chat with the scripted engine: one command in an activity group and the composer footer, light and dark",
  testRuntimes: true,
  async run(v) {
    const primaryTheme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);

    await v.nav("/workspace");
    await v.waitRoute("/workspace");

    const opened = await v.rpc("session.openWorkspace", {
      runtime: "pi",
      permissionMode: "ask",
      title: "Scripted Chat Session",
    });

    await v.rpc("session.send", {
      id: opened.id,
      text: "Run a quick check and report any errors or permission prompts.",
    });

    await v.openPane("chat", { runtime: "pi", sessionId: opened.id });
    await v.wait({ testId: "workspace-chat-pane", view: "workspace-chat" });
    // The scripted turn runs one `echo hi` and answers; give it time to land, then open the group and its command.
    await v.settle(2500);
    const view = "workspace-chat";
    const group = (await v.query({ role: "activity-group", view })).nodes[0]?.testId;
    v.check("chat-activity-group", group !== undefined, group ?? "no activity group in the chat");
    if (group !== undefined) await v.press(group, view);
    await v.settle(300);
    const step = (await v.query({ role: "tool-step", view })).nodes[0]?.testId;
    v.check("chat-single-command", step !== undefined, step ?? "no command step in the group");
    if (step !== undefined) await v.press(step, view);
    await v.settle(300);
    await v.assertClean(`chat-session-${primaryTheme}`);
    await v.assertLayoutChecks(`chat-session-${primaryTheme}`);
    await v.shot(`chat-session-${primaryTheme}`, { label: `Workspace Chat Session (${primaryTheme})`, settleMs: 120 });

    await v.theme("dark");
    await v.assertClean("chat-session-dark");
    await v.assertLayoutChecks("chat-session-dark");
    await v.shot("chat-session-dark", { label: "Workspace Chat Session (dark)", settleMs: 120 });
  },
});
