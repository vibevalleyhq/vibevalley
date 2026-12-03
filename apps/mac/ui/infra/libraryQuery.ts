import type { LibrarySort } from "@vibevalley/protocol";

import { defineEndpointQuery, retryRead } from "./query";

const libraryListEndpoint = defineEndpointQuery("library.item.list", retryRead);

/** The items whose names hold text, in the order sort names; the rail filters and counts them on the page. */
export const libraryQuery = (given: { readonly text: string; readonly sort: LibrarySort }) =>
  libraryListEndpoint({ ...(given.text === "" ? {} : { text: given.text }), sort: given.sort });
