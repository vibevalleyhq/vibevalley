import type { WikiSegment } from "@vibevalley/protocol";

import { coreBridge, setCoreBridgeForTest } from "../infra/rich";
import golden from "./wikilinks.golden.json";

const table = golden as Readonly<Record<string, readonly WikiSegment[] | undefined>>;

/**
 * Headless-test lookup backed by `wikilinks.golden.json`, which `crates/core/src/note/links.rs`
 * pins against `wikilink_segments`. Unknown inputs stay plain text.
 */
export function wikilinkSegmentsFromGolden(text: string): WikiSegment[] {
  const hit = table[text];
  return hit !== undefined ? [...hit] : text ? [{ kind: "text", text }] : [];
}

/** Installs the golden-backed `wikilinkSegments` stub on `VvCore` for headless `nsh test` runs. */
export function installWikilinkBridgeStub(): () => void {
  return setCoreBridgeForTest({ ...coreBridge(), wikilinkSegments: wikilinkSegmentsFromGolden });
}
