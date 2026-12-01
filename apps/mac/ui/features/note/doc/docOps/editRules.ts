import type { DocBlock } from "@vibevalley/protocol";

import table from "./editRules.gen.json";

// Rules written by `vibevalley_core::note::edit_rules` (`just gen-goldens`); this file only looks them up.
type ListEnter = "split" | "outdent" | "leaveList";
type BackspaceAtStart = "becomeParagraph" | "joinPrevious" | "removeEmpty" | "nothing";
type TextBlock = "prose" | "heading" | "todo" | "quote" | "bulleted" | "numbered" | "other";

const LIST_ENTER: ReadonlyMap<string, string> = new Map(Object.entries(table.listItemEnter));
const BACKSPACE: ReadonlyMap<string, string> = new Map(Object.entries(table.backspaceAtStart));

function isListEnter(v: string | undefined): v is ListEnter {
  return v === "split" || v === "outdent" || v === "leaveList";
}

function isBackspaceAtStart(v: string | undefined): v is BackspaceAtStart {
  return v === "becomeParagraph" || v === "joinPrevious" || v === "removeEmpty" || v === "nothing";
}

function textBlockOf(block: DocBlock): TextBlock {
  switch (block.type) {
    case "prose":
    case "heading":
    case "todo":
    case "quote":
    case "bulleted":
    case "numbered":
      return block.type;
    default:
      return "other";
  }
}

/** Enter in a list item: `empty` when the text on both sides of the caret is blank. */
export function listItemEnter(empty: boolean, nestedInListItem: boolean): ListEnter {
  const hit = LIST_ENTER.get(`${String(empty)}:${String(nestedInListItem)}`);
  return isListEnter(hit) ? hit : "split";
}

/** Backspace at the start of `block`, after `previous` (none for a first block). */
export function backspaceAtStart(block: DocBlock, previous: DocBlock | undefined, empty: boolean): BackspaceAtStart {
  const prev = previous === undefined ? "none" : textBlockOf(previous);
  const hit = BACKSPACE.get(`${textBlockOf(block)}:${prev}:${String(empty)}`);
  return isBackspaceAtStart(hit) ? hit : "nothing";
}
