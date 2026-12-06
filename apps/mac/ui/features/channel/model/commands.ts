import { t } from "@vibevalley/i18n";
import type { Channel, Feature, Readiness, Skill } from "@vibevalley/protocol";

import { api, createRequestKey } from "../../../infra/api";
import { fixOf } from "../../../infra/readiness";
import type { Nameable } from "./mentions";
const CommandNames = ["issue", "remember", "stop", "dm", "imagegen"] as const;
type CommandName = (typeof CommandNames)[number];

/** Parsed slash invocation: built-in farm action or a skill from `$VIBEVALLEY_HOME/skills` / library. */
export type ParsedCommand =
  | { readonly kind: "builtin"; readonly name: CommandName; readonly text: string }
  | { readonly kind: "skill"; readonly skill: Skill; readonly args: string };

/** Where a command runs: the place the box writes to, and the orchestrator that looks after it. */
interface CommandPlace {
  readonly channel: Channel | undefined;
  readonly orchestrator: string;
  /** Session id currently active inside `channel` (worker or channel-scoped orchestrator). */
  readonly stopTarget?: string | undefined;
  /** What is set up (SettingsStatus.readiness); unknown while the settings are on their way. */
  readonly readiness: Record<Feature, Readiness> | undefined;
}

/** What came of a command: words to show, or a place to open. */
type CommandDone = { readonly say: string } | { readonly open: string };

/** Whether a command needs words after it (a title, a note, a profile). */
const needsText: Record<CommandName, boolean> = { issue: true, remember: true, stop: false, dm: true, imagegen: true };

// A command that makes something keeps its request key per line until it went through.
const keys = new Map<string, ReturnType<typeof createRequestKey>>();
async function once<T>(line: string, make: (requestKey: string) => Promise<T>): Promise<T> {
  const key = keys.get(line) ?? createRequestKey();
  keys.set(line, key);
  const made = await make(key.now());
  keys.delete(line);
  return made;
}

const run: Record<CommandName, (text: string, at: CommandPlace) => Promise<CommandDone>> = {
  issue: async (title, at) => {
    const repo = at.channel?.repo;
    const made = await once(`issue\n${repo ?? ""}\n${title}`, (requestKey) => api.issue.create({ title, requestKey, ...(repo ? { repo } : {}) }));
    return { say: t("web.channel.commands.done.issue", { n: made.number }) };
  },
  remember: async (text, at) => {
    await once(`remember\n${at.orchestrator}\n${text}`, (requestKey) => api.memory.create({ agent: at.orchestrator, text, requestKey }));
    return { say: t("web.channel.commands.done.remember") };
  },
  stop: async (_text, at) => {
    const target = at.stopTarget ?? at.orchestrator;
    await api.session.stop({ id: target });
    return { say: t("web.channel.commands.done.stop") };
  },
  dm: async (who) => ({ open: `/chat/${await api.channel.direct.create({ agent: who })}` }),
  // The line is said in the place as it is, to the orchestrator there alone: it loads its imagegen skill, and the image is
  // posted back here when it is made.
  imagegen: (text, at) => {
    // Not set up: the line would only come back as a failed task, so the setting that fixes it opens instead.
    const image = at.readiness?.image;
    if (image?.ready === false) return Promise.resolve({ open: fixOf(image.missing).href });
    const channel = at.channel;
    if (channel === undefined) return Promise.reject(new Error(t("web.channel.commands.imagegen.nowhere")));
    return once(`imagegen\n${channel.id}\n${text}`, (sendKey) =>
      api.channel.message.send({ id: channel.id, text: `/imagegen ${text}`, to: at.orchestrator, sendKey }),
    ).then(() => ({ say: t("web.channel.commands.done.imagegen") }));
  },
};

/** The commands as the menu offers them, like names: /issue, /stop, plus user/built-in skills. */
export const commandNameables = (readiness: Record<Feature, Readiness> | undefined, skills: readonly Skill[] = []): Nameable[] => {
  const builtins: Nameable[] = CommandNames.map((name) => {
    const image = readiness?.image;
    const note =
      name === "imagegen" && image?.ready === false
        ? t("web.channel.commands.imagegen.notReady", { why: fixOf(image.missing).words })
        : t(`web.channel.commands.${name}.note`);
    return { token: `/${name}`, name: t(`web.channel.commands.${name}.name`), note, args: t(`web.channel.commands.${name}.args`) };
  });
  const taken = new Set<string>(CommandNames);
  const skillItems: Nameable[] = [];
  for (const s of skills) {
    if (taken.has(s.id)) continue;
    taken.add(s.id);
    skillItems.push({
      token: `/${s.id}`,
      name: s.name,
      note: s.description || t("web.channel.commands.skillNote"),
      args: t("web.channel.commands.skillArgs"),
    });
  }
  return [...builtins, ...skillItems];
};

/** The command being typed: / first in the box, the caret still in its word. */
export function typedCommand(text: string, caret: number) {
  if (!text.startsWith("/") || caret < 1) return undefined;
  const word = text.slice(1, caret);
  return /^[a-zA-Z0-9_-]*$/u.test(word) ? { start: 0, query: word } : undefined;
}

/** A line that is a command or skill invocation; any other line, /usr/bin too, is said as it is. */
export function commandOf(line: string, skills: readonly Skill[] = []): ParsedCommand | undefined {
  const m = /^\/([a-zA-Z0-9_-]+)(?:\s+([\s\S]*))?$/u.exec(line.trim());
  if (!m) return undefined;
  const token = m[1] ?? "";
  const rest = (m[2] ?? "").trim();
  const builtin = CommandNames.find((n) => n === token);
  if (builtin) return { kind: "builtin", name: builtin, text: rest };
  const lowered = token.toLowerCase();
  const skill = skills.find((s) => s.id.toLowerCase() === lowered) ?? skills.find((s) => s.name.toLowerCase() === lowered);
  return skill ? { kind: "skill", skill, args: rest } : undefined;
}

/** Runs a built-in command; one that needs words and has none is refused here, before the server is asked. */
export async function runCommand(command: { readonly name: CommandName; readonly text: string }, at: CommandPlace): Promise<CommandDone> {
  if (needsText[command.name] && !command.text) throw new Error(t(`web.channel.commands.${command.name}.needs`));
  return run[command.name](command.text, at);
}
