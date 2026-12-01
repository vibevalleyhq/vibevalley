import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join, resolve } from "node:path";

import { localUpdateFeedUrl } from "./build.ts";
import { newer } from "./releases.ts";
import { bumpVersion, channelOfVersion, readRootVersion, scriptArgs } from "./version.ts";

/** One output directory for every worktree, so the installed app's local feed keeps pointing at the newest build. */
export const LOCAL_ALPHA_DIR = join(homedir(), ".vibevalley-alpha", "updates");
const INSTALLED_APP = "/Applications/VibeValley-Alpha.app";

/** The repo's alpha for the first local build, then the alpha after the last one unless the repo has moved past it. */
export function nextLocalAlpha(repo: string | undefined, built: string | undefined): string {
  const start = repo !== undefined && channelOfVersion(repo) === "alpha" ? repo : undefined;
  if (built === undefined || channelOfVersion(built) === undefined) return start ?? bumpVersion(repo ?? "0.0.0", "alpha");
  return start !== undefined && newer(start, built) ? start : bumpVersion(built, "alpha");
}

function plistValue(app: string, key: string): string | undefined {
  try {
    return execFileSync("/usr/libexec/PlistBuddy", ["-c", `Print :${key}`, join(app, "Contents/Info.plist")], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "ignore"],
    }).trim();
  } catch {
    return undefined;
  }
}

function builtVersion(dir: string): string | undefined {
  try {
    const parsed: unknown = JSON.parse(readFileSync(join(dir, "release.json"), "utf8"));
    return typeof parsed === "object" && parsed !== null && "version" in parsed && typeof parsed.version === "string" ? parsed.version : undefined;
  } catch {
    return undefined;
  }
}

if (import.meta.main) {
  const root = resolve(import.meta.dirname, "../..");
  const installed = existsSync(INSTALLED_APP);
  const version = nextLocalAlpha(readRootVersion(root), builtVersion(LOCAL_ALPHA_DIR));
  // Only an app that reads this directory's feed can update itself; any other is replaced once.
  const install = !installed || plistValue(INSTALLED_APP, "VibeValleyUpdateFeed") !== localUpdateFeedUrl(LOCAL_ALPHA_DIR);
  const args = [
    "scripts/release/build.ts",
    "alpha",
    "--version",
    version,
    "--out",
    LOCAL_ALPHA_DIR,
    "--no-dmg",
    ...(install ? ["--install"] : []),
    ...scriptArgs(),
  ];
  execFileSync("vpx", args, { cwd: root, stdio: "inherit" });
  console.log(
    install
      ? `\nInstalled ${version}. Quit and reopen VibeValley-Alpha once; from now on \`just alpha\` updates it in place.`
      : `\nBuilt ${version}. VibeValley-Alpha offers it as an update (检查更新).`,
  );
}
