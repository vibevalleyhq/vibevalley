import { reduceMotion, signal } from "nsh";

import type { HostMotionChoice } from "@vibevalley/protocol";
import { MOTION_ENTER_CLASSES, type MotionTier } from "@vibevalley/protocol/ui";

const parseMotion = (value: unknown): HostMotionChoice | undefined => (value === "off" || value === "on" || value === "system" ? value : undefined);

const isTruthyEnvFlag = (raw: string | undefined): boolean => raw === "1" || raw === "true" || raw === "TRUE" || raw === "True";

const envAnimationsDisabled = (): boolean =>
  Reflect.get(globalThis, "__VIBEVALLEY_NO_ANIMATION__") === true || (typeof process !== "undefined" && isTruthyEnvFlag(process.env?.VIBEVALLEY_NO_ANIMATION));

const choice = signal<HostMotionChoice>("system");
let reportMotion: ((next: HostMotionChoice) => void) | undefined;

export const setMotionReporter = (reporter: ((next: HostMotionChoice) => void) | undefined): void => {
  reportMotion = reporter;
};

export const motionChoice = (): HostMotionChoice => choice();

export const applyMotion = (value: unknown): void => {
  const next = parseMotion(value);
  if (next !== undefined) choice.set(next);
};

export const chooseMotion = (next: HostMotionChoice): void => {
  choice.set(next);
  reportMotion?.(next);
};

export const motionOff = (): boolean => {
  if (envAnimationsDisabled()) return true;
  const current = choice();
  return current === "off" || (current === "system" && reduceMotion());
};

export const motionClass = (cls: string): string => (motionOff() ? "" : cls);

export const motionEnter = (tier: MotionTier = "normal"): string => motionClass(MOTION_ENTER_CLASSES[tier]);

export const motionDuration = (ms: number): number => (motionOff() ? 0 : ms);

export const fadeAnimation = (): "fade" | "none" => (motionOff() ? "none" : "fade");

export const popupTransition = (cls: string): string | undefined => (motionOff() ? undefined : cls);
