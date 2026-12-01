// The app answers host.assetsDir itself; stories and tests read the Papertrails art from the checkout.
import type { FixtureResponses } from "../infra/fixtures";

export const responses: FixtureResponses = {
  "host.assetsDir": { path: decodeURI(new URL("../../../../assets", import.meta.url).pathname) },
  "host.playSound": null,
};
