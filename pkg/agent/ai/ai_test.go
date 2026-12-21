package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestBrainErrors(t *testing.T) {
	rootCause := errors.New("connection reset")
	cases := []struct {
		err      *BrainError
		kind     BrainErrorKind
		sentinel *BrainError
		substr   string
	}{
		{NewNoKeyError(), ErrNoKey, SentinelNoKey, "no API key"},
		{NewContextOverflowError("too long"), ErrContextOverflow, SentinelContextOverflow, "context window overflow: too long"},
		{NewNetworkErrorCause("eof", rootCause), ErrNetwork, SentinelNetwork, "network: eof"},
		{NewModelError("bad model"), ErrModel, SentinelModel, "model: bad model"},
		{NewStoreError("disk full"), ErrStore, SentinelStore, "store: disk full"},
		{NewBusyError(), ErrBusy, SentinelBusy, "already unfinished"},
		{NewCancelledError(), ErrCancelled, SentinelCancelled, "cancelled"},
	}

	for _, tc := range cases {
		if !IsKind(tc.err, tc.kind) {
			t.Fatalf("expected IsKind(%v, %v) == true", tc.err, tc.kind)
		}
		if !errors.Is(tc.err, tc.sentinel) {
			t.Fatalf("expected errors.Is(%v, %v) == true", tc.err, tc.sentinel)
		}
		if !strings.Contains(tc.err.Error(), tc.substr) {
			t.Fatalf("error %q did not contain %q", tc.err.Error(), tc.substr)
		}
		if tc.kind.String() == "" {
			t.Fatalf("empty BrainErrorKind.String() for %d", tc.kind)
		}
	}

	wrapped := fmt.Errorf("outer: %w", NewNetworkErrorCause("eof", rootCause))
	if !IsKind(wrapped, ErrNetwork) {
		t.Fatal("IsKind failed on wrapped error")
	}
	if !errors.Is(wrapped, rootCause) {
		t.Fatal("Unwrap failed to preserve cause")
	}

	// HTTP error classification
	ov := ClassifyHTTPError(http.StatusBadRequest, `{"error":{"message":"This model's maximum context length is 128000 tokens"}}`)
	if !IsKind(ov, ErrContextOverflow) {
		t.Fatalf("expected ErrContextOverflow, got %v", ov)
	}
	ov2 := ClassifyHTTPError(http.StatusRequestEntityTooLarge, `{"error":{"message":"prompt is too long"}}`)
	if !IsKind(ov2, ErrContextOverflow) {
		t.Fatalf("expected ErrContextOverflow for 413, got %v", ov2)
	}
	ov3 := ClassifyHTTPError(http.StatusUnprocessableEntity, `{"error":{"code":"context_length_exceeded","message":"limit hit"}}`)
	if !IsKind(ov3, ErrContextOverflow) {
		t.Fatalf("expected ErrContextOverflow for context_length_exceeded, got %v", ov3)
	}
	nonOv := ClassifyHTTPError(http.StatusUnauthorized, `{"error":{"message":"invalid api key"}}`)
	if !IsKind(nonOv, ErrModel) || !strings.Contains(nonOv.Error(), "HTTP 401: invalid api key") {
		t.Fatalf("unexpected 401 classification: %v", nonOv)
	}
	rawErr := ClassifyHTTPError(http.StatusBadGateway, "upstream gateway failure")
	if !IsKind(rawErr, ErrModel) || !strings.Contains(rawErr.Error(), "HTTP 502: upstream gateway failure") {
		t.Fatalf("unexpected raw error classification: %v", rawErr)
	}
}

func TestTypesJSONRoundTrip(t *testing.T) {
	u := Usage{Input: 100, Output: 50, CacheRead: 20}
	u.Add(Usage{Input: 40, Output: 10, CacheRead: 5})
	if u != (Usage{Input: 140, Output: 60, CacheRead: 25}) {
		t.Fatalf("unexpected usage sum: %+v", u)
	}

	reasons := []FinishReason{
		StopReason(),
		ToolCallsReason(),
		LengthReason(),
		OtherReason("content_filter"),
	}
	for _, r := range reasons {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal FinishReason %v: %v", r, err)
		}
		var decoded FinishReason
		if err := json.Unmarshal(b, &decoded); err != nil {
			t.Fatalf("unmarshal FinishReason %s: %v", string(b), err)
		}
		if decoded != r {
			t.Fatalf("FinishReason mismatch: got %+v, want %+v", decoded, r)
		}
	}

	// Lowercase unmarshal compatibility
	var lc FinishReason
	if err := json.Unmarshal([]byte(`"tool_calls"`), &lc); err != nil || lc != ToolCallsReason() {
		t.Fatalf("expected ToolCalls from lowercase, got %+v err=%v", lc, err)
	}
}

