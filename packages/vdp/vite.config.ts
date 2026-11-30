import { defineConfig } from "vite-plus";

export default defineConfig({
  // The gate runs these suites beside Rust builds (just pr), so a CPU-bound test needs more than vitest's 5 s default.
  test: { include: ["src/**/*.test.ts"], testTimeout: 30_000 },
  pack: {
    entry: ["src/index.ts"],
    outDir: "dist",
    clean: true,
    fixedExtension: false,
    dts: { sourcemap: true, emitDtsOnly: true },
  },
  run: { tasks: { build: { command: "vp pack", cache: { input: [{ auto: true }, "!dist/**"] } }, test: "vp test run" } },
});
