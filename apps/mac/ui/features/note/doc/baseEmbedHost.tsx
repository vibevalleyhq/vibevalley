import type { JSX } from "nsh";

import type { NoteId } from "@vibevalley/protocol";

import { createContext, useContext } from "../../../infra/solid";

/** One embedded Base a page that hosts a doc draws itself, such as an issue page drawing the body's acceptance table. */
export interface HostedBase {
  readonly noteId: NoteId;
  readonly render: () => JSX.Element;
}

export const HostedBaseContext = createContext<HostedBase | undefined>(undefined);

/** The host's view of the embedded Base when it draws this one, else the doc's own embed. */
export function HostedBaseEmbed(props: { readonly noteId: NoteId; readonly children: JSX.Element }) {
  const host = useContext(HostedBaseContext);
  const hosted = () => host !== undefined && host.noteId === props.noteId;
  return (
    <If when={hosted()} else={props.children}>
      {host?.render()}
    </If>
  );
}
