package settings

import (
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// --- Memory ---

func (pg *Page) seedMemoryDraftsLocked(sources []protocol.MemorySource) []func() {
	ex := pg.extra
	ex.memorySaved = make(map[protocol.MemorySourceKind]*protocol.MemorySource, len(sources))
	for i := range sources {
		cp := sources[i]
		ex.memorySaved[cp.Kind] = &cp
	}
	var writes []func()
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
		k := kind
		u, usr := url, user
		en, r, w, all := enabled, read, write, everything
		writes = append(writes, func() {
			ex.strFields[MemorySourceKey(k, "url")].Set(u)
			ex.strFields[MemorySourceKey(k, "user")].Set(usr)
			ex.strFields[MemorySourceKey(k, "key")].Set("")
			ex.boolFlags[MemorySourceKey(k, "enabled")].Set(en)
			ex.boolFlags[MemorySourceKey(k, "read")].Set(r)
			ex.boolFlags[MemorySourceKey(k, "write")].Set(w)
			ex.boolFlags[MemorySourceKey(k, "everything")].Set(all)
			ex.boolFlags[MemorySourceKey(k, "removeKey")].Set(false)
		})
	}
	return writes
}

func (pg *Page) isMemoryDirtyLocked(reactive bool) bool {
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

func (pg *Page) undoMemory(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	var saved []protocol.MemorySource
	if ex.settingsStatus != nil {
		saved = ex.settingsStatus.MemorySources
	}
	writes := pg.seedMemoryDraftsLocked(saved)
	ex.memoryErr = ""
	ex.memoryNotice = ""
	pg.extraMu.Unlock()
	flushWrites(writes)
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveMemory(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}

	upd := protocol.SettingsUpdate{MemorySources: &updates}
	pg.validateAndUpdateSettings(s, "memory-save", upd, func(st *protocol.SettingsStatus) {
		var writes []func()
		pg.extraMu.Lock()
		ex.memoryBusy = false
		if st != nil {
			writes = pg.applySettingsStatusLocked(st, true)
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
			writes = pg.seedMemoryDraftsLocked(next)
		}
		ex.memoryNotice = tr(isZhLocale(s), "Memory sources saved", "记忆来源已保存")
		pg.extraMu.Unlock()
		flushWrites(writes)
		if s != nil {
			s.Bump()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		pg.extraMu.Lock()
		ex.memoryBusy = false
		ex.memoryErr = msg
		pg.extraMu.Unlock()
		if s != nil {
			s.Bump()
		}
	})
}

func (pg *Page) renderMemoryPanel(s *shell.Shell, p design.Palette) {
	pg.ensureSettingsStatusLoaded(s)
	zh := isZhLocale(s)
	pg.extraMu.Lock()
	ex := pg.extra
	var sources []protocol.MemorySource
	if ex.settingsStatus != nil {
		sources = append([]protocol.MemorySource(nil), ex.settingsStatus.MemorySources...)
	}
	dirty := pg.isMemoryDirtyLocked(false)
	props := MemorySourcesPanelProps{
		Zh:      zh,
		Sources: sources,
		Fields:  pg.fieldSig,
		Flags:   pg.flagSig,
		Dirty:   dirty,
		Busy:    ex.memoryBusy,
		Error:   ex.memoryErr,
		Notice:  ex.memoryNotice,
		OnSave:  func() { pg.saveMemory(s, nil) },
		OnUndo:  func() { pg.undoMemory(s) },
	}
	pg.extraMu.Unlock()
	MemorySourcesPanel(p, props)
}

// --- GitHub ---

func (pg *Page) ensureGitHubLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	if pg.extra.ghLoaded || pg.extra.ghLoading {
		pg.extraMu.Unlock()
		return
	}
	pg.extra.ghLoading = true
	pg.extraMu.Unlock()

	shell.CallRPCAsync(s, "github-get", 5*time.Second, protocol.EndpointGithubGet, nil, func(gs protocol.GitHubStatus, err error) {
		pg.extraMu.Lock()
		pg.extra.ghLoading = false
		pg.extra.ghLoaded = true
		if err == nil {
			g := gs
			pg.extra.ghStatus = &g
		}
		pg.extraMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) isGitHubDirtyLocked(reactive bool) bool {
	ex := pg.extra
	if reactive {
		return strings.TrimSpace(ex.ghTokenDraft.Get()) != "" || ex.ghTokenRemoving.Get()
	}
	return strings.TrimSpace(ex.ghTokenDraft.Peek()) != "" || ex.ghTokenRemoving.Peek()
}

func (pg *Page) undoGitHub(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	ex.ghErr = ""
	ex.ghNotice = ""
	pg.extraMu.Unlock()
	ex.ghTokenDraft.Set("")
	ex.ghTokenRemoving.Set(false)
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveGitHub(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	tok := strings.TrimSpace(ex.ghTokenDraft.Peek())
	removing := ex.ghTokenRemoving.Peek()
	ex.ghBusy = true
	ex.ghErr = ""
	ex.ghNotice = ""
	pg.extraMu.Unlock()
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
		var writes []func()
		pg.extraMu.Lock()
		ex.ghBusy = false
		if st != nil {
			writes = pg.applySettingsStatusLocked(st, false)
		}
		ex.ghNotice = tr(isZhLocale(s), "GitHub token saved", "GitHub 令牌已保存")
		pg.extraMu.Unlock()
		ex.ghTokenDraft.Set("")
		ex.ghTokenRemoving.Set(false)
		flushWrites(writes)
		if s != nil {
			s.Bump()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		pg.extraMu.Lock()
		ex.ghBusy = false
		ex.ghErr = msg
		pg.extraMu.Unlock()
		if s != nil {
			s.Bump()
		}
	})
}

func (pg *Page) RefreshGitHubStatus(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	ex := pg.extra
	if ex.ghRefreshing || ex.ghLoading {
		pg.extraMu.Unlock()
		return
	}
	ex.ghRefreshing = true
	ex.ghErr, ex.ghNotice = "", ""
	pg.extraMu.Unlock()
	s.Bump()
	shell.CallRPCAsync(s, "github-refresh", 10*time.Second, protocol.EndpointGithubRefresh, nil, func(gs protocol.GitHubStatus, err error) {
		pg.extraMu.Lock()
		ex.ghRefreshing = false
		if err != nil {
			ex.ghErr = tr(isZhLocale(s), "Refresh failed. Try again.", "刷新失败，请重试。")
		} else {
			ex.ghStatus = &gs
			ex.ghLoaded = true
			ex.ghNotice = tr(isZhLocale(s), "GitHub status refreshed.", "GitHub 状态已刷新。")
		}
		pg.extraMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) renderGitHubSettingsPanel(s *shell.Shell, p design.Palette) {
	pg.ensureSettingsStatusLoaded(s)
	pg.ensureGitHubLoaded(s)
	zh := isZhLocale(s)
	pg.extraMu.Lock()
	ex := pg.extra
	props := GitHubTokenPanelProps{
		Zh:         zh,
		Refreshing: ex.ghRefreshing,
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
		Dirty:  pg.isGitHubDirtyLocked(false),
		Busy:   ex.ghBusy,
		Error:  ex.ghErr,
		Notice: ex.ghNotice,
		OnSave: func() { pg.saveGitHub(s, nil) },
		OnUndo: func() { pg.undoGitHub(s) },
	}
	if ex.ghStatus != nil {
		props.GhInstalled = ex.ghStatus.Installed
		props.GhAuthed = ex.ghStatus.LoggedIn
		props.AuthMode = ex.ghStatus.AuthMode
		props.Reason = ex.ghStatus.Reason
		if ex.ghStatus.Account != nil {
			props.GhUser = *ex.ghStatus.Account
		}
		if ex.ghStatus.Version != nil {
			props.GhVersion = *ex.ghStatus.Version
		}
	}
	if ex.settingsStatus != nil {
		props.Status = ex.settingsStatus.GithubToken
	}
	pg.extraMu.Unlock()
	GitHubTokenPanel(p, props)
}
