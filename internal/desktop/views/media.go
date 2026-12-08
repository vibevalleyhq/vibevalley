package views

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func init() {
	RegisterMediaView(renderMediaView)
}

type mediaFilterKind string

const (
	mediaFilterAll           mediaFilterKind = "all"
	mediaFilterImage         mediaFilterKind = "image"
	mediaFilterAudio         mediaFilterKind = "audio"
	mediaFilterSpeech        mediaFilterKind = "speech"
	mediaFilterUnderstanding mediaFilterKind = "understanding"
)

type mediaViewMode string

const (
	mediaViewGrid mediaViewMode = "grid"
	mediaViewList mediaViewMode = "list"
)

type mediaViewState struct {
	mu            sync.Mutex
	rev           *myui.Signal[uint64]
	Mode          mediaViewMode
	Filter        mediaFilterKind
	Search        *myui.Signal[string]
	SelectedJobID string
	StudioOpen    bool
	PromptInput   *myui.Signal[string]
	VoiceInput    *myui.Signal[string]
	PathInput     *myui.Signal[string]
	LastStatus    string
	LastJobSeq    int64
}

func (st *mediaViewState) bump(s *shell.Shell) {
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil {
		s.Bump()
	}
}

var (
	mediaStateMu sync.Mutex
	mediaStates  = make(map[*Workbench]*mediaViewState)
)

func mediaStateFor(w *Workbench) *mediaViewState {
	mediaStateMu.Lock()
	defer mediaStateMu.Unlock()
	if st, ok := mediaStates[w]; ok {
		return st
	}
	st := &mediaViewState{
		rev:         myui.NewSignal(uint64(0)),
		Mode:        mediaViewGrid,
		Filter:      mediaFilterAll,
		Search:      myui.NewSignal(""),
		PromptInput: myui.NewSignal(""),
		VoiceInput:  myui.NewSignal("alloy"),
		PathInput:   myui.NewSignal(""),
	}
	mediaStates[w] = st
	return st
}

// mediaJobViewRow normalizes all 4 MediaJob union variants into a flat UI view model.
type mediaJobViewRow struct {
	ID               string
	Category         mediaFilterKind
	KindLabel        string
	KindIcon         string
	Prompt           string
	Model            string
	Connection       string
	Phase            string
	PhaseText        string
	Problem          string
	Source           string
	DetailSummary    string
	CanCancel        bool
	CanRetryDownload bool
	CreatedAt        int64
	UpdatedAt        int64
}

func flattenMediaJob(job protocol.MediaJob) (mediaJobViewRow, bool) {
	switch {
	case job.Image != nil:
		j := job.Image
		detail := "图像素材"
		if j.Attachment != nil && j.Attachment.Name != "" {
			detail = j.Attachment.Name
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterImage,
			KindLabel:        "图像",
			KindIcon:         "image",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Audio != nil:
		j := job.Audio
		detail := "音频 (" + string(j.Kind) + ")"
		if j.Format != nil {
			detail += " · " + string(*j.Format)
		}
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterAudio,
			KindLabel:        "音频",
			KindIcon:         "audio",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Speech != nil:
		j := job.Speech
		detail := fmt.Sprintf("音色 %s · %s", j.Voice, j.Format)
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterSpeech,
			KindLabel:        "语音",
			KindIcon:         "call",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			CanCancel:        j.CanCancel,
			CanRetryDownload: j.CanRetryDownload,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	case job.Understanding != nil:
		j := job.Understanding
		detail := fmt.Sprintf("%d 项输入 · 清理 %s", len(j.Inputs), j.Cleanup)
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterUnderstanding,
			KindLabel:        "多模态理解",
			KindIcon:         "understand",
			Prompt:           j.Prompt,
			Model:            j.Model,
			Connection:       j.Connection,
			Phase:            string(j.Phase),
			PhaseText:        j.PhaseText,
			Problem:          j.Problem,
			Source:           string(j.Source.Kind),
			DetailSummary:    detail,
			CanCancel:        j.CanCancel,
			CanRetryDownload: false,
			CreatedAt:        j.CreatedAt,
			UpdatedAt:        j.UpdatedAt,
		}, true
	default:
		return mediaJobViewRow{}, false
	}
}

