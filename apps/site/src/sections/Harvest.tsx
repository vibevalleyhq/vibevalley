import { createSignal } from "solid-js";

import { JOB } from "../base/story";
/** @jsxImportSource @solidjs/web */
import type { Copy } from "../i18n/zh";
import { Icon } from "../ui/icons";
import { observeVisibility, createReveal, createScrollAnimation } from "../ui/scroll";
import { CountUp } from "../ui/ui";

/** While the band crosses the screen, from its top at the screen's bottom to its bottom at the screen's top. */
const CROSSING: ["start end", "end start"] = ["start end", "end start"];
interface Props {
  copy: Copy["harvest"];
  /** The ripe Papertrails plots, the row behind and the row in front. */
  rows: [string[], string[]];
  lantern: string;
}
export default function Harvest(props: Props) {
  const ref = createReveal<HTMLElement>();
  const back = createScrollAnimation<HTMLDivElement>(ref, CROSSING, () => [{ keyframes: { transform: ["translateX(-50px)", "translateX(50px)"] } }]);
  const front = createScrollAnimation<HTMLDivElement>(ref, CROSSING, () => [{ keyframes: { transform: ["translateX(110px)", "translateX(-110px)"] } }]);
  observeVisibility(ref);
  return (
    <section
      ref={ref.set}
      id="harvest"
      aria-labelledby="harvest-title"
      class="relative overflow-hidden border-y border-border-soft/40 bg-[image:var(--scene-harvest-background)] px-4 py-[clamp(96px,13vw,170px)]"
    >
      <div ref={back.set} aria-hidden="true" class="absolute top-[5%] -left-[10%] flex w-[120%] items-end gap-5 opacity-55">
        {props.rows[0].map((src) => (
          <img loading="lazy" src={src} alt="" class="w-22 sm:w-28 max-w-none" />
        ))}
      </div>
      <div ref={front.set} aria-hidden="true" class="absolute -bottom-[5%] -left-[10%] flex w-[120%] items-end gap-6">
        {props.rows[1].map((src) => (
          <img loading="lazy" src={src} alt="" class="w-28 sm:w-36 max-w-none drop-shadow-[0_6px_12px_rgb(91_67_43_/_0.25)]" />
        ))}
      </div>
      {/* Keep editorial text legible over the golden wheat band. */}
      <div aria-hidden="true" class="absolute inset-0 bg-[image:var(--scene-harvest-shade)]" />
      <div class="relative mx-auto max-w-230 text-center text-paper-core">
        <div aria-hidden="true" class="mb-4 flex justify-center gap-4">
          {[0, 1, 2].map((i) => (
            <img
              loading="lazy"
              src={props.lantern}
              alt=""
              class="h-12 sm:h-14 w-auto drop-shadow-[0_4px_10px_rgb(47_31_19_/_0.35)] motion-safe:[animation-name:title-float] motion-safe:[animation-duration:5000ms] motion-safe:[animation-timing-function:ease-in-out] motion-safe:[animation-iteration-count:infinite]"
              style={{
                "animation-delay": `${i * -1.6}s`,
              }}
            />
          ))}
        </div>
        <h2 id="harvest-title" data-reveal class="text-[length:clamp(38px,7.2vw,90px)] leading-[1.18] [text-shadow:var(--text-shadow-title)]">
          {props.copy.title.map((line) => (
            <span class="block">{line}</span>
          ))}
        </h2>
        <p data-reveal={120} class="mx-auto mt-5 max-w-[36em] text-lg sm:text-xl text-balance [text-shadow:var(--text-shadow-thin)]">
          {props.copy.text}
        </p>
        <HarvestList copy={props.copy.card} />
      </div>
    </section>
  );
}

