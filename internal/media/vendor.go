package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Reason classifies why a vendor HTTP/SSE call failed.
type Reason string

const (
	ReasonCredentials     Reason = "credentials"
	ReasonInvalidInput    Reason = "invalid_input"
	ReasonNetwork         Reason = "network"
	ReasonTimeout         Reason = "timeout"
	ReasonHttpStatus      Reason = "http_status"
	ReasonInvalidResponse Reason = "invalid_response"
	ReasonTooLarge        Reason = "too_large"
)

// Outcome classifies whether a failed vendor call may have taken effect remotely.
type Outcome string

const (
	OutcomeNotSubmitted Outcome = "not_submitted"
	OutcomeRejected     Outcome = "rejected"
	OutcomeUnknown      Outcome = "unknown"
)

// VendorError carries structured failure semantics for MOSS API calls.
type VendorError struct {
	Reason  Reason
	Outcome Outcome
	Status  int
	Code    string
	Message string
}

func newVendorError(reason Reason, outcome Outcome) *VendorError {
	return &VendorError{Reason: reason, Outcome: outcome}
}

func (e *VendorError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "vendor %s (%s)", e.Reason, e.Outcome)
	if e.Status != 0 {
		fmt.Fprintf(&b, " HTTP %d", e.Status)
	}
	if e.Code != "" {
		fmt.Fprintf(&b, " [%s]", e.Code)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// Unknown reports whether the remote side may have processed the request.
func (e *VendorError) Unknown() bool {
	return e != nil && e.Outcome == OutcomeUnknown
}

// Retryable reports whether transient polling/retry is safe (network, timeout, 429, 5xx).
func (e *VendorError) Retryable() bool {
	if e == nil {
		return false
	}
	if e.Reason == ReasonNetwork || e.Reason == ReasonTimeout {
		return true
	}
	return e.Reason == ReasonHttpStatus && (e.Status == 429 || e.Status >= 500)
}

// StreamError represents failure of a vendor SSE stream.
type StreamError struct {
	Vendor  *VendorError
	Mine    string
	Stopped bool
}

func (e *StreamError) Error() string {
	if e.Stopped {
		return "media stream stopped"
	}
	if e.Vendor != nil {
		return e.Vendor.Error()
	}
	return e.Mine
}

// Account holds resolved provider credentials in memory for a media job.
type Account struct {
	Connection  string
	Revision    int64
	Model       string
	Fingerprint string
	Key         string
}

// String redacts the secret key when formatted.
func (a Account) String() string {
	return fmt.Sprintf("Account{connection=%s revision=%d model=%s fingerprint=%s key=[REDACTED]}", a.Connection, a.Revision, a.Model, a.Fingerprint)
}

func keyedAccount(a SceneAccount) Account {
	return Account{
		Connection:  a.Connection,
		Revision:    a.Revision,
		Model:       a.Model,
		Fingerprint: Fingerprint(a.Key),
		Key:         a.Key,
	}
}

// Generated carries a vendor-generated audio asset URL and metadata before local download.
type Generated struct {
	URL         string
	Format      string
	ContentType string
	Usage       *MediaAudioUsage
}

// TaskKind identifies the type of asynchronous MOSS audio task.
type TaskKind string

const (
	TaskKindSpeech          TaskKind = "speech"
	TaskKindVoiceGeneration TaskKind = "voice_generation"
	TaskKindTranscription   TaskKind = "transcription"
)

// TaskState describes a polled MOSS audio task's result.
type TaskState string

const (
	TaskStateWaiting       TaskState = "waiting"
	TaskStateFailed        TaskState = "failed"
	TaskStateAudio         TaskState = "audio"
	TaskStateTranscription TaskState = "transcription"
)

// Task is the decoded response from GET /audio/tasks/{id}.
type Task struct {
	State     TaskState
	Kind      TaskKind
	Audio     *Generated
	Text      string
	Segments  []MediaAudioSegment
	Usage     *MediaAudioUsage
}

// Uploaded indicates the vendor's processing status for an uploaded input file.
type Uploaded string

const (
	UploadedReady    Uploaded = "ready"
	UploadedRejected Uploaded = "rejected"
	UploadedUnknown  Uploaded = "unknown"
)

// SpeechVendorEvent is one decoded SSE event from /audio/speech.
type SpeechVendorEvent struct {
	Kind       string // "task_created" | "created" | "delta" | "done"
	TaskID     string
	SampleRate int64
	Channels   int64
	BitDepth   int64
	Audio      []byte
	Usage      *MediaAudioUsage
	Duration   *float64
}

// TranscriptionVendorEvent is one decoded SSE event from /audio/transcriptions.
type TranscriptionVendorEvent struct {
	Kind    string // "task_created" | "delta" | "segment" | "done"
	TaskID  string
	Delta   string
	Index   int64
	Segment *MediaAudioSegment
	Text    string
	Usage   *MediaAudioUsage
}

// MossBody stores a validated JSON request payload ready to send to MOSS.
type MossBody struct {
	raw   json.RawMessage
	model string
	fmt   string
}

// Clone returns a deep copy of the JSON body.
func (b MossBody) Clone() MossBody {
	cp := make(json.RawMessage, len(b.raw))
	copy(cp, b.raw)
	return MossBody{raw: cp, model: b.model, fmt: b.fmt}
}

// Bytes returns the serialized JSON payload.
func (b MossBody) Bytes() []byte {
	return b.raw
}

// MultipartPart represents one form-data field or file part.
type MultipartPart struct {
	Name     string
	Filename string
	Kind     string
	Body     io.Reader
}

// Moss is the MOSS multimodal API client routed through Fetcher.
type Moss struct {
	Fetch Fetcher
}

var (
	rejectedStatuses = []int{400, 401, 403, 413, 422, 429}
	supportedFormats = []string{"mp3", "wav", "pcm", "flac", "aac", "opus"}
	pauseAnyRe       = regexp.MustCompile(`\[pause[^\]]*\]`)
	pauseGoodRe      = regexp.MustCompile(`^\[pause (?:0\.[1-9]\d*|[1-9](?:\.\d+)?|10(?:\.0+)?)s\]$`)
)

func invalidInputErr() *VendorError {
	return newVendorError(ReasonInvalidInput, OutcomeNotSubmitted)
}

func invalidResponseErr() *VendorError {
	return newVendorError(ReasonInvalidResponse, OutcomeUnknown)
}

func badKey(key string) bool {
	if strings.TrimSpace(key) == "" {
		return true
	}
	for _, r := range key {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func codePoints(s string, minLen, maxLen int) bool {
	n := utf8.RuneCountInString(s)
	return n >= minLen && n <= maxLen
}

func textOK(s string, maxLen int) bool {
	if !codePoints(s, 1, maxLen) {
		return false
	}
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

// AudioIDOK validates MOSS audio/voice/task identifiers (1..=256 ASCII alnum/_/-).
func AudioIDOK(s string) bool {
	if len(s) < 1 || len(s) > 256 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !alnum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func fileIDOK(id string) bool {
	if !codePoints(id, 1, 256) || id == "." || id == ".." {
		return false
	}
	for _, c := range id {
		if unicode.IsSpace(c) || unicode.IsControl(c) || c == '/' || c == '\\' || c == '?' || c == '#' {
			return false
		}
	}
	return true
}

func httpsURLOK(s string, maxLen int) bool {
	if len(s) > maxLen {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

// AudioMimes returns accepted MIME types for a MOSS audio output format.
func AudioMimes(format string) []string {
	switch format {
	case "mp3":
		return []string{"audio/mpeg", "audio/mp3"}
	case "wav":
		return []string{"audio/wav", "audio/x-wav", "audio/wave"}
	case "pcm":
		return []string{"audio/pcm", "audio/l16", "application/octet-stream"}
	case "flac":
		return []string{"audio/flac", "audio/x-flac"}
	case "aac":
		return []string{"audio/aac", "audio/aacp"}
	case "opus":
		return []string{"audio/opus", "audio/ogg", "application/ogg"}
	default:
		return nil
	}
}

func isFlashSpeechModel(model string) bool {
	return strings.HasPrefix(model, "moss-tts-2.0-flash") || strings.HasPrefix(model, "moss-tts-1.5-flash")
}

// ReadMax reads up to max bytes from r, honoring stop cancellation.
func ReadMax(r io.Reader, max int, stop *Stop) ([]byte, *VendorError) {
	var out bytes.Buffer
	buf := make([]byte, 16384)
	for {
		if stop != nil && stop.Aborted() {
			return nil, newVendorError(ReasonNetwork, OutcomeUnknown)
		}
		n, err := r.Read(buf)
		if n > 0 {
			if out.Len()+n > max {
				return nil, newVendorError(ReasonTooLarge, OutcomeUnknown)
			}
			out.Write(buf[:n])
		}
		if err == io.EOF {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, newVendorError(ReasonNetwork, OutcomeUnknown)
		}
	}
}

type wireErrorBody struct {
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func classifyHTTPStatus(status int, raw []byte, rejectedNotFoundCodes []string, includeCode bool) *VendorError {
	var parsedCode, parsedMsg string
	if includeCode || (status == 404 && len(rejectedNotFoundCodes) > 0) {
		var wb wireErrorBody
		if json.Unmarshal(raw, &wb) == nil && wb.Error != nil {
			parsedCode = wb.Error.Code
			parsedMsg = wb.Error.Message
		}
	}
	missing := status == 404 && slices.Contains(rejectedNotFoundCodes, parsedCode)
	outcome := OutcomeUnknown
	if slices.Contains(rejectedStatuses, status) || missing {
		outcome = OutcomeRejected
	}
	ve := &VendorError{
		Reason:  ReasonHttpStatus,
		Outcome: outcome,
		Status:  status,
	}
	if includeCode {
		ve.Code = parsedCode
		ve.Message = parsedMsg
	}
	return ve
}

// SanitizeMultipartHeaderValue strips quotes, CR, LF, and NUL to prevent header injection.
func SanitizeMultipartHeaderValue(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, c := range raw {
		if c == '"' || c == '\r' || c == '\n' || c == 0 {
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// BuildMultipart constructs a streaming multipart/form-data reader with sanitized headers.
func BuildMultipart(parts []MultipartPart) (string, io.Reader) {
	boundary := "vibevalley-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	readers := make([]io.Reader, 0, len(parts)*3+1)
	for _, p := range parts {
		name := SanitizeMultipartHeaderValue(p.Name)
		var head strings.Builder
		fmt.Fprintf(&head, "--%s\r\ncontent-disposition: form-data; name=\"%s\"", boundary, name)
		if p.Filename != "" {
			filename := SanitizeMultipartHeaderValue(p.Filename)
			kind := SanitizeMultipartHeaderValue(p.Kind)
			fmt.Fprintf(&head, "; filename=\"%s\"\r\ncontent-type: %s", filename, kind)
		}
		head.WriteString("\r\n\r\n")
		readers = append(readers, strings.NewReader(head.String()), p.Body, strings.NewReader("\r\n"))
	}
	readers = append(readers, strings.NewReader(fmt.Sprintf("--%s--\r\n", boundary)))
	return "multipart/form-data; boundary=" + boundary, io.MultiReader(readers...)
}

type layoutPrompt struct {
	Summary        layoutSummary `json:"summary"`
	Items          []layoutItem  `json:"items"`
	BboxFormat     string        `json:"bbox_format"`
	BboxCoordSpace string        `json:"bbox_coord_space"`
}

type layoutSummary struct {
	Caption string   `json:"caption"`
	Meta    []string `json:"meta,omitempty"`
	Canvas  *string  `json:"canvas,omitempty"`
}

type layoutItem struct {
	Label   string     `json:"label"`
	Caption string     `json:"caption"`
	Text    *string    `json:"text,omitempty"`
	Bbox    [4]float64 `json:"bbox"`
}

func validateImagePrompt(r MediaImageRequest) (string, *VendorError) {
	if !idOK(r.ID) ||
		!textOK(r.Prompt, 4000) ||
		r.Width < 256 || r.Width > 2048 ||
		r.Height < 256 || r.Height > 2048 ||
		r.Width%16 != 0 || r.Height%16 != 0 ||
		r.Width*r.Height > 2_097_152 ||
		(r.Steps != nil && (*r.Steps < 1 || *r.Steps > 100)) ||
		(r.Guidance != nil && (math.IsNaN(*r.Guidance) || math.IsInf(*r.Guidance, 0) || *r.Guidance < 0 || *r.Guidance > 10)) ||
		(r.NegativePrompt != nil && utf8.RuneCountInString(*r.NegativePrompt) > 4000) {
		return "", invalidInputErr()
	}
	if r.Format != MediaImageFormatLayout {
		return r.Prompt, nil
	}
	dec := json.NewDecoder(strings.NewReader(r.Prompt))
	dec.DisallowUnknownFields()
	var layout layoutPrompt
	if err := dec.Decode(&layout); err != nil {
		return "", invalidInputErr()
	}
	if !textOK(layout.Summary.Caption, 4000) ||
		(layout.Summary.Canvas != nil && *layout.Summary.Canvas == "") ||
		layout.BboxFormat != "yxyx" ||
		layout.BboxCoordSpace != "abs_centralized" ||
		len(layout.Items) == 0 || len(layout.Items) > 100 {
		return "", invalidInputErr()
	}
	for _, m := range layout.Summary.Meta {
		if m == "" {
			return "", invalidInputErr()
		}
	}
	halfH, halfW := float64(r.Height)/2.0, float64(r.Width)/2.0
	for _, item := range layout.Items {
		b := item.Bbox
		if item.Label == "" || !textOK(item.Caption, 4000) {
			return "", invalidInputErr()
		}
		for _, v := range b {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return "", invalidInputErr()
			}
		}
		if b[0] >= b[2] || b[1] >= b[3] || b[0] < -halfH || b[2] > halfH || b[1] < -halfW || b[3] > halfW {
			return "", invalidInputErr()
		}
	}
	raw, err := json.Marshal(layout)
	if err != nil || utf8.RuneCount(raw) > 4000 {
		return "", invalidInputErr()
	}
	return string(raw), nil
}

// ValidateImageRequest validates image request constraints including layout bbox geometry.
func ValidateImageRequest(r MediaImageRequest) error {
	if _, err := validateImagePrompt(r); err != nil {
		return err
	}
	return nil
}

type wireImagePayload struct {
	Model             string  `json:"model"`
	Prompt            string  `json:"prompt"`
	Size              string  `json:"size"`
	N                 int     `json:"n"`
	ResponseFormat    string  `json:"response_format"`
	PromptEnhance     bool    `json:"prompt_enhance"`
	OutputWatermark   struct {
		Enabled bool `json:"enabled"`
	} `json:"output_watermark"`
	Seed              *int64   `json:"seed,omitempty"`
	NumInferenceSteps *int64   `json:"num_inference_steps,omitempty"`
	GuidanceScale     *float64 `json:"guidance_scale,omitempty"`
	NegativePrompt    *string  `json:"negative_prompt,omitempty"`
}

// PrepareImage builds a validated MOSS /images/generations payload.
func PrepareImage(model string, r MediaImageRequest) (MossBody, *VendorError) {
	if !slices.Contains(ImageModels, model) {
		return MossBody{}, invalidInputErr()
	}
	prompt, verr := validateImagePrompt(r)
	if verr != nil {
		return MossBody{}, verr
	}
	payload := wireImagePayload{
		Model:             model,
		Prompt:            prompt,
		Size:              fmt.Sprintf("%dx%d", r.Width, r.Height),
		N:                 1,
		ResponseFormat:    "url",
		PromptEnhance:     r.Enhance,
		Seed:              r.Seed,
		NumInferenceSteps: r.Steps,
		GuidanceScale:     r.Guidance,
		NegativePrompt:    r.NegativePrompt,
	}
	payload.OutputWatermark.Enabled = r.Watermark
	raw, err := json.Marshal(payload)
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model}, nil
}

type wireSpeechPayload struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	VoiceID        string `json:"voice_id"`
	ResponseFormat string `json:"response_format"`
	DeliveryMethod string `json:"delivery_method,omitempty"`
	Stream         bool   `json:"stream"`
	StreamFormat   string `json:"stream_format,omitempty"`
	Async          *bool  `json:"async,omitempty"`
}

// PrepareSpeech builds a validated MOSS /audio/speech payload.
func PrepareSpeech(model, text, voice, format string) (MossBody, *VendorError) {
	flash := isFlashSpeechModel(model)
	pausesOK := true
	if !flash {
		pausesOK = !strings.Contains(text, "[pause")
	} else {
		for _, m := range pauseAnyRe.FindAllString(text, -1) {
			if !pauseGoodRe.MatchString(m) {
				pausesOK = false
				break
			}
		}
	}
	if !slices.Contains(SpeechModels, model) || !textOK(text, 10000) || !AudioIDOK(voice) || !slices.Contains(supportedFormats, format) || !pausesOK {
		return MossBody{}, invalidInputErr()
	}
	payload := wireSpeechPayload{
		Model:          model,
		Input:          text,
		VoiceID:        voice,
		ResponseFormat: format,
		DeliveryMethod: "url",
		Stream:         false,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model, fmt: format}, nil
}

type wireSpeakersPayload struct {
	Model          string `json:"model"`
	Speakers       []struct {
		ID      string `json:"id"`
		VoiceID string `json:"voice_id"`
	} `json:"speakers"`
	Segments []struct {
		Speaker string `json:"speaker"`
		Text    string `json:"text"`
	} `json:"segments"`
	ResponseFormat string `json:"response_format"`
	DeliveryMethod string `json:"delivery_method"`
	Async          bool   `json:"async"`
}

// PrepareSpeakers builds a validated MOSS /audio/speech/speakers payload.
func PrepareSpeakers(model string, sp []MediaSpeakerSpec, sg []MediaSpeakerSegment, format string) (MossBody, *VendorError) {
	if len(sp) < 1 || len(sp) > 100 || len(sg) < 1 || len(sg) > 1000 {
		return MossBody{}, invalidInputErr()
	}
	ids := make(map[string]struct{}, len(sp))
	for _, s := range sp {
		if !textOK(s.ID, 256) || !AudioIDOK(s.Voice) {
			return MossBody{}, invalidInputErr()
		}
		if _, dup := ids[s.ID]; dup {
			return MossBody{}, invalidInputErr()
		}
		ids[s.ID] = struct{}{}
	}
	totalRunes := 0
	for _, s := range sg {
		totalRunes += utf8.RuneCountInString(s.Text)
		if _, ok := ids[s.Speaker]; !ok || !textOK(s.Text, 10000) || totalRunes > 10000 {
			return MossBody{}, invalidInputErr()
		}
	}
	if !slices.Contains(SpeakersModels, model) || !slices.Contains(supportedFormats, format) {
		return MossBody{}, invalidInputErr()
	}
	var payload wireSpeakersPayload
	payload.Model = model
	payload.ResponseFormat = format
	payload.DeliveryMethod = "url"
	payload.Async = true
	for _, s := range sp {
		payload.Speakers = append(payload.Speakers, struct {
			ID      string `json:"id"`
			VoiceID string `json:"voice_id"`
		}{ID: s.ID, VoiceID: s.Voice})
	}
	for _, s := range sg {
		payload.Segments = append(payload.Segments, struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
		}{Speaker: s.Speaker, Text: s.Text})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model, fmt: format}, nil
}

type wireDesignPayload struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Instruction    string `json:"instruction"`
	ResponseFormat string `json:"response_format"`
	DeliveryMethod string `json:"delivery_method"`
	CreateVoice    bool   `json:"create_voice"`
	Async          bool   `json:"async"`
}

// PrepareDesign builds a validated MOSS /audio/voice/generations payload.
func PrepareDesign(model, text, instruction, format string) (MossBody, *VendorError) {
	if !slices.Contains(VoiceDesignModels, model) || !textOK(text, 10000) || !textOK(instruction, 10000) || !slices.Contains(supportedFormats, format) {
		return MossBody{}, invalidInputErr()
	}
	raw, err := json.Marshal(wireDesignPayload{
		Model:          model,
		Input:          text,
		Instruction:    instruction,
		ResponseFormat: format,
		DeliveryMethod: "url",
		CreateVoice:    false,
		Async:          true,
	})
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model, fmt: format}, nil
}

type wireTranscriptionPayload struct {
	Model          string   `json:"model"`
	FileID         string   `json:"file_id"`
	ResponseFormat string   `json:"response_format"`
	Async          bool     `json:"async"`
	Stream         bool     `json:"stream"`
	Diarize        *bool    `json:"diarize,omitempty"`
	Keyterms       []string `json:"keyterms,omitempty"`
}

// PrepareTranscription builds a validated MOSS /audio/transcriptions payload.
func PrepareTranscription(model, fileID string, diarize *bool, keyterms []string) (MossBody, *VendorError) {
	if len(keyterms) > 20 {
		return MossBody{}, invalidInputErr()
	}
	for _, kt := range keyterms {
		if !textOK(kt, 30) {
			return MossBody{}, invalidInputErr()
		}
	}
	if !slices.Contains(TranscriptionModels, model) || !AudioIDOK(fileID) {
		return MossBody{}, invalidInputErr()
	}
	raw, err := json.Marshal(wireTranscriptionPayload{
		Model:          model,
		FileID:         fileID,
		ResponseFormat: "json",
		Async:          true,
		Stream:         false,
		Diarize:        diarize,
		Keyterms:       keyterms,
	})
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model}, nil
}

// StreamsTranscripts reports whether the prepared transcription body supports SSE streaming.
func StreamsTranscripts(body MossBody) bool {
	return strings.HasPrefix(body.model, "moss-transcribe-diarize-")
}

type wireUnderstandingContentPart struct {
	Type   string `json:"type"`
	Text   string `json:"text,omitempty"`
	FileID string `json:"file_id,omitempty"`
}

type wireUnderstandingPayload struct {
	Model string `json:"model"`
	Input []struct {
		Role    string                         `json:"role"`
		Content []wireUnderstandingContentPart `json:"content"`
	} `json:"input"`
	MaxOutputTokens int64 `json:"max_output_tokens"`
}

// UnderstandingInput pairs an input kind with its remote file ID.
type UnderstandingInput struct {
	Kind   MediaInputKind
	FileID string
}

// PrepareUnderstanding builds a validated MOSS /responses understanding payload.
func PrepareUnderstanding(model, text string, inputs []UnderstandingInput, maxTokens int64) (MossBody, *VendorError) {
	allImages := len(inputs) >= 1 && len(inputs) <= 5
	for _, in := range inputs {
		if in.Kind != MediaInputKindImage {
			allImages = false
			break
		}
	}
	singleVideo := len(inputs) == 1 && inputs[0].Kind == MediaInputKindVideo
	if !slices.Contains(UnderstandingModels, model) || !textOK(text, 64000) || !(allImages || singleVideo) || maxTokens < 1 || maxTokens > 8192 {
		return MossBody{}, invalidInputErr()
	}
	parts := []wireUnderstandingContentPart{{Type: "input_text", Text: text}}
	for _, in := range inputs {
		if !textOK(in.FileID, 256) {
			return MossBody{}, invalidInputErr()
		}
		typ := "input_image"
		if in.Kind == MediaInputKindVideo {
			typ = "input_video"
		}
		parts = append(parts, wireUnderstandingContentPart{Type: typ, FileID: in.FileID})
	}
	var payload wireUnderstandingPayload
	payload.Model = model
	payload.MaxOutputTokens = maxTokens
	payload.Input = []struct {
		Role    string                         `json:"role"`
		Content []wireUnderstandingContentPart `json:"content"`
	}{{Role: "user", Content: parts}}
	raw, err := json.Marshal(payload)
	if err != nil {
		return MossBody{}, invalidInputErr()
	}
	return MossBody{raw: raw, model: model}, nil
}

type vendorCall struct {
	key         string
	method      string
	path        string
	contentType string
	body        io.Reader
	timeout     time.Duration
	audio       bool
	stop        *Stop
}

func (m Moss) send(ctx context.Context, req vendorCall, accept string) (*HTTPResponse, *VendorError) {
	if badKey(req.key) {
		return nil, newVendorError(ReasonCredentials, OutcomeNotSubmitted)
	}
	if m.Fetch == nil {
		return nil, newVendorError(ReasonNetwork, OutcomeUnknown)
	}
	headers := [][2]string{
		{"authorization", "Bearer " + req.key},
		{"accept", accept},
	}
	if req.contentType != "" {
		headers = append(headers, [2]string{"content-type", req.contentType})
	}
	if req.stop != nil {
		ctx = req.stop.Context()
	}
	resp, err := m.Fetch.Fetch(ctx, HTTPRequest{
		Method:  req.method,
		URL:     MossBaseURL + req.path,
		Headers: headers,
		Body:    req.body,
		Timeout: req.timeout,
	})
	if err != nil {
		if errors.Is(err, ErrFetchTimeout) || errors.Is(err, context.DeadlineExceeded) {
			return nil, newVendorError(ReasonTimeout, OutcomeUnknown)
		}
		ve := newVendorError(ReasonNetwork, OutcomeUnknown)
		ve.Message = err.Error()
		return nil, ve
	}
	return resp, nil
}

func (m Moss) callJSON(ctx context.Context, req vendorCall, dst any) *VendorError {
	resp, verr := m.send(ctx, req, "application/json")
	if verr != nil {
		return verr
	}
	defer func() { _ = resp.Body.Close() }()
	raw, verr := ReadMax(resp.Body, 1<<20, req.stop)
	if verr != nil {
		return verr
	}
	if resp.Status < 200 || resp.Status >= 300 {
		var notFound []string
		if req.audio {
			notFound = []string{"voice_not_found", "task_not_found"}
		}
		return classifyHTTPStatus(resp.Status, raw, notFound, true)
	}
	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			return invalidResponseErr()
		}
	}
	return nil
}

type wireAudioUsage struct {
	InputCharacters   *int64   `json:"input_characters"`
	PromptTokens      *int64   `json:"prompt_tokens"`
	CompletionTokens  *int64   `json:"completion_tokens"`
	TotalTokens       *int64   `json:"total_tokens"`
	InputAudioSeconds *float64 `json:"input_audio_seconds"`
}

func convertAudioUsage(u *wireAudioUsage) (*MediaAudioUsage, bool) {
	if u == nil {
		return nil, true
	}
	for _, p := range []*int64{u.InputCharacters, u.PromptTokens, u.CompletionTokens, u.TotalTokens} {
		if p != nil && *p < 0 {
			return nil, false
		}
	}
	if u.InputAudioSeconds != nil {
		v := *u.InputAudioSeconds
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return nil, false
		}
	}
	return &MediaAudioUsage{
		InputCharacters:   u.InputCharacters,
		PromptTokens:      u.PromptTokens,
		CompletionTokens:  u.CompletionTokens,
		TotalTokens:       u.TotalTokens,
		InputAudioSeconds: u.InputAudioSeconds,
	}, true
}

func convertAudioResult(rawURL, format, contentType string, u *wireAudioUsage) (*Generated, bool) {
	if !httpsURLOK(rawURL, 8192) || !slices.Contains(supportedFormats, format) || !codePoints(contentType, 1, 256) {
		return nil, false
	}
	bare := contentType
	if idx := strings.IndexByte(bare, ';'); idx >= 0 {
		bare = bare[:idx]
	}
	bare = strings.ToLower(strings.TrimSpace(bare))
	if !slices.Contains(AudioMimes(format), bare) {
		return nil, false
	}
	usage, ok := convertAudioUsage(u)
	if !ok {
		return nil, false
	}
	return &Generated{
		URL:         rawURL,
		Format:      format,
		ContentType: contentType,
		Usage:       usage,
	}, true
}

func convertSegment(speaker, text string, start, end float64) (MediaAudioSegment, bool) {
	if !codePoints(speaker, 1, 256) || math.IsNaN(start) || math.IsInf(start, 0) || math.IsNaN(end) || math.IsInf(end, 0) || start < 0 || end < start {
		return MediaAudioSegment{}, false
	}
	return MediaAudioSegment{Speaker: speaker, Text: text, Start: start, End: end}, true
}

// Image calls POST /images/generations.
func (m Moss) Image(ctx context.Context, key string, body MossBody, width, height int64, stop *Stop) (string, MediaImageUsage, *VendorError) {
	var resp struct {
		Created *int64 `json:"created"`
		Data    []struct {
			URL string `json:"url"`
		} `json:"data"`
		Usage struct {
			GeneratedImages int64 `json:"generated_images"`
			OutputWidth     int64 `json:"output_width"`
			OutputHeight    int64 `json:"output_height"`
		} `json:"usage"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/images/generations",
		contentType: "application/json",
		body:        bytes.NewReader(body.raw),
		timeout:     900 * time.Second,
		stop:        stop,
	}, &resp); verr != nil {
		return "", MediaImageUsage{}, verr
	}
	if resp.Created == nil || len(resp.Data) != 1 || resp.Usage.GeneratedImages != 1 || resp.Usage.OutputWidth != width || resp.Usage.OutputHeight != height {
		return "", MediaImageUsage{}, invalidResponseErr()
	}
	if !httpsURLOK(resp.Data[0].URL, 8192) {
		return "", MediaImageUsage{}, invalidResponseErr()
	}
	return resp.Data[0].URL, MediaImageUsage{Images: 1, Width: width, Height: height}, nil
}

// SpeechGenerate calls synchronous POST /audio/speech.
func (m Moss) SpeechGenerate(ctx context.Context, key string, body MossBody, stop *Stop) (Generated, *VendorError) {
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return Generated{}, invalidInputErr()
	}
	f := false
	payload.Async = &f
	raw, _ := json.Marshal(payload)

	var resp struct {
		Object         string          `json:"object"`
		Status         string          `json:"status"`
		ID             string          `json:"id"`
		URL            string          `json:"url"`
		ResponseFormat string          `json:"response_format"`
		ContentType    string          `json:"content_type"`
		Usage          *wireAudioUsage `json:"usage"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/audio/speech",
		contentType: "application/json",
		body:        bytes.NewReader(raw),
		timeout:     300 * time.Second,
		audio:       true,
		stop:        stop,
	}, &resp); verr != nil {
		return Generated{}, verr
	}
	if resp.Object != "audio.speech" || resp.Status != "SUCCESS" || !AudioIDOK(resp.ID) {
		return Generated{}, invalidResponseErr()
	}
	g, ok := convertAudioResult(resp.URL, resp.ResponseFormat, resp.ContentType, resp.Usage)
	if !ok {
		return Generated{}, invalidResponseErr()
	}
	return *g, nil
}

