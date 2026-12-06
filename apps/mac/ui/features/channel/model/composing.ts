import { computed } from "nsh";
import { z } from "zod";

import {
  type Attachment,
  type ChatMessage,
  type Channel,
  type CollabSlice,
  DEFAULT_ORCHESTRATOR,
  type SayRequest,
  type SessionsSlice,
  type SessionView,
} from "@vibevalley/protocol";
import * as S from "@vibevalley/protocol/schema";

import { createAct } from "../../../infra/act";
import { useOrchestrators } from "../../../infra/agents";
import { api, reasonOf } from "../../../infra/api";
import { attachmentData } from "../../../infra/attachment";
import type { Mark } from "../../../infra/base/typedMarks";
import { followed, useMessage } from "../../../infra/channelFollow";
import { orchestratorMood, useBoardSlice } from "../../../infra/frame";
import { ready, settingsQuery, useAgents, useQuery } from "../../../infra/query";
import { type Accessor, createMemo, createSignal, onSettled } from "../../../infra/solid";
import { defineAtom } from "../../../infra/state/atom";
import { defineIntent, type Intent, type Intents } from "../../../infra/state/intent";
import { defineStored, orFallback } from "../../../infra/state/stored";
import { useSkills } from "../../agent";
import { useNotes } from "../../note";
import { commandNameables, commandOf, type ParsedCommand, runCommand, typedCommand } from "./commands";
import { insertName, type Nameable, nameables, offeredFor, type PickedName, refsFor, spelledOut, typedName, typedRef } from "./mentions";
import { directPeerOf } from "./places";

/** Resolves the active running session id inside `channel` (worker or channel-scoped orchestrator), never crossing channels. */
export function activeChannelStopTarget(sessions: readonly SessionView[] | undefined, channel: Channel | undefined, orchestrator: string): string | undefined {
  if (!sessions || sessions.length === 0) return undefined;
  const activeOrchestratorSession = (agentId: string) =>
    sessions.find(
      (s) =>
        s.role === "orchestrator" &&
        (s.profile === agentId || s.id === agentId) &&
        s.phase._tag === "working" &&
        (channel === undefined || s.channel === undefined || s.channel === channel.id),
    );
  if (channel?.type === "direct") {
    const peer = directPeerOf(channel);
    if (peer) {
      const worker = sessions.find(
        (s) => s.role === "worker" && s.freeUser !== true && s.phase._tag === "working" && (s.id === peer || s.profile === peer || s.channel === channel.id),
      );
      if (worker) return worker.id;
      const orch = activeOrchestratorSession(peer);
      if (orch) return orch.id;
      return undefined;
    }
  }
  if (channel !== undefined) {
    const worker = sessions.find((s) => s.role === "worker" && s.freeUser !== true && s.phase._tag === "working" && s.channel === channel.id);
    if (worker) return worker.id;
  }
  const orch = activeOrchestratorSession(orchestrator);
  if (orch) return orch.id;
  if (channel === undefined && ["thinking", "speaking"].includes(orchestratorMood([...sessions], orchestrator))) {
    return orchestrator;
  }
  return undefined;
}

export type Said = Omit<SayRequest, "sendKey">;

const arrived = (key: string, messages: readonly Pick<ChatMessage, "sendKey">[]) => messages.some((m) => m.sendKey === key);

export const chatSay = defineIntent<Said, void>({
  send: (body, key) => api.channel.message.send({ ...body, sendKey: key }),
  confirmed: (intent) => arrived(intent.key, followed.get(intent.input.id).messages),
  watch: (body, changed) => followed.subscribe(body.id, changed),
});

const knownAttachments = new Map<string, Attachment>();

export function rememberAttachment(file: Attachment) {
  knownAttachments.set(file.id, file);
  const oldest = knownAttachments.size > 100 ? knownAttachments.keys().next().value : undefined;
  if (oldest !== undefined) knownAttachments.delete(oldest);
}

export interface PendingLine {
  readonly key: string;
  readonly text: string;
  readonly replyTo?: number;
  readonly attachments: readonly Attachment[];
  readonly state: "sending" | "failed";
  readonly reason?: string;
}