func TestRequestBodySerializesResponseFormatMaxTokensTemperatureAndEffort(t *testing.T) {
	effort := "max"
	rf := ResponseFormatJsonObject
	maxTokens := uint32(1024)
	temp := float32(0.25)

	req := ChatRequest{
		Model: "deepseek-v4-pro",
		Messages: []Message{
			SystemMessage("sys"),
			UserMessage("hi"),
			{
				Role:      RoleAssistant,
				Content:   nil,
				Reasoning: new("plan"),
				ToolCalls: []ToolCall{
					{
						ID:        "c1",
						Name:      "read",
						Arguments: `{"path":"a.rs"}`,
					},
				},
			},
		},
		Effort:         &effort,
		ResponseFormat: &rf,
		MaxTokens:      &maxTokens,
		Temperature:    &temp,
	}

	raw := CompatRequestBody(DialectDeepSeek, &req)
	var parsed struct {
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoning_effort"`
		Thinking        struct {
			Type string `json:"type"`
		} `json:"thinking"`
		ResponseFormat struct {
			Type string `json:"type"`
		} `json:"response_format"`
		MaxTokens   uint32  `json:"max_tokens"`
		Temperature float32 `json:"temperature"`
		Messages    []struct {
			Role             string          `json:"role"`
			Content          json.RawMessage `json:"content"`
			ReasoningContent string          `json:"reasoning_content"`
			ToolCalls        []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal request body: %v", err)
	}
	if parsed.Thinking.Type != "enabled" {
		t.Fatalf("expected thinking.type=enabled, got %q", parsed.Thinking.Type)
	}
	if parsed.ReasoningEffort != "max" {
		t.Fatalf("expected reasoning_effort=max, got %q", parsed.ReasoningEffort)
	}
	if parsed.ResponseFormat.Type != "json_object" {
		t.Fatalf("expected response_format.type=json_object, got %q", parsed.ResponseFormat.Type)
	}
	if parsed.MaxTokens != 1024 {
		t.Fatalf("expected max_tokens=1024, got %d", parsed.MaxTokens)
	}
	if parsed.Temperature != 0.25 {
		t.Fatalf("expected temperature=0.25, got %v", parsed.Temperature)
	}
	if len(parsed.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(parsed.Messages))
	}
	if string(parsed.Messages[2].Content) != "null" {
		t.Fatalf("expected assistant tool-call content to be JSON null, got %s", string(parsed.Messages[2].Content))
	}
	if parsed.Messages[2].ReasoningContent != "plan" {
		t.Fatalf("expected reasoning_content=plan, got %q", parsed.Messages[2].ReasoningContent)
	}

	rfText := ResponseFormatText
	textRaw := CompatRequestBody(DialectDeepSeek, &ChatRequest{ResponseFormat: &rfText})
	var parsedText struct {
		Thinking struct {
			Type string `json:"type"`
		} `json:"thinking"`
		ResponseFormat struct {
			Type string `json:"type"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(textRaw, &parsedText); err != nil {
		t.Fatalf("unmarshal text req: %v", err)
	}
	if parsedText.ResponseFormat.Type != "text" {
		t.Fatalf("expected response_format.type=text, got %q", parsedText.ResponseFormat.Type)
	}
	if parsedText.Thinking.Type != "disabled" {
		t.Fatalf("expected DeepSeek default thinking.type=disabled, got %q", parsedText.Thinking.Type)
	}
}

func TestCatalogModelsPricingAndStreamCancel(t *testing.T) {
	if DefaultModel != "deepseek-flash" {
		t.Fatalf("unexpected DefaultModel: %q", DefaultModel)
	}
	specs := Catalog()
	if len(specs) < 15 {
		t.Fatalf("expected >= 15 models in catalog, got %d", len(specs))
	}
	for _, id := range []string{"deepseek-flash", "deepseek-v4-pro", "deepseek-chat", "deepseek-reasoner"} {
		spec, ok := FindModel(id)
		if !ok {
			t.Fatalf("model %q not found", id)
		}
		if spec.ContextWindow != 128_000 {
			t.Fatalf("expected 128000 context window for %q, got %d", id, spec.ContextWindow)
		}
	}
	flash, ok := FindModel("deepseek-flash")
	if !ok || !flash.IsDefault {
		t.Fatalf("expected deepseek-flash to be default: %+v", flash)
	}
	if len(flash.EffortLevels) != 2 || flash.EffortLevels[0] != "high" || flash.EffortLevels[1] != "max" {
		t.Fatalf("unexpected effort levels: %v", flash.EffortLevels)
	}
	defModel, ok := FindModel("")
	if !ok || defModel.ID != DefaultModel {
		t.Fatalf("expected empty FindModel to return %s, got %+v", DefaultModel, defModel)
	}
	price, ok := DeepSeekPrice("deepseek-official/deepseek-flash")
	if !ok {
		t.Fatal("DeepSeekPrice failed for prefixed id")
	}
	cost := ChargeUSD(price, Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 500_000})
	expectedCost := 0.5*0.14 + 0.28 + 0.5*0.028
	if math.Abs(cost-expectedCost) > 1e-9 {
		t.Fatalf("cost mismatch: got %v, want %v", cost, expectedCost)
	}
	modelCost, ok := ChargeModelUSD("deepseek-official/deepseek-flash", Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 500_000})
	if !ok || math.Abs(modelCost-expectedCost) > 1e-9 {
		t.Fatalf("ChargeModelUSD mismatch: got %v ok=%v", modelCost, ok)
	}

	if d, ok := ParseRetryAfter(" 3 ", time.Now()); !ok || d != 3*time.Second {
		t.Fatalf("unexpected ParseRetryAfter result: d=%v ok=%v", d, ok)
	}

	// CancelHandle cancel + reset + FoldStream
	handle := NewCancelHandle()
	handle.Cancel()
	if !handle.Token().IsCancelled() {
		t.Fatal("expected handle token to be cancelled")
	}
	_, err := FoldStream(handle.Context(), strings.NewReader("data: [DONE]\n"), nil)
	if !IsKind(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	handle.Reset()
	if handle.Token().IsCancelled() {
		t.Fatal("expected handle token to be active after Reset")
	}
	okComp, err := FoldStream(
		NeverCancel().Context(),
		strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n"),
		nil,
	)
	if err != nil {
		t.Fatalf("FoldStream failed: %v", err)
	}
	if okComp.Finish != StopReason() || okComp.Message.ContentText() != "hi" {
		t.Fatalf("unexpected completion: %+v", okComp)
	}

	// Missing API key
	_, noKeyErr := NewOpenAiCompatClient("http://127.0.0.1:1", DialectDeepSeek, StaticKey("")).Complete(context.Background(), &ChatRequest{}, nil)
	if !IsKind(noKeyErr, ErrNoKey) {
		t.Fatalf("expected ErrNoKey, got %v", noKeyErr)
	}
}

func TestDynamicPricingAndSyncOpenRouter(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[
			{"id":"vendor/test-dynamic-model","context_length":262144,"pricing":{"prompt":"0.000001","completion":0.000004,"input_cache_read":"0.00000025"}},
			{"id":"bad/missing-pricing"}
		]}`)
	}))
	defer srv.Close()

	if err := SyncOpenRouterPricing(context.Background(), srv.URL, "sk-or-test"); err != nil {
		t.Fatalf("SyncOpenRouterPricing failed: %v", err)
	}
	if seenAuth != "Bearer sk-or-test" {
		t.Fatalf("unexpected auth header: %q", seenAuth)
	}

	cw, price, ok := DynamicModelInfo("vendor/test-dynamic-model")
	if !ok || cw == nil || *cw != 262144 {
		t.Fatalf("unexpected DynamicModelInfo: cw=%v price=%+v ok=%v", cw, price, ok)
	}
	if math.Abs(price.Input-1.0) > 1e-9 || math.Abs(price.Output-4.0) > 1e-9 || math.Abs(price.CacheRead-0.25) > 1e-9 {
		t.Fatalf("unexpected dynamic price: %+v", price)
	}

	RegisterDynamicPrice("custom-unit-model", Price{Input: 2.0, Output: 6.0, CacheRead: 0.5})
	p2, ok := ModelPrice("proxy/sub/custom-unit-model")
	if !ok || p2.Input != 2.0 {
		t.Fatalf("expected tail lookup to find dynamic price, got %+v ok=%v", p2, ok)
	}
	if StripProviderPrefix("openrouter/openai/gpt-4o") != "openai/gpt-4o" {
		t.Fatalf("unexpected StripProviderPrefix: %q", StripProviderPrefix("openrouter/openai/gpt-4o"))
	}
}

