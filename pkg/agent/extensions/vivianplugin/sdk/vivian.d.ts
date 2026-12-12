// Auto-embedded Vivian JS/TS Plugin SDK type declarations (moejs runtime).

export interface ToolContext {
  conversationId?: string;
  taskId?: string;
}

export interface ToolResult {
  text: string;
  isError?: boolean;
}

export interface ToolDefinition<TArgs = Record<string, unknown>> {
  name: string;
  description?: string;
  parameters?: Record<string, unknown>;
  replaySafe?: boolean;
  readOnly?: boolean;
  destructive?: boolean;
  execute(args: TArgs, ctx: ToolContext): ToolResult | string | void;
}

export interface CommandEntry {
  kind: string;
  payload: unknown;
}

export interface CommandResult {
  text?: string;
  sendUserMessage?: string;
  steer?: string;
  followUp?: string;
  entries?: CommandEntry[];
}

export interface CommandContext {
  conversationId?: string;
}

export interface CommandDefinition {
  name: string;
  description?: string;
  usage?: string;
  run(args: string, ctx: CommandContext): CommandResult | string | void;
}

export interface PromptSectionDefinition {
  key?: string;
  content: string;
}

export interface HookOutcome {
  action?: "continue" | "deny" | "park" | "retry";
  reason?: string;
  overridable?: boolean;
  signal?: string;
  untilMs?: number;
  feedback?: unknown;
}

export interface BeforeTurnEvent {
  conversationId: string;
  taskId: string;
  step: number;
  iteration: number;
  prompt: string;
}

export interface ContextEvent {
  conversationId: string;
  step: number;
  messageCount: number;
}

export interface ContextPatch {
  appendSystem?: string;
}

export interface BeforeToolEvent {
  toolCallId: string;
  toolName: string;
  args: Record<string, unknown>;
  isMcp: boolean;
  resolvedNamespace?: string;
  resolvedTool?: string;
  resolvedName?: string;
  resolvedArgs?: Record<string, unknown>;
}

export interface AfterToolEvent extends BeforeToolEvent {
  outputText?: string;
  isError?: boolean;
}

export interface BeforeCompactEvent {
  conversationId: string;
  estimatedTokens: number;
}

export interface AfterRunEvent {
  conversationId: string;
  lastOutput: string;
  maxIterationsReached: boolean;
}

export interface VivianFS {
  readText(relPath: string): string;
  writeText(relPath: string, content: string): void;
  exists(relPath: string): boolean;
  listDir(relPath?: string): Array<{ name: string; isDir: boolean; size: number }>;
}

export interface VivianKV {
  get(key: string): string | null;
  set(key: string, value: string): void;
  delete(key: string): void;
  keys(arg?: Record<string, never>): string[];
}

export interface VivianUI {
  notify(level: "info" | "warn" | "error", message: string): void;
  setStatus(key: string, text: string): void;
  confirm(req: { title: string; message: string }): boolean;
}

export interface VivianLog {
  info(msg: string): void;
  warn(msg: string): void;
  error(msg: string): void;
}

export interface BrowserSnapshot {
  snapshotId: string;
  url: string;
  title: string;
  text: string;
  refCount: number;
}

export interface VivianBrowser {
  navigate(url: string | { url: string }): { url: string; frameId?: string; snapshotId: string };
  snapshot(opts?: { maxNodes?: number }): BrowserSnapshot;
  click(req: { snapshotId: string; ref: string }): { ok: boolean };
  type(req: { snapshotId: string; ref: string; text: string; submit?: boolean }): { ok: boolean };
  press(key: string | { key: string }): { ok: boolean };
  tabs(arg?: Record<string, never>): Array<{ targetId: string; title: string; url: string; attached: boolean }>;
  console(arg?: Record<string, never>): Array<{ level: string; text: string }>;
  network(arg?: Record<string, never>): Array<{ url: string; status?: number; errorText?: string }>;
}

export interface VivianComputer {
  permissions(arg?: Record<string, never>): {
    platform: string;
    screenRecording: boolean;
    accessibility: boolean;
    frontmostApp?: string;
    secureInput: boolean;
  };
  displays(arg?: Record<string, never>): Array<{
    id: number;
    primary: boolean;
    originX: number;
    originY: number;
    width: number;
    height: number;
    scaleFactor: number;
  }>;
  windows(arg?: Record<string, never>): Array<{
    windowId: number;
    ownerName: string;
    title?: string;
    x: number;
    y: number;
    width: number;
    height: number;
  }>;
  axSnapshot(opts?: { maxNodes?: number }): {
    app: string;
    text: string;
    controlCount: number;
  };
  click(req: { displayId?: number; x: number; y: number; button?: string; clicks?: number }): {
    ok: boolean;
    logicalX: number;
    logicalY: number;
  };
  type(text: string | { text: string }): { ok: boolean };
  key(req: { key: string; modifiers?: string[] }): { ok: boolean };
  tripKillSwitch(reason?: string): { tripped: boolean };
}

export interface VivianAPI {
  readonly name: string;
  readonly version: string;
  readonly fs: VivianFS;
  readonly kv: VivianKV;
  readonly ui: VivianUI;
  readonly log: VivianLog;
  readonly browser: VivianBrowser;
  readonly computer: VivianComputer;

  registerTool<TArgs = Record<string, unknown>>(def: ToolDefinition<TArgs>): void;
  registerCommand(def: CommandDefinition): void;
  addSection(def: PromptSectionDefinition): void;

  on(event: "before_turn", handler: (ev: BeforeTurnEvent) => HookOutcome | void): void;
  on(event: "context", handler: (ev: ContextEvent) => ContextPatch | void): void;
  on(event: "before_tool", handler: (ev: BeforeToolEvent) => HookOutcome | void): void;
  on(event: "after_tool", handler: (ev: AfterToolEvent) => HookOutcome | void): void;
  on(event: "before_compact", handler: (ev: BeforeCompactEvent) => HookOutcome | void): void;
  on(event: "after_run", handler: (ev: AfterRunEvent) => HookOutcome | void): void;
}
