package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
)

// Re-export grader types from core for Rust-parity ergonomics.
type (
	Rubric                     = core.Rubric
	RubricVerdict              = core.RubricVerdict
	ReviewRequest              = core.ReviewRequest
	OutcomeReview              = core.OutcomeReview
	DeterministicCheckEvidence = core.DeterministicCheckEvidence
	DetailedOutcomeReview      = core.DetailedOutcomeReview
)

const defaultGraderIterations uint32 = 3

func graderSystemPrompt() string {
	return prompts.Get().Grader.ExtensionSystem
}

// ReviewProvider assembles acceptance criteria and deterministic check evidence for GraderExtension.
type ReviewProvider interface {
	Review(ctx context.Context, request ReviewRequest) (*OutcomeReview, error)
	ReviewDetailed(ctx context.Context, request ReviewRequest) (*DetailedOutcomeReview, error)
}

// ExplicitReviewProvider grades only turns carrying an explicit Rubric.
type ExplicitReviewProvider struct{}

func (ExplicitReviewProvider) Review(_ context.Context, request ReviewRequest) (*OutcomeReview, error) {
	return request.Explicit(), nil
}

func (p ExplicitReviewProvider) ReviewDetailed(ctx context.Context, request ReviewRequest) (*DetailedOutcomeReview, error) {
	rev, err := p.Review(ctx, request)
	if err != nil || rev == nil {
		return nil, err
	}
	return &DetailedOutcomeReview{Review: *rev}, nil
}

type preparedReview struct {
	system                       string
	input                        json.RawMessage
	limit                        uint32
	deterministicChecks          []DeterministicCheckEvidence
	requireDeterministicEvidence bool
}

type graderSystemEntry struct {
	Text string `json:"text"`
}

type graderInputPayload struct {
	TaskPrompt                   string                       `json:"taskPrompt"`
	RubricMarkdown               string                       `json:"rubricMarkdown"`
	Deliverables                 string                       `json:"deliverables"`
	EvidenceTruncated            bool                         `json:"evidenceTruncated"`
	DeterministicChecks          []DeterministicCheckEvidence `json:"deterministicChecks"`
	RequireDeterministicEvidence *bool                        `json:"requireDeterministicEvidence,omitempty"`
	CandidateOutput              string                       `json:"candidateOutput"`
	Iteration                    uint32                       `json:"iteration"`
}

type graderAssistantEntry struct {
	Text string `json:"text"`
}

type graderFeedbackEntry struct {
	Text       string   `json:"text"`
	Source     string   `json:"source"`
	Kind       string   `json:"kind"`
	Iteration  uint32   `json:"iteration"`
	UnmetItems []string `json:"unmetItems"`
}

func savedReview(r *durable.Read, reference string, fallback uint32, defaultRequireDeterministic bool) (*preparedReview, error) {
	agent, err := core.ReadDocOpt(r, core.AgentDoc, core.ConversationScope, reference)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, nil
	}
	entries, err := r.Entries(reference, 1)
	if err != nil {
		return nil, err
	}

	var system string
	var hasSystem bool
	var input json.RawMessage
	var hasInput bool
	for _, e := range entries {
		if !hasSystem && e.Kind == "pi.system" {
			var sys graderSystemEntry
			if err := json.Unmarshal(e.Payload, &sys); err == nil && sys.Text != "" {
				system = sys.Text
				hasSystem = true
			}
		}
		if !hasInput && e.Kind == "pi.user" {
			input = e.Payload
			hasInput = true
		}
	}
	if !hasSystem {
		return nil, durable.NewError(durable.ErrInvalid, "grader is missing its instructions")
	}
	if !hasInput {
		return nil, durable.NewError(durable.ErrInvalid, "grader is missing its delivery evidence")
	}

	var decoded graderInputPayload
	_ = json.Unmarshal(input, &decoded)
	requireDet := defaultRequireDeterministic
	if decoded.RequireDeterministicEvidence != nil {
		requireDet = *decoded.RequireDeterministicEvidence
	}
	limit := fallback
	if agent.MaxIterations != nil {
		limit = *agent.MaxIterations
	}
	return &preparedReview{
		system:                       system,
		input:                        input,
		limit:                        limit,
		deterministicChecks:          decoded.DeterministicChecks,
		requireDeterministicEvidence: requireDet,
	}, nil
}