export function pendingLines(
  says: readonly Intent<Said, void>[],
  channel: string | undefined,
  messages: readonly Pick<ChatMessage, "sendKey">[],
): PendingLine[] {
  if (!channel) return [];
  return says
    .filter((s) => s.input.id === channel && !arrived(s.key, messages))
    .map((s) => {
      const attachments = (s.input.attachments ?? []).map((id) => knownAttachments.get(id)).filter((f): f is Attachment => f !== undefined);
      const base = { key: s.key, text: s.input.text, attachments, ...(s.input.replyTo !== undefined ? { replyTo: s.input.replyTo } : {}) };
      return s.phase === "failed" ? { ...base, state: "failed", reason: s.fault.reason } : { ...base, state: "sending" };
    });
}

export interface ComposerWays {
  readonly target: () => Omit<SayRequest, "text" | "sendKey">;
  readonly says: Intents<Said, void>;
  readonly initial?: string;
  readonly initialPicked?: readonly PickedName[];
  readonly failed: (reason: string) => void;
  readonly told?: (say: string) => void;
  readonly opened?: (path: string) => void;
  readonly edited?: (value: string, at: number) => void;
  readonly pickedChanged?: (picked: readonly PickedName[]) => void;
  readonly sent?: () => void;
}

/** Normalized from full-width IME marks (`、` -> `/`, `＠` -> `@`) via `base/typedMarks.ts`. */
export const chatMarks: readonly Mark[] = ["/", "@"];

interface Trigger {
  readonly kind: "command" | "name" | "ref";
  readonly start: number;
}

const typedTrigger = (kind: Trigger["kind"], value: string, at: number) =>
  kind === "command" ? typedCommand(value, at) : kind === "ref" ? typedRef(value, at) : typedName(value, at);

/** A key the composer may take: what it does with it says whether the input should not (`preventDefault`). */
export interface ComposerKey {
  readonly key: string;
  readonly shiftKey?: boolean;
  readonly isComposing?: boolean;
  readonly preventDefault: () => void;
  readonly stopPropagation: () => void;
}

