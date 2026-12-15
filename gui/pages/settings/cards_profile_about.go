package settings

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// AvatarPresets lists the 15 selectable user avatar presets ("user" is the owner portrait; the
// other 14 are the role portraits). "monogram" and uploads are handled separately.
var AvatarPresets = []string{
	"user", "architect", "backend", "collector", "designer", "docs", "frontend", "fullstack",
	"orchestrator", "pages", "product", "reviewer", "scout", "slides", "tester",
}

// Monogram returns the uppercase initial used by the monogram avatar for name (or "U" when empty).
func Monogram(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "U"
}

// ProfilePanelProps configures the pure Profile settings panel.
type ProfilePanelProps struct {
	Zh bool

	// Drafts are caller-owned signals; the preview reads them live.
	DisplayName *myui.Signal[string]
	Tagline     *myui.Signal[string]

	AvatarPreset       string // draft preset: "user" | role name | "monogram"
	AvatarAttachmentID string // uploaded custom avatar attachment id ("" = none)
	AvatarPNG          []byte // resolved bytes of the custom avatar for display, when known

	CanUpload bool // the host can pick a local file
	Uploading bool

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnSelectPreset func(preset string)
	OnUpload       func()
	OnClearCustom  func()
	OnSave         func()
	OnUndo         func()
}

// profileAvatar renders the user avatar for the current draft: upload first, then monogram, then preset.
func profileAvatar(p design.Palette, props ProfilePanelProps, name string, size float32) {
	switch {
	case props.AvatarAttachmentID != "" && len(props.AvatarPNG) > 0:
		design.Avatar(name, "user", props.AvatarPNG, size, p)
	case props.AvatarPreset == "monogram":
		design.AvatarChip(Monogram(name), size, p.Selected, p.Ink)
	default:
		preset := props.AvatarPreset
		if preset == "" {
			preset = "user"
		}
		design.AgentAvatar(preset, preset, size, p)
	}
}

// CompactProfileCard renders a single-card inline profile bar for the converged `通用偏好` pane:
// clickable avatar (with preset popover), Display Name, and Tagline.
func CompactProfileCard(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	Group(p, tr(props.Zh, "Profile", "个人资料"), locales.ProfileSaveHint(), func() {
		if props.Error != "" && !props.Dirty {
			Row(p, props.Error, "", false, nil)
		}
		myui.Row().
			Label("settings-profile-panel").
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(14), style.Align(style.Center), style.Wrap(true)).
			Children(func() {
				avatarBtn := myui.ButtonBase().
					Label("profile-avatar-trigger").
					Tooltip(tr(props.Zh, "Change avatar", "更换头像")).
					Style(
						style.Radius(design.DefaultRadii.Full),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
					).
					OnClick(func() {
						if avatarOpen != nil {
							avatarOpen.Set(!avatarOpen.Peek())
						}
					}).
					Children(func() {
						myui.Dynamic(func() {
							name := ""
							if props.DisplayName != nil {
								name = strings.TrimSpace(props.DisplayName.Get())
							}
							profileAvatar(p, props, name, 42)
						})
					})

				if avatarOpen != nil {
					startPlace := myui.Placement{Side: myui.SideBottom, Align: style.Start}
					design.Popover(avatarBtn, avatarOpen, design.PopoverOptions{Width: 312, Placement: &startPlace}, func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(8)).Children(func() {
							caption(p, tr(props.Zh, "Choose avatar", "选择头像"), 12, design.FontWeightMedium, p.Ink)
							myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(6), style.Wrap(true)).Children(func() {
								avatarTile(p, props, "monogram", tr(props.Zh, "Monogram", "字母头像"), func() {
									design.Text("Aa", design.RoleTitle, p)
								})
								for _, preset := range AvatarPresets {
									pr := preset
									avatarTile(p, props, pr, pr, func() { design.AgentAvatar(pr, pr, 34, p) })
								}
							})
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								if props.CanUpload {
									design.ActionButtonWithIcon("upload", tr(props.Zh, "Upload image", "上传图片"), design.ButtonSecondary, p).
										Label("profile-avatar-upload").
										OnClick(func() {
											avatarOpen.Set(false)
											if props.OnUpload != nil && !props.Uploading && !props.Busy {
												props.OnUpload()
											}
										})
								}
								if props.AvatarAttachmentID != "" {
									design.ActionButton(tr(props.Zh, "Reset", "恢复预设"), design.ButtonGhost, p).
										Label("profile-avatar-clear").
										OnClick(func() {
											avatarOpen.Set(false)
											if props.OnClearCustom != nil && !props.Busy {
												props.OnClearCustom()
											}
										})
								}
							})
						})
					}, p)
				}

				myui.Row().Style(style.Grow(1), style.MinWidth(240), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					save := func() {
						if props.OnSave != nil && !props.Busy {
							props.OnSave()
						}
					}
					onFocus := func(focused bool) {
						if !focused {
							save()
						}
					}
					if props.DisplayName != nil {
						inp := design.TextField(props.DisplayName, tr(props.Zh, "Display name", "显示名称"), p)
						inp.Label("profile-display-name").Style(style.Width(156))
						inp.OnSubmit(save).OnFocus(onFocus)
					}
					if props.Tagline != nil {
						inp := design.TextField(props.Tagline, tr(props.Zh, "Optional tagline", "状态签名（可选）"), p)
						inp.Label("profile-tagline").Style(style.Grow(1), style.MinWidth(180))
						inp.OnSubmit(save).OnFocus(onFocus)
					}
					if props.Error != "" && props.Dirty {
						design.Text(locales.ProfileSaveFailed(), design.RoleMuted, p, style.TextColor(p.Berry)).Label("profile-save-error")
						design.ActionButton(locales.ChatRetry(), design.ButtonPrimary, p).Label("profile-save-retry").OnClick(save)
					} else if props.Dirty {
						design.ActionButton(tr(props.Zh, "Save", "保存"), design.ButtonPrimary, p).
							Label("profile-save").
							OnClick(func() {
								if props.OnSave != nil && !props.Busy {
									props.OnSave()
								}
							})
					}
				})
			})
	})
}

