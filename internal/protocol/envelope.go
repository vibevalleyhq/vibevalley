package protocol

import (
	"encoding/json"
	"fmt"
	"slices"
)

// BizCode represents the six-digit business error codes (0 is success).
type BizCode uint32

const (
	BizCodeOk                   BizCode = 0
	BizCodeInvalidInput         BizCode = 100001
	BizCodePayloadTooLarge      BizCode = 100002
	BizCodeUnsupportedMediaType BizCode = 100003
	BizCodeMethodNotAllowed     BizCode = 100004
	BizCodeRouteNotFound        BizCode = 100005
	BizCodeRequestKeyTooLong    BizCode = 100006
	BizCodeInternalError        BizCode = 100007
	BizCodeBadGateway           BizCode = 100008
	BizCodeServiceUnavailable   BizCode = 100009
	BizCodeNotFound             BizCode = 100010
	BizCodeRefused              BizCode = 100011
	BizCodeUnauthorized         BizCode = 200001
	BizCodeForbidden            BizCode = 200002
	BizCodeAuthRefused          BizCode = 200003
	BizCodeUserNotFound         BizCode = 200004
	BizCodeLanForbidden         BizCode = 200005
	BizCodeLanUnavailable       BizCode = 200006
	BizCodeIssueNotFound        BizCode = 300001
	BizCodeIssueRefused         BizCode = 300002
	BizCodeRepoNotFound         BizCode = 300003
	BizCodeRepoRefused          BizCode = 300004
	BizCodeSessionNotFound      BizCode = 400001
	BizCodeSessionRefused       BizCode = 400002
	BizCodeAgentNotFound        BizCode = 400003
	BizCodeAgentRefused         BizCode = 400004
	BizCodeRuntimeNotFound      BizCode = 400005
	BizCodeRuntimeRefused       BizCode = 400006
	BizCodeOrchestratorRefused  BizCode = 400007
	BizCodeOrchestratorNotFound BizCode = 400008
	BizCodeChannelNotFound      BizCode = 500001
	BizCodeChannelRefused       BizCode = 500002
	BizCodeConnectorRefused     BizCode = 500003
	BizCodeCronNotFound         BizCode = 500004
	BizCodeCronRefused          BizCode = 500005
	BizCodeGameRefused          BizCode = 500006
	BizCodeNoteNotFound         BizCode = 600001
	BizCodeNoteRefused          BizCode = 600002
	BizCodeMemoryNotFound       BizCode = 600005
	BizCodeMemoryRefused        BizCode = 600006
	BizCodeLibraryNotFound      BizCode = 600007
	BizCodeLibraryRefused       BizCode = 600008
	BizCodeAttachmentRefused    BizCode = 600009
	BizCodeVoiceUnavailable     BizCode = 700001
	BizCodeVoiceCallFailed      BizCode = 700002
	BizCodeMediaNotFound        BizCode = 700004
	BizCodeMediaRefused         BizCode = 700005
	BizCodeProviderRefused      BizCode = 700006
	BizCodeSettingRefused       BizCode = 700007
)

