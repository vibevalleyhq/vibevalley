package media

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the Media Library route view inside the desktop Shell.
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	myui.Column().
		Label("media-library-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskOps)
				_ = pg.rev.Get()
				pg.renderHeaderAndBanners(p, s)
			})
			myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100))).Children(func() {
				myui.Column().
					Label("media-items-pane").
					Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).
					Children(func() {
						s.PersistentScroll(p, "media:main", func() {
							s.TrackSlices(protocol.SliceMaskOps)
							_ = pg.rev.Get()
							pg.renderScrollBody(p, s)
						})
					})
				myui.Dynamic(func() {
					s.TrackSlices(protocol.SliceMaskOps)
					_ = pg.rev.Get()
					_, _, selectedRow := pg.snapshotRows(s)
					if selectedRow != nil {
						pg.renderInspector(p, s, selectedRow)
					}
				})
			})
		})
}

func (pg *Page) renderScrollBody(p design.Palette, s *shell.Shell) {
	mode, filtered, selectedRow := pg.snapshotRows(s)
	if len(filtered) == 0 {
		if s.Disconnected() {
			design.Text(locales.ContentMediaOffline(), design.RoleMuted, p)
			return
		}
		myui.Column().
			Label("media-empty-state").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.PaddingY(40)).
			Children(func() {
				design.Icon("media", 26, p.Faint)
				pg.mu.Lock()
				filtered := pg.Filter != FilterAll || strings.TrimSpace(pg.Search.Peek()) != ""
				pg.mu.Unlock()
				if filtered {
					design.Text(locales.MediaNoMediaJobsMatch(), design.RoleBody, p, style.TextColor(p.Muted))
					design.ActionButton(locales.ContentClear(), design.ButtonSecondary, p).OnClick(func() { pg.mu.Lock(); pg.Filter = FilterAll; pg.mu.Unlock(); pg.Search.Set(""); pg.bump(s) })
				} else {
					design.Text(locales.ContentMediaEmpty(), design.RoleBody, p, style.TextColor(p.Muted))
				}
			})
		return
	}
	if s.Disconnected() {
		design.NoticeStrip("warn", locales.ContentMediaOffline(), "", design.TagToneWait, nil, p)
	}
	if mode == ViewGrid {
		pg.renderGrid(p, s, filtered, selectedRow)
	} else {
		pg.renderList(p, s, filtered, selectedRow)
	}
}

type segOption struct {
	ID    string
	Label string
	Text  string
}

func renderSegmented(p design.Palette, activeID string, opts []segOption, onPick func(string)) {
	segOpts := make([]design.SegmentedOption, len(opts))
	for i, o := range opts {
		segOpts[i] = design.SegmentedOption{
			ID:        o.ID,
			Label:     o.Text,
			TestLabel: o.Label,
		}
	}
	design.SegmentedControl(segOpts, activeID, onPick, p)
}

func (pg *Page) renderHeaderAndBanners(p design.Palette, s *shell.Shell) {
	ops := s.Bridge.Ops()
	summary := ops.MediaSummary
	if s.Disconnected() {
		design.Text(locales.MediaMediaLibrary(), design.RoleHeading, p, style.Padding(14))
		return
	}
	hasJobs := ops.Media != nil && len(*ops.Media) > 0
	pg.mu.Lock()
	mode := pg.Mode
	filter := pg.Filter
	studioOpen := pg.StudioOpen
	lastStatus := pg.LastStatus
	pg.mu.Unlock()

	myui.Row().
		Label("media-filter-bar").
		DragWindow().
		Style(
			style.MinHeight(44), style.Wrap(true), style.PaddingY(6),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				design.Icon("media", 14, p.Accent)
				design.Text(locales.MediaMediaLibrary(), design.RoleHeading, p, style.SingleLine(true))
				if !hasJobs {
					return
				}
				renderSegmented(p, string(filter), []segOption{
					{ID: string(FilterAll), Label: "media-filter-all", Text: locales.CommonAll()},
					{ID: string(FilterImage), Label: "media-filter-image", Text: locales.MediaImage()},
					{ID: string(FilterAudio), Label: "media-filter-audio", Text: locales.MediaAudio()},
					{ID: string(FilterSpeech), Label: "media-filter-speech", Text: locales.MediaSpeech()},
					{ID: string(FilterUnderstanding), Label: "media-filter-understanding", Text: locales.MediaUnderstand2()},
				}, func(id string) {
					pg.mu.Lock()
					pg.Filter = FilterKind(id)
					pg.mu.Unlock()
					pg.bump(s)
				})
				myui.Box().Style(style.Width(190), style.NoShrink(true)).Children(func() {
					design.SearchFieldWithHint(pg.Search, locales.MediaSearchMediaJobs(), "", p)
				})
			})

			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.ActionButtonWithIcon("add", locales.MediaCreateMedia(), design.ButtonPrimary, p).OnClick(func() {
					pg.mu.Lock()
					pg.StudioOpen = !studioOpen
					pg.mu.Unlock()
					pg.bump(s)
				})
				if !hasJobs && !studioOpen {
					return
				}
				design.ActionButtonWithIcon("call", locales.MediaVerifyMoss(), design.ButtonSecondary, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointVoiceMossVerify.Op(), nil, locales.MediaMossVoiceVerificationRequested())
				})
				if !hasJobs {
					return
				}
				if summary.ActiveCount > 0 {
					design.Tag(fmt.Sprintf("%d %s", summary.ActiveCount, locales.MediaActive()), design.TagToneWait, p)
				}
				renderSegmented(p, string(mode), []segOption{
					{ID: string(ViewGrid), Label: "media-mode-grid", Text: locales.MediaGrid()},
					{ID: string(ViewList), Label: "media-mode-list", Text: locales.CommonList()},
				}, func(id string) {
					pg.mu.Lock()
					pg.Mode = ViewMode(id)
					pg.mu.Unlock()
					pg.bump(s)
				})
			})
		})

	if studioOpen {
		pg.renderCreateStudio(p, s)
	}
	if lastStatus != "" {
		design.NoticeStrip("info", lastStatus, locales.CommonDismiss(), design.TagToneInfo, func() {
			pg.mu.Lock()
			pg.LastStatus = ""
			pg.mu.Unlock()
			pg.bump(s)
		}, p)
	}
}