// StripJSONFences strips optional surrounding markdown code fences (```json ... ```) from raw model output.
func StripJSONFences(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	afterOpen := trimmed[3:]
	afterLang := afterOpen
	if idx := strings.IndexByte(afterOpen, '\n'); idx >= 0 {
		afterLang = afterOpen[idx+1:]
	}
	body := afterLang
	if end := strings.LastIndex(afterLang, "```"); end >= 0 {
		body = afterLang[:end]
	}
	return strings.TrimSpace(body)
}

// ApplyDeterministicGate overrides verdict.Satisfied to false with explicit unmet items
// whenever any deterministic check fails or when passing deterministic evidence is required but absent.
func ApplyDeterministicGate(verdict *RubricVerdict, deterministicChecks []DeterministicCheckEvidence, requireDeterministicEvidence bool) {
	wasSatisfied := verdict.Satisfied
	pushUnmet := func(item string) {
		if !slices.Contains(verdict.UnmetItems, item) {
			verdict.UnmetItems = append(verdict.UnmetItems, item)
		}
	}

	for _, check := range deterministicChecks {
		if check.Passed {
			continue
		}
		verdict.Satisfied = false
		summary := strings.TrimSpace(check.Summary)
		var msg string
		if summary == "" {
			msg = fmt.Sprintf("Deterministic check `%s` failed", check.Name)
		} else {
			msg = fmt.Sprintf("Deterministic check `%s` failed: %s", check.Name, summary)
		}
		pushUnmet(msg)
	}

	hasPassing := false
	for _, check := range deterministicChecks {
		if check.Passed {
			hasPassing = true
			break
		}
	}
	if requireDeterministicEvidence && !hasPassing {
		verdict.Satisfied = false
		pushUnmet("Missing passing deterministic check evidence required for satisfaction")
	}

	if wasSatisfied && !verdict.Satisfied {
		if strings.TrimSpace(verdict.Summary) == "" {
			verdict.Summary = "Rejected by deterministic check evidence gate"
		} else if !strings.Contains(verdict.Summary, "deterministic check") {
			verdict.Summary = fmt.Sprintf("%s (overridden by deterministic check gate)", verdict.Summary)
		}
	}
}

// GraderExtension runs an independent tool-less JSON grading session after each agent run
// and drives durable retries when the rubric verdict is unsatisfied.
type GraderExtension struct {
	core.BaseExtension
	provider                     ReviewProvider
	requireDeterministicEvidence bool
}

// NewGraderExtension creates a GraderExtension backed by provider.
func NewGraderExtension(provider ReviewProvider) *GraderExtension {
	if provider == nil {
		provider = ExplicitReviewProvider{}
	}
	return &GraderExtension{
		provider:                     provider,
		requireDeterministicEvidence: false,
	}
}

// DefaultGraderExtension returns a GraderExtension using ExplicitReviewProvider.
func DefaultGraderExtension() *GraderExtension {
	return NewGraderExtension(ExplicitReviewProvider{})
}

// WithRequireDeterministicEvidence configures whether passing deterministic check evidence is mandatory.
func (g *GraderExtension) WithRequireDeterministicEvidence(required bool) *GraderExtension {
	g.requireDeterministicEvidence = required
	return g
}

func (*GraderExtension) Name() string {
	return "grader"
}

