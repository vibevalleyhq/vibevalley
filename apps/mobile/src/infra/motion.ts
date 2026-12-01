import { host, reduceMotion } from "nsh";

import { MOTION_ENTER_CLASSES, type MotionTier } from "@vibevalley/protocol/ui";

const envAnimationsDisabled = (): boolean =>
  host.params.noAnimation === true ||
  Reflect.get(globalThis, "__VIBEVALLEY_NO_ANIMATION__") === true ||
  (typeof process !== "undefined" && process.env?.VIBEVALLEY_NO_ANIMATION === "1");

const motionOff = (): boolean => envAnimationsDisabled() || reduceMotion();

export const motionClass = (cls: string): string => (motionOff() ? "" : cls);

export const motionEnter = (tier: MotionTier = "normal"): string => motionClass(MOTION_ENTER_CLASSES[tier]);
