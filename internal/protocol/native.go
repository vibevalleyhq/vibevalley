package protocol

// Local-only native endpoint IDs in the unified Endpoints registry (LocalOnly: true).
// Assigned unique sequential EndpointIds via Define so they never collide with EndpointId(0..2).
var (
	NativeEndpointMediaInputFile       = OpNativeMediaInputFile.ID()
	NativeEndpointMediaInputUploadFile = OpNativeMediaInputUploadFile.ID()
	NativeEndpointAttachmentFile       = OpNativeAttachmentFile.ID()
)