func (pg *Page) renderGrid(p design.Palette, s *shell.Shell, rows []jobViewRow, selected *jobViewRow) {
	myui.Row().Label("media-grid").Style(style.Gap(12), style.Wrap(true)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			border := p.Line
			if isSel {
				border = p.Accent
			}
			badgeText, badgeTone := statusBadge(cur.Phase)
			previewBg := cardAccent(p, cur.Category)

			myui.Column().
				Label("media-card-"+cur.ID).
				Style(
					style.Width(232),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(design.DefaultRadii.LG),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
					style.Overflow(style.Clip),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					pg.mu.Lock()
					pg.SelectedJobID = cur.ID
					pg.mu.Unlock()
					pg.bump(s)
				}).
				Children(func() {
					myui.Row().
						Style(
							style.Height(58),
							style.PaddingX(12),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Background(previewBg),
						).
						Children(func() {
							design.Icon(cur.KindIcon, 22, p.Muted)
							design.Tag(statusDisplay(badgeText), badgeTone, p)
						})

					myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
						prompt := cur.Prompt
						if prompt == "" {
							prompt = cur.ID
						}
						design.Text(prompt, design.RoleBody, p, style.Width(style.Percent(100)), style.MinWidth(0), style.MaxLines(2))
						myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							design.Text(cur.Model, design.RoleCode, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							design.Tag(cur.KindLabel, design.TagToneNeutral, p)
						})
					})
				})
		}
	})
}

func (pg *Page) renderList(p design.Palette, s *shell.Shell, rows []jobViewRow, selected *jobViewRow) {
	myui.Column().Label("media-list").Style(style.Grow(1), style.Gap(8)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			bg := p.Card
			border := p.Line
			if isSel {
				bg = p.Selected
				border = p.Accent
			}
			badgeText, badgeTone := statusBadge(cur.Phase)

			myui.Row().
				Label("media-row-"+cur.ID).
				Style(
					style.PaddingX(12),
					style.PaddingY(10),
					style.Gap(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(bg),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(design.DefaultRadii.MD),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					pg.mu.Lock()
					pg.SelectedJobID = cur.ID
					pg.mu.Unlock()
					pg.bump(s)
				}).
				Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Icon(cur.KindIcon, 14, p.Muted)
						design.Tag(cur.KindLabel, design.TagToneNeutral, p)
						design.Text(cur.Prompt, design.RoleBody, p)
					})
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Text(cur.Model, design.RoleCode, p, style.TextColor(p.Faint))
						design.Tag(statusDisplay(badgeText), badgeTone, p)
					})
				})
		}
	})
}