func TestRetryPolicyBackoffDoublesCapsAndHonorsRetryAfter(t *testing.T) {
	policy := DefaultRetryPolicy()
	seq := policy.BackoffSchedule()
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, 1 * time.Second}
	if len(seq) != len(want) {
		t.Fatalf("schedule len %d != %d", len(seq), len(want))
	}
	for i := range want {
		if seq[i] != want[i] {
			t.Fatalf("schedule[%d] = %v, want %v", i, seq[i], want[i])
		}
	}
	if d := policy.DelayFor(0, nil); d != 250*time.Millisecond {
		t.Fatalf("attempt 0 delay: %v", d)
	}
	if d := policy.DelayFor(1, nil); d != 500*time.Millisecond {
		t.Fatalf("attempt 1 delay: %v", d)
	}
	if d := policy.DelayFor(4, nil); d != 4*time.Second {
		t.Fatalf("attempt 4 delay: %v", d)
	}
	if d := policy.DelayFor(100, nil); d != 4*time.Second {
		t.Fatalf("attempt 100 delay: %v", d)
	}
	longRA := 120 * time.Second
	if d := policy.DelayFor(0, &longRA); d != 60*time.Second {
		t.Fatalf("Retry-After cap failed: %v", d)
	}
	if len(NoRetryPolicy().BackoffSchedule()) != 0 {
		t.Fatal("NoRetryPolicy should have empty schedule")
	}

	// HTTP-date Retry-After parsing
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	future := now.Add(15 * time.Second).Format(http.TimeFormat)
	if d, ok := ParseRetryAfter(future, now); !ok || d != 15*time.Second {
		t.Fatalf("HTTP-date Retry-After mismatch: d=%v ok=%v", d, ok)
	}
	if _, ok := ParseRetryAfter("not-a-date", now); ok {
		t.Fatal("expected invalid Retry-After to fail")
	}
}

func TestRetryPolicyRetries429WithRetryAfterHeaderAndSucceeds(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"rate limited"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\n"+
				"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\n"+
				"data: [DONE]\n\n",
		)
	}))
	defer srv.Close()

	client := NewOpenAiCompatClient(srv.URL, DialectDeepSeek, StaticKey("sk-test")).
		WithRetry(NewRetryPolicy(2, 10*time.Millisecond, 2*time.Second))
	req := &ChatRequest{
		Model:    DefaultModel,
		Messages: []Message{UserMessage("ping")},
	}
	start := time.Now()
	comp, err := client.Complete(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("expected success after retry, got %v", err)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatalf("expected Retry-After: 1s to be honored, took %v", time.Since(start))
	}
	if comp.Message.ContentText() != "ok" {
		t.Fatalf("unexpected content: %q", comp.Message.ContentText())
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 hits, got %d", hits.Load())
	}
}

func TestCompleteHonorsLongRetryAfterWithoutRealWait(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "45")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"virtual-ok\"}}]}\n\n"+
				"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2}}\n\n"+
				"data: [DONE]\n\n",
		)
	}))
	defer srv.Close()

	var recordedDelays []time.Duration
	client := NewOpenAiCompatClient(srv.URL, DialectDeepSeek, StaticKey("sk-test")).
		WithRetry(NewRetryPolicy(2, time.Second, 10*time.Second))
	client.base.sleepFn = func(ctx context.Context, d time.Duration) error {
		recordedDelays = append(recordedDelays, d)
		return nil
	}

	wall := time.Now()
	comp, err := client.Complete(context.Background(), &ChatRequest{
		Model:    DefaultModel,
		Messages: []Message{UserMessage("ping")},
	}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if comp.Message.ContentText() != "virtual-ok" {
		t.Fatalf("unexpected content: %q", comp.Message.ContentText())
	}
	if len(recordedDelays) != 1 || recordedDelays[0] != 45*time.Second {
		t.Fatalf("expected single 45s delay, got %v", recordedDelays)
	}
	if time.Since(wall) > time.Second {
		t.Fatalf("virtual retry took too long: %v", time.Since(wall))
	}
}

