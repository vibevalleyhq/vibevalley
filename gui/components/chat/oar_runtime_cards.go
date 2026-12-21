package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// RuntimeLifecycleCardProps configures OAR's official vendor install plan, version-floor report, and headless login card.
type RuntimeLifecycleCardProps struct {
	RuntimeID         string
	RuntimeLabel      string
	Installed         bool
	InstalledVersion  string
	BinaryPath        string
	SuggestedVersion  string
	MeetsSuggestion   bool
	UpgradeSuggested  bool
	VersionReason     string
	InstallKind       string // "plan" or "unsupported"
	InstallCommand    string
	InstallSource     string
	UnsupportedReason string
	UnsupportedDetail string
	UpgradeCommand    string
	AuthStatus        string // "", "authenticated", "unauthenticated", "pending_login"
	LoginURL          string
	DeviceCode        string
	ShowPasteCode     bool
	PasteCodeSig      *myui.Signal[string]
	BusyAction        string // "" | "install" | "upgrade" | "login" | "logout"
	ActionMessage     string
	ActionIsError     bool
	Zh                bool
	OnInstall         func()
	OnUpgrade         func()
	OnLogin           func()
	OnCancelLogin     func()
	OnLogout          func()
	OnCopyCommand     func(cmd string)
	OnOpenSource      func(url string)
	OnOpenLoginURL    func(url string)
	OnCopyDeviceCode  func(code string)
	OnSubmitAuthCode  func(code string)
}

