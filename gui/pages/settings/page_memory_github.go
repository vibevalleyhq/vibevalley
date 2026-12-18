package settings

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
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
		s.MarkDirty()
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
		s.MarkDirty()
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
			s.MarkDirty()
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
			s.MarkDirty()
		}
	})
}

func (pg *Page) renderMemoryPanel(s *shell.Shell, p design.Palette) {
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

	shell.RequestServer(s, "github-get", 5*time.Second, protocol.EndpointGithubGet, nil, func(gs protocol.GitHubStatus, err error) {
		pg.extraMu.Lock()
		pg.extra.ghLoading = false
		pg.extra.ghLoaded = true
		if err == nil {
			g := gs
			pg.extra.ghStatus = &g
		}
		pg.extraMu.Unlock()
		s.MarkDirty()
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
		s.MarkDirty()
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
		s.MarkDirty()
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
			s.MarkDirty()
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
			s.MarkDirty()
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
	s.MarkDirty()
	shell.RequestServer(s, "github-refresh", 10*time.Second, protocol.EndpointGithubRefresh, nil, func(gs protocol.GitHubStatus, err error) {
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
		s.MarkDirty()
	})
}

func (pg *Page) renderGitHubSettingsPanel(s *shell.Shell, p design.Palette) {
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

// MemorySourceKey builds the FieldSource / BoolSource key of one memory-source draft field.
// Fields: "url", "user", "key" (strings); "enabled", "read", "write", "everything",
// "open" (card expanded) and "removeKey" (saved key staged for removal) (bools).
func MemorySourceKey(kind protocol.MemorySourceKind, field string) string {
	return string(kind) + ":" + field
}

// MemorySourcesPanelProps configures the pure Memory sources panel.
// Every draft is a caller-owned signal resolved by key through Fields / Flags.
type MemorySourcesPanelProps struct {
	Zh      bool
	Sources []protocol.MemorySource // saved state; a kind with no entry is "unset"
	Fields  FieldSource             // MemorySourceKey(kind, "url"|"user"|"key")
	Flags   BoolSource              // MemorySourceKey(kind, "enabled"|"read"|"write"|"everything"|"open"|"removeKey")
	Dirty   bool
	Busy    bool
	Error   string
	Notice  string
	OnSave  func()
	OnUndo  func()
}

func memorySourceLabel(kind protocol.MemorySourceKind) string {
	if kind == protocol.MemorySourceKindEveros {
		return "EverOS"
	}
	return "Nowledge Mem"
}

func memorySourceAddress(kind protocol.MemorySourceKind) string {
	if kind == protocol.MemorySourceKindEveros {
		return "http://127.0.0.1:18791"
	}
	return "http://127.0.0.1:14242/mcp/"
}

func memorySourceNote(zh bool, kind protocol.MemorySourceKind) string {
	if kind == protocol.MemorySourceKindEveros {
		return tr(zh, "Long-term memory service (EverOS)", "长期记忆服务（EverOS）")
	}
	return tr(zh, "Local knowledge base over MCP (Nowledge Mem)", "本地知识库（MCP 协议）")
}

// vmsSourceMark renders the saved-state dot: unset (hollow), on (leaf) or off (grey).
func vmsSourceMark(p design.Palette, zh bool, saved *protocol.MemorySource) {
	state, tip := "unset", tr(zh, "Not set up", "未设置")
	if saved != nil {
		if saved.Enabled {
			state, tip = "on", tr(zh, "On", "已开启")+" · "+saved.Url
		} else {
			state, tip = "off", tr(zh, "Off", "已关闭")
		}
	}
	myui.Box().
		Label("source-mark-" + state).
		Tooltip(tip).
		Style(style.Padding(4)).
		Children(func() {
			dot := myui.Box().Style(style.Width(8), style.Height(8), style.Radius(design.DefaultRadii.Full), style.NoShrink(true))
			switch state {
			case "on":
				dot.Style(style.Background(p.Leaf))
			case "off":
				dot.Style(style.Background(p.Faint))
			default:
				dot.Style(style.BorderWidth(1), style.BorderColor(p.Faint))
			}
		})
}

func vmsFlagRow(p design.Palette, flags BoolSource, kind protocol.MemorySourceKind, field, title, hint string, last bool) {
	sig := flags.Bind(MemorySourceKey(kind, field))
	if sig == nil {
		return
	}
	Row(p, title, hint, last, func() {
		design.Switch(sig, title, p).Label("source-" + field + "-" + string(kind))
	})
}

func vmsMemoryCard(p design.Palette, props MemorySourcesPanelProps, kind protocol.MemorySourceKind) {
	zh := props.Zh
	var saved *protocol.MemorySource
	for i := range props.Sources {
		if props.Sources[i].Kind == kind {
			saved = &props.Sources[i]
			break
		}
	}
	label := memorySourceLabel(kind)
	open := props.Flags.Bind(MemorySourceKey(kind, "open"))
	enabled := props.Flags.Bind(MemorySourceKey(kind, "enabled"))
	removing := props.Flags.Bind(MemorySourceKey(kind, "removeKey"))

	myui.Column().Label("source-" + string(kind)).Style(style.Width(style.Percent(100))).Children(func() {
		Group(p, label, memorySourceNote(zh, kind), func() {
			Row(p, label, memorySourceAddress(kind), open == nil, func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					vmsSourceMark(p, zh, saved)
					if enabled != nil {
						design.Switch(enabled, tr(zh, "Enable "+label, "启用 "+label), p).Label("source-enable-" + string(kind))
					}
					if open != nil {
						myui.Dynamic(func() {
							txt := tr(zh, "Configure", "配置")
							if open.Get() {
								txt = tr(zh, "Hide", "收起")
							}
							design.ActionButtonWithIcon("settings", txt, design.ButtonSecondary, p).
								Label("source-configure-" + string(kind)).
								OnClick(func() { open.Set(!open.Peek()) })
						})
					}
				})
			})
			if open == nil {
				return
			}
			myui.Show(func() bool { return open.Get() }, func() {
				myui.Column().Label("source-form-"+string(kind)).Style(style.Width(style.Percent(100)), style.Background(p.Side)).Children(func() {
					InputRow(p, tr(zh, "Address", "服务地址"), tr(zh, "Where "+label+" listens.", label+" 监听端点"),
						memorySourceAddress(kind), "source-address-"+string(kind), props.Fields.Bind(MemorySourceKey(kind, "url")), false)
					var key protocol.KeyStatus
					if saved != nil {
						key = saved.Key
					}
					myui.Dynamic(func() {
						isRemoving := removing != nil && removing.Get()
						KeyRow(p, KeyRowProps{
							Zh:          zh,
							Title:       tr(zh, "API key", "访问密钥"),
							Hint:        tr(zh, "Optional. Leave empty to keep the saved key.", "可选；留空保留原密钥"),
							Status:      key,
							Draft:       props.Fields.Bind(MemorySourceKey(kind, "key")),
							Placeholder: tr(zh, "Paste a new key", "粘贴新密钥"),
							TestID:      "source-key-" + string(kind),
							Removing:    isRemoving,
							OnRemove: func(r bool) {
								if removing != nil {
									removing.Set(r)
								}
							},
						})
					})
					if kind == protocol.MemorySourceKindEveros {
						InputRow(p, tr(zh, "User", "用户标识"), tr(zh, "EverOS user id that owns the memories.", "所属 EverOS 用户 ID"),
							"", "source-user-"+string(kind), props.Fields.Bind(MemorySourceKey(kind, "user")), false)
					}
					everything := kind == protocol.MemorySourceKindNowledge
					vmsFlagRow(p, props.Flags, kind, "read", tr(zh, "Read", "记忆召回"), tr(zh, "Recall memories from this source", "对话时从该来源检索上下文"), false)
					vmsFlagRow(p, props.Flags, kind, "write", tr(zh, "Write", "记忆写入"), tr(zh, "Save new memories to this source", "结项后自动沉淀新经验"), !everything)
					if everything {
						vmsFlagRow(p, props.Flags, kind, "everything", tr(zh, "Everything", "全量同步"), tr(zh, "Also sync transcripts, not just distilled notes", "同步完整对话记录"), true)
					}
				})
			})
		})
	})
}