func TestMidStreamCancellationReturnsUnder500ms(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello \"}}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()

	client := NewOpenAiCompatClient(srv.URL, DialectDeepSeek, StaticKey("sk-test")).WithRetry(NoRetryPolicy())
	handle := NewCancelHandle()
	req := &ChatRequest{
		Model:    DefaultModel,
		Messages: []Message{UserMessage("stream")},
	}

	var cancelledAt time.Time
	_, err := client.Complete(handle.Context(), req, func(delta Delta) {
		if delta.Kind == DeltaText && cancelledAt.IsZero() {
			cancelledAt = time.Now()
			handle.Cancel()
		}
	})
	if !IsKind(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	if cancelledAt.IsZero() {
		t.Fatal("never received first chunk before cancel")
	}
	if elapsed := time.Since(cancelledAt); elapsed >= 500*time.Millisecond {
		t.Fatalf("mid-stream cancellation took %v", elapsed)
	}
}

func TestCancelAbortsRetryBackoffImmediately(t *testing.T) {
	handle := NewCancelHandle()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.AfterFunc(40*time.Millisecond, handle.Cancel)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"unavailable"}}`)
	}))
	defer srv.Close()

	client := NewOpenAiCompatClient(srv.URL, DialectDeepSeek, StaticKey("sk-test")).
		WithRetry(NewRetryPolicy(3, 10*time.Second, 10*time.Second))

	start := time.Now()
	_, err := client.Complete(handle.Context(), &ChatRequest{
		Model:    DefaultModel,
		Messages: []Message{UserMessage("hi")},
	}, nil)
	if !IsKind(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
		t.Fatalf("cancel during backoff took %v", elapsed)
	}
}

func TestFetchBalanceParsesUserBalanceEndpoint(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			http.NotFound(w, r)
			return
		}
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.50","granted_balance":"2.50","topped_up_balance":40.00}]}`)
	}))
	defer srv.Close()

	if ds := NewDeepSeekClient(StaticKey("sk-ds")); ds.Dialect != DialectDeepSeek || ds.base.BaseURL != deepSeekDefaultBaseURL {
		t.Fatalf("unexpected NewDeepSeekClient defaults: dialect=%v base=%q", ds.Dialect, ds.base.BaseURL)
	}
	client := NewOpenAiCompatClient(srv.URL, DialectDeepSeek, StaticKey("sk-bal")).WithRetry(NoRetryPolicy())
	bal, err := client.FetchBalance(context.Background())
	if err != nil {
		t.Fatalf("FetchBalance failed: %v", err)
	}
	if seenAuth != "Bearer sk-bal" {
		t.Fatalf("unexpected Authorization header: %q", seenAuth)
	}
	if !bal.IsAvailable || len(bal.BalanceInfos) != 1 {
		t.Fatalf("unexpected balance response: %+v", bal)
	}
	entry := bal.BalanceInfos[0]
	if entry.Currency != "CNY" ||
		math.Abs(entry.TotalBalance-42.50) > 1e-6 ||
		math.Abs(entry.GrantedBalance-2.50) > 1e-6 ||
		math.Abs(entry.ToppedUpBalance-40.00) > 1e-6 {
		t.Fatalf("unexpected balance entry: %+v", entry)
	}
}

func TestDeepSeekSSEPreservesMultibyteUTF8SplitAcrossChunks(t *testing.T) {
	chinese := "你好深度求索：分片测试"
	payload := fmt.Sprintf("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"%s\"}}]}\n\ndata: [DONE]\n\n", chinese)
	raw := []byte(payload)

	firstNonASCII := -1
	for i, b := range raw {
		if b >= 0x80 {
			firstNonASCII = i
			break
		}
	}
	if firstNonASCII < 0 {
		t.Fatal("expected multi-byte UTF-8 sequence")
	}
	splitAt := firstNonASCII + 1
	if utf8.Valid(raw[:splitAt]) {
		t.Fatal("expected split to bisect UTF-8 rune")
	}
	part1 := raw[:splitAt]
	part2 := raw[splitAt:]

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	var wg sync.WaitGroup
	wg.Go(func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 4096)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n"))
		_, _ = fmt.Fprintf(conn, "%x\r\n", len(part1))
		_, _ = conn.Write(part1)
		_, _ = conn.Write([]byte("\r\n"))
		time.Sleep(15 * time.Millisecond)
		_, _ = fmt.Fprintf(conn, "%x\r\n", len(part2))
		_, _ = conn.Write(part2)
		_, _ = conn.Write([]byte("\r\n0\r\n\r\n"))
	})

	client := NewOpenAiCompatClient("http://"+ln.Addr().String(), DialectDeepSeek, StaticKey("sk-test")).WithRetry(NoRetryPolicy())
	var streamed strings.Builder
	comp, err := client.Complete(context.Background(), &ChatRequest{
		Model:    "deepseek-chat",
		Messages: []Message{UserMessage("hi")},
	}, func(d Delta) {
		if d.Kind == DeltaText {
			streamed.WriteString(d.Text)
		}
	})
	wg.Wait()
	if err != nil {
		t.Fatalf("Complete failed: %v", err)
	}
	if strings.ContainsRune(streamed.String(), '\uFFFD') {
		t.Fatalf("streamed output contained replacement char: %q", streamed.String())
	}
	if streamed.String() != chinese || comp.Message.ContentText() != chinese {
		t.Fatalf("UTF-8 mismatch: streamed=%q final=%q want=%q", streamed.String(), comp.Message.ContentText(), chinese)
	}
}

