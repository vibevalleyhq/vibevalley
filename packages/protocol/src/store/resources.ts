import type { EntityKind, Op, OpInput, OpResult } from "../index";

export type ResourceTag =
  | { readonly kind: "notes" }
  | { readonly kind: "note"; readonly id: string }
  | { readonly kind: "note-doc"; readonly id: string }
  | { readonly kind: "note-base"; readonly id: string }
  | { readonly kind: "note-links"; readonly entityKind: EntityKind; readonly entityId: string }
  | { readonly kind: "note-suggestions"; readonly id: string }
  | { readonly kind: "note-history"; readonly id: string }
  | { readonly kind: "note-files"; readonly id: string }
  | { readonly kind: "library" }
  | { readonly kind: "agents" }
  | { readonly kind: "agent-templates" }
  | { readonly kind: "repos" }
  | { readonly kind: "providers" }
  | { readonly kind: "provider-voices"; readonly connection: string }
  | { readonly kind: "settings" }
  | { readonly kind: "runtimes" }
  | { readonly kind: "issue-diff"; readonly id: string };

export type EndpointQueryKey = readonly (string | number | boolean | null)[];

/** Typed builders for query cache resource tags. */
export const resourceTag = {
  notes: (): ResourceTag => ({ kind: "notes" }),
  note: (id: string): ResourceTag => ({ kind: "note", id }),
  noteDoc: (id: string): ResourceTag => ({ kind: "note-doc", id }),
  noteBase: (id: string): ResourceTag => ({ kind: "note-base", id }),
  noteLinks: (entityKind: EntityKind, entityId: string): ResourceTag => ({ kind: "note-links", entityKind, entityId }),
  noteSuggestions: (id: string): ResourceTag => ({ kind: "note-suggestions", id }),
  noteHistory: (id: string): ResourceTag => ({ kind: "note-history", id }),
  noteFiles: (id: string): ResourceTag => ({ kind: "note-files", id }),
  noteAll: (id: string): readonly ResourceTag[] => [
    { kind: "note", id },
    { kind: "note-doc", id },
    { kind: "note-base", id },
    { kind: "note-links", entityKind: "note", entityId: id },
    { kind: "note-suggestions", id },
    { kind: "note-history", id },
    { kind: "note-files", id },
  ],
  library: (): ResourceTag => ({ kind: "library" }),
  agents: (): ResourceTag => ({ kind: "agents" }),
  agentTemplates: (): ResourceTag => ({ kind: "agent-templates" }),
  repos: (): ResourceTag => ({ kind: "repos" }),
  providers: (): ResourceTag => ({ kind: "providers" }),
  providerVoices: (connection: string): ResourceTag => ({ kind: "provider-voices", connection }),
  settings: (): ResourceTag => ({ kind: "settings" }),
  runtimes: (): ResourceTag => ({ kind: "runtimes" }),
  issueDiff: (id: string): ResourceTag => ({ kind: "issue-diff", id }),
} as const;

/** Canonical string key for a typed `ResourceTag`, used for O(1) invalidation matching without prefix collisions. */
export function resourceTagKey(tag: ResourceTag): string {
  switch (tag.kind) {
    case "notes":
    case "library":
    case "agents":
    case "agent-templates":
    case "repos":
    case "providers":
    case "settings":
    case "runtimes":
      return tag.kind;
    case "note":
    case "note-doc":
    case "note-base":
    case "note-suggestions":
    case "note-history":
    case "note-files":
    case "issue-diff":
      return `${tag.kind}:${tag.id}`;
    case "note-links":
      return `${tag.kind}:${tag.entityKind}:${tag.entityId}`;
    case "provider-voices":
      return `${tag.kind}:${tag.connection}`;
  }
}

/** True when any tag declared on a cached query intersects the set of invalidated tags. */
export function tagsOverlap(entryTags: readonly ResourceTag[], invalidated: readonly ResourceTag[]): boolean {
  if (entryTags.length === 0 || invalidated.length === 0) return false;
  const wanted = new Set(invalidated.map(resourceTagKey));
  return entryTags.some((tag) => wanted.has(resourceTagKey(tag)));
}

function dedupeTags(tags: readonly ResourceTag[]): readonly ResourceTag[] {
  if (tags.length <= 1) return tags;
  const seen = new Set<string>();
  const out: ResourceTag[] = [];
  for (const tag of tags) {
    const key = resourceTagKey(tag);
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(tag);
  }
  return out;
}