// Submit starts an async MOSS audio task and returns its task_id.
func (m Moss) Submit(ctx context.Context, key, path string, body MossBody, stop *Stop) (string, *VendorError) {
	var resp struct {
		TaskID string `json:"task_id"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        path,
		contentType: "application/json",
		body:        bytes.NewReader(body.raw),
		timeout:     300 * time.Second,
		audio:       true,
		stop:        stop,
	}, &resp); verr != nil {
		return "", verr
	}
	if !AudioIDOK(resp.TaskID) {
		return "", invalidResponseErr()
	}
	return resp.TaskID, nil
}

// SpeechTask submits an asynchronous POST /audio/speech job.
func (m Moss) SpeechTask(ctx context.Context, key string, body MossBody, stop *Stop) (string, *VendorError) {
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return "", invalidInputErr()
	}
	t := true
	payload.Async = &t
	raw, _ := json.Marshal(payload)
	return m.Submit(ctx, key, "/audio/speech", MossBody{raw: raw, model: body.model, fmt: body.fmt}, stop)
}

// Task polls GET /audio/tasks/{id}.
func (m Moss) Task(ctx context.Context, key, id string, stop *Stop) (Task, *VendorError) {
	if !AudioIDOK(id) {
		return Task{}, invalidInputErr()
	}
	var resp struct {
		Object         string `json:"object"`
		ID             string `json:"id"`
		Status         string `json:"status"`
		CreatedAt      int64  `json:"created_at"`
		UpdatedAt      int64  `json:"updated_at"`
		URL            string `json:"url"`
		ResponseFormat string `json:"response_format"`
		ContentType    string `json:"content_type"`
		Text           *string `json:"text"`
		Segments       []struct {
			Speaker string  `json:"speaker"`
			Text    string  `json:"text"`
			Start   float64 `json:"start"`
			End     float64 `json:"end"`
		} `json:"segments"`
		Usage *wireAudioUsage `json:"usage"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:     key,
		method:  "GET",
		path:    "/audio/tasks/" + id,
		timeout: 30 * time.Second,
		audio:   true,
		stop:    stop,
	}, &resp); verr != nil {
		return Task{}, verr
	}
	var kind TaskKind
	switch resp.Object {
	case "audio.speech":
		kind = TaskKindSpeech
	case "audio.voice_generation":
		kind = TaskKindVoiceGeneration
	case "audio.transcription":
		kind = TaskKindTranscription
	default:
		return Task{}, invalidResponseErr()
	}
	if resp.ID != id || resp.UpdatedAt < resp.CreatedAt {
		return Task{}, invalidResponseErr()
	}
	switch resp.Status {
	case "PENDING", "PROCESSING":
		return Task{State: TaskStateWaiting, Kind: kind}, nil
	case "FAILED":
		return Task{State: TaskStateFailed, Kind: kind}, nil
	case "SUCCESS":
		if kind == TaskKindTranscription {
			if resp.Text == nil || len(resp.Segments) > 10000 {
				return Task{}, invalidResponseErr()
			}
			segs := make([]MediaAudioSegment, 0, len(resp.Segments))
			for _, s := range resp.Segments {
				seg, ok := convertSegment(s.Speaker, s.Text, s.Start, s.End)
				if !ok {
					return Task{}, invalidResponseErr()
				}
				segs = append(segs, seg)
			}
			usage, ok := convertAudioUsage(resp.Usage)
			if !ok {
				return Task{}, invalidResponseErr()
			}
			return Task{State: TaskStateTranscription, Kind: kind, Text: *resp.Text, Segments: segs, Usage: usage}, nil
		}
		g, ok := convertAudioResult(resp.URL, resp.ResponseFormat, resp.ContentType, resp.Usage)
		if !ok {
			return Task{}, invalidResponseErr()
		}
		return Task{State: TaskStateAudio, Kind: kind, Audio: g}, nil
	default:
		return Task{}, invalidResponseErr()
	}
}

