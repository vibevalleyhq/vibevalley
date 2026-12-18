package media

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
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
		case isImageAttachment(&a):
			row.Category, row.KindIcon, row.KindLabel = FilterImage, "image", locales.MediaImage()
		case isAudioAttachment(&a):
			row.Category, row.KindIcon, row.KindLabel = FilterAudio, "audio", locales.MediaAudio()
		case isVideoAttachment(&a):
			row.Category, row.KindIcon, row.KindLabel = FilterAll, "video", locales.NotesSlashVideo()
		}
		jobs = append(jobs, row)
	}
	return jobs
}

func (pg *Page) loadLibrary(s *shell.Shell) {
	pg.mu.Lock()
	pg.libraryRequest++
	id := pg.libraryRequest
	pg.mu.Unlock()
	shell.RequestServer(s, "media-library-list", 10*time.Second, protocol.EndpointLibraryItemList, protocol.LibraryListRequest{}, func(items []protocol.LibraryItem, err error) {
		pg.mu.Lock()
		if id != pg.libraryRequest {
			pg.mu.Unlock()
			return
		}
		if err == nil {
			pg.library = items
		}
		pg.libraryFailed = err != nil
		pg.mu.Unlock()
		pg.rev.Set(pg.rev.Peek() + 1)
	})
}

func (pg *Page) finish(s *shell.Shell, err error, msg string) {
	if err != nil && err != errMediaSetup {
		msg = locales.MediaActionFailed()
	}
	pg.setActionStatus(s, err != nil, msg)
}

func (pg *Page) setActionStatus(s *shell.Shell, failed bool, msg string) {
	pg.busy.Set(false)
	pg.mu.Lock()
	pg.failed = failed
	pg.LastStatus = msg
	pg.mu.Unlock()
	pg.markViewDirty(s)
}

func (pg *Page) callOp(s *shell.Shell, op string, payload any, msg string) {
	if pg.busy.Peek() || s.Disconnected() {
		return
	}
	pg.busy.Set(true)
	s.RunServerAction("media-action", 30*time.Second, op, payload, func(_ bridge.CallReply, err error) { pg.finish(s, err, msg) })
}

func (pg *Page) restoreItem(s *shell.Shell, a protocol.Attachment) {
	if pg.busy.Peek() || s.Disconnected() {
		return
	}
	pg.busy.Set(true)
	shell.RequestServer(s, "library-restore", 10*time.Second, protocol.EndpointLibraryItemAdd, protocol.LibraryAddRequest{Attachment: &a.Id}, func(_ protocol.LibraryItem, err error) {
		if err == nil {
			pg.mu.Lock()
			pg.removed = nil
			pg.mu.Unlock()
			pg.loadLibrary(s)
		}
		pg.finish(s, err, locales.MediaRestoredItem())
	})
}

func (pg *Page) renderRemove(s *shell.Shell, p design.Palette, a protocol.Attachment) {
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
				s.RunServerAction("library-delete", 10*time.Second, protocol.EndpointLibraryItemDelete.Op(), protocol.LibraryItemDeleteInput{Id: a.Id}, func(_ bridge.CallReply, err error) {
					open.Set(false)
					if err == nil {
						pg.mu.Lock()
						pg.removed = &a
						pg.mu.Unlock()
						pg.loadLibrary(s)
					}
					pg.finish(s, err, "")
				})
			})
		},
	}, p)
	design.ActionButton(locales.MediaRemoveTitle(), design.ButtonGhost, p).Disabled(pg.busy).OnClick(func() { open.Set(true) })
}

func (pg *Page) renderJobActions(s *shell.Shell, p design.Palette, j jobViewRow) {
	if j.CanRetryDownload {
		design.Text(locales.MediaDownloadUnavailable(), design.RoleBody, p)
		design.ActionButton(locales.MediaTryDownload(), design.ButtonPrimary, p).Disabled(pg.busy).OnClick(func() {
			pg.callOp(s, protocol.EndpointMediaJobDownload.Op(), protocol.MediaJobRequest{Id: j.ID}, locales.MediaDownloadTriggered())
		})
	} else if j.Problem != "" {
		design.Text(j.Problem, design.RoleMuted, p)
	}
	label := j.Prompt
	if label == "" {
		label = j.ID
	}
	myui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
		action := func(name string, op protocol.EndpointId, msg string) {
			design.ActionButton(name, design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() { pg.callOp(s, op.Op(), protocol.MediaJobRequest{Id: j.ID}, msg) })
		}
		if j.CanCancel {
			action(locales.MediaCancelJob(), protocol.EndpointMediaJobCancel, locales.MediaJobCanceled())
		}
		if j.CanRelease {
			pg.renderJobPreview(s, p, j.ID, locales.MediaPreviewRelease(), protocol.EndpointMediaJobPreviewRelease)
			action(locales.MediaRelease(), protocol.EndpointMediaJobRelease, locales.MediaJobReleased())
		}
		if j.CanResume && j.Category == FilterAudio {
			action(locales.MediaResumeAudio(), protocol.EndpointMediaAudioResume, locales.MediaAudioJobResumed())
		}
		if j.CanResume && j.Category == FilterSpeech {
			action(locales.MediaResumeSpeech(), protocol.EndpointMediaSpeechResume, locales.MediaSpeechResumed())
		}
		if j.CanCleanup && j.Category == FilterAudio {
			pg.renderJobPreview(s, p, j.ID, locales.MediaPreviewAudioCleanup(), protocol.EndpointMediaAudioPreviewCleanup)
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
				shell.RequestServer(s, "media-file", 15*time.Second, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: j.Attachment.Id}, func(file protocol.AttachmentFile, err error) {
					if err == nil {
						err = s.OpenLocalPath(file.Path)
					}
					if err != nil {
						s.NotifyError(locales.MediaLocalFile(), err)
					}
				})
			})
		}
		share := shell.ShareToChannel(p, locales.MediaShareToChannel(), func() []protocol.Channel {
			if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
				return collab.Chat.Channels
			}
			return nil
		}, func(req protocol.SayRequest, done func(error)) {
			if j.Attachment != nil && j.Attachment.Id != "" {
				req.Attachments = &[]string{j.Attachment.Id}
			}
			s.RunServerAction("media-share", 20*time.Second, protocol.EndpointChannelMessageSend.Op(), req, func(_ bridge.CallReply, err error) {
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
			pg.callOp(s, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{Title: label, NoteType: protocol.NoteTypeMedia, Markdown: &md}, locales.MediaSavedAsMediaNote())
		})
		if j.InLibrary && j.Attachment != nil {
			pg.renderRemove(s, p, *j.Attachment)
		}
	})
}
