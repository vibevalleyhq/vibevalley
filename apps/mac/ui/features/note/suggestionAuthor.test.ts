import { expect, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import { LOCAL_USER_PARTICIPANT } from "@vibevalley/protocol";

import { isOwnSuggestionAuthor, suggestionAuthorName } from "./suggestionAuthor";

test("regression: the local participant user:self is the viewer's own suggestion, not a stranger's", () => {
  setLocale("en");
  expect(isOwnSuggestionAuthor(LOCAL_USER_PARTICIPANT)).toBe(true);
  expect(isOwnSuggestionAuthor("user")).toBe(true);
  expect(isOwnSuggestionAuthor("agent:frontend")).toBe(false);
  expect(isOwnSuggestionAuthor("session:s1:turn:2")).toBe(false);
  expect(suggestionAuthorName(LOCAL_USER_PARTICIPANT, [])).toBe(suggestionAuthorName("user", []));
});