func (g *GraderExtension) prepareReview(ctx context.Context, hctx *core.DurableHookCtx, reference string, n uint32) (*preparedReview, error) {
	conv := hctx.ConversationID
	if hctx.Rubric == nil && !strings.HasPrefix(conv, "worker:") {
		return nil, nil
	}
	fallback := defaultGraderIterations
	if hctx.Rubric != nil && hctx.Rubric.MaxIterations > 0 {
		fallback = hctx.Rubric.MaxIterations
	}

	var saved *preparedReview
	if err := hctx.Store.Read(ctx, func(r *durable.Read) error {
		var err error
		saved, err = savedReview(r, reference, fallback, g.requireDeterministicEvidence)
		return err
	}); err != nil {
		return nil, err
	}
	if saved != nil {
		return saved, nil
	}

	detailed, err := g.provider.ReviewDetailed(ctx, ReviewRequest{
		Conversation: conv,
		RequestID:    hctx.RequestID,
		Prompt:       hctx.Prompt,
		Candidate:    hctx.LastOutput,
		Rubric:       hctx.Rubric,
	})
	if err != nil || detailed == nil {
		return nil, err
	}

	review := detailed.Review
	deterministicChecks := detailed.DeterministicChecks
	if deterministicChecks == nil {
		deterministicChecks = []DeterministicCheckEvidence{}
	}
	requireDet := g.requireDeterministicEvidence || detailed.RequireDeterministicEvidence
	limit := review.Rubric.MaxIterations
	if limit == 0 {
		limit = defaultGraderIterations
	}

	reqDetCopy := requireDet
	inputBytes, err := json.Marshal(graderInputPayload{
		TaskPrompt:                   review.TaskPrompt,
		RubricMarkdown:               review.Rubric.Markdown,
		Deliverables:                 review.Deliverables,
		EvidenceTruncated:            review.EvidenceTruncated,
		DeterministicChecks:          deterministicChecks,
		RequireDeterministicEvidence: &reqDetCopy,
		CandidateOutput:              hctx.LastOutput,
		Iteration:                    n,
	})
	if err != nil {
		return nil, durable.WrapError(durable.ErrJSON, "marshal grader input", err)
	}

	sysPrompt := graderSystemPrompt()
	sysBytes, err := json.Marshal(graderSystemEntry{Text: sysPrompt})
	if err != nil {
		return nil, durable.WrapError(durable.ErrJSON, "marshal grader system prompt", err)
	}

	if err := hctx.Store.Write(ctx, func(tx *durable.Tx) error {
		task, err := tx.Task(hctx.TaskID)
		if err != nil {
			return err
		}
		if task.Status != durable.TaskRunning || hctx.TC.IsCancelled() {
			return durable.NewError(durable.ErrInvalid, "phase no longer owns generation")
		}
		parentConv, err := tx.Conversation(conv)
		if err != nil {
			return err
		}
		if _, err := tx.CreateOwnedConversation(reference, parentConv.ProviderAffinity, hctx.TaskID); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(reference, "pi.system", sysBytes); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(reference, "pi.user", inputBytes); err != nil {
			return err
		}
		limitCopy := limit
		_, err = core.WriteDoc(tx, core.AgentDoc, core.ConversationScope, reference, &core.AgentState{
			Role:          "outcome_grader",
			Model:         "",
			ReadOnly:      true,
			Tools:         []string{},
			MaxIterations: &limitCopy,
		})
		return err
	}); err != nil {
		return nil, err
	}

	return &preparedReview{
		system:                       sysPrompt,
		input:                        inputBytes,
		limit:                        limit,
		deterministicChecks:          deterministicChecks,
		requireDeterministicEvidence: requireDet,
	}, nil
}

