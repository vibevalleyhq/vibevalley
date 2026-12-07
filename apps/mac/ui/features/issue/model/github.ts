import type { Issue } from "@vibevalley/protocol";

import { issueGithubListQuery, useQuery } from "../../../infra/query";

/** What the issue delivered on GitHub, as the key reads it: a new PR, its state, or a new receipt asks the server again. */
const deliveredKey = (issue: Issue) => {
  const pr = issue.pullRequest;
  const receipt = issue.deliveryReceipt;
  return [pr ? `${pr.url}:${pr.state}` : "", receipt?.kind === "pull_request" ? receipt.url : (receipt?.kind ?? "")].join("|");
};

/** The GitHub pull requests and issues the server found for the issue (`issue.github.list`), filled by `gh` where it could. */
export const useIssueGitHub = (issue: () => Issue) =>
  useQuery(() => issueGithubListQuery({ id: issue().id }), { keepPrevious: true, revision: () => deliveredKey(issue()) });
