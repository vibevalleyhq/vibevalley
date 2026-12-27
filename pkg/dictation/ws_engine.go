package dictation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// WSClientControl is a JSON control message sent from client to streaming dictation server.
type WSClientControl struct {
	Type string `json:"type"` // "stop"
}

// WSServerEvent is a JSON transcript/status event sent from streaming dictation server to client.
type WSServerEvent struct {
	Kind string `json:"kind"` // "listening", "partial", "segment", "replace", "error"
	Text string `json:"text,omitempty"`
}

// WSStreamConfig configures a WebSocket streaming dictation Engine.
type WSStreamConfig struct {
	Name         string
	URL          string
	Headers      http.Header
	TickInterval time.Duration
	DialTimeout  time.Duration
}

type wsStreamEngine struct {
	cfg WSStreamConfig
}

// NewWSStreamEngine creates a streaming Engine that sends raw 16 kHz mono PCM16 frames
// as WebSocket binary messages and receives WSServerEvent JSON frames in real time.
func NewWSStreamEngine(cfg WSStreamConfig) Engine {
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "ws-stream"
	}
	if cfg.TickInterval <= 0 {
		cfg.TickInterval = defaultTick
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 10 * time.Second
	}
	return &wsStreamEngine{cfg: cfg}
}

func (e *wsStreamEngine) Name() string       { return e.cfg.Name }
func (e *wsStreamEngine) NeedsCapture() bool { return true }

func (e *wsStreamEngine) Run(stopCtx, abortCtx context.Context, src AudioSource, emit func(Event)) error {
	if src == nil {
		return ErrNoAudioHost
	}
	if strings.TrimSpace(e.cfg.URL) == "" {
		return errors.New("streaming dictation URL is empty")
	}

	dialCtx, dialCancel := context.WithTimeout(abortCtx, e.cfg.DialTimeout)
	conn, _, err := websocket.Dial(dialCtx, e.cfg.URL, &websocket.DialOptions{
		HTTPHeader: e.cfg.Headers,
	})
	dialCancel()
	if err != nil {
		if abortCtx.Err() != nil {
			return context.Canceled
		}
		return fmt.Errorf("connect dictation stream: %w", err)
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
	conn.SetReadLimit(1 << 20)

	tg := core.NewTaskGroup(abortCtx)
	defer tg.Shutdown(500 * time.Millisecond)

	readErrCh := make(chan error, 1)
	tg.Go("dictation.ws.read", func(rctx context.Context) {
		readErrCh <- e.readLoop(rctx, conn, emit)
	})

	ticker := time.NewTicker(e.cfg.TickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-abortCtx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "aborted")
			return context.Canceled
		case rerr := <-readErrCh:
			return rerr
		case <-stopCtx.Done():
			// Signal graceful end-of-speech and wait for server to flush final transcript and close.
			emit(Event{Kind: EventFinishing})
			drainCtx, drainCancel := context.WithTimeout(abortCtx, 8*time.Second)
			defer drainCancel()
			if raw, mErr := json.Marshal(WSClientControl{Type: "stop"}); mErr == nil {
				_ = conn.Write(drainCtx, websocket.MessageText, raw)
			}
			select {
			case rerr := <-readErrCh:
				return rerr
			case <-drainCtx.Done():
				_ = conn.Close(websocket.StatusNormalClosure, "finish timeout")
				if abortCtx.Err() != nil {
					return context.Canceled
				}
				return nil
			}
		case <-ticker.C:
			pcm, rerr := src.ReadPCM()
			if rerr != nil {
				return rerr
			}
			if len(pcm) == 0 {
				continue
			}
			emit(Event{Kind: EventLevel, MicLevel: voiceio.PCM16RMSLevel(pcm)})
			if werr := conn.Write(abortCtx, websocket.MessageBinary, pcm); werr != nil {
				if abortCtx.Err() != nil {
					return context.Canceled
				}
				return werr
			}
		}
	}
}

func (e *wsStreamEngine) readLoop(ctx context.Context, conn *websocket.Conn, emit func(Event)) error {
	for {
		typ, payload, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return context.Canceled
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			var ce websocket.CloseError
			if errors.As(err, &ce) && (ce.Code == websocket.StatusNormalClosure || ce.Code == websocket.StatusGoingAway) {
				return nil
			}
			return err
		}
		if typ != websocket.MessageText {
			continue
		}
		var ev WSServerEvent
		if err := json.Unmarshal(payload, &ev); err != nil {
			continue
		}
		switch ev.Kind {
		case "listening":
			emit(Event{Kind: EventListening})
		case "partial":
			emit(Event{Kind: EventPartial, Text: ev.Text})
		case "segment":
			emit(Event{Kind: EventSegment, Text: ev.Text})
		case "replace":
			emit(Event{Kind: EventReplace, Text: ev.Text})
		case "error":
			msg := strings.TrimSpace(ev.Text)
			if msg == "" {
				msg = "dictation stream error"
			}
			return errors.New(msg)
		}
	}
}