export function createComposer(
  collab: () => CollabSlice | undefined,
  sessions: () => SessionsSlice | undefined,
  place: (caret: number) => void,
  ways: ComposerWays,
) {
  const [text, setText] = createSignal(ways.initial ?? "");
  const [caret, setCaret] = createSignal(0);
  const [active, setActive] = createSignal(0);
  // `shut` suppresses the autocomplete popup only while the caret stays inside the dismissed trigger span.
  const [menu, setMenu] = createSignal<{ readonly _tag: "open" } | { readonly _tag: "away" } | { readonly _tag: "shut"; readonly at: Trigger }>({
    _tag: "open",
  });
  const [sending, setSending] = createSignal(false);
  let disposed = false;
  onSettled(() => () => {
    disposed = true;
  });
  const commanding = createAct((reason) => {
    if (!disposed) ways.failed(reason);
  });
  const busy = computed(() => sending() || commanding.busy());
  // Names picked from the @ menu, written as `@名字` in the draft and sent as their tokens.
  const [picked, setPicked] = createSignal<readonly PickedName[]>(ways.initialPicked ?? []);
  const updatePicked = (next: readonly PickedName[]) => {
    setPicked(next);
    ways.pickedChanged?.(next);
  };
  const channelOf = (id: string | undefined): Channel | undefined => {
    const all = collab()?.chat?.channels ?? [];
    return id ? all.find((c) => c.id === id) : all.find((c) => c.default);
  };

  const orchestrators = useOrchestrators();
  const agents = useAgents();
  const board = useBoardSlice();
  const notes = useNotes(() => ({}));
  const settings = useQuery(settingsQuery);
  const skills = useSkills();
  const readiness = () => ready(settings, undefined)?.readiness;
  const here = computed(() => channelOf(ways.target().id)?.orchestrator ?? DEFAULT_ORCHESTRATOR);
  const currentNameables = () => nameables(sessions()?.sessions ?? [], orchestrators(), here(), Date.now(), ready(agents, []));
  const intent = (): Said => {
    const raw = text();
    const explicit = picked();
    const seenShown = new Set(explicit.map((p) => p.shown));
    // Fallback for drafts whose `@Name` matches an active teammate/orchestrator even without menu pick history.
    const fallback: PickedName[] = currentNameables()
      .filter((n): n is Nameable & { shown: string } => n.shown !== undefined && n.shown !== n.token && !seenShown.has(n.shown) && raw.includes(n.shown))
      .map((n) => ({ shown: n.shown, token: n.token }));
    return { ...ways.target(), text: spelledOut(raw, [...explicit, ...fallback]).trim() };
  };
  const hidden = (kind: Trigger["kind"], found: { readonly start: number } | undefined) => {
    const m = menu();
    return m._tag === "away" || (m._tag === "shut" && found !== undefined && m.at.kind === kind && m.at.start === found.start);
  };
  const commandTyping = createMemo(() => {
    const c = typedCommand(text(), caret());
    return hidden("command", c) ? undefined : c;
  });
  const typing = createMemo(() => {
    if (channelOf(ways.target().id)?.type === "direct") return undefined;
    const n = typedName(text(), caret());
    return hidden("name", n) ? undefined : n;
  });
  const referring = createMemo(() => {
    const r = typedRef(text(), caret());
    return hidden("ref", r) ? undefined : r;
  });
  /** Read from what was typed, not the signals just set: a menu shut at a trigger the caret has left is forgotten. */
  const moved = (value: string, at: number) =>
    setMenu((m) => {
      if (m._tag === "open") return m;
      if (m._tag === "away") return { _tag: "open" };
      const now = typedTrigger(m.at.kind, value, at);
      return now?.start === m.at.start ? m : { _tag: "open" };
    });
  const offered = createMemo(() => {
    const c = commandTyping();
    if (c) return offeredFor(commandNameables(readiness(), ready(skills, [])), c.query);
    const r = referring();
    if (r) return refsFor(board()?.issues ?? [], ready(notes, []), r.query);
    const t = typing();
    return t ? offeredFor(nameables(sessions()?.sessions ?? [], orchestrators(), here(), Date.now(), ready(agents, [])), t.query) : [];
  });

  const edit = (value: string, at: number) => {
    if (value === "" && picked().length > 0) updatePicked([]);
    setText(value);
    setCaret(at);
    setActive(0);
    moved(value, at);
    ways.edited?.(value, at);
  };

  const choose = (n: Nameable) => {
    const t = commandTyping() ?? referring() ?? typing();
    if (!t) return;
    const shown = n.shown ?? n.token;
    if (shown !== n.token) updatePicked([...picked(), { shown, token: n.token }]);
    const next = insertName(text(), caret(), t.start, shown);
    edit(next.text, next.caret);
    place(next.caret);
  };

  const stopTarget = computed(() => activeChannelStopTarget(sessions()?.sessions, channelOf(ways.target().id), here()));

  const command = async (c: Extract<ParsedCommand, { readonly kind: "builtin" }>) => {
    setSending(true);
    try {
      const done = await commanding.run(() =>
        runCommand(c, { channel: channelOf(ways.target().id), orchestrator: here(), stopTarget: stopTarget(), readiness: readiness() }),
      );
      if (disposed || !done) return;
      edit("", 0);
      if ("open" in done) ways.opened?.(done.open);
      else ways.told?.(done.say);
    } finally {
      setSending(false);
    }
  };

  const send = async () => {
    if (disposed || busy()) return;
    const asked = commandOf(text(), ready(skills, []));
    if (asked?.kind === "builtin" && !((ways.target().attachments?.length ?? 0) !== 0)) return command(asked);
    const body = intent();
    if (!body.text && !((body.attachments?.length ?? 0) !== 0)) return;
    const said: Said =
      asked?.kind === "skill"
        ? {
            ...body,
            id: channelOf(body.id)?.id ?? body.id,
            to: body.to ?? here(),
            command: { name: asked.skill.id, args: asked.args },
          }
        : { ...body, id: channelOf(body.id)?.id ?? body.id };
    edit("", 0);
    ways.sent?.();
    // A failed line says why and offers retry and discard where it sits; the composer does not repeat it.
    ways.says.send(said);
  };

  const onKey = (e: ComposerKey) => {
    if (e.isComposing === true) return;
    const list = offered();
    if (list.length > 0) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        setActive((a) => (a + (e.key === "ArrowDown" ? 1 : list.length - 1)) % list.length);
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        const picked = list.at(Math.min(active(), list.length - 1));
        if (picked) choose(picked);
        return;
      }
      if (e.key === "Escape") {
        // Stop propagation so Escape closes only the autocomplete menu, not an enclosing dialog.
        e.preventDefault();
        e.stopPropagation();
        const c = commandTyping();
        const r = referring();
        const n = typing();
        if (c !== undefined) setMenu({ _tag: "shut", at: { kind: "command", start: c.start } });
        else if (r !== undefined) setMenu({ _tag: "shut", at: { kind: "ref", start: r.start } });
        else if (n !== undefined) setMenu({ _tag: "shut", at: { kind: "name", start: n.start } });
        return;
      }
    }
    if (e.key === "Enter" && e.shiftKey !== true) {
      e.preventDefault();
      void send();
    }
  };

  const hasText = computed(() => {
    const trimmed = text().trim();
    return trimmed !== "" && trimmed !== "@" && trimmed !== "#";
  });
  const hasAttachments = computed(() => (ways.target().attachments?.length ?? 0) > 0);
  const canSend = computed(() => !busy() && (hasText() || hasAttachments()));
  const stoppable = computed(() => stopTarget() !== undefined);

  return {
    text,
    busy,
    active,
    setActive,
    offered,
    edit,
    choose,
    send,
    onKey,
    caret: (at: number) => {
      setCaret(at);
      moved(text(), at);
    },
    blur: () => setMenu({ _tag: "away" }),
    focus: () => setMenu((m) => (m._tag === "away" ? { _tag: "open" } : m)),
    canSend,
    here,
    stopTarget,
    stoppable,
  };
}

