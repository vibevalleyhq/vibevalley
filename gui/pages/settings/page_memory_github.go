package settings

import (
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// --- Memory ---

func (pg *Page) isMemoryDirty(reactive bool) bool {
	if reactive {
		return pg.extra.memoryDraft.Dirty().Get()
	}
	return pg.extra.memoryDraft.Dirty().Peek()
}

func (pg *Page) undoMemory(s *state.App) {
	pg.extra.memoryDraft.Reset()
	pg.bump(s)
}

func (pg *Page) saveMemory(s *state.App, onSaved func()) {
	ex := pg.extra
	val := ex.memoryDraft.Value()
	var updates []protocol.MemorySourceUpdate
	for _, kind := range protocol.AllMemorySourceKinds {
		src := val.sourcePtr(kind)
		url := strings.TrimSpace(src.URL)
		user := strings.TrimSpace(src.User)
		key := strings.TrimSpace(src.Key)
		if url == "" && !src.Enabled {
			continue
		}
		item := protocol.MemorySourceUpdate{
			Kind:    kind,
			Url:     url,
			Enabled: src.Enabled,
			Read:    src.Read,
			Write:   src.Write,
		}
		if src.Everything {
			v := true
			item.Everything = &v
		}
		if user != "" {
			u := user
			item.User = &u
		}
		if key != "" {
			k := key
			item.Key = &k
		} else if src.RemoveKey {
			empty := ""
			item.Key = &empty
		}
		updates = append(updates, item)
	}
	ex.memoryDraft.Saving.Set(true)
	ex.memoryDraft.Err.Set("")
	ex.memoryDraft.Notice.Set("")
	pg.bump(s)

	upd := protocol.SettingsUpdate{MemorySources: &updates}
	pg.validateAndUpdateSettings(s, "memory-save", upd, func(st *protocol.SettingsStatus) {
		if st != nil {
			pg.applySettingsStatus(st, true)
		} else {
			next := make([]protocol.MemorySource, 0, len(updates))
			for _, u := range updates {
				ms := protocol.MemorySource{
					Kind:    u.Kind,
					Url:     u.Url,
					Enabled: u.Enabled,
					Read:    u.Read,
					Write:   u.Write,
					User:    u.User,
				}
				if u.Everything != nil {
					ms.Everything = *u.Everything
				}
				next = append(next, ms)
			}
			ex.memoryDraft.Commit(memoryDraftFromSources(next))
		}
		ex.memoryDraft.Notice.Set(tr(isZhLocale(s), "Memory sources saved", "记忆来源已保存"))
		pg.bump(s)
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		ex.memoryDraft.Saving.Set(false)
		ex.memoryDraft.Err.Set(msg)
		pg.bump(s)
	})
}

func (pg *Page) renderMemoryPanel(s *state.App, p design.Palette) {
	zh := isZhLocale(s)
	ex := pg.extra
	var sources []protocol.MemorySource
	if st := ex.settingsStore.Get(); ex.settingsHasData {
		sources = append([]protocol.MemorySource(nil), st.MemorySources...)
	}
	props := MemorySourcesPanelProps{
		Zh:      zh,
		Sources: sources,
		Fields:  pg.fieldSig,
		Flags:   pg.flagSig,
		Dirty:   pg.isMemoryDirty(false),
		Busy:    ex.memoryDraft.Saving.Peek(),
		Error:   ex.memoryDraft.Err.Peek(),
		Notice:  ex.memoryDraft.Notice.Peek(),
		OnSave:  func() { pg.saveMemory(s, nil) },
		OnUndo:  func() { pg.undoMemory(s) },
	}
	MemorySourcesPanel(p, props)
}

// --- GitHub ---

func (pg *Page) isGitHubDirty(reactive bool) bool {
	if reactive {
		return pg.extra.ghDraft.Dirty().Get()
	}
	return pg.extra.ghDraft.Dirty().Peek()
}

func (pg *Page) undoGitHub(s *state.App) {
	pg.extra.ghDraft.Reset()
	pg.bump(s)
}

func (pg *Page) saveGitHub(s *state.App, onSaved func()) {
	ex := pg.extra
	val := ex.ghDraft.Value()
	tok := strings.TrimSpace(val.Token)
	removing := val.Removing
	ex.ghDraft.Saving.Set(true)
	ex.ghDraft.Err.Set("")
	ex.ghDraft.Notice.Set("")
	pg.bump(s)

	upd := protocol.SettingsUpdate{}
	if tok != "" {
		upd.GithubToken = &tok
	} else if removing {
		empty := ""
		upd.GithubToken = &empty
	}
	pg.validateAndUpdateSettings(s, "github-token-save", upd, func(st *protocol.SettingsStatus) {
		if st != nil {
			pg.applySettingsStatus(st, false)
		}
		ex.ghDraft.Commit(githubDraftData{})
		ex.ghDraft.Notice.Set(tr(isZhLocale(s), "GitHub token saved", "GitHub 令牌已保存"))
		pg.bump(s)
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		ex.ghDraft.Saving.Set(false)
		ex.ghDraft.Err.Set(msg)
		pg.bump(s)
	})
}

func (pg *Page) RefreshGitHubStatus(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	ex := pg.extra
	if ex.ghRefreshing {
		return
	}
	ex.ghRefreshing = true
	ex.ghDraft.Err.Set("")
	ex.ghDraft.Notice.Set("")
	pg.bump(s)
	s.CallOp(pg.ensureTasks(), "settings-github-refresh", 10*time.Second, protocol.OpGithubRefresh, protocol.NoInput{}, func(_ protocol.GitHubStatus, err error) {
		ex.ghRefreshing = false
		if err != nil {
			ex.ghDraft.Err.Set(tr(isZhLocale(s), "Refresh failed. Try again.", "刷新失败，请重试。"))
		} else {
			bumpRev(ex.ghReloadRev)
			ex.ghDraft.Notice.Set(tr(isZhLocale(s), "GitHub status refreshed.", "GitHub 状态已刷新。"))
		}
		pg.bump(s)
	})
}

func (pg *Page) renderGitHubSettingsPanelAsync(s *state.App, p design.Palette, ghAsync *myui.Async[protocol.GitHubStatus]) {
	ex := pg.extra
	renderAsyncPanel(pg, s, p, "github", ghAsync, nil, func(cur protocol.GitHubStatus) {
		zh := isZhLocale(s)
		props := GitHubTokenPanelProps{
			Zh:         zh,
			Refreshing: ex.ghRefreshing || myui.IsPending(func() { _ = ghAsync.Get() }),
			OnRefresh: func() {
				pg.RefreshGitHubStatus(s)
			},
			TokenDraft: ex.ghTokenDraft,
			Removing:   ex.ghTokenRemoving,
			OnOpenTokenPage: func() {
				platform.ClipboardWrite("https://github.com/settings/tokens")
				if s != nil {
					s.NotifyInfo("GitHub", tr(zh, "Copied github.com/settings/tokens", "已复制 github.com/settings/tokens"))
				}
			},
			Dirty:  pg.isGitHubDirty(false),
			Busy:   ex.ghDraft.Saving.Peek(),
			Error:  ex.ghDraft.Err.Peek(),
			Notice: ex.ghDraft.Notice.Peek(),
			OnSave: func() {
				pg.saveGitHub(s, func() {
					myui.Refresh(ghAsync)
				})
			},
			OnUndo: func() { pg.undoGitHub(s) },
		}
		props.GhInstalled = cur.Installed
		props.GhAuthed = cur.LoggedIn
		props.AuthMode = cur.AuthMode
		props.Reason = cur.Reason
		if cur.Account != nil {
			props.GhUser = *cur.Account
		}
		if cur.Version != nil {
			props.GhVersion = *cur.Version
		}
		if st := ex.settingsStore.Get(); ex.settingsHasData {
			props.Status = st.GithubToken
		}
		GitHubTokenPanel(p, props)
	})
}
