package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
type understandingInput struct {
	Kind   protocol.MediaInputKind
	FileID string
}

// PrepareUnderstanding builds a validated MOSS /responses understanding payload.
func prepareUnderstanding(model, text string, inputs []understandingInput, maxTokens int64) (mossBody, *vendorError) {
	allImages := len(inputs) >= 1 && len(inputs) <= 5
	for _, in := range inputs {
		if in.Kind != protocol.MediaInputKindImage {
			allImages = false
			break
		}
	}
	singleVideo := len(inputs) == 1 && inputs[0].Kind == protocol.MediaInputKindVideo
	if !slices.Contains(protocol.UnderstandingModels, model) || !textOK(text, 64000) || !(allImages || singleVideo) || maxTokens < 1 || maxTokens > 8192 {
		return mossBody{}, invalidInputErr()
	}
	parts := []wireUnderstandingContentPart{{Type: "input_text", Text: text}}
	for _, in := range inputs {
		if !textOK(in.FileID, 256) {
			return mossBody{}, invalidInputErr()
		}
		typ := "input_image"
		if in.Kind == protocol.MediaInputKindVideo {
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
		return mossBody{}, invalidInputErr()
	}
	return mossBody{raw: raw, model: model}, nil
}

type vendorCall struct {
	key         string
	method      string
	path        string
	contentType string
	body        io.Reader
	timeout     time.Duration
	audio       bool
	stop        *intStop
}

func (m intMoss) send(ctx context.Context, req vendorCall, accept string) (*HTTPResponse, *vendorError) {
	if badKey(req.key) {
		return nil, newVendorError(reasonCredentials, outcomeNotSubmitted)
	}
	if m.Fetch == nil {
		return nil, newVendorError(reasonNetwork, outcomeUnknown)
	}
	headers := [][2]string{
		{"authorization", mossBearerAuth(req.key)},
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
		URL:     m.baseURL() + req.path,
		Headers: headers,
		Body:    req.body,
		Timeout: req.timeout,
	})
	if err != nil {
		if errors.Is(err, errFetchTimeout) || errors.Is(err, context.DeadlineExceeded) {
			return nil, newVendorError(reasonTimeout, outcomeUnknown)
		}
		ve := newVendorError(reasonNetwork, outcomeUnknown)
		ve.Message = err.Error()
		return nil, ve
	}
	return resp, nil
}

func (m intMoss) callJSON(ctx context.Context, req vendorCall, dst any) *vendorError {
	resp, verr := m.send(ctx, req, "application/json")
	if verr != nil {
		return verr
	}
	defer func() { _ = resp.Body.Close() }()
	raw, verr := readMax(resp.Body, 1<<20, req.stop)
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

func convertAudioUsage(u *wireAudioUsage) (*protocol.MediaAudioUsage, bool) {
	if u == nil {
		return nil, true
	}
	for _, p := range []*int64{u.InputCharacters, u.PromptTokens, u.CompletionTokens, u.TotalTokens} {
		if p != nil && *p < 0 {
			return nil, false
		}
	}
	var audioSec *protocol.JsNumber
	if u.InputAudioSeconds != nil {
		v := *u.InputAudioSeconds
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return nil, false
		}
		js := protocol.JsNumber(v)
		audioSec = &js
	}
	return &protocol.MediaAudioUsage{
		InputCharacters:   u.InputCharacters,
		PromptTokens:      u.PromptTokens,
		CompletionTokens:  u.CompletionTokens,
		TotalTokens:       u.TotalTokens,
		InputAudioSeconds: audioSec,
	}, true
}

func convertAudioResult(rawURL, format, contentType string, u *wireAudioUsage) (*generated, bool) {
	if !httpsURLOK(rawURL, 8192) || !slices.Contains(supportedFormats, format) || !codePoints(contentType, 1, 256) {
		return nil, false
	}
	bare := contentType
	if idx := strings.IndexByte(bare, ';'); idx >= 0 {
		bare = bare[:idx]
	}
	bare = strings.ToLower(strings.TrimSpace(bare))
	if !slices.Contains(audioMimes(format), bare) {
		return nil, false
	}
	usage, ok := convertAudioUsage(u)
	if !ok {
		return nil, false
	}
	return &generated{
		URL:         rawURL,
		Format:      format,
		ContentType: contentType,
		Usage:       usage,
	}, true
}

func convertSegment(speaker, text string, start, end float64) (protocol.MediaAudioSegment, bool) {
	if !codePoints(speaker, 1, 256) || math.IsNaN(start) || math.IsInf(start, 0) || math.IsNaN(end) || math.IsInf(end, 0) || start < 0 || end < start {
		return protocol.MediaAudioSegment{}, false
	}
	return protocol.MediaAudioSegment{
		Speaker: speaker,
		Text:    text,
		Start:   protocol.JsNumber(start),
		End:     protocol.JsNumber(end),
	}, true
}

