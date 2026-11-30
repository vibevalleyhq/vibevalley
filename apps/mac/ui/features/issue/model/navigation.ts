import { z } from "zod";

import { IssueScope as IssueScopeSchema, IssueStatus as IssueStatusSchema } from "@vibevalley/protocol/schema";

import { search, searchParam } from "../../../infra/router";
import { boardViews } from "./display";

const statusValueSet = new Set<string>(IssueStatusSchema.options);
const statusFilterSchema = z.string().refine((raw) => raw !== "" && raw.split(",").every((part) => statusValueSet.has(part.trim())), "Invalid status filter");

export const issueSearch = search({
  repo: searchParam(z.string()).optional(),
  agent: searchParam(z.string()).optional(),
  tag: searchParam(z.string()).optional(),
  scope: searchParam(IssueScopeSchema).optional(),
  status: searchParam(statusFilterSchema).optional(),
  /** `me` for the local user, else an encoded actor ref (`agent:laozhou`). */
  owner: searchParam(z.string()).optional(),
  /** A view asked for by a link (the command palette's "switch to list"): applied to the saved look, then dropped. */
  view: searchParam(z.enum(boardViews)).optional(),
});