// MemorySourcesPanel renders the Nowledge Mem and EverOS memory-source cards and their SaveBar.
func MemorySourcesPanel(p design.Palette, props MemorySourcesPanelProps) {
	myui.Column().
		Label("settings-memory-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			for _, kind := range protocol.AllMemorySourceKinds {
				vmsMemoryCard(p, props, kind)
			}
			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "memory", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// --- GitHub ---

// GitHubTokenPanelProps configures the pure GitHub access panel (gh CLI status + token form).
type GitHubTokenPanelProps struct {
	Zh bool

	// gh CLI status.
	GhInstalled bool
	GhAuthed    bool
	GhUser      string
	GhVersion   string
	Reason      string                  // server explanation shown as a hint under the mode chip
	AuthMode    protocol.GitHubAuthMode // token | gh | none; derived when empty
	Refreshing  bool
	OnRefresh   func()

	// Token form.
	Status          protocol.KeyStatus
	TokenDraft      *myui.Signal[string]
	Removing        *myui.Signal[bool] // saved token staged for removal
	OnOpenTokenPage func()             // opens github.com/settings/tokens
	Dirty           bool
	Busy            bool
	Error           string
	Notice          string
	OnSave          func()
	OnUndo          func()
}

func vmsGitHubMode(props GitHubTokenPanelProps) protocol.GitHubAuthMode {
	if props.AuthMode != "" {
		return props.AuthMode
	}
	switch {
	case props.Status.Source != nil:
		return protocol.GitHubAuthModeToken
	case props.GhInstalled && props.GhAuthed:
		return protocol.GitHubAuthModeGh
	default:
		return protocol.GitHubAuthModeNone
	}
}

// GitHubTokenPanel renders the GitHub access page: how pull requests are delivered,
// the local gh CLI state with a refresh button, and the personal access token form.
func GitHubTokenPanel(p design.Palette, props GitHubTokenPanelProps) {
	zh := props.Zh
	mode := vmsGitHubMode(props)
	myui.Column().
		Label("settings-github-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, "GitHub", tr(zh, "Pull-request delivery", "PR 交付"), func() {
				Row(p, tr(zh, "Status", "状态"), props.Reason, false, func() {
					switch mode {
					case protocol.GitHubAuthModeToken:
						vmsChip(p, "check", tr(zh, "Token", "令牌"), design.TagToneOk, "github-mode-token")
					case protocol.GitHubAuthModeGh:
						vmsChip(p, "check", tr(zh, "gh CLI", "gh 命令行"), design.TagToneOk, "github-mode-gh")
					default:
						vmsChip(p, "warn", tr(zh, "Not connected", "未连接"), design.TagToneWait, "github-mode-none")
					}
				})
				hint := locales.SettingsRefreshLocalGhAuthentication()
				if !props.GhAuthed {
					hint = tr(zh, "In Terminal, run gh auth login to sign in for PR delivery. Then refresh here.", "在终端运行 gh auth login，按提示登录后点刷新，即可用命令行交付 PR。")
					if !props.GhInstalled {
						hint = tr(zh, "Install GitHub CLI first. ", "请先安装 GitHub CLI。") + hint
					}
				}
				Row(p, tr(zh, "GitHub CLI", "GitHub 命令行"), hint, true, func() {
					vmsControls(func() {
						switch {
						case !props.GhInstalled:
							vmsChip(p, "cross", tr(zh, "gh not installed", "未安装 gh"), design.TagToneNeutral, "github-gh-state")
						case !props.GhAuthed:
							vmsChip(p, "warn", tr(zh, "Not signed in", "未登录"), design.TagToneWait, "github-gh-state")
						default:
							txt := tr(zh, "Signed in", "已登录")
							if u := strings.TrimSpace(props.GhUser); u != "" {
								txt += " · " + u
							}
							if v := strings.TrimSpace(props.GhVersion); v != "" {
								txt += " · " + v
							}
							vmsChip(p, "check", txt, design.TagToneOk, "github-gh-state")
						}
						if props.Refreshing {
							design.Spinner(14, p.Muted)
						}
						design.ActionButtonWithIcon("refresh", locales.SettingsRefreshGithub(), design.ButtonSecondary, p).
							Label("github-refresh").
							OnClick(func() {
								if props.OnRefresh != nil && !props.Refreshing {
									props.OnRefresh()
								}
							})
					})
				})
			})

			Group(p, tr(zh, "Personal access token", "个人访问令牌"), tr(zh, "Used for the GitHub REST API", "用于 GitHub REST API"), func() {
				myui.Dynamic(func() {
					removing := props.Removing != nil && props.Removing.Get()
					KeyRow(p, KeyRowProps{
						Zh:          zh,
						Title:       tr(zh, "Token", "令牌"),
						Hint:        tr(zh, "Needs repo scope. The saved token is never shown again.", "需要 repo 权限。已保存的令牌不会再次显示。"),
						Status:      props.Status,
						Draft:       props.TokenDraft,
						Placeholder: "ghp_…",
						TestID:      "github-token",
						Removing:    removing,
						OnRemove: func(r bool) {
							if props.Removing != nil {
								props.Removing.Set(r)
							}
						},
						Last: props.OnOpenTokenPage == nil,
					})
				})
				if props.OnOpenTokenPage != nil {
					Row(p, tr(zh, "Create a token", "创建令牌"), "github.com/settings/tokens", true, func() {
						design.ActionButtonWithIcon("link", tr(zh, "Open GitHub", "打开 GitHub"), design.ButtonGhost, p).
							Label("github-token-link").
							OnClick(props.OnOpenTokenPage)
					})
				}
			})

			SaveBar(p, SaveBarProps{
				Zh: zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "github", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

type botInputs struct {
	appID, secret, code, channel *myui.Signal[string]
}

func newBotInputs() botInputs {
	return botInputs{appID: myui.NewSignal(""), secret: myui.NewSignal(""), code: myui.NewSignal(""), channel: myui.NewSignal("general")}
}

func (pg *Page) setConnectorNotice(s *shell.Shell, err error, okMsg string) {
	pg.extraMu.Lock()
	pg.extra.connectorNotice = okMsg
	if err != nil {
		pg.extra.connectorNotice = tr(isZhLocale(s), "Connector request failed. Try again.", "渠道操作失败，请重试。")
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) callConnectorRPC(s *shell.Shell, connectorID, op string, req any, okMsg string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ex := pg.extra
	if !platform.IsAppRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		pg.setConnectorNotice(s, err, okMsg)
		return err
	}

	pg.extraMu.Lock()
	if ex.busyConnector == nil {
		ex.busyConnector = make(map[string]bool)
	}
	ex.busyConnector[connectorID] = true
	pg.extraMu.Unlock()
	s.MarkDirty()

	pg.ensureTasks().Go("settings-connector-"+connectorID, func(_ context.Context) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				pg.extraMu.Lock()
				delete(ex.busyConnector, connectorID)
				pg.extraMu.Unlock()
				pg.setConnectorNotice(s, err, okMsg)
			})
			return
		}
		pg.extraMu.Lock()
		delete(ex.busyConnector, connectorID)
		if err != nil {
			ex.connectorNotice = tr(isZhLocale(s), "Connector request failed. Try again.", "渠道操作失败，请重试。")
		} else {
			ex.connectorNotice = okMsg
		}
		pg.extraMu.Unlock()
		s.WakeFromBackground()
	})
	return nil
}

