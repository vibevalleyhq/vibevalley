export {
  captureVdpPngFile,
  captureVdpScreenshot,
  createWsVdpDriver,
  discoverVdpEndpoint,
  ensureUiBundlesBuilt,
  ensureVdpArtifactsBuilt,
  isReviewTheme,
  normalizeExplicitVdpUrl,
  parsePositiveInt,
  resolveVdpCargoBuildArgs,
  resolveVdpWorkspacePaths,
  REVIEW_THEMES,
  ShellStateSchema,
  UpdateStateSchema,
  VdpWsClient,
  waitForVdpEndpoint,
  withVdpWsSandbox,
  type ReviewTheme,
  type VdpDriver,
  type VdpWhiteboardState,
} from "./client.ts";
export {
  defineScenario,
  formatPerfSummary,
  runScenarios,
  summarizePerf,
  VdpScenarioContext,
  writeScenarioArtifacts,
  type LeakRouteRecord,
  type MemoryTracePoint,
  type RunMemory,
  type VdpMemoryProbe,
  type VdpRpcTransport,
  type VdpScenario,
} from "./dsl.ts";
export { renderScenarioGalleryHtml } from "./gallery.ts";
export { flattenLayoutDump, type VdpUiBounds } from "./layout.ts";
export { playAgentCanvasSession, playAgentDocSession } from "./play.ts";