function normalizeJsonValue(value: unknown): unknown {
  if (value === null || typeof value !== "object") return value;
  if (Array.isArray(value)) return value.map(normalizeJsonValue);
  const sorted: Record<string, unknown> = {};
  for (const [key, field] of Object.entries(value).toSorted(([a], [b]) => a.localeCompare(b))) {
    if (field !== undefined) {
      sorted[key] = normalizeJsonValue(field);
    }
  }
  return sorted;
}

/** Stable JSON serialization of an endpoint input with sorted object keys and omitted `undefined` fields. */
export function canonicalizeInput(input: unknown): string {
  if (input === undefined) return "";
  return JSON.stringify(normalizeJsonValue(input));
}

/** Canonical query cache key derived strictly from the protocol op name and normalized input. */
export function endpointQueryKey<O extends Op>(op: O, input: OpInput<O>): EndpointQueryKey {
  if (input === undefined) return [op];
  return [op, canonicalizeInput(input)];
}

type ReadTagTable = {
  readonly [O in Op]?: (input: OpInput<O>) => readonly ResourceTag[];
};

type WriteTagTable = {
  readonly [O in Op]?: (input: OpInput<O>, result: OpResult<O> | undefined) => readonly ResourceTag[];
};

function noteFilePathTags(id: string, paths: readonly string[]): ResourceTag[] {
  const tags: ResourceTag[] = [resourceTag.note(id), resourceTag.notes(), resourceTag.noteFiles(id)];
  for (const path of paths) {
    if (path === "structure/doc.json") {
      tags.push(resourceTag.noteDoc(id), resourceTag.noteLinks("note", id));
    } else if (path === "structure/base.json") {
      tags.push(resourceTag.noteBase(id));
    }
  }
  return tags;
}

const READ_TAGS: ReadTagTable = {
  "note.list": () => [resourceTag.notes()],
  "note.get": (input) => [resourceTag.note(input.id)],
  "note.content.get": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.doc.view": (input) => [resourceTag.noteDoc(input.id)],
  "note.base.view": (input) => [resourceTag.noteBase(input.id)],
  "note.link.list": (input) => [resourceTag.noteLinks(input.entityKind, input.entityId)],
  "entity.link.list": (input) => [resourceTag.noteLinks(input.entityKind, input.entityId)],
  "note.suggestion.list": (input) => [resourceTag.noteSuggestions(input.id)],
  "note.history.list": (input) => [resourceTag.noteHistory(input.id)],
  "note.file.list": (input) => [resourceTag.noteFiles(input.id)],
  "note.file.get": (input) => [resourceTag.noteFiles(input.id)],
  "library.item.list": () => [resourceTag.library()],
  "agent.list": () => [resourceTag.agents()],
  "agent.template.list": () => [resourceTag.agentTemplates()],
  "repo.list": () => [resourceTag.repos()],
  "provider.get": () => [resourceTag.providers()],
  "provider.voice.list": (input) => [resourceTag.providerVoices(input.connection)],
  "setting.get": () => [resourceTag.settings()],
  "runtime.list": () => [resourceTag.runtimes()],
  "issue.diff.get": (input) => [resourceTag.issueDiff(input.id)],
};

