import { describe, expect, test } from "nsh/test";

import { createLayerStack, type LayerKind } from "./layerStack";

function setup() {
  let pending: (() => void)[] = [];
  const stack = createLayerStack((fn) => pending.push(fn));
  const calls: string[] = [];
  const open = (kind: LayerKind, name: string) =>
    stack.open({ kind, name, outside: () => calls.push(`${name}:outside`), escape: () => calls.push(`${name}:escape`) });
  return {
    stack,
    calls,
    open,
    /** The press's dispatch is over. */
    endDispatch: () => {
      const run = pending;
      pending = [];
      for (const fn of run) fn();
    },
  };
}

describe("layer stack", () => {
  test("only the top layer hears a press outside or Escape", () => {
    const { calls, open, endDispatch } = setup();
    const edit = open("edit", "cell-edit");
    const menu = open("floating", "menu");
    expect(edit.pressOutside()).toBe(false);
    expect(edit.escape()).toBe(false);
    expect(menu.escape()).toBe(true);
    endDispatch();
    expect(menu.pressOutside()).toBe(true);
    expect(calls).toEqual(["menu:escape", "menu:outside"]);
  });

  test("one press dismisses one layer even when every sentinel reports it", () => {
    const { calls, open, endDispatch } = setup();
    const selection = open("selection", "cells");
    const edit = open("edit", "cell-edit");
    // The top sentinel reports first and closes its layer; the one under it reports the same press right after.
    expect(edit.pressOutside()).toBe(true);
    edit.close();
    expect(selection.pressOutside()).toBe(false);
    expect(calls).toEqual(["cell-edit:outside"]);
    // The next press reaches the layer that is now on top.
    endDispatch();
    expect(selection.pressOutside()).toBe(true);
    expect(calls).toEqual(["cell-edit:outside", "cells:outside"]);
  });

  test("the lower sentinel reporting first changes nothing", () => {
    const { calls, open } = setup();
    const selection = open("selection", "cells");
    const panel = open("floating", "filters");
    expect(selection.pressOutside()).toBe(false);
    expect(panel.pressOutside()).toBe(true);
    expect(calls).toEqual(["filters:outside"]);
  });

  test("a press a platform popup spent itself does not reach the layer under it", () => {
    const { stack, calls, open } = setup();
    const edit = open("edit", "title");
    const menu = open("floating", "menu");
    stack.spendPress();
    menu.close();
    expect(edit.pressOutside()).toBe(false);
    expect(calls).toEqual([]);
  });

  test("a pane takes Escape but lets presses reach the layer under it", () => {
    const { stack, calls, open } = setup();
    open("edit", "title");
    const pane = stack.open({ kind: "pane", name: "swarm", escape: () => calls.push("swarm:escape") });
    expect(pane.pressOutside()).toBe(false);
    expect(pane.escape()).toBe(true);
    expect(calls).toEqual(["swarm:escape"]);
  });

  test("an edit under a pane still commits on a press outside", () => {
    const { stack, calls, open } = setup();
    const edit = open("edit", "title");
    stack.open({ kind: "pane", name: "swarm", escape: () => calls.push("swarm:escape") });
    expect(edit.escape()).toBe(false);
    expect(edit.pressOutside()).toBe(true);
    expect(calls).toEqual(["title:outside"]);
  });

  test("entries list the open layers bottom first and drop closed ones", () => {
    const { stack, open } = setup();
    const a = open("selection", "rows");
    open("floating", "display");
    expect(stack.entries()).toEqual([
      { kind: "selection", name: "rows" },
      { kind: "floating", name: "display" },
    ]);
    a.close();
    expect(stack.entries()).toEqual([{ kind: "floating", name: "display" }]);
  });
});
