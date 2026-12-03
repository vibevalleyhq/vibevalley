import { describe, expect, it } from "vite-plus/test";

import {
  attachmentResourceUri,
  extractAttachmentIdFromSrc,
  extractNoteAssetFromSrc,
  normalizeNoteAssetPath,
  noteFileContentToDataUri,
  resolveResourceUri,
} from "./media";

describe("protocol media resource URI rules", () => {
  it("extracts attachment ids from vv://, API paths, full URLs, angle brackets, and attachment schemes", () => {
    expect(extractAttachmentIdFromSrc("vv://attachment/att_1")).toBe("att_1");
    expect(extractAttachmentIdFromSrc("<vv://attachment/att%202>")).toBe("att 2");
    expect(extractAttachmentIdFromSrc(attachmentResourceUri("att_3"))).toBe("att_3");
    expect(extractAttachmentIdFromSrc("vv://attachment/")).toBeUndefined();
    expect(extractAttachmentIdFromSrc("vv://attachment/a/b")).toBeUndefined();
    expect(extractAttachmentIdFromSrc("vv://attachment/a?x=1")).toBeUndefined();
    expect(extractAttachmentIdFromSrc("vv://attachment/%ZZ")).toBeUndefined();
    expect(extractAttachmentIdFromSrc("/api/v1/attachment/att_1")).toBe("att_1");
    expect(extractAttachmentIdFromSrc("<https://host.local/api/v1/attachment/att%202?w=100>")).toBe("att 2");
    expect(extractAttachmentIdFromSrc("attachment:att_3")).toBe("att_3");
    expect(extractAttachmentIdFromSrc("asset/cover.png")).toBeUndefined();
  });

  it("extracts typed note asset references from canonical vv://note/<id>/asset[s]/<path> URIs", () => {
    expect(extractNoteAssetFromSrc("vv://note/n1/asset/hero.png")).toEqual({ noteId: "n1", path: "asset/hero.png" });
    expect(extractNoteAssetFromSrc("vv://note/n1/assets/img/hero%20shot.png")).toEqual({ noteId: "n1", path: "asset/img/hero shot.png" });
    expect(extractNoteAssetFromSrc("<vv://note/n_2/asset/diagram.svg>")).toEqual({ noteId: "n_2", path: "asset/diagram.svg" });
    expect(extractNoteAssetFromSrc("vv://note/n1/asset/../secret.png")).toBeUndefined();
    expect(extractNoteAssetFromSrc("vv://note/n1/assets/./hero.png")).toBeUndefined();
    expect(extractNoteAssetFromSrc("vv://note/n1/assets//hero.png")).toBeUndefined();
    expect(extractNoteAssetFromSrc("vv://note/n1/asset/hero.png?raw=1")).toBeUndefined();
    expect(extractNoteAssetFromSrc("vv://note/n1")).toBeUndefined();
    expect(extractNoteAssetFromSrc("vv://attachment/att_1")).toBeUndefined();
  });

  it("normalizes relative and vv:// note assets while rejecting direct URIs, leading slashes, and other vv:// URIs", () => {
    expect(normalizeNoteAssetPath("./asset/hero.png")).toBe("asset/hero.png");
    expect(normalizeNoteAssetPath("vv://note/n1/asset/hero.png")).toBe("asset/hero.png");
    expect(normalizeNoteAssetPath("vv://note/n1/assets/img/hero.png")).toBe("asset/img/hero.png");
    expect(normalizeNoteAssetPath("/abs/path/hero.png")).toBeUndefined();
    expect(normalizeNoteAssetPath("file:///abs/hero.png")).toBeUndefined();
    expect(normalizeNoteAssetPath("/api/v1/attachment/a1")).toBeUndefined();
    expect(normalizeNoteAssetPath("vv://attachment/a1")).toBeUndefined();
    expect(normalizeNoteAssetPath("vv://issue/i42")).toBeUndefined();
    expect(normalizeNoteAssetPath("vv://note/n1")).toBeUndefined();
    expect(normalizeNoteAssetPath("<vv://note/n1/asset/../secret.png>")).toBeUndefined();
    expect(normalizeNoteAssetPath("<vv://issue/42>")).toBeUndefined();
    expect(normalizeNoteAssetPath("<vv://note/n1>")).toBeUndefined();
    expect(normalizeNoteAssetPath("<file:///abs/hero.png>")).toBeUndefined();
  });

  it("encodes base64 and svg utf8 note files as data URIs", () => {
    expect(
      noteFileContentToDataUri({
        mime: "application/octet-stream",
        encoding: "base64",
        content: "AAAA",
        path: "asset/shot.webp",
      }),
    ).toBe("data:image/webp;base64,AAAA");
    expect(
      noteFileContentToDataUri({
        mime: "text/plain",
        encoding: "utf8",
        content: "<svg/>",
        path: "asset/diagram.svg",
      }),
    ).toBe("data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E");
  });

  it("resolves canonical vv:// URIs, legacy attachments, paths, and relative assets across local and remote host modes", () => {
    expect(resolveResourceUri("vv://attachment/att_1", { kind: "local", attachmentPath: "/tmp/my shot.png" })).toBe("file:///tmp/my%20shot.png");
    expect(resolveResourceUri("vv://attachment/att_1", { kind: "local" })).toBeUndefined();
    const signedVvRemote = resolveResourceUri(attachmentResourceUri("att_1"), {
      kind: "remote",
      baseUrl: "https://mac.tail.ts.net/",
      signedUrl: "/api/v1/attachment/att_1?did=dev_1&exp=1800000000000&sig=deadbeef",
    });
    expect(signedVvRemote).toBe("https://mac.tail.ts.net/api/v1/attachment/att_1?did=dev_1&exp=1800000000000&sig=deadbeef");
    expect(resolveResourceUri("vv://attachment/att_2", { kind: "remote", baseUrl: "https://mac.tail.ts.net" })).toBe(
      "https://mac.tail.ts.net/api/v1/attachment/att_2",
    );

    const svgNoteFile = { mime: "image/svg+xml", encoding: "utf8" as const, content: "<svg/>", path: "asset/diagram.svg" };
    expect(resolveResourceUri("vv://note/n1/asset/diagram.svg", { kind: "local", noteFile: svgNoteFile })).toBe(
      "data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E",
    );
    expect(resolveResourceUri("vv://note/n1/assets/diagram.svg", { kind: "local" })).toBeUndefined();
    expect(
      resolveResourceUri("vv://note/n1/asset/diagram.svg", {
        kind: "remote",
        baseUrl: "https://mac.tail.ts.net",
        noteFile: svgNoteFile,
      }),
    ).toBe("data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E");
    expect(
      resolveResourceUri("vv://note/n1/assets/diagram.svg", {
        kind: "remote",
        baseUrl: "https://mac.tail.ts.net",
        signedUrl: "/api/v1/note/n1/asset/diagram.svg?sig=abc",
      }),
    ).toBe("https://mac.tail.ts.net/api/v1/note/n1/asset/diagram.svg?sig=abc");
    expect(resolveResourceUri("vv://issue/i42", { kind: "local", noteFile: svgNoteFile })).toBeUndefined();
    expect(resolveResourceUri("vv://issue/i42", { kind: "remote", baseUrl: "https://mac.tail.ts.net", noteFile: svgNoteFile })).toBeUndefined();

    expect(resolveResourceUri("/api/v1/attachment/att_1", { kind: "local", attachmentPath: "/tmp/my shot.png" })).toBe("file:///tmp/my%20shot.png");
    const signedRemote = resolveResourceUri("/api/v1/attachment/att_1", {
      kind: "remote",
      baseUrl: "https://mac.tail.ts.net/",
      signedUrl: "/api/v1/attachment/att_1?did=dev_1&exp=1800000000000&sig=deadbeef",
    });
    expect(signedRemote).toBe("https://mac.tail.ts.net/api/v1/attachment/att_1?did=dev_1&exp=1800000000000&sig=deadbeef");
    expect(signedRemote).not.toContain("token=");
    expect(signedRemote).not.toContain("vv_dev_");
    expect(resolveResourceUri("attachment:att_2", { kind: "remote", baseUrl: "https://mac.tail.ts.net" })).toBe(
      "https://mac.tail.ts.net/api/v1/attachment/att_2",
    );
    expect(resolveResourceUri("file:///Users/me/secret.png", { kind: "local" })).toBe("file:///Users/me/secret.png");
    expect(resolveResourceUri("file:///Users/me/secret.png", { kind: "remote", baseUrl: "https://mac.tail.ts.net" })).toBeUndefined();
    expect(resolveResourceUri("/Users/me/secret.png", { kind: "remote", baseUrl: "https://mac.tail.ts.net" })).toBeUndefined();
    expect(
      resolveResourceUri("asset/diagram.svg", {
        kind: "remote",
        baseUrl: "https://mac.tail.ts.net",
        noteFile: svgNoteFile,
      }),
    ).toBe("data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E");
  });
});
