package protocol

// Attachment is a file kept by the farm: id is the sha256 of its bytes.
type Attachment struct {
	Id     string  `json:"id"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`
	Size   int64   `json:"size"`
	Width  *uint32 `json:"width,omitempty"`
	Height *uint32 `json:"height,omitempty"`
}

// AttachmentUpload uploads at most attachmentMax bytes, as base64.
type AttachmentUpload struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"data"`
}

// AttachmentImportPathInput imports a local regular file directly into CAS without base64 framing.
type AttachmentImportPathInput struct {
	Path string  `json:"path"`
	Name *string `json:"name,omitempty"`
	Mime *string `json:"mime,omitempty"`
}

// AttachmentFileInput identifies an attachment by its sha256 id.
type AttachmentFileInput struct {
	Id string `json:"id"`
}

// AttachmentFile locates a kept attachment's bytes on this machine and its media type.
type AttachmentFile struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Name string `json:"name"`
}
