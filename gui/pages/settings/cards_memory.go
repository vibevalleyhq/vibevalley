package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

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