// AllBizCodes lists all error BizCodes (matching Rust BizCode::ALL, excluding 0/Ok).
var AllBizCodes = []BizCode{
	BizCodeInvalidInput,
	BizCodePayloadTooLarge,
	BizCodeUnsupportedMediaType,
	BizCodeMethodNotAllowed,
	BizCodeRouteNotFound,
	BizCodeRequestKeyTooLong,
	BizCodeInternalError,
	BizCodeBadGateway,
	BizCodeServiceUnavailable,
	BizCodeNotFound,
	BizCodeRefused,
	BizCodeUnauthorized,
	BizCodeForbidden,
	BizCodeAuthRefused,
	BizCodeUserNotFound,
	BizCodeLanForbidden,
	BizCodeLanUnavailable,
	BizCodeIssueNotFound,
	BizCodeIssueRefused,
	BizCodeRepoNotFound,
	BizCodeRepoRefused,
	BizCodeSessionNotFound,
	BizCodeSessionRefused,
	BizCodeAgentNotFound,
	BizCodeAgentRefused,
	BizCodeRuntimeNotFound,
	BizCodeRuntimeRefused,
	BizCodeOrchestratorRefused,
	BizCodeOrchestratorNotFound,
	BizCodeChannelNotFound,
	BizCodeChannelRefused,
	BizCodeConnectorRefused,
	BizCodeCronNotFound,
	BizCodeCronRefused,
	BizCodeGameRefused,
	BizCodeNoteNotFound,
	BizCodeNoteRefused,
	BizCodeMemoryNotFound,
	BizCodeMemoryRefused,
	BizCodeLibraryNotFound,
	BizCodeLibraryRefused,
	BizCodeAttachmentRefused,
	BizCodeVoiceUnavailable,
	BizCodeVoiceCallFailed,
	BizCodeMediaNotFound,
	BizCodeMediaRefused,
	BizCodeProviderRefused,
	BizCodeSettingRefused,
}

type ApiErrorKind string

const (
	ApiErrorKindInvalidInput       ApiErrorKind = "InvalidInput"
	ApiErrorKindUnauthorized       ApiErrorKind = "Unauthorized"
	ApiErrorKindForbidden          ApiErrorKind = "Forbidden"
	ApiErrorKindMissing            ApiErrorKind = "Missing"
	ApiErrorKindRefused            ApiErrorKind = "Refused"
	ApiErrorKindVoiceUnavailable   ApiErrorKind = "VoiceUnavailable"
	ApiErrorKindVoiceCallFailed    ApiErrorKind = "VoiceCallFailed"
	ApiErrorKindInternalError      ApiErrorKind = "InternalError"
	ApiErrorKindBadGateway         ApiErrorKind = "BadGateway"
	ApiErrorKindServiceUnavailable ApiErrorKind = "ServiceUnavailable"
)

func ParseApiErrorKind(s string) (ApiErrorKind, bool) {
	switch ApiErrorKind(s) {
	case ApiErrorKindInvalidInput,
		ApiErrorKindUnauthorized,
		ApiErrorKindForbidden,
		ApiErrorKindMissing,
		ApiErrorKindRefused,
		ApiErrorKindVoiceUnavailable,
		ApiErrorKindVoiceCallFailed,
		ApiErrorKindInternalError,
		ApiErrorKindBadGateway,
		ApiErrorKindServiceUnavailable:
		return ApiErrorKind(s), true
	default:
		return "", false
	}
}

func (k *ApiErrorKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ApiErrorKind", ParseApiErrorKind, k)
}

type BizCodeMeta struct {
	Status    uint16       `json:"status"`
	Kind      ApiErrorKind `json:"kind"`
	Retryable bool         `json:"retryable"`
}

type bizCodeEntry struct {
	name string
	meta BizCodeMeta
}

