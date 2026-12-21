package media

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Library membership is keyed by attachment, independently of generation history.
func includeLibrary(jobs []jobViewRow, items []protocol.LibraryItem) []jobViewRow {
	if len(items) == 0 {
		return jobs
	}
	byAttachment := make(map[string]int, len(jobs))
	byJob := make(map[string]int, len(jobs))
	for i, j := range jobs {
		byJob[j.ID] = i
		if j.Attachment != nil {
			byAttachment[j.Attachment.Id] = i
		}
	}
	for _, item := range items {
		a := item.Attachment
		if a.Id == "" {
			continue
		}
		i, found := byAttachment[a.Id]
		if !found && item.Origin.Job != "" {
			i, found = byJob[item.Origin.Job]
		}
		if found {
			jobs[i].InLibrary = true
			jobs[i].Attachment = &a
			continue
		}
		row := jobViewRow{ID: "library:" + a.Id, InLibrary: true, Attachment: &a, Category: FilterAll, KindIcon: "media", KindLabel: locales.MediaMediaLibrary(), Prompt: a.Name, DetailSummary: a.Name, Source: string(item.Origin.Kind), Phase: string(protocol.MediaPhaseReady), CreatedAt: item.AddedAt, UpdatedAt: item.LastAt}
		switch {
		case strings.HasPrefix(a.Type, "image/"):
			row.Category, row.KindIcon, row.KindLabel = FilterImage, "image", locales.MediaImage()
		case strings.HasPrefix(a.Type, "audio/"):
			row.Category, row.KindIcon, row.KindLabel = FilterAudio, "audio", locales.MediaAudio()
		}
		jobs = append(jobs, row)
	}
	return jobs
}

func (pg *Page) loadLibrary(s *state.App) {
	pg.libraryRequest++
	id := pg.libraryRequest
	s.CallOp(pg.ensureTasks(), "media-library-list", 10*time.Second, protocol.OpLibraryItemList, protocol.LibraryListRequest{}, func(items protocol.LibraryItems, err error) {
		if id != pg.libraryRequest {
			return
		}
		if err == nil {
			pg.library = items
		}
		pg.libraryFailed = err != nil
		pg.bump(s)
	})
}

func (pg *Page) finish(s *state.App, err error, msg string) {
	if err != nil && err != errMediaSetup {
		msg = locales.MediaActionFailed()
	}
	pg.setActionStatus(s, err != nil, msg)
}

func (pg *Page) setActionStatus(s *state.App, failed bool, msg string) {
	pg.busy.Set(false)
	pg.failed = failed
	pg.LastStatus = msg
	pg.bump(s)
}

func callOp[Req, Resp any](pg *Page, s *state.App, op protocol.Descriptor[Req, Resp], req Req, msg string) {
	if pg.busy.Peek() || s.Disconnected() {
		return
	}
	pg.busy.Set(true)
	s.CallOp(pg.ensureTasks(), "media-action", 30*time.Second, op, req, func(_ Resp, err error) { pg.finish(s, err, msg) })
}

func (pg *Page) restoreItem(s *state.App, a protocol.Attachment) {
	if pg.busy.Peek() || s.Disconnected() {
		return
	}
	pg.busy.Set(true)
	s.CallOp(pg.ensureTasks(), "media-library-restore", 10*time.Second, protocol.OpLibraryItemAdd, protocol.LibraryAddRequest{Attachment: &a.Id}, func(_ protocol.LibraryItem, err error) {
		if err == nil {
			pg.removed = nil
			pg.loadLibrary(s)
		}
		pg.finish(s, err, locales.MediaRestoredItem())
	})
}

func (pg *Page) renderRemove(s *state.App, p design.Palette, a protocol.Attachment) {
	open := myui.NewSignal(false)
	design.Dialog(open, design.DialogOptions{
		ID: "media-remove", Title: locales.MediaRemoveTitle(), CloseLabel: locales.CommonClose(),
		Body: func() {
			design.Text(a.Name, design.RoleHeading, p)
			design.Text(locales.MediaRemoveScope(), design.RoleBody, p)
		},
		Footer: func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() { open.Set(false) })
			design.ActionButton(locales.MediaConfirmRemove(), design.ButtonDanger, p).Disabled(pg.busy).OnClick(func() {
				if pg.busy.Peek() || !open.Peek() || s.Disconnected() {
					return
				}
				pg.busy.Set(true)
				s.CallOpVoid(pg.ensureTasks(), "media-library-delete", 10*time.Second, protocol.OpLibraryItemDelete, protocol.LibraryItemDeleteInput{Id: a.Id}, func(err error) {
					open.Set(false)
					if err == nil {
						pg.removed = &a
						pg.loadLibrary(s)
					}
					pg.finish(s, err, "")
				})
			})
		},
	}, p)
	design.ActionButton(locales.MediaRemoveTitle(), design.ButtonGhost, p).Disabled(pg.busy).OnClick(func() { open.Set(true) })
}