// sseEvent represents a decoded Server-Sent Event.
type sseEvent struct {
	event string
	data  string
	retry bool
}

// sseDecoder preserves multibyte UTF-8 across arbitrary network chunk splits.
type sseDecoder struct {
	maxLine int
	lineBuf []byte
	event   string
	data    []string
	hasRetry bool
}

func (d *sseDecoder) push(chunk []byte) ([]sseEvent, bool) {
	var out []sseEvent
	for _, b := range chunk {
		if b == '\n' {
			line := d.lineBuf
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			d.lineBuf = d.lineBuf[:0]
			if ev, ok := d.feedLine(string(line)); ok {
				out = append(out, ev)
			}
			continue
		}
		d.lineBuf = append(d.lineBuf, b)
		if len(d.lineBuf) > d.maxLine {
			return nil, false
		}
	}
	return out, true
}

func (d *sseDecoder) feedLine(line string) (sseEvent, bool) {
	if line == "" {
		if d.event == "" && len(d.data) == 0 && !d.hasRetry {
			return sseEvent{}, false
		}
		ev := sseEvent{
			event: d.event,
			data:  strings.Join(d.data, "\n"),
			retry: d.hasRetry,
		}
		d.event = ""
		d.data = d.data[:0]
		d.hasRetry = false
		return ev, true
	}
	if strings.HasPrefix(line, ":") {
		return sseEvent{}, false
	}
	field, value, hasColon := strings.Cut(line, ":")
	if hasColon && strings.HasPrefix(value, " ") {
		value = value[1:]
	}
	switch field {
	case "event":
		d.event = value
	case "data":
		d.data = append(d.data, value)
	case "retry":
		d.hasRetry = true
	}
	return sseEvent{}, false
}

