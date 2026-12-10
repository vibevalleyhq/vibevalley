package storage

// AttachmentKey returns the canonical CAS object key for an attachment ID.
func AttachmentKey(id string) string { return "attachments/" + id }

// MediaInputKey returns the canonical CAS object key for a staged media input ID.
func MediaInputKey(id string) string { return "media_inputs/" + id }
