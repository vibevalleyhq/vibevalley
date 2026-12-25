package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Reason classifies why a vendor HTTP/SSE call failed.
type intReason string

const (
	reasonCredentials     intReason = "credentials"
	reasonInvalidInput    intReason = "invalid_input"
	reasonNetwork         intReason = "network"
	reasonTimeout         intReason = "timeout"
	reasonHttpStatus      intReason = "http_status"
	reasonInvalidResponse intReason = "invalid_response"
	reasonTooLarge        intReason = "too_large"
)

// Outcome classifies whether a failed vendor call may have taken effect remotely.
type intOutcome string

const (
	outcomeNotSubmitted intOutcome = "not_submitted"
	outcomeRejected     intOutcome = "rejected"
	outcomeUnknown      intOutcome = "unknown"
)

// VendorError carries structured failure semantics for MOSS API calls.
type vendorError struct {
	Reason  intReason
	Outcome intOutcome
	Status  int
	Code    string
	Message string
}

func newVendorError(reason intReason, outcome intOutcome) *vendorError {
	return &vendorError{Reason: reason, Outcome: outcome}
}

func (e *vendorError) Error() string {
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
func (e *vendorError) Unknown() bool {
	return e != nil && e.Outcome == outcomeUnknown
}

// Retryable reports whether transient polling/retry is safe (network, timeout, 429, 5xx).
func (e *vendorError) Retryable() bool {
	if e == nil {
		return false
	}
	if e.Reason == reasonNetwork || e.Reason == reasonTimeout {
		return true
	}
	return e.Reason == reasonHttpStatus && (e.Status == 429 || e.Status >= 500)
}

// StreamError represents failure of a vendor SSE stream.
type streamError struct {
	Vendor  *vendorError
	Mine    string
	Stopped bool
}

func (e *streamError) Error() string {
	if e.Stopped {
		return "media stream stopped"
	}
	if e.Vendor != nil {
		return e.Vendor.Error()
	}
	return e.Mine
}

// Account holds resolved provider credentials in memory for a media job.
type intAccount struct {
	Connection  string
	Revision    int64
	Model       string
	BaseURL     string
	Fingerprint string
	Key         string
}

// String redacts the secret key when formatted.
func (a intAccount) String() string {
	return fmt.Sprintf("Account{connection=%s revision=%d model=%s fingerprint=%s key=[REDACTED]}", a.Connection, a.Revision, a.Model, a.Fingerprint)
}

func keyedAccount(a protocol.SceneAccount) intAccount {
	rawKey := a.Key.Expose()
	return intAccount{
		Connection:  a.Provider,
		Revision:    a.Revision,
		Model:       a.Model,
		BaseURL:     strings.TrimRight(strings.TrimSpace(a.BaseURL), "/"),
		Fingerprint: Fingerprint(rawKey),
		Key:         rawKey,
	}
}

// Generated carries a vendor-generated audio asset URL and metadata before local download.
type generated struct {
	URL         string
	Format      string
	ContentType string
	Usage       *protocol.MediaAudioUsage
}

// TaskKind identifies the type of asynchronous MOSS audio task.
type intTaskKind string

const (
	taskKindSpeech          intTaskKind = "speech"
	taskKindVoiceGeneration intTaskKind = "voice_generation"
	taskKindTranscription   intTaskKind = "transcription"
)

// TaskState describes a polled MOSS audio task's result.
type taskState string

const (
	taskStateWaiting       taskState = "waiting"
	taskStateFailed        taskState = "failed"
	taskStateAudio         taskState = "audio"
	taskStateTranscription taskState = "transcription"
)

// Task is the decoded response from GET /audio/tasks/{id}.
type intTask struct {
	State    taskState
	Kind     intTaskKind
	Audio    *generated
	Text     string
	Segments []protocol.MediaAudioSegment
	Usage    *protocol.MediaAudioUsage
}

// Uploaded indicates the vendor's processing status for an uploaded input file.
type intUploaded string

const (
	uploadedReady    intUploaded = "ready"
	uploadedRejected intUploaded = "rejected"
	uploadedUnknown  intUploaded = "unknown"
)

// SpeechVendorEvent is one decoded SSE event from /audio/speech.
type speechVendorEvent struct {
	Kind       string // "task_created" | "created" | "delta" | "done"
	TaskID     string
	SampleRate int64
	Channels   int64
	BitDepth   int64
	Audio      []byte
	Usage      *protocol.MediaAudioUsage
	Duration   *float64
}

// TranscriptionVendorEvent is one decoded SSE event from /audio/transcriptions.
type transcriptionVendorEvent struct {
	Kind    string // "task_created" | "delta" | "segment" | "done"
	TaskID  string
	Delta   string
	Index   int64
	Segment *protocol.MediaAudioSegment
	Text    string
	Usage   *protocol.MediaAudioUsage
}

// MossBody stores a validated JSON request payload ready to send to MOSS.
type mossBody struct {
	raw   json.RawMessage
	model string
	fmt   string
}

// Clone returns a deep copy of the JSON body.
func (b mossBody) Clone() mossBody {
	cp := make(json.RawMessage, len(b.raw))
	copy(cp, b.raw)
	return mossBody{raw: cp, model: b.model, fmt: b.fmt}
}

// MultipartPart represents one form-data field or file part.
type multipartPart struct {
	Name     string
	Filename string
	Kind     string
	Body     io.Reader
}

// Moss is the MOSS multimodal API client routed through Fetcher.
type intMoss struct {
	Fetch   Fetcher
	BaseURL string
}

func (m intMoss) baseURL() string {
	if u := strings.TrimRight(strings.TrimSpace(m.BaseURL), "/"); u != "" {
		return u
	}
	return protocol.MossBaseURL
}

func (m intMoss) forAccount(a intAccount) intMoss {
	if u := strings.TrimRight(strings.TrimSpace(a.BaseURL), "/"); u != "" {
		m.BaseURL = u
	}
	return m
}

var (
	rejectedStatuses = []int{400, 401, 403, 413, 422, 429}
	supportedFormats = []string{"mp3", "wav", "pcm", "flac", "aac", "opus"}
	pauseAnyRe       = regexp.MustCompile(`\[pause[^\]]*\]`)
	pauseGoodRe      = regexp.MustCompile(`^\[pause (?:0\.[1-9]\d*|[1-9](?:\.\d+)?|10(?:\.0+)?)s\]$`)
)

func invalidInputErr() *vendorError {
	return newVendorError(reasonInvalidInput, outcomeNotSubmitted)
}

func invalidResponseErr() *vendorError {
	return newVendorError(reasonInvalidResponse, outcomeUnknown)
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
func audioIDOK(s string) bool {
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
func audioMimes(format string) []string {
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
func readMax(r io.Reader, max int, stop *intStop) ([]byte, *vendorError) {
	var out bytes.Buffer
	buf := make([]byte, 16384)
	for {
		if stop != nil && stop.Aborted() {
			return nil, newVendorError(reasonNetwork, outcomeUnknown)
		}
		n, err := r.Read(buf)
		if n > 0 {
			if out.Len()+n > max {
				return nil, newVendorError(reasonTooLarge, outcomeUnknown)
			}
			out.Write(buf[:n])
		}
		if err == io.EOF {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, newVendorError(reasonNetwork, outcomeUnknown)
		}
	}
}

func classifyHTTPStatus(status int, raw []byte, rejectedNotFoundCodes []string, includeCode bool) *vendorError {
	var parsedCode, parsedMsg string
	if includeCode || (status == 404 && len(rejectedNotFoundCodes) > 0) {
		if code, _, msg, _, ok := parseMossErrorEnvelope(raw); ok {
			parsedCode = code
			parsedMsg = msg
		}
	}
	missing := status == 404 && slices.Contains(rejectedNotFoundCodes, parsedCode)
	outcome := outcomeUnknown
	if slices.Contains(rejectedStatuses, status) || missing {
		outcome = outcomeRejected
	}
	ve := &vendorError{
		Reason:  reasonHttpStatus,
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
func sanitizeMultipartHeaderValue(raw string) string {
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
func buildMultipart(parts []multipartPart) (string, io.Reader) {
	boundary := "vibevalley-" + strings.ReplaceAll(uuid.New().String(), "-", "")
	readers := make([]io.Reader, 0, len(parts)*3+1)
	for _, p := range parts {
		name := sanitizeMultipartHeaderValue(p.Name)
		var head strings.Builder
		fmt.Fprintf(&head, "--%s\r\ncontent-disposition: form-data; name=\"%s\"", boundary, name)
		if p.Filename != "" {
			filename := sanitizeMultipartHeaderValue(p.Filename)
			kind := sanitizeMultipartHeaderValue(p.Kind)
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

func validateImagePrompt(r protocol.MediaImageRequest) (string, *vendorError) {
	badGuidance := false
	if r.Guidance != nil {
		g := r.Guidance.Get()
		badGuidance = math.IsNaN(g) || math.IsInf(g, 0) || g < 0 || g > 10
	}
	if !idOK(r.Id) ||
		!textOK(r.Prompt, 4000) ||
		r.Width < 256 || r.Width > 2048 ||
		r.Height < 256 || r.Height > 2048 ||
		r.Width%16 != 0 || r.Height%16 != 0 ||
		r.Width*r.Height > 2_097_152 ||
		(r.Steps != nil && (*r.Steps < 1 || *r.Steps > 100)) ||
		badGuidance ||
		(r.NegativePrompt != nil && utf8.RuneCountInString(*r.NegativePrompt) > 4000) {
		return "", invalidInputErr()
	}
	if r.Format != protocol.MediaImageFormatLayout {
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
	if slices.Contains(layout.Summary.Meta, "") {
		return "", invalidInputErr()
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
func validateImageRequest(r protocol.MediaImageRequest) error {
	if _, err := validateImagePrompt(r); err != nil {
		return err
	}
	return nil
}

type wireImagePayload struct {
	Model           string `json:"model"`
	Prompt          string `json:"prompt"`
	Size            string `json:"size"`
	N               int    `json:"n"`
	ResponseFormat  string `json:"response_format"`
	PromptEnhance   bool   `json:"prompt_enhance"`
	OutputWatermark struct {
		Enabled bool `json:"enabled"`
	} `json:"output_watermark"`
	Seed              *int64   `json:"seed,omitempty"`
	NumInferenceSteps *int64   `json:"num_inference_steps,omitempty"`
	GuidanceScale     *float64 `json:"guidance_scale,omitempty"`
	NegativePrompt    *string  `json:"negative_prompt,omitempty"`
}

// PrepareImage builds a validated MOSS /images/generations payload.
func prepareImage(model string, r protocol.MediaImageRequest) (mossBody, *vendorError) {
	if !slices.Contains(protocol.ImageModels, model) {
		return mossBody{}, invalidInputErr()
	}
	prompt, verr := validateImagePrompt(r)
	if verr != nil {
		return mossBody{}, verr
	}
	var guidance *float64
	if r.Guidance != nil {
		g := r.Guidance.Get()
		guidance = &g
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
		GuidanceScale:     guidance,
		NegativePrompt:    r.NegativePrompt,
	}
	payload.OutputWatermark.Enabled = r.Watermark
	raw, err := json.Marshal(payload)
	if err != nil {
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model}, nil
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
func prepareSpeech(model, text, voice, format string) (mossBody, *vendorError) {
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
	if !slices.Contains(protocol.SpeechModels, model) || !textOK(text, 10000) || !audioIDOK(voice) || !slices.Contains(supportedFormats, format) || !pausesOK {
		return mossBody{}, invalidInputErr()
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
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model, fmt: format}, nil
}

type wireSpeakersPayload struct {
	Model    string `json:"model"`
	Speakers []struct {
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
func prepareSpeakers(model string, sp []protocol.MediaSpeakersRequestSpeakers, sg []protocol.MediaSpeakersRequestSegments, format string) (mossBody, *vendorError) {
	if len(sp) < 1 || len(sp) > 100 || len(sg) < 1 || len(sg) > 1000 {
		return mossBody{}, invalidInputErr()
	}
	ids := make(map[string]struct{}, len(sp))
	for _, s := range sp {
		if !textOK(s.Id, 256) || !audioIDOK(s.Voice) {
			return mossBody{}, invalidInputErr()
		}
		if _, dup := ids[s.Id]; dup {
			return mossBody{}, invalidInputErr()
		}
		ids[s.Id] = struct{}{}
	}
	totalRunes := 0
	for _, s := range sg {
		totalRunes += utf8.RuneCountInString(s.Text)
		if _, ok := ids[s.Speaker]; !ok || !textOK(s.Text, 10000) || totalRunes > 10000 {
			return mossBody{}, invalidInputErr()
		}
	}
	if !slices.Contains(protocol.SpeakersModels, model) || !slices.Contains(supportedFormats, format) {
		return mossBody{}, invalidInputErr()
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
		}{ID: s.Id, VoiceID: s.Voice})
	}
	for _, s := range sg {
		payload.Segments = append(payload.Segments, struct {
			Speaker string `json:"speaker"`
			Text    string `json:"text"`
		}{Speaker: s.Speaker, Text: s.Text})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model, fmt: format}, nil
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
func prepareDesign(model, text, instruction, format string) (mossBody, *vendorError) {
	if !slices.Contains(protocol.VoiceDesignModels, model) || !textOK(text, 10000) || !textOK(instruction, 10000) || !slices.Contains(supportedFormats, format) {
		return mossBody{}, invalidInputErr()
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
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model, fmt: format}, nil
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
func prepareTranscription(model, fileID string, diarize *bool, keyterms []string) (mossBody, *vendorError) {
	if len(keyterms) > 20 {
		return mossBody{}, invalidInputErr()
	}
	for _, kt := range keyterms {
		if !textOK(kt, 30) {
			return mossBody{}, invalidInputErr()
		}
	}
	if !slices.Contains(protocol.TranscriptionModels, model) || !audioIDOK(fileID) {
		return mossBody{}, invalidInputErr()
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
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model}, nil
}

// StreamsTranscripts reports whether the prepared transcription body supports SSE streaming.
func streamsTranscripts(body mossBody) bool {
	return strings.HasPrefix(body.model, "moss-transcribe-diarize-")
}
