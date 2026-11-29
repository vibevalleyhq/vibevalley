import { describe, expect, it } from "vite-plus/test";

import {
  assertImagesLoaded,
  assertInlineLayoutStable,
  assertNoBlankFixtureCells,
  assertNoClippingOverflow,
  assertNoDuplicateGlyphPrefix,
  assertSurfaceContrast,
  assertTableFillsContainer,
  diffLayoutDumps,
  flattenLayoutDump,
  type VdpLayoutDump,
  VdpLayoutDumpSchema,
} from "./layout.ts";

function makeDump(overrides?: { readonly lineCount?: number; readonly p2Y?: number; readonly siblingY?: number }): VdpLayoutDump {
  return {
    viewport: { x: 0, y: 0, width: 1440, height: 900 },
    scaleFactor: 2,
    themeDark: false,
    route: "/notes/n1",
    surfaces: [
      {
        id: "view:workbench",
        role: "root",
        surface: "workbench",
        bounds: { x: 0, y: 0, width: 1440, height: 900 },
        pressable: false,
        children: [
          {
            id: "doc-block-p2",
            role: "group",
            bounds: { x: 320, y: overrides?.p2Y ?? 180, width: 680, height: 28 },
            pressable: false,
            children: [
              {
                id: "doc-block-input-p2",
                role: "textbox",
                bounds: { x: 320, y: overrides?.p2Y ?? 180, width: 680, height: 28 },
                lineCount: overrides?.lineCount ?? 1,
                focused: true,
                pressable: true,
              },
            ],
          },
          {
            id: "doc-block-p3",
            role: "group",
            bounds: { x: 320, y: overrides?.siblingY ?? 214, width: 680, height: 28 },
            pressable: false,
          },
        ],
      },
    ],
  };
}

