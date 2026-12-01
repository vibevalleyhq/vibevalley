// Sandboxed preview document assembly (features/note/frame.ts): strict CSP
// injection without relaxing same-origin or network rules.
import "../../infra/polyfill";
import { expect, test } from "nsh/test";

import { withPolicy } from "./frame";

test("the policy goes in after <head>, else after the doctype, else first", () => {
  expect(withPolicy("<html><head><title>x</title></head></html>")).toMatch(/^<html><head><meta http-equiv="Content-Security-Policy"/u);
  expect(withPolicy("<!doctype html><p>x</p>")).toMatch(/^<!doctype html><meta http-equiv/u);
  expect(withPolicy("<p>x</p>")).toMatch(/^<meta http-equiv/u);
});