func (g *GraderExtension) OnAfterRun(ctx context.Context, rctx *core.RunEndCtx) (core.HookOutcome, error) {
	hctx := rctx.Hook
	conv := hctx.ConversationID
	taskID := hctx.TaskID
	n := hctx.Iteration + 1
	reference := fmt.Sprintf("%s:grader:%d", taskID, n)

	review, err := g.prepareReview(ctx, hctx, reference, n)
	if err != nil {
		return core.HookOutcome{}, err
	}
	if review == nil {
		return core.OutcomeContinue(), nil
	}

	var existingDoc *durable.Document
	if err := hctx.Store.Read(ctx, func(r *durable.Read) error {
		var err error
		existingDoc, err = r.Document(core.ConversationScope, reference, "pi.verdict")
		return err
	}); err != nil {
		return core.HookOutcome{}, err
	}

	var verdict RubricVerdict
	if existingDoc != nil {
		if err := json.Unmarshal(existingDoc.State, &verdict); err != nil {
			return core.HookOutcome{}, durable.WrapError(durable.ErrJSON, "decode existing grader verdict", err)
		}
	} else {
		budget, err := CheckBudgetIfConfigured(ctx, hctx.Store, conv, taskID)
		if err != nil {
			return core.HookOutcome{}, err
		}
		if budget.Reached {
			return core.OutcomePark(BudgetSignal, nil), nil
		}
		if hctx.Brain == nil {
			return core.HookOutcome{}, durable.NewError(durable.ErrInvalid, "grader requires a resolved brain")
		}
		respFormat := ai.ResponseFormatJsonObject
		req := &ai.ChatRequest{
			Model: hctx.Brain.Model,
			Messages: []ai.Message{
				ai.SystemMessage(review.system),
				ai.UserMessage(string(review.input)),
			},
			Tools:          nil,
			Effort:         hctx.Brain.Effort,
			ResponseFormat: &respFormat,
		}
		callCtx := hctx.Cancel.Context()
		resp, err := hctx.Brain.Client.Complete(callCtx, req, func(ai.Delta) {})
		if err != nil {
			return core.HookOutcome{}, durable.NewError(durable.ErrInvalid, err.Error())
		}
		raw := resp.Message.ContentText()
		clean := StripJSONFences(raw)
		if err := json.Unmarshal([]byte(clean), &verdict); err != nil {
			return core.HookOutcome{}, durable.WrapError(durable.ErrJSON, "decode grader verdict JSON", err)
		}
		verdict.Iteration = n
		if verdict.UnmetItems == nil {
			verdict.UnmetItems = []string{}
		}
		ApplyDeterministicGate(&verdict, review.deterministicChecks, review.requireDeterministicEvidence)

		assistantBytes, err := json.Marshal(graderAssistantEntry{Text: raw})
		if err != nil {
			return core.HookOutcome{}, durable.WrapError(durable.ErrJSON, "marshal grader assistant entry", err)
		}
		verdictBytes, err := json.Marshal(verdict)
		if err != nil {
			return core.HookOutcome{}, durable.WrapError(durable.ErrJSON, "marshal grader verdict", err)
		}
		totals := core.UsageTotalsFromUsage(hctx.Brain.Model, resp.Usage)

		if err := hctx.Store.Write(ctx, func(tx *durable.Tx) error {
			task, err := tx.Task(taskID)
			if err != nil {
				return err
			}
			if task.Status != durable.TaskRunning || hctx.TC.IsCancelled() {
				return durable.NewError(durable.ErrInvalid, "phase no longer owns generation")
			}
			if _, err := tx.AppendEntry(reference, "pi.assistant", assistantBytes); err != nil {
				return err
			}
			if err := totals.Record(tx, reference); err != nil {
				return err
			}
			_, err = tx.PutDocument(core.ConversationScope, reference, "pi.verdict", verdictBytes)
			return err
		}); err != nil {
			return core.HookOutcome{}, err
		}
	}

	if err := hctx.Store.Write(ctx, func(tx *durable.Tx) error {
		task, err := tx.Task(taskID)
		if err != nil {
			return err
		}
		if task.Status != durable.TaskRunning || hctx.TC.IsCancelled() {
			return durable.NewError(durable.ErrInvalid, "phase no longer owns generation")
		}
		_, err = core.UpdateDoc(tx, core.GovernanceDoc, core.ConversationScope, conv, func(gov *core.GovernanceState) error {
			vCopy := verdict
			gov.LastRubricVerdict = &vCopy
			gov.RubricHistory = append(gov.RubricHistory, vCopy)
			return nil
		})
		return err
	}); err != nil {
		return core.HookOutcome{}, err
	}

	vCopy := verdict
	rctx.Verdict = &vCopy
	if !verdict.Satisfied && n < review.limit {
		unmet := verdict.UnmetItems
		if unmet == nil {
			unmet = []string{}
		}
		feedbackBytes, err := json.Marshal(graderFeedbackEntry{
			Text:       fmt.Sprintf("Outcome grader rejected submission: %s. Unmet items: %q", verdict.Summary, unmet),
			Source:     "outcome_grader",
			Kind:       "outcome_revision",
			Iteration:  n,
			UnmetItems: unmet,
		})
		if err != nil {
			return core.HookOutcome{}, durable.WrapError(durable.ErrJSON, "marshal grader feedback", err)
		}
		return core.OutcomeRetry(feedbackBytes), nil
	}

	rctx.MaxIterationsReached = !verdict.Satisfied && n >= review.limit
	return core.OutcomeContinue(), nil
}
