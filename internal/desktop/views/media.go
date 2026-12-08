package views

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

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

func mediaStatusDisplay(s *shell.Shell, canonical string) string {
	if nfIsEn(s) {
		return canonical
	}
	switch canonical {
	case "Authorized":
		return "已授权"
	case "Queued":
		return "排队中"
	case "Uploading":
		return "上传中"
	case "Generating":
		return "生成中"
	case "Downloading":
		return "下载中"
	case "Ready":
		return "已完成"
	case "Incomplete":
		return "未完整"
	case "Failed":
		return "失败"
	case "Download Failed":
		return "下载失败"
	case "Canceled":
		return "已取消"
	default:
		return "未知"
	}
}

func mediaCardAccent(p components.Palette, cat mediaFilterKind) style.Color {
	if p.Dark {
		switch cat {
		case mediaFilterImage:
			return style.RGB(0x25, 0x35, 0x1E)
		case mediaFilterAudio:
			return style.RGB(0x36, 0x2B, 0x18)
		case mediaFilterSpeech:
			return style.RGB(0x1E, 0x2D, 0x3D)
		default:
			return style.RGB(0x2D, 0x24, 0x38)
		}
	}
	switch cat {
	case mediaFilterImage:
		return style.RGB(0xEC, 0xF3, 0xE4)
	case mediaFilterAudio:
		return style.RGB(0xFD, 0xF3, 0xDD)
	case mediaFilterSpeech:
		return style.RGB(0xEB, 0xF3, 0xFC)
	default:
		return style.RGB(0xF3, 0xEE, 0xFA)
	}
}

// renderMediaView renders the /media Media Library view in crisp Papertrails Warm Light / Dark style.
func renderMediaView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	c := nfColors(p)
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
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.warmPageBg)).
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
					style.Background(c.canvasBg),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					// Left: title + segmented filter + search
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.Icon("media", 14, c.accent)
						myui.Text(nfTr(s, "素材库", "Media Library")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(c.ink),
							style.NoWrap(true),
						)
						nfSegmentedControl(c, string(filter), []nfSegOption{
							{ID: string(mediaFilterAll), Label: "media-filter-all", Text: nfTr(s, "全部", "All")},
							{ID: string(mediaFilterImage), Label: "media-filter-image", Text: nfTr(s, "图像", "Image")},
							{ID: string(mediaFilterAudio), Label: "media-filter-audio", Text: nfTr(s, "音频", "Audio")},
							{ID: string(mediaFilterSpeech), Label: "media-filter-speech", Text: nfTr(s, "语音", "Speech")},
							{ID: string(mediaFilterUnderstanding), Label: "media-filter-understanding", Text: nfTr(s, "理解", "Understand")},
						}, func(id string) {
							st.mu.Lock()
							st.Filter = mediaFilterKind(id)
							st.mu.Unlock()
							st.bump(s)
						})
						nfCleanSearchInput(c, st.Search, nfTr(s, "搜索提示词、模型...", "Search media jobs..."), 190)
					})

					// Right: create studio toggle + MOSS verify + active job badge + Grid/List toggle
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						st.mu.Lock()
						studioOpen := st.StudioOpen
						st.mu.Unlock()
						components.ActionButtonWithIcon("add", nfTr(s, "新建素材", "Create Media"), components.ButtonPrimary, p).OnClick(func() {
							st.mu.Lock()
							st.StudioOpen = !studioOpen
							st.mu.Unlock()
							st.bump(s)
						})
						components.ActionButtonWithIcon("call", nfTr(s, "校验语音", "Verify MOSS"), components.ButtonSecondary, p).OnClick(func() {
							mediaCallOp(s, st, protocol.EndpointVoiceMossVerify.Op(), nil, nfTr(s, "已触发 MOSS 语音服务校验", "MOSS voice verification requested"))
						})
						if summary.ActiveCount > 0 {
							components.Tag(fmt.Sprintf("%d %s", summary.ActiveCount, nfTr(s, "个运行中", "Active")), components.TagToneWait, p)
						}
						nfSegmentedControl(c, string(mode), []nfSegOption{
							{ID: string(mediaViewGrid), Label: "media-mode-grid", Text: nfTr(s, "网格", "Grid")},
							{ID: string(mediaViewList), Label: "media-mode-list", Text: nfTr(s, "列表", "List")},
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
				renderMediaCreateStudio(p, c, s, st)
			}
			if lastStatus != "" {
				components.NoticeStrip("info", lastStatus, nfTr(s, "关闭", "Dismiss"), components.TagToneInfo, func() {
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
					Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(16), style.Background(c.warmPageBg)).
					Children(func() {
						if len(filtered) == 0 {
							myui.Column().
								Label("media-empty-state").
								Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).
								Children(func() {
									components.Icon("media", 26, c.faint)
									myui.Text(nfTr(s, "当前筛选条件下没有媒体任务", "No media jobs match the active filter")).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.TextColor(c.muted),
									)
								})
							return
						}
						components.ScrollContainer(p, func() {
							if mode == mediaViewGrid {
								renderMediaGrid(p, c, s, st, filtered, selectedRow)
							} else {
								renderMediaList(p, c, s, st, filtered, selectedRow)
							}
						})
					})

				renderMediaInspector(p, c, s, st, selectedRow)
			})
		})
}