// Image calls POST /images/generations.
func (m intMoss) Image(ctx context.Context, key string, body mossBody, width, height int64, stop *intStop) (string, protocol.MediaImageUsage, *vendorError) {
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
		return "", protocol.MediaImageUsage{}, verr
	}
	if resp.Created == nil || len(resp.Data) != 1 || resp.Usage.GeneratedImages != 1 || resp.Usage.OutputWidth != width || resp.Usage.OutputHeight != height {
		return "", protocol.MediaImageUsage{}, invalidResponseErr()
	}
	if !httpsURLOK(resp.Data[0].URL, 8192) {
		return "", protocol.MediaImageUsage{}, invalidResponseErr()
	}
	return resp.Data[0].URL, protocol.MediaImageUsage{Images: 1, Width: width, Height: height}, nil
}

// SpeechGenerate calls synchronous POST /audio/speech.
func (m intMoss) SpeechGenerate(ctx context.Context, key string, body mossBody, stop *intStop) (generated, *vendorError) {
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return generated{}, invalidInputErr()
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
		return generated{}, verr
	}
	if resp.Object != "audio.speech" || resp.Status != "SUCCESS" || !audioIDOK(resp.ID) {
		return generated{}, invalidResponseErr()
	}
	g, ok := convertAudioResult(resp.URL, resp.ResponseFormat, resp.ContentType, resp.Usage)
	if !ok {
		return generated{}, invalidResponseErr()
	}
	return *g, nil
}

// Submit starts an async MOSS audio task and returns its task_id.
func (m intMoss) Submit(ctx context.Context, key, path string, body mossBody, stop *intStop) (string, *vendorError) {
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
	if !audioIDOK(resp.TaskID) {
		return "", invalidResponseErr()
	}
	return resp.TaskID, nil
}

// SpeechTask submits an asynchronous POST /audio/speech job.
func (m intMoss) SpeechTask(ctx context.Context, key string, body mossBody, stop *intStop) (string, *vendorError) {
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return "", invalidInputErr()
	}
	t := true
	payload.Async = &t
	raw, _ := json.Marshal(payload)
	return m.Submit(ctx, key, "/audio/speech", mossBody{raw: raw, model: body.model, fmt: body.fmt}, stop)
}

// Task polls GET /audio/tasks/{id}.
func (m intMoss) Task(ctx context.Context, key, id string, stop *intStop) (intTask, *vendorError) {
	if !audioIDOK(id) {
		return intTask{}, invalidInputErr()
	}
	var resp struct {
		Object         string  `json:"object"`
		ID             string  `json:"id"`
		Status         string  `json:"status"`
		CreatedAt      int64   `json:"created_at"`
		UpdatedAt      int64   `json:"updated_at"`
		URL            string  `json:"url"`
		ResponseFormat string  `json:"response_format"`
		ContentType    string  `json:"content_type"`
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
		return intTask{}, verr
	}
	var kind intTaskKind
	switch resp.Object {
	case "audio.speech":
		kind = taskKindSpeech
	case "audio.voice_generation":
		kind = taskKindVoiceGeneration
	case "audio.transcription":
		kind = taskKindTranscription
	default:
		return intTask{}, invalidResponseErr()
	}
	if resp.ID != id || resp.UpdatedAt < resp.CreatedAt {
		return intTask{}, invalidResponseErr()
	}
	switch resp.Status {
	case "PENDING", "PROCESSING":
		return intTask{State: taskStateWaiting, Kind: kind}, nil
	case "FAILED":
		return intTask{State: taskStateFailed, Kind: kind}, nil
	case "SUCCESS":
		if kind == taskKindTranscription {
			if resp.Text == nil || len(resp.Segments) > 10000 {
				return intTask{}, invalidResponseErr()
			}
			segs := make([]protocol.MediaAudioSegment, 0, len(resp.Segments))
			for _, s := range resp.Segments {
				seg, ok := convertSegment(s.Speaker, s.Text, s.Start, s.End)
				if !ok {
					return intTask{}, invalidResponseErr()
				}
				segs = append(segs, seg)
			}
			usage, ok := convertAudioUsage(resp.Usage)
			if !ok {
				return intTask{}, invalidResponseErr()
			}
			return intTask{State: taskStateTranscription, Kind: kind, Text: *resp.Text, Segments: segs, Usage: usage}, nil
		}
		g, ok := convertAudioResult(resp.URL, resp.ResponseFormat, resp.ContentType, resp.Usage)
		if !ok {
			return intTask{}, invalidResponseErr()
		}
		return intTask{State: taskStateAudio, Kind: kind, Audio: g}, nil
	default:
		return intTask{}, invalidResponseErr()
	}
}

