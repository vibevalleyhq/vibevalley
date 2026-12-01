// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { Look } from "../agent/shapes.gen";
import type { Missing } from "../setting/shapes.gen";

export type RuntimeQuota = { left?: number, text: string, };

/**
 * How hard a model thinks before answering, as engines name it; `ModelEntry.effort_levels` lists the ones a model takes.
 */
export const EffortLevelValues = ["minimal", "low", "medium", "high", "xhigh", "max"] as const;
/**
 * How hard a model thinks before answering, as engines name it; `ModelEntry.effort_levels` lists the ones a model takes.
 */
export type EffortLevel = (typeof EffortLevelValues)[number];

export type RuntimePreset = { id: string, label: string, blurb: string, look: Look, };

export const RuntimeCapabilityValues = ["listModels", "accountUsage", "checkUpdate", "upgrade", "skills", "mcpServers", "tools", "compact", "codeMode"] as const;
export type RuntimeCapability = (typeof RuntimeCapabilityValues)[number];

/**
 * A session option an agent's profile sets, which a runtime may refuse to take.
 */
export const SessionOptionValues = ["systemPrompt", "appendSystemPrompt", "effort", "disallowedTools", "env", "mcpServers"] as const;
/**
 * A session option an agent's profile sets, which a runtime may refuse to take.
 */
export type SessionOption = (typeof SessionOptionValues)[number];

export type RuntimeSupport = { steer: boolean,
/**
 * The options this runtime refuses, each with why.
 */
refused: { [key in SessionOption]?: string }, capabilities: Array<RuntimeCapability>, inProcess: boolean, inSessionConfig?: boolean, };

export const ViaValues = ["executable", "bundled"] as const;
export type Via = (typeof ViaValues)[number];

export type InstallationAvailable = { "status": "available", via: Via, command: string, version: string | null, };

export type InstallationNotFound = { "status": "not_found", };

export type InstallationChecking = { "status": "checking", };

export type InstallationUnsupported = { "status": "unsupported", reason: string, signInCommand?: string, fix?: Missing, };

/**
 * Told apart by `status`.
 */
export type Installation = InstallationAvailable | InstallationNotFound | InstallationChecking | InstallationUnsupported;

export type ModelEntry = { id: string, name: string, effortLevels: Array<string>, defaultEffort?: string, isDefault: boolean, };

export type UsageWindow = { label: string, usedPercent: number, resetsAt: number | null, };

export type Balance = { currency: string, amount: number, };

export type AccountUsageOk = { "status": "ok", subscription: string | null, windows: Array<UsageWindow>, };

export type AccountUsageBalance = { "status": "balance", provider: string, available: boolean, balances: Array<Balance>, };

export type AccountUsageLoginRequired = { "status": "login_required", };

export type AccountUsageUnavailable = { "status": "unavailable", reason: string, };

/**
 * Told apart by `status`.
 */
export type AccountUsage = AccountUsageOk | AccountUsageBalance | AccountUsageLoginRequired | AccountUsageUnavailable;

export type InventoryEntry = { name: string, description: string, source: string, enabled: boolean, };

export type RuntimeSettings = { enabled: boolean, binPath: string, defaultModel: string, defaultEffort: string, env: { [key in string]: string }, dailyBudget?: number, maxWorking?: number, };

export type RuntimeInfo = { id: string,
/**
 * Execution host id (`"local"` or omitted for the server's own machine).
 */
machineId?: string, preset: RuntimePreset, support: RuntimeSupport, installation: Installation, models: Array<ModelEntry> | null, usage: AccountUsage | null, skills: Array<InventoryEntry> | null, mcpServers: Array<InventoryEntry> | null, tools: Array<InventoryEntry> | null, settings: RuntimeSettings, spentToday?: number, quota?: RuntimeQuota, stop: string, checkedAt: number, };

export type RuntimeRefreshInput = { id: string, };

export type RuntimeSettingUpdateInput = { id: string, enabled: boolean, binPath: string, defaultModel: string, defaultEffort: string, env: { [key in string]: string }, dailyBudget?: number, maxWorking?: number, };

export const McpHostIdValues = ["antigravity", "claude", "codex", "cursor"] as const;
export type McpHostId = (typeof McpHostIdValues)[number];

export const McpTransportKindValues = ["streamableHttp"] as const;
export type McpTransportKind = (typeof McpTransportKindValues)[number];

/**
 * Transport kind reported for third-party host inventories and legacy install detection.
 */
export const McpServerTransportKindValues = ["stdio", "streamableHttp"] as const;
/**
 * Transport kind reported for third-party host inventories and legacy install detection.
 */
export type McpServerTransportKind = (typeof McpServerTransportKindValues)[number];

/**
 * Told apart by `kind`.
 */
export type McpInstallStatus = { "kind": "notInstalled" } | { "kind": "installed", transport: McpServerTransportKind, } | { "kind": "outdated", current: McpServerTransportKind, reason: string, } | { "kind": "unsupported", reason: string, };

export type McpHostInfo = { id: McpHostId, label: string, installed: boolean, configPath?: string, projectRelPath?: string, status: McpInstallStatus, supportsHttp: boolean, httpSnippet?: string, };

export type McpListInput = { repoPath?: string, };

export type McpListResult = { serverName: string, httpUrl?: string, repoPath?: string, legacyGlobalHosts?: Array<McpHostId>, hosts: Array<McpHostInfo>, };

export type McpInstallInput = { host: McpHostId, repoPath?: string, gitExclude?: boolean, };

export type McpUninstallInput = { host: McpHostId, repoPath?: string, cleanupLegacyGlobal?: boolean, };

export type McpServerEntry = { host: McpHostId, name: string, transport: McpServerTransportKind, command?: string, args: Array<string>, env: { [key in string]: string }, url?: string, headers: { [key in string]: string }, enabled: boolean, configPath: string, };

export type McpServerListInput = { host: McpHostId, };

export type McpServerListResult = { host: McpHostId, configPath?: string, servers: Array<McpServerEntry>, };

export type McpServerSaveInput = { host: McpHostId, previousName?: string, name: string, transport: McpServerTransportKind, command?: string, args: Array<string>, env: { [key in string]: string }, url?: string, headers: { [key in string]: string }, enabled: boolean, };

export type McpServerToggleInput = { host: McpHostId, name: string, enabled: boolean, };

export type McpServerRemoveInput = { host: McpHostId, name: string, };