// StoragePanel renders the dedicated `系统关于 / 本地存储` sub-pane.
func StoragePanel(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-storage-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Storage", "存储引擎"), "", func() {
				Row(p, tr(props.Zh, "Backend", "存储后端"), tr(props.Zh, "Single local SQLite WAL store; API keys stay local", "单一本地 SQLite WAL 存储；密钥仅存本机"), true, func() {
					design.TagWithIcon("folder", backendLabel(props.Zh, props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				Group(p, tr(props.Zh, "Directories", "本地目录"), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

// VersionCLIPanel renders the concise CLI & version block inside `系统关于 / 版本更新`.
func VersionCLIPanel(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Command Line", "终端工具"), "", func() {
				cliShown := props.CLI.Supported
				Row(p, tr(props.Zh, "Build version", "当前版本"), tr(props.Zh, "Pure Go CGO_ENABLED=0 native build", "纯 Go 无 CGo 原生构建"), !cliShown, func() {
					myui.Box().
						Style(style.PaddingX(8), style.PaddingY(2), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Side)).
						Children(func() { mono(p, props.Version, 12, p.Ink).Label("about-version") })
				})
				if cliShown {
					cliRow(p, props)
				}
			})
		})
}

// inputs and an avatar grid (monogram, 15 presets, upload tile, clear-custom action).
func ProfilePanel(p design.Palette, props ProfilePanelProps) {
	myui.Column().
		Label("settings-profile-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("profile-error")
			}
			Group(p, tr(props.Zh, "Preview", "预览"), "", func() {
				myui.Dynamic(func() {
					name, line := "", ""
					if props.DisplayName != nil {
						name = strings.TrimSpace(props.DisplayName.Get())
					}
					if props.Tagline != nil {
						line = strings.TrimSpace(props.Tagline.Get())
					}
					shownName, nameColor := name, p.Ink
					if name == "" {
						shownName, nameColor = tr(props.Zh, "Your name", "你的名字"), p.Muted
					}
					shownLine := line
					if line == "" {
						if name == "" {
							shownLine = tr(props.Zh, "Pick an avatar and set a name so agents know who you are", "选个头像、起个名字，让 Agent 认识你")
						} else {
							shownLine = tr(props.Zh, "No tagline yet", "还没有签名")
						}
					}
					myui.Row().
						Label("profile-preview").
						Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(14), style.Align(style.Center)).
						Children(func() {
							profileAvatar(p, props, name, 44)
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								design.Ellipsis(shownName, design.RoleTitle, p, style.TextColor(nameColor)).Label("profile-preview-name")
								design.Ellipsis(shownLine, design.RoleMuted, p).Label("profile-preview-tagline")
							})
						})
				})
			})

			Group(p, tr(props.Zh, "Identity", "身份"), "", func() {
				Row(p, tr(props.Zh, "Display name", "显示名称"), tr(props.Zh, "Shown in chats, comments and the island", "显示在聊天、评论与灵动岛中"), false, func() {
					if props.DisplayName != nil {
						design.TextField(props.DisplayName, tr(props.Zh, "How agents address you", "Agent 如何称呼你"), p).
							Label("profile-display-name").Style(style.Width(260))
					}
				})
				Row(p, tr(props.Zh, "Tagline", "签名"), tr(props.Zh, "One line about you or how you like to work", "一句话介绍你或你的协作偏好"), true, func() {
					if props.Tagline != nil {
						design.TextField(props.Tagline, tr(props.Zh, "e.g. Ship small, ship often", "例如：小步快跑"), p).
							Label("profile-tagline").Style(style.Width(260))
					}
				})
			})

			Group(p, tr(props.Zh, "Avatar", "头像"), "", func() {
				myui.Column().Label("profile-avatar").Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						caption(p, tr(props.Zh, "Choose a portrait, a monogram, or upload your own", "选一个肖像、字母头像，或上传自己的图片"), 12, 400, p.Muted)
						if props.AvatarAttachmentID != "" {
							design.ActionButtonWithIcon("delete", tr(props.Zh, "Clear custom", "清除自定义"), design.ButtonGhost, p).
								Label("profile-avatar-clear").
								OnClick(func() {
									if props.OnClearCustom != nil && !props.Busy {
										props.OnClearCustom()
									}
								})
						}
					})
					myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(8), style.Wrap(true)).Children(func() {
						avatarTile(p, props, "monogram", tr(props.Zh, "Monogram", "字母头像"), func() {
							design.Text("Aa", design.RoleTitle, p)
						})
						for _, preset := range AvatarPresets {
							pr := preset
							avatarTile(p, props, pr, pr, func() { design.AgentAvatar(pr, pr, 36, p) })
						}
						if props.CanUpload {
							up := tr(props.Zh, "Upload", "上传")
							if props.Uploading {
								up = tr(props.Zh, "Uploading…", "上传中…")
							}
							myui.ButtonBase().
								Label("profile-avatar-upload").
								Tooltip(up).
								Style(
									style.Width(44), style.Height(44),
									style.Align(style.Center), style.Justify(style.Center),
									style.Radius(design.DefaultRadii.MD),
									style.BorderWidth(1), style.BorderColor(p.LineStrong),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									if props.OnUpload != nil && !props.Uploading && !props.Busy {
										props.OnUpload()
									}
								}).
								Children(func() { design.Icon("upload", 16, p.Muted) })
						}
					})
				})
			})

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: "", Notice: props.Notice,
				TestID: "profile", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