func (m Moss) streamSSE(
	ctx context.Context,
	key, path string,
	rawBody []byte,
	timeout time.Duration,
	maxEventBytes, maxWireBytes int,
	rejectedNotFound []string,
	stop *Stop,
	handle func(ev sseEvent) (done bool, err *StreamError),
) *StreamError {
	started := time.Now()
	resp, verr := m.send(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        path,
		contentType: "application/json",
		body:        bytes.NewReader(rawBody),
		timeout:     timeout,
		audio:       true,
		stop:        stop,
	}, "text/event-stream")
	if verr != nil {
		return &StreamError{Vendor: verr}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.Status < 200 || resp.Status >= 300 {
		raw, rerr := ReadMax(resp.Body, 1<<20, stop)
		if rerr != nil {
			return &StreamError{Vendor: rerr}
		}
		return &StreamError{Vendor: classifyHTTPStatus(resp.Status, raw, rejectedNotFound, false)}
	}
	if resp.MediaType() != "text/event-stream" {
		return &StreamError{Vendor: invalidResponseErr()}
	}

	dec := sseDecoder{maxLine: maxEventBytes}
	buf := make([]byte, 16384)
	total := 0
	count := 0
	done := false
	tooLarge := func() *StreamError { return &StreamError{Vendor: newVendorError(ReasonTooLarge, OutcomeUnknown)} }

	for {
		if stop != nil && stop.Aborted() {
			return &StreamError{Stopped: true}
		}
		if time.Since(started) > timeout {
			return &StreamError{Vendor: newVendorError(ReasonTimeout, OutcomeUnknown)}
		}
		n, err := resp.Body.Read(buf)
		if n > 0 {
			total += n
			if total > maxWireBytes {
				return tooLarge()
			}
			events, ok := dec.push(buf[:n])
			if !ok {
				return tooLarge()
			}
			for _, ev := range events {
				if ev.retry {
					return &StreamError{Vendor: invalidResponseErr()}
				}
				if ev.data == "" && ev.event == "" {
					continue
				}
				if len(ev.data) > maxEventBytes {
					return tooLarge()
				}
				count++
				if count > 100_000 {
					return tooLarge()
				}
				isDone, serr := handle(ev)
				if serr != nil {
					return serr
				}
				if isDone {
					done = true
					break
				}
			}
		}
		if done {
			break
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return &StreamError{Vendor: newVendorError(ReasonNetwork, OutcomeUnknown)}
		}
	}
	if !done {
		return &StreamError{Vendor: invalidResponseErr()}
	}
	return nil
}

