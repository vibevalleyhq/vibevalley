package media

import (
	"bytes"
	"context"
	"errors"
	"strings"
)

type proxyDictationHandler struct {
	pcmCh   <-chan []byte
	stop    context.CancelFunc
	onReady func()
	emit    func(kind, text string)
}

func (h *proxyDictationHandler) Label() string                     { return "MOSS Dictation Proxy" }
func (h *proxyDictationHandler) StopAudio()                        {}
func (h *proxyDictationHandler) OnReady(_ string, _ *uint32) error { return nil }
func (h *proxyDictationHandler) AfterReady() {
	if h.onReady != nil {
		h.onReady()
	}
}

func (h *proxyDictationHandler) OnEffect(effect intEffect) error {
	if effect.Kind != effectInputTranscript {
		return nil
	}
	if !effect.IsFinal {
		if effect.Text != "" && len(effect.Text) <= 16_000 && h.emit != nil {
			h.emit("partial", effect.Text)
		}
		return nil
	}
	if len(effect.Text) > 16_000 {
		return wireFailed("MOSS transcript is too large")
	}
	if h.emit != nil && strings.TrimSpace(effect.Text) != "" {
		h.emit("segment", effect.Text)
	}
	return nil
}

func (h *proxyDictationHandler) OnTick(_ *intSession) (mossTick, error) {
	var out []byte
	for {
		select {
		case chunk, ok := <-h.pcmCh:
			if !ok {
				if len(out) > 0 {
					return mossTick{MicBytes: out}, nil
				}
				if h.stop != nil {
					h.stop()
				}
				return mossTick{}, nil
			}
			out = append(out, chunk...)
			if len(out) >= 6400 {
				return mossTick{MicBytes: out}, nil
			}
		default:
			return mossTick{MicBytes: out}, nil
		}
	}
}

func (h *proxyDictationHandler) BeforeText(_ *intSession) []liveFrame { return nil }
func (h *proxyDictationHandler) OnAudio(_ *intSession, _ []byte) ([]liveFrame, error) {
	return nil, nil
}
func (h *proxyDictationHandler) OnOutbound(_ *intSession, _ LiveVoiceOutbound) []liveFrame {
	return nil
}

func proxyDictationStreamImpl(
	ctx context.Context,
	wsURL, modelRaw, apiKey string,
	pcmCh <-chan []byte,
	emit func(kind, text string),
) error {
	model, err := ParseLiveModel(modelRaw)
	if err != nil {
		model = DefaultLiveModel
	}
	setup := DictationSetup(model)
	if strings.TrimSpace(wsURL) != "" {
		setup = setup.WithBaseURL(wsURL)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	sink, source, err := connectMoss(runCtx, setup.URL(), apiKey, "MOSS dictation proxy")
	if err != nil {
		if isWireCancelled(err) {
			return nil
		}
		return err
	}
	handler := &proxyDictationHandler{
		pcmCh: pcmCh,
		stop:  cancel,
		onReady: func() {
			if emit != nil {
				emit("listening", "")
			}
		},
		emit: emit,
	}
	_, runErr := runMossSession(runCtx, sink, source, setup, nil, handler)
	if runErr != nil && !isWireCancelled(runErr) {
		return runErr
	}
	return nil
}

func transcribeMossWAVImpl(
	ctx context.Context,
	fetcher Fetcher,
	baseURL, apiKey, model string,
	wav []byte,
) (string, error) {
	if fetcher == nil {
		fetcher = defaultHTTPFetcher()
	}
	client := intMoss{
		Fetch:   fetcher,
		BaseURL: strings.TrimSpace(baseURL),
	}
	stop := newStop(ctx)
	defer stop.Abort()

	fileID, _, verr := client.Upload(ctx, apiKey, bytes.NewReader(wav), int64(len(wav)), "dictation.wav", "audio", stop)
	if verr != nil {
		return "", errors.New(verr.Error())
	}
	defer func() {
		_, _ = client.DeleteFile(context.Background(), apiKey, fileID), struct{}{}
	}()

	body, verr := prepareTranscription(model, fileID, nil, nil)
	if verr != nil {
		return "", errors.New(verr.Error())
	}

	var text strings.Builder
	serr := client.TranscriptionStream(ctx, apiKey, body, stop, func(ev transcriptionVendorEvent) error {
		switch ev.Kind {
		case "delta":
			text.WriteString(ev.Delta)
		case "done":
			if strings.TrimSpace(ev.Text) != "" {
				text.Reset()
				text.WriteString(ev.Text)
			}
		}
		return nil
	})
	if serr != nil {
		return "", errors.New(serr.Error())
	}
	return strings.TrimSpace(text.String()), nil
}
