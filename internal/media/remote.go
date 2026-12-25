package media

import (
	"context"
	"strings"

	"uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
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
func (m *Media) upload(ctx context.Context, id string, input protocol.MediaInputReference, account intAccount, stop *intStop) (string, intOutcome) {
	r, err := m.found(ctx, id)
	if err != nil {
		return "", outcomeNotSubmitted
	}
	for _, sent := range r.Remote {
		if sent.Input == input.Id {
			if sent.State == RemoteStateReady && sent.RemoteID != nil {
				return *sent.RemoteID, ""
			}
			return "", outcomeUnknown
		}
	}
	ext, ok := remoteExtension(input.Mime)
	if !ok {
		return "", outcomeNotSubmitted
	}
	rc, oerr := m.host.OpenInput(ctx, input.Id)
	if oerr != nil {
		return "", outcomeNotSubmitted
	}
	defer func() { _ = rc.Close() }()
	if stop.Aborted() {
		return "", outcomeNotSubmitted
	}
	filename := "vv-" + strings.ReplaceAll(uuid.New().String(), "-", "") + "." + ext
	wrote, werr := m.note(ctx, id, func(rec *Record) {
		rec.Remote = append(rec.Remote, RemoteFile{
			Input:    input.Id,
			Filename: filename,
			State:    RemoteStateUploading,
		})
	})
	if werr != nil || !wrote {
		return "", outcomeNotSubmitted
	}

	remoteID, uploaded, verr := m.moss.forAccount(account).Upload(ctx, account.Key, rc, input.Size, filename, string(input.Kind), stop)
	var (
		state    RemoteState
		storedID *string
		retFile  string
		retOut   intOutcome
	)
	if verr != nil {
		if verr.Unknown() {
			state = RemoteStateUnknown
			retOut = outcomeUnknown
		} else {
			state = RemoteStateRejected
			retOut = outcomeRejected
		}
	} else {
		storedID = &remoteID
		switch uploaded {
		case uploadedReady:
			state = RemoteStateReady
			retFile = remoteID
		case uploadedRejected:
			state = RemoteStateRejected
			retOut = outcomeRejected
		default:
			state = RemoteStateUnknown
			retOut = outcomeUnknown
		}
	}
	_, _ = m.note(ctx, id, func(rec *Record) {
		for i := range rec.Remote {
			if rec.Remote[i].Input == input.Id {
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
	var account *intAccount
	if hasKept {
		acc, err := m.accountOf(&r)
		if err != nil {
			return err
		}
		account = &acc
	}
	for _, file := range left {
		if account != nil && file.kept() && file.RemoteID != nil {
			if verr := m.moss.forAccount(*account).DeleteFile(ctx, account.Key, *file.RemoteID); verr != nil {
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
