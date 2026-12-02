import { describe, expect, test } from "vite-plus/test";

import { issueId, noteId, SuggestionId } from "../schema";
import { canonicalizeInput, endpointQueryKey, endpointReadTags, endpointWriteTags, resourceTag, resourceTagKey, tagsOverlap } from "./resources";

describe("protocol store resource tags & endpoint invalidation table", () => {
  test("canonicalizeInput sorts object keys and strips undefined fields deterministically", () => {
    const a = canonicalizeInput({ z: 1, a: "x", ignored: undefined, nested: { b: true, a: 2, skip: undefined } });
    const b = canonicalizeInput({ a: "x", nested: { a: 2, b: true }, z: 1 });
    expect(a).toBe(b);
    expect(canonicalizeInput(undefined)).toBe("");
    expect(endpointQueryKey("agent.list", undefined)).toEqual(["agent.list"]);
    expect(endpointQueryKey("note.base.view", { id: noteId("n1"), viewId: "v1" })).toEqual(["note.base.view", '{"id":"n1","viewId":"v1"}']);
  });

  test("resourceTagKey produces collision-free keys and tagsOverlap checks intersections", () => {
    expect(resourceTagKey(resourceTag.notes())).toBe("notes");
    expect(resourceTagKey(resourceTag.note("n1"))).toBe("note:n1");
    expect(resourceTagKey(resourceTag.noteDoc("n1"))).toBe("note-doc:n1");
    expect(resourceTagKey(resourceTag.noteLinks("issue", "i42"))).toBe("note-links:issue:i42");

    expect(tagsOverlap([resourceTag.note("n1")], [resourceTag.notes()])).toBe(false);
    expect(tagsOverlap([resourceTag.note("n1")], [resourceTag.note("n1")])).toBe(true);
    expect(tagsOverlap([resourceTag.noteDoc("n1")], [resourceTag.note("n1"), resourceTag.noteDoc("n1")])).toBe(true);
    expect(tagsOverlap([], [resourceTag.notes()])).toBe(false);
  });

  test("endpointReadTags maps note, link, library, and metadata queries accurately", () => {
    expect(endpointReadTags("note.list", {})).toEqual([resourceTag.notes()]);
    expect(endpointReadTags("note.get", { id: noteId("n1") })).toEqual([resourceTag.note("n1")]);
    expect(endpointReadTags("note.doc.view", { id: noteId("n1") })).toEqual([resourceTag.noteDoc("n1")]);
    expect(endpointReadTags("note.base.view", { id: noteId("n1") })).toEqual([resourceTag.noteBase("n1")]);
    expect(endpointReadTags("entity.link.list", { entityKind: "issue", entityId: "i7" })).toEqual([resourceTag.noteLinks("issue", "i7")]);
    expect(endpointReadTags("library.item.list", {})).toEqual([resourceTag.library()]);
    expect(endpointReadTags("agent.list", undefined)).toEqual([resourceTag.agents()]);
  });

  test("endpointWriteTags derives precise invalidation sets from op inputs and file paths", () => {
    const docWrite = endpointWriteTags("note.file.write", {
      id: noteId("n1"),
      files: [{ path: "structure/doc.json", content: "{}" }],
    });
    expect(docWrite.map(resourceTagKey)).toEqual(["note:n1", "notes", "note-files:n1", "note-doc:n1", "note-links:note:n1"]);

    const baseWrite = endpointWriteTags("note.file.write", {
      id: noteId("n2"),
      files: [{ path: "structure/base.json", content: "{}" }],
    });
    expect(baseWrite.map(resourceTagKey)).toEqual(["note:n2", "notes", "note-files:n2", "note-base:n2"]);

    const linkDelete = endpointWriteTags("entity.link.delete", {
      source: { kind: "note", id: noteId("n1") },
      kind: "related",
      target: { kind: "issue", id: issueId("i9") },
    });
    expect(linkDelete.map(resourceTagKey)).toEqual(["note-links:note:n1", "note-links:issue:i9"]);

    const sugAccept = endpointWriteTags("note.suggestion.accept", {
      id: noteId("n1"),
      suggestion: SuggestionId.parse("s1"),
    });
    expect(sugAccept.map(resourceTagKey)).toEqual(["note-suggestions:n1", "note-doc:n1", "note-links:note:n1", "note:n1"]);

    const noteUpdate = endpointWriteTags("note.update", { id: noteId("n1"), issue: "i9" });
    expect(noteUpdate.map(resourceTagKey)).toEqual(["note:n1", "notes", "note-links:issue:i9"]);

    const restore = endpointWriteTags("note.history.restore", { id: noteId("n1"), frontiers: "f1" });
    expect(tagsOverlap([resourceTag.noteDoc("n1")], restore)).toBe(true);
    expect(tagsOverlap([resourceTag.noteBase("n1")], restore)).toBe(true);
    expect(tagsOverlap([resourceTag.notes()], restore)).toBe(true);
    expect(tagsOverlap([resourceTag.note("n2")], restore)).toBe(false);
  });
});
