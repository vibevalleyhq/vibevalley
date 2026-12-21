package media

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// The preview is read-only. Show every effect, including the files or references
// the server says will be retained, before offering the separate action again.
func (pg *Page) renderJobPreview(s *state.App, p design.Palette, id, label string, op protocol.Descriptor[protocol.MediaJobRequest, protocol.Preview]) {
	open := myui.NewSignal(false)
	effects := myui.NewSignalFunc([]string{}, nil)
	design.Dialog(open, design.DialogOptions{
		ID: "media-preview-" + op.Op(), Title: label, CloseLabel: locales.CommonClose(),
		Body: func() {
			myui.Dynamic(func() {
				for _, line := range effects.Get() {
					design.Text(line, design.RoleBody, p, style.Width(style.Fill))
				}
			})
		},
	}, p)
	design.ActionButton(label, design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
		if pg.busy.Peek() || s.Disconnected() {
			return
		}
		pg.busy.Set(true)
		s.CallOp(pg.ensureTasks(), "media-preview", 30*time.Second, op, protocol.MediaJobRequest{Id: id}, func(preview protocol.Preview, err error) {
			if err != nil || preview.Does == nil {
				pg.setActionStatus(s, true, locales.MediaActionFailed())
				return
			}
			pg.busy.Set(false)
			if len(preview.Does) == 0 {
				preview.Does = []string{locales.MediaPreviewNoChange()}
			}
			effects.Set(preview.Does)
			open.Set(true)
		})
	})
}

// A cleanup RPC can succeed even while the provider retains remote files.
func (pg *Page) cleanupJob(s *state.App, j jobViewRow) {
	if pg.busy.Peek() || s.Disconnected() || !j.CanCleanup || j.ID == "" {
		return
	}
	req := protocol.MediaJobRequest{Id: j.ID}
	finish := func(err error, confirmed bool, msg string) {
		if err == nil && !confirmed {
			pg.setActionStatus(s, true, locales.MediaCleanupNotConfirmed())
			return
		}
		pg.finish(s, err, msg)
	}
	switch j.Category {
	case FilterAudio:
		pg.busy.Set(true)
		s.CallOp(pg.ensureTasks(), "media-cleanup", 30*time.Second, protocol.OpMediaAudioCleanup, req, func(job protocol.MediaAudioJob, err error) {
			settled := job.Phase == protocol.MediaPhaseReady || job.Phase == protocol.MediaPhaseFailed
			finish(err, job.Id == j.ID && settled && !job.CanCleanup && job.Problem == "", locales.MediaAudioCleanedUp())
		})
	case FilterUnderstanding:
		pg.busy.Set(true)
		s.CallOp(pg.ensureTasks(), "media-cleanup", 30*time.Second, protocol.OpMediaUnderstandingCleanup, req, func(job protocol.MediaUnderstandingJob, err error) {
			finish(err, job.Id == j.ID && job.Cleanup == protocol.MediaCleanupDone && !job.CanCleanup, locales.MediaUnderstandingCleanedUp())
		})
	}
}
