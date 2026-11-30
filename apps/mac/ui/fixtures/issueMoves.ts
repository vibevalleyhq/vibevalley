import type { IssueMove, IssueMoveOption, IssueStatus } from "@vibevalley/protocol";

import golden from "./issueMoves.golden.json";

type MoveTable = Readonly<Record<"sent" | "unsent", Readonly<Record<string, Readonly<Record<string, IssueMove | null>>>>>>;

const table = golden as MoveTable;

/**
 * The `Issue.moves` the server sends for an issue in `from`, limited to `to`: each move's kind comes from
 * `issueMoves.golden.json`, which `crates/core/src/moves.rs` checks against `status_move`. `from` itself is skipped,
 * as the server never offers it; any other target it would refuse throws, so a fixture cannot offer a move the
 * board never gets.
 */
export function movesFrom(from: IssueStatus, to: readonly IssueStatus[], sent = false): IssueMoveOption[] {
  const row = table[sent ? "sent" : "unsent"][from] ?? {};
  return to
    .filter((target) => target !== from)
    .map((target) => {
      const does = row[target];
      if (does === undefined || does === null) throw new Error(`fixture: ${sent ? "a sent" : "an unsent"} ${from} issue cannot move to ${target}`);
      return { to: target, does };
    });
}
