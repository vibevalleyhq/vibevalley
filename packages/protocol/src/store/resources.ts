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
  | { readonly kind: "skills" }
  | { readonly kind: "memory"; readonly agent: string }
  | { readonly kind: "repos" }
  | { readonly kind: "repo-languages"; readonly id: string }
  | { readonly kind: "repo-activity"; readonly id: string }
  | { readonly kind: "github" }
  | { readonly kind: "providers" }
  | { readonly kind: "provider-voices"; readonly connection: string }
  | { readonly kind: "settings" }
  | { readonly kind: "runtimes" }
  | { readonly kind: "machines" }
  | { readonly kind: "runtime-mcp" }
  | { readonly kind: "runtime-mcp-servers"; readonly host: string }
  | { readonly kind: "sessions" }
  | { readonly kind: "session-events"; readonly id: string }
  | { readonly kind: "session-approvals"; readonly id: string }
  | { readonly kind: "issues" }
  | { readonly kind: "issue-history" }
  | { readonly kind: "issue-diffs" }
  | { readonly kind: "issue-diff"; readonly id: string }
  | { readonly kind: "issue-conversation"; readonly id: string }
  | { readonly kind: "issue-comments"; readonly id: string }
  | { readonly kind: "issue-timeline"; readonly id: string }
  | { readonly kind: "issue-runs"; readonly id: string }
  | { readonly kind: "issue-github"; readonly id: string }
  | { readonly kind: "issue-digest" }
  | { readonly kind: "issue-triage" }
  | { readonly kind: "issue-retro" }
  | { readonly kind: "voice-verify" };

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
  skills: (): ResourceTag => ({ kind: "skills" }),
  memory: (agent: string): ResourceTag => ({ kind: "memory", agent }),
  repos: (): ResourceTag => ({ kind: "repos" }),
  repoLanguages: (id: string): ResourceTag => ({ kind: "repo-languages", id }),
  repoActivity: (id: string): ResourceTag => ({ kind: "repo-activity", id }),
  github: (): ResourceTag => ({ kind: "github" }),
  providers: (): ResourceTag => ({ kind: "providers" }),
  providerVoices: (connection: string): ResourceTag => ({ kind: "provider-voices", connection }),
  settings: (): ResourceTag => ({ kind: "settings" }),
  runtimes: (): ResourceTag => ({ kind: "runtimes" }),
  machines: (): ResourceTag => ({ kind: "machines" }),
  runtimeMcp: (): ResourceTag => ({ kind: "runtime-mcp" }),
  runtimeMcpServers: (host: string): ResourceTag => ({ kind: "runtime-mcp-servers", host }),
  sessions: (): ResourceTag => ({ kind: "sessions" }),
  sessionEvents: (id: string): ResourceTag => ({ kind: "session-events", id }),
  sessionApprovals: (id: string): ResourceTag => ({ kind: "session-approvals", id }),
  issues: (): ResourceTag => ({ kind: "issues" }),
  issueHistory: (): ResourceTag => ({ kind: "issue-history" }),
  issueDiffs: (): ResourceTag => ({ kind: "issue-diffs" }),
  issueDiff: (id: string): ResourceTag => ({ kind: "issue-diff", id }),
  issueConversation: (id: string): ResourceTag => ({ kind: "issue-conversation", id }),
  issueComments: (id: string): ResourceTag => ({ kind: "issue-comments", id }),
  issueTimeline: (id: string): ResourceTag => ({ kind: "issue-timeline", id }),
  issueRuns: (id: string): ResourceTag => ({ kind: "issue-runs", id }),
  issueGithub: (id: string): ResourceTag => ({ kind: "issue-github", id }),
  issueDigest: (): ResourceTag => ({ kind: "issue-digest" }),
  issueTriage: (): ResourceTag => ({ kind: "issue-triage" }),
  issueRetro: (): ResourceTag => ({ kind: "issue-retro" }),
  voiceVerify: (): ResourceTag => ({ kind: "voice-verify" }),
} as const;

