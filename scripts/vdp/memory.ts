import { spawnSync } from "node:child_process";

export interface ProcessFootprint {
  readonly currentMB: number;
  readonly peakMB: number;
}

/** Parses `footprint <pid>` text output; returns undefined when either field is missing. */
export function parseFootprint(text: string): ProcessFootprint | undefined {
  const read = (key: string): number | undefined => {
    const m = new RegExp(`^\\s*${key}:\\s*([\\d.]+)\\s*(KB|MB|GB)`, "mu").exec(text);
    if (!m) return undefined;
    const value = Number(m[1]);
    switch (m[2]) {
      case "KB":
        return value / 1024;
      case "GB":
        return value * 1024;
      default:
        return value;
    }
  };
  const currentMB = read("phys_footprint");
  const peakMB = read("phys_footprint_peak");
  return currentMB === undefined || peakMB === undefined ? undefined : { currentMB, peakMB };
}

/** Physical footprint of a running process (macOS only); undefined elsewhere or when the tool fails. */
export function readProcessFootprint(pid: number): ProcessFootprint | undefined {
  if (process.platform !== "darwin") return undefined;
  const out = spawnSync("footprint", [String(pid)], { encoding: "utf8", timeout: 30_000 });
  return out.status === 0 ? parseFootprint(out.stdout) : undefined;
}