// Understand calls POST /responses for multimodal understanding.
func (m intMoss) Understand(ctx context.Context, key string, body mossBody, stop *intStop) (protocol.MediaUnderstandingResult, *vendorError) {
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
		return protocol.MediaUnderstandingResult{}, verr
	}
	defer func() { _ = resp.Body.Close() }()
	raw, verr := readMax(resp.Body, 1<<20, stop)
	if verr != nil {
		return protocol.MediaUnderstandingResult{}, verr
	}
	if resp.Status != 200 {
		return protocol.MediaUnderstandingResult{}, classifyHTTPStatus(resp.Status, raw, nil, false)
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
		return protocol.MediaUnderstandingResult{}, invalidResponseErr()
	}
	var st protocol.MediaUnderstandingStatus
	switch wire.Status {
	case "completed":
		st = protocol.MediaUnderstandingStatusCompleted
	case "incomplete":
		st = protocol.MediaUnderstandingStatusIncomplete
	default:
		return protocol.MediaUnderstandingResult{}, invalidResponseErr()
	}
	if len(wire.Output) == 0 || wire.Model == "" || wire.Usage.InputTokens < 0 || wire.Usage.OutputTokens < 0 || wire.Usage.TotalTokens < 0 {
		return protocol.MediaUnderstandingResult{}, invalidResponseErr()
	}
	var texts []string
	for _, item := range wire.Output {
		if len(item.Content) == 0 {
			return protocol.MediaUnderstandingResult{}, invalidResponseErr()
		}
		for _, part := range item.Content {
			if part.Type != "output_text" || part.Text == nil {
				return protocol.MediaUnderstandingResult{}, invalidResponseErr()
			}
			texts = append(texts, *part.Text)
		}
	}
	var reason *protocol.MediaUnderstandingResultIncompleteReason
	if st == protocol.MediaUnderstandingStatusIncomplete && wire.IncompleteDetails != nil && wire.IncompleteDetails.Reason == "max_output_tokens" {
		r := protocol.MediaUnderstandingResultIncompleteReasonMaxOutputTokens
		reason = &r
	}
	return protocol.MediaUnderstandingResult{
		Model:            wire.Model,
		Text:             strings.Join(texts, "\n"),
		Status:           st,
		IncompleteReason: reason,
		Usage: protocol.MediaUnderstandingResultUsage{
			InputTokens:  wire.Usage.InputTokens,
			OutputTokens: wire.Usage.OutputTokens,
			TotalTokens:  wire.Usage.TotalTokens,
		},
	}, nil
}

// Upload uploads a file stream to POST /files.
func (m intMoss) Upload(ctx context.Context, key string, r io.Reader, size int64, filename, purpose string, stop *intStop) (string, intUploaded, *vendorError) {
	if size < 1 || size > 512_000_000 || !codePoints(filename, 1, 256) {
		return "", "", invalidInputErr()
	}
	ct, body := buildMultipart([]multipartPart{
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
	state := uploadedUnknown
	if resp.Status != nil {
		switch *resp.Status {
		case "processed", "active":
			state = uploadedReady
		case "failed":
			state = uploadedRejected
		}
	}
	return resp.ID, state, nil
}

// DeleteFile deletes a remote file at DELETE /files/{id} (404 counts as deleted; retries once on transient failure).
func (m intMoss) DeleteFile(ctx context.Context, key, id string) *vendorError {
	if !fileIDOK(id) {
		return invalidInputErr()
	}
	call := vendorCall{
		key:     key,
		method:  "DELETE",
		path:    "/files/" + url.PathEscape(id),
		timeout: 300 * time.Second,
	}
	var resp struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	verr := m.callJSON(ctx, call, &resp)
	if verr != nil && verr.Retryable() {
		verr = m.callJSON(ctx, call, &resp)
	}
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
func (m intMoss) CloneVoice(ctx context.Context, key string, audio []byte, filename string, name *string, stop *intStop) (protocol.MediaAudioVoice, *vendorError) {
	parts := []multipartPart{
		{Name: "audio_sample", Filename: filename, Kind: "application/octet-stream", Body: bytes.NewReader(audio)},
	}
	if name != nil {
		parts = append(parts, multipartPart{Name: "name", Body: strings.NewReader(*name)})
	}
	ct, body := buildMultipart(parts)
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
		return protocol.MediaAudioVoice{}, verr
	}
	if !audioIDOK(resp.ID) {
		return protocol.MediaAudioVoice{}, invalidResponseErr()
	}
	return protocol.MediaAudioVoice{
		Id:               resp.ID,
		Name:             resp.Name,
		CreatedAtSeconds: protocol.JsNumber(resp.CreatedAt),
	}, nil
}
