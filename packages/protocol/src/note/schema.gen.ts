// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const NoteType = z.enum(T.NoteTypeValues) satisfies Codec<T.NoteType>;
export const NoteFileEncoding = z.enum(T.NoteFileEncodingValues) satisfies Codec<T.NoteFileEncoding>;
export const NotePdfPreset = z.enum(T.NotePdfPresetValues) satisfies Codec<T.NotePdfPreset>;
export const SuggestionStatus = z.enum(T.SuggestionStatusValues) satisfies Codec<T.SuggestionStatus>;
export const SuggestionEventKind = z.enum(T.SuggestionEventKindValues) satisfies Codec<T.SuggestionEventKind>;
export const NotePresenceKind = z.enum(T.NotePresenceKindValues) satisfies Codec<T.NotePresenceKind>;
export const EntityKind = z.enum(T.EntityKindValues) satisfies Codec<T.EntityKind>;
export const RelationKind = z.enum(T.RelationKindValues) satisfies Codec<T.RelationKind>;
export const LinkOrigin = z.enum(T.LinkOriginValues) satisfies Codec<T.LinkOrigin>;
export const MediaAnnotationKind = z.enum(T.MediaAnnotationKindValues) satisfies Codec<T.MediaAnnotationKind>;
export const MediaAnnotationSeverity = z.enum(T.MediaAnnotationSeverityValues) satisfies Codec<T.MediaAnnotationSeverity>;
export const MediaAnnotationStatus = z.enum(T.MediaAnnotationStatusValues) satisfies Codec<T.MediaAnnotationStatus>;
export const MediaAnnotationSide = z.enum(T.MediaAnnotationSideValues) satisfies Codec<T.MediaAnnotationSide>;
export const ReviewSyncDirection = z.enum(T.ReviewSyncDirectionValues) satisfies Codec<T.ReviewSyncDirection>;
export const EmbedKind = z.enum(T.EmbedKindValues) satisfies Codec<T.EmbedKind>;
export const EmbedDisplayMode = z.enum(T.EmbedDisplayModeValues) satisfies Codec<T.EmbedDisplayMode>;
export const BaseColumnKind = z.enum(T.BaseColumnKindValues) satisfies Codec<T.BaseColumnKind>;
export const BaseViewKind = z.enum(T.BaseViewKindValues) satisfies Codec<T.BaseViewKind>;
export const BaseSummaryOp = z.enum(T.BaseSummaryOpValues) satisfies Codec<T.BaseSummaryOp>;
export const BaseFilterOp = z.enum(T.BaseFilterOpValues) satisfies Codec<T.BaseFilterOp>;
export const BaseFilterConjunction = z.enum(T.BaseFilterConjunctionValues) satisfies Codec<T.BaseFilterConjunction>;
export const BaseGalleryAspectRatio = z.enum(T.BaseGalleryAspectRatioValues) satisfies Codec<T.BaseGalleryAspectRatio>;
export const BaseGalleryFit = z.enum(T.BaseGalleryFitValues) satisfies Codec<T.BaseGalleryFit>;
export const BaseGalleryCardSize = z.enum(T.BaseGalleryCardSizeValues) satisfies Codec<T.BaseGalleryCardSize>;
export const BaseTemplateKind = z.enum(T.BaseTemplateKindValues) satisfies Codec<T.BaseTemplateKind>;
export const BaseMutateOp = z.enum(T.BaseMutateOpValues) satisfies Codec<T.BaseMutateOp>;
