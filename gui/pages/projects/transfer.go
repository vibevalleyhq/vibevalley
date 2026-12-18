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
		renderTransferBanner(p, s, pg, source)
	})
}

func renderTransferBanner(p design.Palette, s *shell.Shell, pg *Page, source draftTransfer) {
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
			renderTransferTargetControls(p, s, pg, source, selected, menu)
		})
	})
}

type transferTargetCatalog struct {
	options    []design.SelectOption
	labels     map[string]string
	matchID    string
	matchCount int
}

func collectTransferTargetCatalog(pg *Page, suggestedRepo string) transferTargetCatalog {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	names := make(map[string]int, len(pg.Repos))
	for _, r := range pg.Repos {
		names[r.Name]++
	}
	cat := transferTargetCatalog{
		options: make([]design.SelectOption, 0, len(pg.Repos)),
		labels:  make(map[string]string, len(pg.Repos)),
	}
	for _, repo := range pg.Repos {
		label := repo.Name
		if names[label] > 1 {
			label += " · " + firstNonEmpty(repo.Path, repo.ProjectID, repo.ID)
		}
		cat.options = append(cat.options, design.SelectOption{Value: repo.ID, Label: label})
		cat.labels[repo.ID] = activeSessionTransferLabel(repo)
		if suggestedRepo != "" && (repo.Name == suggestedRepo || slices.Contains(repo.Repositories, suggestedRepo)) {
			cat.matchID = repo.ID
			cat.matchCount++
		}
	}
	return cat
}

func activeSessionTransferLabel(repo *RepoEntry) string {
	sw := repo.Layout.ActiveSessionPtr()
	if sw == nil || sw.SessionID() == "" {
		return locales.ProjectNewDraft()
	}
	if sw.Title != nil && *sw.Title != "" {
		return *sw.Title
	}
	return sw.SessionID()
}

func renderTransferTargetControls(
	p design.Palette,
	s *shell.Shell,
	pg *Page,
	source draftTransfer,
	selected *myui.Signal[string],
	menu *myui.Signal[bool],
) {
	cat := collectTransferTargetCatalog(pg, source.repo)
	chosen := selected.Peek()
	if chosen == "" && cat.matchCount == 1 {
		chosen = cat.matchID
	}
	if _, ok := cat.labels[chosen]; !ok {
		chosen = ""
	}
	dest := myui.NewSignal(chosen)
	myui.Watch(dest.Get, func(id, prev string) {
		if id != prev {
			selected.Set(id)
		}
	})
	myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Width(style.Fill), style.Wrap(true)).Children(func() {
		if len(cat.options) > 0 {
			design.Select(dest, menu, cat.options, locales.ProjectChooseTarget(), p)
		}
		design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Key("cancel-transfer").OnClick(func() {
			pg.transfer.Set(draftTransfer{})
			s.ReturnToSource()
		})
		if len(cat.options) == 0 {
			return
		}
		disabled := func() bool { return dest.Get() == "" }
		design.ActionButton(locales.ProjectNewChat(), design.ButtonSecondary, p).Key("new-chat-transfer").Disabled(disabled).OnClick(func() {
			applyDraftTransfer(s, pg, source, dest.Peek(), true)
		})
		design.ActionButton(locales.ProjectAppend(), design.ButtonPrimary, p).Key("append-transfer").Disabled(disabled).OnClick(func() {
			applyDraftTransfer(s, pg, source, dest.Peek(), false)
		})
	})
	myui.Dynamic(func() {
		if name := cat.labels[dest.Get()]; name != "" {
			design.Text(locales.ProjectTargetChat()+" · "+name, design.RoleMuted, p, style.SingleLine(true))
		}
	})
}

func applyDraftTransfer(s *shell.Shell, pg *Page, source draftTransfer, destID string, fresh bool) {
	if pg.transfer.Peek() != source {
		return
	}
	repo := pg.repoByID(destID)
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