func renderMediaGrid(
	p components.Palette,
	c nfPalette,
	s *shell.Shell,
	st *mediaViewState,
	rows []mediaJobViewRow,
	selected *mediaJobViewRow,
) {
	myui.Row().Label("media-grid").Style(style.Gap(12), style.Wrap(true)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			border := c.border
			if isSel {
				border = c.accent
			}
			badgeText, badgeTone := mediaStatusBadge(cur.Phase)
			previewBg := mediaCardAccent(p, cur.Category)

			myui.Column().
				Label("media-card-"+cur.ID).
				Style(
					style.Width(232),
					style.Background(c.canvasBg),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(10),
					style.Shadow(c.cardShadow),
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
							components.Icon(cur.KindIcon, 22, c.muted)
							components.Tag(mediaStatusDisplay(s, badgeText), badgeTone, p)
						})

					myui.Column().Style(style.Padding(12), style.Gap(6)).Children(func() {
						prompt := cur.Prompt
						if prompt == "" {
							prompt = cur.ID
						}
						myui.Text(prompt).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(c.ink),
						)
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							myui.Text(cur.Model).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(c.muted),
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
	c nfPalette,
	s *shell.Shell,
	st *mediaViewState,
	rows []mediaJobViewRow,
	selected *mediaJobViewRow,
) {
	myui.Column().Label("media-list").Style(style.Grow(1), style.Gap(8)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			bg := c.canvasBg
			border := c.border
			if isSel {
				bg = c.activeRow
				border = c.accent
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
					style.Radius(8),
					style.Shadow(c.cardShadow),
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
						components.Icon(cur.KindIcon, 14, c.muted)
						components.PillBadge(cur.KindLabel, p)
						myui.Text(cur.Prompt).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(c.ink),
						)
					})
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						myui.Text(cur.Model).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(c.faint),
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

func renderMediaCreateStudio(p components.Palette, c nfPalette, s *shell.Shell, st *mediaViewState) {
	myui.Column().
		Label("media-create-studio").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(10),
			style.Background(c.sidebarBg),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(c.border),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				pInp := components.TextField(st.PromptInput, nfTr(s, "输入生图/语音/理解/转写提示词或脚本...", "Prompt, speech script, or instruction..."), p)
				pInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				vInp := components.TextField(st.VoiceInput, nfTr(s, "音色 ID", "Voice ID"), p)
				vInp.Style(style.Width(116), style.Height(30))
				fInp := components.TextField(st.PathInput, nfTr(s, "本地文件路径或附件 ID", "File path or attachment ID"), p)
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

				components.ActionButtonWithIcon("image", nfTr(s, "生成图像", "Generate Image"), components.ButtonPrimary, p).OnClick(func() {
					req := protocol.MediaImageRequest{
						Id:     mediaNextID(st, "img"),
						Prompt: promptOf("Papertrails workshop illustration"),
						Format: protocol.MediaImageFormatText,
						Width:  1024,
						Height: 1024,
					}
					mediaCallOp(s, st, protocol.EndpointMediaImageCreate.Op(), req, nfTr(s, "已提交图像生成任务", "Image job submitted"))
				})

				components.ActionButtonWithIcon("call", nfTr(s, "合成语音", "Generate Speech"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeechRequest{
						Id:         mediaNextID(st, "tts"),
						Text:       promptOf("Hello from VibeValley"),
						Voice:      voiceOf(),
						Format:     protocol.MediaAudioFormatMp3,
						Connection: "default",
						Revision:   1,
					}
					mediaCallOp(s, st, protocol.EndpointMediaSpeechCreate.Op(), req, nfTr(s, "已提交语音合成任务", "Speech job submitted"))
				})

				components.ActionButtonWithIcon("audio", nfTr(s, "多角色对话", "Dialogue"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaSpeakersRequest{
						Id:         mediaNextID(st, "dlg"),
						Connection: "default",
						Revision:   1,
						Speakers:   []protocol.MediaSpeakersRequestSpeakers{{Id: "s1", Voice: voiceOf()}},
						Segments:   []protocol.MediaSpeakersRequestSegments{{Speaker: "s1", Text: promptOf("Welcome to VibeValley")}},
						Format:     protocol.MediaAudioFormatMp3,
					}
					mediaCallOp(s, st, protocol.EndpointMediaDialogueCreate.Op(), req, nfTr(s, "已提交对话合成任务", "Dialogue job submitted"))
				})

				components.ActionButton(nfTr(s, "设计音色", "Design Voice"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaVoiceDesignRequest{
						Id:          mediaNextID(st, "vd"),
						Connection:  "default",
						Revision:    1,
						Text:        promptOf("Warm studio narrator"),
						Instruction: promptOf("Calm clear timber"),
						Format:      protocol.MediaAudioFormatWav,
					}
					mediaCallOp(s, st, protocol.EndpointMediaVoiceDesignCreate.Op(), req, nfTr(s, "已提交音色设计任务", "Voice design job submitted"))
				})

				components.ActionButton(nfTr(s, "克隆音色", "Clone Voice"), components.ButtonSecondary, p).OnClick(func() {
					name := voiceOf()
					req := protocol.MediaCloneRequest{
						Id:         mediaNextID(st, "clone"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
						Name:       &name,
					}
					mediaCallOp(s, st, protocol.EndpointMediaCloneCreate.Op(), req, nfTr(s, "已提交音色克隆任务", "Voice clone job submitted"))
				})

				components.ActionButton(nfTr(s, "音频转写", "Transcribe"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaTranscriptionRequest{
						Id:         mediaNextID(st, "asr"),
						Connection: "default",
						Revision:   1,
						Input:      pathOf(),
					}
					mediaCallOp(s, st, protocol.EndpointMediaTranscriptionCreate.Op(), req, nfTr(s, "已提交音频转写任务", "Transcription job submitted"))
				})

				components.ActionButtonWithIcon("understand", nfTr(s, "多模态理解", "Understand"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingRequest{
						Id:              mediaNextID(st, "und"),
						Prompt:          promptOf("Summarize key frames"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
					}
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingCreate.Op(), req, nfTr(s, "已提交多模态理解任务", "Understanding job submitted"))
				})

				components.ActionButton(nfTr(s, "授权上传", "Authorize Upload"), components.ButtonSecondary, p).OnClick(func() {
					req := protocol.MediaUnderstandingAuthorizationRequest{
						Id:              mediaNextID(st, "und-auth"),
						Prompt:          promptOf("Analyze uploaded media"),
						Inputs:          []string{pathOf()},
						Connection:      "default",
						Revision:        1,
						MaxOutputTokens: 1024,
						Channel:         "general",
					}
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingAuthorize.Op(), req, nfTr(s, "已授权理解上传", "Understanding upload authorized"))
				})

				components.ActionButton(nfTr(s, "入库素材", "Add to Library"), components.ButtonSecondary, p).OnClick(func() {
					pth := pathOf()
					req := protocol.LibraryAddRequest{Path: &pth}
					mediaCallOp(s, st, protocol.EndpointLibraryItemAdd.Op(), req, nfTr(s, "已添加至素材库", "Added to library"))
				})

				components.ActionButton(nfTr(s, "采纳输入", "Adopt Input"), components.ButtonGhost, p).OnClick(func() {
					req := protocol.MediaInputAdoptInput{Attachment: pathOf()}
					mediaCallOp(s, st, protocol.EndpointMediaInputAdopt.Op(), req, nfTr(s, "已采纳为媒体输入", "Attachment adopted as media input"))
				})
			})
		})
}

