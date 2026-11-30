import { expect, test } from "nsh/test";

import "@vibevalley/i18n/catalogs";

import { slashItems, slashQuery } from "./slash";

test("slashQuery reads only a lone /word as a command being typed", () => {
  expect(slashQuery("/")).toBe("");
  expect(slashQuery("/comp")).toBe("comp");
  expect(slashQuery("/deploy-check prod")).toBeUndefined();
  expect(slashQuery("say /compact")).toBeUndefined();
});

test("slashItems lists the chat's own commands first, hides session commands named like them, and ranks prefix matches first", () => {
  const session = [
    { name: "compact", description: "Claude's own compact" },
    { name: "deploy-check", description: "Run the deploy checklist", argumentHint: "<env>" },
    { name: "recap", description: "Recap" },
  ];
  const all = slashItems(session, "");
  expect(all.map((i) => i.name)).toEqual(["compact", "clear", "model", "plan", "deploy-check", "recap"]);
  expect(all[0]?.action).toBe("compact");
  expect(all.find((i) => i.name === "deploy-check")?.action).toBeUndefined();
  expect(slashItems(session, "c").map((i) => i.name)).toEqual(["compact", "clear", "deploy-check", "recap"]);
  expect(slashItems(session, "zzz")).toEqual([]);
});
