import { z } from "zod";

import type { Codec } from "../codec";
import { AgentRole } from "../common/schema.gen";
import {
  AgentExecutionMode,
  AgentProblemLevel,
  AgentTemplateSource,
  Build,
  Head,
  OrchestratorLook,
  Outfit,
  PersonaMode,
  Species,
  TemplateCategory,
  Toolset,
} from "./schema.gen";
import type * as T from "./shapes";

export { AgentExecutionMode, Build, Outfit, PersonaMode, Species };

const AgentProblem = z.object({
  field: z.string(),
  level: AgentProblemLevel,
  text: z.string(),
}) satisfies Codec<T.AgentProblem>;

const MCPServerStdio = z.object({
  type: z.literal("stdio"),
  name: z.string(),
  command: z.string(),
  args: z.array(z.string()),
  env: z.record(z.string(), z.string()),
}) satisfies Codec<T.MCPServerStdio>;

const MCPServerHTTP = z.object({
  type: z.literal("http"),
  name: z.string(),
  url: z.string(),
  headers: z.record(z.string(), z.string()),
}) satisfies Codec<T.MCPServerHTTP>;

const MCPServer = z.discriminatedUnion("type", [MCPServerStdio, MCPServerHTTP]) satisfies Codec<T.MCPServer>;

export const Look = z.object({
  species: Species.nullable(),
  outfit: Outfit.nullable(),
  orchestrator: OrchestratorLook.nullable(),
  build: Build,
  head: Head,
  body: z.string(),
  trim: z.string(),
  hat: z.string(),
  eye: z.string(),
  avatar: z.exactOptional(z.string()),
}) satisfies Codec<T.Look>;

const AgentFrom = z.object({ template: z.string(), version: z.number() }) satisfies Codec<T.AgentFrom>;

export const Agent = z.object({
  id: z.string(),
  code: z.string(),
  name: z.string(),
  role: AgentRole,
  mode: AgentExecutionMode,
  duty: z.string(),
  enabled: z.boolean(),
  runtime: z.string(),
  machineId: z.exactOptional(z.string()),
  model: z.string(),
  effort: z.string(),
  persona: z.string(),
  personaMode: PersonaMode,
  skills: z.array(z.string()),
  toolsets: z.array(Toolset),
  mcpServers: z.array(MCPServer),
  disallowedTools: z.array(z.string()),
  env: z.record(z.string(), z.string()),
  workdir: z.string(),
  tags: z.array(z.string()),
  look: Look,
  voice: z.exactOptional(z.string()),
  from: z.exactOptional(AgentFrom),
}) satisfies Codec<T.Agent>;

export const AgentTemplate = z.object({
  id: z.string(),
  version: z.number(),
  role: AgentRole,
  name: z.string(),
  duty: z.string(),
  tags: z.array(z.string()),
  runtime: z.string(),
  model: z.string(),
  effort: z.string(),
  personaMode: PersonaMode,
  look: Look,
  persona: z.string(),
  source: AgentTemplateSource,
  category: z.exactOptional(TemplateCategory),
  style: z.exactOptional(z.string()),
  skills: z.array(z.string()),
  installed: z.array(z.string()),
}) satisfies Codec<T.AgentTemplate>;

export const AgentValidateRequest = z.object({
  agents: z.array(Agent),
}) satisfies Codec<T.AgentValidateRequest>;

export const AgentValidation = z.object({
  id: z.string(),
  problems: z.array(AgentProblem),
}) satisfies Codec<T.AgentValidation>;

export const Skill = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  body: z.string(),
  builtIn: z.exactOptional(z.boolean()),
}) satisfies Codec<T.Skill>;

export const AgentRegisterInput = z.object({
  id: z.exactOptional(z.string()),
  name: z.string(),
  runtime: z.exactOptional(z.string()),
  duty: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  code: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.AgentRegisterInput>;