func (pg *Page) renderCreateStudio(p design.Palette, s *shell.Shell) {
	myui.Column().
		Label("media-create-studio").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(10),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				pInp := design.TextField(pg.PromptInput, locales.MediaPromptSpeechScriptOr(), p)
				pInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				vInp := design.TextField(pg.VoiceInput, locales.MediaVoiceId(), p)
				vInp.Style(style.Width(116), style.Height(30))
				fInp := design.TextField(pg.PathInput, locales.MediaFilePathOrAttachment(), p)
				fInp.Style(style.Width(210), style.Height(30))
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				promptOf := func(fallback string) string {
					if v := strings.TrimSpace(pg.PromptInput.Get()); v != "" {
						return v
					}
					return fallback
				}
				voiceOf := func() string {
					if v := strings.TrimSpace(pg.VoiceInput.Get()); v != "" {
						return v
					}
					return "alloy"
				}
				pathOf := func() string {
					if v := strings.TrimSpace(pg.PathInput.Get()); v != "" {
						return v
					}
					return "sample-input"
				}

				design.ActionButtonWithIcon("image", locales.MediaGenerateImage(), design.ButtonPrimary, p).OnClick(func() {
					req := protocol.MediaImageRequest{
						Id:     pg.nextID("img"),
						Prompt: promptOf("Papertrails workshop illustration"),
						Format: protocol.MediaImageFormatText,
						Width:  1024,
						Height: 1024,
					}
					pg.callOp(s, protocol.EndpointMediaImageCreate.Op(), req, locales.MediaImageJobSubmitted())
				})

				design.ActionButtonWithIcon("call", locales.MediaGenerateSpeech(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeechRequest{
						Id:         pg.nextID("tts"),
						Text:       promptOf("Hello from VibeValley"),
						Voice:      voiceOf(),
						Format:     protocol.MediaAudioFormatMp3,
						Connection: "default",
						Revision:   1,
					}
					pg.callOp(s, protocol.EndpointMediaSpeechCreate.Op(), req, locales.MediaSpeechJobSubmitted())
				})

				design.ActionButtonWithIcon("audio", locales.MediaDialogue(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeakersRequest{
						Id:         pg.nextID("dlg"),
						Connection: "default",
						Revision:   1,
						Speakers:   []protocol.MediaSpeakersRequestSpeakers{{Id: "s1", Voice: voiceOf()}},
						Segments:   []protocol.MediaSpeakersRequestSegments{{Speaker: "s1", Text: promptOf("Welcome to VibeValley")}},
						Format:     protocol.MediaAudioFormatMp3,
					}
					pg.callOp(s, protocol.EndpointMediaDialogueCreate.Op(), req, locales.MediaDialogueJobSubmitted())
				})

				design.ActionButton(locales.MediaDesignVoice(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaVoiceDesignRequest{
						Id:          pg.nextID("vd"),
						Connection:  "default",
						Revision:    1,
						Text:        promptOf("Warm studio narrator"),
						Instruction: promptOf("Calm clear timber"),
						Format:      protocol.MediaAudioFormatWav,
					}
					pg.callOp(s, protocol.EndpointMediaVoiceDesignCreate.Op(), req, locales.MediaVoiceDesignJobSubmitted())
				})

				design.ActionButton(locales.MediaCloneVoice(), design.ButtonSecondary, p).OnClick(func() {
					name := voiceOf()
					req := protocol.MediaCloneRequest{
						Id:         pg.nextID("clone"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
						Name:       &name,
					}
					pg.callOp(s, protocol.EndpointMediaCloneCreate.Op(), req, locales.MediaVoiceCloneJobSubmitted())
				})

				design.ActionButton(locales.MediaTranscribe(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaTranscriptionRequest{
						Id:         pg.nextID("asr"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
					}
					pg.callOp(s, protocol.EndpointMediaTranscriptionCreate.Op(), req, locales.MediaTranscriptionJobSubmitted())
				})

				design.ActionButtonWithIcon("understand", locales.MediaUnderstand(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingRequest{
						Id:              pg.nextID("und"),
						Prompt:          promptOf("Summarize key frames"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
					}
					pg.callOp(s, protocol.EndpointMediaUnderstandingCreate.Op(), req, locales.MediaUnderstandingJobSubmitted())
				})

				design.ActionButton(locales.MediaAuthorizeUpload(), design.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingAuthorizationRequest{
						Id:              pg.nextID("und-auth"),
						Prompt:          promptOf("Analyze uploaded media"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
						Channel:         "general",
					}
					pg.callOp(s, protocol.EndpointMediaUnderstandingAuthorize.Op(), req, locales.MediaUnderstandingUploadAuthorized())
				})

				design.ActionButton(locales.MediaAddToLibrary(), design.ButtonSecondary, p).OnClick(func() {
					pth := pathOf()
					req := protocol.LibraryAddRequest{Path: &pth}
					pg.callOp(s, protocol.EndpointLibraryItemAdd.Op(), req, locales.MediaAddedToLibrary())
				})

				design.ActionButton(locales.MediaAdoptInput(), design.ButtonGhost, p).OnClick(func() {
					req := protocol.MediaInputAdoptInput{Attachment: pathOf()}
					pg.callOp(s, protocol.EndpointMediaInputAdopt.Op(), req, locales.MediaAttachmentAdoptedAsMedia())
				})
			})
		})
}