const DraftSchema = z.object({
  text: z.exactOptional(z.string()),
  reply: z.exactOptional(z.object({ id: z.string(), number: z.int() })),
  files: orFallback(z.array(S.Attachment), []),
  picked: orFallback(z.array(z.tuple([z.string(), z.string()])), []),
});

type StoredDraft = z.output<typeof DraftSchema>;

export interface Draft {
  readonly text?: string | undefined;
  readonly reply?: { readonly id: string; readonly number: number } | undefined;
  readonly files: readonly Attachment[];
  readonly picked: readonly PickedName[];
}

const noneStored: StoredDraft = { files: [], picked: [] };

const toDraft = (d: StoredDraft): Draft => ({
  ...(d.text !== undefined ? { text: d.text } : {}),
  ...(d.reply !== undefined ? { reply: d.reply } : {}),
  files: d.files,
  picked: d.picked.map(([shown, token]) => ({ shown, token })),
});

const all = defineStored("chat.drafts", z.record(z.string(), DraftSchema), {});

const empty = (d: StoredDraft) => !d.text && !d.reply && d.files.length === 0 && d.picked.length === 0;

const DRAFT_DEBOUNCE_MS = 250;
const bufferedText = new Map<string, string>();
const draftTimers = new Map<string, ReturnType<typeof setTimeout>>();

const withText = (d: StoredDraft, text: string): StoredDraft => {
  if (text === "") {
    const { text: _, ...rest } = d;
    return rest;
  }
  return { ...d, text };
};

const clearDraftTimer = (channel: string) => {
  const timer = draftTimers.get(channel);
  if (timer !== undefined) {
    clearTimeout(timer);
    draftTimers.delete(channel);
  }
};

export const draftOf = (channel: string | undefined): Draft => {
  const stored = (channel ? all.get()[channel] : undefined) ?? noneStored;
  if (channel && bufferedText.has(channel)) {
    return toDraft(withText(stored, bufferedText.get(channel) ?? ""));
  }
  return toDraft(stored);
};

const put = (channel: string, change: (d: StoredDraft) => StoredDraft) => {
  const hasBuffered = bufferedText.has(channel);
  const pending = hasBuffered ? bufferedText.get(channel) : undefined;
  if (hasBuffered) {
    clearDraftTimer(channel);
    bufferedText.delete(channel);
  }
  all.update((a) => {
    const { [channel]: was, ...rest } = a;
    const base = hasBuffered && pending !== undefined ? withText(was ?? noneStored, pending) : (was ?? noneStored);
    const next = change(base);
    if (empty(next)) return was === undefined ? a : rest;
    return { ...rest, [channel]: next };
  });
};