// mediaStatusBadge maps all 11 media job states (8 MediaPhase + 3 MediaUnderstandingPhase)
// to canonical labels and semantic TagTones.
func mediaStatusBadge(phase string) (string, components.TagTone) {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case string(protocol.MediaUnderstandingPhaseAuthorized):
		return "Authorized", components.TagToneInfo
	case string(protocol.MediaPhaseQueued):
		return "Queued", components.TagToneNeutral
	case string(protocol.MediaUnderstandingPhaseUploading):
		return "Uploading", components.TagToneInfo
	case string(protocol.MediaPhaseGenerating):
		return "Generating", components.TagToneWait
	case string(protocol.MediaPhaseDownloading):
		return "Downloading", components.TagToneInfo
	case string(protocol.MediaPhaseReady):
		return "Ready", components.TagToneOk
	case string(protocol.MediaUnderstandingPhaseIncomplete):
		return "Incomplete", components.TagToneWait
	case string(protocol.MediaPhaseFailed):
		return "Failed", components.TagToneBad
	case string(protocol.MediaPhaseDownloadFailed):
		return "Download Failed", components.TagToneBad
	case string(protocol.MediaPhaseCanceled):
		return "Canceled", components.TagToneNeutral
	case string(protocol.MediaPhaseUnknown):
		return "Unknown", components.TagToneWait
	default:
		return "Unknown", components.TagToneWait
	}
}

func mediaStatusDisplay(_ *shell.Shell, canonical string) string {
	switch canonical {
	case "Authorized":
		return locales.MediaStatusAuthorized()
	case "Queued":
		return locales.MediaStatusQueued()
	case "Uploading":
		return locales.MediaStatusUploading()
	case "Generating":
		return locales.MediaStatusGenerating()
	case "Downloading":
		return locales.MediaStatusDownloading()
	case "Ready":
		return locales.MediaStatusReady()
	case "Incomplete":
		return locales.MediaStatusIncomplete()
	case "Failed":
		return locales.MediaStatusFailed()
	case "Download Failed":
		return locales.MediaStatusDownloadFailed()
	case "Canceled":
		return locales.MediaStatusCanceled()
	default:
		return locales.MediaStatusUnknown()
	}
}

func mediaCardAccent(p components.Palette, cat mediaFilterKind) style.Color {
	switch cat {
	case mediaFilterImage:
		return p.OkSoft
	case mediaFilterAudio:
		return p.WarnSoft
	case mediaFilterSpeech:
		return p.InfoSoft
	default:
		return p.VioletSoft
	}
}

type mediaSegOption struct {
	ID    string
	Label string
	Text  string
}

func renderMediaSegmented(p components.Palette, activeID string, opts []mediaSegOption, onPick func(string)) {
	segOpts := make([]components.SegmentedOption, len(opts))
	for i, o := range opts {
		segOpts[i] = components.SegmentedOption{
			ID:        o.ID,
			Label:     o.Text,
			TestLabel: o.Label,
		}
	}
	components.SegmentedControl(segOpts, activeID, onPick, p)
}

