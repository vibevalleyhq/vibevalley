export interface DollyTemplateDef {
  readonly key: "flow" | "spring" | "svgDraw";
  readonly labelKey: "web.note.dolly.templateFlow" | "web.note.dolly.templateSpring" | "web.note.dolly.templateSvgDraw";
  readonly durationSecs: number;
  readonly source: string;
}

export const DOLLY_TEMPLATES: readonly DollyTemplateDef[] = [
  {
    key: "flow",
    labelKey: "web.note.dolly.templateFlow",
    durationSecs: 3,
    source: JSON.stringify(
      {
        version: 1,
        width: 640,
        height: 220,
        duration: 3,
        root: {
          kind: "layout",
          direction: "row",
          gap: 20,
          padding: 28,
          align: "center",
          justify: "center",
          children: [
            {
              id: "ingress",
              kind: "rect",
              width: 148,
              height: 68,
              radius: 10,
              fill: "var(--vv-surface)",
              stroke: "var(--vv-line)",
              label: "Ingress",
              opacity: {
                keyframes: [
                  { t: 0, value: 0.4, ease: "easeOutBack" },
                  { t: 0.7, value: 1 },
                ],
              },
            },
            {
              id: "wire1",
              kind: "line",
              x1: 0,
              y1: 0,
              x2: 44,
              y2: 0,
              stroke: "var(--vv-accent)",
              strokeWidth: 2.5,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.3, value: 0 },
                  { t: 1.3, value: 1, ease: "easeInOutCubic" },
                ],
              },
            },
            {
              id: "core",
              kind: "rect",
              width: 152,
              height: 68,
              radius: 10,
              fill: "var(--vv-ok-soft)",
              stroke: "var(--vv-accent)",
              label: "Dolly 2D",
              scale: { spring: { mass: 1, stiffness: 190, damping: 16, from: 0.84, to: 1, delay: 0.4 } },
            },
            {
              id: "wire2",
              kind: "line",
              x1: 0,
              y1: 0,
              x2: 44,
              y2: 0,
              stroke: "var(--vv-accent)",
              strokeWidth: 2.5,
              start: 0,
              end: {
                keyframes: [
                  { t: 1.2, value: 0 },
                  { t: 2.2, value: 1, ease: "easeInOutCubic" },
                ],
              },
            },
            {
              id: "svgOut",
              kind: "rect",
              width: 140,
              height: 68,
              radius: 10,
              fill: "var(--vv-warn-soft)",
              stroke: "var(--vv-wheat)",
              label: "SVG Frame",
              opacity: {
                keyframes: [
                  { t: 1.6, value: 0.35 },
                  { t: 2.4, value: 1 },
                ],
              },
            },
          ],
        },
      },
      null,
      2,
    ),
  },
  {
    key: "spring",
    labelKey: "web.note.dolly.templateSpring",
    durationSecs: 2.5,
    source: `scene(({ Layout, Rect, Txt, useTime, spring }) => {
  const t = useTime();
  const s1 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.05 }, t);
  const s2 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.25 }, t);
  const s3 = spring({ mass: 1, stiffness: 180, damping: 15, from: 0.72, to: 1, delay: 0.45 }, t);
  return Layout({
    direction: "row",
    gap: 18,
    padding: 28,
    align: "center",
    justify: "center",
    children: [
      Rect({ width: 150, height: 84, radius: 12, scale: s1, fill: "var(--vv-surface)", stroke: "var(--vv-line)", label: "Spring A" }),
      Rect({ width: 150, height: 84, radius: 12, scale: s2, fill: "var(--vv-warn-soft)", stroke: "var(--vv-wheat)", label: "Spring B" }),
      Rect({ width: 150, height: 84, radius: 12, scale: s3, fill: "var(--vv-ok-soft)", stroke: "var(--vv-accent)", label: "Spring C" }),
    ],
  });
});`,
  },
  {
    key: "svgDraw",
    labelKey: "web.note.dolly.templateSvgDraw",
    durationSecs: 3,
    source: JSON.stringify(
      {
        version: 1,
        width: 640,
        height: 220,
        duration: 3,
        root: {
          kind: "node",
          children: [
            {
              id: "badge",
              kind: "txt",
              x: 32,
              y: 26,
              fontSize: 13,
              fontWeight: "600",
              text: "Vector Stroke Drawing (pathLength=1000)",
            },
            {
              id: "diagram",
              kind: "svg",
              x: 40,
              y: 44,
              width: 320,
              height: 140,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.1, value: 0 },
                  { t: 2.2, value: 1, ease: "easeInOutCubic" },
                ],
              },
              markup:
                '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 140"><rect x="10" y="34" width="92" height="58" rx="10" fill="none" stroke="var(--vv-line)" stroke-width="2.5"/><circle cx="164" cy="63" r="24" fill="none" stroke="var(--vv-accent)" stroke-width="2.5"/><path d="M 102 63 L 140 63 M 188 63 L 228 63" fill="none" stroke="var(--vv-water)" stroke-width="2.5"/><rect x="228" y="34" width="80" height="58" rx="10" fill="none" stroke="var(--vv-leaf)" stroke-width="2.5"/></svg>',
            },
            {
              id: "bezier",
              kind: "cubicBezier",
              p0: [385, 160],
              p1: [440, 48],
              p2: [520, 196],
              p3: [596, 86],
              stroke: "var(--vv-wheat)",
              strokeWidth: 3,
              start: 0,
              end: {
                keyframes: [
                  { t: 0.4, value: 0 },
                  { t: 2.6, value: 1, ease: "easeOutBack" },
                ],
              },
            },
          ],
        },
      },
      null,
      2,
    ),
  },
];