func (pg *Page) renderJobActions(s *state.App, p design.Palette, j jobViewRow) {
	if j.CanRetryDownload {
		design.Text(locales.MediaDownloadUnavailable(), design.RoleBody, p)
		design.ActionButton(locales.MediaTryDownload(), design.ButtonPrimary, p).Disabled(pg.busy).OnClick(func() {
			callOp(pg, s, protocol.OpMediaJobDownload, protocol.MediaJobRequest{Id: j.ID}, locales.MediaDownloadTriggered())
		})
	} else if j.Problem != "" {
		design.Text(j.Problem, design.RoleMuted, p)
	}
	label := j.Prompt
	if label == "" {
		label = j.ID
	}
	myui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
		req := protocol.MediaJobRequest{Id: j.ID}
		if j.CanCancel {
			design.ActionButton(locales.MediaCancelJob(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
				callOp(pg, s, protocol.OpMediaJobCancel, req, locales.MediaJobCanceled())
			})
		}
		if j.CanRelease {
			pg.renderJobPreview(s, p, j.ID, locales.MediaPreviewRelease(), protocol.OpMediaJobPreviewRelease)
			design.ActionButton(locales.MediaRelease(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
				callOp(pg, s, protocol.OpMediaJobRelease, req, locales.MediaJobReleased())
			})
		}
		if j.CanResume && j.Category == FilterAudio {
			design.ActionButton(locales.MediaResumeAudio(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
				callOp(pg, s, protocol.OpMediaAudioResume, req, locales.MediaAudioJobResumed())
			})
		}
		if j.CanResume && j.Category == FilterSpeech {
			design.ActionButton(locales.MediaResumeSpeech(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
				callOp(pg, s, protocol.OpMediaSpeechResume, req, locales.MediaSpeechResumed())
			})
		}
		if j.CanCleanup && j.Category == FilterAudio {
			pg.renderJobPreview(s, p, j.ID, locales.MediaPreviewAudioCleanup(), protocol.OpMediaAudioPreviewCleanup)
			design.ActionButton(locales.MediaCleanupAudio(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() { pg.cleanupJob(s, j) })
		}
		if j.CanCleanup && j.Category == FilterUnderstanding {
			design.ActionButton(locales.MediaCleanupUnderstanding(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() { pg.cleanupJob(s, j) })
		}
		if j.Phase != string(protocol.MediaPhaseReady) {
			return
		}
		if j.Attachment != nil && j.Attachment.Id != "" {
			design.ActionButton(locales.MediaLocalFile(), design.ButtonSecondary, p).OnClick(func() {
				s.CallOp(pg.ensureTasks(), "media-file", 15*time.Second, opAttachmentFile, protocol.AttachmentFileInput{Id: j.Attachment.Id}, func(file protocol.AttachmentFile, err error) {
					if err == nil {
						err = s.OpenLocalPath(file.Path)
					}
					if err != nil {
						s.NotifyError(locales.MediaLocalFile(), err)
					}
				})
			})
		}
		share := state.ShareToChannel(p, locales.MediaShareToChannel(), func() []protocol.Channel {
			return pg.currentChannels(s)
		}, func(req protocol.SayRequest, done func(error)) {
			if j.Attachment != nil && j.Attachment.Id != "" {
				req.Attachments = &[]string{j.Attachment.Id}
			}
			s.CallOpVoid(pg.ensureTasks(), "media-share", 20*time.Second, protocol.OpChannelMessageSend, req, func(err error) {
				done(err)
				if err == nil {
					s.NotifyInfo(locales.MediaMediaLibrary(), locales.MediaSharedItem())
				}
			})
		})
		design.ActionButtonWithIcon("chat", locales.MediaShareToChannel(), design.ButtonSecondary, p).OnClick(func() {
			text := label
			if j.Attachment != nil && j.Attachment.Id != "" && j.Attachment.Name != label {
				text += "\n" + j.Attachment.Name
			}
			share(text)
		})
		design.ActionButtonWithIcon("notes", locales.MediaSaveNote(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
			md := "# " + label + "\n\n" + j.DetailSummary
			callOp(pg, s, protocol.OpNoteCreate, protocol.NoteRequest{Title: label, NoteType: protocol.NoteTypeMedia, Markdown: &md}, locales.MediaSavedAsMediaNote())
		})
		if j.InLibrary && j.Attachment != nil {
			pg.renderRemove(s, p, *j.Attachment)
		}
	})
}
