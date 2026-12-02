import "./polyfill";
import { effect, signal } from "nsh";
import { describe, expect, test } from "nsh/test";

import "@vibevalley/i18n/catalogs";

import { createAction, createForm, type RunnerAction } from "./action";

describe("infra/action", () => {
  test("createForm tracks dirty(), skips equal setField writes, validates, submits, and resets", async () => {
    let dataReads = 0;
    let submittedValues: { name: string; count: number } | undefined;
    const alive = signal(true);
    let form!: ReturnType<typeof createForm<{ name: string; count: number }, string>>;

    effect(() => {
      if (!alive()) return;
      form = createForm({
        initialValues: { name: "alpha", count: 1 },
        validate: (v) => (v.name.trim() === "" ? "Name required" : undefined),
        submit: async (values) => {
          submittedValues = values;
          return `saved:${values.name}:${values.count}`;
        },
      });
      effect(() => {
        form.data();
        dataReads += 1;
      });
    });

    expect(dataReads).toBe(1);
    expect(form.dirty()).toBe(false);

    form.setField("name", "alpha");
    expect(dataReads).toBe(1);

    form.setField("name", "  ");
    expect(form.dirty()).toBe(true);
    expect(await form.run()).toBeUndefined();
    expect(form.error()).toBe("Name required");

    form.setField("name", "beta");
    expect(form.error()).toBeUndefined();
    expect(await form.run()).toBe("saved:beta:1");
    expect(submittedValues).toEqual({ name: "beta", count: 1 });

    form.accept({ name: "beta", count: 1 });
    expect(form.dirty()).toBe(false);

    form.setField("count", 5);
    expect(form.dirty()).toBe(true);
    form.reset();
    expect(form.data()).toEqual({ name: "beta", count: 1 });
    expect(form.dirty()).toBe(false);

    alive.set(false);
  });

  test("createAction aborts in-flight work when reactive owner disposes", async () => {
    const alive = signal(true);
    let capturedSignal: AbortSignal | undefined;
    let act!: RunnerAction;
    let resolveGate!: (value: string) => void;
    const gate = new Promise<string>((resolve) => {
      resolveGate = resolve;
    });

    effect(() => {
      if (!alive()) return;
      act = createAction();
    });

    const running = act.run((abortSignal) => {
      capturedSignal = abortSignal;
      return gate;
    });
    expect(act.pending()).toBe(true);
    expect(capturedSignal?.aborted).toBe(false);

    alive.set(false);
    expect(capturedSignal?.aborted).toBe(true);
    resolveGate("done");
    expect(await running).toBeUndefined();
  });
});
