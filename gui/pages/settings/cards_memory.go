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
func memorySourceKeyImpl(kind protocol.MemorySourceKind, field string) string {
	return string(kind) + ":" + field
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

func memorySourceNote(kind protocol.MemorySourceKind) string {
	if kind == protocol.MemorySourceKindEveros {
		return locales.SettingsLongTermMemoryServiceEverOS()
	}
	return locales.SettingsLocalKnowledgeBaseOverMCP()
}

// vmsSourceMark renders the saved-state dot: unset (hollow), on (leaf) or off (grey).
func vmsSourceMark(p design.Palette, saved *protocol.MemorySource) {
	state, tip := "unset", locales.SettingsNotSetUp()
	if saved != nil {
		if saved.Enabled {
			state, tip = "on", locales.SettingsOn()+" · "+saved.Url
		} else {
			state, tip = "off", locales.SettingsOff()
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
	intRow(p, title, hint, last, func() {
		design.Switch(sig, title, p).Label("source-" + field + "-" + string(kind))
	})
}

func vmsMemoryCard(p design.Palette, props MemorySourcesPanelProps, kind protocol.MemorySourceKind) {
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
		group(p, label, memorySourceNote(kind), func() {
			intRow(p, label, memorySourceAddress(kind), open == nil, func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					vmsSourceMark(p, saved)
					if enabled != nil {
						design.Switch(enabled, locales.SettingsEnable(label), p).Label("source-enable-" + string(kind))
					}
					if open != nil {
						myui.Dynamic(func() {
							txt := locales.SettingsConfigure()
							if open.Get() {
								txt = locales.ChatHide()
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
					inputRow(p, locales.SettingsAddress(), locales.SettingsWhereListens(label),
						memorySourceAddress(kind), "source-address-"+string(kind), props.Fields.Bind(MemorySourceKey(kind, "url")), false)
					var key protocol.KeyStatus
					if saved != nil {
						key = saved.Key
					}
					myui.Dynamic(func() {
						isRemoving := removing != nil && removing.Get()
						KeyRow(p, KeyRowProps{
							Title:       locales.SettingsApiKey(),
							Hint:        locales.SettingsOptionalLeaveEmptyToKeep(),
							Status:      key,
							Draft:       props.Fields.Bind(MemorySourceKey(kind, "key")),
							Placeholder: locales.SettingsPasteANewKey(),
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
						inputRow(p, locales.SettingsUser(), locales.SettingsEverosUserIdThatOwns(),
							"", "source-user-"+string(kind), props.Fields.Bind(MemorySourceKey(kind, "user")), false)
					}
					everything := kind == protocol.MemorySourceKindNowledge
					vmsFlagRow(p, props.Flags, kind, "read", locales.SettingsRead(), locales.SettingsRecallMemoriesFromThisSource(), false)
					vmsFlagRow(p, props.Flags, kind, "write", locales.SettingsWrite(), locales.SettingsSaveNewMemoriesToThis(), !everything)
					if everything {
						vmsFlagRow(p, props.Flags, kind, "everything", locales.SettingsEverything(), locales.SettingsAlsoSyncTranscriptsNotJust(), true)
					}
				})
			})
		})
	})
}

// MemorySourcesPanel renders the Nowledge Mem and EverOS memory-source cards and their SaveBar.
func memorySourcesPanelImpl(p design.Palette, props MemorySourcesPanelProps) {
	myui.Column().
		Label("settings-memory-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			for _, kind := range protocol.AllMemorySourceKinds {
				vmsMemoryCard(p, props, kind)
			}
			SaveBar(p, SaveBarProps{
				Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice, TestID: "memory", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

// --- GitHub ---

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
func gitHubTokenPanelImpl(p design.Palette, props GitHubTokenPanelProps) {
	mode := vmsGitHubMode(props)
	myui.Column().
		Label("settings-github-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			group(p, "GitHub", locales.SettingsPullRequestDelivery(), func() {
				intRow(p, locales.BoardLookStatus(), props.Reason, false, func() {
					switch mode {
					case protocol.GitHubAuthModeToken:
						vmsChip(p, "check", locales.SettingsToken(), design.TagToneOk, "github-mode-token")
					case protocol.GitHubAuthModeGh:
						vmsChip(p, "check", locales.SettingsGhCLI(), design.TagToneOk, "github-mode-gh")
					default:
						vmsChip(p, "warn", locales.SettingsConnectorStateOff(), design.TagToneWait, "github-mode-none")
					}
				})
				hint := locales.SettingsRefreshLocalGhAuthentication()
				if !props.GhAuthed {
					hint = locales.SettingsInTerminalRunGhAuth()
					if !props.GhInstalled {
						hint = locales.SettingsInstallGitHubCLIFirst() + hint
					}
				}
				intRow(p, locales.SettingsGithubCLI(), hint, true, func() {
					vmsControls(func() {
						switch {
						case !props.GhInstalled:
							vmsChip(p, "cross", locales.SettingsGhNotInstalled(), design.TagToneNeutral, "github-gh-state")
						case !props.GhAuthed:
							vmsChip(p, "warn", locales.SettingsNotSignedIn(), design.TagToneWait, "github-gh-state")
						default:
							txt := locales.SettingsSignedIn()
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

			group(p, locales.SettingsPersonalAccessToken(), locales.SettingsUsedForTheGitHubREST(), func() {
				myui.Dynamic(func() {
					removing := props.Removing != nil && props.Removing.Get()
					KeyRow(p, KeyRowProps{
						Title:       locales.SettingsToken(),
						Hint:        locales.SettingsNeedsRepoScopeTheSaved(),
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
					intRow(p, locales.SettingsCreateAToken(), "github.com/settings/tokens", true, func() {
						design.ActionButtonWithIcon("link", locales.SettingsOpenGitHub(), design.ButtonGhost, p).
							Label("github-token-link").
							OnClick(props.OnOpenTokenPage)
					})
				}
			})

			SaveBar(p, SaveBarProps{
				Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice, TestID: "github", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}
