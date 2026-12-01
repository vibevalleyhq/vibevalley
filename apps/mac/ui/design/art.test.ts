import "../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import { orchestratorPortraitUrl, ownerPortraitUrl, ROLE_AVATARS, roleAvatarUrl, speciesPortraitUrl } from "./art";
import { portraitRailDpr } from "./domain/Face";

describe("design/art portrait thumbnails", () => {
  test("selects 1x/2x rail thumbnails when railDpr is given and 256px masters otherwise", () => {
    const dir = "/assets";

    for (const avatar of ROLE_AVATARS) {
      expect(roleAvatarUrl(dir, avatar)).toBe(`file:///assets/avatars/${avatar}.png`);
      expect(roleAvatarUrl(dir, avatar, 1)).toBe(`file:///assets/avatars/rail/${avatar}-1x.png`);
      expect(roleAvatarUrl(dir, avatar, 2)).toBe(`file:///assets/avatars/rail/${avatar}-2x.png`);
    }
    expect(roleAvatarUrl(dir, "unknown-avatar", 2)).toBeUndefined();

    expect(speciesPortraitUrl(dir, "fox")).toBe("file:///assets/avatars/species-fox.png");
    expect(speciesPortraitUrl(dir, "fox", 1)).toBe("file:///assets/avatars/rail/species-fox-1x.png");
    expect(speciesPortraitUrl(dir, "fox", 2)).toBe("file:///assets/avatars/rail/species-fox-2x.png");
    expect(speciesPortraitUrl(dir, "unknown", 2)).toBe("file:///assets/avatars/rail/species-bear-2x.png");

    expect(orchestratorPortraitUrl(dir, "farmer")).toBe("file:///assets/avatars/manager-default.png");
    expect(orchestratorPortraitUrl(dir, "farmer", 1)).toBe("file:///assets/avatars/rail/manager-default-1x.png");
    expect(orchestratorPortraitUrl(dir, "farmer", 2)).toBe("file:///assets/avatars/rail/manager-default-2x.png");

    expect(ownerPortraitUrl(dir)).toBe("file:///assets/avatars/owner.png");
    expect(ownerPortraitUrl(dir, 1)).toBe("file:///assets/avatars/rail/owner-1x.png");
    expect(ownerPortraitUrl(dir, 2)).toBe("file:///assets/avatars/rail/owner-2x.png");
  });

  test("portraitRailDpr uses 38px/76px thumbnails up to 40pt and full masters above", () => {
    expect(portraitRailDpr(16, 2)).toBe(2);
    expect(portraitRailDpr(34, 2)).toBe(2);
    expect(portraitRailDpr(40, 2)).toBe(2);
    expect(portraitRailDpr(40, 1)).toBe(1);
    expect(portraitRailDpr(44, 2)).toBeUndefined();
    expect(portraitRailDpr(64, 2)).toBeUndefined();
  });
});
