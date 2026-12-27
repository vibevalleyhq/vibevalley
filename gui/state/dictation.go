package state

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/dictation"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// SetDictationAudioHost binds the process-wide AudioHost (typically shared with
// media.InstallAudioHost via the same *voiceio.Engine) so full-duplex voice calls
// and dictation enforce hardware capture lease exclusivity.
func (a *App) SetDictationAudioHost(host dictation.AudioHost) {
	if a == nil || a.Dictation == nil {
		return
	}
	a.Dictation.SetAudioHost(host)
}

// DictationState returns the current immutable dictation snapshot.
func (a *App) DictationState() dictation.Snapshot {
	if a == nil || a.Dictation == nil {
		return dictation.Snapshot{Phase: dictation.PhaseIdle}
	}
	return a.Dictation.Snapshot()
}

// ToggleDictation starts dictation for owner (with onCommit called on the UI thread
// when final text is ready), or stops an active session owned by owner (first click =
// graceful finish, second click while Finishing = immediate abort).
func (a *App) ToggleDictation(owner string, onCommit func(text string)) {
	if a == nil || a.Dictation == nil {
		return
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		owner = "composer"
	}
	cur := a.Dictation.Snapshot()
	if cur.Active() {
		if cur.Owner == owner {
			a.Dictation.Stop(owner)
			return
		}
		a.NotifyInfo(a.dictationTitle(), locales.DictationBusyOther())
		return
	}
	a.StartDictation(owner, onCommit)
}

// StartDictation resolves the best available dictation engine asynchronously (never blocking
// the UI thread with sync RPCs) and starts capturing microphone audio for owner.
func (a *App) StartDictation(owner string, onCommit func(text string)) {
	if a == nil || a.Dictation == nil {
		return
	}
	owner = strings.TrimSpace(owner)
	if owner == "" {
		owner = "composer"
	}
	if a.VoiceState().Active {
		a.NotifyInfo(a.dictationTitle(), locales.DictationDuringCall())
		return
	}
	if a.Dictation.Snapshot().Active() {
		return
	}

	lang := a.LocaleCode()
	a.mu.Lock()
	a.dictationOnCommit = onCommit
	a.dictationCommitOwner = owner
	a.dictationSuppress = false
	factory := a.DictationEngineFactory
	a.mu.Unlock()

	// Synchronous fast path when a custom/native/test engine factory is injected.
	if factory != nil {
		eng, err := factory(a, lang)
		if err != nil {
			a.clearDictationCallback()
			a.NotifyError(a.dictationTitle(), err)
			return
		}
		if _, err := a.Dictation.Start(owner, eng); err != nil {
			a.clearDictationCallback()
			a.NotifyError(a.dictationTitle(), err)
		}
		return
	}

	a.RunAsync("dictation-start", func(parentCtx context.Context) {
		eng, err := a.resolveDictationEngine(parentCtx, lang)
		if err != nil {
			a.UpdateOnMain(func() {
				a.clearDictationCallback()
				a.NotifyError(a.dictationTitle(), err)
			})
			return
		}
		if _, err := a.Dictation.Start(owner, eng); err != nil {
			a.UpdateOnMain(func() {
				a.clearDictationCallback()
				a.NotifyError(a.dictationTitle(), err)
			})
		}
	})
}

// CancelDictation immediately aborts any active dictation without committing partial text.
func (a *App) CancelDictation() {
	if a == nil || a.Dictation == nil {
		return
	}
	a.mu.Lock()
	a.dictationSuppress = true
	a.dictationOnCommit = nil
	a.dictationCommitOwner = ""
	a.mu.Unlock()
	a.Dictation.Abort()
}

// AbortDictation immediately aborts active dictation (e.g. when preempted by a live voice call).
func (a *App) AbortDictation() {
	a.CancelDictation()
}

func (a *App) clearDictationCallback() {
	a.mu.Lock()
	a.dictationOnCommit = nil
	a.dictationCommitOwner = ""
	a.dictationSuppress = false
	a.mu.Unlock()
}