func renderMediaInspector(p components.Palette, c nfPalette, s *shell.Shell, st *mediaViewState, selected *mediaJobViewRow) {
	myui.Column().
		Label("media-inspector").
		Style(
			style.Width(284),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Background(c.sidebarBg),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(c.border),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			myui.Text(nfTr(s, "素材详情", "Inspector")).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13.5),
				style.FontWeight(600),
				style.TextColor(c.ink),
			)
			components.Divider(p)

			if selected == nil {
				myui.Text(nfTr(s, "点击左侧任务卡片查看详情。", "Select a media job to inspect details.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(c.faint),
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
					style.Radius(9),
					style.Background(c.canvasBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
				).
				Children(func() {
					inspectorField(c, nfTr(s, "任务编号", "Job ID"), selected.ID)
					inspectorField(c, nfTr(s, "提示词 / 描述", "Prompt"), selected.Prompt)
					inspectorField(c, nfTr(s, "模型", "Model"), selected.Model)
					inspectorField(c, nfTr(s, "连接通道", "Connection"), selected.Connection)
					inspectorField(c, nfTr(s, "来源", "Source"), selected.Source)
					inspectorField(c, nfTr(s, "输出摘要", "Output"), selected.DetailSummary)
					if selected.PhaseText != "" {
						inspectorField(c, nfTr(s, "阶段说明", "Phase Detail"), selected.PhaseText)
					}
				})

			// Real lifecycle, cleanup, library, channel-share & save-to-note actions
			jobID := selected.ID
			jobPrompt := selected.Prompt
			if jobPrompt == "" {
				jobPrompt = jobID
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton(nfTr(s, "下载", "Download"), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobDownload.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已触发下载", "Download triggered"))
				})
				components.ActionButton(nfTr(s, "取消任务", "Cancel Job"), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobCancel.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已取消任务", "Job canceled"))
				})
				components.ActionButton(nfTr(s, "预览释放", "Preview Release"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobPreviewRelease.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已获取释放预览", "Release preview ready"))
				})
				components.ActionButton(nfTr(s, "释放缓存", "Release"), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaJobRelease.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已释放任务产物", "Job released"))
				})
				components.ActionButton(nfTr(s, "续传音频", "Resume Audio"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioResume.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已续传音频任务", "Audio job resumed"))
				})
				components.ActionButton(nfTr(s, "预览音频清理", "Preview Audio Cleanup"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioPreviewCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已获取音频清理预览", "Audio cleanup preview ready"))
				})
				components.ActionButton(nfTr(s, "清理音频", "Cleanup Audio"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaAudioCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已清理远程音频文件", "Audio cleaned up"))
				})
				components.ActionButton(nfTr(s, "续传语音", "Resume Speech"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaSpeechResume.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已续传语音任务", "Speech resumed"))
				})
				components.ActionButton(nfTr(s, "清理理解缓存", "Cleanup Understanding"), components.ButtonGhost, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointMediaUnderstandingCleanup.Op(), protocol.MediaJobRequest{Id: jobID}, nfTr(s, "已清理理解缓存", "Understanding cleaned up"))
				})
				components.ActionButtonWithIcon("chat", nfTr(s, "发到频道", "Share to Channel"), components.ButtonSecondary, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
						Id:   "general",
						Text: fmt.Sprintf("分享媒体素材 %s：%s", jobID, jobPrompt),
					}, nfTr(s, "已分享到 #general", "Shared to #general"))
				})
				components.ActionButtonWithIcon("notes", nfTr(s, "存入笔记", "Save Note"), components.ButtonSecondary, p).OnClick(func() {
					md := fmt.Sprintf("# %s\n\n- Job: `%s`\n- Summary: %s\n", jobPrompt, jobID, selected.DetailSummary)
					mediaCallOp(s, st, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{
						Title:    jobPrompt,
						NoteType: protocol.NoteTypeMedia,
						Markdown: &md,
					}, nfTr(s, "已保存为媒体笔记", "Saved as media note"))
				})
				components.ActionButton(nfTr(s, "移出素材库", "Delete Item"), components.ButtonDanger, p).OnClick(func() {
					mediaCallOp(s, st, protocol.EndpointLibraryItemDelete.Op(), protocol.LibraryItemDeleteInput{Id: jobID}, nfTr(s, "已从素材库移除", "Deleted from library"))
				})
			})

			if selected.Problem != "" {
				myui.Column().Style(style.Gap(4), style.Padding(10), style.Background(p.BadSoft), style.Radius(8)).Children(func() {
					myui.Text(nfTr(s, "异常信息", "Problem")).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Berry))
					myui.Text(selected.Problem).Style(style.FontSize(11.5), style.TextColor(c.ink))
				})
			}
		})
}

func inspectorField(c nfPalette, label, value string) {
	if value == "" {
		value = "—"
	}
	myui.Column().Style(style.Gap(2)).Children(func() {
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(11),
			style.TextColor(c.faint),
		)
		myui.Text(value).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(c.ink),
		)
	})
}
