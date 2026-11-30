import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { McpHostId, McpHostInfo, McpListResult } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

const REPO_A = "/tmp/work/repos/alpha";
const REPO_B = "/tmp/work/repos/beta";

function makeHosts(repoPath: string): McpHostInfo[] {
  return [
    {
      id: "antigravity",
      label: "Antigravity",
      installed: true,
      configPath: `${repoPath}/.gemini/settings.json`,
      projectRelPath: ".gemini/settings.json",
      status: { kind: "notInstalled" },
      supportsHttp: true,
      httpSnippet: '{"mcpServers":{"vibevalley":{"httpUrl":"http://127.0.0.1:8790/mcp"}}}',
    },
    {
      id: "claude",
      label: "Claude Code",
      installed: true,
      configPath: `${repoPath}/.mcp.json`,
      projectRelPath: ".mcp.json",
      status: { kind: "installed", transport: "streamableHttp" },
      supportsHttp: true,
      httpSnippet: '{"mcpServers":{"vibevalley":{"type":"http","url":"http://127.0.0.1:8790/mcp"}}}',
    },
    {
      id: "codex",
      label: "Codex",
      installed: true,
      configPath: `${repoPath}/.codex/config.toml`,
      projectRelPath: ".codex/config.toml",
      status: { kind: "outdated", current: "stdio", reason: "transport differs: legacy stdio entry must be upgraded to streamableHttp" },
      supportsHttp: true,
      httpSnippet: '[mcp_servers.vibevalley]\nurl = "http://127.0.0.1:8790/mcp"',
    },
    {
      id: "cursor",
      label: "Cursor",
      installed: false,
      configPath: `${repoPath}/.cursor/mcp.json`,
      projectRelPath: ".cursor/mcp.json",
      status: { kind: "notInstalled" },
      supportsHttp: true,
      httpSnippet: '{"mcpServers":{"vibevalley":{"url":"http://127.0.0.1:8790/mcp"}}}',
    },
  ];
}

test("McpSettingsPage lists project-scoped hosts, installs with gitExclude, cleans legacy global, and copies snippet", async () => {
  setLocale("en");
  let hosts: McpHostInfo[] = makeHosts(REPO_A);
  let legacyGlobalHosts: McpHostId[] = ["claude", "codex"];

  const fake = fakeHost(scenarios.typical, { route: "/settings/integrations/mcp", locale: "en" });
  fake.respond("repo.list", () => [
    {
      name: "alpha",
      path: REPO_A,
      git: true,
      external: false,
      maxSessions: 3,
      pullRequest: { available: false, reason: "no remote" },
    },
    {
      name: "beta",
      path: REPO_B,
      git: true,
      external: false,
      maxSessions: 3,
      pullRequest: { available: false, reason: "no remote" },
    },
  ]);
  fake.respond("runtime.mcp.list", (payload: unknown): McpListResult => {
    const input = (payload ?? {}) as { repoPath?: string };
    const repoPath = input.repoPath ?? REPO_A;
    return {
      serverName: "vibevalley",
      httpUrl: "http://127.0.0.1:8790/mcp",
      repoPath,
      ...(legacyGlobalHosts.length > 0 ? { legacyGlobalHosts } : {}),
      hosts: repoPath === REPO_A ? hosts : makeHosts(repoPath),
    };
  });
  fake.respond("runtime.mcp.install", (payload: unknown) => {
    const input = payload as { host: McpHostId; repoPath?: string; gitExclude?: boolean };
    hosts = hosts.map((h) => (h.id === input.host ? { ...h, status: { kind: "installed", transport: "streamableHttp" } } : h));
    const found = hosts.find((h) => h.id === input.host);
    if (!found) throw new Error("missing host");
    return found;
  });
  fake.respond("runtime.mcp.uninstall", (payload: unknown) => {
    const input = payload as { host: McpHostId; repoPath?: string; cleanupLegacyGlobal?: boolean };
    if (input.cleanupLegacyGlobal === true) {
      legacyGlobalHosts = legacyGlobalHosts.filter((h) => h !== input.host);
    } else {
      hosts = hosts.map((h) => (h.id === input.host ? { ...h, status: { kind: "notInstalled" } } : h));
    }
    const found = hosts.find((h) => h.id === input.host);
    if (!found) throw new Error("missing host");
    return found;
  });

  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    locale: "en-US",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:mcp-host-antigravity") === 1);
  expect(app.count("id:mcp-host-claude")).toBe(1);
  expect(app.count("id:mcp-host-codex")).toBe(1);
  expect(app.count("id:mcp-host-cursor")).toBe(1);
  expect(app.count("id:mcp-refresh")).toBe(1);
  expect(app.count("id:mcp-repo-select")).toBe(1);
  expect(app.count("id:mcp-git-exclude")).toBe(1);
  expect(app.shows("id:mcp-http-endpoint")).toBe(true);
  expect(app.texts().includes("http://127.0.0.1:8790/mcp")).toBe(true);
  expect(app.shows("id:mcp-status-antigravity >> text:Not installed")).toBe(true);
  expect(app.shows("id:mcp-status-claude >> text:Installed (streamableHttp)")).toBe(true);
  expect(app.shows("id:mcp-status-codex >> text:Outdated (stdio)")).toBe(true);
  expect(app.count("id:mcp-legacy-global")).toBe(1);
  expect(app.count("id:mcp-snippet-codex")).toBe(0);
  expect(app.count("id:mcp-path-antigravity")).toBe(0);
  expect(app.texts().filter((line) => line === "Antigravity")).toHaveLength(1);
  expect(app.texts()).not.toContain("Detected");

  await app.press("id:mcp-snippet-toggle-antigravity");
  await fake.pumpUntil(app, () => app.count("id:mcp-snippet-antigravity") === 1);
  expect(app.count("id:mcp-path-antigravity")).toBe(1);
  expect(app.texts().some((line) => line.includes("httpUrl"))).toBe(true);

  await app.press("id:mcp-snippet-toggle-antigravity");
  await fake.pumpUntil(app, () => app.count("id:mcp-snippet-antigravity") === 0);

  await app.press("id:mcp-install-antigravity");
  await fake.pumpUntil(app, () => app.shows("id:mcp-status-antigravity >> text:Installed (streamableHttp)"));
  expect(fake.calls.find((c) => c.op === "runtime.mcp.install")?.payload).toEqual({
    host: "antigravity",
    repoPath: REPO_A,
    gitExclude: true,
  });

  await app.press("id:mcp-uninstall-claude");
  await fake.pumpUntil(app, () => app.shows("id:mcp-status-claude >> text:Not installed"));
  expect(fake.calls.find((c) => c.op === "runtime.mcp.uninstall")?.payload).toEqual({
    host: "claude",
    repoPath: REPO_A,
  });

  await app.press("id:mcp-cleanup-legacy");
  await fake.pumpUntil(app, () => app.count("id:mcp-legacy-global") === 0);
  expect(
    fake.calls
      .filter((c) => c.op === "runtime.mcp.uninstall" && (c.payload as { cleanupLegacyGlobal?: boolean }).cleanupLegacyGlobal === true)
      .map((c) => (c.payload as { host: McpHostId }).host),
  ).toEqual(["claude", "codex"]);

  await app.press("id:mcp-snippet-toggle-codex");
  await fake.pumpUntil(app, () => app.count("id:mcp-copy-codex") === 1);
  await app.press("id:mcp-copy-codex");
  await app.waitUntil(() => (app.clipboard() ?? "").includes("http://127.0.0.1:8790/mcp"));
});
