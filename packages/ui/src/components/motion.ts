/** Shared tiered motion durations (ms) enforced across desktop (`apps/mac/ui`) and mobile (`apps/mobile`). */
export type MotionTier = "fast" | "normal" | "slow";

export const MOTION_DURATIONS: Readonly<Record<MotionTier, number>> = {
  fast: 120,
  normal: 180,
  slow: 280,
};

export const MOTION_ENTER_CLASSES: Readonly<Record<MotionTier, string>> = {
  fast: "transition-transform duration-120 ease-out",
  normal: "transition-opacity duration-180 ease-out",
  slow: "transition-opacity duration-280 ease-out",
};

/** Shared tactile press transition class (always gated through `motionClass`). */
export const TACTILE_PRESS_CLASS = "transition-transform duration-120 ease-out active:scale-95";
