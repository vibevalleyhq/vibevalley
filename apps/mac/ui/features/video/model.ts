import { z } from "zod";

import type { HostVideoFileKind, HostVideoProject, HostVideoProjectFile, HostVideoProjectSummary } from "@vibevalley/protocol";

import { defineStored } from "../../infra/state/stored";

export const PLAYBACK_RATES = [1, 2, 0.5] as const;
export type PlaybackRate = (typeof PLAYBACK_RATES)[number];

export interface RecentVideoProject {
  readonly root: string;
  readonly name: string;
}

function folderBasename(root: string): string {
  const parts = root.split("/");
  for (let i = parts.length - 1; i >= 0; i -= 1) {
    if (parts[i]) return parts[i];
  }
  return root;
}

const recentVideoRoots = defineStored("video.recent", z.array(z.string().min(1)), []);
export const lastVideoProjectRoot = defineStored("video.lastRoot", z.string().nullable(), null);

export function recentVideoProjects(): readonly RecentVideoProject[] {
  return recentVideoRoots.get().map((root) => ({
    root,
    name: folderBasename(root),
  }));
}

export function mergeVideoProjects(workspace: readonly HostVideoProjectSummary[], recent: readonly RecentVideoProject[]): readonly RecentVideoProject[] {
  const seen = new Set<string>();
  const merged: RecentVideoProject[] = [];
  for (const item of workspace) {
    if (!item.root || seen.has(item.root)) continue;
    seen.add(item.root);
    merged.push({ root: item.root, name: item.name });
  }
  for (const item of recent) {
    if (!item.root || seen.has(item.root)) continue;
    seen.add(item.root);
    merged.push(item);
  }
  return merged;
}

export function slugifyProjectName(name: string): string {
  const cleaned = name
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}_]+/gu, "-")
    .replace(/^[-.]+|[-.]+$/gu, "");
  return cleaned ? cleaned.slice(0, 64) : "untitled-video";
}

export function rememberVideoProject(root: string, _name: string): void {
  const cleanRoot = root.trim();
  if (!cleanRoot) return;
  lastVideoProjectRoot.set(cleanRoot);
  const next = [cleanRoot, ...recentVideoRoots.get().filter((item) => item !== cleanRoot)].slice(0, 8);
  recentVideoRoots.set(next);
}

export function clampTime(value: number, durationSecs: number): number {
  const max = Number.isFinite(durationSecs) && durationSecs > 0 ? durationSecs : 3;
  return Math.max(0, Math.min(max, Number.isFinite(value) ? value : 0));
}

export function stepFrame(currentSecs: number, deltaFrames: number, fps: number, durationSecs: number): number {
  const safeFps = Number.isFinite(fps) && fps > 0 ? fps : 30;
  return clampTime(currentSecs + deltaFrames / safeFps, durationSecs);
}

export function formatTimecode(secs: number, fps: number): string {
  const safeSecs = Number.isFinite(secs) && secs > 0 ? secs : 0;
  const safeFps = Math.max(1, Math.round(Number.isFinite(fps) && fps > 0 ? fps : 30));
  const totalFrames = Math.round(safeSecs * safeFps);
  const frame = totalFrames % safeFps;
  const totalWholeSecs = Math.floor(totalFrames / safeFps);
  const mins = Math.floor(totalWholeSecs / 60);
  const remSecs = totalWholeSecs % 60;
  return `${String(mins).padStart(2, "0")}:${String(remSecs).padStart(2, "0")}.${String(frame).padStart(2, "0")}`;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function editorLanguageFor(path: string | null): "javascript" | "typescript" | "json" {
  if (!path) return "javascript";
  const lower = path.toLowerCase();
  if (lower.endsWith(".json") || lower.endsWith(".meta")) return "json";
  if (lower.endsWith(".ts") || lower.endsWith(".tsx")) return "typescript";
  return "javascript";
}

export function isEditableSceneFile(file: HostVideoProjectFile): boolean {
  return file.kind === "Script" || file.kind === "Spec" || file.kind === "Manifest";
}

export function isPreviewableSceneFile(path: string | null, files: readonly HostVideoProjectFile[]): boolean {
  if (!path) return false;
  const hit = files.find((f) => f.path === path);
  if (!hit) return path.endsWith(".js") || (path.endsWith(".json") && path !== "dolly.json");
  return hit.kind === "Script" || hit.kind === "Spec";
}

export interface GroupedVideoFiles {
  readonly manifest: readonly HostVideoProjectFile[];
  readonly scenes: readonly HostVideoProjectFile[];
  readonly audio: readonly HostVideoProjectFile[];
  readonly assets: readonly HostVideoProjectFile[];
}

export function groupProjectFiles(files: readonly HostVideoProjectFile[], query: string): GroupedVideoFiles {
  const q = query.trim().toLowerCase();
  const filtered = q ? files.filter((f) => f.path.toLowerCase().includes(q) || f.name.toLowerCase().includes(q)) : files;
  const pick = (kinds: readonly HostVideoFileKind[]) => filtered.filter((f) => kinds.includes(f.kind));
  return {
    manifest: pick(["Manifest"]),
    scenes: pick(["Script", "Spec"]),
    audio: pick(["Audio"]),
    assets: pick(["Asset", "Other"]),
  };
}

export function nextSceneFileName(project: HostVideoProject | null): string {
  const existing = new Set((project?.files ?? []).map((f) => f.path));
  for (let i = 1; i < 1000; i += 1) {
    const candidate = `scenes/scene-${i}.js`;
    if (!existing.has(candidate)) return candidate;
  }
  return `scenes/scene-${Date.now()}.js`;
}

export function defaultNewSceneSource(title: string): string {
  const safe = title.replace(/"/gu, "");
  return `function scene(t) {
  const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
  return {
    width: 960,
    height: 540,
    duration: 3.0,
    background: "var(--vv-page)",
    root: {
      kind: "node",
      children: [
        {
          kind: "rect",
          id: "card",
          x: 80 + p * 320,
          y: 180,
          width: 280,
          height: 140,
          radius: 16,
          fill: "var(--vv-accent)",
          stroke: "var(--vv-line)",
          label: "${safe}"
        }
      ]
    }
  };
}
`;
}
