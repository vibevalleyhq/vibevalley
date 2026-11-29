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