const WRITE_TAGS: WriteTagTable = {
  "note.create": (input, result) => [
    resourceTag.notes(),
    ...(result !== undefined ? [resourceTag.note(result.id)] : []),
    ...(input.issue !== undefined && input.issue !== "" ? [resourceTag.noteLinks("issue", input.issue)] : []),
  ],
  "note.update": (input) => [
    resourceTag.note(input.id),
    resourceTag.notes(),
    ...(input.issue !== undefined && input.issue !== "" ? [resourceTag.noteLinks("issue", input.issue)] : []),
  ],
  "note.delete": (input) => [...resourceTag.noteAll(input.id), resourceTag.notes()],
  "note.tree.move": (input) => [resourceTag.note(input.id), resourceTag.notes()],
  "note.version.create": (input) => [resourceTag.note(input.id), resourceTag.notes(), resourceTag.noteHistory(input.id)],
  "note.doc.appendBlock": (input) => [resourceTag.noteDoc(input.id), resourceTag.noteLinks("note", input.id)],
  "note.doc.applyOps": (input) => [resourceTag.noteDoc(input.id), resourceTag.noteLinks("note", input.id)],
  "note.file.write": (input) =>
    noteFilePathTags(
      input.id,
      input.files.map((f) => f.path),
    ),
  "note.file.delete": (input) => noteFilePathTags(input.id, [input.path]),
  "note.base.create": (_input, result) => [resourceTag.notes(), ...(result !== undefined ? [resourceTag.note(result.note.id)] : [])],
  "note.base.upsertRow": (input) => [resourceTag.noteBase(input.id), resourceTag.note(input.id), resourceTag.notes()],
  "note.base.mutateRow": (input) => [resourceTag.noteBase(input.id), resourceTag.note(input.id), resourceTag.notes()],
  "note.base.mutateColumn": (input) => [resourceTag.noteBase(input.id)],
  "note.base.mutateView": (input) => [resourceTag.noteBase(input.id)],
  "note.base.runAgentColumn": (input) => [resourceTag.noteBase(input.id)],
  "note.base.syncReview": (input) => [resourceTag.noteBase(input.id)],
  "note.cover.set": (input) => [resourceTag.note(input.id), resourceTag.notes(), resourceTag.noteDoc(input.id), resourceTag.noteFiles(input.id)],
  "note.asset.import": (input) => [resourceTag.note(input.id), resourceTag.notes(), resourceTag.noteDoc(input.id), resourceTag.noteFiles(input.id)],
  "note.annotation.upsert": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.annotation.delete": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.suggestion.create": (input) => [resourceTag.noteSuggestions(input.id)],
  "note.suggestion.reject": (input) => [resourceTag.noteSuggestions(input.id)],
  "note.suggestion.accept": (input) => [
    resourceTag.noteSuggestions(input.id),
    resourceTag.noteDoc(input.id),
    resourceTag.noteLinks("note", input.id),
    resourceTag.note(input.id),
  ],
  "note.history.restore": (input) => [...resourceTag.noteAll(input.id), resourceTag.notes()],
  "note.history.undoOrigin": (input) => [...resourceTag.noteAll(input.id), resourceTag.notes()],
  "note.history.compact": (input) => [...resourceTag.noteAll(input.id), resourceTag.notes()],
  "note.history.fork": (_input, result) => [resourceTag.notes(), ...(result !== undefined ? [resourceTag.note(result.id)] : [])],
  "entity.link.upsert": (input) => [resourceTag.noteLinks(input.source.kind, input.source.id), resourceTag.noteLinks(input.target.kind, input.target.id)],
  "entity.link.delete": (input) => [resourceTag.noteLinks(input.source.kind, input.source.id), resourceTag.noteLinks(input.target.kind, input.target.id)],
  "issue.create": (input) => (input.bodyNoteId !== undefined ? [resourceTag.note(input.bodyNoteId), resourceTag.notes()] : []),
  "library.item.add": () => [resourceTag.library()],
  "library.item.delete": () => [resourceTag.library()],
  "agent.create": () => [resourceTag.agents()],
  "agent.update": () => [resourceTag.agents()],
  "agent.register": () => [resourceTag.agents()],
  "agent.delete": () => [resourceTag.agents()],
  "agent.template.install": () => [resourceTag.agents(), resourceTag.agentTemplates()],
  "agent.template.update": () => [resourceTag.agents()],
  "agent.template.add": () => [resourceTag.agentTemplates()],
  "agent.template.delete": () => [resourceTag.agentTemplates()],
  "repo.create": () => [resourceTag.repos()],
  "repo.mount": () => [resourceTag.repos()],
  "repo.unmount": () => [resourceTag.repos()],
  "provider.update": () => [resourceTag.providers()],
  "provider.verify": () => [resourceTag.providers()],
  "setting.update": () => [resourceTag.settings()],
  "runtime.refresh": () => [resourceTag.runtimes()],
  "runtime.setting.update": () => [resourceTag.runtimes()],
  "runtime.mcp.install": () => [resourceTag.runtimes()],
  "runtime.mcp.uninstall": () => [resourceTag.runtimes()],
};

/** Resource tags read by a protocol query op for automatic tag-based cache invalidation. */
export function endpointReadTags<O extends Op>(op: O, input: OpInput<O>): readonly ResourceTag[] {
  const resolver = READ_TAGS[op];
  return resolver === undefined ? [] : dedupeTags(resolver(input));
}

/** Resource tags mutated by a protocol write op; invalidated automatically after commit. */
export function endpointWriteTags<O extends Op>(op: O, input: OpInput<O>, result?: OpResult<O>): readonly ResourceTag[] {
  const resolver = WRITE_TAGS[op];
  return resolver === undefined ? [] : dedupeTags(resolver(input, result));
}
