import { defineConfig } from "vite-plus";

export default defineConfig({
  // The gate runs these suites beside Rust builds (just pr), so a CPU-bound test needs more than vitest's 5 s default.
  test: { include: ["test/**/*.test.ts"], testTimeout: 30_000 },
  // The types other packages check against (package.json's exports.
  pack: {
    entry: ["src/index.ts", "src/catalog-translator.ts"],
    outDir: "dist",
    clean: true,
    fixedExtension: false,
    dts: { sourcemap: true, emitDtsOnly: true },
  },
  run: { tasks: { build: { command: "vp pack", cache: { input: [{ auto: true }, "!dist/**"] } }, test: "vp test run" } },
});