var bizCodeTable = map[BizCode]bizCodeEntry{
	BizCodeInvalidInput:         {"InvalidInput", BizCodeMeta{400, ApiErrorKindInvalidInput, false}},
	BizCodePayloadTooLarge:      {"PayloadTooLarge", BizCodeMeta{413, ApiErrorKindInvalidInput, false}},
	BizCodeUnsupportedMediaType: {"UnsupportedMediaType", BizCodeMeta{415, ApiErrorKindInvalidInput, false}},
	BizCodeMethodNotAllowed:     {"MethodNotAllowed", BizCodeMeta{405, ApiErrorKindInvalidInput, false}},
	BizCodeRouteNotFound:        {"RouteNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeRequestKeyTooLong:    {"RequestKeyTooLong", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeInternalError:        {"InternalError", BizCodeMeta{500, ApiErrorKindInternalError, true}},
	BizCodeBadGateway:           {"BadGateway", BizCodeMeta{502, ApiErrorKindBadGateway, true}},
	BizCodeServiceUnavailable:   {"ServiceUnavailable", BizCodeMeta{503, ApiErrorKindServiceUnavailable, true}},
	BizCodeNotFound:             {"NotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeRefused:              {"Refused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeUnauthorized:         {"Unauthorized", BizCodeMeta{401, ApiErrorKindUnauthorized, false}},
	BizCodeForbidden:            {"Forbidden", BizCodeMeta{403, ApiErrorKindForbidden, false}},
	BizCodeAuthRefused:          {"AuthRefused", BizCodeMeta{403, ApiErrorKindForbidden, false}},
	BizCodeUserNotFound:         {"UserNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeLanForbidden:         {"LanForbidden", BizCodeMeta{403, ApiErrorKindForbidden, false}},
	BizCodeLanUnavailable:       {"LanUnavailable", BizCodeMeta{503, ApiErrorKindServiceUnavailable, true}},
	BizCodeIssueNotFound:        {"IssueNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeIssueRefused:         {"IssueRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeRepoNotFound:         {"RepoNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeRepoRefused:          {"RepoRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeSessionNotFound:      {"SessionNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeSessionRefused:       {"SessionRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeAgentNotFound:        {"AgentNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeAgentRefused:         {"AgentRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeRuntimeNotFound:      {"RuntimeNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeRuntimeRefused:       {"RuntimeRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeOrchestratorRefused:  {"OrchestratorRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeOrchestratorNotFound: {"OrchestratorNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeChannelNotFound:      {"ChannelNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeChannelRefused:       {"ChannelRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeConnectorRefused:     {"ConnectorRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeCronNotFound:         {"CronNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeCronRefused:          {"CronRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeGameRefused:          {"GameRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeNoteNotFound:         {"NoteNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeNoteRefused:          {"NoteRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeMemoryNotFound:       {"MemoryNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeMemoryRefused:        {"MemoryRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeLibraryNotFound:      {"LibraryNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeLibraryRefused:       {"LibraryRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeAttachmentRefused:    {"AttachmentRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeVoiceUnavailable:     {"VoiceUnavailable", BizCodeMeta{503, ApiErrorKindVoiceUnavailable, false}},
	BizCodeVoiceCallFailed:      {"VoiceCallFailed", BizCodeMeta{502, ApiErrorKindVoiceCallFailed, true}},
	BizCodeMediaNotFound:        {"MediaNotFound", BizCodeMeta{404, ApiErrorKindMissing, false}},
	BizCodeMediaRefused:         {"MediaRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeProviderRefused:      {"ProviderRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
	BizCodeSettingRefused:       {"SettingRefused", BizCodeMeta{409, ApiErrorKindRefused, false}},
}

func BizCodeFromCode(code uint32) (BizCode, bool) {
	c := BizCode(code)
	_, ok := bizCodeTable[c]
	return c, ok
}

func (c BizCode) Code() uint32 { return uint32(c) }

func (c BizCode) Name() string {
	if c == BizCodeOk {
		return "Ok"
	}
	if e, ok := bizCodeTable[c]; ok {
		return e.name
	}
	return fmt.Sprintf("BizCode(%d)", uint32(c))
}

func (c BizCode) Meta() BizCodeMeta {
	if e, ok := bizCodeTable[c]; ok {
		return e.meta
	}
	return BizCodeMeta{Status: 500, Kind: ApiErrorKindInternalError, Retryable: true}
}

func (c *BizCode) UnmarshalJSON(data []byte) error {
	var code uint32
	if err := json.Unmarshal(data, &code); err != nil {
		return err
	}
	parsed, ok := BizCodeFromCode(code)
	if !ok {
		return fmt.Errorf("unknown bizCode %d", code)
	}
	*c = parsed
	return nil
}

// VoiceFix is a Settings section a voice problem is fixed in.
type VoiceFix string

const (
	VoiceFixModels VoiceFix = "models"
	VoiceFixMoss   VoiceFix = "moss"
)

func ParseVoiceFix(s string) (VoiceFix, bool) {
	switch VoiceFix(s) {
	case VoiceFixModels, VoiceFixMoss:
		return VoiceFix(s), true
	default:
		return "", false
	}
}

func (v *VoiceFix) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "VoiceFix", ParseVoiceFix, v)
}

// Next describes remediation words and optional runnable command args.
type Next struct {
	Say string    `json:"say"`
	Run *[]string `json:"run,omitempty"`
}

// ApiErrorDetail carries remediation in the envelope's `error` field.
type ApiErrorDetail struct {
	Next     *[]Next   `json:"next,omitempty"`
	Settings *VoiceFix `json:"settings,omitempty"`
	Fix      *Missing  `json:"fix,omitempty"`
}

func (d ApiErrorDetail) IsEmpty() bool {
	return d.Next == nil && d.Settings == nil && d.Fix == nil
}

// ApiError is what a route refuses with.
type ApiError struct {
	BizCode BizCode
	Message string
	Detail  ApiErrorDetail
}

func NewApiError(code BizCode, message string) *ApiError {
	return &ApiError{BizCode: code, Message: message}
}

func (e *ApiError) WithNext(next []Next) *ApiError {
	cp := slices.Clone(next)
	e.Detail.Next = &cp
	return e
}

func (e *ApiError) WithFix(fix Missing) *ApiError {
	e.Detail.Fix = &fix
	return e
}

func (e *ApiError) WithSettings(fix VoiceFix) *ApiError {
	e.Detail.Settings = &fix
	return e
}

func (e *ApiError) Error() string {
	return fmt.Sprintf("%s (%d): %s", e.BizCode.Name(), e.BizCode.Code(), e.Message)
}

// Envelope is every reply on the wire: { bizCode, message, data?, error?, traceId? }.
type Envelope struct {
	BizCode uint32          `json:"bizCode"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *ApiErrorDetail `json:"error,omitempty"`
	TraceId *string         `json:"traceId,omitempty"`
}

// ApiEnvelope is an alias for Envelope matching the task terminology.
type ApiEnvelope = Envelope

func EnvelopeOK(data any) (Envelope, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, err
	}
	if isNullJSON(raw) {
		return EnvelopeVoid(), nil
	}
	return Envelope{
		BizCode: 0,
		Message: "ok",
		Data:    raw,
	}, nil
}

func EnvelopeRawOK(raw json.RawMessage) Envelope {
	if isNullJSON(raw) {
		return EnvelopeVoid()
	}
	return Envelope{
		BizCode: 0,
		Message: "ok",
		Data:    raw,
	}
}

func EnvelopeVoid() Envelope {
	return Envelope{
		BizCode: 0,
		Message: "ok",
	}
}

func EnvelopeFailure(e *ApiError) Envelope {
	var detail *ApiErrorDetail
	if !e.Detail.IsEmpty() {
		d := e.Detail
		detail = &d
	}
	return Envelope{
		BizCode: e.BizCode.Code(),
		Message: e.Message,
		Error:   detail,
	}
}

func (env Envelope) WithTraceID(traceID string) Envelope {
	env.TraceId = NormalizeTraceID(&traceID)
	return env
}

// ApiErr returns the failure this envelope represents, or nil if bizCode == 0.
func (env Envelope) ApiErr() *ApiError {
	if env.BizCode == 0 {
		return nil
	}
	code, ok := BizCodeFromCode(env.BizCode)
	if !ok {
		code = BizCodeInternalError
	}
	var detail ApiErrorDetail
	if env.Error != nil {
		detail = *env.Error
	}
	return &ApiError{
		BizCode: code,
		Message: env.Message,
		Detail:  detail,
	}
}