describe("@vibevalley/vdp layout stability assertions", () => {
  it("passes when non-wrapping inline edit keeps lineCount and sibling geometry invariant even with floating overlays", () => {
    const before = makeDump();
    const afterBase = makeDump();
    const surface0 = afterBase.surfaces[0];
    if (!surface0) throw new Error("expected first surface");
    const after: VdpLayoutDump = {
      ...afterBase,
      surfaces: [
        {
          ...surface0,
          children: [
            ...(surface0.children ?? []),
            {
              id: "doc-format-bar-p2",
              role: "toolbar",
              bounds: { x: 400, y: 144, width: 160, height: 28 },
              pressable: false,
            },
            {
              id: "doc-presence-badge-session:s1",
              role: "status",
              bounds: { x: 860, y: 160, width: 140, height: 20 },
              pressable: false,
            },
          ],
        },
      ],
    };

    const flat = flattenLayoutDump(after);
    expect(flat.get("workbench::doc-block-input-p2")?.lineCount).toBe(1);
    const diff = assertInlineLayoutStable(before, after, { targetId: "doc-block-input-p2" });
    expect(diff.maxDeltaPx).toBe(0);
    expect(diff.shiftedNodes).toEqual([]);
  });

  it("rejects accidental line wrapping and sibling layout shifts", () => {
    const before = makeDump({ lineCount: 1, siblingY: 214 });
    const wrapped = makeDump({ lineCount: 2, siblingY: 242 });
    expect(() => assertInlineLayoutStable(before, wrapped, { targetId: "doc-block-input-p2" })).toThrow(/non-wrapping edit violated/u);

    const siblingShifted = makeDump({ lineCount: 1, siblingY: 222 });
    const diff = diffLayoutDumps(before, siblingShifted);
    expect(diff.shiftedNodes.map((s) => s.id)).toEqual(["doc-block-p3"]);
    expect(() => assertInlineLayoutStable(before, siblingShifted, { targetId: "doc-block-input-p2" })).toThrow(/shifted 1 node\(s\): doc-block-p3/u);
  });

  it("verifies loaded image naturalWidth > 0 and rejects broken/unloaded images", () => {
    const base = makeDump();
    const s0 = base.surfaces[0]!;
    const loadedDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "cover-img",
              role: "image",
              bounds: { x: 100, y: 100, width: 320, height: 160 },
              naturalWidth: 640,
              naturalHeight: 320,
              imageError: false,
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertImagesLoaded(loadedDump)).not.toThrow();

    const brokenDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "broken-img",
              role: "image",
              bounds: { x: 100, y: 100, width: 120, height: 80 },
              imageError: true,
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertImagesLoaded(brokenDump)).toThrow(/broken-img.*imageError=true/u);

    const zeroWidthDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "zero-img",
              role: "image",
              bounds: { x: 100, y: 100, width: 120, height: 80 },
              naturalWidth: 0,
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertImagesLoaded(zeroWidthDump)).toThrow(/zero-img.*naturalWidth=0/u);
  });

  it("detects descendants protruding beyond enclosing clipsChildren container bounds", () => {
    const base = makeDump();
    const s0 = base.surfaces[0]!;
    const cleanDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "base-cell-shell-r1-c1",
              role: "group",
              clipsChildren: true,
              bounds: { x: 100, y: 200, width: 120, height: 28 },
              pressable: false,
              children: [
                {
                  id: "base-cell-select-r1-c1",
                  role: "button",
                  bounds: { x: 102, y: 200, width: 116, height: 28 },
                  pressable: true,
                },
              ],
            },
          ],
        },
      ],
    };
    expect(() => assertNoClippingOverflow(cleanDump)).not.toThrow();

    const overflowDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "base-cell-shell-r1-c1",
              role: "group",
              clipsChildren: true,
              bounds: { x: 100, y: 200, width: 120, height: 28 },
              pressable: false,
              children: [
                {
                  id: "base-cell-select-r1-c1",
                  role: "button",
                  bounds: { x: 100, y: 200, width: 156, height: 28 },
                  pressable: true,
                },
              ],
            },
          ],
        },
      ],
    };
    expect(() => assertNoClippingOverflow(overflowDump)).toThrow(/base-cell-select-r1-c1 > base-cell-shell-r1-c1 \(right \+36px\)/u);
  });

  it("rejects duplicate symbol prefixes in visible UI labels while allowing markdown code snippets", () => {
    const base = makeDump();
    const s0 = base.surfaces[0]!;

    const validDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            { id: "add-row-btn", role: "button", text: "+ Add row", pressable: true },
            { id: "close-btn", role: "button", text: "× Close", pressable: true },
            { id: "doc-code-1", role: "code", text: "+ + diff prefix", pressable: false },
            { id: "doc-block-input-p1", role: "textbox", text: "Use `+ +` in diff:\n```diff\n+ + added\n```", pressable: true },
          ],
        },
      ],
    };
    expect(() => assertNoDuplicateGlyphPrefix(validDump)).not.toThrow();

    const dupPlusBtn: VdpLayoutDump = {
      ...base,
      surfaces: [{ ...s0, children: [{ id: "add-row-btn", role: "button", text: "+ + Add row", pressable: true }] }],
    };
    expect(() => assertNoDuplicateGlyphPrefix(dupPlusBtn)).toThrow(/add-row-btn.*\+ \+ Add row/u);

    const dupTimesBtn: VdpLayoutDump = {
      ...base,
      surfaces: [{ ...s0, children: [{ id: "close-btn", role: "button", text: "× × Close", pressable: true }] }],
    };
    expect(() => assertNoDuplicateGlyphPrefix(dupTimesBtn)).toThrow(/close-btn.*× × Close/u);

    const dupInCodeLabelBtn: VdpLayoutDump = {
      ...base,
      surfaces: [{ ...s0, children: [{ id: "code-btn", role: "button", text: "`+ +` Run", pressable: true }] }],
    };
    expect(() => assertNoDuplicateGlyphPrefix(dupInCodeLabelBtn)).not.toThrow();

    const dupControlPrefixEvenWithBackticks: VdpLayoutDump = {
      ...base,
      surfaces: [{ ...s0, children: [{ id: "code-btn", role: "button", text: "+ + `Run`", pressable: true }] }],
    };
    expect(() => assertNoDuplicateGlyphPrefix(dupControlPrefixEvenWithBackticks)).toThrow(/code-btn/u);
  });

  it("checks doc-table-* width fills >= 90% of enclosing container when table nodes exist", () => {
    const base = makeDump();
    const s0 = base.surfaces[0]!;
    expect(() => assertTableFillsContainer(base)).not.toThrow();

    const fullTableDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "doc-block-t1",
              role: "group",
              bounds: { x: 200, y: 120, width: 720, height: 180 },
              pressable: false,
              children: [
                {
                  id: "doc-table-t1",
                  role: "group",
                  bounds: { x: 244, y: 120, width: 672, height: 160 },
                  pressable: false,
                  children: [
                    {
                      id: "doc-table-cell-t1-0-0",
                      role: "button",
                      bounds: { x: 244, y: 152, width: 224, height: 32 },
                      pressable: true,
                    },
                  ],
                },
              ],
            },
          ],
        },
      ],
    };
    expect(() => assertTableFillsContainer(fullTableDump)).not.toThrow();

    const shrunkSiblingTableDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "doc-block-t2",
              role: "group",
              bounds: { x: 200, y: 120, width: 720, height: 180 },
              pressable: false,
            },
            {
              id: "doc-table-t2",
              role: "group",
              bounds: { x: 244, y: 120, width: 360, height: 160 },
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertTableFillsContainer(shrunkSiblingTableDump)).toThrow(/doc-table-t2 width=360px < 90% of doc-block-t2\(720px\)/u);
  });

  it("rejects blank doc-table-cell-* fixture cells and resolves paired doc-table-cell-input-* text", () => {
    const base = makeDump();
    const s0 = base.surfaces[0]!;

    const populatedDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            {
              id: "doc-table-cell-t1-0-0",
              role: "button",
              bounds: { x: 244, y: 152, width: 220, height: 32 },
              pressable: true,
              children: [{ id: "doc-table-cell-input-t1-0-0", role: "textbox", text: "**Gateway**", pressable: true }],
            },
            {
              id: "doc-table-cell-t1-0-1",
              role: "button",
              bounds: { x: 464, y: 152, width: 220, height: 32 },
              pressable: true,
            },
            {
              id: "doc-table-cell-input-t1-0-1",
              role: "textbox",
              text: "`KeyLock`",
              bounds: { x: 468, y: 156, width: 212, height: 24 },
              pressable: true,
            },
          ],
        },
      ],
    };
    expect(() => assertNoBlankFixtureCells(populatedDump)).not.toThrow();

    const blankCellDump: VdpLayoutDump = {
      ...base,
      surfaces: [
        {
          ...s0,
          children: [
            { id: "doc-table-cell-t1-0-0", role: "button", text: "OK", pressable: true },
            { id: "doc-table-cell-t1-0-1", role: "button", text: "   ", pressable: true },
          ],
        },
      ],
    };
    expect(() => assertNoBlankFixtureCells(blankCellDump)).toThrow(/workbench::doc-table-cell-t1-0-1/u);
  });

  it("checks light/dark surface contrast for VvCodeBlock when style colors are present", () => {
    const parsedLight = VdpLayoutDumpSchema.parse({
      viewport: { x: 0, y: 0, width: 1440, height: 900 },
      scaleFactor: 2,
      themeDark: false,
      surfaces: [
        {
          id: "view:workbench",
          role: "surface",
          children: [
            {
              id: "code-block",
              role: "code",
              backgroundColor: "#f3f1ee",
              color: "#22201d",
              pressable: false,
            },
          ],
        },
      ],
    });
    expect(() => assertSurfaceContrast(parsedLight)).not.toThrow();

    const nearBlackInLight: VdpLayoutDump = {
      ...parsedLight,
      themeDark: false,
      surfaces: [
        {
          id: "view:workbench",
          role: "surface",
          pressable: false,
          children: [
            {
              id: "code-block",
              role: "code",
              style: { backgroundColor: "#1d1c1a", color: "#e8e4dd" },
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertSurfaceContrast(nearBlackInLight)).toThrow(/near-black background #1d1c1a.*in light theme/u);

    const nearWhiteInDark: VdpLayoutDump = {
      ...parsedLight,
      themeDark: true,
      surfaces: [
        {
          id: "view:workbench",
          role: "surface",
          pressable: false,
          children: [
            {
              id: "doc-code-b6",
              role: "code",
              backgroundColor: "rgb(243, 241, 238)",
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertSurfaceContrast(nearWhiteInDark)).toThrow(/near-white background rgb\(243, 241, 238\).*in dark theme/u);

    const lowFgContrast: VdpLayoutDump = {
      ...parsedLight,
      themeDark: false,
      surfaces: [
        {
          id: "view:workbench",
          role: "surface",
          pressable: false,
          children: [
            {
              id: "code-block",
              role: "code",
              backgroundColor: "#f3f1ee",
              color: "#d4d0c8",
              pressable: false,
            },
          ],
        },
      ],
    };
    expect(() => assertSurfaceContrast(lowFgContrast)).toThrow(/low contrast/u);

    // Dumps without style/backgroundColor fields pass cleanly.
    expect(() => assertSurfaceContrast(makeDump())).not.toThrow();
  });
});