// SpeechStream streams SSE speech events from POST /audio/speech into emit.
func (m Moss) SpeechStream(ctx context.Context, key string, body MossBody, stop *Stop, emit func(SpeechVendorEvent) error) *StreamError {
	if !isFlashSpeechModel(body.model) || body.fmt != "pcm" {
		return &StreamError{Vendor: invalidInputErr()}
	}
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return &StreamError{Vendor: invalidInputErr()}
	}
	f := false
	payload.DeliveryMethod = ""
	payload.Stream = true
	payload.StreamFormat = "sse"
	payload.Async = &f
	raw, _ := json.Marshal(payload)

	var (
		frame int64
		audio int
		task  bool
	)
	return m.streamSSE(ctx, key, "/audio/speech", raw, 300*time.Second, 1<<20, 192<<20, []string{"voice_not_found"}, stop, func(ev sseEvent) (bool, *StreamError) {
		var wire struct {
			Type       string          `json:"type"`
			TaskID     string          `json:"task_id"`
			Format     string          `json:"format"`
			SampleRate int64           `json:"sample_rate"`
			Channels   int64           `json:"channels"`
			BitDepth   int64           `json:"bit_depth"`
			Audio      string          `json:"audio"`
			Usage      *wireAudioUsage `json:"usage"`
			MetaInfo   *struct {
				Performance *struct {
					AudioDurationS *float64 `json:"audio_duration_s"`
				} `json:"performance"`
			} `json:"meta_info"`
		}
		if err := json.Unmarshal([]byte(ev.data), &wire); err != nil {
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
		if ev.event != "" && ev.event != "message" && ev.event != wire.Type {
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
		switch wire.Type {
		case "task.created":
			if task || frame != 0 || !AudioIDOK(wire.TaskID) {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			task = true
			if err := emit(SpeechVendorEvent{Kind: "task_created", TaskID: wire.TaskID}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.created":
			if frame != 0 || wire.Format != "pcm" ||
				wire.SampleRate < 8000 || wire.SampleRate > 192000 ||
				wire.Channels < 1 || wire.Channels > 8 ||
				(wire.BitDepth != 8 && wire.BitDepth != 16 && wire.BitDepth != 24 && wire.BitDepth != 32) {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			frame = wire.Channels * wire.BitDepth / 8
			if err := emit(SpeechVendorEvent{Kind: "created", SampleRate: wire.SampleRate, Channels: wire.Channels, BitDepth: wire.BitDepth}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.audio.delta":
			cleaned := strings.NewReplacer("\n", "", "\r", "").Replace(wire.Audio)
			if frame == 0 || cleaned == "" {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			decoded, err := base64.StdEncoding.DecodeString(cleaned)
			if err != nil || len(decoded) == 0 {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			audio += len(decoded)
			if len(decoded) > 512<<10 || audio > 128<<20 {
				return false, &StreamError{Vendor: newVendorError(ReasonTooLarge, OutcomeUnknown)}
			}
			if err := emit(SpeechVendorEvent{Kind: "delta", Audio: decoded}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.audio.done":
			if frame == 0 || audio == 0 || audio%int(frame) != 0 {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			usage, _ := convertAudioUsage(wire.Usage)
			var dur *float64
			if wire.MetaInfo != nil && wire.MetaInfo.Performance != nil {
				dur = wire.MetaInfo.Performance.AudioDurationS
			}
			if err := emit(SpeechVendorEvent{Kind: "done", Usage: usage, Duration: dur}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return true, nil
		default:
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
	})
}

// TranscriptionStream streams SSE transcription events from POST /audio/transcriptions into emit.
func (m Moss) TranscriptionStream(ctx context.Context, key string, body MossBody, stop *Stop, emit func(TranscriptionVendorEvent) error) *StreamError {
	if !StreamsTranscripts(body) {
		return &StreamError{Vendor: invalidInputErr()}
	}
	var payload wireTranscriptionPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return &StreamError{Vendor: invalidInputErr()}
	}
	payload.ResponseFormat = "verbose_json"
	payload.Stream = true
	payload.Async = false
	raw, _ := json.Marshal(payload)

	first := true
	deltas, segLen, segs := 0, 0, 0
	return m.streamSSE(ctx, key, "/audio/transcriptions", raw, 900*time.Second, 4<<20, 32<<20, nil, stop, func(ev sseEvent) (bool, *StreamError) {
		isFirst := first
		first = false
		var wire struct {
			Type         string          `json:"type"`
			TaskID       string          `json:"task_id"`
			Delta        string          `json:"delta"`
			ContentIndex int64           `json:"content_index"`
			Speaker      string          `json:"speaker"`
			Text         string          `json:"text"`
			Start        float64         `json:"start"`
			End          float64         `json:"end"`
			SessionUsage *wireAudioUsage `json:"session_usage"`
			Usage        *wireAudioUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(ev.data), &wire); err != nil {
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
		if ev.event != "" && ev.event != "message" && ev.event != wire.Type {
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
		tooLarge := func() *StreamError { return &StreamError{Vendor: newVendorError(ReasonTooLarge, OutcomeUnknown)} }
		switch wire.Type {
		case "task.created":
			if !isFirst || !AudioIDOK(wire.TaskID) {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			if err := emit(TranscriptionVendorEvent{Kind: "task_created", TaskID: wire.TaskID}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.text.delta":
			deltas += utf16Len(wire.Delta)
			if deltas > 1<<20 {
				return false, tooLarge()
			}
			if err := emit(TranscriptionVendorEvent{Kind: "delta", Delta: wire.Delta}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.segment.done":
			seg, ok := convertSegment(wire.Speaker, wire.Text, wire.Start, wire.End)
			if !ok {
				return false, &StreamError{Vendor: invalidResponseErr()}
			}
			segLen += utf16Len(seg.Text)
			segs++
			if segs > 10000 || segLen > 1<<20 {
				return false, tooLarge()
			}
			usage, _ := convertAudioUsage(wire.SessionUsage)
			if err := emit(TranscriptionVendorEvent{Kind: "segment", Index: wire.ContentIndex, Segment: &seg, Usage: usage}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.text.done":
			if utf16Len(wire.Text) > 1<<20 {
				return false, tooLarge()
			}
			usage, _ := convertAudioUsage(wire.Usage)
			if err := emit(TranscriptionVendorEvent{Kind: "done", Text: wire.Text, Usage: usage}); err != nil {
				return false, &StreamError{Mine: err.Error()}
			}
			return true, nil
		default:
			return false, &StreamError{Vendor: invalidResponseErr()}
		}
	})
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// Understand calls POST /responses for multimodal understanding.
func (m Moss) Understand(ctx context.Context, key string, body MossBody, stop *Stop) (MediaUnderstandingResult, *VendorError) {
	resp, verr := m.send(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/responses",
		contentType: "application/json",
		body:        bytes.NewReader(body.raw),
		timeout:     180 * time.Second,
		stop:        stop,
	}, "application/json")
	if verr != nil {
		return MediaUnderstandingResult{}, verr
	}
	defer func() { _ = resp.Body.Close() }()
	raw, verr := ReadMax(resp.Body, 1<<20, stop)
	if verr != nil {
		return MediaUnderstandingResult{}, verr
	}
	if resp.Status != 200 {
		return MediaUnderstandingResult{}, classifyHTTPStatus(resp.Status, raw, nil, false)
	}
	var wire struct {
		Model             string `json:"model"`
		Status            string `json:"status"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []struct {
			Content []struct {
				Type string  `json:"type"`
				Text *string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
			TotalTokens  int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return MediaUnderstandingResult{}, invalidResponseErr()
	}
	var st MediaUnderstandingStatus
	switch wire.Status {
	case "completed":
		st = MediaUnderstandingStatusCompleted
	case "incomplete":
		st = MediaUnderstandingStatusIncomplete
	default:
		return MediaUnderstandingResult{}, invalidResponseErr()
	}
	if len(wire.Output) == 0 || wire.Model == "" || wire.Usage.InputTokens < 0 || wire.Usage.OutputTokens < 0 || wire.Usage.TotalTokens < 0 {
		return MediaUnderstandingResult{}, invalidResponseErr()
	}
	var texts []string
	for _, item := range wire.Output {
		if len(item.Content) == 0 {
			return MediaUnderstandingResult{}, invalidResponseErr()
		}
		for _, part := range item.Content {
			if part.Type != "output_text" || part.Text == nil {
				return MediaUnderstandingResult{}, invalidResponseErr()
			}
			texts = append(texts, *part.Text)
		}
	}
	var reason *string
	if st == MediaUnderstandingStatusIncomplete && wire.IncompleteDetails != nil && wire.IncompleteDetails.Reason == "max_output_tokens" {
		r := "max_output_tokens"
		reason = &r
	}
	return MediaUnderstandingResult{
		Model:            wire.Model,
		Text:             strings.Join(texts, "\n"),
		Status:           st,
		IncompleteReason: reason,
		Usage: MediaUnderstandingUsage{
			InputTokens:  wire.Usage.InputTokens,
			OutputTokens: wire.Usage.OutputTokens,
			TotalTokens:  wire.Usage.TotalTokens,
		},
	}, nil
}

// Upload uploads a file stream to POST /files.
func (m Moss) Upload(ctx context.Context, key string, r io.Reader, size int64, filename, purpose string, stop *Stop) (string, Uploaded, *VendorError) {
	if size < 1 || size > 512_000_000 || !codePoints(filename, 1, 256) {
		return "", "", invalidInputErr()
	}
	ct, body := BuildMultipart([]MultipartPart{
		{Name: "purpose", Body: strings.NewReader(purpose)},
		{Name: "file", Filename: filename, Kind: "application/octet-stream", Body: r},
	})
	var resp struct {
		ID      string  `json:"id"`
		Object  string  `json:"object"`
		Bytes   int64   `json:"bytes"`
		Purpose string  `json:"purpose"`
		Status  *string `json:"status"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/files",
		contentType: ct,
		body:        body,
		timeout:     300 * time.Second,
		stop:        stop,
	}, &resp); verr != nil {
		return "", "", verr
	}
	if !fileIDOK(resp.ID) || resp.Object != "file" || resp.Bytes != size || resp.Purpose != purpose {
		return "", "", invalidResponseErr()
	}
	state := UploadedUnknown
	if resp.Status != nil {
		switch *resp.Status {
		case "processed", "active":
			state = UploadedReady
		case "failed":
			state = UploadedRejected
		}
	}
	return resp.ID, state, nil
}

// DeleteFile deletes a remote file at DELETE /files/{id} (404 counts as deleted).
func (m Moss) DeleteFile(ctx context.Context, key, id string) *VendorError {
	if !fileIDOK(id) {
		return invalidInputErr()
	}
	var resp struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	verr := m.callJSON(ctx, vendorCall{
		key:     key,
		method:  "DELETE",
		path:    "/files/" + url.PathEscape(id),
		timeout: 300 * time.Second,
	}, &resp)
	if verr != nil {
		if verr.Status == 404 {
			return nil
		}
		return verr
	}
	if resp.ID != id || !resp.Deleted {
		return invalidResponseErr()
	}
	return nil
}

// CloneVoice uploads an audio sample to POST /audio/voices.
func (m Moss) CloneVoice(ctx context.Context, key string, audio []byte, filename string, name *string, stop *Stop) (MediaAudioVoice, *VendorError) {
	parts := []MultipartPart{
		{Name: "audio_sample", Filename: filename, Kind: "application/octet-stream", Body: bytes.NewReader(audio)},
	}
	if name != nil {
		parts = append(parts, MultipartPart{Name: "name", Body: strings.NewReader(*name)})
	}
	ct, body := BuildMultipart(parts)
	var resp struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		CreatedAt int64  `json:"created_at"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/audio/voices",
		contentType: ct,
		body:        body,
		timeout:     300 * time.Second,
		audio:       true,
		stop:        stop,
	}, &resp); verr != nil {
		return MediaAudioVoice{}, verr
	}
	if !AudioIDOK(resp.ID) {
		return MediaAudioVoice{}, invalidResponseErr()
	}
	return MediaAudioVoice{
		ID:               resp.ID,
		Name:             resp.Name,
		CreatedAtSeconds: float64(resp.CreatedAt),
	}, nil
}

// CheckKey probes whether key is accepted by MOSS (GET /audio/voices?limit=1).
func (m Moss) CheckKey(ctx context.Context, key string, stop *Stop) *VendorError {
	return m.callJSON(ctx, vendorCall{
		key:     key,
		method:  "GET",
		path:    "/audio/voices?limit=1",
		timeout: 8 * time.Second,
		audio:   true,
		stop:    stop,
	}, nil)
}

// TranscribeWAV synchronously transcribes an in-memory WAV clip via POST /audio/transcriptions.
func (m Moss) TranscribeWAV(ctx context.Context, key, model string, wav []byte, stop *Stop) (string, *VendorError) {
	if !slices.Contains(TranscriptionModels, model) || len(wav) == 0 {
		return "", invalidInputErr()
	}
	ct, body := BuildMultipart([]MultipartPart{
		{Name: "model", Body: strings.NewReader(model)},
		{Name: "stream", Body: strings.NewReader("false")},
		{Name: "file", Filename: "clip.wav", Kind: "audio/wav", Body: bytes.NewReader(wav)},
	})
	var resp struct {
		Text string `json:"text"`
	}
	if verr := m.callJSON(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        "/audio/transcriptions",
		contentType: ct,
		body:        body,
		timeout:     60 * time.Second,
		audio:       true,
		stop:        stop,
	}, &resp); verr != nil {
		return "", verr
	}
	return resp.Text, nil
}