// renderMediaView renders the /media Media Library view in crisp Papertrails Warm Light / Dark style.
func renderMediaView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := mediaStateFor(w)
	_ = st.rev.Get()

	ops := s.Bridge.Ops()
	summary := ops.MediaSummary
	var rawJobs []protocol.MediaJob
	if ops.Media != nil {
		rawJobs = *ops.Media
	}

	allRows := make([]mediaJobViewRow, 0, len(rawJobs))
	for _, j := range rawJobs {
		if row, ok := flattenMediaJob(j); ok {
			allRows = append(allRows, row)
		}
	}

	st.mu.Lock()
	mode := st.Mode
	filter := st.Filter
	query := strings.ToLower(strings.TrimSpace(st.Search.Get()))
	selectedID := st.SelectedJobID
	st.mu.Unlock()

	filtered := make([]mediaJobViewRow, 0, len(allRows))
	for _, r := range allRows {
		if filter != mediaFilterAll && r.Category != filter {
			continue
		}
		if query != "" {
			hay := strings.ToLower(r.ID + " " + r.Prompt + " " + r.Model + " " + r.KindLabel + " " + r.Phase)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		filtered = append(filtered, r)
	}

	var selectedRow *mediaJobViewRow
	for i := range filtered {
		if filtered[i].ID == selectedID {
			selectedRow = &filtered[i]
			break
		}
	}
	if selectedRow == nil && len(filtered) > 0 {
		selectedRow = &filtered[0]
		st.mu.Lock()
		st.SelectedJobID = selectedRow.ID
		st.mu.Unlock()
	}

	myui.Column().
		Label("media-library-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px Papertrails toolbar with windowDrag
			myui.Row().
				Label("media-filter-bar").
				DragWindow().
				Style(
					style.Height(44),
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
					// Left: title + segmented filter + search
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.Icon("media", 14, p.Accent)
						myui.Text(locales.MediaMediaLibrary()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						renderMediaSegmented(p, string(filter), []mediaSegOption{
							{ID: string(mediaFilterAll), Label: "media-filter-all", Text: locales.CommonAll()},
							{ID: string(mediaFilterImage), Label: "media-filter-image", Text: locales.MediaImage()},
							{ID: string(mediaFilterAudio), Label: "media-filter-audio", Text: locales.MediaAudio()},
							{ID: string(mediaFilterSpeech), Label: "media-filter-speech", Text: locales.MediaSpeech()},
							{ID: string(mediaFilterUnderstanding), Label: "media-filter-understanding", Text: locales.MediaUnderstand2()},
						}, func(id string) {
							st.mu.Lock()
							st.Filter = mediaFilterKind(id)
							st.mu.Unlock()
							st.bump(s)
						})
						myui.Box().Style(style.Width(190), style.NoShrink(true)).Children(func() {
							components.SearchFieldWithHint(st.Search, locales.MediaSearchMediaJobs(), "", p)
						})
					})

					// Right: create studio toggle + MOSS verify + active job badge + Grid/List toggle
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						st.mu.Lock()
						studioOpen := st.StudioOpen
						st.mu.Unlock()
						components.ActionButtonWithIcon("add", locales.MediaCreateMedia(), components.ButtonPrimary, p).OnClick(func() {
							st.mu.Lock()
							st.StudioOpen = !studioOpen
							st.mu.Unlock()
							st.bump(s)
						})
						components.ActionButtonWithIcon("call", locales.MediaVerifyMoss(), components.ButtonSecondary, p).OnClick(func() {
							mediaCallOp(s, st, protocol.EndpointVoiceMossVerify.Op(), nil, locales.MediaMossVoiceVerificationRequested())
						})
						if summary.ActiveCount > 0 {
							components.Tag(fmt.Sprintf("%d %s", summary.ActiveCount, locales.MediaActive()), components.TagToneWait, p)
						}
						renderMediaSegmented(p, string(mode), []mediaSegOption{
							{ID: string(mediaViewGrid), Label: "media-mode-grid", Text: locales.MediaGrid()},
							{ID: string(mediaViewList), Label: "media-mode-list", Text: locales.CommonList()},
						}, func(id string) {
							st.mu.Lock()
							st.Mode = mediaViewMode(id)
							st.mu.Unlock()
							st.bump(s)
						})
					})
				})

			st.mu.Lock()
			studioOpen := st.StudioOpen
			lastStatus := st.LastStatus
			st.mu.Unlock()
			if studioOpen {
				renderMediaCreateStudio(p, s, st)
			}
			if lastStatus != "" {
				components.NoticeStrip("info", lastStatus, locales.CommonDismiss(), components.TagToneInfo, func() {
					st.mu.Lock()
					st.LastStatus = ""
					st.mu.Unlock()
					st.bump(s)
				}, p)
			}

			// Main content + warm sidebar detail inspector split
			myui.Row().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
				myui.Column().
					Label("media-items-pane").
					Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).
					Children(func() {
						if len(filtered) == 0 {
							myui.Column().
								Label("media-empty-state").
								Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).
								Children(func() {
									components.Icon("media", 26, p.Faint)
									myui.Text(locales.MediaNoMediaJobsMatch()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.TextColor(p.Muted),
									)
								})
							return
						}
						components.ScrollContainer(p, func() {
							if mode == mediaViewGrid {
								renderMediaGrid(p, s, st, filtered, selectedRow)
							} else {
								renderMediaList(p, s, st, filtered, selectedRow)
							}
						})
					})

				renderMediaInspector(p, s, st, selectedRow)
			})
		})
}

