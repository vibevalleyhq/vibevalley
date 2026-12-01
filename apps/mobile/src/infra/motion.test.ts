import { reduceMotion } from "nsh";
import { expect, test } from "nsh/test";

import { motionClass, motionEnter } from "./motion";

test("mobile motion gate honors deterministic off-switch (__VIBEVALLEY_NO_ANIMATION__)", () => {
  const prevGlobal: unknown = Reflect.get(globalThis, "__VIBEVALLEY_NO_ANIMATION__");
  try {
    Reflect.deleteProperty(globalThis, "__VIBEVALLEY_NO_ANIMATION__");
    if (!reduceMotion()) {
      expect(motionClass("transition-transform duration-120 ease-out active:translate-y-px")).toBe(
        "transition-transform duration-120 ease-out active:translate-y-px",
      );
      expect(motionEnter("fast")).toBe("transition-transform duration-120 ease-out");
      expect(motionEnter("normal")).toBe("transition-opacity duration-180 ease-out");
      expect(motionEnter("slow")).toBe("transition-opacity duration-280 ease-out");
    }

    Reflect.set(globalThis, "__VIBEVALLEY_NO_ANIMATION__", true);
    expect(motionClass("transition-transform duration-120 ease-out")).toBe("");
    expect(motionEnter("slow")).toBe("");
  } finally {
    if (prevGlobal === undefined) Reflect.deleteProperty(globalThis, "__VIBEVALLEY_NO_ANIMATION__");
    else Reflect.set(globalThis, "__VIBEVALLEY_NO_ANIMATION__", prevGlobal);
  }
});