func avatarTile(p design.Palette, props ProfilePanelProps, preset, tip string, body func()) {
	selected := props.AvatarAttachmentID == "" && props.AvatarPreset == preset ||
		props.AvatarAttachmentID == "" && props.AvatarPreset == "" && preset == "user"
	bc, bw := p.Line, float32(1)
	if selected {
		bc, bw = p.Accent, 2
	}
	myui.ButtonBase().
		Label("profile-preset-"+preset).
		Tooltip(tip).
		Style(
			style.Width(44), style.Height(44),
			style.Align(style.Center), style.Justify(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.BorderWidth(bw), style.BorderColor(bc),
			style.Hover(style.BorderColor(p.Faint)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if props.OnSelectPreset != nil && !props.Busy {
				props.OnSelectPreset(preset)
			}
		}).
		Children(body)
}

// CommandLineState describes the installed `vibevalley` CLI shim.
type CommandLineState struct {
	Supported bool   // the platform can install the shim
	Installed bool   // a shim exists on PATH
	Outdated  bool   // the shim points at another build ("replace" is offered)
	Path      string // where the shim lives
	Busy      bool
	Error     string
}

// DataPath is one labeled filesystem location shown with Copy / Reveal actions.
type DataPath struct {
	Key   string // stable id used in test labels, e.g. "home"
	Label string
	Hint  string
	Path  string
}

// DataAboutExtrasProps configures the Data & About body.
type DataAboutExtrasProps struct {
	Zh bool

	Version string
	// RenderUpdateRow is an optional host slot rendered under Version (the self-updater UI is host-owned).
	RenderUpdateRow func()

	CLI            CommandLineState
	OnCLIInstall   func()
	OnCLIRemove    func()
	OnCLIReplace   func()
	StorageBackend string // "localFs" | "s3" | "memory" | ""
	Paths          []DataPath
	OnCopy         func(path string)
	OnReveal       func(path string) // nil hides the Reveal buttons
}

func backendLabel(zh bool, backend string) string {
	switch backend {
	case "s3":
		return "S3"
	case "memory":
		return tr(zh, "In memory", "内存")
	default:
		return tr(zh, "Local filesystem", "本地文件系统")
	}
}

// DataAboutExtras renders `settings-updates-panel`: Version, the `vibevalley` CLI install /
// replace / remove row, the storage backend and every data path with Copy & Reveal callbacks.
func DataAboutExtras(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsDataAbout(), "", func() {
				cliShown := props.CLI.Supported
				Row(p, tr(props.Zh, "Version", "版本"), tr(props.Zh, "The build you are running", "当前运行的版本"), props.RenderUpdateRow == nil && !cliShown, func() {
					myui.Box().
						Style(style.PaddingX(8), style.PaddingY(2), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Side)).
						Children(func() { mono(p, props.Version, 12, p.Ink).Label("about-version") })
				})
				if props.RenderUpdateRow != nil {
					props.RenderUpdateRow()
				}
				if cliShown {
					cliRow(p, props)
				}
			})
			Group(p, tr(props.Zh, "Storage", "存储"), "", func() {
				Row(p, tr(props.Zh, "Backend", "后端"), tr(props.Zh, "Where notes and attachments are persisted", "笔记与附件的持久化位置"), true, func() {
					design.TagWithIcon("folder", backendLabel(props.Zh, props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				Group(p, tr(props.Zh, "Files", "文件"), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

func cliRow(p design.Palette, props DataAboutExtrasProps) {
	cli := props.CLI
	hint := tr(props.Zh, "Put `vibevalley` on your PATH to drive the workbench from a terminal", "把 `vibevalley` 放进 PATH，在终端里驱动工作台")
	if cli.Error != "" {
		hint = cli.Error
	} else if cli.Installed && cli.Path != "" {
		hint = cli.Path
	}
	Row(p, tr(props.Zh, "Command line", "命令行工具"), hint, true, func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			call := func(fn func()) func() {
				return func() {
					if fn != nil && !cli.Busy {
						fn()
					}
				}
			}
			switch {
			case !cli.Installed:
				design.ActionButton(tr(props.Zh, "Install", "安装"), design.ButtonPrimary, p).
					Label("about-cli-install").OnClick(call(props.OnCLIInstall))
			default:
				design.Tag(tr(props.Zh, "Installed", "已安装"), design.TagToneOk, p).Label("about-cli-status")
				if cli.Outdated {
					design.ActionButton(tr(props.Zh, "Replace", "替换"), design.ButtonSecondary, p).
						Label("about-cli-replace").OnClick(call(props.OnCLIReplace))
				}
				design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonSecondary, p).
					Label("about-cli-remove").OnClick(call(props.OnCLIRemove))
			}
		})
	})
}

func pathRow(p design.Palette, props DataAboutExtrasProps, dp DataPath, last bool) {
	key := dp.Key
	if key == "" {
		key = dp.Label
	}
	Row(p, dp.Label, dp.Hint, last, func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MaxWidth(420), style.MinWidth(0)).Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				design.MiddlePathText(dp.Path,
					design.FontMono(), style.FontSize(11), style.TextColor(p.Muted),
				).Label("data-path-" + key)
			})
			design.IconButton("copy", tr(props.Zh, "Copy path", "复制路径"), false, p).
				Label("data-path-copy-" + key).
				OnClick(func() {
					if props.OnCopy != nil {
						props.OnCopy(dp.Path)
					}
				})
			if props.OnReveal != nil {
				design.IconButton("open", tr(props.Zh, "Reveal in Finder", "在访达中显示"), false, p).
					Label("data-path-reveal-" + key).
					OnClick(func() { props.OnReveal(dp.Path) })
			}
		})
	})
}
