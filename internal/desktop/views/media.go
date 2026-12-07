package views

import (
	"fmt"
	"strings"
	"sync"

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
		rev:    myui.NewSignal(uint64(0)),
		Mode:   mediaViewGrid,
		Filter: mediaFilterAll,
		Search: myui.NewSignal(""),
	}
	mediaStates[w] = st
	return st
}

// mediaJobViewRow normalizes all 4 MediaJob union variants into a flat UI view model.
type mediaJobViewRow struct {
	ID               string
	Category         mediaFilterKind
	KindLabel        string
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
		detail := "Image asset"
		if j.Attachment != nil && j.Attachment.Name != "" {
			detail = j.Attachment.Name
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterImage,
			KindLabel:        "Image",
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
		detail := "Audio (" + string(j.Kind) + ")"
		if j.Format != nil {
			detail += " · " + string(*j.Format)
		}
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterAudio,
			KindLabel:        "Audio/" + string(j.Kind),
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
		detail := fmt.Sprintf("Voice %s · %s", j.Voice, j.Format)
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterSpeech,
			KindLabel:        "Speech",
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
		detail := fmt.Sprintf("%d input(s) · cleanup %s", len(j.Inputs), j.Cleanup)
		if j.Result != nil && j.Result.Text != "" {
			detail = j.Result.Text
		}
		return mediaJobViewRow{
			ID:               j.Id,
			Category:         mediaFilterUnderstanding,
			KindLabel:        "Understanding",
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
// to human-readable labels and semantic TagTones.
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

// renderMediaView renders the /media Media Library view driven by s.Bridge.Ops().Media & MediaSummary.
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
			subtitle := fmt.Sprintf("%d items · %d active", len(allRows), summary.ActiveCount)
			viewHeader(p, "media", "Media Library", subtitle, func() {
				if summary.ActiveCount > 0 {
					components.Tag(fmt.Sprintf("%d Active Jobs", summary.ActiveCount), components.TagToneWait, p)
				}
				gridVar := components.ButtonSecondary
				listVar := components.ButtonSecondary
				if mode == mediaViewGrid {
					gridVar = components.ButtonPrimary
				} else {
					listVar = components.ButtonPrimary
				}
				components.ActionButton("Grid", gridVar, p).
					Label("media-mode-grid").
					OnClick(func() {
						st.mu.Lock()
						st.Mode = mediaViewGrid
						st.mu.Unlock()
						st.bump(s)
					})
				components.ActionButton("List", listVar, p).
					Label("media-mode-list").
					OnClick(func() {
						st.mu.Lock()
						st.Mode = mediaViewList
						st.mu.Unlock()
						st.bump(s)
					})
			})

			// Filter tabs + search bar
			myui.Row().
				Label("media-filter-bar").
				Style(
					style.PaddingX(16),
					style.PaddingY(10),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					tabs := []struct {
						kind  mediaFilterKind
						label string
					}{
						{mediaFilterAll, "All"},
						{mediaFilterImage, "Image"},
						{mediaFilterAudio, "Audio"},
						{mediaFilterSpeech, "Speech"},
						{mediaFilterUnderstanding, "Understanding"},
					}
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						for _, t := range tabs {
							cur := t
							variant := components.ButtonSecondary
							if filter == cur.kind {
								variant = components.ButtonPrimary
							}
							components.ActionButton(cur.label, variant, p).
								Label("media-filter-" + string(cur.kind)).
								OnClick(func() {
									st.mu.Lock()
									st.Filter = cur.kind
									st.mu.Unlock()
									st.bump(s)
								})
						}
					})
					myui.Box().Style(style.Width(220)).Children(func() {
						components.SearchField(st.Search, "Search media jobs...", p)
					})
				})

			// Main content + detail inspector split
			myui.Row().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
				// Left items grid or list
				myui.Column().
					Label("media-items-pane").
					Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(12)).
					Children(func() {
						if len(filtered) == 0 {
							myui.Column().
								Label("media-empty-state").
								Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).
								Children(func() {
									components.Icon("media", 24, p.Muted)
									myui.Text("No media jobs match the active filter").Style(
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

				// Right detail inspector
				renderMediaInspector(p, selectedRow)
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
	myui.Row().Label("media-grid").Style(style.Gap(10), style.Wrap(true)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			bg := p.Elevated
			border := p.Line
			if isSel {
				bg = p.Selected
				border = p.Accent
			}
			badgeText, badgeTone := mediaStatusBadge(cur.Phase)

			myui.Column().
				Label("media-card-"+cur.ID).
				Style(
					style.Width(210),
					style.Padding(10),
					style.Gap(6),
					style.Background(bg),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(components.DefaultRadii.MD),
				).
				OnClick(func() {
					st.mu.Lock()
					st.SelectedJobID = cur.ID
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						components.PillBadge(cur.KindLabel, p)
						components.Tag(badgeText, badgeTone, p)
					})
					prompt := cur.Prompt
					if prompt == "" {
						prompt = cur.ID
					}
					myui.Text(prompt).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					myui.Text(cur.Model).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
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
	myui.Column().Label("media-list").Style(style.Grow(1), style.Gap(6)).Children(func() {
		for _, row := range rows {
			cur := row
			isSel := selected != nil && selected.ID == cur.ID
			bg := p.Page
			border := p.Line
			if isSel {
				bg = p.Selected
				border = p.Accent
			}
			badgeText, badgeTone := mediaStatusBadge(cur.Phase)

			myui.Row().
				Label("media-row-"+cur.ID).
				Style(
					style.PaddingX(10),
					style.PaddingY(8),
					style.Gap(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(bg),
					style.BorderWidth(1),
					style.BorderColor(border),
					style.Radius(components.DefaultRadii.SM),
				).
				OnClick(func() {
					st.mu.Lock()
					st.SelectedJobID = cur.ID
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.PillBadge(cur.KindLabel, p)
						myui.Text(cur.Prompt).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
					})
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						myui.Text(cur.Model).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Faint),
						)
						components.Tag(badgeText, badgeTone, p)
					})
				})
		}
	})
}

func renderMediaInspector(p components.Palette, selected *mediaJobViewRow) {
	myui.Column().
		Label("media-inspector").
		Style(
			style.Width(280),
			style.Height(style.Percent(100)),
			style.Padding(14),
			style.Gap(10),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Text("Inspector").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
			components.Divider(p)

			if selected == nil {
				myui.Text("Select a media job to inspect details.").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
				)
				return
			}

			badgeText, badgeTone := mediaStatusBadge(selected.Phase)
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Tag(badgeText, badgeTone, p)
				components.PillBadge(selected.KindLabel, p)
			})

			inspectorField(p, "Job ID", selected.ID)
			inspectorField(p, "Prompt", selected.Prompt)
			inspectorField(p, "Model", selected.Model)
			inspectorField(p, "Connection", selected.Connection)
			inspectorField(p, "Source", selected.Source)
			inspectorField(p, "Output", selected.DetailSummary)
			if selected.PhaseText != "" {
				inspectorField(p, "Phase Detail", selected.PhaseText)
			}
			if selected.Problem != "" {
				myui.Column().Style(style.Gap(4), style.Padding(8), style.Background(p.BadSoft), style.Radius(components.DefaultRadii.SM)).Children(func() {
					myui.Text("Problem").Style(style.FontSize(11), style.FontWeight(600), style.TextColor(p.Berry))
					myui.Text(selected.Problem).Style(style.FontSize(11), style.TextColor(p.Ink))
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
			style.FontSize(12),
			style.TextColor(p.Ink),
		)
	})
}
