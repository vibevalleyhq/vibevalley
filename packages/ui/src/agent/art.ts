import { ConnectorIDValues, ProviderConnectionAdapterValues, SpeciesValues } from "@vibevalley/protocol";

export const ROLE_AVATARS = [
  "avatar-orchestrator",
  "avatar-fullstack",
  "avatar-architect",
  "avatar-frontend",
  "avatar-backend",
  "avatar-reviewer",
  "avatar-tester",
  "avatar-designer",
  "avatar-product",
  "avatar-scout",
  "avatar-docs",
  "avatar-pages",
  "avatar-slides",
  "avatar-collector",
] as const;

export type RoleAvatarId = (typeof ROLE_AVATARS)[number];

const ROLE_AVATAR_SET: ReadonlySet<string> = new Set<string>(ROLE_AVATARS);

function isRoleAvatarId(value: string): value is RoleAvatarId {
  return ROLE_AVATAR_SET.has(value);
}

const ENGINE_LOGOS = ["antigravity", "claude", "codex", "cursor", "dsh", "grok", "kimi", "opencode", "pi", "vivian"] as const;

type EngineLogoId = (typeof ENGINE_LOGOS)[number];

const ENGINE_LOGO_SET: ReadonlySet<string> = new Set<string>(ENGINE_LOGOS);

function isEngineLogoId(value: string): value is EngineLogoId {
  return ENGINE_LOGO_SET.has(value);
}

export type PortraitDpr = 1 | 2;

export type OrchestratorPortraitKey = "default" | "auntie" | "foreman" | "gardener" | "grandpa" | "robot";

const SPECIES_PORTRAITS: ReadonlySet<string> = new Set<string>([...SpeciesValues, "shiba"]);

const ORCHESTRATOR_PORTRAIT_MAP: ReadonlyMap<string, OrchestratorPortraitKey> = new Map<string, OrchestratorPortraitKey>([
  ["farmer", "default"],
  ["default", "default"],
  ["auntie", "auntie"],
  ["foreman", "foreman"],
  ["gardener", "gardener"],
  ["grandpa", "grandpa"],
  ["robot", "robot"],
]);

const PROVIDER_LOGO_SET: ReadonlySet<string> = new Set<string>(ProviderConnectionAdapterValues);
const CONNECTOR_EMBLEMS: ReadonlySet<string> = new Set<string>(ConnectorIDValues);

/** Builds a `file://` URL for `relPath` inside the host's `assets/` root. */
function assetUrl(dir: string, relPath: string): string {
  return `file://${encodeURI(`${dir.replace(/\/+$/u, "")}/${relPath.replace(/^\/+/u, "")}`)}`;
}

export function roleAvatarUrl(dir: string, avatar: string | undefined, railDpr?: PortraitDpr): string | undefined {
  if (!avatar || !isRoleAvatarId(avatar)) return undefined;
  if (railDpr === 1 || railDpr === 2) return assetUrl(dir, `avatars/rail/${avatar}-${railDpr}x.png`);
  return assetUrl(dir, `avatars/${avatar}.png`);
}

export function speciesPortraitUrl(dir: string, species: string, railDpr?: PortraitDpr): string {
  const key = SPECIES_PORTRAITS.has(species) ? species : "bear";
  if (railDpr === 1 || railDpr === 2) return assetUrl(dir, `avatars/rail/species-${key}-${railDpr}x.png`);
  return assetUrl(dir, `avatars/species-${key}.png`);
}

export function orchestratorPortraitUrl(dir: string, look: string, railDpr?: PortraitDpr): string {
  const key: OrchestratorPortraitKey = ORCHESTRATOR_PORTRAIT_MAP.get(look) ?? "default";
  if (railDpr === 1 || railDpr === 2) return assetUrl(dir, `avatars/rail/manager-${key}-${railDpr}x.png`);
  return assetUrl(dir, `avatars/manager-${key}.png`);
}

export function ownerPortraitUrl(dir: string, railDpr?: PortraitDpr): string {
  if (railDpr === 1 || railDpr === 2) return assetUrl(dir, `avatars/rail/owner-${railDpr}x.png`);
  return assetUrl(dir, "avatars/owner.png");
}

export function engineLogoUrl(dir: string, runtime: string | undefined): string | undefined {
  if (!runtime) return undefined;
  const key = runtime.toLowerCase().replace(/^acp:/u, "");
  return isEngineLogoId(key) ? assetUrl(dir, `engines/${key}.png`) : undefined;
}

export function providerLogoUrl(dir: string, adapter: string | undefined): string | undefined {
  if (!adapter) return undefined;
  const key = adapter.toLowerCase();
  return PROVIDER_LOGO_SET.has(key) ? assetUrl(dir, `providers/${key}.png`) : undefined;
}

export function connectorEmblemUrl(dir: string, id: string): string | undefined {
  return CONNECTOR_EMBLEMS.has(id) ? assetUrl(dir, `engines/connector-${id}.png`) : undefined;
}
