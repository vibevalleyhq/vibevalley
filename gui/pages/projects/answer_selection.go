package projects

import (
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

// Route through the existing text editor so insertion has a single undo step.
// Never dispatch a command or overwrite the draft of another conversation.
func (pg *Page) insertAnswerSelection(s *shell.Shell, sid string, fields []genui.Selection) {
	pg.mu.Lock()
	active := sid != "" && pg.activeSessionKeyLocked() == SessionKey(sid)
	input := pg.ux.ComposerInputRef
	pg.mu.Unlock()
	if !active || len(fields) == 0 {
		return
	}
	draft := pg.ChatDraft.Peek()
	trimmed := strings.TrimSpace(draft)
	if strings.HasPrefix(trimmed, "!") || strings.HasPrefix(trimmed, "/") {
		s.NotifyInfo(locales.ChatAnswerCommandBlocked(), "")
		return
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, f.Label+" = "+f.Value)
	}
	text := locales.ChatAnswerSelection() + " · " + strings.Join(parts, " · ")
	if input != nil && input.Valid() {
		start, end := input.TextSelection()
		if start > 0 {
			text = " " + text
		}
		if end < utf8.RuneCountInString(draft) {
			text += " "
		}
		input.ReplaceText(start, end, text)
		input.Focus()
		return
	}
	pg.appendDraft(text)
	pg.recordActiveDraftChanged(s, pg.ChatDraft.Peek())
}