// ConnectorLogin dispatches connector.login for a chat connector (e.g. weixin/feishu/qq).
func (pg *Page) ConnectorLogin(s *shell.Shell, connectorID, appID, secret string) error {
	return pg.ConnectorLoginWithForce(s, connectorID, appID, secret, false)
}

// ConnectorLoginWithForce dispatches connector.login with an optional force-refresh flag.
func (pg *Page) ConnectorLoginWithForce(s *shell.Shell, connectorID, appID, secret string, force bool) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	if _, bot := pg.extra.bots[protocol.ConnectorID(connectorID)]; bot && (strings.TrimSpace(appID) == "" || strings.TrimSpace(secret) == "") {
		return errors.New("incomplete bot credentials")
	}
	req := protocol.ConnectorLoginInput{Id: connectorID}
	if force {
		f := true
		req.Force = &f
	}
	if a := strings.TrimSpace(appID); a != "" {
		req.AppId = &a
	}
	if sec := strings.TrimSpace(secret); sec != "" {
		req.Secret = &sec
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogin.Op(), req, "已发起连接器登录 "+connectorID)
}

// ConnectorVerify dispatches connector.verify with a verification code.
func (pg *Page) ConnectorVerify(s *shell.Shell, connectorID, code string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorVerify.Op(), protocol.ConnectorVerifyInput{
		Id:   connectorID,
		Code: strings.TrimSpace(code),
	}, "连接器校验完成 "+connectorID)
}

