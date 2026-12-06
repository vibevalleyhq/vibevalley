import { signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { Issue } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Dialog } from "../../../design/Dialog";
import { TextArea } from "../../../design/Field";
import { useIntents } from "../../../infra/state/intent";
import type { Lane } from "../model/cards";
import { issueTitle } from "../model/issue";
import { issueMove, sendMove } from "../model/moves";

/** Reopening a closed issue: a new helper of the same profile goes on with it. */
export function ReopenDialog(props: { issue: Issue; lane?: Lane | undefined; onClose: () => void; onReopened: () => void }) {
  const text = signal("");
  const moves = useIntents(issueMove);
  const reopen = () => {
    const words = text().trim();
    const done = sendMove(moves, { id: props.issue.id, status: "todo", text: words, ...(props.lane ? { lane: props.lane } : {}) }).done;
    const reopened = props.onReopened;
    props.onClose();
    void done.then((d) => d?.replied !== undefined && reopened());
  };
  return (
    <Dialog open onClose={props.onClose} title={t("web.issue.reopen.title")} testid="reopen-issue">
      <View class="gap-3.5">
        <Text class="text-sm leading-relaxed text-ink">{t("web.issue.reopen.line", { issue: issueTitle(props.issue) })}</Text>
        <TextArea
          autoFocus
          rows={3}
          submit
          onSubmit={reopen}
          value={text()}
          onInput={(v) => text.set(v)}
          placeholder={t("web.issue.reopen.what")}
          accessibilityLabel={t("web.issue.reopen.whatLabel")}
        />
        <View class="flex-row items-center justify-end gap-2 border-t border-line pt-3">
          <Button tone="quiet" onPress={() => props.onClose()}>
            {t("web.issue.never")}
          </Button>
          <Button tone="primary" testID="reopen" onPress={() => reopen()}>
            {t("web.issue.reopen.reopen")}
          </Button>
        </View>
      </View>
    </Dialog>
  );
}
