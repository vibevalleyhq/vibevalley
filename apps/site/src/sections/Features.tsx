import { FACTS } from "../base/facts";
/** @jsxImportSource @solidjs/web */
import type { Copy } from "../i18n/zh";
import { Icon } from "../ui/icons";
import { createReveal } from "../ui/scroll";
import { CountUp, Heading, Section } from "../ui/ui";

interface Props {
  copy: Pick<Copy, "features" | "runtimes">;
  /** VibeValley's own runtime comes last. */
  runtimes: {
    name: string;
    logo: string;
  }[];
  /** Each of the farm's numbers' Papertrails illustration (src/base/facts.ts), in order. */
  tallies: { src: string; framed: boolean }[];
}

export default function Features(props: Props) {
  const root = createReveal<HTMLElement>();
  return (
    <Section ref={root.set} id="features" alt title={props.copy.features.title}>
      <p data-reveal class="-mt-4 mb-9 max-w-[44em] text-base sm:text-lg text-bark-800">
        {props.copy.features.subtitle}
      </p>
      <div class="grid grid-cols-[minmax(0,1fr)] lg:grid-cols-3 gap-6">
        {props.copy.features.items.map((f, i) => (
          <article
            data-reveal={i * 80}
            class="group/feature-card flex flex-col rounded-lg border border-border-soft/45 bg-card [box-shadow:var(--inset-shadow-rim),_var(--shadow-card)] p-6 transition-[transform,box-shadow] ease-out duration-200 hover:-translate-y-1 hover:shadow-card-lg"
          >
            <div class="mb-4 flex items-center justify-between gap-3">
              <span class="grid h-11 w-11 place-items-center rounded-md border border-border-soft/35 bg-cream-100 text-bark-800 transition-[background-color,color] ease-out duration-200 group-hover/feature-card:bg-leaf-300/60 group-hover/feature-card:text-leaf-700">
                <Icon name={f.icon} class="h-5.5 w-5.5" />
              </span>
              <span class="rounded-sm border border-border-soft/30 bg-cream-100 px-2.5 py-1 font-mono text-xs font-semibold leading-none text-bark-800">
                {f.tag}
              </span>
            </div>
            <h3 class="mb-2 text-xl text-bark-900">{f.title}</h3>
            <p class="text-[length:15px] leading-relaxed text-bark-800">{f.text}</p>
            <ul class="mt-4 space-y-2 border-t border-border-soft/25 pt-4 text-sm text-bark-800">
              {f.points.map((point) => (
                <li class="flex items-start gap-2 leading-snug">
                  <Icon name="check" class="mt-0.5 h-4 w-4 shrink-0 text-leaf-600" />
                  <span>{point}</span>
                </li>
              ))}
            </ul>
          </article>
        ))}
      </div>
      <ul role="list" class="mt-12 grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3.5">
        {FACTS.map((f, i) => {
          const tally = props.tallies[i];
          return (
            <li
              data-reveal={(i % 6) * 60}
              class="flex flex-col items-center rounded-md border border-border-soft/45 bg-card [box-shadow:var(--inset-shadow-rim),_var(--shadow-card)] px-2.5 pt-3.5 pb-3 text-center"
            >
              <img
                loading="lazy"
                src={tally?.src}
                alt=""
                class={["mb-2.5 h-11 w-11 object-contain", tally?.framed === true && "rounded-sm border border-border-soft/35 object-cover shadow-card-sm"]}
              />
              <span class="font-display text-3xl font-bold leading-none text-bark-900">
                <CountUp to={f.n} />
              </span>
              <span class="mt-1.5 text-[length:13px] leading-snug text-balance text-bark-800">{props.copy.features.tally[f.key]}</span>
            </li>
          );
        })}
      </ul>
      <Heading class="mt-18">{props.copy.runtimes.title}</Heading>
      <p data-reveal class="max-w-[44em] text-bark-800">
        {props.copy.runtimes.text}
      </p>
      <div class="mt-7 flex flex-wrap gap-4">
        {props.runtimes.map((r, i) => (
          <span
            data-reveal={i * 90}
            class="flex items-center gap-3 rounded-md border border-border-soft/45 bg-card [box-shadow:var(--inset-shadow-rim),_var(--shadow-card)] px-4.5 py-3 font-sans text-lg font-semibold leading-none text-bark-900 transition-[transform,box-shadow] ease-out duration-200 hover:-translate-y-0.5 hover:shadow-card-lg"
          >
            <img loading="lazy" src={r.logo} alt="" class="w-10 h-10 object-contain" />
            {r.name}
          </span>
        ))}
      </div>
    </Section>
  );
}
