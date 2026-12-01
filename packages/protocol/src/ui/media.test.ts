import { describe, expect, it } from "vite-plus/test";

import { extractAttachmentIdFromSrc, normalizeNoteAssetPath, noteFileContentToDataUri, resolveResourceUri } from "./media";

describe("protocol media resource URI rules", () => {
  it("extracts attachment ids from API paths, full URLs, angle brackets, and attachment schemes", () => {
    expect(extractAttachmentIdFromSrc("/api/v1/attachment/att_1")).toBe("att_1");
    expect(extractAttachmentIdFromSrc("<https://host.local/api/v1/attachment/att%202?w=100>")).toBe("att 2");
    expect(extractAttachmentIdFromSrc("attachment:att_3")).toBe("att_3");
    expect(extractAttachmentIdFromSrc("asset/cover.png")).toBeUndefined();
  });

  it("normalizes relative note assets while rejecting direct URIs and leading slashes", () => {
    expect(normalizeNoteAssetPath("./asset/hero.png")).toBe("asset/hero.png");
    expect(normalizeNoteAssetPath("/abs/path/hero.png")).toBeUndefined();
    expect(normalizeNoteAssetPath("file:///abs/hero.png")).toBeUndefined();
    expect(normalizeNoteAssetPath("/api/v1/attachment/a1")).toBeUndefined();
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

  it("resolves attachments, paths, and relative assets consistently across local and remote host modes", () => {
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
        noteFile: { mime: "image/svg+xml", encoding: "utf8", content: "<svg/>", path: "asset/diagram.svg" },
      }),
    ).toBe("data:image/svg+xml;charset=utf-8,%3Csvg%2F%3E");
  });
});
