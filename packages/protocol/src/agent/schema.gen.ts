// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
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