func TestOpenAiCompatDialectsAndKimiWebSearchLoop(t *testing.T) {
	// OpenRouter headers + :online suffix
	var orReferer, orTitle, orModel string
	orSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		orReferer = r.Header.Get("HTTP-Referer")
		orTitle = r.Header.Get("X-Title")
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		orModel = body.Model
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"reasoning\":\"think\",\"content\":\"ans\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":8}}}\n\n"+
				"data: [DONE]\n\n",
		)
	}))
	defer orSrv.Close()

	orClient := NewOpenAiCompatClient(orSrv.URL, DialectOpenRouter, StaticKey("sk-or")).WithRetry(NoRetryPolicy())
	var deltas []Delta
	comp, err := orClient.Complete(context.Background(), &ChatRequest{
		Model:     "openai/gpt-4o",
		Messages:  []Message{UserMessage("news")},
		WebSearch: true,
	}, func(d Delta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("OpenRouter Complete failed: %v", err)
	}
	if orReferer != "https://vibevalley.dev" || orTitle != "VibeValley" || orModel != "openai/gpt-4o:online" {
		t.Fatalf("OpenRouter headers/model mismatch: referer=%q title=%q model=%q", orReferer, orTitle, orModel)
	}
	if comp.Message.ReasoningText() != "think" || comp.Message.ContentText() != "ans" || comp.Usage.CacheRead != 8 {
		t.Fatalf("OpenRouter completion mismatch: %+v", comp)
	}
	if len(deltas) != 2 || deltas[0] != ReasoningDelta("think") || deltas[1] != TextDelta("ans") {
		t.Fatalf("unexpected deltas: %+v", deltas)
	}

	// Kimi builtin $web_search loop
	var kimiRound atomic.Int32
	kimiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		round := kimiRound.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if round == 1 {
			_, _ = io.WriteString(w,
				"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"ws1\",\"function\":{\"name\":\"$web_search\",\"arguments\":\"{\\\"q\\\":\\\"go\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n"+
					"data: [DONE]\n\n",
			)
			return
		}
		_, _ = io.WriteString(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Go 1.27\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":30,\"completion_tokens\":7}}\n\n"+
				"data: [DONE]\n\n",
		)
	}))
	defer kimiSrv.Close()

	kimiClient := NewOpenAiCompatClient(kimiSrv.URL, DialectKimi, StaticKey("sk-kimi")).WithRetry(NoRetryPolicy())
	kimiComp, err := kimiClient.Complete(context.Background(), &ChatRequest{
		Model:     "kimi-k2-0905-preview",
		Messages:  []Message{UserMessage("latest go")},
		WebSearch: true,
	}, nil)
	if err != nil {
		t.Fatalf("Kimi Complete failed: %v", err)
	}
	if kimiRound.Load() != 2 {
		t.Fatalf("expected 2 Kimi rounds, got %d", kimiRound.Load())
	}
	if kimiComp.Message.ContentText() != "Go 1.27" || kimiComp.Usage.Input != 40 || kimiComp.Usage.Output != 12 {
		t.Fatalf("unexpected Kimi completion: %+v", kimiComp)
	}
}

