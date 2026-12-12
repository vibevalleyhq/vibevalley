package projects

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

// Until explicitly appended the source is only a preview, never a turn or a draft.
type draftTransfer struct{ text, repo string }

func (pg *Page) PreviewDraft(s *shell.Shell, prompt, repo string) {
	if strings.TrimSpace(prompt) == "" {
		return
	}
	pg.transfer.Set(draftTransfer{prompt, strings.TrimSpace(repo)})
	s.NavigateFrom(string(shell.RouteProjects))
}

func (pg *Page) appendDraft(text string) {
	if old := pg.ChatDraft.Peek(); old != "" {
		text = old + "\n\n" + text
	}
	pg.ChatDraft.Set(text)
	pg.focusComposerInput()
}

func (pg *Page) renderTransfer(p design.Palette, s *shell.Shell) {
	myui.OnCleanup(func() {
		if s.Route != shell.RouteProjects {
			pg.transfer.Set(draftTransfer{})
		}
	})
	myui.Dynamic(func() {
		source := pg.transfer.Get()
		if source.text == "" {
			return
		}
		selected := myui.NewSignal("")
		menu := myui.NewSignal(false)
		myui.Column().Style(style.Padding(12), style.Gap(8), style.Background(p.Side), style.NoShrink(true), style.Width(style.Fill)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Text(locales.ProjectPending(), design.RoleHeading, p)
				if source.repo != "" {
					design.Text(locales.ProjectSuggested()+" · "+source.repo, design.RoleMuted, p, style.MinWidth(0), style.SingleLine(true))
				}
			})
			myui.Column().Style(style.MaxHeight(92), style.Width(style.Fill), style.Overflow(style.Scroll)).Children(func() {
				design.Text(source.text, design.RoleBody, p)
			})
			myui.Dynamic(func() {
				if pg.domains != nil {
					_ = pg.domains.NavRev.Get()
					_ = pg.domains.ActiveSession.Get()
				}
				shell.TrackSeqSig(s.BoardSeq)
				pg.mu.Lock()
				var options []design.SelectOption
				match := ""
				matchCount := 0
				labels := make(map[string]string)
				names := make(map[string]int)
				for _, r := range pg.Repos {
					names[r.Name]++
				}
				for _, repo := range pg.Repos {
					label := repo.Name
					if names[label] > 1 {
						label += " · " + firstNonEmpty(repo.Path, repo.ProjectID, repo.ID)
					}
					options = append(options, design.SelectOption{Value: repo.ID, Label: label})
					title := locales.ProjectNewDraft()
					if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.SessionID() != "" {
						title = sw.SessionID()
						if sw.Chat.Kind.Title != nil && *sw.Chat.Kind.Title != "" {
							title = *sw.Chat.Kind.Title
						}
					}
					labels[repo.ID] = title
					if source.repo != "" && (repo.Name == source.repo || slices.Contains(repo.Repositories, source.repo)) {
						match = repo.ID
						matchCount++
					}
				}
				pg.mu.Unlock()
				chosen := selected.Peek()
				if chosen == "" && matchCount == 1 {
					chosen = match
				}
				if _, ok := labels[chosen]; !ok {
					chosen = ""
				}
				dest := myui.NewSignal(chosen)
				myui.Watch(dest.Get, func(id, prev string) {
					if id != prev {
						selected.Set(id)
					}
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Width(style.Fill), style.Wrap(true)).Children(func() {
					if len(options) > 0 {
						design.Select(dest, menu, options, locales.ProjectChooseTarget(), p)
					}
					design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Key("cancel-transfer").OnClick(func() {
						pg.transfer.Set(draftTransfer{})
						s.ReturnToSource()
					})
					if len(options) == 0 {
						return
					}
					apply := func(fresh bool) {
						if pg.transfer.Peek() != source {
							return
						}
						repo := pg.repoByID(dest.Peek())
						if repo == nil {
							return
						}
						pg.mu.Lock()
						same := pg.ActiveRepoID == repo.ID
						pg.mu.Unlock()
						if !same {
							pg.selectRepo(s, repo)
						}
						if fresh {
							pg.openNewSessionOptimistic(s, repo)
						}
						pg.transfer.Set(draftTransfer{})
						pg.appendDraft(source.text)
						pg.recordActiveDraftChanged(s, pg.ChatDraft.Peek())
						s.NotifyInfo(locales.ProjectBound(), repo.Name)
					}
					disabled := func() bool { return dest.Get() == "" }
					design.ActionButton(locales.ProjectNewChat(), design.ButtonSecondary, p).Key("new-chat-transfer").Disabled(disabled).OnClick(func() { apply(true) })
					design.ActionButton(locales.ProjectAppend(), design.ButtonPrimary, p).Key("append-transfer").Disabled(disabled).OnClick(func() { apply(false) })
				})
				myui.Dynamic(func() {
					if name := labels[dest.Get()]; name != "" {
						design.Text(locales.ProjectTargetChat()+" · "+name, design.RoleMuted, p, style.SingleLine(true))
					}
				})
			})
		})
	})
}
