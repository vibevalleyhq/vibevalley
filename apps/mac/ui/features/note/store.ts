import { cleanup, effect, signal, untracked, type Accessor } from "nsh";

import { t } from "@vibevalley/i18n";
import type {
  BaseColumnMutateRequest,
  BaseRow,
  BaseRowMutateRequest,
  BaseRunAgentColumnRequest,
  BaseRunAgentColumnResult,
  BaseUpsertRowRequest,
  BaseViewMutateRequest,
  LibraryItem,
  Note,
  NoteFileContent,
  NoteFileWriteItem,
  NoteId,
  NotePresence,
  NotePresenceEvent,
  NoteType,
  NoteViewContext,
  Suggestion,
  SuggestionCreate,
  SuggestionId,
} from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import { api } from "../../infra/api";
import { decodeBase64Utf8 } from "../../infra/attachment";
import { followNotePresence, followSuggestions } from "../../infra/gateway";
import { defineQuery, type QueryClient } from "../../infra/query";
import { noteSuffixOf } from "./html";
import { saveTextFile } from "./views/noteFiles";

/** Live state of whichever note viewer is currently mounted, attached to outgoing chat/reply messages. */
export const activeNoteViewContext = signal<NoteViewContext | undefined>(undefined);

/** Monotonic: consumers react to a bump, never to the number itself. */
export const noteChatFocus = signal(0);

export function clearActiveNoteViewContext(): void {
  activeNoteViewContext.set(undefined);
}

export function useReportViewContext(id: () => NoteId, compute: () => Omit<NoteViewContext, "noteId">) {
  effect(() => {
    const next: NoteViewContext = { noteId: id(), ...compute() };
    activeNoteViewContext.set(next);
  });
  cleanup(() => {
    const ownId = untracked(id);
    if (untracked(activeNoteViewContext)?.noteId === ownId) {
      activeNoteViewContext.set(undefined);
    }
  });
}

interface NoteSuggestionsHandle {
  readonly suggestions: Accessor<readonly Suggestion[]>;
  readonly open: Accessor<readonly Suggestion[]>;
  readonly accept: (suggestion: SuggestionId) => Promise<Suggestion>;
  readonly reject: (suggestion: SuggestionId) => Promise<Suggestion>;
  readonly create: (input: SuggestionCreate) => Promise<Suggestion>;
}

export function useNoteSuggestions(id: () => NoteId): NoteSuggestionsHandle {
  const suggestions = signal<readonly Suggestion[]>([]);

  effect(() => {
    const currentId = id();
    let active = true;
    suggestions.set([]);
    void api.note.suggestion.list({ id: currentId }).then(
      (list) => {
        if (active) suggestions.set(list);
      },
      () => {},
    );
    const stop = followSuggestions(noteId(String(currentId)), (ev) => {
      if (active) suggestions.set(ev.suggestions);
    });
    return () => {
      active = false;
      stop();
    };
  });

  const open = () => suggestions().filter((s) => s.status === "open");

  const accept = async (suggestion: SuggestionId): Promise<Suggestion> => {
    const res = await api.note.suggestion.accept({ id: untracked(id), suggestion });
    suggestions.set(untracked(suggestions).map((s) => (s.id === suggestion ? res : s)));
    return res;
  };

  const reject = async (suggestion: SuggestionId): Promise<Suggestion> => {
    const res = await api.note.suggestion.reject({ id: untracked(id), suggestion });
    suggestions.set(untracked(suggestions).map((s) => (s.id === suggestion ? res : s)));
    return res;
  };

  const create = async (input: SuggestionCreate): Promise<Suggestion> => {
    const res = await api.note.suggestion.create({ id: untracked(id), ...input });
    suggestions.set([...untracked(suggestions), res]);
    return res;
  };

  return { suggestions, open, accept, reject, create };
}