func renderMediaGrid(
	p components.Palette,
	s *shell.Shell,
	st *mediaViewState,
	rows []mediaJobViewRow,
	selected *mediaJobViewRow,
) {
	myui.Row().Label("media-grid").Style(style.Gap(12), style.Wrap(true)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			border := p.Line
			if isSel {
				border = p.Accent
			}
			badgeText, badgeTone := mediaStatusBadge(cur.Phase)
			previewBg := mediaCardAccent(p, cur.Category)

			myui.Column().
				Label("media-card-"+cur.ID).
				Style(
					style.Width(232),
					style.Background(p.Card),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(components.DefaultRadii.LG),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
					style.Overflow(style.Clip),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					st.mu.Lock()
					st.SelectedJobID = cur.ID
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					// Soft Papertrails category preview band
					myui.Row().
						Style(
							style.Height(58),
							style.PaddingX(12),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Background(previewBg),
						).
						Children(func() {
							components.Icon(cur.KindIcon, 22, p.Muted)
							components.Tag(mediaStatusDisplay(s, badgeText), badgeTone, p)
						})

					myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
						prompt := cur.Prompt
						if prompt == "" {
							prompt = cur.ID
						}
						myui.Text(prompt).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeSM.Size),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							myui.Text(cur.Model).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
							components.PillBadge(cur.KindLabel, p)
						})
					})
				})
		}
	})
}

func renderMediaList(
	p components.Palette,
	s *shell.Shell,
	st *mediaViewState,
	rows []mediaJobViewRow,
	selected *mediaJobViewRow,
) {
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
			badgeText, badgeTone := mediaStatusBadge(cur.Phase)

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
					style.Radius(components.DefaultRadii.MD),
					style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 3, Color: p.Float}),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					st.mu.Lock()
					st.SelectedJobID = cur.ID
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.Icon(cur.KindIcon, 14, p.Muted)
						components.PillBadge(cur.KindLabel, p)
						myui.Text(cur.Prompt).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(components.DefaultTypography.SizeSM.Size),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
					})
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						myui.Text(cur.Model).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Faint),
						)
						components.Tag(mediaStatusDisplay(s, badgeText), badgeTone, p)
					})
				})
		}
	})
}

func mediaNextID(st *mediaViewState, prefix string) string {
	st.mu.Lock()
	st.LastJobSeq++
	seq := st.LastJobSeq
	st.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixMilli(), seq)
}

func mediaCallOp(s *shell.Shell, st *mediaViewState, op string, payload any, okMsg string) {
	status := okMsg
	if s != nil && s.Bridge != nil {
		if _, err := s.Bridge.Call(context.Background(), op, payload); err != nil {
			status = op + ": " + err.Error()
		}
	}
	st.mu.Lock()
	st.LastStatus = status
	st.mu.Unlock()
	st.bump(s)
}

