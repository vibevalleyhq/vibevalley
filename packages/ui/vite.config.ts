import { defineConfig } from "vite-plus";

export default defineConfig({
  test: { include: ["src/**/*.test.ts"], env: { TZ: "Asia/Shanghai" }, testTimeout: 30_000 },
  pack: {
    entry: ["src/index.ts", "src/components/index.ts", "src/widgets/index.ts", "src/agent/index.ts"],
    outDir: "dist",
    clean: true,
    fixedExtension: false,
    dts: { sourcemap: true, emitDtsOnly: true },
  },
  run: { tasks: { build: { command: "vp pack", cache: { input: [{ auto: true }, "!dist/**"] } }, test: "vp test run" } },
});