export async function exportNoteDirectory(note: Note, activeVersion?: number): Promise<boolean> {
  const safeName = (note.title.trim() || "note").replace(/[\\/:*?"<>|]/gu, "-");
  const suffix = noteSuffixOf(note);
  if (note.noteType === "doc") {
    const res = await api.note.content.get({
      id: note.id,
      ...(activeVersion !== undefined && activeVersion > 0 ? { version: activeVersion } : {}),
    });
    return saveTextFile(`${safeName}${suffix}`, "text/markdown;charset=utf-8", res.content);
  }
  const listed = await api.note.file.list({ id: note.id });
  const files = await Promise.all(
    listed.files.map(async (f) => {
      try {
        return await api.note.file.get({
          id: note.id,
          path: f.path,
          ...(activeVersion !== undefined && activeVersion > 0 ? { version: activeVersion } : {}),
        });
      } catch {
        return undefined;
      }
    }),
  );
  const bundle = {
    id: note.id,
    title: note.title,
    noteType: note.noteType,
    seq: listed.seq,
    files: files.filter((f): f is NoteFileContent => f !== undefined),
  };
  return saveTextFile(`${safeName}${suffix}`, "application/json;charset=utf-8", `${JSON.stringify(bundle, null, 2)}\n`);
}

const presenceThrottleMs = 100;

interface NotePresenceHandle {
  readonly peers: Accessor<readonly NotePresence[]>;
  readonly publish: (presence: Omit<NotePresence, "updatedAt">) => void;
  readonly clear: (peerId?: string) => void;
}

export function useNotePresence(id: () => NoteId, opts?: { readonly enabled?: () => boolean }): NotePresenceHandle {
  const peers = signal<readonly NotePresence[]>([]);
  const map = new Map<string, NotePresence>();
  let lastSentAt = 0;
  let pending: Omit<NotePresence, "updatedAt"> | undefined;
  let throttleTimer: ReturnType<typeof setTimeout> | undefined;
  let publishedPeerId: string | undefined;
  let activeNoteId = untracked(id);

  const applyEvent = (ev: NotePresenceEvent) => {
    switch (ev._tag) {
      case "Snapshot":
        map.clear();
        for (const p of ev.peers) map.set(p.id, p);
        peers.set([...map.values()]);
        return;
      case "Upsert":
        map.set(ev.peer.id, ev.peer);
        peers.set([...map.values()]);
        return;
      case "Remove":
        if (map.delete(ev.peerId)) peers.set([...map.values()]);
        return;
    }
  };

  const sendUpdate = (targetId: NoteId, presence: Omit<NotePresence, "updatedAt">) => {
    lastSentAt = Date.now();
    publishedPeerId = presence.id;
    void api.note.presence.update({ id: targetId, presence: { ...presence, updatedAt: lastSentAt } }).catch((err: unknown) => {
      console.warn("[note] presence update failed", err);
    });
  };

  const flushPending = () => {
    throttleTimer = undefined;
    if (pending === undefined) return;
    const next = pending;
    pending = undefined;
    sendUpdate(activeNoteId, next);
  };

  const clear = (peerId?: string) => {
    clearTimeout(throttleTimer);
    throttleTimer = undefined;
    pending = undefined;
    const targetPeer = peerId ?? publishedPeerId;
    if (!targetPeer) return;
    if (targetPeer === publishedPeerId) publishedPeerId = undefined;
    void api.note.presence.update({ id: activeNoteId, peerId: targetPeer }).catch((err: unknown) => {
      console.warn("[note] presence clear failed", err);
    });
  };

  const publish = (presence: Omit<NotePresence, "updatedAt">) => {
    const now = Date.now();
    const wait = presenceThrottleMs - (now - lastSentAt);
    if (wait <= 0) {
      clearTimeout(throttleTimer);
      throttleTimer = undefined;
      pending = undefined;
      sendUpdate(activeNoteId, presence);
      return;
    }
    pending = presence;
    throttleTimer ??= setTimeout(flushPending, wait);
  };

  effect(() => {
    const currentId = id();
    const enabled = opts?.enabled ? opts.enabled() : true;
    activeNoteId = currentId;
    map.clear();
    peers.set([]);
    if (!enabled) return;
    const stop = followNotePresence(currentId, applyEvent);
    return () => {
      stop();
      clear();
    };
  });

  cleanup(() => {
    clearTimeout(throttleTimer);
  });

  return { peers, publish, clear };
}

export async function createTypedNote(
  noteType: NoteType,
  title: string,
  opts?: {
    readonly parentId?: NoteId;
    readonly sortOrder?: number;
    readonly channel?: string;
    readonly issue?: string;
    readonly content?: string;
    readonly files?: readonly NoteFileWriteItem[];
  },
): Promise<Note> {
  return api.note.create({
    title,
    noteType,
    ...(opts?.parentId !== undefined ? { parentId: opts.parentId } : {}),
    ...(opts?.sortOrder !== undefined ? { sortOrder: opts.sortOrder } : {}),
    ...(opts?.content !== undefined ? { content: opts.content } : {}),
    ...(opts?.files !== undefined ? { files: [...opts.files] } : {}),
    ...(opts?.channel ? { channel: opts.channel } : {}),
    ...(opts?.issue ? { issue: opts.issue } : {}),
  });
}

export const noteDocQuery = defineQuery({
  key: (id: string) => ["note-doc", id],
  fetch: (id, context) => api.note.doc.view({ id: noteId(id) }, context),
});

export const noteLinksQuery = defineQuery({
  key: (id: string) => ["note-links", "note", id],
  fetch: (id, context) => api.entity.link.list({ entityKind: "note", entityId: id }, context),
});

export const issueLinksQuery = defineQuery({
  key: (id: string) => ["note-links", "issue", id],
  fetch: (id, context) => api.entity.link.list({ entityKind: "issue", entityId: id }, context),
});

interface NoteBaseQueryInput {
  readonly id: string;
  readonly sheetId?: string | undefined;
  readonly viewId?: string | undefined;
  /** The search the server narrows rows, groups and summaries by. */
  readonly query?: string | undefined;
}

export const noteBaseQuery = defineQuery({
  key: (req: NoteBaseQueryInput) => ["note-base", req.id, req.sheetId ?? null, req.viewId ?? null, req.query?.trim() || null],
  fetch: (req, context) =>
    api.note.base.view(
      {
        id: noteId(req.id),
        ...(req.sheetId !== undefined && req.sheetId !== "" ? { sheetId: req.sheetId } : {}),
        ...(req.viewId !== undefined && req.viewId !== "" ? { viewId: req.viewId } : {}),
        ...(req.query?.trim() ? { query: req.query.trim() } : {}),
      },
      context,
    ),
});

/** Shared Base mutation handlers for NotePage, NoteCanvas, and StandaloneNotePage without whole-table locking. */
export function createBaseHostActions(deps: {
  readonly note: () => Note;
  readonly activeSheetId: () => string | undefined;
  readonly queries: QueryClient;
  readonly toast: (msg: string) => void;
}) {
  const invalidateBase = (alsoNotes = false) => {
    const nid = deps.note().id;
    void deps.queries.invalidate({ prefix: ["note-base", nid] });
    if (alsoNotes) void deps.queries.invalidate({ prefix: ["notes"] });
  };

  return {
    upsertRow: async (req: BaseUpsertRowRequest): Promise<void> => {
      await api.note.base.upsertRow(req);
      invalidateBase(true);
    },
    mutateColumn: async (req: BaseColumnMutateRequest): Promise<void> => {
      await api.note.base.mutateColumn(req);
      invalidateBase(false);
    },
    mutateView: async (req: BaseViewMutateRequest): Promise<void> => {
      await api.note.base.mutateView(req);
      invalidateBase(false);
    },
    mutateRow: async (req: BaseRowMutateRequest): Promise<void> => {
      await api.note.base.mutateRow(req);
      invalidateBase(true);
    },
    runAgentColumn: async (req: BaseRunAgentColumnRequest): Promise<BaseRunAgentColumnResult> => {
      const res = await api.note.base.runAgentColumn(req);
      deps.toast(t("web.note.base.agentRanToast", { n: res.executed }));
      invalidateBase(false);
      return res;
    },
    createPageForRow: async (row: BaseRow): Promise<NoteId> => {
      if (row.noteId.trim() !== "") return noteId(row.noteId);
      const baseNote = deps.note();
      const sid = deps.activeSheetId();
      const snap = await api.note.base.upsertRow({
        id: baseNote.id,
        ...(sid !== undefined && sid !== "" ? { sheetId: sid } : {}),
        rowId: row.id,
        cells: {},
      });
      const boundId = snap.rows.find((r) => r.id === row.id)?.noteId?.trim();
      if (boundId) {
        invalidateBase(true);
        return noteId(boundId);
      }
      const firstText = Object.values(row.cells).find((c) => c._tag === "text");
      const title = firstText && firstText._tag === "text" && firstText.value.trim() ? firstText.value.trim() : baseNote.title;
      const made = await api.note.create({ title, noteType: "doc", parentId: baseNote.id, inTree: false });
      invalidateBase(true);
      return made.id;
    },
    setRowInTree: async (targetId: NoteId, inTree: boolean): Promise<void> => {
      await api.note.update({ id: targetId, inTree });
      invalidateBase(true);
    },
  };
}

export const noteFileNameRe = /\.(?:base\.json|canvas\.json|whiteboard\.json|media\.json|md|markdown)$/iu;

function plainTextToDocJson(text: string): string {
  const blocks = text
    .split(/\r?\n\r?\n/u)
    .map((chunk) => chunk.trim())
    .filter(Boolean)
    .map((chunk, i) => ({ id: `b${i + 1}`, type: "prose", text: chunk }));
  return `${JSON.stringify({ version: 1, blocks }, null, 2)}\n`;
}

function inferNoteFile(filename: string, content: string): { readonly title: string; readonly noteType: NoteType; readonly content: string } {
  const trimmed = filename.trim();
  if (/\.base\.json$/iu.test(trimmed)) {
    return { title: trimmed.replace(/\.base\.json$/iu, "") || trimmed, noteType: "base", content };
  }
  if (/\.(?:canvas|whiteboard)\.json$/iu.test(trimmed)) {
    return { title: trimmed.replace(/\.(?:canvas|whiteboard)\.json$/iu, "") || trimmed, noteType: "canvas", content };
  }
  if (/\.media\.json$/iu.test(trimmed)) {
    return { title: trimmed.replace(/\.media\.json$/iu, "") || trimmed, noteType: "media", content };
  }
  return {
    title: trimmed.replace(/\.(?:doc\.md|md|markdown)$/iu, "") || trimmed,
    noteType: "doc",
    content: plainTextToDocJson(content),
  };
}

export function importNoteFile(filename: string, content: string): Promise<Note> {
  const inferred = inferNoteFile(filename, content);
  return api.note.create({
    title: inferred.title,
    noteType: inferred.noteType,
    content: inferred.content,
  });
}

export async function uploadNoteOrMediaEntries(
  entries: readonly { readonly name: string; readonly type: string; readonly data: Promise<string> }[],
  queries: QueryClient,
): Promise<{ readonly lastNote: Note | undefined; readonly lastMedia: LibraryItem | undefined }> {
  let lastMedia: LibraryItem | undefined;
  let lastNote: Note | undefined;
  for (const entry of entries) {
    const data = await entry.data;
    const filename = entry.name.trim() || "file";
    if (noteFileNameRe.test(filename)) {
      lastNote = await importNoteFile(filename, decodeBase64Utf8(data));
    } else {
      const kept = await api.attachment.create({
        name: filename,
        type: entry.type === "" ? "application/octet-stream" : entry.type,
        data,
      });
      lastMedia = await api.library.item.add({ attachment: kept.id });
    }
  }
  if (lastNote !== undefined) {
    await queries.invalidate({ prefix: ["notes"] });
  }
  return { lastNote, lastMedia };
}
