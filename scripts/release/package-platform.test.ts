import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, statSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

import { expect, test } from "vite-plus/test";

import { localUpdateFeedUrl, parseProfileArg, resolvePackageOptions } from "./build.ts";
import { buildFinderLayoutScript, dmgWindowLayout } from "./dmg-layout.ts";
import {
  channelBundleId,
  channelBundleName,
  channelFullIconFile,
  channelIconFile,
  compileAppIconCatalog,
  dmgBackgroundFile,
  packageArchitecture,
  requireDeveloperId,
  verifyMacExecutable,
} from "./package-platform.ts";
import { renderInfoPlist, resolveCargoBuildSpec } from "./package.ts";

test("channel helpers resolve bundle names, bundle IDs, icons, and DMG background across all channels", () => {
  const root = resolve(import.meta.dirname, "../..");
  const cases: readonly {
    version: string;
    bundleName: string;
    bundleId: string;
    icns: string;
    fullIcon: string;
  }[] = [
    {
      version: "0.0.0",
      bundleName: "VibeValley-Dev",
      bundleId: "dev.vibevalley.app.dev",
      icns: "apps/mac/resources/icon-dev.icns",
      fullIcon: "apps/mac/resources/appicon-dev.png",
    },
    {
      version: "0.4.0-alpha.1",
      bundleName: "VibeValley-Alpha",
      bundleId: "dev.vibevalley.app.alpha",
      icns: "apps/mac/resources/icon-alpha.icns",
      fullIcon: "apps/mac/resources/appicon-alpha.png",
    },
    {
      version: "0.4.0-beta.2",
      bundleName: "VibeValley-Beta",
      bundleId: "dev.vibevalley.app.beta",
      icns: "apps/mac/resources/icon-beta.icns",
      fullIcon: "apps/mac/resources/appicon-beta.png",
    },
    {
      version: "0.4.0",
      bundleName: "VibeValley",
      bundleId: "dev.vibevalley.app",
      icns: "apps/mac/resources/icon.icns",
      fullIcon: "apps/mac/resources/appicon-release.png",
    },
  ];
  for (const item of cases) {
    expect(channelBundleName(item.version)).toBe(item.bundleName);
    expect(channelBundleId(item.version)).toBe(item.bundleId);
    expect(channelIconFile(item.version)).toBe(item.icns);
    expect(channelFullIconFile(item.version)).toBe(item.fullIcon);
    expect(existsSync(join(root, item.icns))).toBe(true);
    expect(existsSync(join(root, item.fullIcon))).toBe(true);
  }
  expect(dmgBackgroundFile).toBe("apps/mac/resources/dmg-background.png");
  expect(existsSync(join(root, dmgBackgroundFile))).toBe(true);
});

/** Width, height and pixels per metre from a PNG's IHDR and pHYs chunks. */
function pngGeometry(png: Buffer): { width: number; height: number; perMetre: number | undefined } {
  let perMetre: number | undefined;
  for (let at = 8; at < png.length;) {
    const length = png.readUInt32BE(at);
    const type = png.toString("ascii", at + 4, at + 8);
    if (type === "pHYs" && png[at + 16] === 1) perMetre = png.readUInt32BE(at + 8);
    if (type === "IDAT") break;
    at += 12 + length;
  }
  return { width: png.readUInt32BE(16), height: png.readUInt32BE(20), perMetre };
}

test("the hand-made DMG background is the Finder window at 2x and 144 DPI", () => {
  const [x1, y1, x2, y2] = dmgWindowLayout.bounds;
  const png = readFileSync(resolve(import.meta.dirname, "../..", dmgBackgroundFile));
  const { width, height, perMetre } = pngGeometry(png);
  expect({ width, height }).toEqual({ width: (x2 - x1) * 2, height: (y2 - y1) * 2 });
  // 144 dots per inch is 5669 per metre; Finder shows a 2x image at its point size only with this set.
  expect(perMetre).toBe(5669);
});