function flushChannelDraft(channel: string) {
  clearDraftTimer(channel);
  if (!bufferedText.has(channel)) return;
  put(channel, (d) => d);
}

function flushDrafts() {
  for (const channel of [...bufferedText.keys()]) {
    flushChannelDraft(channel);
  }
}

if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
  window.addEventListener("pagehide", flushDrafts);
  window.addEventListener("beforeunload", flushDrafts);
}

export const drafts = {
  text: (channel: string, text: string) => {
    bufferedText.set(channel, text);
    clearDraftTimer(channel);
    draftTimers.set(
      channel,
      setTimeout(() => {
        draftTimers.delete(channel);
        flushChannelDraft(channel);
      }, DRAFT_DEBOUNCE_MS),
    );
  },
  picked: (channel: string, picked: readonly PickedName[]) => put(channel, (d) => ({ ...d, picked: picked.map((p): [string, string] => [p.shown, p.token]) })),
  reply: (channel: string, m: ChatMessage | undefined) => put(channel, ({ reply: _, ...d }) => (m ? { ...d, reply: { id: m.id, number: m.number } } : d)),
  add: (channel: string, file: Attachment) => {
    rememberAttachment(file);
    put(channel, (d) => ({ ...d, files: [...d.files.filter((f) => f.id !== file.id), file] }));
  },
  drop: (channel: string, id: string) => put(channel, (d) => ({ ...d, files: d.files.filter((f) => f.id !== id) })),
  clear: (channel: string) => {
    for (const file of draftOf(channel).files) rememberAttachment(file);
    clearDraftTimer(channel);
    bufferedText.delete(channel);
    put(channel, () => noneStored);
  },
  flush: flushDrafts,
};

export function useReplying(channel: Accessor<string | undefined>): Accessor<ChatMessage | undefined> {
  const at = computed(
    () => {
      const id = channel();
      const reply = draftOf(id).reply;
      return id && reply ? { channel: id, ...reply } : undefined;
    },
    { equals: (a, b) => a?.channel === b?.channel && a?.id === b?.id && a?.number === b?.number },
  );
  const message = useMessage(at);
  return () => {
    const m = message();
    return m && m.id === at()?.id && m.deleted === undefined ? m : undefined;
  };
}

const editing = defineAtom<string | undefined>(undefined);
export const editingId = editing.get;
export const setEditingId = editing.set;

/** Words put into a channel's box from outside it (an empty channel's starters); `seq` tells a repeat apart. */
const prefill = defineAtom<{ readonly channel: string; readonly text: string; readonly seq: number } | undefined>(undefined);
export const prefilled = prefill.get;
let prefillSeq = 0;
export const prefillComposer = (channel: string, text: string) => prefill.set({ channel, text, seq: ++prefillSeq });

async function upload(file: File, progress: (percent: number) => void = () => {}): Promise<Attachment> {
  const data = await attachmentData(file);
  const made = await api.attachment.create({ name: file.name || "file", type: file.type || "application/octet-stream", data });
  progress(100);
  return made;
}

export interface Upload {
  readonly key: number;
  readonly channel: string;
  readonly name: string;
  readonly percent: number;
}

const uploads = defineAtom<readonly Upload[]>([]);
let lastUpload = 0;

export const uploadsIn = (channel: string | undefined) => uploads.get().filter((u) => u.channel === channel);

export async function attachFiles(channel: string, files: readonly File[], failed: (reason: string) => void) {
  const one = async (file: File) => {
    const key = ++lastUpload;
    uploads.update((u) => [...u, { key, channel, name: file.name || "file", percent: 0 }]);
    try {
      drafts.add(channel, await upload(file, (percent) => uploads.update((u) => u.map((x) => (x.key === key ? { ...x, percent } : x)))));
    } catch (e) {
      failed(reasonOf(e));
    } finally {
      uploads.update((u) => u.filter((x) => x.key !== key));
    }
  };
  await Promise.all(files.map(one));
}
