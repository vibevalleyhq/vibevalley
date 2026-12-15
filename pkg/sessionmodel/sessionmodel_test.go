package sessionmodel

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestQuestionItemWireNonNullOptionsAndNullTextDecode(t *testing.T) {
	q := QuestionItem{
		ID:       "q1",
		Question: "Target?",
	}
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatalf("marshal QuestionItem: %v", err)
	}
	if !strings.Contains(string(raw), `"options":[]`) {
		t.Fatalf("expected non-null options array on wire, got %s", string(raw))
	}

	var ans QuestionItemAnswer
	if err := json.Unmarshal([]byte(`{"selected":["prod"],"text":null}`), &ans); err != nil {
		t.Fatalf("unmarshal null text: %v", err)
	}
	if len(ans.Selected) != 1 || ans.Selected[0] != "prod" || ans.Text != "" {
		t.Fatalf("unexpected decoded answer: %+v", ans)
	}

	prompt := &QuestionPrompt{
		RequestID: "req-1",
		Questions: []QuestionItem{
			{ID: "tok", Question: "Token?", Secret: true},
			{ID: "env", Question: "Env?"},
		},
	}
	redacted := RedactQuestionAnswer(prompt, QuestionAnswer{
		Answers: map[string]QuestionItemAnswer{
			"tok": {Text: "sk-secret-123"},
			"env": {Selected: []string{"staging"}},
		},
	})
	if redacted.Answers["tok"].Text != "[REDACTED]" {
		t.Fatalf("expected secret answer redacted, got %q", redacted.Answers["tok"].Text)
	}
	if redacted.Answers["env"].Selected[0] != "staging" {
		t.Fatalf("expected non-secret answer preserved, got %+v", redacted.Answers["env"])
	}
}

func TestParseFailureAndAdvice(t *testing.T) {
	fd := ParseFailure("HTTP 429: rate limit exceeded for 5-hour window, retry after 15s")
	if fd.Class != FailureRateLimit || fd.Status == nil || *fd.Status != 429 {
		t.Fatalf("unexpected FailureDetail: %+v", fd)
	}
	if fd.RateLimitType == nil || *fd.RateLimitType != "5h_window" {
		t.Fatalf("expected 5h_window rateLimitType, got %+v", fd.RateLimitType)
	}
	adv := AdviceForFailure(fd)
	if adv.Action != AdviceRetryBackoff || !adv.Retryable || adv.BackoffMs == nil || *adv.BackoffMs != 15_000 {
		t.Fatalf("unexpected FailureAdvice: %+v", adv)
	}
}
