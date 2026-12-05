import { existsSync } from "node:fs";
import { resolve } from "node:path";

import { defineConfig } from "vite-plus";

const hasNshCli = existsSync(resolve(import.meta.dirname, ".tools/bin/nsh"));
const hasNshTypes = existsSync(resolve(import.meta.dirname, "apps/mac/ui/.nsh/tsconfig.json"));
const hasMobileNshTypes = existsSync(resolve(import.meta.dirname, "apps/mobile/.nsh/tsconfig.json"));

export const refused = {
  bunTest: 'tests run on vitest, not bun. Fix: import { describe, expect, it } from "vite-plus/test". See docs/subsystems/foundation.md',
};

export default defineConfig({
  defaultPackage: "./apps/site",
  run: {
    tasks: {
      "scripts:test": { command: "vp test run", cache: false },
      "docs:verify": [
        "vpx scripts/docs/skills.ts",
        "vpx scripts/docs/doc-links.ts",
        "vpx scripts/docs/stale-names.ts",
        "vpx scripts/docs/glossary.ts",
        "vpx scripts/gen/i18n.ts check",
        "vpx scripts/gen/capabilities.ts --check",
        "vpx scripts/gen/primitives.ts --check",
        "vpx scripts/gen/icons.ts --check",
        "vpx scripts/gen/tokens.ts --check",
      ],
      "site:check": { command: "vp run --filter @vibevalley/site check", cache: false },
      "site:build": { command: "vp run --filter @vibevalley/site build", cache: false },
      "packages:build": ["vp run --filter './packages/*' build"],
      "packages:test": "vp run --filter @vibevalley/protocol --filter @vibevalley/i18n --filter @vibevalley/vdp test",
      "names:verify": "vpx scripts/docs/stale-names.ts",
      "packages:check": ["vp run packages:build", "vp check --deny-warnings", "vp run packages:test"],
      deadcode: "vpx scripts/audit/deadcode.ts",
      "mac:build-test": {
        command:
          '(cd apps/mac/ui && ../../../.tools/bin/nsh check) && (vpx scripts/audit/nsh-build.ts apps/mac/ui App.tsx build & p1=$!; vpx scripts/audit/nsh-build.ts apps/mac/ui ShellApp.tsx build-shell & p2=$!; vpx scripts/audit/mac-tests.ts & p3=$!; s=0; wait "$p1" || s=$?; wait "$p2" || s=$?; wait "$p3" || s=$?; exit "$s")',
        cache: false,
      },
      "mac:check": {
        command: "vp lint --deny-warnings apps/mac/ui",
        dependsOn: ["mac:build-test"],
        cache: false,
      },
      "mobile:build-test": {
        command:
          "cd apps/mobile && ../../.tools/bin/nsh check && cd ../.. && vpx scripts/audit/nsh-build.ts apps/mobile App.tsx build && cd apps/mobile && ../../.tools/bin/nsh test",
        cache: false,
      },
      "mobile:check": {
        command: "vp lint --deny-warnings apps/mobile",
        dependsOn: ["mobile:build-test"],
        cache: false,
      },
      "ts:check": [
        "vp run packages:build",
        ...(hasNshCli ? ["vp run mac:build-test", "vp run mobile:build-test"] : []),
        "vp check --deny-warnings",
        "vp run packages:test",
        "vp test run",
      ],
    },
  },
  test: { include: ["scripts/**/*.test.ts"], testTimeout: 30_000 },
  staged: { "*": "vp check --fix --deny-warnings" },
  fmt: {
    printWidth: 160,
    ignorePatterns: [
      "**/*.md",
      "**/*.gen.ts",
      "**/testdata/**",
      "assets/**",
      ".agents/**",
      "design/**",
      "v/**",
      "crates/**",
      "apps/mac/ui/build/**",
      "apps/mac/ui/build-shell/**",
      "apps/mobile/build/**",
    ],
    sortImports: {
      customGroups: [{ groupName: "workspace", elementNamePattern: ["@vibevalley/**"] }],
      groups: ["builtin", "external", "workspace", ["internal", "subpath"], ["parent", "sibling", "index"], "style", "unknown"],
    },
  },
  lint: {
    ignorePatterns: [
      "v/**",
      "crates/**",
      ...(hasNshTypes ? ["apps/mac/ui/.nsh/**", "apps/mac/ui/build/**", "apps/mac/ui/build-shell/**"] : ["apps/mac/ui/**"]),
      ...(hasMobileNshTypes ? ["apps/mobile/.nsh/**", "apps/mobile/build/**"] : ["apps/mobile/**"]),
    ],
    plugins: ["eslint", "typescript", "unicorn", "oxc", "import"],
    jsPlugins: [{ name: "vite-plus", specifier: "vite-plus/oxlint-plugin" }],
    rules: {
      "vite-plus/prefer-vite-plus-imports": "error",
      "typescript/no-misused-spread": "off",
      "unicorn/no-useless-spread": "off",
      "typescript/no-unnecessary-type-assertion": "error",
      "eslint/preserve-caught-error": "error",
      "typescript/no-floating-promises": "error",
      "typescript/only-throw-error": "error",
      "typescript/no-explicit-any": "error",
      "typescript/consistent-type-imports": ["error", { fixStyle: "inline-type-imports" }],
      "import/no-cycle": "error",
      "typescript/no-misused-promises": "error",
      "typescript/switch-exhaustiveness-check": ["error", { considerDefaultExhaustiveForUnions: true }],
      "eslint/eqeqeq": ["error", "always", { null: "ignore" }],
      "typescript/prefer-promise-reject-errors": ["error", { allowThrowingAny: true, allowThrowingUnknown: true }],
      "typescript/return-await": "error",
      "eslint/no-fallthrough": "error",
      "typescript/no-deprecated": "error",
      "import/no-duplicates": "error",
      "typescript/no-unnecessary-type-arguments": "error",
      "typescript/no-unnecessary-type-conversion": "error",
      "typescript/no-unnecessary-type-parameters": "error",
      "oxc/no-accumulating-spread": "error",
      "unicorn/prefer-set-has": "error",
      "unicorn/prefer-array-find": "error",
      "typescript/strict-boolean-expressions": [
        "error",
        {
          allowString: true,
          allowNullableString: true,
          allowNumber: false,
          allowNullableObject: true,
          allowNullableBoolean: false,
          allowNullableNumber: false,
        },
      ],
      "typescript/prefer-nullish-coalescing": ["error", { ignorePrimitives: { string: true } }],
      "typescript/no-unsafe-type-assertion": "error",
      "eslint/require-unicode-regexp": "error",
      "unicorn/no-array-sort": "error",
      "unicorn/no-array-reverse": "error",
      "eslint/no-await-in-loop": "off",
      "eslint/no-unused-vars": ["error", { ignoreRestSiblings: true, argsIgnorePattern: "^_", varsIgnorePattern: "^_" }],
    },
    overrides: [
      {
        files: ["apps/**", "packages/**", "scripts/**"],
        rules: { "no-restricted-imports": ["error", { paths: [{ name: "bun:test", message: refused.bunTest }] }] },
      },
      {
        files: ["apps/*/src/**", "apps/mac/ui/**", "packages/*/src/**"],
        rules: {
          "typescript/no-unsafe-argument": "error",
          "typescript/no-unsafe-assignment": "error",
          "typescript/no-unsafe-call": "error",
          "typescript/no-unsafe-member-access": "error",
          "typescript/no-unsafe-return": "error",
        },
      },
      {
        files: [
          "**/*.test.ts",
          "**/*.test.tsx",
          "apps/mac/ui/**/fixtures/**",
          "apps/mac/ui/**/*.story.tsx",
          "apps/mac/ui/**/story.tsx",
          "apps/mac/ui/**/stories/**",
          "apps/mac/ui/app/fakeHost.ts",
          "apps/mac/ui/infra/polyfill.ts",
          "packages/*/src/testing/**",
        ],
        rules: {
          "typescript/no-unsafe-argument": "off",
          "typescript/no-unsafe-assignment": "off",
          "typescript/no-unsafe-call": "off",
          "typescript/no-unsafe-member-access": "off",
          "typescript/no-unsafe-return": "off",
        },
      },
      {
        files: ["apps/mac/ui/**/*.test.ts", "apps/mac/ui/**/*.test.tsx", "apps/mobile/**/*.test.ts", "apps/mobile/**/*.test.tsx"],
        rules: { "typescript/no-misused-promises": "off" },
      },
      {
        files: [
          "**/*.test.ts",
          "**/*.test.tsx",
          "apps/*/test/**",
          "apps/mac/ui/**/fixtures/**",
          "apps/mac/ui/**/*.story.tsx",
          "apps/mac/ui/**/story.tsx",
          "apps/mac/ui/**/stories/**",
          "apps/mac/ui/app/fakeHost.ts",
          "packages/*/test/**",
          "packages/*/src/testing/**",
        ],
        rules: { "typescript/no-unsafe-type-assertion": "off" },
      },
    ],
    options: { typeAware: true, typeCheck: true, reportUnusedDisableDirectives: "error" },
  },
});
