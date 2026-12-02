import { View, type CanvasRenderingContext2D } from "nsh";

import { t } from "@vibevalley/i18n";

import { playSound } from "../../infra/sound";
import {
  type BugSnake,
  type BugSnakeEnd,
  bugSnakeHeight,
  bugSnakeStepMs,
  bugSnakeWidth,
  crawlBugSnake,
  newBugSnake,
  type SnakeHeading,
  steerBugSnake,
} from "./bugSnake";
import { lcd, drawPattern } from "./lcd";
import { Board, Cover, Help, Stats } from "./LcdView";
import { kept, useArcadeSession } from "./pad";

const cell = 6;
const zoom = 3;
const width = bugSnakeWidth * cell;
const height = bugSnakeHeight * cell;

const game = kept<BugSnake | undefined>(undefined);
const best = kept(0);

/** The head looking right; the other ways are it turned. */
const head = [" #### ", "####.#", "######", "######", "####.#", " #### "];
/** Body segments, striped light and dark, and the tail's tip. */
const segment = [
  [" #### ", "#++++#", "#++++#", "#++++#", "#++++#", " #### "],
  [" #### ", "#....#", "#....#", "#....#", "#....#", " #### "],
] as const;
const tail = ["      ", "  ##  ", " #++# ", " #++# ", "  ##  ", "      "];
const seed = ["   #  ", "  #+# ", " #++# ", " #++# ", "  ##  ", "      "];
/** The bug, its legs in two frames. */
const bug = [
  [" #  # ", "# ## #", " #### ", "######", " #### ", "#    #"],
  [" #  # ", "  ##  ", "######", " #### ", "######", "      "],
] as const;

/** Rows turned a quarter clockwise. */
const turned = (rows: readonly string[]) =>
  rows.map((_, y) =>
    rows
      .map((row) => row[y])
      .toReversed()
      .join(""),
  );
const heads: Record<SnakeHeading, readonly string[]> = { right: head, down: turned(head), left: turned(turned(head)), up: turned(turned(turned(head))) };

const ended: Record<BugSnakeEnd, string> = {
  wall: t("web.farm.phone.bugs.ended.wall"),
  self: t("web.farm.phone.bugs.ended.self"),
  full: t("web.farm.phone.bugs.ended.full"),
};

const five = (n: number) => String(n).padStart(5, "0");

export function BugSnakeGame() {
  const {
    state: g,
    setState: setG,
    top,
    playing,
  } = useArcadeSession({
    game,
    best,
    create: newBugSnake,
    isOver: (s) => s.over !== undefined,
    scoreOf: (s) => s.score,
    overSound: "thud",
    stepMs: bugSnakeStepMs,
    step: crawlBugSnake,
    onTransition: (was, next) => {
      if (was && next.eaten > was.eaten) playSound("pick");
      if (was && next.bugs > was.bugs) playSound("coin");
      if (was && next.bug !== undefined && was.bug === undefined) playSound("bug");
    },
    onActiveInput: (button, now) => {
      if (button !== "a") setG(steerBugSnake(now, button));
    },
  });

  const draw = (ctx: CanvasRenderingContext2D) => {
    const state = g();
    ctx.fillStyle = lcd.paper;
    ctx.fillRect(0, 0, width, height);
    ctx.fillStyle = lcd.light;
    for (let y = 0; y < bugSnakeHeight; y++) for (let x = 0; x < bugSnakeWidth; x++) ctx.fillRect(x * cell + 2, y * cell + 3, 2, 1);
    if (!state) return;
    const paintSprite = (picture: readonly string[], c: number) => drawPattern(ctx, picture, (c % bugSnakeWidth) * cell, Math.floor(c / bugSnakeWidth) * cell);
    paintSprite(seed, state.food);
    // It blinks its last ten ticks, before it flies off.
    if (state.bug !== undefined && (state.bugLeft > 10 || Math.floor(state.bugLeft / 2) % 2 === 0)) {
      paintSprite(state.bugLeft % 2 === 0 ? bug[0] : bug[1], state.bug);
    }
    state.body.forEach((c, i) => paintSprite(i === 0 ? heads[state.heading] : i === state.body.length - 1 ? tail : i % 2 === 0 ? segment[0] : segment[1], c));
  };
  const score = () => g()?.score ?? 0;
  const status = () => {
    const over = g()?.over;
    return over ? ended[over] : g() ? t("web.farm.phone.paused") : t("web.farm.phone.game.bugs");
  };
  return (
    <View testID="bugs" class="flex-1 items-center px-1 pt-3">
      <Stats label={t("web.farm.phone.game.bugs")} value={t("web.farm.phone.blocks.best") + " " + five(Math.max(score(), top()))} />
      <View class="mt-1 mb-2 w-full">
        <Stats label={t("web.farm.phone.bugs.tally", { seeds: g()?.eaten ?? 0, bugs: g()?.bugs ?? 0 })} value={five(score())} />
      </View>
      <Board label={t("web.farm.phone.bugs.field")} width={width} height={height} zoom={zoom} draw={draw}>
        <If when={!playing() || g()?.over !== undefined}>
          <Cover
            lines={[
              status(),
              t("web.farm.phone.pressA", { what: t(g()?.over ? "web.farm.phone.again" : g() ? "web.farm.phone.resume" : "web.farm.phone.start") }),
            ]}
          />
        </If>
      </Board>
      <Help lines={[t("web.farm.phone.bugs.help"), t("web.farm.phone.bugs.help2")]} />
    </View>
  );
}
