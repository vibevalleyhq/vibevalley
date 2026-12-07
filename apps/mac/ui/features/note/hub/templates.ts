import { type Messages, t } from "@vibevalley/i18n";
import { NOTE_TYPE_SPECS, type NoteType } from "@vibevalley/protocol";

import type { IconName } from "../../../design/icons";
import { encodeJsonFile } from "../../../infra/base/json";
import { spelled } from "../../../infra/base/search";
import { mutateEndpoint, type QueryClient } from "../../../infra/query";
import type { RouterController } from "../../../infra/router/context";
import type { ContentTemplateCategory } from "../../../infra/state/contentNav";
import { buildDocFromMarkdown } from "../html";
import { noteHref, noteTypeIcon, noteTypeLabel } from "../NoteCard";
import rawCatalog from "./seeds/catalog.json";
import {
  buildDeliverableSeedFiles,
  buildWhiteboardDocument,
  type DeliverableTemplateSeed,
  noteStarterMarkdown,
  type NoteTemplateVariant,
  type WhiteboardTemplateVariant,
} from "./templateSeeds";

type AiMediaMakeTab = "image" | "speech" | "audio";

export type DeliverablePreviewKind =
  | "design-system"
  | "dashboard"
  | "slides"
  | "design"
  | "motion"
  | "prototype"
  | "diagram"
  | "sheet"
  | "storyboard"
  | "document";

type TemplateItemKey = {
  [K in keyof Messages]: K extends `web.library.content.templates.items.${infer Key}.name` ? Key : never;
}[keyof Messages];

interface TemplateBase {
  readonly id: string;
  readonly key: TemplateItemKey;
  readonly category: Exclude<ContentTemplateCategory, "recommended" | "engineering" | "apps">;
  readonly recommended: boolean;
  readonly engineering?: boolean | undefined;
  readonly standaloneApp?: boolean | undefined;
  readonly tags?: readonly string[] | undefined;
}

export type ContentTemplate =
  | (TemplateBase & { readonly kind: "note"; readonly noteType: "doc"; readonly variant: NoteTemplateVariant; readonly icon: IconName })
  | (TemplateBase & { readonly kind: "whiteboard"; readonly noteType: "canvas"; readonly variant: WhiteboardTemplateVariant })
  | (TemplateBase & {
      readonly kind: "deliverable";
      readonly noteType: NoteType;
      readonly previewShape: DeliverablePreviewKind;
      readonly seed: DeliverableTemplateSeed;
      readonly icon?: IconName | undefined;
    })
  | (TemplateBase & { readonly kind: "ai"; readonly makeTab: AiMediaMakeTab; readonly icon: IconName });

export const TEMPLATE_CATEGORIES: readonly ContentTemplateCategory[] = ["recommended", "apps", "engineering", "doc", "base", "canvas", "media", "ai"];

function isContentTemplate(entry: object): entry is ContentTemplate {
  return "kind" in entry && (entry.kind === "note" || entry.kind === "whiteboard" || entry.kind === "deliverable" || entry.kind === "ai");
}

// Static bundled catalog JSON (`./seeds/catalog.json`): narrowed once without runtime Zod overhead on QuickJS startup.
export const CONTENT_TEMPLATES: readonly ContentTemplate[] = rawCatalog.flatMap((entry) => (isContentTemplate(entry) ? [entry] : []));

export function templateNoteType(tpl: ContentTemplate): NoteType | undefined {
  switch (tpl.kind) {
    case "note":
    case "whiteboard":
    case "deliverable":
      return tpl.noteType;
    case "ai":
      return undefined;
  }
}

export function templateIcon(tpl: ContentTemplate): IconName {
  switch (tpl.kind) {
    case "note":
    case "ai":
      return tpl.icon;
    case "whiteboard":
      return noteTypeIcon.canvas;
    case "deliverable":
      return tpl.icon ?? noteTypeIcon[tpl.noteType];
  }
}

export const templateName = (tpl: ContentTemplate): string => t(`web.library.content.templates.items.${tpl.key}.name`);

export const templateDesc = (tpl: ContentTemplate): string => t(`web.library.content.templates.items.${tpl.key}.desc`);

export function templateBadge(tpl: ContentTemplate): string {
  switch (tpl.kind) {
    case "note":
    case "whiteboard":
    case "deliverable":
      return noteTypeLabel(tpl.noteType);
    case "ai":
      return t("web.library.content.templates.cat.ai");
  }
}

export function templateMatchesQuery(tpl: ContentTemplate, rawQuery: string): boolean {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return true;
  if (spelled(templateName(tpl), q) || spelled(templateDesc(tpl), q) || spelled(templateBadge(tpl), q)) return true;
  return tpl.tags?.some((tag) => tag.toLowerCase().includes(q)) ?? false;
}

function uniqueNoteTitle(base: string, existingTitles: readonly string[]): string {
  const taken = new Set(existingTitles.map((s) => s.trim().toLowerCase()));
  if (!taken.has(base.trim().toLowerCase())) return base;
  for (let i = 2; i < 1000; i += 1) {
    const candidate = `${base} ${i}`;
    if (!taken.has(candidate.toLowerCase())) return candidate;
  }
  return `${base} ${Date.now()}`;
}

export async function createFromTemplate(
  tpl: ContentTemplate,
  deps: {
    readonly queries: QueryClient;
    readonly router: RouterController;
    readonly existingNoteTitles: readonly string[];
  },
): Promise<void> {
  const baseTitle = templateName(tpl);
  switch (tpl.kind) {
    case "note": {
      const title = uniqueNoteTitle(baseTitle, deps.existingNoteTitles);
      const docJson = encodeJsonFile(buildDocFromMarkdown(title, noteStarterMarkdown(tpl.variant)));
      const made = await mutateEndpoint(deps.queries, "note.create", {
        title,
        noteType: "doc",
        files: [{ path: "structure/doc.json", content: docJson, mime: "application/json" }],
      });
      deps.router.navigate(noteHref(made.id));
      return;
    }
    case "whiteboard": {
      const boardDoc = buildWhiteboardDocument(tpl.variant);
      const made = await mutateEndpoint(deps.queries, "note.create", {
        title: baseTitle,
        noteType: "canvas",
        files: [{ path: NOTE_TYPE_SPECS.canvas.entryPath, content: encodeJsonFile(boardDoc), mime: "application/json" }],
      });
      deps.router.navigate(noteHref(made.id));
      return;
    }
    case "deliverable": {
      const files = buildDeliverableSeedFiles(tpl.seed, baseTitle);
      const made = await mutateEndpoint(deps.queries, "note.create", {
        title: baseTitle,
        noteType: tpl.noteType,
        files: [...files],
      });
      deps.router.navigate(noteHref(made.id));
      return;
    }
    case "ai": {
      deps.router.navigate(`/library?make=${tpl.makeTab}`);
      return;
    }
  }
}