/** Canonical string key for a typed `ResourceTag`, used for O(1) invalidation matching without prefix collisions. */
export function resourceTagKey(tag: ResourceTag): string {
  switch (tag.kind) {
    case "notes":
    case "library":
    case "agents":
    case "agent-templates":
    case "skills":
    case "repos":
    case "github":
    case "providers":
    case "settings":
    case "runtimes":
    case "machines":
    case "runtime-mcp":
    case "sessions":
    case "issues":
    case "issue-history":
    case "issue-diffs":
    case "issue-digest":
    case "issue-triage":
    case "issue-retro":
    case "voice-verify":
      return tag.kind;
    case "note":
    case "note-doc":
    case "note-base":
    case "note-suggestions":
    case "note-history":
    case "note-files":
    case "repo-languages":
    case "repo-activity":
    case "session-events":
    case "session-approvals":
    case "issue-diff":
    case "issue-conversation":
    case "issue-comments":
    case "issue-timeline":
    case "issue-runs":
    case "issue-github":
      return `${tag.kind}:${tag.id}`;
    case "note-links":
      return `${tag.kind}:${tag.entityKind}:${tag.entityId}`;
    case "memory":
      return `${tag.kind}:${tag.agent}`;
    case "provider-voices":
      return `${tag.kind}:${tag.connection}`;
    case "runtime-mcp-servers":
      return `${tag.kind}:${tag.host}`;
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
  "agent.validate": () => [resourceTag.agents()],
  "agent.template.list": () => [resourceTag.agentTemplates()],
  "skill.list": () => [resourceTag.skills()],
  "memory.list": (input) => [resourceTag.memory(input.agent)],
  "memory.recall": (input) => [resourceTag.memory(input.agent)],
  "repo.list": () => [resourceTag.repos()],
  "repo.language.list": (input) => [resourceTag.repoLanguages(input.id)],
  "repo.activity.get": (input) => [resourceTag.repoActivity(input.id)],
  "github.get": () => [resourceTag.github()],
  "provider.get": () => [resourceTag.providers()],
  "provider.voice.list": (input) => [resourceTag.providerVoices(input.connection)],
  "setting.get": () => [resourceTag.settings()],
  "runtime.list": () => [resourceTag.runtimes()],
  "machine.list": () => [resourceTag.machines()],
  "runtime.mcp.list": () => [resourceTag.runtimeMcp()],
  "runtime.mcpServer.list": (input) => [resourceTag.runtimeMcp(), resourceTag.runtimeMcpServers(input.host)],
  "session.list": () => [resourceTag.sessions()],
  "session.event.list": (input) => [resourceTag.sessionEvents(input.id)],
  "session.approval.list": (input) => [resourceTag.sessionApprovals(input.id ?? "")],
  "issue.list": () => [resourceTag.issues()],
  "issue.history.list": () => [resourceTag.issues(), resourceTag.issueHistory()],
  "issue.diff.get": (input) => [resourceTag.issues(), resourceTag.issueDiffs(), resourceTag.issueDiff(input.id)],
  "issue.conversation.get": (input) => [resourceTag.issues(), resourceTag.issueConversation(input.id)],
  "issue.comment.list": (input) => [resourceTag.issues(), resourceTag.issueComments(input.id)],
  "issue.timeline.get": (input) => [resourceTag.issues(), resourceTag.issueTimeline(input.id)],
  "issue.run.list": (input) => [resourceTag.issues(), resourceTag.issueRuns(input.id)],
  "issue.github.list": (input) => [resourceTag.issues(), resourceTag.issueGithub(input.id)],
  "issue.digest.get": () => [resourceTag.issueDigest()],
  "issue.triage.list": () => [resourceTag.issueTriage()],
  "issue.retro.get": () => [resourceTag.issueRetro()],
  "voice.moss.verify": () => [resourceTag.voiceVerify()],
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
  "note.canvas.allocateFrame": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.canvas.drawFlowchart": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.canvas.addSticky": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.canvas.pinImage": (input) => [resourceTag.note(input.id), resourceTag.noteFiles(input.id)],
  "note.canvas.meetingWrapUp": (input, result) => [
    resourceTag.note(input.id),
    resourceTag.notes(),
    resourceTag.noteLinks("note", input.id),
    ...(result !== undefined ? [resourceTag.note(result.docId)] : []),
    ...(result !== undefined && result.createdIssues.length > 0 ? [resourceTag.issues()] : []),
  ],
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
  "issue.create": (input) => [
    resourceTag.issues(),
    resourceTag.issueHistory(),
    resourceTag.issueDigest(),
    resourceTag.issueTriage(),
    ...(input.bodyNoteId !== undefined ? [resourceTag.note(input.bodyNoteId), resourceTag.notes()] : []),
  ],
  "issue.update": (input) => [
    resourceTag.issues(),
    resourceTag.issueHistory(),
    resourceTag.issueDigest(),
    resourceTag.issueTriage(),
    resourceTag.issueTimeline(input.id),
  ],
  "issue.status.update": (input) => [
    resourceTag.issues(),
    resourceTag.issueHistory(),
    resourceTag.issueDigest(),
    resourceTag.issueTriage(),
    resourceTag.issueTimeline(input.id),
  ],
  "issue.review": (input) => [resourceTag.issues(), resourceTag.issueHistory(), resourceTag.issueTimeline(input.id)],
  "issue.delete": (input) => [
    resourceTag.issues(),
    resourceTag.issueHistory(),
    resourceTag.issueDigest(),
    resourceTag.issueTriage(),
    resourceTag.issueTimeline(input.id),
  ],
  "issue.comment.create": (input) => [resourceTag.issueComments(input.id), resourceTag.issueConversation(input.id), resourceTag.issueTimeline(input.id)],
  "issue.comment.delete": (input) => [resourceTag.issueComments(input.id), resourceTag.issueTimeline(input.id)],
  "issue.triage.suggest": () => [resourceTag.issueDigest(), resourceTag.issueTriage()],
  "issue.triage.confirm": () => [resourceTag.issueDigest(), resourceTag.issueTriage(), resourceTag.issues()],
  "issue.triage.dismiss": () => [resourceTag.issueDigest(), resourceTag.issueTriage()],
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
  "skill.create": () => [resourceTag.skills(), resourceTag.agents()],
  "skill.update": () => [resourceTag.skills(), resourceTag.agents()],
  "skill.delete": () => [resourceTag.skills(), resourceTag.agents()],
  "memory.create": (input) => [resourceTag.memory(input.agent)],
  "memory.delete": (input) => [resourceTag.memory(input.agent)],
  "repo.create": () => [resourceTag.repos()],
  "repo.mount": () => [resourceTag.repos()],
  "repo.unmount": () => [resourceTag.repos()],
  "github.refresh": () => [resourceTag.github()],
  "provider.update": () => [resourceTag.providers(), resourceTag.settings()],
  "provider.verify": () => [resourceTag.providers(), resourceTag.settings()],
  "setting.update": () => [resourceTag.settings()],
  "runtime.refresh": () => [resourceTag.runtimes()],
  "runtime.setting.update": () => [resourceTag.runtimes()],
  "runtime.mcp.install": () => [resourceTag.runtimes(), resourceTag.runtimeMcp()],
  "runtime.mcp.uninstall": () => [resourceTag.runtimes(), resourceTag.runtimeMcp()],
  "runtime.mcpServer.save": (input) => [resourceTag.runtimeMcp(), resourceTag.runtimeMcpServers(input.host)],
  "runtime.mcpServer.toggle": (input) => [resourceTag.runtimeMcp(), resourceTag.runtimeMcpServers(input.host)],
  "runtime.mcpServer.remove": (input) => [resourceTag.runtimeMcp(), resourceTag.runtimeMcpServers(input.host)],
  "session.stop": () => [resourceTag.sessions()],
  "session.openWorkspace": () => [resourceTag.sessions()],
  "session.closeWorkspace": () => [resourceTag.sessions()],
  "session.send": () => [resourceTag.sessions()],
  "session.compact": () => [resourceTag.sessions()],
  "session.runCode": () => [resourceTag.sessions()],
  "session.approval.resolve": (input) => [resourceTag.sessionApprovals(input.id)],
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
