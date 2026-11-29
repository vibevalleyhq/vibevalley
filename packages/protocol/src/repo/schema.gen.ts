// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const GitHubAuthMode = z.enum(T.GitHubAuthModeValues) satisfies Codec<T.GitHubAuthMode>;
export const RepoHealthStatus = z.enum(T.RepoHealthStatusValues) satisfies Codec<T.RepoHealthStatus>;
export const RepoHealthReason = z.enum(T.RepoHealthReasonValues) satisfies Codec<T.RepoHealthReason>;
export const PublishPlatform = z.enum(T.PublishPlatformValues) satisfies Codec<T.PublishPlatform>;
export const BranchCheck = z.enum(T.BranchCheckValues) satisfies Codec<T.BranchCheck>;
export const BranchPublicationState = z.enum(T.BranchPublicationStateValues) satisfies Codec<T.BranchPublicationState>;
