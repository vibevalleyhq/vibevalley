import { defineConfig } from "vite-plus";

// The rules read local times of day and their tests are written at UTC+8: every machine,
// CI included, runs the tests there.
export default defineConfig({
  // The gate runs these suites beside Rust builds (just pr), so a CPU-bound test needs more than vitest's 5 s default.
  test: { include: ["src/**/*.test.ts"], env: { TZ: "Asia/Shanghai" }, testTimeout: 30_000 },
  // The types other packages check against (package.json's exports.
  pack: {
    entry: ["src/index.ts", "src/rules/index.ts", "src/schema.ts", "src/api.ts", "src/remote/transport.ts", "src/store/index.ts", "src/ui/index.ts"],
    outDir: "dist",
    clean: true,
    fixedExtension: false,
    dts: { sourcemap: true, emitDtsOnly: true },
  },
  run: { tasks: { build: { command: "vp pack", cache: { input: [{ auto: true }, "!dist/**"] } }, test: "vp test run" } },
});