func (a *App) handleDictationSnapshot(snap dictation.Snapshot) {
	a.mu.Lock()
	wasActive := a.dictationWasActive
	a.dictationWasActive = snap.Active()
	var commitFn func(string)
	var suppress bool
	if wasActive && !snap.Active() {
		suppress = a.dictationSuppress
		if !suppress && snap.Owner == a.dictationCommitOwner {
			commitFn = a.dictationOnCommit
		}
		a.dictationOnCommit = nil
		a.dictationCommitOwner = ""
		a.dictationSuppress = false
	}
	a.mu.Unlock()

	a.UpdateOnMain(func() {
		if a.DictationSig != nil {
			a.DictationSig.Set(snap)
		}
		if wasActive && !snap.Active() && !suppress {
			if snap.Problem != "" {
				a.NotifyError(a.dictationTitle(), errors.New(snap.Problem))
			} else if text := strings.TrimSpace(snap.Text); text != "" && commitFn != nil {
				commitFn(text)
			}
		}
	})
}

func (a *App) resolveDictationEngine(ctx context.Context, lang string) (dictation.Engine, error) {
	if a.Bridge == nil {
		return nil, errors.New(locales.DictationServerNotConnected())
	}
	status, _ := a.Bridge.Status()
	if status != bridge.ConnReady {
		return nil, errors.New(locales.DictationServerNotReady())
	}

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	st, err := a.Bridge.Call(probeCtx, protocol.OpSettingGet, protocol.NoInput{})
	cancel()

	transReady := true
	liveReady := false
	if err == nil && len(st.Readiness) > 0 {
		transReady = st.Readiness[protocol.FeatureTranscription].Ready
		liveReady = st.Readiness[protocol.FeatureLive].Ready
	}

	if transReady {
		return dictation.NewChunkedEngine(bridgeBatchTranscriber{bridge: a.Bridge}, dictation.ChunkedOptions{
			Lang: lang,
		}), nil
	}
	if liveReady {
		if baseURL, token, ok := a.Bridge.HTTPEndpoint(); ok {
			wsURL := httpToWSURL(baseURL) + "/api/v1/voice/dictate/stream"
			headers := http.Header{}
			if token != "" {
				headers.Set("Authorization", "Bearer "+token)
			}
			return dictation.NewWSStreamEngine(dictation.WSStreamConfig{
				Name:    "moss-live",
				URL:     wsURL,
				Headers: headers,
			}), nil
		}
	}
	return nil, errors.New(locales.DictationNoProviderConfigured())
}

func (a *App) dictationTitle() string {
	return locales.DictationTitle()
}

func httpToWSURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if after, ok := strings.CutPrefix(trimmed, "https://"); ok {
		return "wss://" + after
	}
	if after, ok := strings.CutPrefix(trimmed, "http://"); ok {
		return "ws://" + after
	}
	return trimmed
}

type bridgeBatchTranscriber struct {
	bridge *bridge.Bridge
}

func (t bridgeBatchTranscriber) Name() string { return "server-transcribe" }

func (t bridgeBatchTranscriber) TranscribeWAV(ctx context.Context, wav []byte, lang string) (string, error) {
	if t.bridge == nil {
		return "", dictation.NonRetryableError{Err: errors.New("bridge unavailable")}
	}
	baseURL, token, ok := t.bridge.HTTPEndpoint()
	if !ok || strings.TrimSpace(baseURL) == "" {
		return "", dictation.NonRetryableError{Err: errors.New("transcription HTTP endpoint unavailable")}
	}
	target := strings.TrimRight(baseURL, "/") + "/api/v1/voice/transcribe"
	if lang != "" {
		target += "?lang=" + url.QueryEscape(lang)
	}
	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, target, bytes.NewReader(wav))
	if err != nil {
		return "", dictation.NonRetryableError{Err: err}
	}
	req.Header.Set("Content-Type", "audio/wav")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 25 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		msg := strings.TrimSpace(string(raw))
		if json.Unmarshal(raw, &errBody) == nil && errBody.Error != "" {
			msg = errBody.Error
		}
		errOut := fmt.Errorf("%s", msg)
		if resp.StatusCode == http.StatusBadRequest ||
			resp.StatusCode == http.StatusUnauthorized ||
			resp.StatusCode == http.StatusForbidden ||
			resp.StatusCode == http.StatusServiceUnavailable {
			return "", dictation.NonRetryableError{Err: errOut}
		}
		return "", errOut
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	return parsed.Text, nil
}

// DefaultAudioHost returns a voiceio-backed dictation AudioHost.
func DefaultAudioHost(eng *voiceio.Engine) dictation.AudioHost {
	return dictation.VoiceIOHost(eng)
}
