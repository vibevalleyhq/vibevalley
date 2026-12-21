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

func (pg *Page) seedMemoryDrafts(sources []protocol.MemorySource) {
	ex := pg.extra
	ex.memorySaved = make(map[protocol.MemorySourceKind]*protocol.MemorySource, len(sources))
	for i := range sources {
		cp := sources[i]
		ex.memorySaved[cp.Kind] = &cp
	}
	for _, kind := range protocol.AllMemorySourceKinds {
		saved := ex.memorySaved[kind]
		url, user := "", ""
		enabled, read, write, everything := false, true, true, false
		if saved != nil {
			url = saved.Url
			if saved.User != nil {
				user = *saved.User
			}
			enabled = saved.Enabled
			read = saved.Read
			write = saved.Write
			everything = saved.Everything
		}
		ex.strFields[MemorySourceKey(kind, "url")].Set(url)
		ex.strFields[MemorySourceKey(kind, "user")].Set(user)
		ex.strFields[MemorySourceKey(kind, "key")].Set("")
		ex.boolFlags[MemorySourceKey(kind, "enabled")].Set(enabled)
		ex.boolFlags[MemorySourceKey(kind, "read")].Set(read)
		ex.boolFlags[MemorySourceKey(kind, "write")].Set(write)
		ex.boolFlags[MemorySourceKey(kind, "everything")].Set(everything)
		ex.boolFlags[MemorySourceKey(kind, "removeKey")].Set(false)
	}
}

func (pg *Page) isMemoryDirty(reactive bool) bool {
	ex := pg.extra
	readStr := func(sig *myui.Signal[string]) string {
		if sig == nil {
			return ""
		}
		if reactive {
			return sig.Get()
		}
		return sig.Peek()
	}
	readBool := func(sig *myui.Signal[bool]) bool {
		if sig == nil {
			return false
		}
		if reactive {
			return sig.Get()
		}
		return sig.Peek()
	}
	for _, kind := range protocol.AllMemorySourceKinds {
		saved := ex.memorySaved[kind]
		savedURL, savedUser := "", ""
		savedEn, savedR, savedW, savedAll := false, true, true, false
		if saved != nil {
			savedURL = saved.Url
			if saved.User != nil {
				savedUser = *saved.User
			}
			savedEn = saved.Enabled
			savedR = saved.Read
			savedW = saved.Write
			savedAll = saved.Everything
		}
		url := strings.TrimSpace(readStr(ex.strFields[MemorySourceKey(kind, "url")]))
		user := strings.TrimSpace(readStr(ex.strFields[MemorySourceKey(kind, "user")]))
		key := strings.TrimSpace(readStr(ex.strFields[MemorySourceKey(kind, "key")]))
		en := readBool(ex.boolFlags[MemorySourceKey(kind, "enabled")])
		r := readBool(ex.boolFlags[MemorySourceKey(kind, "read")])
		w := readBool(ex.boolFlags[MemorySourceKey(kind, "write")])
		all := readBool(ex.boolFlags[MemorySourceKey(kind, "everything")])
		remKey := readBool(ex.boolFlags[MemorySourceKey(kind, "removeKey")])
		if url != savedURL || user != savedUser || key != "" || en != savedEn || r != savedR || w != savedW || all != savedAll || remKey {
			return true
		}
	}
	return false
}

func (pg *Page) undoMemory(s *state.App) {
	ex := pg.extra
	var saved []protocol.MemorySource
	if ex.settingsHasData {
		saved = ex.settingsStore.Peek().MemorySources
	}
	pg.seedMemoryDrafts(saved)
	ex.memoryErr = ""
	ex.memoryNotice = ""
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveMemory(s *state.App, onSaved func()) {
	ex := pg.extra
	var updates []protocol.MemorySourceUpdate
	for _, kind := range protocol.AllMemorySourceKinds {
		url := strings.TrimSpace(ex.strFields[MemorySourceKey(kind, "url")].Peek())
		user := strings.TrimSpace(ex.strFields[MemorySourceKey(kind, "user")].Peek())
		key := strings.TrimSpace(ex.strFields[MemorySourceKey(kind, "key")].Peek())
		en := ex.boolFlags[MemorySourceKey(kind, "enabled")].Peek()
		r := ex.boolFlags[MemorySourceKey(kind, "read")].Peek()
		w := ex.boolFlags[MemorySourceKey(kind, "write")].Peek()
		all := ex.boolFlags[MemorySourceKey(kind, "everything")].Peek()
		remKey := ex.boolFlags[MemorySourceKey(kind, "removeKey")].Peek()
		if url == "" && !en {
			continue
		}
		item := protocol.MemorySourceUpdate{
			Kind:    kind,
			Url:     url,
			Enabled: en,
			Read:    r,
			Write:   w,
		}
		if all {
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
		} else if remKey {
			empty := ""
			item.Key = &empty
		}
		updates = append(updates, item)
	}
	ex.memoryBusy = true
	ex.memoryErr = ""
	ex.memoryNotice = ""
	if s != nil {
		s.Bump()
	}

	upd := protocol.SettingsUpdate{MemorySources: &updates}
	pg.validateAndUpdateSettings(s, "memory-save", upd, func(st *protocol.SettingsStatus) {
		ex.memoryBusy = false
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
			pg.seedMemoryDrafts(next)
		}
		ex.memoryNotice = tr(isZhLocale(s), "Memory sources saved", "记忆来源已保存")
		if s != nil {
			s.Bump()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		ex.memoryBusy = false
		ex.memoryErr = msg
		if s != nil {
			s.Bump()
		}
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
		Busy:    ex.memoryBusy,
		Error:   ex.memoryErr,
		Notice:  ex.memoryNotice,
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
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveGitHub(s *state.App, onSaved func()) {
	ex := pg.extra
	val := ex.ghDraft.Value()
	tok := strings.TrimSpace(val.Token)
	removing := val.Removing
	ex.ghDraft.Saving.Set(true)
	ex.ghDraft.Err.Set("")
	ex.ghDraft.Notice.Set("")
	if s != nil {
		s.Bump()
	}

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
		if s != nil {
			s.Bump()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		ex.ghDraft.Saving.Set(false)
		ex.ghDraft.Err.Set(msg)
		if s != nil {
			s.Bump()
		}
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
	s.Bump()
	pg.callRPC(s, "github-refresh", 10*time.Second, protocol.OpGithubRefresh, protocol.NoInput{}, func(gs protocol.GitHubStatus, err error) {
		ex.ghRefreshing = false
		if err != nil {
			ex.ghDraft.Err.Set(tr(isZhLocale(s), "Refresh failed. Try again.", "刷新失败，请重试。"))
		} else {
			g := gs
			ex.ghStatus = &g
			ex.ghDraft.Notice.Set(tr(isZhLocale(s), "GitHub status refreshed.", "GitHub 状态已刷新。"))
		}
		s.Bump()
	})
}

func (pg *Page) renderGitHubSettingsPanelAsync(s *state.App, p design.Palette, ghAsync *myui.Async[protocol.GitHubStatus]) {
	ex := pg.extra
	renderAsyncSection(s, p, "github", ghAsync, func(gs protocol.GitHubStatus) {
		g := gs
		ex.ghStatus = &g
	}, func(gs protocol.GitHubStatus) {
		zh := isZhLocale(s)
		cur := gs
		if ex.ghStatus != nil {
			cur = *ex.ghStatus
		}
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
