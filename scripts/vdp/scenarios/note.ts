import { defineScenario } from "@vibevalley/vdp";

import { seedNoteShowcase } from "../fixtures/note.ts";

export const noteScenario = defineScenario({
  id: "note",
  description: "3+1 Note editorial audit (Doc, HR & Delivery Base, Dual Whiteboards, Media, Presenter, IssueNotes) with minimal Dark sample",
  async run(v) {
    const ids = await seedNoteShowcase(v);
    const primaryTheme = v.defaultThemes[0] ?? "light";
    const includeDarkSample = v.defaultThemes.length > 1 && v.defaultThemes.includes("dark");

    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);
    await v.nav("/issues");
    await v.waitRoute("/issues");
    await v.wait("place-content");
    // The content place opens the library, or the note last opened there (an earlier scenario may have opened one).
    await v.press("place-content");
    await v.settle(200);
    const routeNode = (await v.query({ testId: "route:current" })).nodes[0];
    const contentRoute = routeNode?.route ?? routeNode?.text ?? "";
    v.check("place-content-opens-content", contentRoute.startsWith("/library") || contentRoute.startsWith("/notes/"), `route: ${contentRoute}`);
    await v.nav("/library");
    await v.waitRoute("/library");
    await v.wait("library-page");

    await v.nav(`/notes/${ids.docId}`);
    await v.waitRoute(`/notes/${ids.docId}`);
    await v.wait("note-block-doc-view");
    await v.wait("doc-prose-rich-b2");
    await v.wait("doc-cover-strip");
    await v.assertClean(`doc-top-${primaryTheme}`);
    await v.assertLayoutChecks(`doc-top-${primaryTheme}`, {
      tableFillsContainer: true,
      noBlankFixtureCells: "doc-table-cell-input-b7-",
    });
    await v.shot(`01-doc-top-${primaryTheme}`, { label: `Engineering & People Ops Handbook (${primaryTheme})`, settleMs: 80 });

    await v.nav(`/notes/${ids.showcaseDocId}`);
    await v.waitRoute(`/notes/${ids.showcaseDocId}`);
    await v.wait("note-block-doc-view");
    await v.wait("doc-block-sc_callout");
    await v.wait("doc-block-sc_table");
    await v.wait("doc-block-sc_code");
    await v.wait("doc-block-sc_media");
    await v.assertClean(`doc-showcase-${primaryTheme}`);
    await v.assertLayoutChecks(`doc-showcase-${primaryTheme}`, {
      tableFillsContainer: true,
      noBlankFixtureCells: "doc-table-cell-input-sc_table-",
      surfaceContrast: true,
    });
    await v.shot(`01b-doc-showcase-${primaryTheme}`, {
      label: `Doc Showcase (Table, Callout, CodeBlock, Image+Caption) (${primaryTheme})`,
      settleMs: 80,
    });

    if (includeDarkSample) {
      await v.theme("dark");
      await v.assertClean("doc-showcase-dark");
      await v.assertLayoutChecks("doc-showcase-dark", {
        tableFillsContainer: true,
        noBlankFixtureCells: "doc-table-cell-input-sc_table-",
        surfaceContrast: true,
      });
      await v.shot("01b-doc-showcase-dark", {
        label: "Doc Showcase (Table, Callout, CodeBlock, Image+Caption) (dark)",
        settleMs: 90,
      });
      await v.theme(primaryTheme);
    }

    await v.nav(`/notes/${ids.hrBaseId}`);
    await v.waitRoute(`/notes/${ids.hrBaseId}`);
    await v.wait("note-base-view");
    await v.wait("base-table-view");
    await v.assertClean(`hr-recruiting-base-${primaryTheme}`);
    await v.assertLayoutChecks(`hr-recruiting-base-${primaryTheme}`);
    await v.shot(`05-hr-recruiting-base-${primaryTheme}`, { label: `2026 Autumn Recruiting & Offer Pipeline Base (${primaryTheme})`, settleMs: 80 });

    await v.nav(`/notes/${ids.baseId}`);
    await v.waitRoute(`/notes/${ids.baseId}`);
    await v.wait("note-base-view");
    await v.wait("base-table-view");
    await v.assertClean(`base-table-${primaryTheme}`);
    await v.assertLayoutChecks(`base-table-${primaryTheme}`);
    await v.shot(`06-base-table-${primaryTheme}`, { label: `R&D and HR Delivery Base Table (${primaryTheme})`, settleMs: 80 });

    await v.nav(`/notes/${ids.canvasId}`);
    await v.waitRoute(`/notes/${ids.canvasId}`);
    await v.wait("note-canvas-view");
    await v.assertClean(`canvas-${primaryTheme}`);
    await v.assertLayoutChecks(`canvas-${primaryTheme}`);
    await v.shot(`09-canvas-${primaryTheme}`, { label: `Gateway High-Availability Architecture Whiteboard (${primaryTheme})`, settleMs: 180 });

    await v.nav(`/notes/${ids.hrCanvasId}`);
    await v.waitRoute(`/notes/${ids.hrCanvasId}`);
    await v.wait("note-canvas-view");
    await v.assertClean(`hr-onboarding-canvas-${primaryTheme}`);
    await v.assertLayoutChecks(`hr-onboarding-canvas-${primaryTheme}`);
    await v.shot(`09b-hr-onboarding-canvas-${primaryTheme}`, { label: `Recruiting Offer & Onboarding Flow Whiteboard (${primaryTheme})`, settleMs: 180 });

    await v.nav(`/notes/${ids.mediaId}`);
    await v.waitRoute(`/notes/${ids.mediaId}`);
    await v.wait("note-media-view");
    await v.assertClean(`media-${primaryTheme}`);
    await v.assertLayoutChecks(`media-${primaryTheme}`);
    await v.shot(`10-media-${primaryTheme}`, { label: `Weekly Cross-Team Sync Media & Transcript (${primaryTheme})`, settleMs: 80 });

    await v.nav(`/notes/${ids.reviewDocId}`);
    await v.waitRoute(`/notes/${ids.reviewDocId}`);
    await v.wait("media-annot-pin-ann_1");
    await v.press("media-annot-pin-ann_1");
    await v.wait("media-annot-popover-ann_1");
    await v.assertClean(`review-annotations-${primaryTheme}`);
    await v.assertLayoutChecks(`review-annotations-${primaryTheme}`, {
      tableFillsContainer: true,
      noBlankFixtureCells: "doc-table-cell-input-rev_table-",
    });
    await v.shot(`13-review-annotations-${primaryTheme}`, {
      label: `Console Review Mockup Annotations & Checklist (${primaryTheme})`,
      settleMs: 90,
    });

    if (includeDarkSample) {
      await v.theme("dark");
      await v.nav(`/notes/${ids.docId}`);
      await v.waitRoute(`/notes/${ids.docId}`);
      await v.wait("note-block-doc-view");
      await v.wait("doc-prose-rich-b2");
      await v.wait("doc-cover-strip");
      await v.assertClean("doc-top-dark");
      await v.assertLayoutChecks("doc-top-dark", {
        tableFillsContainer: true,
        noBlankFixtureCells: "doc-table-cell-input-b7-",
      });
      await v.shot("01-doc-top-dark", { label: "Block Doc Editorial View (dark)", settleMs: 90 });
      await v.theme(primaryTheme);
    }

    await v.nav(`/notes/${ids.docId}`);
    await v.waitRoute(`/notes/${ids.docId}`);
    await v.wait("doc-prose-rich-b2");
    await v.press("doc-prose-rich-b2");
    await v.settle(40);
    await v.key("cmd-a");
    await v.wait("doc-format-bar-b2");
    await v.shot(`03-doc-active-format-${primaryTheme}`, { label: "Doc Active Selection & Floating Format Bar", settleMs: 70 });

    await v.nav(`/notes/${ids.docId}`);
    await v.waitRoute(`/notes/${ids.docId}`);
    await v.wait("doc-links-panel");
    await v.wait("doc-outline-item-b9");
    await v.press("doc-outline-item-b9");
    await v.wait("doc-chart-b_chart");
    await v.wait("doc-diagram-b_diagram");
    await v.wait("doc-svg-stage-b_svg_stage");
    await v.wait("doc-embed-b_embed_x");
    await v.wait("doc-embed-b_embed_bili");
    await v.wait("doc-dolly-block-b_dolly");
    await v.wait("doc-dolly-play-b_dolly");
    await v.assertLayoutChecks(`doc-embeds-backlinks-${primaryTheme}`);
    await v.shot(`02-doc-embeds-backlinks-${primaryTheme}`, { label: "Doc Embeds & Backlinks", settleMs: 120 });

    await v.press("doc-svg-step-b_svg_stage-2");
    await v.wait("doc-svg-annotation-b_svg_stage");
    await v.wait("doc-widget-b_widget_calc");
    await v.wait("doc-outline-item-b_w5_svg_h2");
    await v.press("doc-outline-item-b_w5_svg_h2");
    await v.shot(`02d-doc-svg-stage-${primaryTheme}`, { label: "Doc Interactive SVG Stage & QuickJS Widget", settleMs: 140 });

    await v.wait("doc-outline-item-b_w5_embed_h2");
    await v.press("doc-outline-item-b_w5_embed_h2");
    await v.wait("doc-embed-b_embed_x");
    await v.wait("doc-embed-b_embed_bili");
    await v.shot(`02e-doc-embeds-${primaryTheme}`, { label: "Doc Native X Card & Bilibili Privacy Facade", settleMs: 140 });

    await v.wait("doc-outline-item-b_w5_dolly_h2");
    await v.press("doc-outline-item-b_w5_dolly_h2");
    await v.wait("doc-dolly-block-b_dolly");
    await v.shot(`02f-doc-dolly-${primaryTheme}`, { label: "Doc Dolly 2D Motion Scene & Scrubber", settleMs: 180 });

    if (includeDarkSample) {
      await v.theme("dark");
      await v.wait("doc-outline-item-b_w5_svg_h2");
      await v.press("doc-outline-item-b_w5_svg_h2");
      await v.shot("02d-doc-svg-stage-dark", { label: "Doc Interactive SVG Stage & Linked Widget (dark)", settleMs: 140 });
      await v.press("doc-outline-item-b_w5_embed_h2");
      await v.shot("02e-doc-embeds-dark", { label: "Doc Native X Card & Bilibili Privacy Facade (dark)", settleMs: 140 });
      await v.press("doc-outline-item-b_w5_dolly_h2");
      await v.shot("02f-doc-dolly-dark", { label: "Doc Dolly 2D Motion Scene & Scrubber (dark)", settleMs: 180 });
      await v.theme(primaryTheme);
    }

    await v.press("doc-diagram-expand-b_diagram");
    await v.wait("rich-preview-modal");
    await v.assertClean(`doc-diagram-modal-${primaryTheme}`);
    await v.shot(`02b-doc-diagram-modal-${primaryTheme}`, { label: "Doc Diagram Lightbox Preview & Fit View", settleMs: 80 });
    await v.press("rich-preview-close");

    await v.nav(`/notes/${ids.baseId}`);
    await v.waitRoute(`/notes/${ids.baseId}`);
    await v.wait("base-view-switcher-board");
    await v.press("base-view-switcher-board");
    await v.wait("base-board-view");
    await v.assertLayoutChecks(`base-board-${primaryTheme}`);
    await v.shot(`07-base-board-${primaryTheme}`, { label: "Base Kanban Board View", settleMs: 70 });

    await v.press("base-view-switcher-gallery");
    await v.wait("base-gallery-view");
    await v.assertClean(`base-gallery-${primaryTheme}`);
    await v.assertLayoutChecks(`base-gallery-${primaryTheme}`);
    await v.shot(`07b-base-gallery-${primaryTheme}`, { label: "Base Gallery Cards View", settleMs: 90 });

    await v.press("base-view-switcher-timeline");
    await v.wait("base-timeline-view");
    await v.assertLayoutChecks(`base-timeline-${primaryTheme}`);
    await v.shot(`07c-base-timeline-${primaryTheme}`, { label: "Base Timeline View", settleMs: 70 });

    await v.press("base-view-switcher-table");
    await v.wait("base-row-open-r1");
    await v.press("base-row-open-r1");
    await v.wait("base-row-drawer-title");
    await v.assertLayoutChecks(`base-row-drawer-${primaryTheme}`);
    await v.shot(`08-base-row-drawer-${primaryTheme}`, { label: "Base Row = Page Drawer", settleMs: 70 });

    await v.nav(`/present?note=${encodeURIComponent(ids.docId)}`);
    await v.waitRoute("/present");
    await v.wait("presenter-page");
    await v.assertClean(`presenter-${primaryTheme}`);
    await v.assertLayoutChecks(`presenter-${primaryTheme}`);
    await v.shot(`12-presenter-${primaryTheme}`, { label: "Doc Presenter Mode & Speaker Notes", settleMs: 70 });

    await v.nav(`/notes/${ids.reviewDocId}`);
    await v.waitRoute(`/notes/${ids.reviewDocId}`);
    await v.wait("doc-base-embed-row-rev_base-rev_2");
    await v.press("doc-base-embed-row-rev_base-rev_2");
    await v.wait("media-annot-popover-ann_2");
    await v.assertClean(`review-bidirectional-${primaryTheme}`);
    await v.assertLayoutChecks(`review-bidirectional-${primaryTheme}`);
    await v.shot(`14-review-bidirectional-${primaryTheme}`, {
      label: "BaseEmbed Row -> MediaAnnotation Bidirectional Jump & Table",
      settleMs: 90,
    });

    await v.nav(`/issues/${ids.issueIds[1]}`);
    await v.waitRoute(`/issues/${ids.issueIds[1]}`);
    await v.wait("issue-notes");
    await v.assertClean(`issue-notes-${primaryTheme}`);
    await v.assertLayoutChecks(`issue-notes-${primaryTheme}`);
    await v.shot(`11-issue-notes-${primaryTheme}`, { label: "Issue Linked Notes Panel", settleMs: 70 });
  },
});
