export const FACTS = [
  { key: "views", n: 2, art: { kind: "tile", name: "b_study_courtyard" } },
  // 7 species × 4 outfits (SpeciesValues, OutfitValues in packages/protocol/src/agent/shapes.ts).
  { key: "looks", n: 28, art: { kind: "avatar", name: "species-bear" } },
  // 9 courtyard beds in apps/mac/src/diorama/scene.rs (BEDS: 6 active slots + 3 unlocked decorative plots).
  { key: "plots", n: 9, art: { kind: "tile", name: "t_crop_wheat" } },
  { key: "achievements", n: 21, art: { kind: "tile", name: "b_notice_pavilion" } },
  // GameId in apps/mac/ui/farm/PhoneGames.tsx.
  { key: "games", n: 5, art: { kind: "tile", name: "p_boat" } },
  // WeChat, Feishu, QQ (packages/protocol/src/connector/shapes.gen.ts, ConnectorIDValues).
  { key: "connectors", n: 3, art: { kind: "engine", name: "connector-weixin" } },
] as const;
