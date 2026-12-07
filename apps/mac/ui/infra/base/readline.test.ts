import { expect, test } from "nsh/test";

import { applyReadline, inferCaretAfterEdit } from "./readline";

test("ctrl+a / ctrl+e jump to logical line start and end in multiline drafts", () => {
  const text = "first line\nsecond line\nthird";
  expect(applyReadline(text, { start: 15, end: 15 }, "lineStart")).toEqual({ text, caret: 11, changed: false });
  expect(applyReadline(text, { start: 15, end: 15 }, "lineEnd")).toEqual({ text, caret: 22, changed: false });
  expect(applyReadline(text, { start: 3, end: 3 }, "lineStart").caret).toBe(0);
  expect(applyReadline(text, { start: 25, end: 25 }, "lineEnd").caret).toBe(text.length);
});

test("ctrl+b / ctrl+f / ctrl+p / ctrl+n move across code points and lines", () => {
  const text = "hi 👋\nnext";
  // 👋 is a UTF-16 surrogate pair at offsets 3..5.
  expect(applyReadline(text, { start: 5, end: 5 }, "charBack").caret).toBe(3);
  expect(applyReadline(text, { start: 3, end: 3 }, "charForward").caret).toBe(5);
  expect(applyReadline(text, { start: 2, end: 5 }, "charBack").caret).toBe(2);
  expect(applyReadline(text, { start: 2, end: 5 }, "charForward").caret).toBe(5);

  const lines = "abcdef\nxy\n12345";
  // From 'e' (col 4) down to short line 'xy' clamps to end of 'xy' (offset 9).
  expect(applyReadline(lines, { start: 4, end: 4 }, "lineDown").caret).toBe(9);
  // From '4' (line 2, col 3) up to 'xy' clamps to offset 9; from '2' (col 1) up lands on 'y' (offset 8).
  expect(applyReadline(lines, { start: 11, end: 11 }, "lineUp").caret).toBe(8);
  expect(applyReadline(lines, { start: 2, end: 2 }, "lineUp").caret).toBe(0);
  expect(applyReadline(lines, { start: 12, end: 12 }, "lineDown").caret).toBe(lines.length);
});

test("ctrl+k / ctrl+u / ctrl+w / ctrl+h / ctrl+d edit like macOS Cocoa / Readline", () => {
  expect(applyReadline("hello world\nnext", { start: 5, end: 5 }, "killToLineEnd")).toEqual({
    text: "hello\nnext",
    caret: 5,
    changed: true,
  });
  // At EOL, Ctrl+K joins the next line by deleting the newline.
  expect(applyReadline("hello\nnext", { start: 5, end: 5 }, "killToLineEnd")).toEqual({
    text: "hellonext",
    caret: 5,
    changed: true,
  });

  expect(applyReadline("first\nhello world", { start: 11, end: 11 }, "killToLineStart")).toEqual({
    text: "first\n world",
    caret: 6,
    changed: true,
  });
  // At line start, Ctrl+U deletes the preceding newline.
  expect(applyReadline("first\nsecond", { start: 6, end: 6 }, "killToLineStart")).toEqual({
    text: "firstsecond",
    caret: 5,
    changed: true,
  });

  expect(applyReadline("foo bar   ", { start: 10, end: 10 }, "killWordBack")).toEqual({
    text: "foo ",
    caret: 4,
    changed: true,
  });
  expect(applyReadline("foo/bar", { start: 7, end: 7 }, "killWordBack")).toEqual({
    text: "foo/",
    caret: 4,
    changed: true,
  });

  expect(applyReadline("hi 👋!", { start: 5, end: 5 }, "deleteBack")).toEqual({
    text: "hi !",
    caret: 3,
    changed: true,
  });
  expect(applyReadline("hi 👋!", { start: 3, end: 3 }, "deleteForward")).toEqual({
    text: "hi !",
    caret: 3,
    changed: true,
  });
});

test("inferCaretAfterEdit locates inserted or deleted caret position", () => {
  expect(inferCaretAfterEdit("hello", "hello world")).toBe(11);
  expect(inferCaretAfterEdit("hello world", "hello there world")).toBe(12);
  expect(inferCaretAfterEdit("hello world", "hello")).toBe(5);
});