func renderMediaCreateStudio(p components.Palette, s *shell.Shell, st *mediaViewState) {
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
				pInp := components.TextField(st.PromptInput, locales.MediaPromptSpeechScriptOr(), p)
				pInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				vInp := components.TextField(st.VoiceInput, locales.MediaVoiceId(), p)
				vInp.Style(style.Width(116), style.Height(30))
				fInp := components.TextField(st.PathInput, locales.MediaFilePathOrAttachment(), p)
				fInp.Style(style.Width(210), style.Height(30))
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				promptOf := func(fallback string) string {
					if v := strings.TrimSpace(st.PromptInput.Get()); v != "" {
						return v
					}
					return fallback
				}
				voiceOf := func() string {
					if v := strings.TrimSpace(st.VoiceInput.Get()); v != "" {
						return v
					}
					return "alloy"
				}
				pathOf := func() string {
					if v := strings.TrimSpace(st.PathInput.Get()); v != "" {
						return v
					}
					return "sample-input"
				}

				components.ActionButtonWithIcon("image", locales.MediaGenerateImage(), components.ButtonPrimary, p).OnClick(func() {
					req := protocol.MediaImageRequest{
						Id:     mediaNextID(st, "img"),
						Prompt: promptOf("Papertrails workshop illustration"),
						Format: protocol.MediaImageFormatText,
						Width:  1024,
						Height: 1024,
					}
					mediaCallOp(s, st, protocol.EndpointMediaImageCreate.Op(), req, locales.MediaImageJobSubmitted())
				})

				components.ActionButtonWithIcon("call", locales.MediaGenerateSpeech(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeechRequest{
						Id:         mediaNextID(st, "tts"),
						Text:       promptOf("Hello from VibeValley"),
						Voice:      voiceOf(),
						Format:     protocol.MediaAudioFormatMp3,
						Connection: "default",
						Revision:   1,
					}
					mediaCallOp(s, st, protocol.EndpointMediaSpeechCreate.Op(), req, locales.MediaSpeechJobSubmitted())
				})

				components.ActionButtonWithIcon("audio", locales.MediaDialogue(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeakersRequest{
						Id:         mediaNextID(st, "dlg"),
						Connection: "default",
						Revision:   1,
						Speakers:   []protocol.MediaSpeakersRequestSpeakers{{Id: "s1", Voice: voiceOf()}},
						Segments:   []protocol.MediaSpeakersRequestSegments{{Speaker: "s1", Text: promptOf("Welcome to VibeValley")}},
						Format:     protocol.MediaAudioFormatMp3,
					}
					mediaCallOp(s, st, protocol.EndpointMediaDialogueCreate.Op(), req, locales.MediaDialogueJobSubmitted())
				})

				components.ActionButton(locales.MediaDesignVoice(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaVoiceDesignRequest{
						Id:          mediaNextID(st, "vd"),
						Connection:  "default",
						Revision:    1,
						Text:        promptOf("Warm studio narrator"),
						Instruction: promptOf("Calm clear timber"),
						Format:      protocol.MediaAudioFormatWav,
					}
					mediaCallOp(s, st, protocol.EndpointMediaVoiceDesignCreate.Op(), req, locales.MediaVoiceDesignJobSubmitted())
				})

				components.ActionButton(locales.MediaCloneVoice(), components.ButtonSecondary, p).OnClick(func() {
					name := voiceOf()
					req := protocol.MediaCloneRequest{
						Id:         mediaNextID(st, "clone"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
						Name:       &name,
					}
					mediaCallOp(s, st, protocol.EndpointMediaCloneCreate.Op(), req, locales.MediaVoiceCloneJobSubmitted())
				})

				components.ActionButton(locales.MediaTranscribe(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaTranscriptionRequest{
						Id:         mediaNextID(st, "asr"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
					}
					mediaCallOp(s, st, protocol.EndpointMediaTranscriptionCreate.Op(), req, locales.MediaTranscriptionJobSubmitted())
				})

				components.ActionButtonWithIcon("understand", locales.MediaUnderstand(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingRequest{
						Id:              mediaNextID(st, "und"),
						Prompt:          promptOf("Summarize key frames"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
					}
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingCreate.Op(), req, locales.MediaUnderstandingJobSubmitted())
				})

				components.ActionButton(locales.MediaAuthorizeUpload(), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingAuthorizationRequest{
						Id:              mediaNextID(st, "und-auth"),
						Prompt:          promptOf("Analyze uploaded media"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
						Channel:         "general",
					}
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingAuthorize.Op(), req, locales.MediaUnderstandingUploadAuthorized())
				})

				components.ActionButton(locales.MediaAddToLibrary(), components.ButtonSecondary, p).OnClick(func() {
					pth := pathOf()
					req := protocol.LibraryAddRequest{Path: &pth}
					mediaCallOp(s, st, protocol.EndpointLibraryItemAdd.Op(), req, locales.MediaAddedToLibrary())
				})

				components.ActionButton(locales.MediaAdoptInput(), components.ButtonGhost, p).OnClick(func() {
					req := protocol.MediaInputAdoptInput{Attachment: pathOf()}
					mediaCallOp(s, st, protocol.EndpointMediaInputAdopt.Op(), req, locales.MediaAttachmentAdoptedAsMedia())
				})
			})
		})
}