func (pg *Page) renderInspector(p design.Palette, s *shell.Shell, selected *jobViewRow) {
	myui.Column().
		Label("media-inspector").
		TrackScroll(s.ScrollState("media:inspector")).
		Style(
			style.Width(284),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			design.Text(locales.MediaInspector(), design.RoleHeading, p)
			design.Divider(p)

			if selected == nil {
				design.Text(locales.MediaSelectAMediaJob(), design.RoleMuted, p, style.TextColor(p.Faint))
				return
			}

			badgeText, badgeTone := statusBadge(selected.Phase)
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Tag(statusDisplay(badgeText), badgeTone, p)
				design.Tag(selected.KindLabel, design.TagToneNeutral, p)
			})

			myui.Column().
				Style(
					style.Padding(12),
					style.Gap(10),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					inspectorField(p, locales.MediaJobId(), selected.ID)
					inspectorField(p, locales.MediaPrompt(), selected.Prompt)
					inspectorField(p, locales.CommonModel(), selected.Model)
					inspectorField(p, locales.MediaConnection(), selected.Connection)
					inspectorField(p, locales.MediaSource(), selected.Source)
					inspectorField(p, locales.MediaOutput(), selected.DetailSummary)
					if selected.PhaseText != "" {
						inspectorField(p, locales.MediaPhaseDetail(), selected.PhaseText)
					}
				})

			if s.Disconnected() {
				return
			}
			jobID := selected.ID
			jobPrompt := selected.Prompt
			if jobPrompt == "" {
				jobPrompt = jobID
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				design.ActionButton(locales.MediaDownload(), design.ButtonSecondary, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaJobDownload.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaDownloadTriggered())
				})
				design.ActionButton(locales.MediaCancelJob(), design.ButtonSecondary, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaJobCancel.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaJobCanceled())
				})
				design.ActionButton(locales.MediaPreviewRelease(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaJobPreviewRelease.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaReleasePreviewReady())
				})
				design.ActionButton(locales.MediaRelease(), design.ButtonSecondary, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaJobRelease.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaJobReleased())
				})
				design.ActionButton(locales.MediaResumeAudio(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaAudioResume.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioJobResumed())
				})
				design.ActionButton(locales.MediaPreviewAudioCleanup(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaAudioPreviewCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioCleanupPreviewReady())
				})
				design.ActionButton(locales.MediaCleanupAudio(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaAudioCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioCleanedUp())
				})
				design.ActionButton(locales.MediaResumeSpeech(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaSpeechResume.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaSpeechResumed())
				})
				design.ActionButton(locales.MediaCleanupUnderstanding(), design.ButtonGhost, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointMediaUnderstandingCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaUnderstandingCleanedUp())
				})
				design.ActionButtonWithIcon("chat", locales.MediaShareToChannel(), design.ButtonSecondary, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
						Id:   "general",
						Text: fmt.Sprintf("分享媒体素材 %s：%s", jobID, jobPrompt),
					}, locales.MediaSharedToGeneral())
				})
				design.ActionButtonWithIcon("notes", locales.MediaSaveNote(), design.ButtonSecondary, p).OnClick(func() {
					md := fmt.Sprintf("# %s\n\n- Job: `%s`\n- Summary: %s\n", jobPrompt, jobID, selected.DetailSummary)
					pg.callOp(s, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{
						Title:    jobPrompt,
						NoteType: protocol.NoteTypeMedia,
						Markdown: &md,
					}, locales.MediaSavedAsMediaNote())
				})
				design.ActionButton(locales.MediaDeleteItem(), design.ButtonDanger, p).OnClick(func() {
					pg.callOp(s, protocol.EndpointLibraryItemDelete.Op(), protocol.LibraryItemDeleteInput{Id: jobID}, locales.MediaDeletedFromLibrary())
				})
			})

			if selected.Problem != "" {
				myui.Column().Style(style.Gap(4), style.Padding(10), style.Background(p.BadSoft), style.Radius(design.DefaultRadii.MD)).Children(func() {
					myui.Text(locales.MediaProblem()).Style(style.FontSize(design.DefaultTypography.SizeXS.Size), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Berry))
					myui.Text(selected.Problem).Style(style.FontSize(design.DefaultTypography.SizeXS.Size), style.TextColor(p.Ink))
				})
			}
		})
}

func inspectorField(p design.Palette, label, value string) {
	if value == "" {
		value = "—"
	}
	myui.Column().Style(style.Gap(2)).Children(func() {
		design.Text(label, design.RoleCaption, p)
		design.Text(value, design.RoleMuted, p, style.TextColor(p.Ink))
	})
}