test("buildFinderLayoutScript targets channel bundle name and exact Retina window coordinates", () => {
  const script = buildFinderLayoutScript("VibeValley-Alpha 0.4.0-alpha.1", "VibeValley-Alpha.app");
  expect(script).toContain('tell disk "VibeValley-Alpha 0.4.0-alpha.1"');
  expect(script).toContain("set the bounds of container window to {120, 120, 800, 560}");
  expect(script).toContain("set icon size of viewOptions to 128");
  expect(script).toContain("set text size of viewOptions to 13");
  expect(script).toContain('set background picture of viewOptions to file ".background:background.png"');
  expect(script).toContain('set position of item "VibeValley-Alpha.app" of container window to {180, 210}');
  expect(script).toContain('set position of item "Applications" of container window to {500, 210}');

  const byMount = buildFinderLayoutScript("VibeValley-Alpha 0.4.0-alpha.1", "VibeValley-Alpha.app", "/Volumes/VibeValley-Alpha 0.4.0-alpha.1 1");
  expect(byMount).toContain('POSIX file "/Volumes/VibeValley-Alpha 0.4.0-alpha.1 1" as alias');
  expect(byMount).toContain("tell folder targetDisk");
});

test("regression: unknown package architectures and non-distribution signatures fail", () => {
  expect(() => packageArchitecture("ia32")).toThrow("architecture");
  expect(() => requireDeveloperId("Signature=adhoc\nTeamIdentifier=not set")).toThrow("Developer ID");
  expect(() => requireDeveloperId("Authority=Apple Development: Local\nTeamIdentifier=ABCDE12345")).toThrow("Developer ID");
  expect(() => requireDeveloperId("Authority=Developer ID Application: Local\nTeamIdentifier=ABCDE12345")).not.toThrow();
});

