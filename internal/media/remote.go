package media

import (
	"context"
	"os"
	"strings"

	"github.com/google/uuid"
)

func remoteExtension(mime string) (string, bool) {
	switch mime {
	case "image/png":
		return "png", true
	case "image/jpeg":
		return "jpg", true
	case "image/webp":
		return "webp", true
	case "image/gif":
		return "gif", true
	case "image/bmp":
		return "bmp", true
	case "image/tiff":
		return "tiff", true
	case "video/mp4":
		return "mp4", true
	case "video/x-m4v":
		return "m4v", true
	case "video/quicktime":
		return "mov", true
	case "video/x-msvideo":
		return "avi", true
	case "video/webm", "audio/webm":
		return "webm", true
	case "video/x-matroska":
		return "mkv", true
	case "audio/wav":
		return "wav", true
	case "audio/mpeg":
		return "mp3", true
	case "audio/mp4":
		return "m4a", true
	case "audio/flac":
		return "flac", true
	case "audio/ogg":
		return "ogg", true
	default:
		return "", false
	}
}

// upload uploads an input once per job, recording the uploading entry before calling the vendor
// so a restart or lost response leaves a trackable remote file entry.
func (m *Media) upload(ctx context.Context, id string, input MediaInputReference, account Account, stop *Stop) (string, Outcome) {
	r, err := m.found(ctx, id)
	if err != nil {
		return "", OutcomeNotSubmitted
	}
	for _, sent := range r.Remote {
		if sent.Input == input.ID {
			if sent.State == RemoteStateReady && sent.RemoteID != nil {
				return *sent.RemoteID, ""
			}
			return "", OutcomeUnknown
		}
	}
	ext, ok := remoteExtension(input.Mime)
	if !ok {
		return "", OutcomeNotSubmitted
	}
	content, err := m.host.InputContent(ctx, input.ID)
	if err != nil || stop.Aborted() {
		return "", OutcomeNotSubmitted
	}
	filename := "vv-" + strings.ReplaceAll(uuid.NewString(), "-", "") + "." + ext
	wrote, err := m.note(ctx, id, func(rec *Record) {
		rec.Remote = append(rec.Remote, RemoteFile{
			Input:    input.ID,
			Filename: filename,
			State:    RemoteStateUploading,
		})
	})
	if err != nil || !wrote {
		return "", OutcomeNotSubmitted
	}
	f, err := os.Open(content.Path)
	if err != nil {
		_, _ = m.note(ctx, id, func(rec *Record) {
			for i := range rec.Remote {
				if rec.Remote[i].Input == input.ID {
					rec.Remote[i].State = RemoteStateRejected
				}
			}
		})
		return "", OutcomeNotSubmitted
	}
	defer func() { _ = f.Close() }()

	remoteID, uploaded, verr := m.moss.Upload(ctx, account.Key, f, input.Size, filename, string(input.Kind), stop)
	var (
		state     RemoteState
		storedID  *string
		retFile   string
		retOut    Outcome
	)
	if verr != nil {
		if verr.Unknown() {
			state = RemoteStateUnknown
			retOut = OutcomeUnknown
		} else {
			state = RemoteStateRejected
			retOut = OutcomeRejected
		}
	} else {
		storedID = &remoteID
		switch uploaded {
		case UploadedReady:
			state = RemoteStateReady
			retFile = remoteID
		case UploadedRejected:
			state = RemoteStateRejected
			retOut = OutcomeRejected
		default:
			state = RemoteStateUnknown
			retOut = OutcomeUnknown
		}
	}
	_, _ = m.note(ctx, id, func(rec *Record) {
		for i := range rec.Remote {
			if rec.Remote[i].Input == input.ID {
				rec.Remote[i].State = state
				rec.Remote[i].RemoteID = storedID
			}
		}
	})
	return retFile, retOut
}

// removeRemote deletes vendor-side uploaded files for a job using the originating account.
func (m *Media) removeRemote(ctx context.Context, id string) error {
	r, err := m.found(ctx, id)
	if err != nil {
		return err
	}
	var left []RemoteFile
	hasKept := false
	for _, f := range r.Remote {
		if f.kept() || f.State == RemoteStateRejected {
			left = append(left, f)
			if f.kept() {
				hasKept = true
			}
		}
	}
	if len(left) == 0 {
		return nil
	}
	var account *Account
	if hasKept {
		acc, err := m.accountOf(&r)
		if err != nil {
			return err
		}
		account = &acc
	}
	for _, file := range left {
		if account != nil && file.kept() && file.RemoteID != nil {
			if verr := m.moss.DeleteFile(ctx, account.Key, *file.RemoteID); verr != nil {
				return refusedErr("remoteCleanupFailed")
			}
		}
		if _, err := m.note(ctx, id, func(rec *Record) {
			for i := range rec.Remote {
				if rec.Remote[i].Input == file.Input {
					rec.Remote[i].State = RemoteStateDeleted
				}
			}
		}); err != nil {
			return err
		}
	}
	return nil
}
