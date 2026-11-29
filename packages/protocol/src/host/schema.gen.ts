// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const HostPanel = z.enum(T.HostPanelValues) satisfies Codec<T.HostPanel>;
export const HostRailRunningState = z.enum(T.HostRailRunningStateValues) satisfies Codec<T.HostRailRunningState>;
export const HostPaletteMode = z.enum(T.HostPaletteModeValues) satisfies Codec<T.HostPaletteMode>;
export const HostThemeChoice = z.enum(T.HostThemeChoiceValues) satisfies Codec<T.HostThemeChoice>;
export const HostMotionChoice = z.enum(T.HostMotionChoiceValues) satisfies Codec<T.HostMotionChoice>;
export const HostOpeningPhase = z.enum(T.HostOpeningPhaseValues) satisfies Codec<T.HostOpeningPhase>;
export const DesktopConnectionMode = z.enum(T.DesktopConnectionModeValues) satisfies Codec<T.DesktopConnectionMode>;
export const DesktopConnectionSource = z.enum(T.DesktopConnectionSourceValues) satisfies Codec<T.DesktopConnectionSource>;
export const HostSoundName = z.enum(T.HostSoundNameValues) satisfies Codec<T.HostSoundName>;
export const HostIslandTriggerMode = z.enum(T.HostIslandTriggerModeValues) satisfies Codec<T.HostIslandTriggerMode>;
export const HostIslandCompactStyle = z.enum(T.HostIslandCompactStyleValues) satisfies Codec<T.HostIslandCompactStyle>;
export const HostIslandAgentVisibility = z.enum(T.HostIslandAgentVisibilityValues) satisfies Codec<T.HostIslandAgentVisibility>;
export const HostLiveVoicePhase = z.enum(T.HostLiveVoicePhaseValues) satisfies Codec<T.HostLiveVoicePhase>;
export const HostAsrPhase = z.enum(T.HostAsrPhaseValues) satisfies Codec<T.HostAsrPhase>;
export const HostSpeechAudioPhase = z.enum(T.HostSpeechAudioPhaseValues) satisfies Codec<T.HostSpeechAudioPhase>;
