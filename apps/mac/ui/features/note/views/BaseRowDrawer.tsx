import { computed, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { Agent, BaseCellValue, BaseColumn, BaseRow, DocBlock, Issue, IssueId, Note, NoteId } from "@vibevalley/protocol";
import { noteId as toNoteId } from "@vibevalley/protocol/schema";

import { Button } from "../../../design/Button";
import { Dialog } from "../../../design/Dialog";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { toast } from "../../../design/toasts";
import { api } from "../../../infra/api";
import { ready, useQuery, useQueryClient } from "../../../infra/query";
import { VdpAnchor } from "../../../infra/vdpProbe";
import { BlockDocView } from "../BlockDocView";
import { noteDocQuery } from "../store";
import { BaseCellControl } from "./BaseCell";
import { cleanWikilinkText, columnKindIcon, rowTitleOf } from "./baseModel";

export type BaseRowDrawerMode = "side" | "modal" | "full";

interface BaseRowDrawerProps {
  readonly row: BaseRow | undefined;
  readonly baseNoteId?: NoteId | undefined;
  readonly columns: readonly BaseColumn[];
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly agents: readonly Agent[];
  readonly notesById: ReadonlyMap<string, Note>;
  readonly issuesById: ReadonlyMap<string, Issue>;
  readonly agentsById: ReadonlyMap<string, Agent>;
  readonly busy: boolean;
  readonly canCreatePage: boolean;
  readonly cellErrors?: ReadonlyMap<string, string> | undefined;
  readonly onClose: () => void;
  readonly onCommitCell: (row: BaseRow, colId: string, next: BaseCellValue) => void;
  readonly onRunAgentRow: (colId: string, rowId: string) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onOpenMedia?: ((rowId: string, colId: string) => void) | undefined;
  readonly onCreatePageForRow?: ((row: BaseRow) => Promise<NoteId | undefined>) | undefined;
  readonly onSetRowInTree?: ((noteId: NoteId, inTree: boolean) => Promise<void> | void) | undefined;
  readonly onDeleteRow?: ((rowId: string) => Promise<void> | void) | undefined;
}

function docExcerptOf(page: Note): string | undefined {
  return page.preview?._tag === "doc" ? page.preview.excerpt : undefined;
}

/** 3-mode Row=Page inspector (side peek / centered modal / full-width) with schema hints, tree toggle, delete row, and live BlockDocView. */
export function BaseRowDrawer(props: BaseRowDrawerProps) {
  const queries = useQueryClient();
  const mode = signal<BaseRowDrawerMode>("side");
  const MODE_ORDER: readonly BaseRowDrawerMode[] = ["side", "modal", "full"];
  const nextMode = () => MODE_ORDER[(MODE_ORDER.indexOf(mode()) + 1) % MODE_ORDER.length] ?? "side";
  const modeLabel = (m: BaseRowDrawerMode) =>
    m === "side" ? t("web.note.base.drawerSide") : m === "modal" ? t("web.note.base.drawerModal") : t("web.note.base.drawerFull");
  const deleteArmed = signal(false);
  const creatingPage = signal(false);

  const title = computed(() => (props.row ? rowTitleOf(props.row, props.columns) : ""));
  const linkedNote = computed(() => {
    const pageId = props.row?.noteId;
    return pageId ? props.notesById.get(pageId) : undefined;
  });

  const rowDocQuery = useQuery(() => noteDocQuery(String(linkedNote()?.id ?? "")), {
    enabled: () => linkedNote() !== undefined,
  });

  const handleCreatePage = () => {
    const targetRow = props.row;
    const creator = props.onCreatePageForRow;
    if (!targetRow || !creator) return;
    creatingPage.set(true);
    void Promise.resolve(creator(targetRow)).finally(() => {
      creatingPage.set(false);
    });
  };

  const saveRowDoc = async (pageId: NoteId, doc: { readonly version: number; readonly blocks: readonly DocBlock[] }) => {
    await api.note.file.write({
      id: pageId,
      files: [{ path: "structure/doc.json", content: `${JSON.stringify(doc, null, 2)}\n`, mime: "application/json" }],
      summary: `Update ${pageId}`,
    });
    void queries.invalidate({ prefix: ["note-doc", pageId] });
    void queries.invalidate({ prefix: ["notes"] });
  };

  const renderDrawerInner = (row: () => BaseRow) => (
    <>
      <View class="h-11 shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-page px-3.5">
        <View class="min-w-0 flex-1 flex-row items-center gap-2">
          <Icon name="notes" size={14} tone="accent" />
          <Text testID="base-row-drawer-title" class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
            {title()}
          </Text>
        </View>
        <View class="shrink-0 flex-row items-center gap-1">
          <If when={row().noteId !== ""}>
            <Button size="compact" tone="plain" icon="open" testID="base-row-open-page" onPress={() => props.onOpenNote(toNoteId(row().noteId))}>
              {t("web.note.canvas.openPage")}
            </Button>
          </If>
          {/* Layout modes are a low-frequency preference: one cycling icon instead of three always-on buttons. */}
          <IconButton
            icon="enlarge"
            size={14}
            label={t("web.note.base.drawerLayout", { mode: modeLabel(nextMode()) })}
            testid="base-row-mode-cycle"
            onClick={() => mode.set(nextMode())}
          />
          <If when={linkedNote() !== undefined && props.onSetRowInTree !== undefined}>
            <IconButton
              icon={linkedNote()?.inTree === false ? "show" : "hide"}
              size={14}
              label={linkedNote()?.inTree === false ? t("web.note.base.promoteToTree") : t("web.note.base.hideFromTree")}
              testid="base-row-toggle-tree"
              onClick={() => {
                const page = linkedNote();
                if (!page) return;
                void props.onSetRowInTree?.(page.id, page.inTree === false);
              }}
            />
          </If>
          <If when={props.onDeleteRow !== undefined}>
            <IconButton
              icon="delete"
              size={14}
              label={deleteArmed() ? t("web.note.base.deleteRowConfirm") : t("web.note.base.deleteRow")}
              testid="base-row-delete"
              tone={deleteArmed() ? "danger" : undefined}
              onClick={() => {
                // Deleting a row also deletes its page; ask for a second click instead of acting at once.
                if (!deleteArmed()) {
                  deleteArmed.set(true);
                  toast(t("web.note.base.deleteRowConfirm"));
                  setTimeout(() => deleteArmed.set(false), 3000);
                  return;
                }
                const rid = row().id;
                void Promise.resolve(props.onDeleteRow?.(rid)).then(() => props.onClose());
              }}
            />
          </If>
          <View class="mx-0.5 h-4 w-px bg-line" />
          <IconButton icon="close" size={14} label={t("web.note.canvas.close")} testid="base-row-drawer-close" onClick={props.onClose} />
        </View>
      </View>

      <Scroll class="min-h-0 flex-1" contentClass="gap-4 p-4">
        <View class="gap-2">
          <Text class="text-xs font-semibold text-muted">{t("web.issue.detail.properties")}</Text>
          <View class="gap-2 rounded-lg border border-line bg-page p-3">
            <Each of={props.columns} key={(col) => col.id}>
              {(col) => (
                <View testID={`base-drawer-field-${col().id}`} class="flex-row items-start gap-2.5 border-b border-line pb-2 last:border-b-0 last:pb-0">
                  <View class="w-28 shrink-0 gap-0.5 pt-1">
                    <View class="flex-row items-center gap-1.5">
                      <Icon name={columnKindIcon(col().kind)} size={12} tone="muted" />
                      <Text class="min-w-0 flex-1 truncate text-xs font-medium text-muted">{`${col().name}${col().constraints?.required === true ? " *" : ""}`}</Text>
                    </View>
                    <If when={col().description}>{(desc) => <Text class="line-clamp-1 text-2xs text-faint">{desc()}</Text>}</If>
                  </View>
                  <View class="min-w-0 flex-1 overflow-hidden">
                    <BaseCellControl
                      rowId={row().id}
                      col={col()}
                      cell={row().cells[col().id]}
                      baseNoteId={props.baseNoteId}
                      notesById={props.notesById}
                      issuesById={props.issuesById}
                      agentsById={props.agentsById}
                      notes={props.notes}
                      issues={props.issues}
                      agents={props.agents}
                      busy={props.busy}
                      errorMessage={props.cellErrors?.get(`${row().id}:${col().id}`)}
                      onCommitCell={(colId, next) => props.onCommitCell(row(), colId, next)}
                      onRunAgentRow={props.onRunAgentRow}
                      onOpenNote={props.onOpenNote}
                      onOpenIssue={props.onOpenIssue}
                      onOpenMedia={props.onOpenMedia}
                    />
                  </View>
                </View>
              )}
            </Each>
          </View>
        </View>

        <View testID="base-row-page-section" class="gap-2 rounded-lg border border-line bg-page p-3">
          <Text class="text-xs font-semibold text-muted">{t("web.note.types.doc")}</Text>
          <If
            when={row().noteId !== ""}
            else={
              <View class="flex-row items-center justify-between gap-2">
                <Text class="min-w-0 flex-1 text-xs text-muted">{t("web.note.doc.empty")}</Text>
                <If when={props.canCreatePage}>
                  <Button
                    size="compact"
                    tone="plain"
                    icon="add"
                    testID="base-row-create-page"
                    disabled={props.busy || creatingPage()}
                    onPress={handleCreatePage}
                  >
                    {t("web.note.issue.new")}
                  </Button>
                </If>
              </View>
            }
          >
            {() => (
              <If when={linkedNote()} else={<Text class="text-xs text-muted">{title()}</Text>}>
                {(page) => (
                  <View class="min-h-48 gap-2">
                    <If when={docExcerptOf(page())}>
                      {(excerpt) => {
                        const cleaned = () => cleanWikilinkText(excerpt(), props.notesById);
                        return <If when={cleaned()}>{(txt) => <Text class="line-clamp-2 text-xs text-muted">{txt()}</Text>}</If>;
                      }}
                    </If>
                    <BlockDocView
                      embedded
                      note={page()}
                      docView={ready(rowDocQuery, undefined)}
                      notes={props.notes}
                      issues={props.issues}
                      onSaveDoc={(doc) => saveRowDoc(page().id, doc)}
                      onRenameTitle={(nextTitle) =>
                        api.note.update({ id: page().id, title: nextTitle }).then(() => {
                          void queries.invalidate({ prefix: ["notes"] });
                          if (props.baseNoteId) void queries.invalidate({ prefix: ["note-base", props.baseNoteId] });
                        })
                      }
                      onOpenNote={props.onOpenNote}
                      onOpenIssue={props.onOpenIssue}
                    />
                  </View>
                )}
              </If>
            )}
          </If>
        </View>
      </Scroll>
    </>
  );

  return (
    <If when={props.row}>
      {(row) => (
        <>
          <VdpAnchor testId="base-row-drawer-title" role="heading" text={() => title()} />
          <If
            when={mode() === "side"}
            else={
              <Dialog
                open
                onClose={props.onClose}
                size={mode() === "full" ? "xl" : "lg"}
                height="fixed"
                title={title()}
                testid="base-row-drawer"
                bodyClass="min-h-0 flex-1 overflow-hidden"
              >
                <View class="min-h-0 flex-1 bg-side">{renderDrawerInner(row)}</View>
              </Dialog>
            }
          >
            <View testID="base-row-drawer" accessibilityLabel={title()} class="w-[460px] max-w-full shrink-0 border-l border-line bg-side">
              {renderDrawerInner(row)}
            </View>
          </If>
        </>
      )}
    </If>
  );
}
