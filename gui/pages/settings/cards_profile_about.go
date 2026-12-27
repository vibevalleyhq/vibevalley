package settings

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// Monogram returns the uppercase initial used by the monogram avatar for name (or "U" when empty).
func monogramImpl(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "U"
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
func compactProfileCard(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	group(p, locales.SettingsProfile(), locales.ProfileSaveHint(), func() {
		if props.Error != "" && !props.Dirty {
			intRow(p, props.Error, "", false, nil)
		}
		myui.Row().
			Label("settings-profile-panel").
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(14), style.Align(style.Center), style.Wrap(true)).
			Children(func() {
				avatarBtn := myui.ButtonBase().
					Label("profile-avatar-trigger").
					Tooltip(locales.SettingsChangeAvatar()).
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
							caption(p, locales.SettingsChooseAvatar(), 12, design.FontWeightMedium, p.Ink)
							myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(6), style.Wrap(true)).Children(func() {
								avatarTile(p, props, "monogram", locales.SettingsMonogram(), func() {
									design.Text("Aa", design.RoleTitle, p)
								})
								for _, preset := range AvatarPresets {
									pr := preset
									avatarTile(p, props, pr, pr, func() { design.AgentAvatar(pr, pr, 34, p) })
								}
							})
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								if props.CanUpload {
									design.ActionButtonWithIcon("upload", locales.SettingsUploadImage(), design.ButtonSecondary, p).
										Label("profile-avatar-upload").
										OnClick(func() {
											avatarOpen.Set(false)
											if props.OnUpload != nil && !props.Uploading && !props.Busy {
												props.OnUpload()
											}
										})
								}
								if props.AvatarAttachmentID != "" {
									design.ActionButton(locales.SettingsReset(), design.ButtonGhost, p).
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
						inp := design.TextField(props.DisplayName, locales.SettingsDisplayName(), p)
						inp.Label("profile-display-name").Style(style.Width(156))
						inp.OnSubmit(save).OnFocus(onFocus)
					}
					if props.Tagline != nil {
						inp := design.TextField(props.Tagline, locales.SettingsOptionalTagline(), p)
						inp.Label("profile-tagline").Style(style.Grow(1), style.MinWidth(180))
						inp.OnSubmit(save).OnFocus(onFocus)
					}
					if props.Error != "" && props.Dirty {
						design.Text(locales.ProfileSaveFailed(), design.RoleMuted, p, style.TextColor(p.Berry)).Label("profile-save-error")
						design.ActionButton(locales.ChatRetry(), design.ButtonPrimary, p).Label("profile-save-retry").OnClick(save)
					} else if props.Dirty {
						design.ActionButton(locales.CommonSave(), design.ButtonPrimary, p).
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
func storagePanel(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-storage-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			group(p, locales.SettingsStorage(), "", func() {
				intRow(p, locales.SettingsBackend(), locales.SettingsSingleLocalSQLiteWALStore(), true, func() {
					design.TagWithIcon("folder", backendLabel(props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				group(p, locales.SettingsDirectories(), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

// VersionCLIPanel renders the concise CLI & version block inside `系统关于 / 版本更新`.
func versionCLIPanel(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			group(p, locales.SettingsCommandLine(), "", func() {
				cliShown := props.CLI.Supported
				intRow(p, locales.SettingsBuildVersion(), locales.SettingsPureGoCGOENABLEDNative(), !cliShown, func() {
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
func profilePanelImpl(p design.Palette, props ProfilePanelProps) {
	myui.Column().
		Label("settings-profile-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("profile-error")
			}
			group(p, locales.BoardPreview(), "", func() {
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
						shownName, nameColor = locales.SettingsYourName(), p.Muted
					}
					shownLine := line
					if line == "" {
						if name == "" {
							shownLine = locales.SettingsPickAnAvatarAndSet()
						} else {
							shownLine = locales.SettingsNoTaglineYet()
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

			group(p, locales.SettingsIdentity(), "", func() {
				intRow(p, locales.SettingsDisplayName(), locales.SettingsShownInChatsCommentsAnd(), false, func() {
					if props.DisplayName != nil {
						design.TextField(props.DisplayName, locales.SettingsHowAgentsAddressYou(), p).
							Label("profile-display-name").Style(style.Width(260))
					}
				})
				intRow(p, locales.SettingsTagline(), locales.SettingsOneLineAboutYouOr(), true, func() {
					if props.Tagline != nil {
						design.TextField(props.Tagline, locales.SettingsEGShipSmallShip(), p).
							Label("profile-tagline").Style(style.Width(260))
					}
				})
			})

			group(p, locales.SettingsAvatar(), "", func() {
				myui.Column().Label("profile-avatar").Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						caption(p, locales.SettingsChooseAPortraitAMonogram(), 12, 400, p.Muted)
						if props.AvatarAttachmentID != "" {
							design.ActionButtonWithIcon("delete", locales.SettingsClearCustom(), design.ButtonGhost, p).
								Label("profile-avatar-clear").
								OnClick(func() {
									if props.OnClearCustom != nil && !props.Busy {
										props.OnClearCustom()
									}
								})
						}
					})
					myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(8), style.Wrap(true)).Children(func() {
						avatarTile(p, props, "monogram", locales.SettingsMonogram(), func() {
							design.Text("Aa", design.RoleTitle, p)
						})
						for _, preset := range AvatarPresets {
							pr := preset
							avatarTile(p, props, pr, pr, func() { design.AgentAvatar(pr, pr, 36, p) })
						}
						if props.CanUpload {
							up := locales.SettingsUpload()
							if props.Uploading {
								up = locales.SettingsUploading()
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
				Dirty: props.Dirty, Busy: props.Busy, Error: "", Notice: props.Notice, TestID: "profile", OnSave: props.OnSave, OnUndo: props.OnUndo,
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

func backendLabel(backend string) string {
	switch backend {
	case "s3":
		return "S3"
	case "memory":
		return locales.SettingsInMemory()
	default:
		return locales.SettingsLocalFilesystem()
	}
}

// DataAboutExtras renders `settings-updates-panel`: Version, the `vibevalley` CLI install /
// replace / remove row, the storage backend and every data path with Copy & Reveal callbacks.
func dataAboutExtrasImpl(p design.Palette, props DataAboutExtrasProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			group(p, locales.SettingsDataAbout(), "", func() {
				cliShown := props.CLI.Supported
				intRow(p, locales.SettingsVersion(), locales.SettingsTheBuildYouAreRunning(), props.RenderUpdateRow == nil && !cliShown, func() {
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
			group(p, locales.SettingsStorage2(), "", func() {
				intRow(p, locales.SettingsBackend2(), locales.SettingsWhereNotesAndAttachmentsAre(), true, func() {
					design.TagWithIcon("folder", backendLabel(props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				group(p, locales.CommonFiles(), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

func cliRow(p design.Palette, props DataAboutExtrasProps) {
	cli := props.CLI
	hint := locales.SettingsPutVibevalleyOnYourPATH()
	if cli.Error != "" {
		hint = cli.Error
	} else if cli.Installed && cli.Path != "" {
		hint = cli.Path
	}
	intRow(p, locales.SettingsCommandLine2(), hint, true, func() {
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
				design.ActionButton(locales.SettingsInstall(), design.ButtonPrimary, p).
					Label("about-cli-install").OnClick(call(props.OnCLIInstall))
			default:
				design.Tag(locales.SettingsMcpStatusInstalled(), design.TagToneOk, p).Label("about-cli-status")
				if cli.Outdated {
					design.ActionButton(locales.SettingsReplace(), design.ButtonSecondary, p).
						Label("about-cli-replace").OnClick(call(props.OnCLIReplace))
				}
				design.ActionButton(locales.SettingsRemove(), design.ButtonSecondary, p).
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
	intRow(p, dp.Label, dp.Hint, last, func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MaxWidth(420), style.MinWidth(0)).Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				design.MiddlePathText(dp.Path,
					design.FontMono(), style.FontSize(11), style.TextColor(p.Muted),
				).Label("data-path-" + key)
			})
			design.IconButton("copy", locales.SettingsCopyPath(), false, p).
				Label("data-path-copy-" + key).
				OnClick(func() {
					if props.OnCopy != nil {
						props.OnCopy(dp.Path)
					}
				})
			if props.OnReveal != nil {
				design.IconButton("open", locales.SettingsRevealInFinder(), false, p).
					Label("data-path-reveal-" + key).
					OnClick(func() { props.OnReveal(dp.Path) })
			}
		})
	})
}
