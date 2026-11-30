// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const MediaAudioFormat = z.enum(T.MediaAudioFormatValues) satisfies Codec<T.MediaAudioFormat>;
export const MediaPhase = z.enum(T.MediaPhaseValues) satisfies Codec<T.MediaPhase>;
export const MediaAudioMetadataSource = z.enum(T.MediaAudioMetadataSourceValues) satisfies Codec<T.MediaAudioMetadataSource>;
export const MediaInputKind = z.enum(T.MediaInputKindValues) satisfies Codec<T.MediaInputKind>;
export const MediaInputPhase = z.enum(T.MediaInputPhaseValues) satisfies Codec<T.MediaInputPhase>;
export const MediaImageFormat = z.enum(T.MediaImageFormatValues) satisfies Codec<T.MediaImageFormat>;
export const MediaImageJobKind = z.enum(T.MediaImageJobKindValues) satisfies Codec<T.MediaImageJobKind>;
export const MediaUnderstandingStatus = z.enum(T.MediaUnderstandingStatusValues) satisfies Codec<T.MediaUnderstandingStatus>;
export const MediaUnderstandingResultIncompleteReason = z.enum(T.MediaUnderstandingResultIncompleteReasonValues) satisfies Codec<T.MediaUnderstandingResultIncompleteReason>;
export const MediaUnderstandingJobKind = z.enum(T.MediaUnderstandingJobKindValues) satisfies Codec<T.MediaUnderstandingJobKind>;
export const MediaUnderstandingPhase = z.enum(T.MediaUnderstandingPhaseValues) satisfies Codec<T.MediaUnderstandingPhase>;
export const MediaCleanup = z.enum(T.MediaCleanupValues) satisfies Codec<T.MediaCleanup>;
export const MediaSpeechJobKind = z.enum(T.MediaSpeechJobKindValues) satisfies Codec<T.MediaSpeechJobKind>;
export const JobKind = z.enum(T.JobKindValues) satisfies Codec<T.JobKind>;
export const LibraryOriginKind = z.enum(T.LibraryOriginKindValues) satisfies Codec<T.LibraryOriginKind>;
export const LibraryFileKind = z.enum(T.LibraryFileKindValues) satisfies Codec<T.LibraryFileKind>;
export const LibrarySort = z.enum(T.LibrarySortValues) satisfies Codec<T.LibrarySort>;

export const MediaSummary = z.object({
  activeCount: z.number(),
  activeIds: z.array(z.string()),
}) satisfies Codec<T.MediaSummary>;

export const MediaAudioAccountRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.MediaAudioAccountRequest>;

export const MediaSpeakersRequestSpeakers = z.object({
  id: z.string(),
  voice: z.string(),
}) satisfies Codec<T.MediaSpeakersRequestSpeakers>;

export const MediaSpeakersRequestSegments = z.object({
  speaker: z.string(),
  text: z.string(),
}) satisfies Codec<T.MediaSpeakersRequestSegments>;

export const MediaSpeakersRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  speakers: z.array(MediaSpeakersRequestSpeakers),
  segments: z.array(MediaSpeakersRequestSegments),
  format: MediaAudioFormat,
}) satisfies Codec<T.MediaSpeakersRequest>;

export const MediaVoiceDesignRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  text: z.string(),
  instruction: z.string(),
  format: MediaAudioFormat,
}) satisfies Codec<T.MediaVoiceDesignRequest>;

export const MediaAudioVoice = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<T.MediaAudioVoice>;

export const MediaAudioSegment = z.object({
  speaker: z.string(),
  text: z.string(),
  start: z.number(),
  end: z.number(),
}) satisfies Codec<T.MediaAudioSegment>;

export const MediaAudioMetadata = z.object({
  source: MediaAudioMetadataSource,
  sampleRate: z.exactOptional(z.number()),
  duration: z.exactOptional(z.number()),
  channels: z.exactOptional(z.number()),
  bitDepth: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAudioMetadata>;

export const MediaAudioUsage = z.object({
  inputCharacters: z.exactOptional(z.number()),
  promptTokens: z.exactOptional(z.number()),
  completionTokens: z.exactOptional(z.number()),
  totalTokens: z.exactOptional(z.number()),
  inputAudioSeconds: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAudioUsage>;

export const MediaInputReference = z.object({
  id: z.string(),
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
}) satisfies Codec<T.MediaInputReference>;

export const MediaInputRequest = z.object({
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
}) satisfies Codec<T.MediaInputRequest>;

export const MediaInput = z.object({
  id: z.string(),
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  phase: MediaInputPhase,
  hash: z.string().nullable(),
  createdAt: z.number(),
  expiresAt: z.number(),
  canDelete: z.boolean(),
}) satisfies Codec<T.MediaInput>;

export const MediaImageRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  format: MediaImageFormat,
  width: z.number(),
  height: z.number(),
  seed: z.exactOptional(z.number()),
  steps: z.exactOptional(z.number()),
  guidance: z.exactOptional(z.number()),
  negativePrompt: z.exactOptional(z.string()),
  enhance: z.boolean(),
  watermark: z.boolean(),
}) satisfies Codec<T.MediaImageRequest>;

export const MediaImageUsage = z.object({
  images: z.number(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.MediaImageUsage>;

export const MediaUnderstandingAuthorization = z.object({
  channel: z.string(),
  expiresAt: z.number(),
}) satisfies Codec<T.MediaUnderstandingAuthorization>;

export const MediaUnderstandingResultUsage = z.object({
  inputTokens: z.number(),
  outputTokens: z.number(),
  totalTokens: z.number(),
}) satisfies Codec<T.MediaUnderstandingResultUsage>;

export const MediaUnderstandingResult = z.object({
  model: z.string(),
  text: z.string(),
  status: MediaUnderstandingStatus,
  incompleteReason: MediaUnderstandingResultIncompleteReason.nullable(),
  usage: MediaUnderstandingResultUsage,
}) satisfies Codec<T.MediaUnderstandingResult>;

export const MediaSpeechRequest = z.object({
  id: z.string(),
  text: z.string(),
  voice: z.string(),
  format: MediaAudioFormat,
  asynchronous: z.exactOptional(z.boolean()),
  streaming: z.exactOptional(z.boolean()),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.MediaSpeechRequest>;

export const MediaJobRequest = z.object({
  id: z.string(),
}) satisfies Codec<T.MediaJobRequest>;

export const LibraryListRequest = z.object({
  origin: z.exactOptional(LibraryOriginKind),
  type: z.exactOptional(LibraryFileKind),
  text: z.exactOptional(z.string()),
  sort: z.exactOptional(LibrarySort),
}) satisfies Codec<T.LibraryListRequest>;

export const LibraryAddRequest = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
}) satisfies Codec<T.LibraryAddRequest>;

export const MediaInputAdoptInput = z.object({
  attachment: z.string(),
}) satisfies Codec<T.MediaInputAdoptInput>;

export const LibraryItemDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.LibraryItemDeleteInput>;