// ConnectorLogout dispatches connector.logout for a chat connector.
func (pg *Page) ConnectorLogout(s *shell.Shell, connectorID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogout.Op(), protocol.ConnectorLogoutInput{
		Id: connectorID,
	}, "已登出连接器 "+connectorID)
}

// ConnectorSetChannel dispatches connector.channel.set to bind a connector to a VibeValley channel.
func (pg *Page) ConnectorSetChannel(s *shell.Shell, connectorID, channelID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ch := strings.TrimSpace(channelID)
	return pg.callConnectorRPC(s, connectorID, protocol.EndpointConnectorChannelSet.Op(), protocol.ConnectorChannelSetInput{
		Id:      connectorID,
		Channel: ch,
	}, "已绑定频道 #"+ch)
}

func connectorStateTag(st protocol.ConnectorState) (string, design.TagTone) {
	switch st {
	case protocol.ConnectorStateConnected:
		return locales.SettingsConnectorStateConnected(), design.TagToneOk
	case protocol.ConnectorStatePaused:
		return locales.SettingsConnectorStatePaused(), design.TagToneBad
	case protocol.ConnectorStateWaiting:
		return locales.SettingsConnectorStateWaiting(), design.TagToneWait
	case protocol.ConnectorStateScanned:
		return locales.SettingsConnectorStateScanned(), design.TagToneWait
	case protocol.ConnectorStateVerify:
		return locales.SettingsConnectorStateVerify(), design.TagToneWait
	case protocol.ConnectorStatePairing:
		return locales.SettingsConnectorStatePairing(), design.TagToneWait
	default:
		return locales.SettingsConnectorStateOff(), design.TagToneNeutral
	}
}

