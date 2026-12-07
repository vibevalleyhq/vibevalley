import { sha256Hex } from "../../infra/api";
import { encodeCompactJson } from "../../infra/base/json";

export function publicationKey(job: string, channel: string): Promise<string> {
  return sha256Hex(encodeCompactJson(["media", job, channel]));
}