function HarvestList(props: { copy: Copy["harvest"]["card"] }) {
  const [split, setSplit] = createSignal(54);
  return (
    <div
      data-reveal={240}
      class="mx-auto mt-9 w-[min(560px,100%)] rounded-lg border border-border-soft/55 bg-card [box-shadow:var(--inset-shadow-rim),_var(--shadow-card-lg)] p-5 text-left text-bark-900"
    >
      <div class="flex items-center gap-3">
        <span class="grid h-10 w-10 shrink-0 place-items-center rounded-md border border-border-soft/35 bg-cream-100 text-leaf-700">
          <Icon name="harvest" class="h-5 w-5" />
        </span>
        <div class="min-w-0 flex-1">
          <p class="font-display text-lg font-bold leading-none">{props.copy.title}</p>
          <p class="mt-1 truncate text-sm text-bark-800">{props.copy.job}</p>
        </div>
        <span class="shrink-0 rounded-sm border border-leaf-700/35 bg-leaf-300/60 px-2.5 py-1 font-sans text-xs font-semibold leading-none text-leaf-700">
          {props.copy.badge}
        </span>
      </div>

      {/* KPI summary row */}
      <dl class="mt-4 grid grid-cols-3 gap-2.5 text-center">
        <div class="rounded-sm border border-border-soft/30 bg-cream-100 px-2 py-2.5">
          <dt class="[clip-path:inset(50%)] whitespace-nowrap border-0 w-px h-px -m-px p-0 absolute overflow-hidden">{props.copy.commits}</dt>
          <dd class="font-display text-3xl font-bold leading-none">
            <CountUp to={JOB.commits} />
          </dd>
          <dd class="mt-1 text-xs text-bark-800">{props.copy.commits}</dd>
        </div>
        <div class="rounded-sm border border-border-soft/30 bg-cream-100 px-2 py-2.5">
          <dt class="[clip-path:inset(50%)] whitespace-nowrap border-0 w-px h-px -m-px p-0 absolute overflow-hidden">{props.copy.files}</dt>
          <dd class="font-display text-3xl font-bold leading-none">
            <CountUp to={JOB.files} />
          </dd>
          <dd class="mt-1 text-xs text-bark-800">{props.copy.files}</dd>
        </div>
        <div class="rounded-sm border border-border-soft/30 bg-cream-100 px-2 py-2.5">
          <dt class="[clip-path:inset(50%)] whitespace-nowrap border-0 w-px h-px -m-px p-0 absolute overflow-hidden">{props.copy.lines}</dt>
          <dd class="font-display text-xl sm:text-2xl font-bold leading-none sm:leading-none whitespace-nowrap">
            <span class="text-leaf-700">
              +<CountUp to={JOB.plus} />
            </span>{" "}
            <span class="text-berry">
              −<CountUp to={JOB.minus} />
            </span>
          </dd>
          <dd class="mt-1 text-xs text-bark-800">{props.copy.lines}</dd>
        </div>
      </dl>

      {/* Visual Harvest proofs: Before/After comparison slider + SVG flow + clean commit chain */}
      <div class="mt-3 grid grid-cols-[minmax(0,1fr)] sm:grid-cols-2 gap-2.5">
        <div class="rounded-sm border border-border-soft/30 bg-cream-100 p-2.5">
          <div class="mb-1.5 flex items-center justify-between text-[11px] font-semibold text-bark-800">
            <span>{props.copy.before}</span>
            <span>{props.copy.after}</span>
          </div>
          <div class="relative h-14 overflow-hidden rounded-sm border border-border-soft/30 bg-cream-50 font-mono text-[11px]">
            <div class="flex h-full items-center justify-end bg-leaf-300/45 px-2.5 text-leaf-700">{props.copy.afterSummary}</div>
            <div
              class="absolute inset-y-0 left-0 flex items-center overflow-hidden border-r-2 border-bark-900 bg-warn px-2.5 whitespace-nowrap text-berry"
              style={{ width: `${split()}%` }}
            >
              {props.copy.beforeSummary}
            </div>
            <span
              aria-hidden="true"
              class="pointer-events-none absolute top-1/2 h-4 w-4 -translate-1/2 rounded-full border-2 border-paper-core bg-bark-900 shadow-card-sm"
              style={{ left: `${split()}%` }}
            />
          </div>
          <input
            type="range"
            min={18}
            max={82}
            value={split()}
            aria-label={props.copy.sliderLabel}
            onInput={(event) => setSplit(Number(event.currentTarget.value))}
            class="mt-1.5 block w-full cursor-ew-resize accent-leaf-600"
          />
        </div>

        <div class="flex flex-col justify-between rounded-sm border border-border-soft/30 bg-cream-100 p-2.5">
          <div class="flex items-center justify-between text-[11px] font-semibold text-bark-800">
            <span>{props.copy.diagramTitle}</span>
            <span class="text-leaf-700">{props.copy.tests}</span>
          </div>
          <svg viewBox="0 0 220 38" class="my-1 h-9 w-full" aria-hidden="true">
            <line x1="22" y1="19" x2="198" y2="19" stroke="var(--color-border-soft)" stroke-width="1.5" stroke-dasharray="3 3" />
            {props.copy.diagramNodes.map((node, index) => {
              const cx = 22 + index * 58;
              const fill = index === 3 ? "var(--color-wheat)" : index === 1 ? "var(--color-leaf-500)" : "var(--color-card)";
              const text = index === 1 ? "var(--color-paper-core)" : "var(--color-bark-900)";
              return (
                <g>
                  <rect x={cx - 22} y="7" width="44" height="24" rx="5" fill={fill} stroke="var(--color-border-soft)" stroke-width="1.2" />
                  <text x={cx} y="22" text-anchor="middle" fill={text} font-size="9.5" font-weight="600" font-family="var(--font-mono)">
                    {node}
                  </text>
                </g>
              );
            })}
          </svg>
          <div class="flex flex-wrap gap-1 font-mono text-[11px] leading-none">
            {props.copy.commitChain.map((commit) => (
              <span class="rounded-sm border border-border-soft/30 bg-card px-1.5 py-1 text-bark-800">{commit}</span>
            ))}
          </div>
        </div>
      </div>

      <div class="mt-4 flex items-center justify-between gap-3">
        <span class="flex items-center gap-1.5 text-sm font-medium text-leaf-700">
          <Icon name="check" class="w-4 h-4" />
          {props.copy.clean}
        </span>
        <span class="rounded-sm border border-leaf-700/80 bg-leaf-500 px-3.5 py-1.5 font-sans text-sm font-semibold leading-none text-paper-core shadow-card-sm">
          {props.copy.take}
        </span>
      </div>
    </div>
  );
}
