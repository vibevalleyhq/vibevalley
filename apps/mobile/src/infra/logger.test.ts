import { Storage } from "nsh";
import { expect, test } from "nsh/test";

import { clearMobileLogs, exportMobileLogsText, flushMobileLogs, getMobileLogs, hydrateMobileLogs, logMobile, MOBILE_LOGS_STORAGE_KEY } from "./logger";

test("mobile logger persists entries to Storage, exports text, and recovers from corrupt JSON", async () => {
  await clearMobileLogs();

  logMobile("info", "boot", "mobile ready");
  logMobile("error", "rpc", "request timed out");
  await flushMobileLogs();

  const stored = await Storage.getItem(MOBILE_LOGS_STORAGE_KEY);
  expect(stored).not.toBeNull();
  expect(stored ?? "").toContain("mobile ready");

  const exported = exportMobileLogsText();
  expect(exported).toContain("[info] (boot) mobile ready");
  expect(exported).toContain("[error] (rpc) request timed out");

  // Corrupt storage is cleared safely without throwing.
  await Storage.setItem(MOBILE_LOGS_STORAGE_KEY, "{broken");
  await hydrateMobileLogs();
  expect(await Storage.getItem(MOBILE_LOGS_STORAGE_KEY)).toBeNull();
  expect(getMobileLogs().length).toBeGreaterThanOrEqual(2);

  await clearMobileLogs();
  expect(getMobileLogs().length).toBe(0);
});