func (pg *Page) renderConnectorsSettingsPanel(s *shell.Shell, p design.Palette) {
	ex := pg.extra
	pg.extraMu.Lock()
	notice := ex.connectorNotice
	pg.extraMu.Unlock()

	statusByID := make(map[protocol.ConnectorID]protocol.ConnectorStatus, len(protocol.AllConnectorIDs))
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			for _, cs := range collab.Connectors {
				statusByID[cs.Id] = cs
			}
		}
	}

	wxStatus := statusByID[protocol.ConnectorIDWeixin]
	if wxStatus.Id == "" {
		wxStatus = protocol.ConnectorStatus{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateOff}
	}
	wxID := string(protocol.ConnectorIDWeixin)
	wxBusy := pg.isConnectorBusy(wxID)
	wxTagLabel, wxTagTone := connectorStateTag(wxStatus.State)

	myui.Column().Label("settings-connectors").Style(style.Gap(14)).Children(func() {
		// Dedicated WeChat (weixin) iLink QR card
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					design.Text(locales.SettingsWechat(), design.RoleHeading, p)
					design.Tag(wxTagLabel, wxTagTone, p)
				})

				if wxStatus.Error != "" {
					design.Text(wxStatus.Error, design.RoleMuted, p, style.TextColor(p.Berry))
				}

				switch wxStatus.State {
				case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify:
					qrBmp := pg.cachedQRBitmap(wxStatus.Qr)
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).Children(func() {
						myui.Box().
							Style(
								style.Width(196),
								style.Height(196),
								style.Padding(10),
								style.Radius(design.DefaultRadii.LG),
								style.Background(style.RGB(255, 255, 255)),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
							).
							Children(func() {
								if qrBmp != nil {
									myui.Image(func() myui.ImageSource { return qrBmp }).
										Fit(myui.Contain).
										Style(style.Width(176), style.Height(176)).
										Label("connector-qr-weixin")
								} else {
									design.Text(locales.SettingsWeixinGettingQr(), design.RoleMuted, p, style.TextColor(style.RGB(0x2F, 0x2C, 0x28)))
								}
							})

						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(10)).Children(func() {
							prompt := locales.SettingsWeixinScanPrompt()
							switch wxStatus.State {
							case protocol.ConnectorStateScanned:
								prompt = locales.SettingsWeixinScannedPrompt()
							case protocol.ConnectorStateVerify:
								prompt = locales.SettingsWeixinVerifyPrompt()
							}
							design.Text(prompt, design.RoleMuted, p, style.TextColor(p.Ink))

							if wxStatus.State == protocol.ConnectorStateVerify {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									codeIn := design.BareInput(ex.connectorVerifyCode, p)
									codeIn.Placeholder(locales.SettingsCode())
									codeIn.Style(style.Width(120), style.Height(28), style.FontSize(12))
									design.ActionButton(locales.SettingsVerify(), design.ButtonPrimary, p).
										Label("connector-verify-weixin").
										Disabled(wxBusy).
										OnClick(func() {
											_ = pg.ConnectorVerify(s, wxID, ex.connectorVerifyCode.Get())
										})
								})
							}

							myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
								if wxStatus.Qr != "" {
									qrText := wxStatus.Qr
									design.ActionButton(locales.SettingsWeixinCopyLink(), design.ButtonSecondary, p).
										Label("connector-copy-qr-weixin").
										OnClick(func() {
											platform.ClipboardWrite(qrText)
											pg.setConnectorNotice(s, nil, locales.SettingsWeixinCopyLink())
										})
								}
								design.ActionButtonWithIcon("refresh", locales.SettingsWeixinRefreshQr(), design.ButtonSecondary, p).
									Label("connector-refresh-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
									})
								design.ActionButton(locales.SettingsWeixinCancel(), design.ButtonGhost, p).
									Label("connector-logout-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = pg.ConnectorLogout(s, wxID)
									})
							})
						})
					})

				case protocol.ConnectorStateConnected, protocol.ConnectorStatePaused:
					userText := "-"
					if wxStatus.User != nil && *wxStatus.User != "" {
						userText = *wxStatus.User
					}
					chName := "general"
					if wxStatus.Channel != nil && *wxStatus.Channel != "" {
						chName = *wxStatus.Channel
					}
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(6),
							style.Radius(design.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							design.Text(locales.SettingsWeixinAccount()+": "+userText, design.RoleCode, p)
							design.Text(locales.SettingsWeixinBoundChannel()+": #"+chName, design.RoleCode, p, style.TextColor(p.Muted))
							pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
							pg.renderConnectorPendingReason(s, p, wxStatus)
						})

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						chIn := design.BareInput(ex.connectorChannelID, p)
						chIn.Placeholder("general")
						chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						design.ActionButton(locales.SettingsBindChannel(), design.ButtonSecondary, p).
							Label("connector-channel-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorSetChannel(s, wxID, ex.connectorChannelID.Get())
							})
						if wxStatus.State == protocol.ConnectorStatePaused {
							design.ActionButton(locales.SettingsWeixinReconnect(), design.ButtonPrimary, p).
								Label("connector-login-weixin").
								Disabled(wxBusy).
								OnClick(func() {
									_ = pg.ConnectorLoginWithForce(s, wxID, "", "", true)
								})
						}
						design.ActionButton(locales.SettingsLogout(), design.ButtonGhost, p).
							Label("connector-logout-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorLogout(s, wxID)
							})
					})

				default:
					design.Text(locales.SettingsWeixinIntro(), design.RoleMuted, p)
					if pg.effectiveConnectorPending(s, wxID, wxStatus.Pending) > 0 || pg.hasLocalClearOverride(s, wxID) {
						pg.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
						pg.renderConnectorPendingReason(s, p, wxStatus)
					}
					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton(locales.SettingsWeixinScanLogin(), design.ButtonPrimary, p).
							Label("connector-login-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = pg.ConnectorLogin(s, wxID, "", "")
							})
					})
				}
			})
		})

		// Feishu & QQ bot connector card (progressive disclosure by lifecycle stage)
		pg.renderExternalConnectorsCard(s, p, ex, statusByID, notice)

		pg.renderConnectorOutboxPolicyCard(s, p, statusByID)
	})
}