// RuntimeLifecycleCard renders OAR's official vendor install/upgrade command plan, suggested minimum CLI version check,
// and headless OAuth URL / device-code / paste-code challenge flow.
func RuntimeLifecycleCard(p design.Palette, props RuntimeLifecycleCardProps) {
	rtID := strings.TrimSpace(props.RuntimeID)
	if rtID == "" {
		rtID = "runtime"
	}
	label := strings.TrimSpace(props.RuntimeLabel)
	if label == "" {
		label = rtID
	}

	pasteSig := props.PasteCodeSig
	if pasteSig == nil {
		pasteSig = myui.NewSignal("")
	}

	primaryCmd := strings.TrimSpace(props.InstallCommand)
	cmdHeading := design.PickLocale(props.Zh, "官方安装命令 (OAR InstallPlan)", "Official Vendor Install Plan")
	if props.Installed && strings.TrimSpace(props.UpgradeCommand) != "" {
		primaryCmd = strings.TrimSpace(props.UpgradeCommand)
		cmdHeading = design.PickLocale(props.Zh, "原生升级命令 (OAR Upgrade)", "Official Native Upgrade Command")
	}

	borderCol := p.Line
	if !props.Installed || props.UpgradeSuggested {
		borderCol = p.Wheat
	}

	myui.Column().
		Label("oar-lifecycle-card-"+rtID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 14, 16),
			style.Gap(10),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
		).
		Children(func() {
			// Header: runtime emblem + lifecycle status + version floor pill
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
				design.EngineLogo(rtID, 18, p)
				design.Text(design.PickLocale(props.Zh, "生命周期与版本基线", "Lifecycle & Version Baseline"), design.RoleHeading, p)
				if !props.Installed {
					design.TagWithIcon("download", design.PickLocale(props.Zh, "未安装", "Not installed"), design.TagToneWarn, p)
				} else if props.UpgradeSuggested {
					verText := fmt.Sprintf(design.PickLocale(props.Zh, "建议升级 >= %s", "Suggested >= %s"), props.SuggestedVersion)
					design.TagWithIcon("update", verText, design.TagToneWarn, p)
				} else if props.SuggestedVersion != "" && props.MeetsSuggestion {
					verText := fmt.Sprintf(design.PickLocale(props.Zh, "满足基线 >= %s", "Meets >= %s"), props.SuggestedVersion)
					design.TagWithIcon("check", verText, design.TagToneOk, p)
				} else if props.Installed {
					design.TagWithIcon("check", design.PickLocale(props.Zh, "已就绪", "Installed"), design.TagToneOk, p)
				}

				switch props.AuthStatus {
				case "authenticated":
					design.TagWithIcon("lock", design.PickLocale(props.Zh, "已认证", "Authenticated"), design.TagToneOk, p)
				case "unauthenticated":
					design.TagWithIcon("key", design.PickLocale(props.Zh, "需登录", "Sign-in needed"), design.TagToneWarn, p)
				case "pending_login":
					design.TagWithIcon("wait", design.PickLocale(props.Zh, "等待授权", "Awaiting OAuth"), design.TagToneInfo, p)
				}

				myui.Box().Style(style.Grow(1))
				if src := strings.TrimSpace(props.InstallSource); src != "" && props.OnOpenSource != nil {
					srcCopy := src
					myui.ButtonBase().
						Label("oar-lifecycle-source-"+rtID).
						Tooltip(srcCopy).
						Style(
							style.Direction(style.Horizontal),
							style.Align(style.Center),
							style.Gap(4),
							style.Padding(3, 7, 3, 7),
							style.Radius(6),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() { props.OnOpenSource(srcCopy) }).
						Children(func() {
							design.Icon("link", 11, p.Muted)
							design.Text(design.PickLocale(props.Zh, "官方文档", "Vendor Docs"), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
				}
			})

			// Installed binary & version floor reason
			if props.InstalledVersion != "" || props.SuggestedVersion != "" || props.VersionReason != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
					var parts []string
					if v := strings.TrimSpace(props.InstalledVersion); v != "" {
						parts = append(parts, design.PickLocale(props.Zh, "当前版本: ", "Installed: ")+v)
					}
					if sv := strings.TrimSpace(props.SuggestedVersion); sv != "" {
						parts = append(parts, design.PickLocale(props.Zh, "OAR 推荐基线: >= ", "OAR floor: >= ")+sv)
					}
					if bp := strings.TrimSpace(props.BinaryPath); bp != "" {
						parts = append(parts, bp)
					}
					if len(parts) > 0 {
						design.Ellipsis(strings.Join(parts, " · "), design.RoleCode, p, style.TextColor(p.Muted), style.Width(style.Percent(100)))
					}
					if reason := strings.TrimSpace(props.VersionReason); reason != "" {
						toneCol := p.Muted
						if props.UpgradeSuggested {
							toneCol = p.WarnInk
						}
						design.Text(design.TruncateRunes(reason, 220), design.RoleCaption, p, style.TextColor(toneCol), style.Wrap(true))
					}
				})
			}

			// Official Vendor Install / Upgrade Command box
			if primaryCmd != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
					design.Text(cmdHeading, design.RoleCaption, p, style.TextColor(p.Muted))
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Box().
							Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Padding(7, 10, 7, 10),
								style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								design.Ellipsis(primaryCmd, design.RoleCode, p, style.MinWidth(0))
							})
						if props.OnCopyCommand != nil {
							cmdCopy := primaryCmd
							design.ActionButtonWithIcon("copy", design.PickLocale(props.Zh, "复制命令", "Copy"), design.ButtonSecondary, p).
								Label("oar-lifecycle-copy-"+rtID).
								Style(style.Height(28), style.NoShrink(true)).
								OnClick(func() { props.OnCopyCommand(cmdCopy) })
						}
						isBusy := strings.TrimSpace(props.BusyAction) != ""
						if !props.Installed && props.InstallKind == "plan" && props.OnInstall != nil {
							lbl := design.PickLocale(props.Zh, "一键安装", "Install")
							if props.BusyAction == "install" {
								lbl = design.PickLocale(props.Zh, "安装中…", "Installing…")
							}
							btn := design.ActionButtonWithIcon("download", lbl, design.ButtonPrimary, p).
								Label("oar-lifecycle-install-"+rtID).
								Style(style.Height(28), style.NoShrink(true))
							if isBusy {
								btn.Disabled(true)
							}
							btn.OnClick(props.OnInstall)
						} else if props.Installed && strings.TrimSpace(props.UpgradeCommand) != "" && props.OnUpgrade != nil {
							lbl := design.PickLocale(props.Zh, "升级", "Upgrade")
							if props.BusyAction == "upgrade" {
								lbl = design.PickLocale(props.Zh, "升级中…", "Upgrading…")
							}
							variant := design.ButtonSecondary
							if props.UpgradeSuggested {
								variant = design.ButtonPrimary
							}
							btn := design.ActionButtonWithIcon("update", lbl, variant, p).
								Label("oar-lifecycle-upgrade-"+rtID).
								Style(style.Height(28), style.NoShrink(true))
							if isBusy {
								btn.Disabled(true)
							}
							btn.OnClick(props.OnUpgrade)
						}
					})
				})
			} else if props.InstallKind == "unsupported" && strings.TrimSpace(props.UnsupportedDetail) != "" {
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side)).
					Children(func() {
						design.Icon("info", 12.5, p.Muted)
						design.Text(design.TruncateRunes(props.UnsupportedDetail, 220), design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
			}

			// Auth lifecycle controls (Sign in / Cancel / Sign out) + status feedback
			if props.Installed && (props.OnLogin != nil || props.OnLogout != nil || props.OnCancelLogin != nil) {
				isBusy := strings.TrimSpace(props.BusyAction) != ""
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
					if props.AuthStatus == "pending_login" && props.OnCancelLogin != nil {
						design.ActionButtonWithIcon("close", design.PickLocale(props.Zh, "取消登录", "Cancel Sign-in"), design.ButtonGhost, p).
							Label("oar-lifecycle-cancel-login-"+rtID).
							Style(style.Height(26)).
							OnClick(props.OnCancelLogin)
					} else if props.AuthStatus == "authenticated" && props.OnLogout != nil {
						lbl := design.PickLocale(props.Zh, "退出登录", "Sign out")
						if props.BusyAction == "logout" {
							lbl = design.PickLocale(props.Zh, "退出中…", "Signing out…")
						}
						btn := design.ActionButtonWithIcon("lock", lbl, design.ButtonGhost, p).
							Label("oar-lifecycle-logout-"+rtID).
							Style(style.Height(26))
						if isBusy {
							btn.Disabled(true)
						}
						btn.OnClick(props.OnLogout)
					} else if props.OnLogin != nil {
						lbl := design.PickLocale(props.Zh, "登录账号", "Sign in")
						if props.BusyAction == "login" {
							lbl = design.PickLocale(props.Zh, "拉起登录中…", "Starting sign-in…")
						}
						btn := design.ActionButtonWithIcon("key", lbl, design.ButtonSecondary, p).
							Label("oar-lifecycle-login-btn-"+rtID).
							Style(style.Height(26))
						if isBusy {
							btn.Disabled(true)
						}
						btn.OnClick(props.OnLogin)
					}
					if msg := strings.TrimSpace(props.ActionMessage); msg != "" {
						col := p.OkInk
						if props.ActionIsError {
							col = p.Berry
						}
						design.Text(design.TruncateRunes(msg, 160), design.RoleCaption, p, style.TextColor(col), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					}
				})
			} else if msg := strings.TrimSpace(props.ActionMessage); msg != "" {
				col := p.OkInk
				if props.ActionIsError {
					col = p.Berry
				}
				design.Text(design.TruncateRunes(msg, 180), design.RoleCaption, p, style.TextColor(col), style.Width(style.Percent(100)), style.Wrap(true))
			}

			// Headless OAuth / Device-Code Login Challenge section
			hasChallenge := strings.TrimSpace(props.LoginURL) != "" || strings.TrimSpace(props.DeviceCode) != "" || props.ShowPasteCode
			if hasChallenge {
				design.Divider(p)
				myui.Column().
					Label("oar-lifecycle-login-"+rtID).
					Style(style.Width(style.Percent(100)), style.Gap(8)).
					Children(func() {
						design.Text(
							design.PickLocale(props.Zh, "无头登录挑战 (Headless RuntimeLogin)", "Headless OAuth / Device-Code Login"),
							design.RoleCaption, p, style.TextColor(p.Muted),
						)
						if strings.TrimSpace(props.LoginURL) != "" || strings.TrimSpace(props.DeviceCode) != "" {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
								if dc := strings.TrimSpace(props.DeviceCode); dc != "" {
									myui.Row().
										Style(
											style.Height(28),
											style.PaddingX(10),
											style.Gap(6),
											style.Align(style.Center),
											style.Radius(design.DefaultRadii.MD),
											style.Background(p.Side),
											style.BorderWidth(1),
											style.BorderColor(p.Accent),
										).
										Children(func() {
											design.Icon("key", 11.5, p.Accent)
											myui.Text(dc).Style(design.FontMono(), style.FontSize(12), style.FontWeight(design.FontWeightSemibold), style.TextColor(p.Ink), style.SingleLine(true))
										})
									if props.OnCopyDeviceCode != nil {
										dcCopy := dc
										design.ActionButtonWithIcon("copy", design.PickLocale(props.Zh, "复制设备码", "Copy Code"), design.ButtonGhost, p).
											Label("oar-lifecycle-copy-code-"+rtID).
											Style(style.Height(28)).
											OnClick(func() { props.OnCopyDeviceCode(dcCopy) })
									}
								}
								if u := strings.TrimSpace(props.LoginURL); u != "" {
									if props.OnOpenLoginURL != nil {
										uCopy := u
										design.ActionButtonWithIcon("open", design.PickLocale(props.Zh, "打开授权链接", "Open Auth URL"), design.ButtonSecondary, p).
											Label("oar-lifecycle-open-auth-"+rtID).
											Style(style.Height(28)).
											OnClick(func() { props.OnOpenLoginURL(uCopy) })
									} else {
										design.Ellipsis(u, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Water))
									}
								}
							})
						}

						if props.ShowPasteCode {
							submitCode := func() {
								code := strings.TrimSpace(pasteSig.Peek())
								if code == "" || props.OnSubmitAuthCode == nil {
									return
								}
								props.OnSubmitAuthCode(code)
							}
							// Mounted directly outside myui.Dynamic so typing preserves focus/caret/IME.
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
								inp := design.TextField(
									pasteSig,
									design.PickLocale(props.Zh, "粘贴浏览器返回的授权码 (Authorization Code)...", "Paste OAuth authorization code..."),
									p,
								)
								inp.Label("oar-lifecycle-auth-input-"+rtID).
									Style(style.Grow(1), style.MinWidth(0), style.Height(29), design.FontMono(), style.FontSize(12))
								inp.OnSubmit(submitCode)
								design.ActionButton(design.PickLocale(props.Zh, "提交授权码", "Verify Code"), design.ButtonPrimary, p).
									Label("oar-lifecycle-auth-submit-"+rtID).
									Style(style.Height(29), style.NoShrink(true)).
									OnClick(submitCode)
							})
						}
					})
			}
		})
}

