package protocol

// NativeEndpointId is the compile-time exhaustive identifier for every endpoint in NativeEndpoints.
type NativeEndpointId int

const (
	NativeEndpointMediaInputFile NativeEndpointId = iota
	NativeEndpointMediaInputUploadFile
	NativeEndpointAttachmentFile
)

var AllNativeEndpointIds = []NativeEndpointId{
	NativeEndpointMediaInputFile,
	NativeEndpointMediaInputUploadFile,
	NativeEndpointAttachmentFile,
}

var NativeEndpoints = []Endpoint{
	{
		Op:     "media.input.file",
		Module: "media",
		Can:    []Caller{CallerUser},
		Input:  "MediaInputFileInput",
		Result: "AttachmentFile",
	},
	{
		Op:     "media.input.uploadFile",
		Module: "media",
		Can:    []Caller{CallerUser},
		Input:  "MediaInputUploadFileInput",
		Result: "MediaInput",
	},
	{
		Op:     "attachment.file",
		Doc:    "A kept attachment's file: its absolute path and media type.",
		Module: "attachment",
		Can:    []Caller{CallerUser, CallerRemote},
		Input:  "AttachmentFileInput",
		Result: "AttachmentFile",
	},
}

func NativeEndpointIdFromOp(op string) (NativeEndpointId, bool) {
	switch op {
	case "media.input.file":
		return NativeEndpointMediaInputFile, true
	case "media.input.uploadFile":
		return NativeEndpointMediaInputUploadFile, true
	case "attachment.file":
		return NativeEndpointAttachmentFile, true
	default:
		return -1, false
	}
}

func (id NativeEndpointId) Op() string {
	if id >= 0 && int(id) < len(NativeEndpoints) {
		return NativeEndpoints[id].Op
	}
	return ""
}

func (id NativeEndpointId) Spec() Endpoint {
	return NativeEndpoints[id]
}

// Typed descriptors for native endpoints (outside the RPC Endpoints table).
var (
	OpNativeMediaInputFile       = NewDescriptor[MediaInputFileInput, AttachmentFile](EndpointId(NativeEndpointMediaInputFile), NativeEndpointMediaInputFile.Spec())
	OpNativeMediaInputUploadFile = NewDescriptor[MediaInputUploadFileInput, MediaInput](EndpointId(NativeEndpointMediaInputUploadFile), NativeEndpointMediaInputUploadFile.Spec())
	OpNativeAttachmentFile       = NewDescriptor[AttachmentFileInput, AttachmentFile](EndpointId(NativeEndpointAttachmentFile), NativeEndpointAttachmentFile.Spec())
)
