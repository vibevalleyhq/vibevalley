import { describe, expect, test } from "vite-plus/test";

import { ISSUE_CLOSED_STATUSES, ISSUE_STATUS_ORDER, ISSUE_STATUS_SPECS, ISSUE_STATUS_TONES, IssueStatusValues } from "../shapes";
import { isClosedIssueStatus } from "./issues";

describe("issue status SSOT metadata", () => {
  test("isClosedIssueStatus agrees with Rust-generated ISSUE_CLOSED_STATUSES and ISSUE_STATUS_SPECS", () => {
    for (const status of IssueStatusValues) {
      expect(isClosedIssueStatus(status)).toBe(ISSUE_CLOSED_STATUSES.includes(status as (typeof ISSUE_CLOSED_STATUSES)[number]));
      expect(ISSUE_STATUS_SPECS[status].status).toBe(status);
      expect(ISSUE_STATUS_TONES[status]).toBe(ISSUE_STATUS_SPECS[status].tone);
    }
  });

  test("ISSUE_STATUS_ORDER matches ascending ISSUE_STATUS_SPECS order", () => {
    const sorted = [...IssueStatusValues].toSorted((a, b) => ISSUE_STATUS_SPECS[a].order - ISSUE_STATUS_SPECS[b].order);
    expect(sorted).toEqual([...ISSUE_STATUS_ORDER]);
  });
});
