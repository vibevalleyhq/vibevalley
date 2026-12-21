package storage

import (
	"io"
	"time"
)

// MediaFile represents an openable binary resource streamed with HTTP Range support.
type MediaFile struct {
	ContentType string
	Size        int64
	ModTime     time.Time
	Open        func() (io.ReadSeekCloser, error)
}

// AttachmentKey returns the canonical CAS object key for an attachment ID.
func AttachmentKey(id string) string { return "attachments/" + id }

// MediaInputKey returns the canonical CAS object key for a staged media input ID.
func MediaInputKey(id string) string { return "media_inputs/" + id }