func TestAnthropicClientStreamingAndRequestBody(t *testing.T) {
	effort := "high"
	temp := float32(0.7)
	req := &ChatRequest{
		Model: "claude-sonnet-4-20250514",
		Messages: []Message{
			SystemMessage("sys 1"),
			SystemMessage("sys 2"),
			UserMessage("hello"),
			{
				Role:      RoleAssistant,
				Content:   new("calling tools"),
				Reasoning: new("let me check"),
				ToolCalls: []ToolCall{
					{ID: "t1", Name: "read", Arguments: `{"path":"main.go"}`},
				},
			},
			ToolMessage("t1", "file-a"),
			ToolMessage("t2", "file-b"),
		},
		Tools: []ToolSpec{
			{Name: "read", Description: "read a file", Parameters: json.RawMessage(`{"type":"object"}`)},
		},
		Effort:      &effort,
		Temperature: &temp, // Must be omitted when thinking is enabled!
	}

	rawBody := AnthropicRequestBody(req)
	var bodyCheck struct {
		System      string   `json:"system"`
		MaxTokens   uint32   `json:"max_tokens"`
		Temperature *float32 `json:"temperature"`
		Thinking    *struct {
			Type         string `json:"type"`
			BudgetTokens uint32 `json:"budget_tokens"`
		} `json:"thinking"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(rawBody, &bodyCheck); err != nil {
		t.Fatalf("unmarshal anthropic body: %v", err)
	}
	if bodyCheck.System != "sys 1\n\nsys 2" {
		t.Fatalf("unexpected system: %q", bodyCheck.System)
	}
	if bodyCheck.MaxTokens != 8192 {
		t.Fatalf("expected default max_tokens=8192, got %d", bodyCheck.MaxTokens)
	}
	if bodyCheck.Thinking == nil || bodyCheck.Thinking.Type != "enabled" || bodyCheck.Thinking.BudgetTokens != 4096 {
		t.Fatalf("unexpected thinking config: %+v", bodyCheck.Thinking)
	}
	if bodyCheck.Temperature != nil {
		t.Fatalf("temperature must be omitted when effort/thinking enabled, got %v", *bodyCheck.Temperature)
	}
	// 2 consecutive RoleTool messages should be merged into 1 user message -> total 3 wire messages (user, assistant, user[tool_result, tool_result])
	if len(bodyCheck.Messages) != 3 || bodyCheck.Messages[2].Role != "user" {
		t.Fatalf("expected 3 merged messages, got %d (%+v)", len(bodyCheck.Messages), bodyCheck.Messages)
	}
	if len(bodyCheck.Tools) != 1 || bodyCheck.Tools[0].Name != "read" {
		t.Fatalf("unexpected tools: %+v", bodyCheck.Tools)
	}

	// Live SSE stream test
	var seenPath, seenKey, seenVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenKey = r.Header.Get("x-api-key")
		seenVer = r.Header.Get("anthropic-version")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Join([]string{
			`event: message_start`,
			`data: {"type":"message_start","message":{"usage":{"input_tokens":100,"cache_read_input_tokens":50,"cache_creation_input_tokens":25,"output_tokens":1}}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"deep thought"}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"result"}}`,
			``,
			`event: content_block_start`,
			`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_abc","name":"search","input":{}}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
			``,
			`event: content_block_delta`,
			`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"go\"}"}}`,
			``,
			`event: message_delta`,
			`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
			``,
			`event: message_stop`,
			`data: {"type":"message_stop"}`,
			``,
		}, "\n"))
	}))
	defer srv.Close()

	client := NewAnthropicClient(srv.URL, StaticKey("sk-ant")).WithRetry(NoRetryPolicy())
	var deltas []Delta
	comp, err := client.Complete(context.Background(), req, func(d Delta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("Anthropic Complete failed: %v", err)
	}
	if seenPath != "/messages" || seenKey != "sk-ant" || seenVer != "2023-06-01" {
		t.Fatalf("unexpected headers/path: path=%q key=%q ver=%q", seenPath, seenKey, seenVer)
	}
	if comp.Finish != ToolCallsReason() {
		t.Fatalf("expected ToolCalls, got %+v", comp.Finish)
	}
	if comp.Usage != (Usage{Input: 175, Output: 42, CacheRead: 50}) {
		t.Fatalf("unexpected Anthropic usage: %+v", comp.Usage)
	}
	if comp.Message.ReasoningText() != "deep thought" || comp.Message.ContentText() != "result" {
		t.Fatalf("unexpected text/reasoning: %+v", comp.Message)
	}
	if len(comp.Message.ToolCalls) != 1 || comp.Message.ToolCalls[0].ID != "toolu_abc" || comp.Message.ToolCalls[0].Arguments != `{"q":"go"}` {
		t.Fatalf("unexpected tool calls: %+v", comp.Message.ToolCalls)
	}
	if len(deltas) != 2 {
		t.Fatalf("expected 2 deltas, got %+v", deltas)
	}

	// Official URL path check
	official := NewAnthropicClient("https://api.anthropic.com/", StaticKey("k"))
	if official.messagesURL() != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("expected /v1/messages for official base, got %q", official.messagesURL())
	}
}

func TestGeminiClientStreamingAndRequestBody(t *testing.T) {
	effort := "high"
	rf := ResponseFormatJsonObject
	maxTok := uint32(512)
	req := &ChatRequest{
		Model: "models/gemini-2.5-pro",
		Messages: []Message{
			SystemMessage("be helpful"),
			UserMessage("lookup weather"),
			{
				Role:      RoleAssistant,
				Reasoning: new("need tool"),
				ToolCalls: []ToolCall{{ID: "call_1", Name: "weather", Arguments: `{"city":"Hangzhou"}`}},
			},
			ToolMessage("call_1", `{"temp":22}`),
			ToolMessage("call_2", `plain text`),
		},
		Tools: []ToolSpec{
			{Name: "weather", Description: "get weather", Parameters: json.RawMessage(`{"type":"object"}`)},
		},
		Effort:         &effort,
		ResponseFormat: &rf,
		MaxTokens:      &maxTok,
		WebSearch:      true,
	}

	rawBody := GeminiRequestBody(req)
	var bodyCheck struct {
		SystemInstruction *struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"systemInstruction"`
		Contents []struct {
			Role  string            `json:"role"`
			Parts []json.RawMessage `json:"parts"`
		} `json:"contents"`
		Tools            []json.RawMessage `json:"tools"`
		GenerationConfig *struct {
			MaxOutputTokens  uint32 `json:"maxOutputTokens"`
			ResponseMimeType string `json:"responseMimeType"`
			ThinkingConfig   *struct {
				IncludeThoughts bool `json:"includeThoughts"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(rawBody, &bodyCheck); err != nil {
		t.Fatalf("unmarshal gemini body: %v", err)
	}
	if bodyCheck.SystemInstruction == nil || bodyCheck.SystemInstruction.Parts[0].Text != "be helpful" {
		t.Fatalf("unexpected systemInstruction: %+v", bodyCheck.SystemInstruction)
	}
	if len(bodyCheck.Contents) != 3 || bodyCheck.Contents[1].Role != "model" || bodyCheck.Contents[2].Role != "user" {
		t.Fatalf("unexpected contents: %+v", bodyCheck.Contents)
	}
	if len(bodyCheck.Tools) != 2 {
		t.Fatalf("expected functionDeclarations + google_search, got %d tools", len(bodyCheck.Tools))
	}
	if bodyCheck.GenerationConfig == nil ||
		bodyCheck.GenerationConfig.ResponseMimeType != "application/json" ||
		bodyCheck.GenerationConfig.MaxOutputTokens != 512 ||
		bodyCheck.GenerationConfig.ThinkingConfig == nil ||
		!bodyCheck.GenerationConfig.ThinkingConfig.IncludeThoughts {
		t.Fatalf("unexpected generationConfig: %+v", bodyCheck.GenerationConfig)
	}

	// Live SSE stream test with thought, text, grounding citations, and usageMetadata
	var seenURI, seenKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenURI = r.URL.RequestURI()
		seenKey = r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Join([]string{
			`data: {"candidates":[{"content":{"parts":[{"text":"thinking...","thought":true}]}}],"usageMetadata":{"promptTokenCount":120,"cachedContentTokenCount":30,"candidatesTokenCount":5,"thoughtsTokenCount":15}}`,
			``,
			`data: {"candidates":[{"content":{"parts":[{"text":"It is 22C."}]},"groundingMetadata":{"groundingChunks":[{"web":{"uri":"https://example.com/wx","title":"Weather"}},{"web":{"uri":"https://example.com/wx","title":"Dup"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":120,"cachedContentTokenCount":30,"candidatesTokenCount":10,"thoughtsTokenCount":15}}`,
			``,
		}, "\n"))
	}))
	defer srv.Close()

	client := NewGeminiClient(srv.URL, StaticKey("sk-gem")).WithRetry(NoRetryPolicy())
	var deltas []Delta
	comp, err := client.Complete(context.Background(), req, func(d Delta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("Gemini Complete failed: %v", err)
	}
	if seenURI != "/models/gemini-2.5-pro:streamGenerateContent?alt=sse" || seenKey != "sk-gem" {
		t.Fatalf("unexpected Gemini request: uri=%q key=%q", seenURI, seenKey)
	}
	if comp.Finish != StopReason() {
		t.Fatalf("expected Stop, got %+v", comp.Finish)
	}
	if comp.Usage != (Usage{Input: 120, Output: 25, CacheRead: 30}) {
		t.Fatalf("unexpected Gemini usage: %+v", comp.Usage)
	}
	if comp.Message.ReasoningText() != "thinking..." {
		t.Fatalf("unexpected reasoning: %q", comp.Message.ReasoningText())
	}
	if !strings.Contains(comp.Message.ContentText(), "It is 22C.") ||
		!strings.Contains(comp.Message.ContentText(), "[1] Weather (https://example.com/wx)") {
		t.Fatalf("expected grounding citations in content, got %q", comp.Message.ContentText())
	}
	if len(deltas) != 3 {
		t.Fatalf("expected 3 deltas (reasoning, text, citations), got %+v", deltas)
	}
}

func TestRoutedModelClientFailover(t *testing.T) {
	// Target 1: empty key (ErrNoKey) -> failover
	// Target 2: HTTP 500 (ErrModel) -> failover
	// Target 3: Gemini 200 OK -> succeeds
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"backend exploded"}}`)
	}))
	defer failSrv.Close()

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"failover-ok\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	}))
	defer okSrv.Close()

	routed := NewRoutedModelClient(func(model string) RoutedPlan {
		return RoutedPlan{
			Targets: []ResolvedTarget{
				{Endpoint: OpenAiCompatEndpoint(failSrv.URL, DialectDeepSeek, ""), Model: "m1"},
				{Endpoint: AnthropicEndpoint(failSrv.URL, "sk-ant"), Model: "m2"},
				{Endpoint: GeminiEndpoint(okSrv.URL, "sk-gem"), Model: "gemini-2.5-flash"},
			},
			WebSearch: true,
		}
	}).WithRetry(NoRetryPolicy())

	comp, err := routed.Complete(context.Background(), &ChatRequest{
		Model:    "auto",
		Messages: []Message{UserMessage("hello")},
	}, nil)
	if err != nil {
		t.Fatalf("expected failover success, got %v", err)
	}
	if comp.Message.ContentText() != "failover-ok" {
		t.Fatalf("unexpected failover content: %q", comp.Message.ContentText())
	}

	// Must NOT fail over on ContextOverflow
	overflowHits := atomic.Int32{}
	ovSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overflowHits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"context length exceeded"}}`)
	}))
	defer ovSrv.Close()

	backupHits := atomic.Int32{}
	backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backupHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer backupSrv.Close()

	noOvFailover := NewRoutedModelClient(func(model string) RoutedPlan {
		return RoutedPlan{
			Targets: []ResolvedTarget{
				{Endpoint: OpenAiCompatEndpoint(ovSrv.URL, DialectDeepSeek, "sk-1"), Model: "m1"},
				{Endpoint: OpenAiCompatEndpoint(backupSrv.URL, DialectDeepSeek, "sk-2"), Model: "m2"},
			},
		}
	}).WithRetry(NewRetryPolicy(2, 5*time.Millisecond, 10*time.Millisecond))

	_, err = noOvFailover.Complete(context.Background(), &ChatRequest{Model: "auto", Messages: []Message{UserMessage("big")}}, nil)
	if !IsKind(err, ErrContextOverflow) {
		t.Fatalf("expected ErrContextOverflow without failover, got %v", err)
	}
	if overflowHits.Load() != 1 || backupHits.Load() != 0 {
		t.Fatalf("expected 1 primary hit (no retries on 400) and 0 backup hits, got primary=%d backup=%d", overflowHits.Load(), backupHits.Load())
	}

	// Must NOT fail over after any delta was already emitted
	partialSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n"+
				"data: {\"error\":{\"message\":\"mid-stream boom\"}}\n\n",
		)
	}))
	defer partialSrv.Close()

	noPartialFailover := NewRoutedModelClient(func(model string) RoutedPlan {
		return RoutedPlan{
			Targets: []ResolvedTarget{
				{Endpoint: OpenAiCompatEndpoint(partialSrv.URL, DialectDeepSeek, "sk-1"), Model: "m1"},
				{Endpoint: OpenAiCompatEndpoint(backupSrv.URL, DialectDeepSeek, "sk-2"), Model: "m2"},
			},
		}
	}).WithRetry(NoRetryPolicy())

	var seenPartial string
	_, err = noPartialFailover.Complete(context.Background(), &ChatRequest{Model: "auto", Messages: []Message{UserMessage("hi")}}, func(d Delta) {
		seenPartial += d.Text
	})
	if !IsKind(err, ErrModel) || seenPartial != "partial" || backupHits.Load() != 0 {
		t.Fatalf("unexpected partial-stream failover result: err=%v seen=%q backupHits=%d", err, seenPartial, backupHits.Load())
	}

	// Empty plan returns ErrNoKey
	emptyRouted := NewRoutedModelClient(func(string) RoutedPlan { return RoutedPlan{} })
	if _, err := emptyRouted.Complete(context.Background(), &ChatRequest{Model: "none"}, nil); !IsKind(err, ErrNoKey) {
		t.Fatalf("expected ErrNoKey for empty plan, got %v", err)
	}
}