// RuntimeInventoryItem represents one discovered Skill, Slash Command, MCP Server, or Tool in OAR's zero-turn inventory.
type RuntimeInventoryItem struct {
	Name        string
	Description string
	Scope       string // "project" or "user"
	Badge       string // e.g. argumentHint, "stdio" / "http", or "builtin" / "mcp"
	Path        string
	Enabled     *bool
}

// RuntimeInventoryCatalog wraps one category tab in RuntimeInventoryCard.
type RuntimeInventoryCatalog struct {
	Status  string // "ok", "unsupported", "unavailable", "loading"
	View    string // "discovered", "full", "registered", "mcp-only", "context"
	Partial bool
	Reason  string
	Items   []RuntimeInventoryItem
}

// RuntimeInventoryCardProps configures OAR's 4-tab native inventory explorer (Skills, Commands, MCP, Tools).
type RuntimeInventoryCardProps struct {
	RuntimeID    string
	ActiveTabSig *myui.Signal[string]
	Skills       RuntimeInventoryCatalog
	Commands     RuntimeInventoryCatalog
	MCP          RuntimeInventoryCatalog
	Tools        RuntimeInventoryCatalog
	Zh           bool
	OnRefresh    func()
	OnSelectItem func(tab string, item RuntimeInventoryItem)
}

