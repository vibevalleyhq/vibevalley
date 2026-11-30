// The committed workbench JSON is a snapshot: each fixture module reads "now" once when it loads, so the writer
// (fixtures.test.ts, run by write.sh) imports this first and two writes give the same file. Importing it pins
// Date.now; fixtures.test.ts puts realNow back once the fixture modules have loaded.

/** The real clock. */
export const realNow = Date.now;

/** The moment the committed workbench fixtures are written at. */
export const FIXTURE_NOW = Date.UTC(2026, 10, 1, 9, 0);

Date.now = () => FIXTURE_NOW;