func TestSseDecoderAndProviderEdgeCases(t *testing.T) {
	// 1. SSE decoder: UTF-8 BOM, comments, trailing lone \r across chunks, multiline data, max line size
	dec := NewSseDecoder()
	ev1, err := dec.PushChunk([]byte("\uFEFF: ping\r\nevent: custom\r"))
	if err != nil || len(ev1) != 0 {
		t.Fatalf("unexpected chunk 1: ev=%v err=%v", ev1, err)
	}
	ev2, err := dec.PushChunk([]byte("\ndata: line1\ndata: line2\nid: 7\nretry: 1500\n\n"))
	if err != nil || len(ev2) != 1 {
		t.Fatalf("unexpected chunk 2: ev=%v err=%v", ev2, err)
	}
	if ev2[0].Event != "custom" || ev2[0].Data != "line1\nline2" || ev2[0].ID != "7" || ev2[0].Retry == nil || *ev2[0].Retry != 1500 {
		t.Fatalf("unexpected decoded SSE event: %+v", ev2[0])
	}

	smallDec := NewSseDecoderWithMaxLineBytes(8)
	if _, err := smallDec.PushChunk([]byte("data: 123456789\n")); err == nil {
		t.Fatal("expected line size limit error")
	}

	// 2. OpenAI tool call streaming assembly (split args, late id, synthetic fallback id)
	stream := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"read","arguments":"{\"p\":"}}]}}]}`,
		``,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"late_id","function":{"arguments":"\"a.go\"}"}},{"index":1,"function":{"name":"stat","arguments":"{}"}}]}}]}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")
	comp, err := FoldStreamBytes(context.Background(), []byte(stream), nil)
	if err != nil {
		t.Fatalf("FoldStreamBytes failed: %v", err)
	}
	if comp.Finish != ToolCallsReason() || len(comp.Message.ToolCalls) != 2 {
		t.Fatalf("unexpected tool call completion: %+v", comp)
	}
	if comp.Message.ToolCalls[0] != (ToolCall{ID: "late_id", Name: "read", Arguments: `{"p":"a.go"}`}) {
		t.Fatalf("unexpected call 0: %+v", comp.Message.ToolCalls[0])
	}
	if comp.Message.ToolCalls[1] != (ToolCall{ID: "call_1", Name: "stat", Arguments: `{}`}) {
		t.Fatalf("unexpected call 1: %+v", comp.Message.ToolCalls[1])
	}

	// 3. Anthropic error event + initial tool input fallback + synthetic toolu_0
	antFold := newAnthropicSseFold()
	if _, err := antFold.pushEvent(SseEvent{
		Event: "content_block_start",
		Data:  `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"","name":"ping","input":{"host":"localhost"}}}`,
	}, nil); err != nil {
		t.Fatalf("anthropic block start: %v", err)
	}
	antComp := antFold.finish()
	if len(antComp.Message.ToolCalls) != 1 || antComp.Message.ToolCalls[0].ID != "toolu_0" || antComp.Message.ToolCalls[0].Arguments != `{"host":"localhost"}` {
		t.Fatalf("unexpected anthropic initial input fallback: %+v", antComp.Message.ToolCalls)
	}
	if _, err := newAnthropicSseFold().pushEvent(SseEvent{
		Event: "error",
		Data:  `{"type":"error","error":{"message":"overloaded"}}`,
	}, nil); !IsKind(err, ErrModel) || !strings.Contains(err.Error(), "overloaded") {
		t.Fatalf("expected anthropic stream error, got %v", err)
	}

	// 4. Gemini functionCall without id + stream error
	gemFold := newGeminiSseFold()
	if _, err := gemFold.pushEvent(SseEvent{
		Data: `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"ls","args":{"dir":"."}}}]}}]}`,
	}, nil); err != nil {
		t.Fatalf("gemini pushEvent: %v", err)
	}
	gemComp := gemFold.finish(nil)
	if gemComp.Finish != ToolCallsReason() || len(gemComp.Message.ToolCalls) != 1 || gemComp.Message.ToolCalls[0].ID != "gemini_call_0" {
		t.Fatalf("unexpected gemini tool call: %+v", gemComp)
	}
	if _, err := newGeminiSseFold().pushEvent(SseEvent{
		Data: `{"error":{"message":"quota exceeded"}}`,
	}, nil); !IsKind(err, ErrModel) || !strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("expected gemini stream error, got %v", err)
	}

	// 5. HTTPS client against closed TCP socket returns ErrNetwork cleanly (pure-Go crypto/tls)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
		_ = ln.Close()
	}()
	_, tlsErr := NewOpenAiCompatClient("https://"+addr, DialectDeepSeek, StaticKey("sk-tls")).
		WithRetry(NoRetryPolicy()).
		FetchBalance(context.Background())
	if !IsKind(tlsErr, ErrNetwork) {
		t.Fatalf("expected ErrNetwork on closed TLS socket, got %v", tlsErr)
	}
}