func renderMediaInspector(p components.Palette, s *shell.Shell, st *mediaViewState, selected *mediaJobViewRow) {
	myui.Column().
		Label("media-inspector").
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
			myui.Text(locales.MediaInspector()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeBase.Size),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
			components.Divider(p)

			if selected == nil {
				myui.Text(locales.MediaSelectAMediaJob()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(components.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Faint),
				)
				return
			}

			badgeText, badgeTone := mediaStatusBadge(selected.Phase)
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Tag(mediaStatusDisplay(s, badgeText), badgeTone, p)
				components.PillBadge(selected.KindLabel, p)
			})

			myui.Column().
				Style(
					style.Padding(12),
					style.Gap(10),
					style.Radius(components.DefaultRadii.MD),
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

			// Real lifecycle, cleanup, library, channel-share & save-to-note actions
			jobID := selected.ID
			jobPrompt := selected.Prompt
			if jobPrompt == "" {
				jobPrompt = jobID
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton(locales.MediaDownload(), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobDownload.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaDownloadTriggered())
				})
				components.ActionButton(locales.MediaCancelJob(), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobCancel.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaJobCanceled())
				})
				components.ActionButton(locales.MediaPreviewRelease(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobPreviewRelease.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaReleasePreviewReady())
				})
				components.ActionButton(locales.MediaRelease(), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobRelease.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaJobReleased())
				})
				components.ActionButton(locales.MediaResumeAudio(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioResume.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioJobResumed())
				})
				components.ActionButton(locales.MediaPreviewAudioCleanup(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioPreviewCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioCleanupPreviewReady())
				})
				components.ActionButton(locales.MediaCleanupAudio(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaAudioCleanedUp())
				})
				components.ActionButton(locales.MediaResumeSpeech(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaSpeechResume.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaSpeechResumed())
				})
				components.ActionButton(locales.MediaCleanupUnderstanding(), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, locales.MediaUnderstandingCleanedUp())
				})
				components.ActionButtonWithIcon("chat", locales.MediaShareToChannel(), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
						Id:   "general",
						Text: fmt.Sprintf("分享媒体素材 %s：%s", jobID, jobPrompt),
					}, locales.MediaSharedToGeneral())
				})
				components.ActionButtonWithIcon("notes", locales.MediaSaveNote(), components.ButtonSecondary, p).OnClick(func() {
					md := fmt.Sprintf("# %s\n\n- Job: `%s`\n- Summary: %s\n", jobPrompt, jobID, selected.DetailSummary)
					mediaCallOp(s, st, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{
						Title:    jobPrompt,
						NoteType: protocol.NoteTypeMedia,
						Markdown: &md,
					}, locales.MediaSavedAsMediaNote())
				})
				components.ActionButton(locales.MediaDeleteItem(), components.ButtonDanger, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointLibraryItemDelete.Op(), protocol.LibraryItemDeleteInput{Id: jobID}, locales.MediaDeletedFromLibrary())
				})
			})

			if selected.Problem != "" {
				myui.Column().Style(style.Gap(4), style.Padding(10), style.Background(p.BadSoft), style.Radius(components.DefaultRadii.MD)).Children(func() {
					myui.Text(locales.MediaProblem()).Style(style.FontSize(components.DefaultTypography.SizeXS.Size), style.FontWeight(500), style.TextColor(p.Berry))
					myui.Text(selected.Problem).Style(style.FontSize(components.DefaultTypography.SizeXS.Size), style.TextColor(p.Ink))
				})
			}
		})
}

func inspectorField(p components.Palette, label, value string) {
	if value == "" {
		value = "—"
	}
	myui.Column().Style(style.Gap(2)).Children(func() {
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(11),
			style.TextColor(p.Faint),
		)
		myui.Text(value).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeXS.Size),
			style.TextColor(p.Ink),
		)
	})
}