test.skipIf(process.platform !== "darwin")("regression: package checks inspect Mach-O slices and deployment targets", () => {
  const dir = mkdtempSync(join(tmpdir(), "vv-macho-"));
  const object = join(dir, "probe.o");
  const compile = (target: string) =>
    execFileSync("xcrun", ["clang", "-target", target, "-c", "-x", "c", "-", "-o", object], { input: "int main(void) { return 0; }" });
  try {
    compile("arm64-apple-macos14.0");
    expect(() => verifyMacExecutable(object, "arm64")).not.toThrow();
    expect(() => verifyMacExecutable(object, "x64")).toThrow("requires x86_64");
    compile("arm64-apple-macos14.1");
    expect(() => verifyMacExecutable(object, "arm64")).toThrow("requires macOS 14.1");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test.skipIf(process.platform !== "darwin")("compileAppIconCatalog emits Assets.car from full-bleed channel PNG", () => {
  const root = resolve(import.meta.dirname, "../..");
  const dir = mkdtempSync(join(tmpdir(), "vv-car-"));
  const car = join(dir, "Assets.car");
  try {
    compileAppIconCatalog(join(root, channelFullIconFile("0.4.0-alpha.1")), car);
    expect(existsSync(car)).toBe(true);
    expect(statSync(car).size).toBeGreaterThan(0);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("renderInfoPlist embeds VibeValleyUpdateFeed only when non-empty and escapes XML", () => {
  const withFeed = renderInfoPlist({
    bundleId: "dev.vibevalley.app.alpha",
    bundleName: "VibeValley-Alpha",
    version: "0.1.0-alpha.2",
    updateFeed: "file:///Users/dev/a&b/dist/release.json",
  });
  expect(withFeed).toContain("<key>VibeValleyUpdateFeed</key><string>file:///Users/dev/a&amp;b/dist/release.json</string>");

  const withoutFeed = renderInfoPlist({
    bundleId: "dev.vibevalley.app.beta",
    bundleName: "VibeValley-Beta",
    version: "0.1.0-beta.1",
  });
  expect(withoutFeed).not.toContain("VibeValleyUpdateFeed");
});

test("alpha builds default to zip + local file:// update feed while beta and release never pass a local feed", () => {
  const outDir = "/Users/dev/My Apps/dist";
  const alpha = resolvePackageOptions({
    channel: "alpha",
    targetVersion: "0.1.0-alpha.2",
    outDir,
    noDmg: false,
    noZip: false,
    noLocalFeed: false,
    verify: false,
    skipVerify: false,
    skipBuild: false,
  });
  expect(alpha.profile).toBe("alpha");
  expect(alpha.packageArgs).toContain("--profile");
  expect(alpha.packageArgs).toContain("alpha");
  expect(alpha.packageArgs).not.toContain("--shot");
  expect(alpha.makeZip).toBe(true);
  expect(alpha.localFeed).toBe(localUpdateFeedUrl(outDir));
  expect(alpha.localFeed).toBe("file:///Users/dev/My%20Apps/dist/release.json");
  expect(alpha.packageArgs).toContain("--update-feed");
  expect(alpha.packageArgs).toContain("file:///Users/dev/My%20Apps/dist/release.json");

  const alphaDebugShot = resolvePackageOptions({
    channel: "alpha",
    targetVersion: "0.1.0-alpha.2",
    outDir,
    profileArg: parseProfileArg("debug"),
    shot: true,
    noDmg: false,
    noZip: false,
    noLocalFeed: false,
    verify: false,
    skipVerify: false,
    skipBuild: false,
  });
  expect(alphaDebugShot.profile).toBe("debug");
  expect(alphaDebugShot.packageArgs).toContain("debug");
  expect(alphaDebugShot.packageArgs).toContain("--shot");
  expect(parseProfileArg(undefined)).toBeUndefined();
  expect(() => parseProfileArg("fast")).toThrow("--profile");

  const alphaNoFeed = resolvePackageOptions({
    channel: "alpha",
    targetVersion: "0.1.0-alpha.2",
    outDir,
    noDmg: false,
    noZip: false,
    noLocalFeed: true,
    verify: false,
    skipVerify: false,
    skipBuild: false,
  });
  expect(alphaNoFeed.localFeed).toBeUndefined();
  expect(alphaNoFeed.packageArgs).not.toContain("--update-feed");

  for (const [channel, targetVersion] of [
    ["beta", "0.1.0-beta.1"],
    ["release", "0.1.0"],
  ] as const) {
    const plan = resolvePackageOptions({
      channel,
      targetVersion,
      outDir,
      noDmg: false,
      noZip: false,
      noLocalFeed: false,
      verify: false,
      skipVerify: false,
      skipBuild: false,
    });
    expect(plan.makeZip).toBe(true);
    expect(plan.localFeed).toBeUndefined();
    expect(plan.packageArgs).not.toContain("--update-feed");
  }
});

test("resolveCargoBuildSpec uses --profile alpha without shot by default and makes shot opt-in", () => {
  expect(resolveCargoBuildSpec("alpha")).toEqual({
    args: ["build", "--locked", "--profile", "alpha", "-p", "vibevalley-mac", "-p", "vibevalley-cli"],
    env: undefined,
  });
  expect(resolveCargoBuildSpec("alpha", { shot: true })).toEqual({
    args: ["build", "--locked", "--profile", "alpha", "-p", "vibevalley-mac", "-p", "vibevalley-cli", "--features", "vibevalley-mac/shot"],
    env: undefined,
  });
  expect(resolveCargoBuildSpec("debug")).toEqual({
    args: ["build", "--locked", "-p", "vibevalley-mac", "-p", "vibevalley-cli"],
    env: { VIBEVALLEY_EMBED_UI: "1" },
  });
  expect(resolveCargoBuildSpec("release")).toEqual({
    args: ["build", "--locked", "--release", "-p", "vibevalley-mac", "-p", "vibevalley-cli"],
    env: undefined,
  });
  expect(() => resolveCargoBuildSpec("release", { shot: true })).toThrow("--shot");
});
