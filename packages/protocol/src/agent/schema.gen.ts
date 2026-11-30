// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { AgentRole } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const AgentProblemLevel = z.enum(T.AgentProblemLevelValues) satisfies Codec<T.AgentProblemLevel>;
export const PersonaMode = z.enum(T.PersonaModeValues) satisfies Codec<T.PersonaMode>;
export const Toolset = z.enum(T.ToolsetValues) satisfies Codec<T.Toolset>;
export const Species = z.enum(T.SpeciesValues) satisfies Codec<T.Species>;
export const Outfit = z.enum(T.OutfitValues) satisfies Codec<T.Outfit>;
export const Build = z.enum(T.BuildValues) satisfies Codec<T.Build>;
export const Head = z.enum(T.HeadValues) satisfies Codec<T.Head>;
export const OrchestratorLook = z.enum(T.OrchestratorLookValues) satisfies Codec<T.OrchestratorLook>;
export const AgentExecutionMode = z.enum(T.AgentExecutionModeValues) satisfies Codec<T.AgentExecutionMode>;
export const AgentTemplateSource = z.enum(T.AgentTemplateSourceValues) satisfies Codec<T.AgentTemplateSource>;
export const TemplateCategory = z.enum(T.TemplateCategoryValues) satisfies Codec<T.TemplateCategory>;

export const AgentProblem = z.object({
  field: z.string(),
  level: AgentProblemLevel,
  text: z.string(),
}) satisfies Codec<T.AgentProblem>;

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

export const AgentFrom = z.object({
  template: z.string(),
  version: z.number(),
}) satisfies Codec<T.AgentFrom>;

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

export const AgentDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.AgentDeleteInput>;

export const AgentRegisterInput = z.object({
  id: z.exactOptional(z.string()),
  name: z.string(),
  runtime: z.exactOptional(z.string()),
  duty: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  code: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.AgentRegisterInput>;

export const AgentTemplateInstallInput = z.object({
  id: z.string(),
  runtime: z.exactOptional(z.string()),
}) satisfies Codec<T.AgentTemplateInstallInput>;

export const AgentTemplateUpdateInput = z.object({
  agent: z.string(),
}) satisfies Codec<T.AgentTemplateUpdateInput>;

export const AgentTemplateAddInput = z.object({
  path: z.string(),
}) satisfies Codec<T.AgentTemplateAddInput>;

export const SkillDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SkillDeleteInput>;