func inventoryCatalogForTab(props RuntimeInventoryCardProps, tab string) RuntimeInventoryCatalog {
	switch tab {
	case "commands":
		return props.Commands
	case "mcp":
		return props.MCP
	case "tools":
		return props.Tools
	default:
		return props.Skills
	}
}

// RuntimeInventoryCard renders OAR's zero-turn native Skills / Commands / MCP / Tools catalog with scope & completeness badges.
func RuntimeInventoryCard(p design.Palette, props RuntimeInventoryCardProps) {
	rtID := strings.TrimSpace(props.RuntimeID)
	if rtID == "" {
		rtID = "runtime"
	}
	tabSig := props.ActiveTabSig
	if tabSig == nil {
		tabSig = myui.NewSignal("skills")
	}

	type tabSpec struct {
		id    string
		icon  string
		label string
		count int
	}
	tabs := []tabSpec{
		{id: "skills", icon: "skill", label: design.PickLocale(props.Zh, "技能 Skills", "Skills"), count: len(props.Skills.Items)},
		{id: "commands", icon: "command", label: design.PickLocale(props.Zh, "命令 Commands", "Commands"), count: len(props.Commands.Items)},
		{id: "mcp", icon: "plug", label: "MCP", count: len(props.MCP.Items)},
		{id: "tools", icon: "terminal", label: design.PickLocale(props.Zh, "工具 Tools", "Tools"), count: len(props.Tools.Items)},
	}

	myui.Column().
		Label("oar-inventory-card-"+rtID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				activeTab := tabSig.Get()
				if activeTab == "" {
					activeTab = "skills"
				}
				cat := inventoryCatalogForTab(props, activeTab)

				// Top header with 4 tabs + View completeness pill + Refresh button
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(9, 12, 9, 12),
						style.Gap(6),
						style.Align(style.Center),
						style.Wrap(true),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for _, tb := range tabs {
							tCopy := tb
							isActive := tCopy.id == activeTab
							bg, border, fg := style.Transparent, style.Transparent, p.Muted
							if isActive {
								bg, border, fg = p.Elevated, p.Line, p.Ink
							}
							myui.ButtonBase().
								Label(fmt.Sprintf("oar-inventory-tab-%s-%s", rtID, tCopy.id)).
								AccessSelected(isActive).
								Style(
									style.Direction(style.Horizontal),
									style.Height(26),
									style.PaddingX(9),
									style.Gap(5),
									style.Align(style.Center),
									style.Radius(design.DefaultRadii.MD),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() { tabSig.Set(tCopy.id) }).
								Children(func() {
									design.Icon(tCopy.icon, 11.5, fg)
									design.Text(tCopy.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
									myui.Textf("%d", tCopy.count).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
								})
						}

						myui.Box().Style(style.Grow(1))
						if v := strings.TrimSpace(cat.View); v != "" {
							tone := design.TagToneNeutral
							if v == "full" || v == "discovered" {
								tone = design.TagToneOk
							}
							design.Tag(v, tone, p)
						}
						if cat.Partial {
							design.Tag(design.PickLocale(props.Zh, "部分读取", "partial"), design.TagToneWarn, p)
						}
						if props.OnRefresh != nil {
							design.CompactIconButton("refresh", design.PickLocale(props.Zh, "重新扫描资产", "Rescan inventory"), design.CompactToneDefault, p).
								Label("oar-inventory-refresh-" + rtID).
								OnClick(props.OnRefresh)
						}
					})

				// Tab body
				switch cat.Status {
				case "loading":
					myui.Box().Style(style.Padding(16)).Children(func() {
						design.Text(design.PickLocale(props.Zh, "正在扫描本地资产目录...", "Scanning native runtime inventory..."), design.RoleMuted, p)
					})
					return
				case "unsupported", "unavailable":
					msg := strings.TrimSpace(cat.Reason)
					if msg == "" {
						msg = design.PickLocale(props.Zh, "该引擎暂不暴露独立静态目录扫描", "This runtime does not expose static zero-turn discovery for this category")
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Icon("info", 13, p.Faint)
						design.Text(design.TruncateRunes(msg, 220), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
					return
				}

				if len(cat.Items) == 0 {
					myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
						design.Text(design.PickLocale(props.Zh, "未在项目或用户目录发现条目", "No entries discovered in project or user scope"), design.RoleMuted, p)
					})
					return
				}

				limit := min(len(cat.Items), 12)
				for idx := range limit {
					it := cat.Items[idx]
					if idx > 0 {
						design.Divider(p)
					}
					row := myui.Row().
						Label(fmt.Sprintf("oar-inventory-item-%s-%s-%d", rtID, activeTab, idx)).
						Style(
							style.Width(style.Percent(100)),
							style.Padding(9, 14, 9, 14),
							style.Gap(8),
							style.Align(style.Center),
						)
					if props.OnSelectItem != nil {
						tabCopy, itemCopy := activeTab, it
						row.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() { props.OnSelectItem(tabCopy, itemCopy) })
					}
					row.Children(func() {
						if it.Enabled != nil {
							dotCol := p.Leaf
							if !*it.Enabled {
								dotCol = p.Faint
							}
							design.StatusDot(6, dotCol)
						}
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
								name := it.Name
								if activeTab == "commands" && !strings.HasPrefix(name, "/") {
									name = "/" + name
								}
								design.Ellipsis(name, design.RoleCode, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
								if b := strings.TrimSpace(it.Badge); b != "" {
									design.Tag(design.TruncateRunes(b, 20), design.TagToneNeutral, p)
								}
								if sc := strings.TrimSpace(it.Scope); sc != "" {
									scTone := design.TagToneNeutral
									if sc == "project" {
										scTone = design.TagToneInfo
									}
									design.Tag(sc, scTone, p)
								}
							})
							sub := strings.TrimSpace(it.Description)
							if sub == "" {
								sub = strings.TrimSpace(it.Path)
							}
							if sub != "" {
								design.Ellipsis(sub, design.RoleCaption, p, style.TextColor(p.Muted), style.Width(style.Percent(100)))
							}
						})
					})
				}
				if len(cat.Items) > limit {
					design.Divider(p)
					myui.Box().Style(style.Padding(8, 14, 8, 14)).Children(func() {
						myui.Textf(design.PickLocale(props.Zh, "其余 %d 项已折叠", "+%d more entries"), len(cat.Items)-limit).
							Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
					})
				}
			})
		})
}
